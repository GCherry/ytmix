# Technical Specification: `ytmix` — Automated YouTube Mix & Compilation Builder CLI

## 1. Overview & Objective
`ytmix` is a high-performance, minimal-dependency Go CLI tool (with an embedded stdlib web studio `ytmix ui`) that wraps `ffmpeg` and `ffprobe` to compile a directory of `.mp3` audio files and either a Background Visual (static image or looping video/GIF) or an Auto Visualizer (`Path D`) into a 1080p `.mp4` video ready for YouTube upload. Alongside the video, it calculates exact Track start times and outputs a YouTube-formatted chapter file (`timestamps.txt`).

---

## 2. System & Architectural Constraints
- **Language:** Go (`1.27+`), utilizing the Go standard library plus minimal, vetted pure-Go dependencies (`golang.org/x/sync/errgroup`, `golang.org/x/image/vector`, explicitly allowlisted in `.golangci.yml` `depguard`, zero CGo).
- **External Dependencies:** `ffmpeg` and `ffprobe` must be available on the system `PATH`. Do not use heavy CGo bindings; shell out through the `render.MediaExecutor` seam (`OSMediaExecutor` / `DefaultMediaExecutor` for production `os/exec`, `FakeMediaExecutor` for tests), piping raw RGBA frames via `-f rawvideo -i pipe:0` for Path D audio-reactive Auto Visualizer rendering.
- **Hardware Acceleration Detection (`render.DetectEncoder` / `render.DetectPathDEncoder`):** Inspect `runtime.GOOS` and probe via a 1-frame null encode to select the optimal H.264 encoder when video re-encoding is required:
  - `darwin`: `h264_videotoolbox` (`-b:v 6000k` for Path B; Path D probes `-q:v 80 -profile:v high` for Apple Silicon and falls back to resolution-scaled `-b:v` `16000k`/`24000k`/`36000k` `-profile:v high` for Intel Macs)
  - `windows` / `linux`: Probe `h264_nvenc` (`-preset p4 -rc vbr -cq 20 -b:v 0` / Path D `-preset p4 -rc vbr -cq 18 -b:v 0`); fall back cleanly to `libx264 -preset veryfast -crf 20` (Path D `-preset fast -crf 18 -profile:v high`).
- **Filter Availability Detection (`render.DetectFilters`):** Execute `ffmpeg -hide_banner -filters` once when required (and cache per `ui.Server` via `sync.Once`) so missing required FFmpeg filters fail fast before audio processing begins. The 13 audio-reactive Pure-Go presets (`Filter: "pure-go"`, `Required: nil`) do not depend on optional FFmpeg audio filters (`a3dscope`, `showcqt`, etc.) and report available whenever `ffmpeg` is present; `"black"` still requires `"color"`, and `LegacyRequired` filters are checked strictly when `LegacyFFmpegFallback: true` is explicitly opted in (`render.LegacyPresetAvailable`).
- **Temporary Workspace:** Create a deterministic temporary working directory (`os.MkdirTemp("", "ytmix-*")`) for intermediate normalized audio Tracks, concat lists, pre-normalized video loops, and `.ass` subtitle scripts. Clean up this directory via `defer os.RemoveAll(tempDir)` on exit.

---

## 3. CLI Flags & Interface

