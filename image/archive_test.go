package image

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeArchive writes a tar archive (built from files) to a fresh file in
// t.TempDir() and returns its absolute path. The file is cleaned up by the
// test framework when the test ends.
func writeArchive(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "image.tar")
	buf := buildTar(t, files)
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o644))
	return path
}

// gzipBytes returns data wrapped in a gzip stream. Used to build OCI-style
// layer blobs (Docker 25+ saves layer tars compressed as application/vnd.oci...).
func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, err := gw.Write(data)
	require.NoError(t, err)
	require.NoError(t, gw.Close())
	return buf.Bytes()
}

// buildSimpleLayerTar writes one regular file per (name, content) pair into
// a tar stream and returns the tar bytes. Mirrors how a real layer blob is
// laid out. Distinct from tree_parser_test.go's buildLayerTar (which takes
// a richer []tarEntry with whiteouts and modes).
func buildSimpleLayerTar(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, content := range files {
		hdr := &tar.Header{
			Name:     name,
			Size:     int64(len(content)),
			Mode:     0644,
			Typeflag: tar.TypeReg,
		}
		require.NoError(t, tw.WriteHeader(hdr))
		_, err := tw.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	return buf.Bytes()
}

func TestArchiveCacheContentIdentity(t *testing.T) {
	ctx := t.Context()
	valid := buildSimpleLayerTar(t, map[string][]byte{"file": []byte("old")})
	changed := buildSimpleLayerTar(t, map[string][]byte{"file": []byte("new")})
	config := fmt.Appendf(nil, `{"rootfs":{"diff_ids":["sha256:%x"]}}`, sha256.Sum256(valid))
	analyze := func(cfg, layer []byte, opts AnalyzeOptions) (*Analysis, error) {
		path := writeArchive(t, map[string][]byte{
			"manifest.json": []byte(`[{"Config":"config.json","Layers":["layer.tar"]}]`),
			"config.json":   cfg, "layer.tar": layer,
		})
		return AnalyzeWithOptions(ctx, NewArchiveResolver(path), path, opts)
	}
	opts := AnalyzeOptions{CacheRoot: t.TempDir()}
	original, err := analyze(config, valid, opts)
	require.NoError(t, err)
	for _, cold := range []bool{false, true} {
		opts.NoCache = cold
		_, err = analyze(config, changed, opts)
		assert.ErrorContains(t, err, "diff_id")
	}
	opts.NoCache = false
	again, err := analyze(config, valid, opts)
	require.NoError(t, err)
	assert.Equal(t, original.Layers[0].DiffID, again.Layers[0].DiffID)
	_, err = analyze([]byte(`{"rootfs":{"diff_ids":[]}}`), valid, opts)
	assert.ErrorContains(t, err, "diff_id")
	// Legacy config with no declared DiffIDs still needs separate cache entries.
	a, err := analyze([]byte("{}"), valid, opts)
	require.NoError(t, err)
	b, err := analyze([]byte("{}"), changed, opts)
	require.NoError(t, err)
	assert.Equal(t, a.Digest, b.Digest)
	assert.NotEqual(t, a.Layers[0].DiffID, b.Layers[0].DiffID)
	other := fmt.Appendf(nil, `{"rootfs":{"diff_ids":["sha512:%x"]}}`, sha512.Sum512(valid))
	verified, err := analyze(other, gzipBytes(t, valid), opts)
	require.NoError(t, err)
	assert.Equal(t, original.Layers[0].DiffID, verified.Layers[0].DiffID)
}

func TestArchiveDuplicatePhysicalEntries(t *testing.T) {
	ctx := t.Context()
	layer := func(value string) []byte {
		return buildSimpleLayerTar(t, map[string][]byte{"demo": []byte(value)})
	}
	files := map[string][]byte{
		"manifest.json": []byte(`[{"Config":"config.json","Layers":["layer.tar","layer.tar"]}]`),
		"config.json":   buildConfig(t, []string{"first", "second"}),
		"layer.tar":     layer("NEW"),
		"unused":        nil,
	}
	for _, tc := range []struct {
		name  string
		entry string
		data  []byte
	}{
		{"same size", "layer.tar", layer("OLD")},
		{"different size", "layer.tar", layer("longer")},
		{"config", "config.json", files["config.json"]},
		{"manifest", "manifest.json", files["manifest.json"]},
		{"unreferenced", "unused", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeArchive(t, files)
			r := NewArchiveResolver(path)
			opts := AnalyzeOptions{CacheRoot: t.TempDir()}
			_, err := AnalyzeWithOptions(ctx, r, path, opts)
			require.NoError(t, err)
			// Prepend a second physical header, keeping the original manifest.
			prefix := buildTar(t, map[string][]byte{tc.entry: tc.data}).Bytes()
			data := append(prefix[:len(prefix)-1024], buildTar(t, files).Bytes()...)
			require.NoError(t, os.WriteFile(path, data, 0600))
			_, warm := AnalyzeWithOptions(ctx, r, path, opts)
			_, cold := r.Resolve(ctx, path)
			got, preview := r.NewExtractor().(BoundedLayerExtractor).ExtractBoundedFromLayer(ctx, path, "/demo", 1, 32)
			if tc.entry == "unused" {
				require.NoError(t, warm)
				require.NoError(t, cold)
				require.NoError(t, preview)
				require.Equal(t, "NEW", string(got))
				return
			}
			for _, err := range []error{warm, cold, preview} {
				assert.ErrorContains(t, err, "duplicate")
			}
		})
	}
}

