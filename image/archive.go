package image

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// ArchiveResolver resolves image layers from a local image archive on disk
// (docker save / OCI layout tarball) without contacting any container runtime.
//
// The archive is opened lazily on each method call rather than held open by
// the resolver. This keeps the resolver cheap to construct and lets the
// caller move or delete the file between calls (the active call still
// finishes against the file handle it opened).
type ArchiveResolver struct {
	path     string
	platform *ocispec.Platform
	snapshot os.FileInfo
}

// NewArchiveResolver creates a resolver that reads from the archive at path.
// The path is not validated here; errors surface when methods are called
// (so the constructor cannot fail and Resolve / Inspect / ImageID share a
// single file-open code path with consistent error wrapping).
func NewArchiveResolver(path string) *ArchiveResolver {
	return &ArchiveResolver{path: path}
}

// NewArchiveResolverWithPlatform pins the archive resolver to a specific
// platform. The pin is used purely as a sanity check: a "docker save" /
// OCI-layout tarball normally contains exactly one image variant, so the
// flag is tolerated when it matches what the archive recorded and rejected
// (with available platform context) otherwise. Passing a nil platform is
// equivalent to NewArchiveResolver — no check is performed.
func NewArchiveResolverWithPlatform(path string, p *ocispec.Platform) *ArchiveResolver {
	return &ArchiveResolver{path: path, platform: p}
}

func openArchive(path string, snapshot os.FileInfo) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		switch {
		case os.IsNotExist(err):
			return nil, &ErrArchiveNotFound{Path: path, Cause: err}
		case os.IsPermission(err):
			return nil, &ErrArchivePermission{Path: path, Cause: err}
		default:
			return nil, &ErrArchiveInfra{Op: fmt.Sprintf("open archive %q", path), Cause: err}
		}
	}
	if err := checkArchiveSnapshot(f, snapshot); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func (r ArchiveResolver) pinSnapshot() (*ArchiveResolver, error) {
	f, err := openArchive(r.path, r.snapshot)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r.snapshot, err = f.Stat()
	if err != nil {
		return nil, &ErrArchiveInfra{Op: fmt.Sprintf("stat archive %q", r.path), Cause: err}
	}
	return &r, nil
}

func checkArchiveSnapshot(f *os.File, snapshot os.FileInfo) error {
	if snapshot == nil {
		return nil
	}
	current, err := f.Stat()
	if err != nil {
		return &ErrArchiveInfra{Op: fmt.Sprintf("stat archive %q", f.Name()), Cause: err}
	}
	if !os.SameFile(snapshot, current) || snapshot.Size() != current.Size() || !snapshot.ModTime().Equal(current.ModTime()) {
		return fmt.Errorf("archive %q changed during comparison", f.Name())
	}
	return nil
}

func (r *ArchiveResolver) Resolve(ctx context.Context, imageRef string) ([]Layer, error) {
	return r.ResolveWithProgress(ctx, imageRef, nil)
}

// ResolveWithProgress reads the archive, emitting Parsing progress. There is
// no Pulling phase (no daemon, no network) and no Exporting phase (no
// ImageSave call) — archive mode goes straight to parse.
func (r *ArchiveResolver) ResolveWithProgress(ctx context.Context, imageRef string, progress chan<- ProgressEvent) ([]Layer, error) {
	f, err := openArchive(r.path, r.snapshot)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	metadata, err := readImageArchiveMetadataContext(ctx, f, nil)
	if err != nil {
		return nil, &ErrInvalidArchive{Path: r.path, Cause: err}
	}
	if err := r.checkPlatform(f, metadata); err != nil {
		return nil, err
	}

	if metadata.manifestCount > 1 {
		emitCacheWarn(progress, fmt.Sprintf(
			"archive contains %d manifest entries; analysing the first image — export a single-image archive to choose another image", metadata.manifestCount,
		))
	}

	emitProgress(progress, ProgressEvent{Phase: PhaseParsing})

	// The archive is already seekable. The layer reader rewinds it itself,
	// independently of where metadata/config inspection left the file offset.
	layers, err := parseLayersFromManifest(ctx, f, metadata.manifest, metadata.headers, metadata.rootJSON)
	if err != nil {
		// Infrastructure failures (temp file, disk full) keep their original
		// shape so the user sees the real cause; only content-class errors
		// get wrapped as "not a valid image archive".
		if _, ok := errors.AsType[*ErrArchiveInfra](err); ok {
			return nil, err
		}
		return nil, &ErrInvalidArchive{Path: r.path, Cause: err}
	}
	if err := checkArchiveSnapshot(f, r.snapshot); err != nil {
		return nil, err
	}
	return layers, nil
}