| Flag | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `--audio-dir` | `string` | `./tracks` | Directory containing input `.mp3` files. |
| `--bg` | `string` | `""` *(Optional)* | Path to Background Visual (`.jpg`, `.jpeg`, `.png`, `.webp`, `.mp4`, `.mov`, `.gif`). Omit to enter **Path D (Auto Visualizer)**; mutually exclusive with `--visualizer`. |
| `--out-dir` | `string` | `""` | Directory where relative `--out` and `--timestamps` paths resolve (missing folders created automatically). |
| `--out` | `string` | `output.mp4` | Output `.mp4` video path. |
| `--timestamps` | `string` | `timestamps.txt` | Output file path for YouTube Chapter Timestamps. |
| `--crossfade` | `float64` | `0` | Crossfade duration in seconds between Tracks (`0` uses fast concat demuxer; `>0` uses `acrossfade`). |
| `--normalize` | `bool` | `false` | Normalize each Track to YouTube's `-14 LUFS` target (`loudnorm=I=-14:TP=-1.5:LRA=11`). |
| `--overlay-titles` | `bool` | `false` | Burn each Track Display Title into the bottom-left corner via `.ass` subtitles. |
| `--title-duration` | `int` | `0` | Seconds to display each Display Title (`0` = full Track; `>0` = fades in/out for first $N$ seconds). |
| `--font-name` | `string` | `Arial` | Font family name used inside the generated `.ass` subtitle script (supports host system fonts and 6 embedded SIL OFL 1.1 fonts resolved via `fontsdir=`). |
| `--list-fonts` | `bool` | `false` | Print bundled open-licensed fonts and detected host system fonts and exit. |
| `--shuffle` | `bool` | `false` | Randomize Track order instead of sorting alphabetically. |
| `--visualizer` | `string` | `bars` *(when `--bg` omitted)* | Path D Auto Visualizer preset ID (`black`, `ember`, `night-line`, `night-fog`, `lunar-halo`, `bars`, `waves`, `cqt`, `radial`, `spectrogram`, `3dscope`, `histogram`, `phase`, `vu`). |
| `--visualizer-theme` | `string` | `studio-mint` | Path D Color Theme (`studio-mint`, `midnight-cyan`, `sunset-amber`, `neon-violet`, `monochrome`, `oled-ember`, `night-indigo`, `gold-white`, `summer-vibe`, `fall-vibe`, `winter-vibe`, `spring-vibe`). |
| `--visualizer-primary` | `string` | `""` | Optional custom Path D primary hex color (`#RRGGBB` or `RRGGBB`) overriding `--visualizer-theme` (also derives Glow). |
| `--visualizer-secondary` | `string` | `""` | Optional custom Path D secondary hex color (`#RRGGBB` or `RRGGBB`) overriding `--visualizer-theme`. |
| `--visualizer-bg` | `string` | `""` | Optional custom Path D background hex color (`#RRGGBB` or `RRGGBB`) overriding `--visualizer-theme`. |
| `--visualizer-resolution` | `string` | `1080p` | Path D output resolution (`1080p` = `1920x1080`, `1440p` = `2560x1440`, `4k` = `3840x2160`). |
| `--visualizer-position` | `string` | `center` | Path D Auto Visualizer placement anchor (`center`, `bottom`, `top`, `bottom-left`, `bottom-right`). Bottom-anchored non-`full` placements automatically relocate burned-in `.ass` Title Overlays to top-left (`Alignment=7`). |
| `--visualizer-size` | `string` | `full` | Path D Auto Visualizer size preset (`full`, `large`, `medium`, `small`, `compact-bar`) or custom pixel dimensions (`WxH`, e.g. `1200x260`, min `160x90`, max active resolution, even-aligned). |
| `--visualizer-glow` | `bool` | `true` | Apply subtle `gblur` glow post-pass / blur stage on Path D audio-reactive presets. |
| `--visualizer-brightness` | `int` | `100` | Global linear luminance scale percentage (`10..100`) applied via `colorchannelmixer` while preserving `#000000` black. |
| `--fade-to-black` | `duration` | `0` | Fade video and burned Title Overlays to `#000000` black after this offset (e.g. `15m`; `0` disables). |
| `--dim-titles` | `bool` | `false` | Render `.ass` Title Overlays in low-luminance translucent warm-gray (`&H789EB2AF`) for sleep/dark mixes. |
| `--list-visualizers` | `bool` | `false` | Print all 14 Path D Auto Visualizer presets (with live FFmpeg filter availability), 12 Color Themes, and 3 Output Resolutions and exit `0`. |
| `--track-media` | `string` | `off` | Per-Track visual attachment mode: `off` (Paths A–D), `auto` (discover sidecar media and embedded ID3 `attached_pic`), or `<manifest.json>` path. |
| `--track-media-layout` | `string` | `auto` | Default framing for per-Track visuals: `auto` (`Art Card` for ID3/near-square `aspect <= 1.25`, `Fullscreen` for widescreen), `fullscreen`, or `card`. |
| `--track-transition` | `string` | `cut` | Visual transition at Track segment boundaries when segmented mode is active: `cut` (direct cut) or `dip` (`0.5s` fade-to-black dip). |
| `--animate-loops` | `bool` | `false` | Convert static Background Visual / Track Visual images into cached `1920x1080` `30 fps` seamless `.mp4` loops before rendering. |
| `--beat-reactive` | `bool` | `false` | Detect Track BPM in pure Go (`internal/render/bpm.go`) and apply subtle beat-synced luminance pulse and power-of-2 musical-bar loop snapping. |
| `--motion-subtlety` | `int` | `40` | Subtlety percentage (`0..100`) governing local optical breath/drift amplitude and beat-reactive luminance shimmer. |
| `--loop-provider` | `string` | `local` | Seamless loop engine: `local` (`$0.00` FFmpeg Beat-Motion & `xfade` seam repair), `gemini` (`GEMINI_API_KEY`), or `fal` (`FAL_KEY`). |
| `--loop-model` | `string` | `""` | Optional model override for `--loop-provider` (defaults: `gemini-omni-1.2-flash`, `fal-ai/minimax-h3-max`). |
| `--loop-duration` | `float64` | `0` | Target loop duration in seconds (`3..10`; `0` auto-snaps to musical bars when beat-synced or defaults to `6s`). |
| `--loop-prompt` | `string` | `""` | Optional short creative motion note wrapped with subtle-motion tripod/loop scaffolding. |
| `--loop-max-cost` | `float64` | `0` | Server-side per-loop USD spend confirmation cap required on cache misses when using paid `--loop-provider` (`gemini`/`fal`). |
| `--sound` | `string` | `""` | Opt-in completion/error sound cue when Mix processing finishes: built-in presets (`chime`, `tape`, `ding`, `ambient`, `bell`, `none`) or a local `.wav` file path. Non-fatal, bounded to `5s`, suppressed in CI, and silent on `ytmix mcp`. |