func TestArchiveResolver_ResolveLegacyDockerSave(t *testing.T) {
	manifest := []dockerManifest{{
		Config: "sha256deadbeef.json",
		Layers: []string{
			"aaaaaa11111122223333444455/layer.tar",
			"bbbbbb22222233334444555566/layer.tar",
		},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)

	configData := buildConfig(t, []string{
		"/bin/sh -c apt-get update",
		"/bin/sh -c #(nop) CMD [\"sh\"]",
	})

	layer0 := buildSimpleLayerTar(t, map[string][]byte{"etc/os-release": []byte("name=test")})
	layer1 := buildSimpleLayerTar(t, map[string][]byte{"app/main.go": []byte("package main")})

	path := writeArchive(t, map[string][]byte{
		"manifest.json":                        manifestData,
		"sha256deadbeef.json":                  configData,
		"aaaaaa11111122223333444455/layer.tar": layer0,
		"bbbbbb22222233334444555566/layer.tar": layer1,
	})

	r := NewArchiveResolver(path)
	layers, err := r.Resolve(context.Background(), path)
	require.NoError(t, err)
	require.Len(t, layers, 2)

	assert.Equal(t, "aaaaaa111111", layers[0].ID)
	assert.Equal(t, "/bin/sh -c apt-get update", layers[0].Command)
	assert.NotNil(t, layers[0].Tree)

	assert.Equal(t, "bbbbbb222222", layers[1].ID)
	assert.Equal(t, "/bin/sh -c #(nop) CMD [\"sh\"]", layers[1].Command)
}

func TestArchiveResolver_ResolveOCIFormat(t *testing.T) {
	// OCI layout: config and layers live under blobs/sha256/<digest>; layer
	// blobs are gzipped tarballs.
	manifest := []dockerManifest{{
		Config: "blobs/sha256/cafebabecafebabe1111222233334444",
		Layers: []string{
			"blobs/sha256/aaaa1111aaaa1111aaaa1111aaaa1111",
			"blobs/sha256/bbbb2222bbbb2222bbbb2222bbbb2222",
		},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)

	configData := buildConfig(t, []string{"/bin/sh -c apt-get update", "CMD [\"sh\"]"})

	layer0 := gzipBytes(t, buildSimpleLayerTar(t, map[string][]byte{"etc/os-release": []byte("name=oci")}))
	layer1 := gzipBytes(t, buildSimpleLayerTar(t, map[string][]byte{"app/main.go": []byte("package main")}))

	path := writeArchive(t, map[string][]byte{
		"oci-layout":    []byte(`{"imageLayoutVersion":"1.0.0"}`),
		"index.json":    []byte("{}"),
		"manifest.json": manifestData,
		"blobs/sha256/cafebabecafebabe1111222233334444": configData,
		"blobs/sha256/aaaa1111aaaa1111aaaa1111aaaa1111": layer0,
		"blobs/sha256/bbbb2222bbbb2222bbbb2222bbbb2222": layer1,
	})

	r := NewArchiveResolver(path)
	layers, err := r.Resolve(context.Background(), path)
	require.NoError(t, err)
	require.Len(t, layers, 2)

	// extractShortID for OCI takes parts[2] (the digest), first 12 chars.
	assert.Equal(t, "aaaa1111aaaa", layers[0].ID)
	assert.Equal(t, "bbbb2222bbbb", layers[1].ID)
	assert.NotNil(t, layers[0].Tree)
	assert.NotNil(t, layers[1].Tree)
}

func TestArchiveResolver_ImageID_LegacyFormat(t *testing.T) {
	manifest := []dockerManifest{{Config: "sha256deadbeef.json", Layers: []string{}}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)

	configBytes := buildConfig(t, []string{})
	path := writeArchive(t, map[string][]byte{
		"manifest.json":       manifestData,
		"sha256deadbeef.json": configBytes,
	})

	r := NewArchiveResolver(path)
	id, err := r.ImageID(context.Background(), path)
	require.NoError(t, err)
	// Legacy format hashes the config blob bytes — independent of the
	// filename stem.
	sum := sha256.Sum256(configBytes)
	assert.Equal(t, "sha256:"+hex.EncodeToString(sum[:]), id)
}

func TestArchiveResolver_ImageID_OCIFormat(t *testing.T) {
	config := buildConfig(t, nil)
	sum := sha256.Sum256(config)
	digest := hex.EncodeToString(sum[:])
	manifest := []dockerManifest{{
		Config: "blobs/sha256/" + digest,
		Layers: []string{},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)

	path := writeArchive(t, map[string][]byte{
		"manifest.json":          manifestData,
		"blobs/sha256/" + digest: config,
	})

	r := NewArchiveResolver(path)
	id, err := r.ImageID(context.Background(), path)
	require.NoError(t, err)
	assert.Equal(t, "sha256:"+digest, id)
}

func TestArchiveResolver_ImageIDStableAcrossPaths(t *testing.T) {
	// Same image content in two locations should yield the same ImageID, so
	// the cache hits regardless of where the user moves the tarball.
	manifest := []dockerManifest{{Config: "sha256stable12.json", Layers: []string{}}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)
	files := map[string][]byte{
		"manifest.json":       manifestData,
		"sha256stable12.json": buildConfig(t, []string{}),
	}

	pathA := writeArchive(t, files)
	pathB := writeArchive(t, files)
	require.NotEqual(t, pathA, pathB, "test should write to two different temp dirs")

	idA, err := NewArchiveResolver(pathA).ImageID(context.Background(), pathA)
	require.NoError(t, err)
	idB, err := NewArchiveResolver(pathB).ImageID(context.Background(), pathB)
	require.NoError(t, err)
	assert.Equal(t, idA, idB)
}

func TestAnalyzeRejectsIncompleteArchiveWithWarmCache(t *testing.T) {
	manifest, err := json.Marshal([]dockerManifest{{Config: "config.json", Layers: []string{"layer.tar"}}})
	require.NoError(t, err)
	config := buildConfig(t, []string{"COPY file"})
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{"manifest.json", manifest},
		{"config.json", config},
	} {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: entry.name, Size: int64(len(entry.data)), Mode: 0600}))
		_, err := tw.Write(entry.data)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Flush())
	cutoff := buf.Len()
	layer := buildSimpleLayerTar(t, map[string][]byte{"file": []byte("content")})
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "layer.tar", Size: int64(len(layer)), Mode: 0600}))
	_, err = tw.Write(layer)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	path := filepath.Join(t.TempDir(), "image.tar")
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0600))
	cache := t.TempDir()
	_, err = AnalyzeWithOptions(t.Context(), NewArchiveResolver(path), path, AnalyzeOptions{CacheRoot: cache})
	require.NoError(t, err)
	for _, end := range []int{cutoff, cutoff + 512 + 1} {
		require.NoError(t, os.WriteFile(path, buf.Bytes()[:end], 0600))
		_, err := AnalyzeWithOptions(t.Context(), NewArchiveResolver(path), path, AnalyzeOptions{CacheRoot: cache})
		var invalid *ErrInvalidArchive
		require.ErrorAs(t, err, &invalid)
	}
}