// checkPlatform compares the resolver's pinned --platform against what the
// archive's image config actually records. A docker-save / OCI-layout tarball
// contains a single image variant; the check exists so a user passing the
// wrong --platform sees a clear "this archive is amd64, not arm64" message
// instead of a confusing successful inspect of the wrong content. nil pin =
// no check.
func (r *ArchiveResolver) checkPlatform(f *os.File, metadata *imageArchiveMetadata) error {
	if r.platform == nil {
		return nil
	}
	got, err := readArchivePlatform(f, metadata)
	if err != nil {
		return &ErrInvalidArchive{Path: r.path, Cause: err}
	}
	if PlatformsEqual(r.platform, got) {
		return nil
	}
	requested := FormatPlatform(r.platform)
	available := []string{}
	if s := FormatPlatform(got); s != "" {
		available = []string{s}
	}
	return &ErrPlatformNotInImage{
		Ref:       r.path,
		Requested: requested,
		Available: available,
	}
}

func readArchivePlatform(f *os.File, metadata *imageArchiveMetadata) (*ocispec.Platform, error) {
	cfgPath := metadata.manifest.Config
	cfgBytes, ok := metadata.rootJSON[cfgPath]
	if !ok {
		// OCI layout: config lives under blobs/sha256/<digest>.
		b, err := readEntryFromSpool(f, cfgPath)
		if err != nil {
			return nil, fmt.Errorf("config %s not found: %w", cfgPath, err)
		}
		cfgBytes = b
	}
	var cfg imageConfig
	if err := json.Unmarshal(cfgBytes, &cfg); err != nil {
		return nil, fmt.Errorf("cannot parse config: %w", err)
	}
	return &ocispec.Platform{
		OS:           cfg.OS,
		Architecture: cfg.Architecture,
		Variant:      cfg.Variant,
	}, nil
}

// Inspect returns lightweight metadata (total declared layer size) by
// scanning the outer tar headers once. Does not read layer bodies.
//
// "Total layer size" is summed strictly over the entries listed in the
// manifest's Layers — manifest.json, the config blob, and any unrelated
// root-level JSON are excluded. This matches what users mean by "image
// size" and what the spinner / status bar displays.
func (r *ArchiveResolver) Inspect(ctx context.Context, imageRef string) (*ImageMeta, error) {
	f, err := openArchive(r.path, r.snapshot)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	metadata, err := readImageArchiveMetadata(f)
	if err != nil {
		return nil, &ErrInvalidArchive{Path: r.path, Cause: err}
	}
	var total int64
	for _, layerPath := range metadata.manifest.Layers {
		total += metadata.headers[layerPath]
	}
	platform, err := readArchivePlatform(f, metadata)
	if err != nil {
		return nil, err
	}
	if err := checkArchiveSnapshot(f, r.snapshot); err != nil {
		return nil, err
	}
	return &ImageMeta{Size: total, Platform: (imageConfig{OS: platform.OS, Architecture: platform.Architecture, Variant: platform.Variant}).platformName()}, nil
}