---

## 4. Step-by-Step Pipeline Architecture

### Step 1: Track Discovery & Metadata Extraction
1. Scan `--audio-dir` for case-insensitive `.mp3` files. Exit with a clear error if fewer than 1 Track is found.
2. Sort Tracks alphabetically by filename, or shuffle if `--shuffle` is set.
3. For each Track:
   - Run `ffprobe -v error -show_entries format=duration -show_entries format_tags=title -of json <file>` to extract exact duration in seconds and any embedded ID3 `title` tag (or `-show_entries format=duration:format_tags=title:stream=index,codec_type,codec_name,width,height:stream_disposition=attached_pic` when `--track-media` is active to also detect embedded ID3 `attached_pic` artwork).
   - If the ID3 `title` tag is empty, derive Display Title from the filename (strip `.mp3` extension and leading track numbering `^\d+[\s._-]+`).

### Step 2: Audio Processing & Normalization
1. **Optional Loudness Normalization (`--normalize`):** Transcode each Track with `-af "loudnorm=I=-14:TP=-1.5:LRA=11"` and re-probe duration.
2. **Audio Merging (`merged_audio.m4a`):** Use FFmpeg concat demuxer (`--crossfade == 0`) or sequential `acrossfade=d=<crossfade>:c1=tri:c2=tri` (`--crossfade > 0`) at `320k` AAC `48000` Hz.

