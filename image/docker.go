package image

import (
	"archive/tar"
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/klauspost/compress/gzip"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

type Option func(*DockerResolver)

func WithClient(cli client.APIClient) Option {
	return func(r *DockerResolver) { r.cli = cli }
}

// WithPlatform pins the resolver to a specific image variant for
// multi-platform images. nil (or unset) means "use the daemon's default
// platform", which is the historical behaviour.
//
// The platform flows into ImagePull (so the right manifest is fetched on a
// cold pull), ImageSave (so only the requested variant is exported on a
// multi-platform image store), and ImageInspect (to check local availability
// and select the cache identity). Platform-scoped save works from API 1.48,
// one version earlier than platform-scoped inspect.
func WithPlatform(p *ocispec.Platform) Option {
	return func(r *DockerResolver) { r.platform = p }
}

// WithEngineTag records the engine label ("docker" / "podman") for use
// in error messages the resolver emits. Empty is fine — friendly
// renderers fall back to a generic "container engine" phrase when the
// tag is missing. This is context, NOT dispatch: the resolver still
// talks to whatever Docker Engine REST API the client is pointed at.
func WithEngineTag(name string) Option {
	return func(r *DockerResolver) { r.engine = name }
}

// WithHostTag records the daemon URL for use in error messages. Kept
// separate from the moby-client's own host because the client resolves
// its host from DOCKER_HOST via FromEnv when NewDockerResolver is used
// without an explicit host; the resolver otherwise has no way to
// recover that string for a user-facing message.
func WithHostTag(host string) Option {
	return func(r *DockerResolver) { r.host = host }
}

type DockerResolver struct {
	pinMu    sync.Mutex
	pin      dockerImagePin
	cli      client.APIClient
	platform *ocispec.Platform
	// engine is the layerx --engine label ("docker" / "podman" / "") for
	// user-facing error messages. See WithEngineTag; the field affects
	// only Error() text, never dispatch.
	engine string
	// host is the daemon URL for user-facing error messages. See
	// WithHostTag; empty means "resolver was constructed via FromEnv and
	// does not know the host string".
	host string
}

type dockerImagePin struct {
	digest    string
	exportRef string
	saveOpts  []client.ImageSaveOption
}

func NewDockerResolver(opts ...Option) (Resolver, error) {
	r := &DockerResolver{}
	for _, opt := range opts {
		opt(r)
	}
	if r.cli == nil {
		// API-version negotiation is on by default in moby/moby/client;
		// previously this used client.WithAPIVersionNegotiation, now a
		// deprecated no-op. Do NOT pin a version with WithVersion — that
		// disables negotiation and breaks on Docker Engine upgrades.
		cli, err := client.New(client.FromEnv)
		if err != nil {
			return nil, fmt.Errorf("cannot connect to %s: %w", r.engineLabel(), err)
		}
		r.cli = cli
	}
	return r, nil
}

func NewDockerResolverWithHost(host string, opts ...Option) (Resolver, error) {
	r := &DockerResolver{}
	for _, opt := range opts {
		opt(r)
	}
	// Auto-tag the host so ErrDaemonNotRunning carries the target URL
	// even when callers forget to pass WithHostTag. Explicit WithHostTag
	// still wins because Options apply in order above and the guard
	// below only fills a zero value.
	if r.host == "" {
		r.host = host
	}
	if r.cli == nil {
		cli, err := client.New(client.FromEnv, client.WithHost(host))
		if err != nil {
			return nil, fmt.Errorf("cannot connect to %s daemon at %s: %w", r.engineLabel(), host, err)
		}
		r.cli = cli
	}
	return r, nil
}

func (r *DockerResolver) engineLabel() string {
	if r.engine == "" {
		return "container engine"
	}
	return r.engine
}

// daemonErr wraps a moby-client transport failure in ErrDaemonNotRunning
// with the resolver's engine and host tags attached. Every call site that
// previously constructed &ErrDaemonNotRunning{Cause: err} inline now goes
// through this helper so a Podman-configured resolver never surfaces a
// "Docker daemon" message.
func (r *DockerResolver) daemonErr(cause error) *ErrDaemonNotRunning {
	return &ErrDaemonNotRunning{
		Engine: r.engine,
		Host:   r.host,
		Cause:  cause,
	}
}

// Inspect returns lightweight image metadata without exporting the full tar.
// It does not pull the image — if the image is not local, it returns an error.
func (r *DockerResolver) Inspect(ctx context.Context, imageRef string) (*ImageMeta, error) {
	_, inspect, err := r.inspectImage(ctx, imageRef)
	if err != nil {
		return nil, r.inspectError(imageRef, err)
	}
	return &ImageMeta{Size: inspect.Size, Platform: (imageConfig{OS: inspect.Os, Architecture: inspect.Architecture, Variant: inspect.Variant}).platformName()}, nil
}

// ImageID returns the image content digest from the Docker daemon. It does
// not pull; the caller is expected to ensure the image is local first
// (AnalyzeWithProgress does this).
func (r *DockerResolver) ImageID(ctx context.Context, imageRef string) (string, error) {
	pin, err := r.pinImage(ctx, imageRef)
	return pin.digest, err
}

func (r *DockerResolver) pinImage(ctx context.Context, imageRef string) (dockerImagePin, error) {
	exportRef, inspect, err := r.inspectImage(ctx, imageRef)
	if err != nil {
		return dockerImagePin{}, r.inspectError(imageRef, err)
	}
	// The default cache must not reuse an analysis of a foreign variant and
	// bypass the native-platform pull in ResolveWithProgress. An explicit
	// image ID, however, identifies that exact image regardless of host arch.
	if r.platform == nil && !isImageDigestRef(imageRef) {
		native := r.daemonPlatform(ctx)
		if !PlatformsEqual(native, inspectedPlatform(inspect)) {
			return dockerImagePin{}, fmt.Errorf("image %s has local platform %s, expected daemon platform %s",
				imageRef, FormatPlatform(inspectedPlatform(inspect)), FormatPlatform(native))
		}
	}
	pin := dockerImagePin{digest: inspect.ID, exportRef: exportRef, saveOpts: r.imageSaveOpts(ctx, imageRef)}
	r.pinMu.Lock()
	r.pin = pin
	r.pinMu.Unlock()
	return pin, nil
}

func (r *DockerResolver) inspectError(imageRef string, err error) error {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case isImageInspectNotFound(err):
		return &ErrImageNotFound{Ref: imageRef, Cause: err}
	case isDaemonUnreachable(err):
		return r.daemonErr(err)
	default:
		return fmt.Errorf("failed to inspect image %s: %w", imageRef, err)
	}
}

