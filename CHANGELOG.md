# Changelog

All notable changes to this project will be documented in this file.

Format based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Interactive image comparison (`compare -i`) with cancellable loading, regression and size-budget results, paired layers, sortable and filterable file changes, and bounded text differences.
- PR checklist and bug report and feature request forms, with guidance for private security reports.
- Optional image-size and growth budgets in `.layerx.yaml`, with CI baseline checks and JSON/Markdown check reports.

### Fixed
- Fix platform-pinned Docker comparisons and keep layer rows visible in short terminals.
- Keep text previews tied to the analyzed image, show equal-size text edits on request, and preserve comparison results when exiting.
- Reject archives with missing config blobs even with a warm cache, and report invalid cache directories promptly.
- Interactive Compare now explains waste and platform differences, keeps checks and layer details available in narrow terminals, and supports exact-path text comparisons without clearing filters.
- Updated to Go 1.27.4 for standard library security fixes.
- Go patch releases get their own update PRs so security fixes can land between monthly dependency updates.
- Fix shifted comparison help keys and text line endings, reduce extraction memory use, and improve Windows cache and JSON export reliability.
- Accept 1,500-line text files, reject archives with missing layers even with a warm cache, and restore the terminal on hangup.
- Keep large interactive comparisons responsive, reuse Docker exports for file previews, and make long paths and preview failures easier to inspect.
- Avoid intermittent comparison cache warnings when both images share a digest on Windows.
- Reject empty YAML size limits instead of silently skipping their checks.
- Platform-pinned checks can reuse matching locally built images without trying to pull their tags from a registry.
- Reject missing explicit config files and multi-document YAML so image checks cannot silently skip limits.
- Analyze the image produced by the current build and skip inspection for check-only builds.
- Report inspector failures with a nonzero exit, explain when a terminal or archive is missing, and label binary file sizes correctly.
- Find files in the final image with `F` and see more file content in short terminals.

### Changed
- Make comparison help clearer and scrollable, honor theme and background settings throughout, and preserve compact shortcuts, diff colors and file metadata.
- Redesign interactive comparisons with LayerX styling, a guided overview, directory hotspots, growth-ranked files, useful binary metadata and stable side-by-side text diffs.
- File browsing now offers folder navigation keys, a files-only size list, and a wider names view.
- Speed up image analysis and archive inspection, especially for larger images and slower filesystems.
- Remove unused review tooling and correct contributor release guidance.
- Size checks show budget usage and remaining space, Markdown reports include summary tables, and the viewer highlights images over budget.
- Clearer image comparisons with size and efficiency summaries, reliable shared-layer matching, ranked changes, and terminal-aware layouts.
- Upgrade Go to 1.27.3 and keep CI, security scans, and release builds aligned with the module's Go version.
- Clarify configuration defaults, rule overrides, path-rule behavior, and which commands use `.layerx.yaml`; improve starter guidance and configuration error messages.
- Remove unused archive code, strengthen parser testing, and fix recreated-file history, waste reporting, and scrolling after waste jumps.

## [v1.6.4] - 2026-10-19

### Added
- Waste explanations (`w`, then `i`) show per-file layer history, Dockerfile commands and byte attribution. `Tab` in the waste overlay switches to potential cleanup candidates for recognized apt, apk, pip, npm, Yarn and Go build caches, independently of the layer-efficiency score.

### Changed
- The TUI spells out Layer efficiency and shows Layer waste and Potential cleanup totals together. File explanations lead with plain-language summaries; prompts such as "Press i to explain waste" name the next action and fit the minimum terminal size. A 100% score means no detected redundant layer payload; it does not establish that an image is small or its live contents are necessary.
- Refined the README and demo, corrected installation and engine guidance, and documented TUI focus, pane labels and compact layouts.
- Clearer active-pane markers, quieter inactive selections, filename-preserving paths, consistent layer labels, and a steady footer. Essential metadata and hints are easier to read across the existing themes.
- Shorter command help, practical examples, and clearer configuration guidance. Build instructions now match flag handling, and compare examples preserve CI failures.
- Clearer TUI labels, consistent layer numbering, and action hints that match the current view. Keyboard help now scrolls to fit smaller terminals.

### Fixed
- Waste accounting follows the specific stored payload retained by surviving hardlinks, including chained links. Rewrites and reinstalls no longer inherit a blanket exemption from an alias to an older copy, and surviving linked payload contributes to the efficiency denominator even after the original filename is deleted.
- Waste navigation finds earlier stored copies of deleted or reinstalled paths and focuses the matching file tree when jumping from split view.
- TUI selections stay visible when scrolling, resizing, or opening and closing filters. Headers, footers, search input, and Unicode commands fit the terminal; multiline commands retain their blank lines, short split views show the active pane, and long errors can be scrolled without hiding the exit hint.
- Invalid CI options and build inspection failures now show an error; unknown cache commands no longer succeed silently. Image pull errors retain the registry's explanation.
- File viewing and extraction now use the same platform as image analysis, preventing wrong-architecture contents or export failures when inspecting multi-platform images. Compatibility with older engines and exact image IDs is preserved.

## [v1.6.3] - 2026-10-11

### Changed
- Go toolchain bumped to 1.27.2.
- Docker client library (`moby/moby/client`) updated to v0.6.2, Docker API types to v1.56.1.
- TUI libraries updated: bubbletea v2.1.0, bubbles v2.2.1, lipgloss v2.0.6.
- Container image base updated to `alpine:3.24.2` and `distroless/static-debian13`.

### Fixed
- CI now rejects incomplete path rules, build JSON exports work correctly, and JSON write failures show a clear error.
- `layerx <image>` now pulls the daemon's native platform when a tag is cached only for a different architecture, fixing export failures on containerd-store daemons (Docker Desktop / Rancher Desktop). Foreign-platform analyses cannot satisfy the default analysis cache lookup. Exports use the native platform filter on API 1.48+ and retain unfiltered saves on older APIs; native local images remain usable without pulling, and bare image IDs retain their exact image selection. Kernel architecture names from `docker info` (e.g. `x86_64` → `amd64`, `aarch64` → `arm64`) are normalised for platform selection. Explicit `--platform` behavior is unchanged.
- Analysis cache listing and pruning now work correctly when the cache root path contains bracket characters (e.g. a Windows username like `user[1]`). Previously `filepath.Glob` interpreted the brackets as a pattern and returned `ErrBadPattern`, causing `cache list` to return empty results and auto-prune to skip all entries silently.
- `cache prune` MaxBytes eviction now sorts entries by their oldest file's mtime, consistent with the TTL pass. Previously the MaxBytes sort used the newest mtime, so a multi-platform directory with a fresh default file could survive while a uniformly-older directory was evicted first.
- Standalone OCI image layout archives (`index.json` + `blobs/` without `manifest.json`) now support analysis, metadata inspection, analysis caching, and file viewing/extraction through the same manifest reader. Single-image Docker-save archives remain readable after metadata inspection. Multi-image archives warn that only the first image is analysed and advise exporting a single-image archive; `--platform` remains a sanity check. Layer IDs for non-sha256 algorithms retain an `algo:` prefix and six digest characters (e.g. `sha512:aabbcc`).
- Transient syscall errors while reading an analysis cache preserve the cached file instead of treating it as corrupt. An unreachable daemon during a platform-specific pull's follow-up probe now surfaces the daemon error rather than "image not found".
- `layerx build` respects `--` when looking for a user-supplied `--iidfile` and inserts its generated flag before the separator so the engine receives it as an option.

## [v1.6.2] - 2026-10-07

Bug fixes across credential resolution, pull progress output, file tree
correctness, archive loading, TUI display, CI rules, and build exit codes.