### Step 3: Timestamp Calculation & `timestamps.txt` Generation
1. Calculate $T_0 = 0.0$ and $T_i = T_{i-1} + \text{Duration}_{i-1} - \text{Crossfade}$.
2. Format timestamps as `MM:SS Display Title` (or `HH:MM:SS Display Title` when total Mix duration $\ge 3600$s).
3. Write the schedule to `--timestamps` starting at `00:00`.

### Step 4: Subtitle-Based Track Overlays (`--overlay-titles`, `--dim-titles`)
Generate `tempDir/titles.ass` (`PlayResX: 1920`, `PlayResY: 1080`, bottom-left `Alignment=1`, `MarginL=60`, `MarginV=55`, `Fontsize=42`) with `{\fad(500,500)}` tags. When `--dim-titles` is enabled, emit low-luminance translucent warm-gray primary (`&H789EB2AF`) and subtle outline (`&H90000000`) instead of bright white (`&H00FFFFFF`). When segmented per-Track rendering is active, generate segment-local `tempDir/seg_<idx>.ass` scripts shifted to `[0, slotDur]` so each segment burns its own overlay prior to `-c:v copy` concatenation.

### Step 5: Smart Video Rendering (4 Execution Paths + Segmented Option A)
All paths stream FFmpeg `-progress pipe:1` telemetry and map merged audio strictly from `merged_audio.m4a`.

- **Path A (Stream Copy Loop):** `--bg` is video/GIF and `--overlay-titles == false`. Pre-normalizes the loop to 1080p30 H.264 and muxes via `-stream_loop -1 -c:v copy -c:a copy -shortest`.
- **Path B (Hardware-Accelerated Overlay Loop):** `--bg` is video/GIF and `--overlay-titles == true`. Loops input, burns `titles.ass`, and encodes via `DetectEncoder`.
- **Path C (Low-FPS Still Image):** `--bg` is static image. Encodes `-loop 1 -tune stillimage` at `2 fps` (no overlays) or `10 fps` (with overlays).
- **Path D (Auto Visualizer):** `--bg` is omitted (`--visualizer-resolution` selects `1080p`, `1440p`, or `4k`):
  - **`black` preset:** Encodes `color=c=black:s=<W>x<H>` at `2 fps` (or `10 fps` with overlays) using `-tune stillimage -preset veryfast -crf 18`, BT.709 color tags, and `-movflags +faststart` (`-map 0:v:0 -map 1:a:0 -c:a copy -shortest`).
  - **13 Audio-Reactive Presets (Pure-Go Default):** Render natively at `<W>x<H>`, `30 fps` via the Pure-Go RGBA frame-pipe engine (`Filter: "pure-go"`, `Required: nil`) piped through `MediaExecutor.PipeFrames`, encoded with `DetectPathDEncoder`, BT.709 color tags, and `-movflags +faststart`. Legacy FFmpeg filtergraphs remain strictly behind explicit `LegacyFFmpegFallback: true` opt-in paired with `render.LegacyPresetAvailable`:
    - *Dark / Sleep:* `ember` (`showwaves` `scale=cbrt:draw=full` -> `gblur`), `night-line` (`showwaves` hairline `scale=cbrt:draw=full` + `pad`), `night-fog` (`showfreqs` `win_size=8192` `ascale=cbrt` -> `gblur`), `lunar-halo` (`avectorscope` `0.72*H` + `gblur` + `pad`). (Blurred `ember`/`night-fog` cap pre-blur canvas at `1920x1080` and `lunar-halo` at `1036x1036` when `4k` is selected, then upscale with `bicubic`.)
    - *Spectrum:* `bars` (`showfreqs` `ascale=log:win_size=8192:averaging=2`), `cqt` (`showcqt axis=0:text=0:csp=bt709`), `spectrogram` (`showspectrum fps=30`).
    - *Wave & 3D:* `waves` (`showwaves` `scale=cbrt:draw=full`), `radial` (`avectorscope` `H x H` `rf=10:gf=10:bf=10` + `pad`), `3dscope` (`a3dscope`).
    - *Meters:* `histogram` (`ahistogram`), `phase` (`aphasemeter` + `[aout]anullsink`), `vu` (`showvolume` `0.85*W x 0.16*H` `t=0:v=0` + `pad`).
  - **Post-Processing Order:** Default Pure-Go renders apply glow, brightness, and fade/overlay sequencing directly with FFmpeg burning `subtitles=` + `fade=t=out` (when `--fade-to-black > 0` and `< totalDuration`) -> `format=yuv420p`. Under `LegacyFFmpegFallback: true`, legacy FFmpeg filtergraphs emit `format=gbrp` before the glow stage (`split`/`gblur`/`blend=screen` on non-dark presets when `--visualizer-glow` is true) -> `colorchannelmixer=rr=B:gg=B:bb=B` (when `--visualizer-brightness < 100`) -> `subtitles=` -> `fade=t=out:st=<st>:d=<d>:color=black` -> `format=yuv420p`.