func inspectedPlatform(inspect client.ImageInspectResult) *ocispec.Platform {
	return &ocispec.Platform{OS: inspect.Os, Architecture: inspect.Architecture, Variant: inspect.Variant}
}

// inspectImage resolves the exportable parent before selecting a variant.
// A containerd store may report a child manifest ID for scoped inspect,
// while ImageSave resolves only the image record's top-level ID.
func (r *DockerResolver) inspectImage(ctx context.Context, imageRef string) (string, client.ImageInspectResult, error) {
	parent, err := r.cli.ImageInspect(ctx, imageRef)
	if err != nil {
		return "", parent, err
	}
	exportRef := parent.ID
	if exportRef == "" {
		exportRef = imageRef
	}
	if r.platform == nil {
		return exportRef, parent, nil
	}
	if !versions.LessThan(r.cli.ClientVersion(), "1.49") {
		selected, err := r.cli.ImageInspect(ctx, exportRef, client.ImageInspectWithPlatform(r.platform))
		if err != nil || r.matchesPlatform(inspectedPlatform(selected)) {
			return exportRef, selected, err
		}
	} else if !versions.LessThan(r.cli.ClientVersion(), "1.48") {
		// API 1.48 exposes locally available variants through the manifest
		// list and still accepts a platform on ImageSave.
		details, err := r.cli.ImageInspect(ctx, exportRef, client.ImageInspectWithManifests(true))
		if err != nil {
			return exportRef, details, err
		}
		for _, manifest := range details.Manifests {
			if !manifest.Available || manifest.ImageData == nil {
				continue
			}
			platform := &manifest.ImageData.Platform
			if !r.matchesPlatform(platform) {
				continue
			}
			// Use the parent identity. ImageSave selects the best matching
			// manifest, and a request may match several compatible variants.
			details.ID = parent.ID
			details.Os, details.Architecture, details.Variant = platform.OS, platform.Architecture, r.platform.Variant
			details.Size = manifest.Size.Total
			return exportRef, details, nil
		}
		if len(details.Manifests) == 0 && r.matchesPlatform(inspectedPlatform(parent)) {
			return exportRef, parent, nil
		}
	} else if r.matchesPlatform(inspectedPlatform(parent)) {
		return exportRef, parent, nil
	}
	return exportRef, client.ImageInspectResult{}, &ErrPlatformNotInImage{
		Ref: imageRef, Requested: FormatPlatform(r.platform),
	}
}

func (r *DockerResolver) matchesPlatform(platform *ocispec.Platform) bool {
	return platform.OS != "" && platform.Architecture != "" && PlatformsEqual(r.platform, platform)
}

func (r *DockerResolver) NewExtractor() Extractor {
	r.pinMu.Lock()
	pin := r.pin
	r.pinMu.Unlock()
	return &DockerExtractor{cli: r.cli, saveArgs: func(ctx context.Context, imageRef string) (string, []client.ImageSaveOption) {
		if pin.digest != "" && imageRef == pin.digest {
			return pin.exportRef, pin.saveOpts
		}
		return imageRef, r.imageSaveOpts(ctx, imageRef)
	}}
}

func (r *DockerResolver) Resolve(ctx context.Context, imageRef string) ([]Layer, error) {
	return r.ResolveWithProgress(ctx, imageRef, nil)
}

func (r *DockerResolver) ResolveWithProgress(ctx context.Context, imageRef string, progress chan<- ProgressEvent) ([]Layer, error) {
	if err := r.ensureImageWithProgress(ctx, imageRef, progress); err != nil {
		return nil, err
	}
	// Export an immutable daemon identity. Containerd stores can identify images
	// by manifest/index digest, while the archive config has a different digest.
	// Pinning before export also prevents a concurrent retag from changing bytes.
	pin, err := r.pinImage(ctx, imageRef)
	if err != nil {
		return nil, err
	}

	emitProgress(progress, ProgressEvent{Phase: PhaseExporting})

	rc, err := r.cli.ImageSave(ctx, []string{pin.exportRef}, pin.saveOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to export image %s: %w", imageRef, err)
	}
	defer rc.Close()

	emitProgress(progress, ProgressEvent{Phase: PhaseParsing})

	layers, err := parseLayers(ctx, rc)
	if err != nil {
		return nil, err
	}
	if pin.digest != "" {
		for i := range layers {
			layers[i].imageID = pin.digest
		}
	}
	return layers, nil
}

// imageSaveOpts keeps analysis and layer extraction on the same platform.
func (r *DockerResolver) imageSaveOpts(ctx context.Context, imageRef string) []client.ImageSaveOption {
	// Bare image IDs refer to an exact local image, which may intentionally
	// be non-native. Do not replace that choice with the daemon's platform.
	if r.platform == nil && isImageDigestRef(imageRef) {
		return nil
	}
	return r.saveOpts(ctx)
}

