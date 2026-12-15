package image

import (
	"cmp"
	"context"
	"errors"
	"fmt"
)

type Analysis struct {
	// Digest identifies the analyzed export or cache entry, not a later tag lookup.
	Digest           string
	ImageRef         string
	Layers           []Layer
	StackedTrees     []*FileTree // per-layer delta view: filesystem changes introduced by each layer only.
	AggregatedTrees  []*FileTree // cumulative provenance view: full filesystem state from layer 0 up to each layer.
	TotalSize        int64       // stored layer blobs; retained for export compatibility
	UncompressedSize int64
	Platform         string
	efficiency       *EfficiencyResult // Precomputed for comparison-only analyses.
}

// AnalyzeOptions controls the analyze pipeline. Zero value is valid: caching
// enabled, no progress channel, default cache directory.
type AnalyzeOptions struct {
	// NoCache forces a cold resolve. The cache is still written on success
	// so the next default-mode run is a hit.
	NoCache bool

	Progress chan<- ProgressEvent

	// CacheRoot overrides CacheDir() for this call. Empty = use CacheDir().
	// Tests can also set LAYERX_CACHE_DIR; this field exists for callers
	// that want explicit control without environment.
	CacheRoot string

	// Platform is the canonical "os/arch[/variant]" string the caller
	// requested via --platform (e.g. "linux/arm64"). When non-empty it is
	// appended to the cache key so that analyses for different platforms of
	// the same image digest never share a cache entry. Empty = no platform
	// override. Docker-style resolvers supply their own pin when omitted.
	Platform    string
	compareOnly bool
}

func Analyze(ctx context.Context, resolver Resolver, imageRef string) (*Analysis, error) {
	return AnalyzeWithOptions(ctx, resolver, imageRef, AnalyzeOptions{})
}

func AnalyzeWithProgress(ctx context.Context, resolver Resolver, imageRef string, progress chan<- ProgressEvent) (*Analysis, error) {
	return AnalyzeWithOptions(ctx, resolver, imageRef, AnalyzeOptions{Progress: progress})
}