- **Segmented Per-Track Rendering (Engine Option A — `--track-media auto|<manifest.json>`, `--beat-reactive`, or UI Overrides):**
  - **Dual-Layer Composition:** Layer 0 (**Mix Backdrop**) renders continuously as `black` (`#000000`), `media` (`--bg` static image or looping video/GIF), or `visualizer` (Path D preset + theme/glow/brightness/fade). Layer 1 (**Track Visual**) resolves per Track with precedence: (1) explicit UI override or `--track-media <manifest.json>` entry → (2) sidecar `<track_stem>.<ext>` in `--audio-dir` (`.mp4`, `.mov`, `.gif`, `.png`, `.jpg`, `.jpeg`, `.webp`) → (3) extracted ID3 `attached_pic` → (4) `L0 Only` (`backdrop`).
  - **Framing & Auto Layout (`--track-media-layout`):** `fullscreen` scales and pads the Track Visual across the 16:9 canvas; `card` (**Art Card**) centers a visual-only framed card (~62% stage width/height with subtle dark border) over Layer 0; `backdrop` (**L0 Only**) shows Layer 0 uninterrupted. Under `auto`, embedded ID3 artwork and near-square visuals (`width/height <= 1.25`) select `Art Card`, while widescreen visuals select `Fullscreen`.
  - **Uniform Stream Parameters & Concat:** `ResolveSegmentedFPS` selects `30 fps` if any segment renders video, beat-reactive motion (`BeatReactive`), or an audio-reactive Path D visualizer, `10 fps` if all segments are still/black with Title Overlays, or `2 fps` otherwise. `ResolveSegmentedDimensions` locks uniform even dimensions (`1920x1080`, or the Path D visualizer resolution). Bounded-parallel `errgroup` workers render each Track slot (`Duration_i - Crossfade`, last Track keeps `Duration_n`) with audio-synced Path D slices (`-ss <StartSec> -t <SlotDuration> -i merged_audio.m4a`), optional beat-synced luminance shimmer (`BuildBeatPulseFilter`), segment-local `seg_<idx>.ass`, optional `0.5s` `--track-transition dip` fades, segment-clamped `--fade-to-black`, BT.709 color tags, and `-video_track_timescale 90000`, then stitch via `ffmpeg -f concat -safe 0 -i seg_concat.txt -i merged_audio.m4a -map 0:v:0 -map 1:a:0 -c:v copy -c:a copy -movflags +faststart`.
  - **Manifest JSON Schema (`--track-media <manifest.json>`):** Supports top-level `layer0` (`mode`, `bgPath`, `visualizer`, `visualizerTheme`, `visualizerResolution`, `visualizerGlow`, `visualizerBrightness`, `fadeToBlack`), `auto` (bool), `layout` (`auto|fullscreen|card`), `transition` (`cut|dip`), and `tracks` (`[{ "file", "media", "layerMode" }]`, accepting `"mode"` as an alias for `"layerMode"`). Relative `bgPath` and `media` paths resolve against the manifest file's directory.