func TestAnalyzeRejectsMissingArchiveConfigWithWarmCache(t *testing.T) {
	config := buildConfig(t, []string{"COPY file"})
	sum := sha256.Sum256(config)
	configPath := "blobs/sha256/" + hex.EncodeToString(sum[:])
	manifest, err := json.Marshal([]dockerManifest{{Config: configPath, Layers: []string{"layer.tar"}}})
	require.NoError(t, err)
	files := map[string][]byte{
		"manifest.json": manifest,
		"layer.tar":     buildSimpleLayerTar(t, map[string][]byte{"file": []byte("content")}),
		configPath:      config,
	}
	valid := writeArchive(t, files)
	opts := AnalyzeOptions{CacheRoot: t.TempDir()}
	_, err = AnalyzeWithOptions(t.Context(), NewArchiveResolver(valid), valid, opts)
	require.NoError(t, err)
	key, err := NewArchiveResolver(valid).cacheKey(t.Context())
	require.NoError(t, err)
	_, hit, err := loadCache(opts.CacheRoot, key)
	require.NoError(t, err)
	require.True(t, hit)

	delete(files, configPath)
	missing := writeArchive(t, files)
	_, err = AnalyzeWithOptions(t.Context(), NewArchiveResolver(missing), missing, opts)
	var invalid *ErrInvalidArchive
	require.ErrorAs(t, err, &invalid)
}