// saveOpts builds the per-call ImageSaveOption slice, scoping the export
// to a single platform when supported. A pinned --platform is used
// directly. When it is not set, daemonPlatform queries the daemon's
// native OS/arch so the export is still scoped to one variant.
//
// Without a platform filter, ImageSave on a containerd-store daemon (Docker
// 25+ / Rancher Desktop) attempts to export the full OCI manifest index.
// If a non-native variant was pulled first and some blobs for the native
// platform are absent, the daemon errors with "unable to create manifests
// file: NotFound: content digest …: not found". Scoping to the native
// platform avoids this.
//
// For an inferred platform, Info failure or an API version below 1.48
// preserves the historic unscoped save. Explicit --platform requests still
// surface the SDK's version error rather than silently ignoring the pin.
func (r *DockerResolver) saveOpts(ctx context.Context) []client.ImageSaveOption {
	p := r.platform
	if p == nil {
		p = r.daemonPlatform(ctx)
		// Info triggers API negotiation; inspect ClientVersion only afterward.
		if p != nil && versions.LessThan(r.cli.ClientVersion(), "1.48") {
			return nil
		}
	}
	if p == nil {
		return nil
	}
	return []client.ImageSaveOption{
		client.ImageSaveWithPlatforms(*p),
	}
}

// daemonPlatform queries the daemon's native OS and architecture via Info.
// Returns nil on any error so callers can fall back to unscoped behaviour.
//
// Info.Architecture returns the kernel name (e.g. "x86_64", "aarch64") which
// must be mapped to the OCI canonical name ("amd64", "arm64") before being
// used as a platform filter. The client passes the value verbatim to the
// daemon; sending "x86_64" would silently fail to match "amd64" manifests.
func (r *DockerResolver) daemonPlatform(ctx context.Context) *ocispec.Platform {
	result, err := r.cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return nil
	}
	info := result.Info
	if info.OSType == "" || info.Architecture == "" {
		return nil
	}
	arch, variant := normalizeArch(info.Architecture)
	return &ocispec.Platform{OS: info.OSType, Architecture: arch, Variant: variant}
}

// normalizeArch converts a kernel architecture name (from uname -m / Docker
// Info.Architecture) to the OCI canonical architecture and variant.
// Unknown names are returned unchanged — the daemon may accept them or not.
func normalizeArch(kernelArch string) (arch, variant string) {
	switch kernelArch {
	case "x86_64":
		return "amd64", ""
	case "aarch64":
		return "arm64", ""
	case "armv7l":
		return "arm", "v7"
	case "armv6l":
		return "arm", "v6"
	default:
		return kernelArch, ""
	}
}

// ensureImageWithProgress checks if the image exists locally; if not, pulls it with progress.
func (r *DockerResolver) ensureImageWithProgress(ctx context.Context, imageRef string, progress chan<- ProgressEvent) error {
	digestRef := isImageDigestRef(imageRef)
	if digestRef || r.platform != nil {
		_, _, err := r.inspectImage(ctx, imageRef)
		if err == nil {
			return nil
		}
		if digestRef || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || isDaemonUnreachable(err) {
			return r.inspectError(imageRef, err)
		}
		// Tags can be pulled to make a missing local variant available.
	}
	var native *ocispec.Platform
	if r.platform == nil {
		native = r.daemonPlatform(ctx)
		f := make(client.Filters).Add("reference", imageRef)
		result, err := r.cli.ImageList(ctx, client.ImageListOptions{Filters: f})
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return r.daemonErr(err)
		}
		if len(result.Items) > 0 {
			if native == nil {
				return nil // Best effort: preserve local reuse when Info is unavailable.
			}
			// A tag can be local with only a foreign variant cached. Check
			// the actual image before allowing it to satisfy a native request.
			// Unfiltered inspect also works before API 1.49.
			inspect, err := r.cli.ImageInspect(ctx, imageRef)
			if err == nil && PlatformsEqual(native, inspectedPlatform(inspect)) {
				return nil
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			if err != nil && !isImageInspectNotFound(err) {
				if isDaemonUnreachable(err) {
					return r.daemonErr(err)
				}
				return fmt.Errorf("failed to inspect image %s: %w", imageRef, err)
			}
		}
	}

	emitProgress(progress, ProgressEvent{Phase: PhasePulling})

	pullOpts := r.pullOpts(ctx, imageRef)
	if native != nil {
		pullOpts.Platforms = []ocispec.Platform{*native}
	}
	rc, err := r.cli.ImagePull(ctx, imageRef, pullOpts)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		// Platform-mismatch must be checked before the image-not-found
		// classifier: the daemon's "no matching manifest for X in the
		// manifest list entries" message contains the substring "manifest
		// for ", which isImageNotFoundMessage also matches. Without this
		// ordering, a bad --platform on a containerd image store (where
		// a requested variant is not locally available) is
		// reported as "image not found" instead of "platform not found".
		if isPlatformPullFailure(err.Error()) {
			return r.classifyPlatformMissing(ctx, imageRef, err)
		}
		if isImageNotFoundMessage(err.Error()) {
			return r.classifyPullNotFound(ctx, imageRef, err)
		}
		return &ErrPullFailed{Ref: imageRef, Cause: err}
	}
	defer rc.Close()

	if err := r.streamPullProgress(ctx, rc, progress); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if isPlatformPullFailure(err.Error()) {
			return r.classifyPlatformMissing(ctx, imageRef, err)
		}
		if isImageNotFoundMessage(err.Error()) {
			return r.classifyPullNotFound(ctx, imageRef, err)
		}
		return &ErrPullFailed{Ref: imageRef, Cause: err}
	}
	return nil
}

func (r *DockerResolver) pullOpts(ctx context.Context, imageRef string) client.ImagePullOptions {
	opts := client.ImagePullOptions{}
	if r.platform != nil {
		opts.Platforms = []ocispec.Platform{*r.platform}
	}
	if auth, err := resolveRegistryAuth(ctx, registryHostFrom(imageRef)); err == nil && auth != "" {
		opts.RegistryAuth = auth
	}
	return opts
}