// AnalyzeWithOptions is the cache-aware entry point.
//
// Flow:
//  1. Try to obtain image content digest via Resolver.ImageID. On error
//     (e.g. image not local yet, daemon hiccup) we skip the cache lookup
//     and proceed to a cold resolve; ResolveWithProgress will pull as needed.
//  2. If !opts.NoCache and the digest is known, try loadCache. On hit we
//     skip ResolveWithProgress entirely; emit PhaseCacheLoad.
//  3. Otherwise call ResolveWithProgress (existing pull/export/parse path).
//  4. After a successful resolve, re-read ImageID and require the result
//     to match the pre-resolve digest before persisting the cache. A
//     mismatch means the tag flipped during the run (concurrent docker
//     pull) — caching either set of layers under either digest would lie.
//  5. Stack + assignNetDeltas + TotalSize, build Analysis, return.
//
// Hit and miss paths converge at step 5: the same Analysis assembly runs
// either way. ImageRef is taken from imageRef (the current arg), never from
// the envelope.
func AnalyzeWithOptions(ctx context.Context, resolver Resolver, imageRef string, opts AnalyzeOptions) (*Analysis, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if docker, ok := resolver.(*DockerResolver); ok && opts.Platform == "" {
		opts.Platform = FormatPlatform(docker.platform)
	}
	cacheRoot := opts.CacheRoot
	if cacheRoot == "" {
		root, err := cacheDir(func(message string) { emitCacheWarn(opts.Progress, message) })
		if err == nil {
			cacheRoot = root
		}
		// If CacheDir fails (very unlikely on supported OSes), proceed
		// without caching — never block the run.
	}

	var archiveKey string
	if archive, ok := resolver.(*ArchiveResolver); ok && cacheRoot != "" {
		// Bind fingerprinting and parsing to the same file snapshot.
		pinned, err := archive.pinSnapshot()
		if err != nil {
			return nil, err
		}
		resolver = pinned
		archiveKey, err = pinned.cacheKey(ctx)
		if err != nil {
			return nil, err
		}
	}
	digest, digestErr := resolver.ImageID(ctx, imageRef)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	canCache := digestErr == nil && digest != "" && cacheRoot != ""

	var (
		layers         []Layer
		fromCache      bool
		analyzedDigest string
	)
	if canCache && !opts.NoCache {
		cached, ok, loadErr := loadCacheWithPlatform(cacheRoot, cmp.Or(archiveKey, digest), opts.Platform)
		if loadErr != nil && !errors.Is(loadErr, errBadDigest) {
			emitCacheWarn(opts.Progress, fmt.Sprintf("cache load failed: %v", loadErr))
		}
		if ok {
			layers = cached
			fromCache = true
			analyzedDigest = digest
			emitProgress(opts.Progress, ProgressEvent{Phase: PhaseCacheLoad})
		}
	}

	if !fromCache {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fresh, err := resolver.ResolveWithProgress(ctx, imageRef, opts.Progress)
		if err != nil {
			return nil, err
		}
		layers = fresh
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		// Re-read ImageID after the resolve. Two reasons:
		//  1. The image may not have been local before; ResolveWithProgress
		//     has now pulled it, so the digest is observable.
		//  2. The tag's underlying digest may have flipped mid-run (a
		//     concurrent `docker pull` retagged it). If post-resolve
		//     digest disagrees with pre-resolve, we don't know which set
		//     of layers we actually exported, so refuse to cache.
		postDigest, postErr := resolver.ImageID(ctx, imageRef)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(layers) > 0 && layers[0].imageID != "" {
			analyzedDigest = layers[0].imageID
		} else if digestErr == nil && postErr == nil && digest == postDigest {
			analyzedDigest = digest
		}
		if cacheRoot != "" {
			switch {
			case postErr != nil || postDigest == "":
				// Cannot verify; skip cache write. Surface the gap so users
				// know cold cost will repeat.
				emitCacheWarn(opts.Progress, "cache write skipped: post-resolve image digest unavailable")
			case (analyzedDigest != "" && analyzedDigest != postDigest) || (digestErr == nil && postDigest != digest):
				// A later tag lookup must not authenticate a different export.
				emitCacheWarn(opts.Progress,
					"cache write skipped: image digest changed during analysis (concurrent pull?)")
			default:
				if err := saveCacheWithPlatform(cacheRoot, cmp.Or(archiveKey, postDigest), opts.Platform, imageRef, layers, opts.Progress); err != nil {
					emitCacheWarn(opts.Progress, fmt.Sprintf("cache write failed: %v", err))
				}
			}
		}
	}

	var stacked, aggregated []*FileTree
	var efficiency *EfficiencyResult
	if opts.compareOnly {
		final, score, err := compareFilesystem(ctx, layers)
		if err != nil {
			return nil, err
		}
		if final != nil {
			stacked = []*FileTree{final}
		}
		efficiency = score
	} else {
		var err error
		stacked, err = stackContext(ctx, layers)
		if err != nil {
			return nil, err
		}
		aggregated, err = aggregatedTreesContext(ctx, layers)
		if err != nil {
			return nil, err
		}
		assignNetDeltas(layers, stacked)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var totalSize, uncompressedSize int64
	var platform string
	for _, l := range layers {
		totalSize += l.Size
		uncompressedSize += l.UncompressedSize
		if l.Platform != "" {
			platform = l.Platform
		}
	}

	if len(layers) == 0 {
		if meta, err := resolver.Inspect(ctx, imageRef); err == nil && meta != nil {
			platform = meta.Platform
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Analysis{
		Digest:           analyzedDigest,
		ImageRef:         imageRef,
		Layers:           layers,
		StackedTrees:     stacked,
		AggregatedTrees:  aggregated,
		TotalSize:        totalSize,
		UncompressedSize: uncompressedSize,
		Platform:         platform,
		efficiency:       efficiency,
	}, nil
}

// emitProgress sends ev on ch, but never blocks. A caller passing an
// unbuffered or full channel just loses this event — the alternative is
// deadlocking the entire analyze pipeline.
func emitProgress(ch chan<- ProgressEvent, ev ProgressEvent) {
	if ch == nil {
		return
	}
	select {
	case ch <- ev:
	default:
	}
}

func emitCacheWarn(ch chan<- ProgressEvent, msg string) {
	emitProgress(ch, ProgressEvent{Phase: PhaseCacheWarn, Message: msg})
}