func TestArchiveComparisonPreviewRejectsChangedArchive(t *testing.T) {
	manifest, err := json.Marshal([]dockerManifest{{Config: "config.json", Layers: []string{"layer.tar"}}})
	require.NoError(t, err)
	config := buildConfig(t, []string{"COPY file"})
	archive := func(content string) string {
		return writeArchive(t, map[string][]byte{
			"manifest.json": manifest,
			"config.json":   config,
			"layer.tar":     buildSimpleLayerTar(t, map[string][]byte{"file": []byte(content)}),
		})
	}
	for _, change := range []string{"replacement", "in-place write"} {
		t.Run(change, func(t *testing.T) {
			original := archive("original")
			replacement := archive("modified")
			stamp := time.Unix(1700000000, 0)
			require.NoError(t, os.Chtimes(original, stamp, stamp))
			require.NoError(t, os.Chtimes(replacement, stamp, stamp))
			resolver := NewArchiveResolver(original)
			pair, err := AnalyzePair(t.Context(), [2]CompareInput{
				{Ref: original, Resolver: resolver},
				{Ref: original, Resolver: NewArchiveResolver(original)},
			}, CompareRunOptions{CacheRoot: t.TempDir()})
			require.NoError(t, err)
			preview := pair[0].PreviewResolver
			require.NotNil(t, preview)
			extractor := preview.(ExtractorSource).NewExtractor().(BoundedLayerExtractor)
			read := func() ([]byte, error) {
				return extractor.ExtractBoundedFromLayer(t.Context(), pair[0].Digest, "/file", 0, 64)
			}
			data, err := read()
			require.NoError(t, err)
			require.Equal(t, "original", string(data))
			if change == "replacement" {
				require.NoError(t, os.Rename(original, original+".old"))
				require.NoError(t, os.Rename(replacement, original))
			} else {
				modified, err := os.ReadFile(replacement)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(original, modified, 0600))
			}
			digest, err := resolver.ImageID(t.Context(), original)
			require.NoError(t, err)
			require.Equal(t, pair[0].Digest, digest)
			_, err = preview.ImageID(t.Context(), original)
			require.ErrorContains(t, err, "changed during comparison")
			data, err = read()
			require.ErrorContains(t, err, "changed during comparison")
			require.Nil(t, data)
		})
	}
}