### Fixed
- Credential resolution now handles Docker Hub's canonical registry key (`https://index.docker.io/v1/`), Podman's native auth file (`$REGISTRY_AUTH_FILE` / `~/.config/containers/auth.json`), and inline `identityToken` entries. Pull failures caused by wrong credentials now surface the daemon's full error message and any `docker login` hint instead of reporting the image as not found.
- Pull progress output no longer repeats lines when Docker emits duplicate trailing events: deduplication now keys on displayed values (bytes and layer counts) rather than the full event struct. The 100% completion line flushes immediately instead of waiting for the next 2-second tick. The spurious `pulled 0 / 1 layers` line at the start of a single-layer pull is suppressed.
- `layerx compare` now uses the pre-computed stacked trees for efficiency scoring (consistent with every other caller) and routes daemon/resolver errors through the same friendly formatter used by `layerx ci`, so actionable hints appear consistently. Regression detection checks efficiency score drop before wasted-bytes increase, matching the order they are reported.
- File tree correctness: a file deleted and re-added within the same layer now shows as Modified instead of Removed; directory metadata set by an earlier layer is no longer overwritten by an inferred placeholder node from a later layer; hardlink-surviving content is no longer charged as wasted bytes when only the original name was deleted.
- Archive loading: a manifest-referenced layer blob absent from the outer tar is now rejected with an error rather than silently treated as empty; multiple manifest layers pointing at the same blob path (deduplication) now all receive a file tree; a zero-byte blob is treated as a valid empty layer rather than being skipped.
- TUI: split-pane status bar "toggle / view" hint now tracks the focused pane's cursor position. File-permission display now includes setuid (`s`/`S`), setgid (`s`/`S`), and sticky (`t`/`T`) bits, and correctly shows the type character for block devices (`b`), character devices (`c`), named pipes (`p`), sockets (`s`), and irregular files (`?`) instead of treating them all as regular files. File viewer truncation flag is set correctly for daemon-extracted files. Stale "Inspect failed" footer warning is cleared when analysis succeeds.
- `wasted %` CI rule now uses the efficiency score's uncompressed denominator, preventing ratios above 100% on compressed archives and aligning the CI check with the efficiency score shown in the TUI.
- `layerx build` exit code: signal-killed processes (which return `ExitCode()` `-1`) are now mapped to `1`; positive codes (126, 137, 255, etc.) pass through unchanged. `iidfile` removal errors are surfaced instead of silently discarded, preventing a zero-byte file from making the engine report an empty image ID on Windows.
- File viewer and extractor now reject a tar stream with more than 1024 non-regular entries before the first regular file, preventing an unbounded skip loop on a crafted archive. File viewer now reads up to the full `MaxViewSize` limit regardless of the tar entry's declared size.
- Analysis cache now stores `--platform`-pinned results separately from un-pinned results for the same image digest, preventing a cached `linux/amd64` analysis from being returned for a `linux/arm64` request. TTL eviction now uses the oldest file's mtime within a digest directory, so a stale platform-pinned analysis is not shielded from eviction by a freshly-written sibling.
- Minor: usage synopsis uses `IMAGE_OR_ARCHIVE` consistently; `--engine podman` error message mentions `DOCKER_HOST` alongside `CONTAINER_HOST`; `ErrPodmanSocketNotSet` message is consistent with the CLI hint; `ErrNoEngineFound.Cause` and its `Unwrap()` removed (field was never populated); `FormatBytes` handles negative inputs correctly.

## [v1.6.1] - 2026-08-08

An efficiency-scoring correction, friendlier error messages across the
interactive viewer, and a pass of TUI/analysis performance work that removes
redundant per-frame computation on large images.

### Changed
- Efficiency analysis now counts a file that is added in one layer and deleted
  in a later layer as wasted space. Deleting a file in a later layer records a
  whiteout but does not reclaim the earlier layer's bytes — they remain stored
  in the image and are transferred on every pull. Such files now contribute to
  `wastedBytes`, appear in the wasted-files list (JSON export, TUI waste
  navigator `w`), and lower the efficiency score. Scores may drop for images
  built with the common "download, build, then `rm`" pattern; the score formula,
  CI rules, thresholds, and exit codes are unchanged.
- The interactive file tree now caches its flatten/filter/sort result between
  redraws, so holding a navigation key or scrolling a large image's tree stays
  responsive instead of recomputing the whole tree on every frame. The cache
  refreshes whenever the selected layer, filter, sort, or collapse state
  changes. Output is unchanged; only the redundant per-frame work is removed.
- The file viewer now splits a file's contents into lines once when the file is
  opened instead of re-splitting the whole body on every keystroke and every
  frame. Scrolling and incremental search through large files (minified JSON,
  logs, long single-line files) no longer allocate megabytes of throwaway
  strings per redraw. While the viewer is open, the file-tree pipeline is no
  longer run for a status bar that does not use it. Rendered output and line
  counts are unchanged.
- The header's gradient-coloured image reference is now rendered once when the
  TUI starts instead of being recomputed on every frame. The image reference and
  theme gradient are fixed for the session, so the per-character colour
  interpolation was redundant work on each redraw. Output is unchanged; only the
  repeated per-frame computation is removed.
- Directory sizes used by the sort-by-size view are now computed once when a
  layer's file tree is built instead of re-walking each directory's subtree on
  every sort invocation. Toggling sort (`s`) and navigating large layers with
  deep directory trees is now constant-time rather than O(N²) in node count.
- Incremental search in the file viewer no longer allocates a temporary string
  per candidate position when scanning each visible line for matches. The inner
  scan now uses `strings.Index` on the lowercased line tail, reducing allocation
  pressure during active search through large files.
- All theme-derived lipgloss styles are now built once at startup into a
  session-scoped style set and reused every frame. The theme is fixed for the
  session, so the ~300–400 per-frame style allocations that were rebuilding
  identical structs on every redraw are eliminated. Reduces GC pressure
  noticeably on low-power machines and slow terminals.

### Fixed
- Running `layerx <image>` with no reachable container engine (or with a
  Podman connection that is unconfigured, missing, or malformed) now prints the
  same friendly, actionable message the other commands already showed —
  previously the interactive command printed the raw internal error string with
  no recovery hint.
- The archive "could not …" error in the interactive viewer no longer suggests
  freeing disk space or setting `TMPDIR` for failures that are not disk-full
  (for example a seek or I/O error on a network mount), matching the
  command-line behaviour. The disk-space hint now appears only when the
  underlying cause is a full disk.
- JSON export now reports a clean "no space left to write &lt;path&gt;" message on a
  full disk instead of leaking the internal temporary spool file path into the
  error shown to the user.
- Opening a file in the interactive viewer that cannot be read (for example a
  file that was removed by a later layer, or a daemon that became unreachable
  mid-session) now shows a readable message in the status bar instead of a raw
  internal error string.
- Saving an extracted file to a full disk now reports "not enough disk space"
  and names only the file you chose, instead of leaking the internal temporary
  file path and a raw system error into the status bar.
- A failure while fetching image size during loading is now surfaced as a brief
  status message instead of being silently dropped, so a size lookup that fails
  on its own no longer leaves the loading screen blank with no explanation.
- Every failure shown in the status bar now renders in the error colour.
  Previously the colour was chosen by checking whether the message began with the
  word "Error:", so the friendlier messages above — which no longer start with
  that word — would have appeared in the success colour.

## [v1.6.0] - 2026-07-28

Eight built-in colour themes, transparent-background mode, and TUI visual
polish across the header, file tree, and status bar.

### Added
- Eight built-in colour themes selectable via `--theme` flag or `theme:` in
  `.layerx.yaml`: `tokyo-night` (default), `catppuccin-mocha`, `kanagawa`,
  `gruvbox-dark`, `rose-pine`, `dracula`, `oxocarbon`, `cyberdream`. Full
  reference: [docs/theming.md](docs/theming.md).
- All `layerx init` starter templates include a commented `theme:` block
  showing available values and precedence order.
- `--theme` flag now tab-completes all valid theme names in bash, zsh, fish,
  and PowerShell.
- `--theme` flag help and config error hints now document theme precedence
  (`--theme` flag > `theme:` in file > built-in default).