- **Seamless Loop Generation & Beat-Synced Motion (`internal/loopgen`, `internal/render/{bpm,loop}.go`, `internal/mixer/loop.go`):**
  - **Canonical Module & Duration Default:** `mixer.LoopSpec` holds the canonical `camelCase` loop options shared across CLI, Studio UI, and MCP, and `DefaultLoopDurationSec = 6.0` (`MinLoopDurationSec = 3.0`, `MaxLoopDurationSec = 10.0`) is enforced uniformly across `internal/loopgen`, `internal/render`, and `internal/mixer` (with compile-time parity assertions in `internal/mixer/loop.go`).
  - **Streaming Staging, Cache & Output Copies:** `mixer.GenerateLoop` accepts `SourcePath`, `SourceReader`, or `SourceBytes`, streams sources once via `io.TeeReader` + `sha256.New()` into `os.OpenRoot`-confined staging files, computes content-addressed keys via `loopgen.ComputeCacheKeyWithDigests`, commits cached `.mp4` artifacts atomically via `Cache.StoreReader`, streams cloud downloads via `GenerateRequest.OutputVideoWriter`, and copies outputs via confined `io.Copy` helpers (`CopyFileToDirConfined`, `CopyFileConfined`).
  - **Pure-Go BPM Detection (`render.DetectTrackBPM`):** Extracts up to 45s of stereo PCM through `MediaExecutor.ExtractPCM` and runs `viz_fft.go`'s radix-2 FFT spectral flux + autocorrelation (`[60, 160]` BPM, `HighConfidence >= 0.35`), snapping loop durations to power-of-2 musical bars (`4, 8, 16, 32` beats within `[3.0, 10.0]s`).
  - **Local `$0.00` Engine (Default):** Converts static images into strictly periodic `30 fps` sinusoidal optical breath & micro-drift loops via `render.GenerateLocalBeatMotionLoop` (`MediaExecutor.PipeFrames`; legacy FFmpeg `zoompan` retained strictly behind `LegacyFFmpegFallback: true`), or seam-repairs uploaded videos via `ffprobe`-measured duration/frame count, optional duplicate terminal-frame drop, head-tail `xfade` (`<= 0.5s`), and `setpts` retiming applied **before** `fps=30` (`render.NormalizeLoop`) to guarantee CFR `1920x1080` `yuv420p` BT.709 `-video_track_timescale 90000` `-an` H.264 `.mp4`.
  - **Optional BYOK Cloud Providers (`internal/loopgen`):** Zero-internal-import leaf package implementing Google Gemini Interactions API (`POST /v1beta/interactions` for `gemini-omni-1.2-flash` with `GEMINI_API_KEY`) and `fal.ai` Queue API (`POST https://queue.fal.run/<model>` with `FAL_KEY`, including optional Tier 3 audio-excerpt slicing via `render.ExtractAudioExcerpt`), `os.OpenRoot`-confined LRU content-addressed cache (`DefaultMaxCacheBytes = 2 GiB`), `0600` credential resolution with env precedence & secret redaction, same-origin API key download guards, streaming `OutputVideoWriter` downloads, and server-side spend confirmation (`ConfirmCostUSD`) in `mixer.GenerateLoop` (enforced before loading bounded `<= 64 MiB` inline source bytes).

---