// classifyPullNotFound disambiguates a "not found" pull error: the image
// reference itself doesn't exist (returned as ErrImageNotFound, the historic
// behaviour), versus the image exists but lacks the requested platform
// variant (returned as ErrPlatformNotInImage with an Available list when we
// can recover one). Without --platform pinned, every "not found" stays
// ErrImageNotFound so the new branch cannot regress existing callers.
func (r *DockerResolver) classifyPullNotFound(ctx context.Context, imageRef string, cause error) error {
	if r.platform == nil {
		return &ErrImageNotFound{Ref: imageRef, Cause: cause}
	}
	// Try a platform-less inspect to learn whether the image exists at all.
	// A fresh probe avoids depending on whatever state the failed pull left.
	_, inspectErr := r.cli.ImageInspect(ctx, imageRef)
	if inspectErr == nil {
		// Image is present locally without the requested platform — this is
		// the "asked for arm64 on an amd64-only image" case.
		return r.classifyPlatformMissing(ctx, imageRef, cause)
	}
	// If the inspect itself failed because the daemon was unreachable, surface
	// that as an infrastructure error rather than silently mislabelling it as
	// "image not found". A briefly-unreachable daemon is not the same as a
	// missing image and should not produce a misleading ErrImageNotFound.
	if isDaemonUnreachable(inspectErr) {
		return r.daemonErr(inspectErr)
	}
	return &ErrImageNotFound{Ref: imageRef, Cause: cause}
}

// classifyPlatformMissing builds ErrPlatformNotInImage with a best-effort
// list of available platforms. A daemon that supports the multi-platform
// image store (Docker 25+ with containerd snapshotter) returns a Manifests
// array on inspect when asked; older daemons do not, so Available is left
// empty and the error renders as the terse "platform X not found".
func (r *DockerResolver) classifyPlatformMissing(ctx context.Context, imageRef string, cause error) error {
	requested := FormatPlatform(r.platform)
	if requested == "" {
		// The platform pin became empty between the request and the error.
		// Don't lie about which platform was asked for; surface the cause.
		return &ErrPullFailed{Ref: imageRef, Cause: cause}
	}
	return &ErrPlatformNotInImage{
		Ref:       imageRef,
		Requested: requested,
		Available: r.enumeratePlatforms(ctx, imageRef),
	}
}

// enumeratePlatforms reads the multi-platform manifest list for imageRef and
// returns the available "os/arch[/variant]" strings in declaration order.
// Best-effort context for an error message: returns nil on any inspect failure
// or when the daemon does not expose a Manifests array (legacy image store).
// We deliberately do NOT synthesise a single-platform list from the locally-
// cached variant — that would imply layerx knows what platforms the image
// carries when it really only knows what was already pulled, and a
// registry/manifest probe is out of scope for the current build.
func (r *DockerResolver) enumeratePlatforms(ctx context.Context, imageRef string) []string {
	inspect, err := r.cli.ImageInspect(ctx, imageRef, client.ImageInspectWithManifests(true))
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range inspect.Manifests {
		if m.ImageData == nil {
			continue
		}
		s := FormatPlatform(&m.ImageData.Platform)
		if s == "" {
			continue
		}
		out = append(out, s)
	}
	return out
}