- `transparent_background: true` in `.layerx.yaml` strips all background colours
  from the TUI so the terminal's own background (image, gradient, colour) shows
  through. Opt-in only; default behaviour is unchanged.
- The image reference in the header bar now renders with a per-theme colour
  gradient (e.g. blue → purple on Tokyo Night, cyan → purple on Dracula) so
  it is visually distinct from flat panel content.
- A section divider (`├────┤`) now separates the file-tree column header from
  the file entries, creating clear visual hierarchy within the panel.

### Fixed
- Long paths in the wasted-files overlay are now mid-truncated (`/usr/local/…/numpy-1.24.dist`)
  instead of right-truncated, so the filename is always visible.
- Transient status-bar messages (`Saved:`, `Jumped →`, `Extracting…`) now use the
  same green success colour as `Copied!`; error messages (`Error:`) use red. Previously
  success messages used the yellow modified colour inconsistently.
- `theme:` in `.layerx.yaml` was silently ignored due to `rawConfig` missing
  the field; it now loads and validates correctly.
- `--theme` flag with an unrecognised value now exits with a clear error
  instead of silently falling back to `tokyo-night`.
- `layerx build` now honours `--theme` and `theme:` in `.layerx.yaml`; previously
  the theme was always tokyo-night regardless of configuration.
- Syntax highlighting now uses the correct chroma style for each theme; previously
  the style from the first file opened was locked in for the entire session, so
  `gruvbox-dark` and `dracula` users always saw tokyo-night syntax colours.
- File viewer cursor now uses theme accent and foreground colours instead of
  terminal reverse-video, so it is consistent across all themes.
- `layerx --config PATH build` now honours the `--config` flag; previously it
  was silently ignored and the default config was used instead.
- A type error on the `theme:` key in `.layerx.yaml` (e.g. `theme: 123`) now
  shows the targeted theme error hint instead of a generic config message.
- `catppuccin-mocha`, `kanagawa`, and `rose-pine` themes now use their native
  chroma syntax-highlighting styles instead of `monokai`; file viewer syntax
  colours now match the active theme palette.
- `layerx init` now prints a confirmation after writing `.layerx.yaml`
  (e.g. `wrote .layerx.yaml (flavour: node). Edit it to customise thresholds.`).

## [v1.5.3] - 2026-07-16

Configurable `.layerx.yaml` discovery, engine config env-var support, richer
file-tree navigation, and further hardening against crafted archives and rogue
daemons.

### Added
- Page and half-page navigation in the interactive file tree and layers pane:
  `Ctrl-d` / `Ctrl-u` jump half a screen down / up, and `Ctrl-f` / `Ctrl-b`
  (also `PgDn` / `PgUp`) jump a full screen, complementing the existing
  `g` / `G` and `j` / `k` motions.
- `--config PATH` persistent flag lets you point any subcommand at a specific
  `.layerx.yaml` regardless of the working directory. Useful for monorepos and
  scripts that invoke `layerx ci` from a subdirectory.

### Changed
- `layerx` now walks up the directory tree from the current working directory
  when searching for `.layerx.yaml`, stopping at the filesystem root. A config
  file at the repo root is found even when the command is invoked from a nested
  subdirectory. Falls back to `$XDG_CONFIG_HOME/layerx/config.yaml` (Linux) or
  `%AppData%\layerx\config.yaml` (Windows) when no file is found in the walk.
- The Docker engine resolver now honours the `DOCKER_CONFIG` environment
  variable when locating `config.json` and the context metadata directory,
  matching the behaviour of the Docker CLI.
- The Podman engine resolver now honours `PODMAN_CONNECTIONS_CONF` and
  `CONTAINERS_CONF` environment variables before falling back to the default
  XDG config paths.
- `isRegularFilePath` (archive auto-detection in the resolver) now uses
  `os.Lstat` instead of `os.Stat`, so a symlink whose name looks like an
  image reference (e.g. `nginx:latest`) is not mistaken for an archive.
- The cache-entry validator (`normalizeDigest`) now requires exactly 64
  lowercase hexadecimal characters after the `sha256:` prefix. This prevents
  `layerx cache prune` from deleting unrelated directories when
  `LAYERX_CACHE_DIR` points at a shared parent directory.
- When a container engine (Docker or Podman) is not reachable, the error now
  points at archive mode — you can inspect a saved-image archive straight from
  disk without any engine running. Applies to both the CLI message and the
  interactive error screen.
- The interactive error screen now wraps long messages to the terminal width
  instead of letting them overflow on one line.
- The "could not …" archive infrastructure error only suggests freeing disk
  space or setting `TMPDIR` when the underlying cause is actually a full disk;
  other I/O failures no longer show a misleading disk-space hint.
- The `--json` write confirmation now reads `layerx: wrote analysis to <path>`,
  matching the `layerx:` prefix used elsewhere on stderr.

### Security
- Layer analysis now caps each decompressed layer at 16 GiB, closing a
  gzip-bomb path where a tiny compressed blob could expand without bound and
  exhaust memory during `layerx <archive>`. The extraction path already
  enforced this cap; the analysis path now matches it.
- Archive descriptors (`manifest.json`, image config, legacy root `*.json`)
  are now capped at 64 MiB and reject a tar header that overstates its size,
  preventing a crafted archive from forcing an unbounded allocation before any
  layer is read.
- The image-save stream from a container engine is now capped at 64 GiB while
  spooling to a temp file, so a rogue or compromised `DOCKER_HOST` cannot fill
  the local disk with an endless response.

### Fixed
- File extraction (`x` key) no longer silently overwrites a dangling symlink
  at the destination path. If a broken symlink exists at the target, the
  filename is bumped (e.g. `foo.env.1`) rather than replacing the link.
- `isDaemonUnreachable` no longer fires on generic filesystem errors such as
  "no such file or directory" from a missing credential helper or certificate.
  Those strings now only trigger the daemon-unreachable path when they appear
  alongside a socket or named-pipe path (`.sock`, `/pipe/`), matching the
  actual moby SDK error format for a missing daemon socket.
- `isImageNotFoundMessage` no longer matches the bare substring "not found",
  which previously misclassified credential-helper and route errors as
  image-not-found failures.

## [v1.5.2] - 2026-07-08

Multi-arch container image on GHCR, fuzz hardening, and CLI help-text polish.

### Added
- Multi-arch container image published to
  `ghcr.io/deveshctl/layerx` on every tagged release (linux/amd64 +
  linux/arm64). The image reuses the exact binary produced by GoReleaser,
  so `layerx --version` matches across brew, scoop, deb, rpm,
  direct-download, and the container image. Runs on Docker, Podman, or
  any OCI runtime. See the "Container image" section of the README for
  socket-mount examples and the `--group-add` note for Docker on Linux.

### Changed
- Extend the PR-time fuzz smoke budget from 30s to 60s per target. The
  30s window occasionally exceeded its deadline on shared CI runners
  while a worker was still processing a slow input from the corpus,
  surfacing as a spurious "context deadline exceeded" failure with no
  crasher reproducer. The nightly fuzz workflow retains its longer
  budgets and is unchanged.

### Fixed
- Accept all standard truthy values for the `CI` environment variable
  (`true`, `True`, `TRUE`, `1`, `yes`), not only the exact lowercase
  string `"true"`. AppVeyor sets `CI=True`; some Kubernetes pipelines
  use `CI=1`. Mismatches previously caused `layerx IMAGE` to open the
  interactive TUI instead of running CI checks on those platforms.
- `FormatSignedBytes(math.MinInt64)` no longer produces a double-minus
  result. Negating `MinInt64` overflows in two's-complement; the
  magnitude is now computed via `uint64` arithmetic, which is
  overflow-safe.
- The file-tree renderer in the TUI now clamps the scroll offset to the
  current file list length before slicing, guarding against a future
  out-of-bounds panic if any code path shrinks the list without
  resetting the offset.