## 5. Automated End-to-End Verification Plan
`internal/mixer/e2e_test.go` synthesizes test assets in `t.TempDir()` and executes real `ffmpeg`/`ffprobe` pipelines across three suites:
- **`TestE2EPipeline` (Paths A–D):**
  - **Test 1 (Path A):** Video loop, no overlays, `--crossfade 1` (`7.0s`).
  - **Test 2 (Path B):** Video loop, `--overlay-titles`, `--normalize` (`8.0s`).
  - **Test 3 (Path C):** Static image, `--overlay-titles` (`8.0s`).
  - **Test 4 (Path D Default):** Omitted `--bg`, `bars`, `--visualizer-glow` (`8.0s`), verifying `bt709` color signaling and neutral true-black background chroma via `signalstats` (`YAVG <= 17.0`, `126 <= UAVG/VAVG <= 130`).
  - **Test 5 (Path D Blackout):** Omitted `--bg`, `black` (`2 fps` `-tune stillimage`), verifying `1920x1080` H.264/AAC and near-zero pixel luminance (`YAVG <= 17.0`).
  - **Test 6 (Path D Dark/Sleep Controls):** Omitted `--bg`, `ember`, `--visualizer-brightness 40`, `--fade-to-black 1m` (short test Mix checking fade omission when `st >= totalDuration`), `--overlay-titles`, `--dim-titles` (`8.0s`).
  - **Test 7 (Path D 1440p QHD):** Omitted `--bg`, `waves`, `--visualizer-resolution 1440p`, `--visualizer-glow`, `--overlay-titles` (`8.0s`), verifying `2560x1440` `h264`/`aac` output and BT.709 tags.
- **`TestE2ESegmentedPerTrackMedia` (Engine Option A):**
  - **Test A (Mixed-Media Segmented Dual-Layer Mix):** 4 synthesized `.mp3` Tracks + widescreen 16:9 PNG (`Fullscreen`), looping `.mp4` (`Fullscreen`), square 1:1 PNG (`Art Card` over Path D `bars` Layer 0), and fallback (`L0 Only`) with `--track-media auto`, `--crossfade 1`, `--overlay-titles`, and `--track-transition dip`, verifying `1920x1080` `h264`/`bt709` + `aac`, duration, and `timestamps.txt`.
  - **Test B (Embedded ID3 `attached_pic` + Sidecar Precedence):** Synthesizes an `.mp3` with embedded MJPEG `attached_pic` and a second `.mp3` with both embedded art and a widescreen `.png` sidecar, verifying embedded art extraction, sidecar precedence, and valid `1920x1080` H.264/AAC output.
- **`TestE2ESegmentedAnimatedLoopAndBeatReactive` (Local `$0.00` Animated Loops + Beat-Reactive):**
  - Synthesizes two 120 BPM percussive `.mp3` Tracks, a static Layer 0 backdrop PNG, and a Track 1 sidecar PNG; runs `mixer.Run` with `--animate-loops`, `--beat-reactive`, `--track-media auto`, and `--overlay-titles`, asserting `1920x1080`, uniform `30 fps`, `bt709`, video + audio streams, duration, and `timestamps.txt`.

---

## 6. Embedded Web & Mobile Studio (`ytmix ui`) & MCP (`ytmix mcp`)

`ytmix ui` embeds static HTML/CSS/JS assets (`internal/ui/assets` via `embed.FS`, zero external CDN dependencies) inside a standard-library `net/http` server (`internal/ui/server.go`).