// ImageID returns the image's content digest, derived from the config blob's
// bytes. This is the same identity used by Docker and OCI registries: the
// sha256 of the JSON config file referenced by manifest.json. Two archives
// with identical image content (same config + same layers) share an ImageID
// regardless of where they live on disk or how the tar was rebuilt. Hashing
// the config itself also ensures the blob is present before using the cache.
func (r *ArchiveResolver) ImageID(ctx context.Context, imageRef string) (string, error) {
	f, err := openArchive(r.path, r.snapshot)
	if err != nil {
		return "", err
	}
	defer f.Close()

	metadata, err := readImageArchiveMetadataContext(ctx, f, nil)
	if err != nil {
		return "", &ErrInvalidArchive{Path: r.path, Cause: err}
	}
	for _, layerPath := range metadata.manifest.Layers {
		if _, ok := metadata.headers[layerPath]; !ok {
			return "", &ErrInvalidArchive{Path: r.path, Cause: fmt.Errorf("layer %s is referenced in the manifest but absent from the archive", layerPath)}
		}
	}
	cfg := metadata.manifest.Config
	cfgBytes, ok := metadata.rootJSON[cfg]
	if !ok {
		if _, ok := metadata.headers[cfg]; !ok {
			return "", &ErrInvalidArchive{Path: r.path, Cause: fmt.Errorf("config blob %q referenced by manifest not found in archive", cfg)}
		}
		cfgBytes, err = readEntryFromSpool(f, cfg)
		if err != nil {
			return "", &ErrInvalidArchive{Path: r.path, Cause: fmt.Errorf("reading config blob %q: %w", cfg, err)}
		}
	}
	sum := sha256.Sum256(cfgBytes)
	if err := checkArchiveSnapshot(f, r.snapshot); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// cacheKey isolates archives even when a stale or legacy config describes
// different layers. ImageID remains the public config digest.
func (r *ArchiveResolver) cacheKey(ctx context.Context) (string, error) {
	f, err := openArchive(r.path, r.snapshot)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	hash.Write([]byte("layerx-archive-v1\x00"))
	if _, err := copyCtx(ctx, hash, f); err != nil {
		return "", err
	}
	if err := checkArchiveSnapshot(f, r.snapshot); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

func (r *ArchiveResolver) NewExtractor() Extractor {
	return &ArchiveExtractor{path: r.path, snapshot: r.snapshot}
}

type ArchiveExtractor struct {
	path     string
	snapshot os.FileInfo
}

// Extract is provided for interface completeness. The TUI uses
// ExtractFromLayer; full-image extract via container-create has no archive
// equivalent, so we route to the layer-walk over all layers.
func (e *ArchiveExtractor) Extract(ctx context.Context, imageRef string, filePath string) (*FileContent, error) {
	n, err := e.layerCount()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("archive has no layers")
	}
	return e.ExtractFromLayer(ctx, imageRef, filePath, n-1)
}

func (e *ArchiveExtractor) ExtractRaw(ctx context.Context, imageRef string, filePath string) ([]byte, error) {
	n, err := e.layerCount()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("archive has no layers")
	}
	return e.ExtractRawFromLayer(ctx, imageRef, filePath, n-1)
}

// layerCount opens the archive and reads only the manifest to discover how
// many layers it has. Cheaper than loadLayerTars when the caller just needs
// the count to compute a cursor.
func (e *ArchiveExtractor) layerCount() (int, error) {
	f, err := openArchive(e.path, e.snapshot)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	metadata, err := readImageArchiveMetadata(f)
	if err != nil {
		return 0, &ErrInvalidArchive{Path: e.path, Cause: err}
	}
	return len(metadata.manifest.Layers), nil
}

// ExtractFromLayer mirrors DockerExtractor.ExtractFromLayer: walk back from
// layerCursor toward layer 0, return the file from the most recent layer
// whose tar contains it as a regular entry, or surface a typed whiteout /
// non-regular error if encountered first.
func (e *ArchiveExtractor) ExtractFromLayer(ctx context.Context, imageRef string, filePath string, layerCursor int) (*FileContent, error) {
	if layerCursor < 0 {
		return nil, fmt.Errorf("invalid layer index %d", layerCursor)
	}
	layerPaths, load, archive, err := e.loadLayerSource(ctx, layerCursor+1)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	if layerCursor >= len(layerPaths) {
		return nil, fmt.Errorf("layer index %d out of range (have %d)", layerCursor, len(layerPaths))
	}

	cleanPath := cleanTarPath(filePath)
	if cleanPath == "" {
		return nil, fmt.Errorf("invalid file path: %s", filePath)
	}

	data, err := walkBackForFile(layerPaths, load, cleanPath, filePath, layerCursor)
	if err != nil {
		return nil, err
	}
	return processContent(filePath, data, int64(len(data))), nil
}