- Podman connection resolution now checks `CONTAINER_CONNECTION` and the
  active Podman connection before falling back to `DOCKER_HOST`. The
  previous order meant a legacy `DOCKER_HOST` in the environment would
  silently shadow an explicit `CONTAINER_CONNECTION=staging` override.
- Bound the decompressed byte count walked by the per-layer tar reader in
  `findFileInLayer`. Previously a crafted gzip stream (tiny compressed
  input expanding to a huge tar body) could make the tar walker consume
  unbounded bytes when skipping between entries — the existing per-file
  `MaxSaveSize` cap only bounded reads of the matched file, not the walk
  itself. The walk is now capped at `MaxLayerBlobSize` (16 GiB), matching
  the ceiling already used when loading layer blobs from a spooled image
  archive. Legitimate images are unaffected; malformed inputs return a
  structured "reading layer tar" error instead of stalling.

## [v1.5.1] - 2026-07-06

Multi-engine polish: LayerX now honours the active Docker context and
Podman connection out of the box, and daemon-unreachable errors name the
engine and host that actually failed.

### Added
- LayerX now honours the active Docker context and the active Podman
  connection, so it talks to the same daemon the engine's own CLI would.
  Once you've run `docker context use my-remote` or
  `podman system connection default staging`, `layerx nginx:latest` (or
  `layerx --engine podman nginx:latest`) resolves against that endpoint
  automatically — no `DOCKER_HOST=$(podman system connection list ...)`
  shim required.

  Resolution precedence, matching each engine's own CLI:
  - **Docker:** `DOCKER_HOST` → `DOCKER_CONTEXT` → active context in
    `~/.docker/config.json` → platform default socket.
  - **Podman:** `CONTAINER_HOST` → `DOCKER_HOST` (back-compat) →
    `CONTAINER_CONNECTION` → active default in
    `~/.config/containers/podman-connections.json` (Podman 4.4+) or
    `~/.config/containers/containers.conf` → Linux socket probe.

  Users who have never touched contexts or connections see no behaviour
  change: the socket-probe fallback still runs when nothing is configured.
  Explicit env-variable overrides still win. Archive mode
  (`layerx ./file.tar`) is entirely unaffected — it never consults any
  engine config.
- New typed errors `engine.ErrConnectionNotFound` and
  `engine.ErrConfigMalformed` surface a missing context/connection name
  or an unparseable config file with the file path and (for the
  not-found case) the names that do exist, instead of a generic
  connection-refused message.

### Changed
- CLI help text (`layerx --help`, `layerx ci --help`, `layerx compare --help`)
  and README now position the project as **LayerX Image Inspector**: a
  container image inspector for Docker, Podman, and OCI archives, rather
  than a Docker-only tool. Podman was already fully supported; the
  positioning now reflects that. No functional change to any command or flag.
- README restructured for discoverability: engine-agnostic hero, feature
  section promoted to real H3s, added FAQ block with question-shaped
  headings (dive comparison, Podman support, daemonless usage, CI gating,
  Windows, safety, maintenance status).
- `--engine podman` on macOS/Windows now points the user at
  `podman system connection add` / `podman system connection default`
  when no connection is configured, instead of asking for
  `DOCKER_HOST` and `podman system connection list`. The
  `DOCKER_HOST` / `CONTAINER_HOST` env vars still work for scripted
  overrides.
- `no container engine found` error now also mentions
  `docker context use` and `podman system connection default` alongside
  the env-variable escape hatch.

### Fixed
- Daemon-unreachable errors on `--engine podman` no longer render as
  "Docker daemon is not reachable. Is Docker running?" — a broken
  Podman connection now surfaces as "Podman connection at <URI> is not
  reachable" and points the user at `podman system connection list` /
  `podman info`. `ErrDaemonNotRunning` gained optional `Engine` and
  `Host` fields (populated by the resolver via new `WithEngineTag` /
  `WithHostTag` options); CLI and TUI renderers switch on the engine
  tag so failures on `--engine docker`, `--engine podman`, and
  `--engine auto` (which now returns the picked engine name alongside
  the host) each get a message that reflects the engine that actually
  failed. Resolvers with no engine tag still fall back to the historic
  "Docker daemon" wording — kept for a small number of test doubles
  and any caller constructing the error directly.

## [v1.5.0] - 2026-06-24

Multi-platform image support, an aggregated split-pane layer view in the
TUI, and a supply-chain hardening pass: signed releases with SBOM and
SLSA Build Level 3 provenance, OpenSSF Scorecard, and an expanded CI
matrix (race, coverage, lint, govulncheck, fuzz).

### Added
- Release integrity: every tagged release now ships a cosign-signed
  `checksums.txt` (keyless, GitHub OIDC) packaged in Sigstore's bundle
  format (`checksums.txt.sigstore.json`, signature + signing certificate
  in one file), an SPDX SBOM per archive, and a SLSA Build Level 3
  provenance attestation. Verification recipe is in the README and
  `SECURITY.md`.
- OpenSSF Scorecard workflow — weekly analysis published to the public
  Scorecard API and uploaded as SARIF to GitHub code-scanning. Badge in
  the README.
- Renovate configuration (`.github/renovate.json`) — monthly grouped
  dependency PRs with `vulnerabilityAlerts` opening immediately,
  auto-merge limited to GitHub Actions digest pin refreshes.
- TUI: Split-pane view, toggled with `A`. The file-tree panel splits
  horizontally into two synchronized halves at the same layer cursor:
  the **top** pane shows what the current layer changed (per-layer Δ);
  the **bottom** pane shows the cumulative state with provenance labels
  carried forward from earlier layers (a file Modified in L1 stays
  Modified at L7 even if L2..L7 did not touch it). Each pane has its
  own cursor, scroll position, and collapse state — Tab cycles
  layers → top → bottom → layers when the split is on, leaving the
  default two-state cycle untouched when it isn't. Status badge
  `[split]` advertises the mode; the bottom-pane label sits in the
  divider so the eye reads top→bottom as Δ → cumulative.
- CI: race detector (`go test -race`) on the main test job — surfaces data
  races in `image/` (concurrent layer parsing, cache I/O) that the Windows
  dev environment cannot detect locally.
- CI: coverage reporting via `-coverprofile` uploaded to Codecov on every
  push and PR.
- CI: `golangci-lint` job with a conservative starter set (`errcheck`,
  `gosec`, `govet`, `ineffassign`, `staticcheck`, `unused`). Configuration
  lives in `.golangci.yml`.
- CI: `govulncheck` job that fails the build on a known vulnerability in
  any module the binary actually reaches. Also runs nightly via
  `nightly.yml` so dependency advisories surface on a schedule, not only
  on PR.
- Fuzz tests for `image/` parsers — `FuzzReadManifestFromSpool`,
  `FuzzScanBlobIndex`, `FuzzFindFileInLayer` — covering the tar / archive
  surfaces that consume untrusted bytes. PR runs a 30-second smoke per
  target; a nightly workflow runs 5 minutes per target.
- Golden-file test for the JSON export schema (`cmd/testdata/golden/`).
  Locks the full byte shape of `--json` output (field order, indent, leaf
  keys) so silent reformatting can't break downstream consumers. Use
  `go test ./cmd -update` to regenerate after an intentional schema
  change.
- `--platform OS/ARCH[/VARIANT]` flag for selecting a specific variant of a
  multi-platform image. Available on `layerx`, `layerx ci`, `layerx compare`,
  and `layerx --json`. Accepts the same shapes Docker CLI does:
  `linux/amd64`, `linux/arm64`, `linux/arm/v7`, `linux/arm64/v8`,
  `windows/amd64`, and the bare-arch shortcut (`amd64` → `linux/amd64`).
  The platform flows into the daemon's pull, save, and inspect calls, so
  layerx fetches and analyzes exactly the requested manifest. Without
  `--platform`, the historic behaviour is preserved (the daemon's default
  platform is used).
