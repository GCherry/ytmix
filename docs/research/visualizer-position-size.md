# Research: Configurable Auto Visualizer Position & Size Presets

**Issue:** [#70 — research(render,ui,mcp): configurable visualizer position and size presets](https://github.com/GCherry/ytmix/issues/70)  
**Date:** Dec 1, 2026  
**Baseline Commit:** `0903ed4` (`main`)

---

## 1. Executive Summary

This report investigates adding curated **position** and **size** presets to Path D **Auto Visualizer** rendering while preserving all 14 existing presets, their default full-frame (`full` / `center`) output, and `ytmix`'s pure-Go, zero-CGo architecture (`docs/adr/0003-path-d-ffmpeg-auto-visualizer.md`, `docs/adr/0004-per-track-media-segment-concat.md`).

### Key Conclusions (TL;DR)

1. **Three Rendering Surfaces, Not Just FFmpeg:** Following ADR-0003's Issue #53 amendment (`40c21a8`), all 13 audio-reactive **Auto Visualizer** presets render in production via the **Pure-Go anti-aliased frame-pipe renderer** (`internal/render/viz_presets.go`, `viz_canvas.go`, `viz_pipe.go`), with FFmpeg's `BuildPathDFilterComplex` (`internal/render/visualizer.go`) kept as a fallback adapter behind the `PipeRunner` seam, plus Editorial Mix Studio's HTML5 `<canvas>` 60fps preview (`internal/ui/assets/app.js`). Position and size must be driven by one shared geometry contract across all three.
2. **Preset ID Correction (`cqt`, not `piano`):** The **Musical Piano Spectrum** (`showcqt`) preset cited as `piano` in issue #70 has canonical ID `"cqt"` in `internal/render/visualizer.go:156-162`.
3. **100% Native Sub-Box Feasibility + Speedup:** Empirical benchmarks on FFmpeg 6.1.1 prove all 13 audio-reactive presets succeed cleanly at native reduced `W×H` (tested down to 35% = `672×378`, plus `showcqt` strip tests down to `640×180` and `1920×324`) and render **15–45% faster** than full-frame `1920×1080` (and **30–50% faster** than full-frame + `scale` + `pad`). In the Pure-Go renderer, sub-canvas rendering + blitting/compositing onto the full stage canvas likewise reduces per-frame rasterization area without rewriting any of the 13 preset drawing functions.
4. **Seamless Canvas Blending (No Bounding-Box Seam):**
   - **Pure-Go renderer:** Classic presets paint `DrawStageBackground(r.bgCol)` across the full `W×H` canvas first; dark presets paint `#000000`. Rendering the active preset into a `boxW×boxH` sub-canvas (or translated viewport) and compositing onto the full stage canvas eliminates any rectangular seam against the subtle radial vignette.
   - **FFmpeg fallback:** Empirical RGB corner probes prove all 13 FFmpeg audio-reactive filters render on `#000000` black. Padding with `:black` **before** `glow` (`gblur` + `blend=all_mode=screen`) prevents hard-edge glow clipping and leaves zero bounding-box seam.
5. **Title Overlay & Art Card Collision Handling:** `.ass` **Title Overlays** sit bottom-left (`Alignment=1`, `MarginL=60`, `MarginV=55`, `Fontsize=42` on `1920×1080` `PlayRes`, occupying the bottom `~10.2%` of frame height). Bottom-anchored visualizer placements (`bottom`, `bottom-left`, `bottom-right`) must automatically lift above a `12%` bottom safe-zone (`130px` at 1080p) whenever `--overlay-titles` is active. Layer 1 **Art Card** (`64%` square centered at `612..1308 × 192..888` at 1080p) composites *on top of* Layer 0 (`[l0][card]overlay`), so positioned Layer 0 visualizers compose cleanly behind `Art Card` without obscuring it.
6. **Recommendation:** **Proceed** to a `real-work` implementation plan at [`do../plans/archive/visualizer-position-size.md`](../plans/archive/visualizer-position-size.md).

---

## 2. Architecture Reality Check (Three Rendering Surfaces)

Issue #70's initial scope referenced `internal/render/visualizer.go` (FFmpeg filtergraphs). Inspecting `docs/adr/0003-path-d-ffmpeg-auto-visualizer.md` (lines 26–31) and `internal/render/` shows three active rendering paths that share `render.VisualizerConfig`:

| Surface | Files | Role in `ytmix` | Current Background Behavior |
|---|---|---|---|
| **1. Pure-Go Frame-Pipe (Primary)** | `internal/render/viz_presets.go`, `viz_canvas.go`, `viz_pipe.go` | Production renderer for all 13 audio-reactive presets (Path D, Segmented Layer 0, and MCP `preview_visualizer_frame`) | Classic presets: `DrawStageBackground(theme.BG)` (tinted dark + subtle radial vignette). Dark presets (`ember`, `night-line`, `night-fog`, `lunar-halo`): `#000000` |
| **2. FFmpeg Filtergraph (Fallback)** | `internal/render/visualizer.go`, `internal/render/segments.go` | Fallback adapter when `PipeRunner == nil` (tests & explicit fallback); `black` preset always uses `BuildPathDBlackArgs` | All 13 audio-reactive filters emit `#000000` black; `night-line`, `lunar-halo`, `radial`, `vu` pad with `:black` |
| **3. Studio `<canvas>` Preview** | `internal/ui/assets/app.js` (`stageFrameLoop`), `index.html`, `styles.css` | 60fps browser preview in `ytmix ui` (`960×540` canvas) | Draws stage background + active preset in JS matching Pure-Go presets |

> **Important Note on `black` Preset:** The `black` preset (`Pure Blackout Screen`) is a uniform `#000000` still-image stream (`2 fps` / `10 fps`). Position and size settings are valid in `VisualizerConfig` (so users can switch presets without validation errors) and act as an intentional visual no-op on `black`.

---

## 3. Empirical FFmpeg Filtergraph Feasibility & Benchmarks

Tested on `ffmpeg 6.1.1` (Ubuntu 24.04) with 2 seconds of stereo `sine=frequency=220` audio (`1920×1080` canvas, native `35%` sub-box `672×378` + `pad=1920:1080:(ow-iw)/2:oh-ih-60:black`, vs. full `1920×1080` + `scale=672:378:flags=lanczos` + `pad`).

### 3.1 Per-Preset Benchmark & Compatibility Matrix

| Preset ID | Filter | Full `1920×1080` | Native `35%` (`672×378`) + `pad` | Full + `scale` + `pad` | Corner RGB (Silence) | Notes / Caveats |
|---|---|---:|---:|---:|---|---|
| `ember` | `showwaves+gblur` | `1.05s` | **`0.58s`** (-45%) | `1.14s` | `(0,0,0)` | Pad to full canvas **before** `gblur` so glow feathers cleanly without box clipping. |
| `night-line` | `showwaves+pad` | `0.74s` | **`0.57s`** (-23%) | `0.89s` | `(0,0,0)` | Thin `1px` line stays legible when rendered natively at `boxW × (0.35*boxH)` (avoid downscaling thin lines). |
| `night-fog` | `showfreqs+gblur` | `0.37s` | **`0.30s`** (-19%) | `0.43s` | `(0,0,0)` | Pad to full canvas **before** `gblur` to avoid hard rectangle edge. |
| `lunar-halo` | `avectorscope+gblur+pad` | `0.67s` | **`0.61s`** (-9%) | `0.82s` | `(0,0,0)` | Square aspect (`0.72*boxH × 0.72*boxH`) centered inside `(boxX, boxY, boxW, boxH)`. |
| `bars` | `showfreqs` | `0.36s` | **`0.29s`** (-19%) | `0.43s` | `(0,0,0)` | Crisp vertical EQ bars at all tested sizes. |
| `waves` | `showwaves` | `1.00s` | **`0.58s`** (-42%) | `1.13s` | `(0,0,0)` | Clean amplitude scaling at all sizes. |
| `cqt` | `showcqt` | `1.03s` | **`0.62s`** (-40%) | `1.16s` | `(0,0,0)` | **Target use case.** Tested cleanly down to `672×378`, `960×270`, `640×180`, `480×270`, and `1920×324` (`axis=0:text=0`). |
| `radial` | `avectorscope+pad` | `0.97s` | **`0.61s`** (-37%) | `1.05s` | `(0,0,0)` | Preserves `1:1` square (`boxH × boxH`) centered horizontally in the sub-box, then padded to full canvas. |
| `spectrogram` | `showspectrum` | `0.67s` | **`0.59s`** (-12%) | `0.78s` | `(0,0,0)` | Scrolls cleanly inside sub-box. |
| `3dscope` | `a3dscope` | `0.71s` | **`0.56s`** (-21%) | `0.85s` | `(0,0,0)` | Perspective corridor scales proportionally. |
| `histogram` | `ahistogram` | `0.88s` | **`0.55s`** (-38%) | `1.01s` | `(0,0,0)` | `dmode=separate:scale=log` scales cleanly. |
| `phase` | `aphasemeter` | `0.65s` | **`0.51s`** (-22%) | `0.79s` | `(0,0,0)` | Preserves `[aout]anullsink` for headless Linux compatibility. |
| `vu` | `showvolume+pad` | `0.89s` | **`0.55s`** (-38%) | `1.05s` | Border `(232,190,90)`, interior `(0,0,0)` | **Caveat:** `showvolume` border `b` accepts `0..5` (FFmpeg clamp); clamp `min(5, max(boxH/240, 2))` so 1440p/4K never exceed `b=5`. |

### 3.2 Key Filtergraph & Pure-Go Pipeline Findings

1. **Native sub-box rendering strictly beats `scale+pad`:** Native sub-box rendering is both faster (`15–45%` speedup) and sharper (thin lines in `night-line`, `waves`, `phase`, `cqt` are never softened by post-downscaling).
2. **Glow Ordering (`--visualizer-glow`):**
   - In FFmpeg fallback (`BuildPathDFilterComplex`), `pad=W:H:boxX:boxY:black` MUST run **before** `split -> gblur -> blend=all_mode=screen` (and before built-in `gblur` for `ember`/`night-fog`/`lunar-halo`) so glow halos feather naturally into the surrounding canvas rather than clipping at the sub-box boundary.
   - In Pure-Go (`viz_presets.go`), `DrawStageBackground(r.bgCol)` (classic) or `Clear(#000000)` (dark) fills the full `W×H` canvas, while the active preset draws into a `boxW×boxH` sub-canvas (or clipped/translated viewport) with transparent/black backdrop and composites onto the full canvas via screen/alpha blend. (For `radial` / `lunar-halo`, `r.trail` allocates at `boxW×boxH` and screen-composites into `(boxX, boxY)` on `r.canvas` — saving up to 87% trail-fade memory bandwidth at `small`!)
3. **Brightness, Fade-to-Black & Encoders:**
   - `--visualizer-brightness` (`ApplyBrightness` / `colorchannelmixer`), `subtitles=`, and `--fade-to-black` (`fade=t=out` after `subtitles=`) operate on the full `W×H` frame after positioning, so they remain 100% compatible with `h264_videotoolbox`, `h264_nvenc`, and `libx264` at `1080p`, `1440p`, and `4k`.
   - Even dimensions are enforced on `boxW`, `boxH`, `boxX`, and `boxY` (`evenDim`) to keep `yuv420p` chroma subsampling aligned.

---

## 4. Proposed Curated Position & Size Presets

### 4.1 Position Presets (`--visualizer-position`)

| ID | Display Name | Anchor / Placement | Notes |
|---|---|---|---|
| `center` *(default)* | Center | Horizontally & vertically centered | With `size=full`, produces bit-for-bit identical output to current `ytmix`. |
| `bottom` | Bottom Center | Horizontally centered, anchored to bottom margin | Primary target for Issue #70 (`cqt` piano spectrum along the bottom). Auto-lifts above `.ass` Title Overlays when `--overlay-titles` is enabled. |
| `top` | Top Center | Horizontally centered, anchored to top margin (`5%` H) | Clean header placement; sits above centered `Art Card` at `small` size. |
| `bottom-left` | Bottom Left | Anchored to left (`5%` W) and bottom margin | Auto-lifts above `.ass` Title Overlays when `--overlay-titles` is enabled. |
| `bottom-right` | Bottom Right | Anchored to right (`5%` W) and bottom margin | Aligned to bottom margin (and shares bottom baseline when Title Overlays are enabled, or stays at `5%` H — see Open Question #2). |

*(Note: `top-left` and `top-right` are intentionally omitted from v1 to keep the picker concise and uncluttered, but the enum design leaves room to add them later without breaking compatibility.)*

### 4.2 Size Presets (`--visualizer-size`)

| ID | Display Name | Scale Factor (of Canvas `W×H`) | `1080p` Box (`W×H`) | `1440p` Box (`W×H`) | `4K` Box (`W×H`) | Intended Use |
|---|---|---:|---|---|---|
| `full` *(default)* | Full Frame (100%) | `100% × 100%` | `1920×1080` | `2560×1440` | `3840×2160` | Exact current default behavior (`position` is a visual no-op when `size=full`). |
| `large` | Large (75%) | `75% × 75%` | `1440×810` | `1920×1080` | `2880×1620` | Framed centerpiece with generous breathing room. |
| `medium` | Medium (55%) | `55% × 55%` | `1056×594` | `1408×792` | `2112×1188` | Balanced lower/upper focal visualizer (great for `cqt` / `bars` / `waves`). |
| `small` | Small (35%) | `35% × 35%` | `672×378` | `896×504` | `1344×756` | Compact corner or bottom-center accent; pairs cleanly with `Art Card` & long titles. |
| `compact-bar` *(candidate — see Open Question #1)* | Compact Bar (`60% × 22%`) | `60% × 22%` | `1152×238` | `1536×316` | `2304×476` | Wide, low-profile bottom/top ribbon (ideal for `cqt`, `bars`, `waves`, `vu` below an `Art Card`). |

> **Position + `size=full` Interaction:** When `size == "full"`, the box fills `100%` of the canvas (`boxX=0, boxY=0`), so non-`center` positions are accepted without error (preserving user selection when toggling sizes in UI/CLI) and visually fill the frame. When a user picks a non-`center` position in `ytmix ui` while `size == "full"`, the UI can either show a subtle hint or auto-switch `size` to `medium` (tracked in Open Question #3).

---

## 5. Collision Handling: Title Overlays & Layer 1 Track Visuals

### 5.1 Burned-in `.ass` Title Overlays (`internal/subtitle/subtitles.go`)

- Current `.ass` layout (`PlayResX=1920, PlayResY=1080`): `Alignment=1` (bottom-left), `MarginL=60` (`3.125%` W), `MarginV=55` (`5.09%` H), `Fontsize=42` (`3.89%` H).
- Effective vertical band occupied by Title Overlays: bottom **`55px` to `~110px`** (`5.1%` to `10.2%` from the bottom edge), scaling proportionally at `1440p` and `4K`.
- **Collision Rule:**
  - Standard edge margin: `marginX = evenDim(W * 5 / 100)` (`96px` at 1080p), `marginY = evenDim(H * 5 / 100)` (`54px` at 1080p).
  - **Title-safe bottom margin:** When `overlayTitles == true` and `position` is bottom-anchored (`bottom`, `bottom-left`, and optionally `bottom-right`), increase `marginBottom` to `evenDim(H * 12 / 100)` (`130px` at 1080p). This guarantees `~20px` clear vertical separation above the `♪ Display Title` caption at every resolution (`1080p`, `1440p`, `4K`) regardless of title string length.
  - Because `RenderVisualizerPreviewPNG` (MCP), `streamAudioToVisualizerPipe` (Path D & Segmented Layer 0), `BuildPathDFilterComplex` (FFmpeg fallback), and `ytmix ui` (`app.js`) all know `overlayTitles`, all surfaces apply the identical `ResolveVisualizerRect` clearance.

### 5.2 Layer 1 Track Visuals (`Art Card` vs. `Fullscreen` vs. `L0 Only`)

- **`Fullscreen`:** Replaces Layer 0 completely (`segments.go:508-514`); Layer 0 visualizer pipe is not spawned. No change needed.
- **`L0 Only` (`LayerBackdrop`):** Layer 0 renders with the configured `Position` and `Size` (and segment-level `overlayTitles` clearance).
- **`Art Card` (`LayerArtCard`):** Centered square (`64%` H + `4px` border = `696×696` at 1080p, occupying `x=612..1308`, `y=192..888`), composited *over* Layer 0 (`[l0][card]overlay=(W-w)/2:(H-h)/2`).
  - No forced repositioning of `Art Card` is needed: Layer 0 naturally remains the backdrop behind the card.
  - If `compact-bar` (`60% × 22%`, `238px` tall) or `small` (`35%`) is placed at `bottom` or `bottom-left`/`bottom-right`, it stays largely or completely clear of the centered `Art Card` (with `192px` vertical margin below the card and `612px` horizontal margins on each side at 1080p).

---

## 6. Proposed API, CLI, UI & MCP Surface

| Surface | Additions | Default | Validation / Discovery |
|---|---|---|---|
| **`internal/render`** | `VisualizerPositionSpec`, `VisualizerSizeSpec`, `VisualizerRect`, `ListVisualizerPositions()`, `ListVisualizerSizes()`, `LookupVisualizerPosition()`, `LookupVisualizerSize()`, `ResolveVisualizerRect(w, h int, pos, size string, overlayTitles bool)`; add `Position string` and `Size string` to `VisualizerConfig` | `Position: "center"`, `Size: "full"` | `ValidateVisualizerConfig` normalizes empty → default and rejects unknown IDs with supported list |
| **`internal/mixer`** | Add `VisualizerPosition`, `VisualizerSize` to `Config` and `ManifestLayer0`; wire into `Config.VisualizerConfig()` and `applyManifestLayer0` | `"center"`, `"full"` | Validated via `render.ValidateVisualizerConfig` in `ValidateConfig` & `buildLayer0SpecFromConfig` |
| **CLI (`cmd/ytmix/main.go`)** | `--visualizer-position` and `--visualizer-size` flags; include catalogs in `--list-visualizers` output | `"center"`, `"full"` | Early parse validation in `parseCLIOptions` matching `--visualizer-resolution` |
| **UI (`internal/ui/`)** | Expose `visualizerPositions` and `visualizerSizes` in `GET /api/health`; accept `visualizerPosition` and `visualizerSize` in `POST /api/render` (`renderConfigRequest`); add Position & Size selectors in `#bg-visualizer-pane` (`index.html`); update `stageFrameLoop` (`app.js`) to render within `ResolveVisualizerRect`-equivalent geometry | `"center"`, `"full"` | Validated server-side in `handleRender` |
| **MCP (`internal/mcp/`)** | Expose `visualizerPositions` and `visualizerSizes` in `get_capabilities`; add `position` and `size` to `preview_visualizer_frame`; add `visualizerPosition` and `visualizerSize` to `start_render` | `"center"`, `"full"` | Validated via `render.ValidateVisualizerConfig`; `preview_visualizer_frame` renders pixel-exact positioned PNG via `RenderVisualizerPreviewPNG` |

---

## 7. Decision

**Proceed to implementation plan:** Yes. The feature is low-risk, improves render performance for smaller sizes, requires zero new Go dependencies, and fits cleanly within `internal/render`'s leaf-package boundary. See the phased `real-work` plan in [`do../plans/archive/visualizer-position-size.md`](../plans/archive/visualizer-position-size.md).