func (e *ArchiveExtractor) ExtractRawFromLayer(ctx context.Context, imageRef string, filePath string, layerCursor int) ([]byte, error) {
	if layerCursor < 0 {
		return nil, fmt.Errorf("invalid layer index %d", layerCursor)
	}
	layerPaths, load, archive, err := e.loadLayerSource(ctx, layerCursor+1)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	if layerCursor >= len(layerPaths) {
		return nil, fmt.Errorf("layer index %d out of range (have %d)", layerCursor, len(layerPaths))
	}

	cleanPath := cleanTarPath(filePath)
	if cleanPath == "" {
		return nil, fmt.Errorf("invalid file path: %s", filePath)
	}

	return walkBackForFile(layerPaths, load, cleanPath, filePath, layerCursor)
}

func (e *ArchiveExtractor) ExtractBoundedFromLayer(ctx context.Context, imageRef, filePath string, layerCursor int, maxBytes int64) ([]byte, error) {
	if layerCursor < 0 || maxBytes < 0 || maxBytes > MaxSaveSize {
		return nil, fmt.Errorf("invalid bounded extraction request")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	layerPaths, load, archive, err := e.loadLayerSource(ctx, layerCursor+1)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if layerCursor >= len(layerPaths) {
		return nil, fmt.Errorf("layer index %d out of range (have %d)", layerCursor, len(layerPaths))
	}
	cleanPath := cleanTarPath(filePath)
	if cleanPath == "" {
		return nil, fmt.Errorf("invalid file path: %s", filePath)
	}
	data, err := walkBackForFileBounded(ctx, layerPaths, load, cleanPath, filePath, layerCursor, maxBytes)
	if err != nil {
		return nil, err
	}
	if err := checkArchiveSnapshot(archive, e.snapshot); err != nil {
		return nil, err
	}
	return data, nil
}

// loadLayerSource opens the archive and returns the manifest's Layers slice
// and a lazy blob loader scoped to the first maxLayers entries. The caller
// must close the returned archive after using the loader.
//
// Layers are streamed, so peak heap is bounded by the requested file rather
// than the layer size. maxLayers must be > 0 — Extract / ExtractRaw
// discover the layer count via layerCount() first so they never need an
// "all layers" sentinel.
func (e *ArchiveExtractor) loadLayerSource(ctx context.Context, maxLayers int) (layerPaths []string, load blobLoader, archive *os.File, err error) {
	if maxLayers <= 0 {
		return nil, nil, nil, fmt.Errorf("loadLayerSource: maxLayers must be > 0, got %d", maxLayers)
	}
	f, err := openArchive(e.path, e.snapshot)
	if err != nil {
		return nil, nil, nil, err
	}
	metadata, err := readImageArchiveMetadataContext(ctx, f, nil)
	if err != nil {
		_ = f.Close()
		return nil, nil, nil, &ErrInvalidArchive{Path: e.path, Cause: err}
	}

	layerPaths = metadata.manifest.Layers

	keepCount := min(maxLayers, len(layerPaths))
	keep := make(map[string]struct{}, keepCount)
	for _, p := range layerPaths[:keepCount] {
		keep[p] = struct{}{}
	}

	load = func(name string) (io.Reader, error) {
		if _, ok := keep[name]; !ok {
			return nil, nil
		}
		size, present := metadata.headers[name]
		if !present {
			return nil, nil
		}
		if size > MaxLayerBlobSize {
			return nil, &ErrInvalidArchive{Path: e.path, Cause: fmt.Errorf("layer blob %s too large: %d bytes (limit %d)", name, size, MaxLayerBlobSize)}
		}
		data, err := openLayerBlobFromSpool(ctx, f, name)
		if err != nil {
			return nil, &ErrInvalidArchive{Path: e.path, Cause: err}
		}
		return data, nil
	}
	return layerPaths, load, f, nil
}