- **Subcommand Flags:** `--host` (default `127.0.0.1`), `--port` (default `8080`), `--no-open`, `--audio-dir`, `--bg`, `--out-dir`, `--out`, `--timestamps`, and repeatable `--allow-dir`.
- **Host / Path Security Boundary:** Loopback sessions (`127.0.0.1` / `::1`) allow reading local `--audio-dir` / `--bg` / `--allow-dir` paths (`localPathsAllowed: true`), configuring BYOK keys (`GET`/`PUT /api/providers`, masked status only), and dispatching paid cloud AI loop providers (`gemini`/`fal`) with explicit pre-flight `confirmCostUsd`. Binding non-loopback addresses (`0.0.0.0` for LAN/mobile access) restricts local filesystem browsing/paths, `/api/providers`, and paid cloud loop providers (`403`) while continuing to permit browser uploads, per-Track media uploads, `$0.00` Local Beat-Motion / Seam Repair loops, and **`bgMode: "visualizer"` / `"black"`** renders.
- **Health & Discovery (`GET /api/health`):** Reports `ffmpeg`/`ffprobe` availability, cached hardware `encoder`, sorted `visualizers` (`14` specs with per-host `available` capability booleans from `render.PresetAvailable` + cached `sync.Once` `DetectFilters`; the 13 audio-reactive entries report `filter: "pure-go"` and `available: true` whenever `ffmpeg` is present, while `"black"` reports `filter: "color=c=black"` and requires `"color"`), `visualizerThemes` (`12` palettes), and `visualizerResolutions` (`3` specs).
- **Dual-Layer Composer, Bottom Loop Dock & Auditioning:**
  - `01 Tracks & Sequence` enables **Per-Track Visuals (`--track-media`)** with global Layout (`Auto`, `Fullscreen`, `Art Card`) and Transition (`Cut`, `0.5s Black Dip`) selectors, HTML5 drag-and-drop Track reordering, per-Track `Fullscreen` / `Art Card` / `L0 Only` toggles + `Loop`/BPM badges, an inline `Media▾` picker, and **Option 3 Bottom `Track Visual` & Loop Dock** (synced framing pills, `Static File` / `Animate Loop` switcher, BPM detection, pre-flight cost estimate, collapsible `Fine-tune` drawer, and async SSE progress).
  - `02 Background Visual (Layer 0 · Mix Backdrop)` provides **Upload File** (plus `Animate Loop for Layer 0 Mix Backdrop` wired live into Stage Preview and `/api/render` via `useBackdropLoop`), **Local Path**, **Auto Visualizer** (14 presets, 12 Color Themes + Custom 3-channel color picker, Subtle Glow, Output Resolution, Darkness & Sleep controls), and **Black (#000)** tabs.
  - Session-scoped endpoints (`POST`/`GET`/`DELETE /api/sessions/{sessionId}/tracks/{trackId}/media`, `POST /api/sessions/{sessionId}/tracks/{trackId}/bpm`, `POST /api/sessions/{sessionId}/tracks/{trackId}/loop/{estimate,generate}`, `POST /api/sessions/{sessionId}/backdrop/loop/{estimate,generate}`, `GET /api/sessions/{sessionId}/backdrop/loop`, `GET /api/loop-jobs/{id}/events`) enforce same-origin checks, `http.MaxBytesReader` caps, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store`, and `ADR-0002` loopback isolation.
  - `16:9 Stage Preview` composites Layer 0 (black / image / video / animated backdrop loop / 60fps `<canvas>` visualizer) underneath Layer 1 (`Fullscreen`, `Art Card`, or `L0 Only`) + `Title Overlay`, connects **Audition Selected Track** to `GET /api/sessions/{sessionId}/tracks/{trackId}/audio` via Web Audio API `AnalyserNode`, and offers **Download Manifest JSON** for CLI `--track-media` export.
- **SSE Telemetry & Completion Sound:** Active Mix renders stream `mixer.TelemetrySink` progress over `GET /api/render/{id}/events`, and async loop generation jobs (`?async=1`) stream progress/completion over `GET /api/loop-jobs/{id}/events`. The render dock includes an enabled-by-default **Completion sound** toggle, preset selector (`chime`, `tape`, `ding`, `ambient`), and `Preview` button persisted in `localStorage` (`ytmix.sound.*`), using a dedicated Web Audio API `AudioContext` unlocked on `Render Mix` click to play the selected cue on `"complete"` and a muted descending two-tone cue on render `"error"`.
- **MCP Server (`ytmix mcp`):** Registers `estimate_track_loop` and `generate_track_loop` alongside Mix planning/rendering tools, exposing canonical `camelCase` schemas and outputs (including `effectStyle` and `layerMode` parity and fail-closed legacy `snake_case` input alias translation) and delegating directly to `mixer.EstimateLoop` and `mixer.GenerateLoop` (always silent).