func TestArchiveResolver_ImageIDIsContentAddressed(t *testing.T) {
	// Same config bytes referenced via two different filename stems must
	// produce the same ImageID — proves the digest is derived from content,
	// not from the path. (Renaming a tar should not invalidate the cache.)
	configBytes := buildConfig(t, []string{"shared"})

	mfA := []dockerManifest{{Config: "configA.json", Layers: []string{}}}
	mfADataA, err := json.Marshal(mfA)
	require.NoError(t, err)
	pathA := writeArchive(t, map[string][]byte{
		"manifest.json": mfADataA,
		"configA.json":  configBytes,
	})

	mfB := []dockerManifest{{Config: "configB.json", Layers: []string{}}}
	mfBData, err := json.Marshal(mfB)
	require.NoError(t, err)
	pathB := writeArchive(t, map[string][]byte{
		"manifest.json": mfBData,
		"configB.json":  configBytes,
	})

	idA, err := NewArchiveResolver(pathA).ImageID(context.Background(), pathA)
	require.NoError(t, err)
	idB, err := NewArchiveResolver(pathB).ImageID(context.Background(), pathB)
	require.NoError(t, err)
	assert.Equal(t, idA, idB, "identical config bytes under different filenames must share ImageID")

	// And differing config bytes must produce different IDs.
	mfC := []dockerManifest{{Config: "configA.json", Layers: []string{}}}
	mfCData, err := json.Marshal(mfC)
	require.NoError(t, err)
	pathC := writeArchive(t, map[string][]byte{
		"manifest.json": mfCData,
		"configA.json":  buildConfig(t, []string{"different"}),
	})
	idC, err := NewArchiveResolver(pathC).ImageID(context.Background(), pathC)
	require.NoError(t, err)
	assert.NotEqual(t, idA, idC, "different config bytes must produce different ImageIDs")
}

func TestArchiveResolver_NotFound(t *testing.T) {
	r := NewArchiveResolver(filepath.Join(t.TempDir(), "does-not-exist.tar"))
	_, err := r.Resolve(context.Background(), "ignored")
	require.Error(t, err)
	var notFound *ErrArchiveNotFound
	require.True(t, errors.As(err, &notFound), "expected ErrArchiveNotFound, got %T: %v", err, err)
}

func TestArchiveResolver_InvalidArchive_NotATar(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bogus.tar")
	require.NoError(t, os.WriteFile(path, []byte("this is not a tar file"), 0o644))

	r := NewArchiveResolver(path)
	_, err := r.Resolve(context.Background(), path)
	require.Error(t, err)
	var invalid *ErrInvalidArchive
	require.True(t, errors.As(err, &invalid), "expected ErrInvalidArchive, got %T: %v", err, err)
}

func TestArchiveResolver_InvalidArchive_NoManifest(t *testing.T) {
	// Valid tar but missing manifest.json.
	path := writeArchive(t, map[string][]byte{
		"some-other-file.txt": []byte("hello"),
	})
	r := NewArchiveResolver(path)
	_, err := r.Resolve(context.Background(), path)
	require.Error(t, err)
	var invalid *ErrInvalidArchive
	require.True(t, errors.As(err, &invalid))
}

