# 0003: Built-In FFmpeg Filtergraphs for Path D Auto Visualizer and Pure Blackout Mode

Status: accepted

When `--bg` is omitted (`Path D`), `ytmix` generates 1080p H.264 video directly via built-in FFmpeg audio visualization filtergraphs (`showfreqs`, `showwaves`, `showcqt`, `avectorscope`, `showspectrum`, `a3dscope`, `ahistogram`, `aphasemeter`, `showvolume`) and a `2 fps` `color=c=black` `-tune stillimage` blackout screen rather than adding CGo multimedia bindings, OpenGL shaders, a headless browser pipeline, or a custom pure-Go frame renderer.

## Considered Options

- **FFmpeg Built-In Filtergraphs vs. Pure-Go `-f rawvideo` / CGo Frame Renderer:** Native CGo graphics bindings (`SDL`/`OpenGL`) or headless browser canvases violate `ytmix`'s zero-dependency `go.mod` constraint (enforced by `depguard`) and complicate cross-platform Windows/macOS/Linux CI builds. Pure-Go custom 2D FFT rendering piped into `ffmpeg -f rawvideo` requires custom FFT math, typography rasterization, and high memory bandwidth at 1080p30; FFmpeg already ships 13 tested audio-reactive filters plus `color`, `gblur`, `colorchannelmixer`, and `fade` natively inside the required `ffmpeg` binary. A custom pure-Go rawvideo engine can still be added incrementally later behind `internal/render` if bespoke geometric scenes are needed.
- **Upfront Cached `ffmpeg -filters` Probe vs. Failing Mid-Render:** Optional filters such as `a3dscope` depend on FFmpeg build version (`>= 5.1`) and compile flags. Probing `ffmpeg -hide_banner -filters` once per CLI preflight or per `ui.Server` (`sync.Once`, skipped when `ffmpeg` is absent) lets `/api/health` grey out unsupported presets and lets CLI / `POST /api/render` fail fast before Step 2 audio processing begins.
- **`color=c=black` `-tune stillimage` (`2 fps` / `10 fps`) vs. Full `30 fps` Render for `black`:** For sleep and blackout mixes, `Path D` `black` mirrors `Path C`'s `2 fps` (or `10 fps` when `--overlay-titles` is enabled) `-tune stillimage` strategy, achieving literal `#000000` frames at minimal CPU cost and small output file size while preserving identical `-map 0:v:0 -map 1:a:0 -c:a copy -shortest` semantics.

## Consequences

- `internal/render` remains a zero-dependency leaf package owning all 14 presets (5 Dark/Sleep + 9 classic), all 7 Color Themes, `DetectFilters`, `VisualizerConfig` validation, and `BuildPathDFilterComplex` / `BuildPathDBlackArgs`.
- Headless Linux compatibility is enforced by sinking `aphasemeter`'s auxiliary audio pad (`[aout]anullsink`) and disabling font-dependent axis text (`axis=0:text=0` on `showcqt`; `t=0:v=0` on `showvolume`).
- Blurred dark presets (`ember`, `night-fog`) render natively at target resolution up to `1080p` (`1920x1080` pre-blur cap for `4k` + `flags=bicubic`) rather than `960x540` bilinear upscaling, preserving sharpness while bounding CPU/thermal load on laptops.
- `--fade-to-black` (`fade=t=out`) is placed after `subtitles=` so sleep blackouts fade both visuals and Title Overlays to `#000000`, clamping duration on short mixes and omitting cleanly when the fade start exceeds total Mix duration.
- Editorial Mix Studio (`ytmix ui`) pairs the 14 presets with an offline HTML5 `<canvas>` 60fps preview (and optional same-origin `/api/sessions/{sessionId}/tracks/{trackId}/audio` Web Audio `AnalyserNode` streaming) and permits `Path D` rendering on both loopback and LAN sessions without exposing server filesystem paths.

## Amendment (Issue #23 — Quality, Planar RGB & Resolution)

- All Path D audio-reactive filtergraphs emit planar RGB (`format=gbrp`) before `gblur`, `blend=all_mode=screen`, and `colorchannelmixer`, converting to `format=yuv420p` once at the filtergraph tail. Using `format=rgb24` caused FFmpeg to auto-insert `yuv420p` before `blend=all_mode=screen`, shifting `#000000` black to muddy dark purple and blurring chroma at 4:2:0 half-resolution.
- `--visualizer-resolution` (`1080p` default, `1440p`, `4k`) scales Path D output and proportional filter dimensions cleanly, and `DetectPathDEncoder` probes `h264_videotoolbox -q:v 65 -profile:v high` on Apple Silicon (with resolution-scaled `-b:v` fallback for Intel Macs) and emits explicit BT.709 color metadata + `-movflags +faststart`.

## Amendment (Issue #53 — Pure-Go Anti-Aliased Frame-Pipe Renderer & Rate-Control Fixes)

- **Why reopened:** Built-in FFmpeg audio filters (`showfreqs`, `showwaves`, `avectorscope`) paired with default `gblur=sigma=12..28` and 1080p→4K upscaling produced visibly fuzzy, stair-stepped output that diverged sharply from Editorial Mix Studio's crisp HTML5 `<canvas>` preview. In addition, `h264_nvenc` omitted `-rc vbr -b:v 0` (leaving FFmpeg's 2 Mbps cap active on both Path B and Path D), and VideoToolbox `-q:v 65` softened high-contrast neon lines.
- **Decision:** All 13 audio-reactive **Auto Visualizer** presets (`ember`, `night-line`, `night-fog`, `lunar-halo`, `bars`, `waves`, `cqt`, `radial`, `spectrogram`, `3dscope`, `histogram`, `phase`, `vu`) now render natively at target resolution (`1080p`, `1440p`, `4k`) through a Pure-Go anti-aliased vector + radix-2 FFT frame renderer inside `internal/render` (`viz_fft.go`, `viz_canvas.go`, `viz_presets.go`, `viz_pipe.go`), piping raw `rgba` frames at `30 fps` via `-f rawvideo -i pipe:0` into FFmpeg for `subtitles=`, `--fade-to-black` (after `subtitles=`), `format=yuv420p`, BT.709 signaling, `-movflags +faststart`, and H.264 encoding.
- **Seam & Fallback:** `internal/render` remains a zero-internal-import leaf package (`CGO_ENABLED=0`), adding only `golang.org/x/image/vector` (allowlisted in `.golangci.yml` `depguard`). `FramePipeRunner` + `PCMExtractor` form the frame-source seam: production runs (`ExecCommandRunner`/`ExecStreamRunner`) use `ExecFramePipeRunner`, `black` remains on FFmpeg `2 fps`/`10 fps` `-tune stillimage`, and the FFmpeg filtergraph builder remains available as a fallback adapter behind the seam.
- **Rate Control & Preview Alignment:** `DetectEncoder` and `DetectPathDEncoder` now pass `-rc vbr -b:v 0` with NVENC `-cq` (`20` / `18`), VideoToolbox Path D probes `-q:v 80 -profile:v high` (with Intel fallback bitrates `16000k`/`24000k`/`36000k`), segmented Layer 0 slices PCM via `-ss`/`-t` for single-pass `Art Card` composition, and MCP `preview_visualizer_frame` renders directly through `RenderVisualizerPreviewPNG` for pixel-exact export previews.