// isPlatformPullFailure matches the daemon-side phrases that mean "the
// requested platform is not available in this image". The Docker daemon
// surfaces this as a streaming errorDetail event during pull — separate
// from the registry-level "manifest unknown" / "not found" set covered
// by isImageNotFoundMessage.
func isPlatformPullFailure(s string) bool {
	s = strings.ToLower(s)
	for _, needle := range []string{
		"no matching manifest",
		"image does not exist for the requested platform",
		"platform mismatch",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

// isImageDigestRef reports whether ref is a content-addressable image
// identifier (sha256:<64hex>) rather than a name/tag. The Docker reference
// filter does not match content digests, so callers must use ImageInspect
// directly for IDs. Validating the hex tail prevents a malformed ref that
// happens to start with "sha256:" from silently bypassing the normal path.
func isImageDigestRef(ref string) bool {
	const prefix = "sha256:"
	if !strings.HasPrefix(ref, prefix) {
		return false
	}
	hex := ref[len(prefix):]
	if len(hex) != 64 {
		return false
	}
	for _, c := range hex {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

// streamPullProgress reads JSON pull events and sends progress updates.
// Returns an error if the stream reports a transport-level failure (decode
// error, daemon hang-up) or an in-band errorDetail event (auth failure,
// "manifest not found", registry 5xx). The Docker daemon returns HTTP 200
// for /images/create even when the pull fails, encoding the failure as an
// inline JSON errorDetail message — so the in-band check is required to
// avoid reporting a failed pull as success.
//
// progress may be nil; in that case the stream is still consumed and the
// errorDetail check still runs, but no progress events are emitted.
func (r *DockerResolver) streamPullProgress(ctx context.Context, rc client.ImagePullResponse, progress chan<- ProgressEvent) error {
	type layerProgress struct {
		current int64
		total   int64
		done    bool
	}
	layers := make(map[string]*layerProgress)

	for msg, err := range rc.JSONMessages(ctx) {
		if err != nil {
			return err
		}
		// In-band failure (auth, manifest-not-found, registry 5xx): the
		// daemon returns HTTP 200 and encodes the failure as an
		// errorDetail JSON message. Surface as a real error rather than
		// reporting the pull as success. When errorDetail.Message is
		// empty, fall back to the daemon-supplied Code and Status
		// (e.g. Code=401 with Status="Pulling from private/foo") so the
		// user gets some diagnostic content even on registries that
		// emit terse error events.
		if msg.Error != nil {
			if msg.Error.Message != "" {
				return errors.New(msg.Error.Message)
			}
			parts := []string{"pull failed"}
			if msg.Error.Code != 0 {
				parts = append(parts, fmt.Sprintf("registry error code %d", msg.Error.Code))
			}
			if msg.Status != "" {
				parts = append(parts, "last status: "+msg.Status)
			}
			if len(parts) == 1 {
				parts = append(parts, "registry returned an empty error")
			}
			return errors.New(strings.Join(parts, "; "))
		}
		if msg.ID == "" {
			continue
		}

		// progress==nil callers (CI, JSON export) only need the
		// errorDetail check above. Skip the per-layer bookkeeping below
		// — pre-diff, those callers used io.Copy(io.Discard) and avoided
		// the work entirely; preserve that for chatty large pulls.
		if progress == nil {
			continue
		}

		lp, exists := layers[msg.ID]
		if !exists {
			lp = &layerProgress{}
			layers[msg.ID] = lp
		}

		switch msg.Status {
		case "Download complete", "Pull complete":
			lp.done = true
			if lp.total > 0 {
				lp.current = lp.total
			}
		case "Downloading":
			if msg.Progress != nil {
				lp.current = msg.Progress.Current
				lp.total = msg.Progress.Total
			}
		}

		var totalBytes, currentBytes int64
		done := 0
		for _, l := range layers {
			currentBytes += l.current
			totalBytes += l.total
			if l.done {
				done++
			}
		}

		emitProgress(progress, ProgressEvent{
			Phase:       PhasePulling,
			LayersDone:  done,
			LayersTotal: len(layers),
			BytesCurr:   currentBytes,
			BytesTotal:  totalBytes,
		})
	}
	return nil
}

// parseLayers reads a Docker image tar archive and returns the layer list
// with ID, Size, Command, and Tree populated.
// Supports both legacy Docker format (config as <sha>.json at root) and
// OCI format (config as blobs/sha256/<digest>).
//
// Memory bound: the input stream is spooled to a temp file, then walked in
// two passes. Pass 1 reads small metadata (manifest.json, config). Pass 2
// streams each layer through decompress + ParseLayerTar, dropping the buffer
// before the next layer. Peak heap is bounded by the largest single layer
// rather than the sum of all blobs in the archive.
func parseLayers(ctx context.Context, r io.Reader) ([]Layer, error) {
	spool, err := os.CreateTemp("", "layerx-resolve-*.tar")
	if err != nil {
		return nil, &ErrArchiveInfra{Op: "creating temp spool", Cause: err}
	}
	spoolPath := spool.Name()
	defer os.Remove(spoolPath)
	defer spool.Close()

	if _, err := spoolFromDaemon(ctx, spool, r); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, &ErrArchiveInfra{Op: "spooling image archive", Cause: err}
	}

	metadata, err := readImageArchiveMetadataContext(ctx, spool, nil)
	if err != nil {
		return nil, err
	}
	return parseLayersFromManifest(ctx, spool, metadata.manifest, metadata.headers, metadata.rootJSON)
}

type imageArchiveMetadata struct {
	manifest      dockerManifest
	manifestCount int
	rootJSON      map[string][]byte
	headers       map[string]int64
}

// readImageArchiveMetadata gives analysis, metadata, and extraction the same
// first-image selection for Docker-save and standalone OCI layout archives.
func readImageArchiveMetadata(spool *os.File) (*imageArchiveMetadata, error) {
	return readImageArchiveMetadataContext(context.Background(), spool, nil)
}

func readImageArchiveMetadataContext(ctx context.Context, spool *os.File, offsets map[string]int64) (*imageArchiveMetadata, error) {
	duplicates := make(map[string]bool)
	manifestData, rootJSON, headers, err := scanArchiveMetadata(ctx, spool, offsets, duplicates)
	if err != nil {
		return nil, err
	}
	metadata := &imageArchiveMetadata{rootJSON: rootJSON, headers: headers}
	// Analysis and previews must never choose different physical copies.
	// Multiple manifest references to one physical layer are valid.
	if duplicates["manifest.json"] || (manifestData == nil && duplicates["index.json"]) {
		return nil, fmt.Errorf("duplicate image manifest or index")
	}
	if manifestData != nil {
		var manifests []dockerManifest
		if err := json.Unmarshal(manifestData, &manifests); err != nil {
			return nil, fmt.Errorf("invalid image archive: cannot parse manifest: %w", err)
		}
		if len(manifests) == 0 {
			return nil, fmt.Errorf("invalid image archive: empty manifest")
		}
		metadata.manifest, metadata.manifestCount = manifests[0], len(manifests)
	} else {
		manifest, count, err := ociIndexToDockerManifest(rootJSON, spool, duplicates)
		if err != nil {
			return nil, fmt.Errorf("invalid image archive: OCI index fallback failed: %w", err)
		}
		if manifest == nil {
			return nil, fmt.Errorf("invalid image archive: manifest.json not found")
		}
		metadata.manifest, metadata.manifestCount = *manifest, count
	}
	if duplicates[metadata.manifest.Config] {
		return nil, fmt.Errorf("duplicate config blob %q", metadata.manifest.Config)
	}
	for _, name := range metadata.manifest.Layers {
		if duplicates[name] {
			return nil, fmt.Errorf("duplicate layer blob %q", name)
		}
	}
	return metadata, nil
}

const archiveReadBufferSize = 1 << 20 // Reduce small reads during archive scans.

// parseLayersFromManifest resolves config and layer trees from a dockerManifest,
// using the pre-built header-size map and any root-level JSON already in rootJSON.
// Both the Docker-manifest path and the OCI-index fallback path converge here.
func parseLayersFromManifest(ctx context.Context, spool *os.File, manifest dockerManifest, headers map[string]int64, rootJSON map[string][]byte) ([]Layer, error) {
	// Resolve config: legacy (<sha>.json at root) or OCI (blobs/sha256/...).
	configData, ok := rootJSON[manifest.Config]
	if !ok {
		var err error
		configData, err = readEntryFromSpool(spool, manifest.Config)
		if err != nil {
			return nil, fmt.Errorf("invalid image archive: config %s not found: %w", manifest.Config, err)
		}
	}

	var config imageConfig
	if err := json.Unmarshal(configData, &config); err != nil {
		return nil, fmt.Errorf("invalid image archive: cannot parse config: %w", err)
	}

	if ids := config.RootFS.DiffIDs; ids != nil && len(ids) != len(manifest.Layers) {
		return nil, fmt.Errorf("config declares %d diff_ids for %d layers", len(ids), len(manifest.Layers))
	}
	var commands []string
	for _, entry := range config.History {
		if !entry.EmptyLayer {
			commands = append(commands, entry.CreatedBy)
		}
	}

	layers := make([]Layer, len(manifest.Layers))
	imageID := fmt.Sprintf("sha256:%x", sha256.Sum256(configData))
	for i, layerPath := range manifest.Layers {
		layers[i] = Layer{
			imageID:  imageID,
			Index:    i,
			ID:       extractShortID(layerPath),
			Size:     headers[layerPath],
			Platform: config.platformName(),
		}
		if i < len(commands) {
			layers[i].Command = commands[i]
		}
	}

	// Pass 2: stream each layer one at a time. tar.Reader is an io.Reader
	// bounded to the current entry, so wrapping it with the streaming
	// gzip-detector lets ParseLayerTar consume the layer without buffering
	// the full compressed blob. Peak heap = the FileTree of the layer being
	// parsed, not the gzip bytes feeding it.
	//
	// keep maps blob path → all layer indices that reference it. docker save
	// deduplicates identical layers by pointing multiple manifest entries at
	// the same blob path, so a path may appear more than once. Keying by index
	// alone misses duplicates; keying by path alone loses all but the last
	// index. Parse the blob once and fan the result out to every referencing
	// index.
	keep := make(map[string][]int, len(manifest.Layers))
	for i, p := range manifest.Layers {
		keep[p] = append(keep[p], i)
	}

	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek spool: %w", err)
	}
	tr := tar.NewReader(bufio.NewReaderSize(spool, archiveReadBufferSize))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading image archive: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		indices, want := keep[hdr.Name]
		if !want {
			continue
		}
		dec, err := decompressIfGzipStream(tr)
		if err != nil {
			return nil, fmt.Errorf("decompressing layer %s: %w", hdr.Name, err)
		}
		// Cap the decompressed body. tar.Reader bounds the compressed entry,
		// but a gzip bomb can expand a small blob into an arbitrarily large
		// tar. MaxLayerBlobSize matches the ceiling findFileInLayer enforces
		// on the same reader so the analysis path is as bomb-resistant as the
		// extraction path.
		counter := &layerStream{ctx: ctx, reader: io.LimitReader(dec, MaxLayerBlobSize+1), hash: sha256.New()}
		// Keep LayerX's canonical SHA-256 DiffID. Compute other declared
		// OCI hashes only when needed, in the same decompression pass.
		var extra map[string]hash.Hash
		if ids := config.RootFS.DiffIDs; ids != nil {
			for _, idx := range indices {
				algo, _, _ := strings.Cut(ids[idx], ":")
				if algo == "sha256" || extra[algo] != nil {
					continue
				}
				if extra == nil {
					extra = make(map[string]hash.Hash)
				}
				switch algo {
				case "sha384":
					extra[algo] = sha512.New384()
				case "sha512":
					extra[algo] = sha512.New()
				default:
					dec.Close()
					return nil, fmt.Errorf("unsupported diff_id algorithm %q", algo)
				}
				counter.reader = io.TeeReader(counter.reader, extra[algo])
			}
		}
		tree, parseErr := ParseLayerTar(counter)
		if parseErr == nil {
			_, parseErr = io.Copy(io.Discard, counter)
		}
		dec.Close()
		if counter.bytes > MaxLayerBlobSize {
			return nil, fmt.Errorf("layer %s exceeds uncompressed limit", hdr.Name)
		}
		if parseErr != nil {
			return nil, fmt.Errorf("parsing layer %s: %w", hdr.Name, parseErr)
		}
		for _, idx := range indices {
			layers[idx].Tree = tree
			layers[idx].UncompressedSize = counter.bytes
			layers[idx].DiffID = fmt.Sprintf("sha256:%x", counter.hash.Sum(nil))
			if ids := config.RootFS.DiffIDs; ids != nil {
				actual := layers[idx].DiffID
				algo, _, _ := strings.Cut(ids[idx], ":")
				if h := extra[algo]; h != nil {
					actual = fmt.Sprintf("%s:%x", algo, h.Sum(nil))
				}
				if ids[idx] != actual {
					return nil, fmt.Errorf("layer %d diff_id does not match config", idx)
				}
			}
		}
	}

	// Verify every manifest layer was encountered and parsed. A nil Tree means
	// the blob path was referenced in the manifest but the entry was never
	// found in the archive — reject rather than silently analyse an incomplete
	// image.
	for i, l := range layers {
		if l.Tree == nil {
			return nil, fmt.Errorf("layer %d (%s) is referenced in the manifest but absent from the archive",
				i, l.ID)
		}
	}

	return layers, nil
}

// ociIndexToDockerManifest synthesises a dockerManifest from a standalone OCI
// image layout's index.json. It reads index.json from rootJSON (pre-collected
// by scanResolveMetadata), follows the first descriptor to the OCI image
// manifest blob in the spool, and converts the OCI manifest's config and layer
// digest references to blob paths ("blobs/<alg>/<hex>") that the rest of
// parseLayers can handle identically to a Docker-format archive.
//
// The count records the index's manifest entries for the first-image warning.
// Returns a nil manifest when index.json is absent.
func ociIndexToDockerManifest(rootJSON map[string][]byte, spool *os.File, duplicates map[string]bool) (*dockerManifest, int, error) {
	indexData, ok := rootJSON["index.json"]
	if !ok {
		return nil, 0, nil
	}
	var idx ociIndex
	if err := json.Unmarshal(indexData, &idx); err != nil {
		return nil, 0, fmt.Errorf("cannot parse index.json: %w", err)
	}
	if len(idx.Manifests) == 0 {
		return nil, 0, fmt.Errorf("index.json: no manifests listed")
	}

	// Keep the historical first-image selection; --platform is a sanity check.
	manifestDesc := idx.Manifests[0]
	manifestPath := ociDigestToPath(manifestDesc.Digest)
	if manifestPath == "" {
		return nil, 0, fmt.Errorf("index.json: invalid manifest digest %q", manifestDesc.Digest)
	}

	if duplicates[manifestPath] {
		return nil, 0, fmt.Errorf("duplicate OCI manifest blob %q", manifestPath)
	}
	manifestBlob, err := readEntryFromSpool(spool, manifestPath)
	if err != nil {
		return nil, 0, fmt.Errorf("OCI manifest blob %s: %w", manifestPath, err)
	}

	var ociMan ociManifest
	if err := json.Unmarshal(manifestBlob, &ociMan); err != nil {
		return nil, 0, fmt.Errorf("cannot parse OCI manifest %s: %w", manifestPath, err)
	}

	configPath := ociDigestToPath(ociMan.Config.Digest)
	if configPath == "" {
		return nil, 0, fmt.Errorf("OCI manifest: invalid config digest %q", ociMan.Config.Digest)
	}

	layerPaths := make([]string, 0, len(ociMan.Layers))
	for _, l := range ociMan.Layers {
		p := ociDigestToPath(l.Digest)
		if p == "" {
			return nil, 0, fmt.Errorf("OCI manifest: invalid layer digest %q", l.Digest)
		}
		layerPaths = append(layerPaths, p)
	}

	return &dockerManifest{Config: configPath, Layers: layerPaths}, len(idx.Manifests), nil
}

// scanResolveMetadata walks the spool once, returning manifest.json bytes,
// any root-level *.json blobs (legacy config payloads), and a header map of
// declared sizes for every entry. Layer / blob bodies are streamed past
// without buffering.
func scanResolveMetadata(spool *os.File) ([]byte, map[string][]byte, map[string]int64, error) {
	return scanArchiveMetadata(context.Background(), spool, nil, nil)
}

func scanArchiveMetadata(ctx context.Context, spool *os.File, offsets map[string]int64, duplicates map[string]bool) ([]byte, map[string][]byte, map[string]int64, error) {
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return nil, nil, nil, fmt.Errorf("seek spool: %w", err)
	}
	tr := tar.NewReader(archiveReadSeeker{File: spool, ctx: ctx})

	var manifestData []byte
	rootJSON := make(map[string][]byte)
	headers := make(map[string]int64)
	entries := 0

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("reading image archive: %w", err)
		}
		entries++
		if entries > MaxArchiveEntries {
			return nil, nil, nil, fmt.Errorf("invalid image archive: too many entries (limit %d)", MaxArchiveEntries)
		}
		_, duplicate := headers[hdr.Name]
		if duplicate && duplicates != nil {
			duplicates[hdr.Name] = true
		}
		headers[hdr.Name] = hdr.Size
		if offsets != nil {
			// Sparse entries have a different physical and logical layout.
			delete(offsets, hdr.Name)
			if !duplicate && hdr.Typeflag == tar.TypeReg && hdr.PAXRecords["GNU.sparse.map"] == "" && hdr.PAXRecords["GNU.sparse.major"] == "" && hdr.PAXRecords["GNU.sparse.size"] == "" {
				offset, err := spool.Seek(0, io.SeekCurrent)
				if err != nil {
					return nil, nil, nil, err
				}
				offsets[hdr.Name] = offset
			}
		}

		switch {
		case hdr.Name == "manifest.json":
			data, err := readMetadataEntry(tr, hdr.Size, hdr.Name)
			if err != nil {
				return nil, nil, nil, err
			}
			manifestData = data
		case hdr.Name == "index.json":
			// Collect index.json so the OCI fallback path in parseLayers can
			// read it without a second spool scan.
			data, err := readMetadataEntry(tr, hdr.Size, hdr.Name)
			if err != nil {
				return nil, nil, nil, err
			}
			rootJSON[hdr.Name] = data
		case strings.HasSuffix(hdr.Name, ".json") && !strings.Contains(hdr.Name, "/"):
			data, err := readMetadataEntry(tr, hdr.Size, hdr.Name)
			if err != nil {
				return nil, nil, nil, err
			}
			rootJSON[hdr.Name] = data
		default:
			// Layer/blob body — skip without buffering.
		}
	}
	return manifestData, rootJSON, headers, nil
}