func TestArchiveResolver_Inspect(t *testing.T) {
	manifest := []dockerManifest{{
		Config: "cfg.json",
		Layers: []string{"a/layer.tar", "b/layer.tar"},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)

	path := writeArchive(t, map[string][]byte{
		"manifest.json": manifestData,
		"cfg.json":      buildConfig(t, []string{"a", "b"}),
		"a/layer.tar":   make([]byte, 1024),
		"b/layer.tar":   make([]byte, 2048),
	})

	r := NewArchiveResolver(path)
	meta, err := r.Inspect(context.Background(), path)
	require.NoError(t, err)
	// Inspect sums only the layer blobs declared in the manifest, not
	// manifest.json or the config blob.
	assert.Equal(t, int64(1024+2048), meta.Size)
}

func TestArchiveExtractor_ExtractFromLayer(t *testing.T) {
	manifest := []dockerManifest{{
		Config: "cfg.json",
		Layers: []string{
			"a/layer.tar",
			"b/layer.tar",
		},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)

	layerA := buildSimpleLayerTar(t, map[string][]byte{"app/main.go": []byte("package a")})
	layerB := buildSimpleLayerTar(t, map[string][]byte{"app/main.go": []byte("package b — overwrites a")})

	path := writeArchive(t, map[string][]byte{
		"manifest.json": manifestData,
		"cfg.json":      buildConfig(t, []string{"layer a", "layer b"}),
		"a/layer.tar":   layerA,
		"b/layer.tar":   layerB,
	})

	r := NewArchiveResolver(path)
	ex := r.NewExtractor()

	// At cursor 0: layer a's content.
	fc, err := ex.ExtractFromLayer(context.Background(), path, "/app/main.go", 0)
	require.NoError(t, err)
	assert.Equal(t, "package a", string(fc.Data))

	// At cursor 1: layer b's content (most recent regular hit wins).
	fc, err = ex.ExtractFromLayer(context.Background(), path, "/app/main.go", 1)
	require.NoError(t, err)
	assert.Equal(t, "package b — overwrites a", string(fc.Data))
}

func TestArchiveExtractor_RawFromLayer(t *testing.T) {
	manifest := []dockerManifest{{
		Config: "cfg.json",
		Layers: []string{"a/layer.tar"},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)

	binaryData := []byte{0xff, 0x00, 0xde, 0xad, 0xbe, 0xef}
	layerA := buildSimpleLayerTar(t, map[string][]byte{"data.bin": binaryData})

	path := writeArchive(t, map[string][]byte{
		"manifest.json": manifestData,
		"cfg.json":      buildConfig(t, []string{"layer a"}),
		"a/layer.tar":   layerA,
	})

	r := NewArchiveResolver(path)
	ex := r.NewExtractor()
	raw, err := ex.ExtractRawFromLayer(context.Background(), path, "/data.bin", 0)
	require.NoError(t, err)
	assert.Equal(t, binaryData, raw)
}

func TestArchiveExtractor_FileNotFound(t *testing.T) {
	manifest := []dockerManifest{{
		Config: "cfg.json",
		Layers: []string{"a/layer.tar"},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)

	layerA := buildSimpleLayerTar(t, map[string][]byte{"app/main.go": []byte("x")})
	path := writeArchive(t, map[string][]byte{
		"manifest.json": manifestData,
		"cfg.json":      buildConfig(t, []string{"layer a"}),
		"a/layer.tar":   layerA,
	})

	r := NewArchiveResolver(path)
	ex := r.NewExtractor()
	_, err = ex.ExtractFromLayer(context.Background(), path, "/nonexistent", 0)
	require.Error(t, err)
}

func TestArchiveResolver_ImplementsExtractorSource(t *testing.T) {
	// Compile-time + runtime check that ArchiveResolver satisfies both
	// Resolver and ExtractorSource. If this stops compiling, the TUI's
	// "src, ok := m.resolver.(image.ExtractorSource)" type assertion
	// would silently disable the file viewer.
	var _ Resolver = (*ArchiveResolver)(nil)
	var _ ExtractorSource = (*ArchiveResolver)(nil)
	var _ Extractor = (*ArchiveExtractor)(nil)

	r := NewArchiveResolver("ignored")
	src, ok := any(r).(ExtractorSource)
	require.True(t, ok)
	require.NotNil(t, src.NewExtractor())
}

func TestArchiveResolver_PlatformMatch_Allows(t *testing.T) {
	// Archive recorded as linux/arm64; user passes the same --platform.
	// The resolver must succeed without complaint.
	manifest := []dockerManifest{{
		Config: "cfg.json",
		Layers: []string{"l0/layer.tar"},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)
	cfgData := buildConfigWithPlatform(t, "linux", "arm64", "", []string{"RUN x"})
	layer := buildSimpleLayerTar(t, map[string][]byte{"a": []byte("b")})
	path := writeArchive(t, map[string][]byte{
		"manifest.json": manifestData,
		"cfg.json":      cfgData,
		"l0/layer.tar":  layer,
	})

	plat, err := ParsePlatform("linux/arm64")
	require.NoError(t, err)
	r := NewArchiveResolverWithPlatform(path, plat)

	layers, err := r.Resolve(context.Background(), path)
	require.NoError(t, err)
	require.Len(t, layers, 1)
}

func TestArchiveResolver_PlatformMismatch_ReturnsTypedError(t *testing.T) {
	// Archive is linux/amd64; user asks for linux/arm64. Must return
	// ErrPlatformNotInImage with the recorded platform listed as available.
	manifest := []dockerManifest{{
		Config: "cfg.json",
		Layers: []string{"l0/layer.tar"},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)
	cfgData := buildConfigWithPlatform(t, "linux", "amd64", "", []string{"RUN x"})
	layer := buildSimpleLayerTar(t, map[string][]byte{"a": []byte("b")})
	path := writeArchive(t, map[string][]byte{
		"manifest.json": manifestData,
		"cfg.json":      cfgData,
		"l0/layer.tar":  layer,
	})

	plat, err := ParsePlatform("linux/arm64")
	require.NoError(t, err)
	r := NewArchiveResolverWithPlatform(path, plat)

	_, err = r.Resolve(context.Background(), path)
	require.Error(t, err)
	var pe *ErrPlatformNotInImage
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, "linux/arm64", pe.Requested)
	assert.Equal(t, []string{"linux/amd64"}, pe.Available)
}

func TestArchiveResolver_NoPlatformPin_AllowsAnyArchive(t *testing.T) {
	// Backward-compat: if the user does not pass --platform, the archive
	// resolver must not reject anything regardless of the recorded variant.
	manifest := []dockerManifest{{
		Config: "cfg.json",
		Layers: []string{"l0/layer.tar"},
	}}
	manifestData, err := json.Marshal(manifest)
	require.NoError(t, err)
	cfgData := buildConfigWithPlatform(t, "linux", "ppc64le", "", []string{"RUN x"})
	layer := buildSimpleLayerTar(t, map[string][]byte{"a": []byte("b")})
	path := writeArchive(t, map[string][]byte{
		"manifest.json": manifestData,
		"cfg.json":      cfgData,
		"l0/layer.tar":  layer,
	})

	r := NewArchiveResolver(path) // no platform pin
	layers, err := r.Resolve(context.Background(), path)
	require.NoError(t, err)
	require.Len(t, layers, 1)
}

func TestArchiveResolver_MultiManifest_EmitsWarning(t *testing.T) {
	// An archive containing two manifest entries (e.g. docker save with
	// multiple tags) should succeed but emit a PhaseCacheWarn warning so
	// the user knows only the first image was analysed.
	cfg := buildConfigWithPlatform(t, "linux", "amd64", "", []string{"RUN echo first"})
	layer := buildSimpleLayerTar(t, map[string][]byte{"file": []byte("data")})
	manifests := []dockerManifest{
		{Config: "cfg1.json", Layers: []string{"l1/layer.tar"}},
		{Config: "cfg2.json", Layers: []string{"l2/layer.tar"}},
	}
	manifestData, err := json.Marshal(manifests)
	require.NoError(t, err)
	path := writeArchive(t, map[string][]byte{
		"manifest.json": manifestData,
		"cfg1.json":     cfg,
		"cfg2.json":     cfg,
		"l1/layer.tar":  layer,
		"l2/layer.tar":  layer,
	})

	progress := make(chan ProgressEvent, 10)
	r := NewArchiveResolver(path)
	layers, err := r.ResolveWithProgress(context.Background(), path, progress)
	require.NoError(t, err)
	require.NotEmpty(t, layers, "resolve must succeed")

	close(progress)
	var warnMsgs []string
	for ev := range progress {
		if ev.Phase == PhaseCacheWarn {
			warnMsgs = append(warnMsgs, ev.Message)
		}
	}
	require.NotEmpty(t, warnMsgs, "must emit a warning for multi-manifest archive")
	assert.Contains(t, warnMsgs[0], "2 manifest entries")
	assert.Contains(t, warnMsgs[0], "export a single-image archive")
	assert.NotContains(t, warnMsgs[0], "--platform")
}