- Shell completion for `--platform` lists the canonical Docker / OCI
  variants out of the box.
- Helpful error when the requested platform is not part of the image's
  manifest list. The error always names what was asked for (`platform
  linux/ppc64le not found`); when the engine exposes the multi-platform
  manifest list (Docker 25+ with the containerd image store), it also
  lists the variants the image actually carries. On the legacy image store
  the list is omitted rather than guessed at — a registry/manifest probe
  is out of scope, and listing only the locally-cached variant would
  misrepresent what the image really contains.
- Archive mode (`layerx ./image.tar`) tolerates `--platform` when it
  matches the archive's recorded variant and rejects it with the same
  `ErrPlatformNotInImage` shape otherwise — so a typo never silently
  inspects the wrong content.
- `layerx build --platform LIST .` continues to forward `--platform` to
  the engine's build (the engine governs what is built); the help text
  now spells out how the build-side flag relates to the top-level
  `layerx --platform` (which selects an existing image's variant).
- The TUI header now appends the active `--platform` after the image
  name (e.g. `layerx │ nginx:latest │ linux/arm64`) so multi-platform
  images give a visual cue which variant is on screen.
- `layerx --json` now emits an optional `platform` field alongside
  `imageRef` whenever `--platform` is set, so a downstream consumer can
  disambiguate two exports of the same multi-platform image without
  re-running layerx. JSON schema bumped to **1.0.1** (additive,
  backwards-compatible).

### Changed
- All workflows now declare `permissions: contents: read` at the
  workflow level; per-job write scopes are granted only where required
  (release, Scorecard).

### Fixed
- TUI: removed duplicate `Y` keybinding in the layers panel. `Y` previously
  copied the highlighted layer's Dockerfile command — exactly the same job
  as `c` — so two keys were wired to the same action with no documented
  difference. `Y` is now reserved for the file viewer's "copy file content"
  action, matching its name and help text. Use `c` to copy the Dockerfile
  command from the layers panel.
- TUI: layers-panel footer hints now surface `c copy cmd` so the
  copy-Dockerfile-command shortcut is discoverable without opening help
  (`?`). Mirrors how the file-tree footer already advertises `y copy path`.
- `--platform` mismatch on the containerd image store no longer surfaces as
  "image not found". The daemon's "no matching manifest for X in the manifest
  list entries" message contains the substring `manifest for `, which the
  not-found classifier also matched — so a bad platform was misrouted into
  the image-not-found path. The platform classifier now runs first; only
  truly missing image references fall through to the not-found path. Affects
  Docker daemons running the containerd image store (where every pull goes
  through the daemon and there is no local short-circuit) most visibly.
- `ArchiveResolver` rewinds the archive file handle after the
  `--platform` compatibility check, so a successful platform match no
  longer trips `parseLayers` into reporting "manifest.json not found"
  (the platform scan had advanced the file offset past the tar entries).

## [v1.4.1] - 2026-06-12

`layerx build` thin wrapper plus a Docker-resolver fix for image-digest refs.

### Added
- `layerx build [BUILD_ARGS...]` thin wrapper around `docker build` /
  `podman build`. Forwards every argument verbatim (including `-t`,
  `--build-arg`, `--platform`, `--target`, `--file`, the build-context
  path, and BuildKit flags), streams the engine's native progress output
  to the terminal, and on success automatically opens the built image in
  the layerx TUI. When `-t` / `--tag` is supplied, the first tag is used
  as the TUI image reference (matching `docker build` UX); the engine's
  `--iidfile` is only consulted as a fallback for untagged builds. The
  engine binary follows the existing `--engine` flag (`docker` /
  `podman` / `auto`); auto mirrors the same socket-probing order layerx
  already uses to pick a resolver. On build failure layerx exits with
  the engine's exit code and does not launch the TUI.
- File viewer: `h` / `l` (and `←` / `→`) scroll horizontally for inspecting
  lines wider than the panel. `g` / `G` reset horizontal scroll along with
  vertical, matching vim's line-jump semantics.
- File viewer status bar now shows `h/l` horizontal-scroll hint alongside
  `j/k` so the navigation controls are self-documenting.
- File viewer releases mouse capture while open, allowing text to be selected
  by click-dragging in the terminal. Mouse wheel scrolling is still available
  via keyboard (`j`/`k`, `h`/`l`). Mouse capture resumes when the viewer closes.

### Fixed
- DockerResolver no longer tries to pull image content digests
  (`sha256:<64hex>`) as if they were registry references. The `reference`
  filter on the Docker daemon does not match content digests, so callers
  that passed a raw image ID — e.g. `layerx build` falling back to
  `--iidfile` for an untagged build — would hit "image not found" while
  the image was sitting in the daemon. The resolver now detects ID-shaped
  refs and uses `ImageInspect` directly.
- File viewer `h` / `l` are now vi-style cursor moves: each keystroke
  advances the cursor by one column within the visible area, and the
  viewport only scrolls horizontally when the cursor would cross the
  left or right edge. Previously every keystroke shifted the entire
  viewport four columns at a time, which made inspecting long lines
  feel like tabbing through an indent and undid scroll progress on `h`.
- File-viewer search no longer reports a "match" that is invisible. When a
  search hit lies past the right edge of a long line, the viewer now
  horizontally scrolls so the match is centered in view, matching vim's
  `sidescroll` behavior. A `«` marker on the left edge signals that text
  continues off-screen.

## [v1.4.0] - 2026-06-06

Podman support and explicit cache management.

### Added
- `layerx cache list` now shows an IMAGE column with the original image
  reference each entry was written with (e.g. `nginx:latest`,
  `./build/app.tar`). Backed by a small `meta.json` sidecar written
  next to `layers.gob` on every successful cache save; entries from
  older versions of layerx without a sidecar render as `<unknown>`
  until they are re-cached. The sidecar is display-only — `loadCache`
  and `PruneCache` ignore it. Best-effort: a sidecar write failure
  does not invalidate the cache.
- `--engine docker|podman|auto` flag selects which container engine to talk
  to. `auto` (the default) uses `DOCKER_HOST` if set, otherwise tries the
  Docker socket then falls back to the Podman rootless socket on Linux.
- New typed errors `ErrPodmanSocketNotSet` and `ErrNoEngineFound` for the
  `--engine podman` and `--engine auto` failure paths.
- `layerx cache list` and `layerx cache prune` subcommands. `list` prints
  every cached digest with its size on disk and cached-at time, plus a
  totals footer. `prune --older-than DURATION` (e.g. `7d`, `12h`, `2w`)
  evicts entries older than the cutoff; `prune --all` empties the cache;
  bare `prune` is a dry run that lists what would be removed without
  touching disk and prints a hint pointing at `--all` / `--older-than`
  so it isn't mistaken for an actual eviction. `--dry-run` previews any
  of the above. `--older-than` and `--all` are mutually exclusive. Cache
  directory and override env vars (`LAYERX_CACHE_DIR`,
  `LAYERX_CACHE_TTL_DAYS`, `LAYERX_CACHE_MAX_BYTES`) are documented in
  `layerx cache --help`. The root command's `--help` `Cache:` section
  also points at `layerx cache list` / `prune`. (I-04)
- Analysis cache now self-prunes by age (default 30 days) and total size
  (default 1 GiB). Configurable via `LAYERX_CACHE_TTL_DAYS` and
  `LAYERX_CACHE_MAX_BYTES`; set either to `0` to disable that limit.
  TTL values above 100000 days are rejected with a warn (overflow guard).
  Pruning runs opportunistically at the end of every successful cache
  write. Failures are best-effort and surface as `cache prune ...`
  warnings on stderr. (I-03)
- `saveCache` now invokes the prune helper at the tail of every
  successful write, threading the analyze run's progress channel for
  warnings. The signature gained a trailing `progress` parameter
  (unexported; no API change). (I-03)

### Changed
- `layerx cache list` now displays rows newest-first (most recently
  cached at the top) so a freshly-written entry is visible at a glance
  without scrolling. The underlying `image.ListCache` order is unchanged
  (oldest-first, which is what eviction needs); only the renderer walks
  in reverse.
- `isDaemonUnreachable` now classifies low-level connection errors
  (`no such file or directory`, `connection refused`, `connect: permission
  denied`, `file does not exist`) as daemon-unreachable. Previously these
  passed through as raw transport errors regardless of engine.
- `cmd.selectResolver` is now a swappable package-level var (test-only
  seam; production behaviour unchanged). Unblocks two previously
  skipped cancellation tests (TestRunCICheckInner_ContextCancelled,
  TestRunJSONExport_ContextCancelled) and adds happy-path coverage
  for `runInspect`'s CI=true and --json routes. (I-02)

### Documentation
- New "Container Engines" section in README covering Docker, Podman
  (Linux auto, macOS/Windows manual), and archive mode.
- `layerx --help` reorganised: top-level Long is now ~20 lines (was ~40)
  with a "Common usage" synopsis listing the three primary commands
  (`layerx IMAGE`, `layerx ci IMAGE`, `layerx compare A B`) so the bare
  form's role is obvious. Engines prose collapsed to a one-line pointer
  at `--engine`; cache prose kept the explicit `cache list` / `cache prune`
  surfacing from #f742493 in a tighter form.
- `layerx ci --help`: example `.layerx.yaml` block now has a
  `Example .layerx.yaml:` header so it isn't misread as flag prose.
  Threshold flags (`--lowest-efficiency`, `--highest-wasted-bytes`,
  `--highest-user-wasted-percent`) now render as
  `(default: from config (built-in 0.9))` etc. instead of the misleading
  `(default -1)` sentinel.
- `layerx compare --help`: added an example for `--no-cache` to surface
  the inherited persistent flag.
- `layerx ci --help` and `layerx compare --help` now end with a one-line
  pointer to `layerx --help` for `--engine`, `--json`, and `--no-cache`
  details (the persistent flags inherited from root).

### Removed
- The hidden `--refresh` alias for `--no-cache`. `--no-cache` was the
  documented form everywhere except the alias's own registration; the
  hidden flag had no discoverability path. Pass `--no-cache` instead.

### Fixed
- `TestCopyCtx_MidStreamCancel` was racy and failed intermittently on
  `main` once #39 and #40 landed together: the test's blocking reader
  returned `io.EOF` after `close(br.release)`, but `copyCtx` returns
  `nil` on EOF before its next `ctx.Err()` check, so the cancel could
  be missed. The reader now blocks on `<-ctx.Done()` and returns
  `ctx.Err()` instead, making the test deterministic without changing
  production code. Test-only.
- `stderrProgress` `stop()` is now idempotent. The first call closes the
  channel and waits for the drain goroutine; subsequent calls are no-ops.
  Latent — all current callers defer `stop` exactly once; this guards
  against a panic if a future refactor or test ever double-calls it. (B-08)
- `layerx ci` and `layerx --json` now cancel within a single 32 KiB chunk
  during the image-spool stage on Ctrl+C, instead of waiting for the full
  Docker export to land on temp disk. Closes the gap left by B-05 where
  pass 2 honoured `ctx.Done()` but the initial spool copy didn't. (B-06)
- `layerx ci` and `layerx --json` now stream analyze progress to stderr
  (phase transitions plus a throttled byte/layer heartbeat) and cancel
  cleanly on Ctrl+C with a friendly `Error: interrupted`. `parseLayers`
  now honours `ctx.Done()` between layer iterations. (B-05, D-03)
- `layerx ci` and `layerx --json` now classify "image not found", "Docker
  daemon not reachable", and "pull failed" as distinct, friendly one-line
  messages on stderr. Previously these all surfaced as raw daemon text.
  TUI behaviour is unchanged.
- TUI now shows a clear "Could not <op>: <cause>. Free up disk space or set
  TMPDIR to a writable location and try again." message for archive infra
  failures (temp spool create, disk full while spooling) instead of a raw
  OS error string.
- `layerx ci --help` Example header listed only `lowest-efficiency: 0.9`
  as the default; it now also names `highest-user-wasted-percent: 0.1`,
  matching `config.Default()` and what an unconfigured `layerx ci` actually
  enforces.
- File tree size column and `s` size-sort no longer count Removed
  (whiteout) bytes. On layers that mostly delete files, directories full
  of deletions used to appear large and float to the top of the sort,
  pushing real live-byte hotspots down. The sort now reflects what is
  actually in the image at the selected layer.
- Bare `layerx` (no image argument) shows the usage block again. v1.3.0
  silenced usage on the root command for all error paths, which also
  suppressed help when args were missing.
- Bare `layerx ci` (no image argument) now prints a one-line synopsis,
  the Usage line, and three concrete examples to stderr instead of just
  cobra's terse `accepts 1 arg(s), received 0` with no actionable help.
  The same hint appears for too-many-args invocations. Exit code stays 2.
- Malformed `.layerx.yaml` errors print a section-specific reference
  excerpt (rules, path-rules, version) when the failing section is known,
  or a general config hint otherwise — never the full command usage block.
  `rules: null` is now rejected rather than silently zeroing thresholds.
- `findFileInLayer` no longer reports a directory as removed by its own
  opaque-whiteout marker (`dir/.wh..wh..opq` clears contents only, not the
  directory itself). Latent — no current user impact; tightens the
  contract for future API consumers.

## [v1.3.0] - 2026-05-30

Compare two builds, declare path rules, and pin the config and JSON schemas.
Two breaking changes — see Changed.

### Added
- `layerx compare OLD NEW` reports size, efficiency, layer, file, and waste
  deltas between two images side-by-side. Both arguments accept the same
  inputs as `layerx` itself (image refs and local archives, in any mix), so
  you can compare a registry tag against a freshly-built tarball without
  pushing first.
- Output ends with a one-line `verdict:` summary (`ok`, `regression
  reason=...`, or `noop digest=...`) that is easy to grep from CI logs.
  `layerx compare` exits 1 on regression (efficiency dropped or wasted bytes
  grew) and 2 on operational errors (daemon down, archive missing), so it
  drops into a build pipeline as a gate without extra wrapping.
- `--mode compact|full|summary` and `--top N` control verbosity: compact
  (default) shows the largest deltas with a "... and N more" counter, full
  prints every entry, summary keeps only the header and verdict.
- `.layerx.yaml` accepts a new `path-rules` section with three rule kinds:
  `block` (fail if any layer wrote matching paths, even if a later layer
  deleted them), `deny-waste` (fail if matching paths appear in more than
  one layer), and `max-layer-count` (fail if any one path appears in more
  than N layers). Globs use `**` for recursive matches.
- `layerx init --flavour <node|python|java|go|generic>` writes a starter
  `.layerx.yaml` tuned for that stack. Path rules ship off by default —
  running `init` is the explicit opt-in.
- `--json` export gains a top-level `schemaVersion` field (currently
  `"1.0.0"`) so downstream tools can pin against the format.
- `.layerx.yaml` accepts an optional `version: 1` field at the root.
  Unset means 1; future schema changes will rev this.

### Changed
- `layerx compare` with no arguments now prints a short usage hint with
  three concrete examples instead of an opaque "Error" line, so the
  command is self-explanatory on first use.
- `layerx compare` shows live progress on stderr while resolving remote
  images — pulling, exporting, parsing, and the resolved digest are all
  surfaced per side, so a slow registry pull is visibly active rather than
  appearing stuck. Pipe `2>/dev/null` to silence; stdout stays grep-clean.
- `layerx compare` no-op message (when both inputs resolve to the same
  image content) is rewritten in plain language and shows both the short
  and full digest. The machine-parseable `verdict: noop digest=...` line
  is unchanged.
- `layerx compare` table columns now align consistently across long paths
  and commands, so the LAYERS, FILE CHANGES, and WASTE CHANGES sections
  stay readable on real diffs.
- **Breaking:** Esc in the main TUI no longer quits the app when nothing
  is dismissable. Esc still closes the file viewer, the wasted-files
  overlay, the help overlay, and clears an active filter, but mashing it
  past those layers is now a no-op instead of a silent quit. Quit
  remains on `q` and `Ctrl+C`. On the loading and error screens Esc
  continues to exit, matching the on-screen "Press q or Esc to exit"
  hint.
- **Breaking:** the CI report now groups results into `Global Rules:` and
  `Path Rules:` sections. Log scrapers that grep the previous flat-list
  format need to update their patterns. Exit codes and JSON output are
  unchanged.

### Fixed
- Ctrl+C now cancels `layerx ci`, `--json`, and `layerx compare` while a
  slow image pull, export, or parse is in progress. Previously the process
  hung until the operation completed even after the interrupt was sent.
- CI mode no longer silently passes when every threshold is disabled.
  Setting all of `lowest-efficiency`, `highest-wasted-bytes`, and
  `highest-user-wasted-percent` to 0 (or omitting them all) now exits 2
  with a clear message naming each flag and the config key.
- `.layerx.yaml` files containing a `keybindings:` block now load
  successfully. Strict mode previously rejected the entire config — rules
  and all — when this section was present.
- A malformed `.layerx.yaml` no longer drowns the parse error under the
  full `layerx --help` output. The error line ("parsing .layerx.yaml:
  line 4 column 5: ...") is now the last thing printed, so the failure
  is visible at a glance instead of buried in 60 lines of usage text.
- Efficiency scores no longer charge waste for files that were deleted
  between layers and a different file with the same path was added later
  (`apt-get install` → `apt-get clean` → reinstall). Each delete-then-readd
  cycle is now treated as a separate run, so only true duplicates within a
  single run count toward wasted bytes.
- `wasted %` rule output now reads as a percent. The rule used to print
  the raw fraction (e.g. `0.10`) labelled as a percent; it now renders as
  `10.0%` in both Actual and Threshold columns. The `efficiency` rule
  matches the same format (`92.5%`) so all three rules agree.
- `layerx compare ./app.tar ./app.tar` is now recognized as a no-op
  immediately, even when the resolver cannot return a content digest. The
  short-circuit emits `verdict: noop reason=path-equal` so the verdict
  line stays well-formed for parsers that scan for `digest=` or `reason=`.
- `--top` is now ignored in `--mode summary` and `--mode full` instead of
  rejecting `--top 0` with an error. Compact mode keeps the existing
  range check.
- Filenames with CJK or emoji characters no longer overflow the selected
  filetree row. Padding now measures display width to match the unselected
  branch.
- Multi-GB layers (ML model images, dataset bundles) no longer load the
  entire compressed blob into memory before parsing. Peak memory during
  analysis stays bounded by the largest single layer's parsed file tree
  rather than the largest compressed layer.
- Long Dockerfile commands wrap on the nearest space within the panel
  width, eliminating an off-by-one that could force a mid-word cut on
  odd-width panels.
- File extraction (`x` save, content viewer) on multi-GB images no longer
  loads every layer blob into memory at once. The per-extract memory
  ceiling is now one layer blob — the one currently being scanned — so
  ML / dataset images that previously OOMed the process now work, and
  TUI key-mash sequences that fired concurrent extracts are bounded.
- `x` save now writes via temp-file + rename instead of in-place. A
  process kill (Ctrl+C, OOM, power loss) mid-write no longer leaves a
  truncated file at the user's chosen path; the target either holds the
  complete pre-write content or the complete new content. The save
  resolves symlinks before writing (so saving over a symlink updates the
  link's target, not the link itself) and applies the process umask to
  the chosen mode bits, matching the prior `os.WriteFile` semantics.
- Opening a large source file in the viewer no longer freezes the TUI
  while syntax highlighting runs. The Chroma tokenize/format pass moved
  off the input goroutine; the file shows immediately in plain text and
  the colored version swaps in when ready.
- Filenames with CJK or wide-emoji characters no longer overflow the
  Waste panel's path column. Truncation now measures display columns
  rather than rune count, keeping the surrounding table aligned.
- Layer blob loading is now bounded by an explicit per-blob size cap.
  A malformed image archive that declares a single layer is petabytes
  no longer causes runaway allocation.
- Image pulls now fail loudly when the registry rejects the request.
  Authentication failures, "manifest not found", and registry 5xx
  responses arrive from the daemon as in-band JSON `errorDetail`
  events on a 200 stream; previously both the progress and
  non-progress paths swallowed those events and reported the pull as
  successful, then surfaced as a confusing "manifest.json not found"
  during export. The error message from the registry is now returned
  as the pull failure cause.
- An empty, whitespace-only, or comments-only `.layerx.yaml` no longer
  blocks startup. The M12 contract treats such files identically to a
  missing config — fall back to defaults — and a stub placeholder file
  in a repository will load cleanly.
- Replacing a regular file with a hardlink at the same path is now
  charged as wasted bytes. The original file's bytes still ship in the
  earlier layer's tar even though the live filesystem now points
  elsewhere, so the prior contents are dead weight in the image. The
  efficiency walk previously skipped the replacement node entirely and
  the prior occurrence dropped out of the waste total.

## [v1.2.3] - 2026-05-28

### Added
- Inspect local image archives without a Docker daemon: pass a path to a
  `docker save` tarball or OCI layout tarball (e.g. `layerx ./build/app.tar`)
  and LayerX reads the file directly. Works for the TUI, `--json` export,
  and `layerx ci`. Useful in CI runners and air-gapped environments where
  the image is already on disk and starting a daemon is unwanted.
- Auto-detection: any argument that resolves to an existing regular file
  is opened as an archive; everything else still goes through the Docker
  daemon. No new flags; existing `layerx nginx:latest` workflows are
  unchanged.
- File content viewer and save-to-disk (`x`) work in archive mode too —
  full feature parity with daemon-backed inspection.

### Changed
- Manually-built binaries (`go build` from source) now include the git commit and build date in `--version` output, picked up automatically from the metadata Go embeds at build time. Release builds and source-tarball checkouts without git history are unchanged.

### Fixed
- Clearer errors for archive mode: a missing path reports "Archive not
  found" instead of a generic Docker error; a malformed tarball reports
  "Not a valid image archive" instead of a low-level parse error. A
  permission-denied archive now reports "Permission denied" instead of
  being mislabelled as "not found".
- Saving or viewing a file from a layer enforces the same 2 GiB cap as
  the daemon-backed copy path. A crafted tar entry with an inflated
  size header can no longer make LayerX exhaust memory.
- Archive image-size readout (shown during loading) now sums only the
  layer blobs declared in the manifest, not unrelated tar entries like
  `manifest.json` and the config blob.

## [v1.2.2] - 2026-05-26

A correctness and reliability release across the TUI, CI mode, config, and
large-image handling.

### Added
- Background saves with auto-rename — slow disks no longer freeze the TUI,
  and existing files get `name.1`, `name.2`, … instead of being overwritten.

### Changed
- **Breaking — CI:** `layerx ci` / `CI=true layerx` exit `1` only on rule
  failure; internal errors (daemon down, bad config, JSON write failure)
  exit `2`. Threshold flags live only on `layerx ci`; `.layerx.yaml` is
  decoded strictly; out-of-range / `NaN` / `±Inf` thresholds error up front;
  threshold `0` or negative disables that rule (previously failed every
  image).

### Fixed
- TUI: `q` / `Ctrl+C` exits within ~1 s during pulls, extraction, and saves;
  `q` types normally inside the filter and viewer search. CRLF/CR endings,
  CJK and wide characters, narrow-terminal pull totals, and trailing `\n`
  no longer smash panel borders. Waste overlay shows accurate counts,
  handles unknown intro layers, excludes whiteouts, and preserves filter
  state on failed jumps.
- Analyzer: file viewer and extraction read from the *selected* layer (not
  the final image); non-regular files return a clear error. Strict
  whiteout handling for re-add and reserved prefixes; directory↔file type
  flips across layers; hardlinks count toward efficiency. Search handles
  non-ASCII case changes; filter input capped at 256 chars.
- Scale: 8 GB images no longer peak at 8 GB RAM (layer parsing spools to
  disk); 100 GB tar entries cap at 2 GiB instead of allocating upfront.
  Efficiency report and JSON export are deterministic across runs.
- Plumbing: `LAYERX_CACHE_DIR=~/…` expands `~`; transient I/O doesn’t evict
  good cache files; concurrent `--json` runs use unique temp names; no
  `.tmp-*` orphans after crashes; multi-arch pulls don’t deadlock. Shell
  completion under Git Bash / WSL strips CRLF; hung daemon times out after
  1 s. `--version` no longer prints `(commit none, built unknown)` for
  binaries built without `-ldflags`.

## [v1.2.1] - 2026-05-24

Correctness fixes for layer stacking and the file viewer.

### Fixed
- Directory metadata changes (mode, UID, GID) introduced by a later layer
  (e.g. `RUN chmod 0777 /app`) are now correctly attributed to that layer
  instead of being silently dropped from the stacked tree.
- Pressing `Enter` (view) or `x` (save) now extracts the file as it exists
  at the *selected* layer, not the final image. Previously, viewing
  `/etc/config` at layer 2 always showed layer 5's contents.
- The pull-progress line stops being truncated on large images. The
  loading-panel width adapts so the bytes total (`4.7 GB`) is never clipped.
- Waste overlay navigation: pressing `j` past the collapsed top-20 list now
  auto-expands and continues scrolling. `G` jumps to the true last row,
  expanding when needed. Manual `a` toggle is unchanged.
- The waste overlay panel title now reads `Wasted Files 14/30`, matching
  the `Layers 14/30` and `File Tree 14/30` convention. The body header is
  simplified to `5.6 MB wasted across 31 files`.

## [v1.2.0] - 2026-05-23

Per-image-digest analysis cache — repeat runs against an unchanged image
feel instant.

### Added
- Analysis cache. Parsed layer trees are written to
  `${LAYERX_CACHE_DIR or os.UserCacheDir()/layerx}/<digest>/layers.gob` and
  re-used on the next run. A cache hit skips the Docker `ImageSave` and tar
  parse entirely.
- `--no-cache` (alias `--refresh`) on the root command and `layerx ci`.
  Bypasses the cache for the current run; the run still writes the cache
  on success.
- The TUI briefly shows "loaded from cache" on hit, and surfaces non-fatal
  cache I/O failures as a transient status message rather than silently
  swallowing them.

### Fixed
- Typing `q` inside the file-tree filter or viewer search no longer quits
  the TUI. Filter queries containing `q` (e.g. `jquery`, `graphql`) now
  type normally; `Ctrl+C` continues to quit unconditionally.
- A concurrent `docker pull` mid-run that retags the image no longer
  poisons the cache — the digest is re-checked after resolve.
- Empty or unsafe digests are rejected before they reach the cache key,
  so a misbehaving Resolver can't write to an arbitrary cache slot.
- Transient I/O during cache decode (permission flip, EBUSY, etc.) no
  longer evicts an otherwise-valid cache file.
- Cache writes survive power loss between rename and writeback — the temp
  file is fsynced before the atomic rename.
- The TUI no longer flashes "Pulling …" before any actual progress event;
  cache hits jump straight to "loaded from cache".
- Bad `LAYERX_CACHE_DIR` overrides print one stderr warning and fall back
  to the OS default cache dir.

### Changed
- Release artifact filenames dropped the version segment:
  `layerx_linux_amd64.deb` (was `layerx_1.1.0_linux_amd64.deb`).
- README install snippets use `/releases/latest/download/<name>` so they
  auto-track the latest release. Older releases keep their versioned names.

## [v1.1.0] - 2026-05-21

Layer net-delta column and the Waste Navigator.

### Added
- **Waste Navigator (`w`).** Centred overlay listing the worst duplicate
  files by total wasted bytes. Columns: path | wasted bytes | `xN` (layer
  count) | `L<n>` (introducing layer). `Enter` jumps to the introducing
  layer with the cursor on the file. `a` toggles between the top 20 and
  the full list (capped at 500). `y` copies the highlighted path. `Esc`
  closes; `q` / `Ctrl+C` quit. Empty state when efficiency is 100%.
- **Layer net-delta column.** The layers panel now shows per-layer change
  in live filesystem size — green when negative (cleanup layers), accent
  when ≥10% of final size, dim otherwise. `S` cycles
  Change → Stored → both. The status bar surfaces the same number for the
  selected layer.
- JSON export: each layer entry gains a `netDelta` field.
- Help overlay reorganised: dedicated **Layers** section, multi-column
  layout on wide terminals, footnote explaining Change vs Stored.
- **Clipboard (OSC 52).** `y` copies the focused file path; `Y` copies
  file content (in the viewer) or the layer command (in the layers panel).
  Works inside tmux/SSH sessions.
- **Search in the file viewer.** `/` opens search; `n` / `N` navigate
  matches; the current match is rendered with a distinct style.
- **Layer-origin annotations.** The file tree shows `(LN)` for files
  introduced in a different layer. The viewer title surfaces the
  introducing layer and the Dockerfile command.

### Changed
- Filter Enter is a two-step: first Enter confirms and closes the input,
  second Enter opens the selected file.
- Backspace on an empty filter input clears + dismisses (Esc still works).
- `Esc` cascade: viewer search → close viewer search → close viewer →
  close filter → close help → quit.

## [v1.0.0] - 2026-05-18

Initial public release. Interactive TUI for inspecting Docker image layers.

### Added
- **Layer browser** with diff colouring (green Added, yellow Modified, red
  Removed, grey Unchanged) and per-layer file trees.
- **File tree** with whiteout-aware layer stacking — handles both
  `.wh.<name>` and `.wh..wh..opq` opaque whiteouts correctly.
- **File content viewer** (`Enter`) — the headline feature dive has never
  shipped. Scrollable text with line numbers, binary detection, and a
  1 MB truncation notice for large files. `Esc` returns to the tree.
- **File extraction to disk** (`x`) — saves the focused file to the
  current working directory at full size (no 1 MB cap).
- **Filter, diff-only, and sort.** `/` opens substring filter; `d` hides
  unchanged files; `s` cycles default → largest first → smallest first.
  All three compose. Filter and diff persist across layer switches.
- **Efficiency score and wasted bytes**, computed by detecting files that
  appear in more than one layer (all but the first occurrence is waste).
- **CI mode** — `layerx ci <image>` (or `CI=true layerx <image>`)
  evaluates against three configurable rules: `lowest-efficiency`,
  `highest-wasted-bytes`, `highest-user-wasted-percent`. Exits 1 on
  failure, 0 on pass, with a human-readable report.
- **`.layerx.yaml`** for CI thresholds. Missing config silently uses
  defaults; CLI flags override config.
- **JSON export** — `--json <path>` skips the TUI and writes a flat
  schema with image metadata, layers, files, diff types, and efficiency
  data. Schema is documented and tested for round-trip stability.
- **Shell completion** — `layerx completion [bash|zsh|fish|powershell]`.
  Custom completer suggests local Docker images for the image argument.
- **Help overlay** (`?`) with a key reference for every panel.
- README and MIT LICENSE.

### Technical
- Single static binary, no runtime dependencies beyond a running Docker
  daemon.
- Built on `github.com/moby/moby/client` (the actively maintained Docker
  SDK) with API-version negotiation.
- TUI on bubbletea v2 / lipgloss v2 / bubbles v2.
- Cross-compiled for `linux/{amd64,arm64}`, `darwin/{amd64,arm64}`,
  `windows/{amd64,arm64}`. `.deb` and `.rpm` artifacts for Linux.