type archiveReadSeeker struct {
	*os.File
	ctx context.Context
}

func (r archiveReadSeeker) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.File.Read(p)
}

// readMetadataEntry reads a small archive descriptor (manifest.json, config,
// legacy root *.json) into memory, capped at MaxMetadataSize. It fails fast
// when the tar header overstates the size and enforces the same ceiling on the
// stream in case the header understates it — a hostile archive can lie in
// either direction. name is used only for the error message.
func readMetadataEntry(tr io.Reader, declaredSize int64, name string) ([]byte, error) {
	if declaredSize > MaxMetadataSize {
		return nil, fmt.Errorf("invalid image archive: %s too large: %d bytes (limit %d)", name, declaredSize, MaxMetadataSize)
	}
	data, err := io.ReadAll(io.LimitReader(tr, MaxMetadataSize+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}
	if int64(len(data)) > MaxMetadataSize {
		return nil, fmt.Errorf("invalid image archive: %s too large: exceeds %d bytes", name, MaxMetadataSize)
	}
	return data, nil
}

func readEntryFromSpool(spool *os.File, name string) ([]byte, error) {
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek spool: %w", err)
	}
	tr := tar.NewReader(spool)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("entry not found: %s", name)
		}
		if err != nil {
			return nil, fmt.Errorf("reading image archive: %w", err)
		}
		if hdr.Name == name {
			return readMetadataEntry(tr, hdr.Size, name)
		}
	}
}

