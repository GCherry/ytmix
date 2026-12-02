# Configurable Auto Visualizer Position & Size Presets

**Origin:** Dec 1, 2026 — [Issue #70](https://github.com/GCherry/ytmix/issues/70) (research findings in [`do../../research/visualizer-position-size.md`](../../research/visualizer-position-size.md))

Add curated **position** (`--visualizer-position`) and **size** (`--visualizer-size`) presets to Path D **Auto Visualizer** rendering across the Pure-Go frame-pipe engine, FFmpeg filtergraph fallback, CLI, Editorial Mix Studio UI, and MCP tools while keeping all 14 presets and default `full` / `center` behavior unchanged.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `GCherry/ytmix` — read [`AGENTS.md`](../../../AGENTS.md) before building or testing.

**Branch:** `feature/visualizer-position-size` off `main`.

**Domain docs:** [`GLOSSARY.md`](../../../GLOSSARY.md), [`do../../adr/0003-path-d-ffmpeg-auto-visualizer.md`](../../adr/0003-path-d-ffmpeg-auto-visualizer.md), [`do../../adr/0004-per-track-media-segment-concat.md`](../../adr/0004-per-track-media-segment-concat.md).

**Related skills:** `tdd` (verification), `code-review` (pre-merge), `real-work` (plan write-back & archival).

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| — | _(No open questions remaining)_ | — | — | — |

### Resolved

| # | Question | Resolution |
|---|---|---|
| ~~1~~ | ~~Include 5th `compact-bar` (`60% × 22%`) size preset alongside `full`/`large`/`medium`/`small`?~~ | Resolved Dec 1, 2026 02:24:00 PM PST — **Yes** (User confirmed). Ship 5 size presets: `full` (100%), `large` (75%), `medium` (55%), `small` (35%), `compact-bar` (`60% × 22%`). |
| ~~2~~ | ~~Lift all three bottom positions (`bottom`, `bottom-left`, `bottom-right`) uniformly above `12%` Title Overlay safe-zone when `--overlay-titles` is enabled?~~ | Resolved Dec 1, 2026 02:24:00 PM PST — **Yes** (User confirmed). Lift all three bottom positions uniformly to `12%` H (`130px` at 1080p). |
| ~~3~~ | ~~Auto-switch `Size` from `full` → `medium` in `ytmix ui` when clicking a non-`center` position?~~ | Resolved Dec 1, 2026 02:24:00 PM PST — **Yes** (User confirmed). Auto-switch in `ytmix ui` only; CLI/MCP preserve explicit flags without mutation. |

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Rendering Engine Parity | Implement shared geometry (`ResolveVisualizerRect`) across all three surfaces: (1) Pure-Go frame-pipe renderer (`viz_presets.go`, `viz_canvas.go`, `viz_pipe.go`), (2) FFmpeg filtergraph fallback (`visualizer.go`, `segments.go`), and (3) Editorial Mix Studio `<canvas>` preview (`internal/ui/assets/app.js`). |
| Canonical Vocabulary & Preset IDs | Follow `GLOSSARY.md` (`Auto Visualizer`, `Path D`, `Mix Backdrop`, `Track Visual`, `Art Card`, `Title Overlay`) and use canonical preset ID `cqt` (not `piano`). No new ADR or glossary mutation required. |
| Default & Backward Compatibility | Defaults are `Position: "center"` and `Size: "full"`. When `Size == "full"`, Pure-Go bypasses sub-canvas allocation/blitting and FFmpeg omits extra `pad` stages (bit-for-bit identical to current output). `black` accepts any valid position/size as a visual no-op. |
| Position Preset Set (v1) | Curated 5-option set: `center` (default), `bottom`, `top`, `bottom-left`, `bottom-right`. |
| Size Preset Set & Custom `WxH` (v1) | Curated 5-option set (`full` 100% default, `large` 75%, `medium` 55%, `small` 35%, `compact-bar` 60%×22%) **plus** custom pixel dimensions (`WxH`, e.g., `1200x260`, min `160×90`, max active resolution `W×H`, even-aligned via `evenDim`). |
| Title Overlay Auto-Relocation | When `--overlay-titles` is enabled and `Size != "full"` with a bottom-anchored position (`bottom`, `bottom-left`, `bottom-right`), automatically relocate `.ass` Title Overlays to **top-left** (`Alignment=7`, `MarginL=60`, `MarginV=55` via `subtitle.ASSOptions.TopAlign`), allowing bottom visualizers to sit cleanly at the standard `5%` bottom edge margin (`54px` at 1080p). For `center`, `top`, and `full`, Title Overlays stay bottom-left (`Alignment=1`). |
| Studio UI Auto-Size Ergonomics | In `ytmix ui`, clicking a non-`center` position while `Size` is `full` automatically switches `Size` to `medium` so the live `<canvas>` preview visibly moves. CLI and MCP preserve explicit flags without mutation. |
| Pure-Go Seamless Compositing | Paint `DrawStageBackground(r.bgCol)` (classic) or `#000000` (dark) across the full `W×H` canvas, render the active preset into a `boxW×boxH` sub-canvas (with `#000000` background), and screen/alpha-composite at `(boxX, boxY)` so there is zero rectangular seam on the vignette. |
| FFmpeg Fallback Pipeline Order | Render natively at `(boxW, boxH)` (15–45% faster than full-frame), enforce `evenDim` on `boxW`/`boxH`/`boxX`/`boxY`, `pad=W:H:boxX:boxY:black` **before** `gblur`/`blend=all_mode=screen`, and clamp `showvolume` border `b` to `min(5, max(boxH/240, 2))`. |
| Layer 1 Composition (`Art Card` / `Fullscreen`) | Keep Layer 1 `Art Card` centered (`64%` H) on top of Layer 0 (`[l0][card]overlay`); `Fullscreen` continues to replace Layer 0 completely; `L0 Only` uses configured Layer 0 position & size. |
| Leaf Package Boundaries | Keep `internal/render` zero-internal-import and zero new external dependencies (`go.mod` / `.golangci.yml` `depguard` unchanged). |

## Grill

**Recorded:** Dec 1, 2026 03:50:00 AM PST

### Design tree

```text
Visualizer Position & Size (Issue #70)
├── Engine coverage
│   ├── G1: Pure-Go frame-pipe + FFmpeg fallback + Studio <canvas> parity [Critical → Auto-applied]
│   └── G4: Default center+full fast path & black no-op [Low-risk → Auto-applied]
├── Domain vocabulary & docs
│   └── G2: Canonical GLOSSARY terms + cqt ID (no ADR needed) [Critical → Auto-applied]
├── Geometry & filtergraph safety
│   ├── G3: Pad before glow, evenDim alignment, showvolume b<=5 clamp [Critical → Auto-applied]
│   ├── Q1: Size preset set (4 proportional vs + compact-bar strip) [Other → Open Question #1]
│   └── Q2: Title Overlay safe-zone on bottom-right vs uniform bottom lift [Other → Open Question #2]
└── Studio UI ergonomics
    └── Q3: Auto-switch full → medium when picking non-center position in UI [Other → Open Question #3]
```

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Wire position/size into Pure-Go frame-pipe renderer (`viz_presets.go`/`viz_pipe.go`), FFmpeg fallback (`visualizer.go`/`segments.go`), and Studio `<canvas>` (`app.js`) — ADR-0003 Issue #53 made Pure-Go the primary production engine. | Decisions, Wave 1, Wave 2 |
| G2 | Critical | Align all plan terms to `GLOSSARY.md` and correct Issue #70's `piano` ID reference to canonical `cqt`; skip new ADR (does not meet `domain-modeling` 3-criteria bar). | Decisions, Research Report |
| G3 | Critical | In FFmpeg fallback, `pad` to full canvas **before** `glow`/`gblur`, enforce `evenDim` on sub-box coordinates, and clamp `showvolume` `b <= 5`. | Decisions, Phase 1B |
| G4 | Low-risk | Preserve bit-for-bit identical fast path when `Size == "full"` and treat `black` preset as an intentional visual no-op. | Decisions, Phase 1A & 1B |

### Remaining (Other → Open Questions)

Mirrored in **Open Questions** (#1–#3) and asked to the user in this turn before Wave 1 begins.

## Parallel Execution

| Wave | Phases | Parallel? | Agent count | Gate |
|------|--------|-----------|-------------|------|
| **0** | 0 | No | 1 | User approves plan & resolves Open Questions #1–#3 |
| **1** | 1A, 1B | **Yes** | 2 | After Wave 0 (core `render` catalogs + Pure-Go engine in 1A; FFmpeg fallback + segmented Layer 0 in 1B — serialize shared `visualizer.go` edits or run 1A → 1B serially) |
| **2** | 2A, 2B | **Yes** | 2 | After Wave 1 (`mixer` + CLI in 2A; UI + MCP after `mixer.Config` fields land, or 2A → 2B/2C parallel) |
| **3** | 3 | No | 1 | After Wave 2 (E2E synthetic FFmpeg verification, docs/spec sync, lint & full test suite) |

## Wave 0: Research, Plan & Scope Lock <!-- serial -->

**Triggered by:** User — Dec 1, 2026 03:50:00 AM PST

### Phase 0: Research Report, Plan Authoring & User Sign-Off

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 1, 2026 03:50:00 AM PST

- [x] Inspect codebase (`internal/render`, `internal/subtitle`, `internal/mixer`, `cmd/ytmix`, `internal/ui`, `internal/mcp`) and ADRs (`0003`, `0004`)
- [x] Run empirical FFmpeg 6.1.1 benchmarks & corner-RGB probes across all 13 audio-reactive presets
- [x] Write cited research report to [`do../../research/visualizer-position-size.md`](../../research/visualizer-position-size.md)
- [x] Write durable `real-work` plan with post-write `## Grill` to [`docs/plans/visualizer-position-size.md`](visualizer-position-size.md) and register in [`docs/plans/README.md`](README.md)
- [x] Claim Issue #70 (`@me`, `work-started`, kickoff comment)
- [x] User resolved Open Questions #1–#3 ("yes to all")
- [x] User reviews interactive prototype and gives green light to start Wave 1 (`Engineering`)

#### Verification Plan

- Verified `do../../research/visualizer-position-size.md` and `docs/plans/visualizer-position-size.md` exist with canonical `GLOSSARY.md` terms and zero Open Questions remaining.
- Verified Issue #70 assigned to `@GCherry`, labeled `work-started`, and kickoff comment posted (`#issuecomment-7310245600`).
- Built and iterated interactive HTML5 `<canvas>` prototype v2 incorporating user feedback (Custom `W×H` dimensions + automatic top-left Title Overlay relocation for bottom-anchored visualizers); user confirmed `"build it"`.

#### Phase Summary

Completed Dec 1, 2026 03:49:00 PM PST. Research, plan, interactive prototype v2, and all user scope decisions locked. Ready for Wave 1 (`Engineering`).

## Wave 1: Core `internal/render` Geometry & Dual-Engine Implementation <!-- serial -->

**Triggered by:** User ("build it") — Dec 1, 2026 03:49:00 PM PST

### Phase 1A: Catalogs, Geometry Resolver, `subtitle` Top-Align & Pure-Go Renderer

Status: Complete
**Triggered by:** Agent — Dec 1, 2026 03:49:00 PM PST

- [x] Add `VisualizerPositionSpec`, `VisualizerSizeSpec`, `VisualizerRect`, defaults (`DefaultVisualizerPosition = "center"`, `DefaultVisualizerSize = "full"`), `ListVisualizerPositions()`, `ListVisualizerSizes()`, `LookupVisualizerPosition()`, `LookupVisualizerSize()`, `ParseVisualizerSize(size string, maxW, maxH int)` (supporting both named presets and custom `WxH`, min `160×90`, max `maxW×maxH`, even-aligned), `VisualizerUsesTopTitleOverlay(pos, size string) bool`, and `ResolveVisualizerRect(canvasW, canvasH int, pos, size string)` in `internal/render/visualizer.go`
- [x] Extend `VisualizerConfig` with `Position string` and `Size string` and validate/normalize them (including custom `WxH` bounds against `Resolution`) in `ValidateVisualizerConfig`
- [x] Add `TopAlign bool` to `subtitle.ASSOptions` in `internal/subtitle/subtitles.go` (`Alignment=7` top-left when `true`, `Alignment=1` bottom-left when `false`; keeps `MarginL=60`, `MarginR=60`, `MarginV=55`) and add unit tests in `internal/subtitle/subtitles_test.go`
- [x] Update `newVisualizerRenderer` and `RenderFrame` in `internal/render/viz_presets.go` (plus helper composite method `ScreenBlit` & `transparentBG` in `viz_canvas.go`) to bypass sub-canvas when `Size == "full"` and otherwise composite a `boxW×boxH` sub-canvas onto the full `W×H` stage canvas at `(boxX, boxY)` with zero vignette seam (including `radial` & `lunar-halo` trail buffers)
- [x] Add table-driven unit tests in `internal/render/visualizer_test.go` and `internal/render/viz_engine_test.go` covering all positions × sizes (including custom `WxH` min/max/odd-rounding/rejection) × resolutions (`1080p`/`1440p`/`4k`), even-dimension invariants, `VisualizerUsesTopTitleOverlay`, `full`/`center` fast path, `black` no-op, and non-zero pixel bounds inside `ResolveVisualizerRect`

#### Verification Plan

- `go test -p 1 -short ./internal/render/... ./internal/subtitle/...` → exit `0` (`internal/render` `30.887s`, `internal/subtitle` `0.012s`).

#### Phase Summary

Completed Dec 1, 2026 04:14:00 PM PST. Added position/size catalogs, `ParseVisualizerSize`, `VisualizerUsesTopTitleOverlay`, `ResolveVisualizerRect`, `ASSOptions.TopAlign`, and seamless `ScreenBlit` sub-canvas compositing in Pure-Go `visualizerRenderer`.

### Phase 1B: FFmpeg Filtergraph Fallback & Segmented Layer 0 Parity

Status: Complete
**Triggered by:** Agent — Dec 1, 2026 03:51:00 PM PST

- [x] Update `buildPrimaryPresetChain` and `BuildPathDFilterComplex` in `internal/render/visualizer.go` to render natively at `(boxW, boxH)`, `pad=W:H:boxX:boxY:black` **before** `gblur`/`blend=all_mode=screen` when `Size != "full"`, and clamp `showvolume` border `b` to `<= 5`
- [x] Update `buildLayer0SegmentGraph` (`buildLayer0VisualizerChain`) in `internal/render/segments.go` so segmented FFmpeg fallback uses `ResolveVisualizerRect` and pads before glow
- [x] Add table-driven unit tests in `internal/render/visualizer_test.go` asserting exact filtergraph strings for `full` (unchanged), `bottom` + `compact-bar` (`cqt`), and `bottom-left` + custom `800x240` (`ember`) with pad before `gblur`

#### Verification Plan

- `go vet ./internal/render/...` → exit `0`.
- `go test -p 1 -short ./internal/render/...` → exit `0` (`30.887s`, including `TestPathDAllPresetsFFmpegSmoke`).

#### Phase Summary

Completed Dec 1, 2026 04:14:00 PM PST. FFmpeg fallback and segmented Layer 0 now render natively at sub-box dimensions and pad to full canvas before glow/blur.

## Wave 2: Mixer, CLI, Editorial Mix Studio UI & MCP Parity <!-- parallel after Phase 2A -->

**Triggered by:** Agent — Dec 1, 2026 03:53:00 PM PST

### Phase 2A: `internal/mixer` & `cmd/ytmix` CLI Wiring

Status: Complete
**Triggered by:** Agent — Dec 1, 2026 03:53:00 PM PST

- [x] Add `VisualizerPosition` and `VisualizerSize` to `mixer.Config` and `ManifestLayer0` in `internal/mixer/mixer.go`; map them in `Config.VisualizerConfig()`, `applyManifestLayer0`, and `buildLayer0SpecFromConfig`; set `subtitle.ASSOptions.TopAlign = render.VisualizerUsesTopTitleOverlay(pos, size)` when generating `titles.ass` (both full-mix and segmented)
- [x] Add `--visualizer-position` and `--visualizer-size` (presets or custom `WxH`) flags in `cmd/ytmix/main.go`, early parse validation in `parseCLIOptions`, and catalog listing in `--list-visualizers`
- [x] Add unit tests in `cmd/ytmix/main_test.go` for default values, valid/invalid flag & custom `WxH` rejection, and `--list-visualizers` output

#### Verification Plan

- `go test -p 1 -short ./internal/mixer/... ./cmd/ytmix/...` → exit `0` (`cmd/ytmix` `0.031s`, `internal/mixer` `375.085s`).

#### Phase Summary

Completed Dec 1, 2026 04:14:00 PM PST. CLI flags, manifest Layer 0 serialization/validation, and automatic top-left `.ass` Title Overlay relocation wired across full-mix and segmented pipelines.

### Phase 2B: Editorial Mix Studio UI (`internal/ui/`)

Status: Complete
**Triggered by:** Agent — Dec 1, 2026 03:55:00 PM PST

- [x] Expose `visualizerPositions` and `visualizerSizes` in `GET /api/health` (`internal/ui/server.go`)
- [x] Accept and validate `visualizerPosition` and `visualizerSize` (named preset or custom `WxH`) in `POST /api/render` (`internal/ui/handlers_render.go`) and forward to `mixer.Config`
- [x] Add Position & Size selectors + Custom `W × H` pixel inputs and `full → medium` auto-switch in `#bg-visualizer-pane` (`internal/ui/assets/index.html`, `styles.css`, `app.js`), persist in render/manifest/CLI payload, and update `stageFrameLoop` (`app.js`) to mirror `ResolveVisualizerRect` and automatic top-left Title Overlay relocation (`.stage-overlay.is-top`)
- [x] Add Go HTTP handler tests in `internal/ui/handlers_render_test.go` covering `/api/health` catalogs and `POST /api/render` invalid position & out-of-bounds custom `WxH` rejection

#### Verification Plan

- `node --check internal/ui/assets/app.js` → exit `0`.
- `go test -p 1 -short ./internal/ui/...` → exit `0` (`116.098s`).

#### Phase Summary

Completed Dec 1, 2026 04:14:00 PM PST. Studio UI exposes full position, size, and custom `W×H` controls with live 60fps canvas positioning and top-left title relocation.

### Phase 2C: MCP Server Tools (`internal/mcp/`)

Status: Complete
**Triggered by:** Agent — Dec 1, 2026 03:55:00 PM PST

- [x] Expose `visualizerPositions` and `visualizerSizes` in `get_capabilities` (`internal/mcp/capabilities.go`)
- [x] Add `position` and `size` (named preset or custom `WxH`) parameters to `preview_visualizer_frame` (`internal/mcp/plan.go`), pass through to `render.PreviewOptions`, and set `TopAlign` on generated preview `titles.ass` when `render.VisualizerUsesTopTitleOverlay` is true
- [x] Add `visualizerPosition` and `visualizerSize` parameters to `start_render` (`internal/mcp/render_jobs.go`) and map into `mixer.Config`
- [x] Add unit test assertions in `internal/mcp/capabilities_test.go` verifying 5 positions and 5 sizes

#### Verification Plan

- `go test -p 1 -short ./internal/mcp/...` → exit `0` (`0.153s`).

#### Phase Summary

Completed Dec 1, 2026 04:14:00 PM PST. MCP `get_capabilities`, `preview_visualizer_frame`, and `start_render` achieve full schema and runtime parity.

## Wave 3: End-to-End Verification, Lint & Spec Sync <!-- serial -->

**Triggered by:** Agent — Dec 1, 2026 03:59:00 PM PST

### Phase 3: Synthetic FFmpeg E2E, Spec Update & Final Checks

Status: Complete
**Triggered by:** Agent — Dec 1, 2026 03:59:00 PM PST

- [x] Run `gofmt -l .`, `node --check internal/ui/assets/app.js`, `go vet ./...`, and `go test -p 1 -short ./...` (note: `golangci-lint` is not installed locally in this VM; deferred to GitHub Actions CI workflow)
- [x] Run synthetic FFmpeg/ffprobe E2E verification across Paths A, B, C, plus Path D `cqt` (`--visualizer-position bottom --visualizer-size compact-bar --overlay-titles`) and Path D `waves` (`--visualizer-position bottom-right --visualizer-size 1200x260 --overlay-titles`), verify streams/resolution/duration/`timestamps.txt`, and clean up all temporary `/tmp/ytmix-e2e*` artifacts
- [x] Update [`do../../specs/ytmix_technical_specification.md`](../../specs/ytmix_technical_specification.md) with `--visualizer-position` and `--visualizer-size` CLI documentation
- [x] Verify Issue #70 acceptance criteria and prepare PR via `Release` role

#### Verification Plan

- `gofmt -l .` → exit `0` (empty output).
- `node --check internal/ui/assets/app.js` → exit `0`.
- `go vet ./...` → exit `0`.
- `go test -p 1 -short ./...` → exit `0` across all 9 packages (`cmd/ytmix` 0.031s, `internal/audio` 0.034s, `internal/loopgen` 0.052s, `internal/mcp` 0.153s, `internal/mixer` 375.085s, `internal/probe` 0.094s, `internal/render` 30.887s, `internal/subtitle` 0.012s, `internal/ui` 116.098s).
- Synthetic FFmpeg E2E (`pathA`, `pathB`, `pathC`, `pathD_cqt`, `pathD_custom`) → exit `0`; all 5 verified via `ffprobe` (`h264, 1920x1080, yuv420p`, `bt709` on Path D, `~8.0s`, `00:00 Alpha / 00:04 Beta`) and temp assets deleted.
- `golangci-lint run`: skipped locally (binary not installed on VM); will run on GitHub Actions CI on the PR.

#### Phase Summary

Completed Dec 1, 2026 04:14:00 PM PST. All unit tests, vet/format/JS checks, synthetic FFmpeg E2E verifications, and technical spec updates passed cleanly.

## Final Recap

Implemented configurable Path D **Auto Visualizer** position (`center`, `bottom`, `top`, `bottom-left`, `bottom-right`) and size (`full`, `large`, `medium`, `small`, `compact-bar`, plus custom `WxH` pixel dimensions in `160x90..maxWxMaxH`) across all surfaces:
- **Core Geometry & Pure-Go Engine (`internal/render`):** Shared `ResolveVisualizerRect`, `ParseVisualizerSize`, `VisualizerUsesTopTitleOverlay`, zero-overhead `center`/`full` fast path, and seamless `ScreenBlit` sub-canvas compositing across all 13 audio-reactive presets (with `black` as an intentional no-op).
- **FFmpeg Fallback & Segmented Layer 0 (`internal/render`):** Native sub-box rendering with `pad` before `gblur`/`glow` and `showvolume` border clamp (`<= 5`).
- **Title Overlay Relocation (`internal/subtitle`, `internal/mixer`, `internal/mcp`):** Automatic relocation of burned-in `.ass` Title Overlays to top-left (`Alignment=7`) whenever a bottom-anchored non-`full` visualizer is active.
- **CLI, Editorial Mix Studio UI & MCP:** Full parity across `--visualizer-position`/`--visualizer-size`, `--list-visualizers`, `GET /api/health`, `POST /api/render`, live 60fps `<canvas>` preview (with `full → medium` auto-switch and custom `W × H` inputs), and MCP `get_capabilities` / `preview_visualizer_frame` / `start_render`.

## Deployment Plan

- Open PR from `feature/visualizer-position-size` → `main` with `Closes #70`.
- Verify GitHub Actions CI (`golangci-lint`, `go vet`, `go test`, security workflows) passes green.
- Human review & squash-merge into `main` with `--delete-branch`.