// decompressIfGzipStream peeks the first 2 bytes and gzip-wraps the stream if
// the gzip magic is present, otherwise returns the buffered reader unchanged.
// Callers must Close the returned reader.
//
// Use this for layer blobs that may be arbitrarily large (multi-GB ML model
// images): it avoids buffering the full compressed blob in memory before
// decompression.
func decompressIfGzipStream(r io.Reader) (io.ReadCloser, error) {
	br := bufio.NewReader(r)
	magic, err := br.Peek(2)
	// Peek returns io.EOF on a totally empty body and io.ErrUnexpectedEOF on
	// a 1-byte body. Both are legitimate for a tiny non-gzip layer (e.g. an
	// empty placeholder); treat them as "not gzip, just hand back the bytes".
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	if len(magic) >= 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		return gzip.NewReader(br)
	}
	return io.NopCloser(br), nil
}

type dockerManifest struct {
	Config string   `json:"Config"`
	Layers []string `json:"Layers"`
}

// ociIndex is the top-level index.json in a standalone OCI image layout.
// See https://github.com/opencontainers/image-spec/blob/v1.1.0/image-layout.md
type ociIndex struct {
	Manifests []ociDescriptor `json:"manifests"`
}

// ociManifest is an OCI image manifest blob (mediaType application/vnd.oci.image.manifest.v1+json).
type ociManifest struct {
	Config ociDescriptor   `json:"config"`
	Layers []ociDescriptor `json:"layers"`
}

// ociDescriptor references a blob by digest (e.g. "sha256:abc...").
type ociDescriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
}

// ociDigestToPath converts an OCI content digest ("sha256:abc...") to its
// blob path in the archive ("blobs/sha256/abc..."). Returns "" for any
// digest that does not contain exactly one colon.
func ociDigestToPath(digest string) string {
	i := strings.IndexByte(digest, ':')
	if i <= 0 || i == len(digest)-1 || strings.ContainsAny(digest[i+1:], ":/\\") || strings.ContainsAny(digest[:i], "/\\") {
		return ""
	}
	return "blobs/" + digest[:i] + "/" + digest[i+1:]
}

type imageConfig struct {
	RootFS struct {
		DiffIDs []string `json:"diff_ids"`
	} `json:"rootfs"`
	OS           string               `json:"os"`
	Architecture string               `json:"architecture"`
	Variant      string               `json:"variant"`
	History      []configHistoryEntry `json:"history"`
}

type configHistoryEntry struct {
	CreatedBy  string `json:"created_by"`
	EmptyLayer bool   `json:"empty_layer"`
}

func extractShortID(layerPath string) string {
	parts := strings.Split(layerPath, "/")
	var id string
	if len(parts) >= 3 && parts[0] == "blobs" {
		algo, hex := parts[1], parts[2]
		if algo == "sha256" {
			id = hex
		} else {
			// Non-sha256 OCI blob: include the algorithm so the short ID is
			// not confused with a sha256 digest.
			return algo + ":" + hex[:min(6, len(hex))]
		}
	} else {
		id = parts[0]
	}
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// isImageNotFoundMessage classifies a registry pull error as "ref does not
// exist" (vs network / auth / 5xx). Conservative substring match against the
// phrases emitted by Docker Hub, GHCR, ECR, and GCR pull paths.
//
// The bare substring "not found" is intentionally absent: it collides with
// unrelated errors such as `credential store "osxkeychain" not found`,
// `route not found`, and header-missing errors, which would misdirect the
// user to check the image name when the real cause is elsewhere. The needles
// below all reference the image, manifest, or repository unambiguously.
func isImageNotFoundMessage(s string) bool {
	s = strings.ToLower(s)
	for _, needle := range []string{
		"manifest unknown",
		"manifest for ",
		"repository does not exist",
		"pull access denied",
		"name unknown",
		"name not known",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

// isDaemonUnreachable substring-matches moby connection-failure messages.
// Substring match works on every supported transport (unix socket, Windows
// named pipe, TCP) without depending on internal SDK types.
//
// "no such file or directory" and "file does not exist" are only treated as
// daemon-unreachable when the error also references a socket or named-pipe
// path. This prevents generic filesystem errors (missing credential helper,
// missing certificate) from being misclassified as connectivity problems.
func isDaemonUnreachable(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, needle := range []string{
		"cannot connect to the docker daemon",
		"is the docker daemon running",
		"docker daemon is not running",
		"connection refused",
		"connect: permission denied",
		"error during connect",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	// "no such file or directory" / "file does not exist" are genuine
	// daemon-unreachable signals only when they appear in the context of a
	// Unix socket or Windows named-pipe path. Without that guard they fire
	// on unrelated filesystem errors (missing credential helpers, certs, etc.).
	socketMissing := strings.Contains(s, "no such file or directory") || strings.Contains(s, "file does not exist")
	hasPipePath := strings.Contains(s, ".sock") || strings.Contains(s, "/pipe/") || strings.Contains(s, "podman.sock")
	if socketMissing && hasPipePath {
		return true
	}
	return false
}

// isImageInspectNotFound matches the daemon's canonical "no such image"
// phrase. moby/moby/client v0.4.1 does not export an IsErrNotFound helper.
func isImageInspectNotFound(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "no such image")
}
