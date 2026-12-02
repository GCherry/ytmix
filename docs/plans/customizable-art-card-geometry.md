# Customizable Art Card Position, Size Presets, and Custom WxH / X,Y Geometry

**Origin:** Dec 2, 2026 — GitHub issue [#79](https://github.com/GCherry/ytmix/issues/79) (triaged & approved by user).

Allow `LayerArtCard` (`Art Card`) framing to be positioned and sized via named layout presets (`center`, `left-half`, `right-half`, `top-left`, `top-right`, `bottom-left`, `bottom-right`), size presets (`auto`, `large`, `medium`, `small`), and custom `W×H` + `X,Y` geometry in both pixels and percentages (with percentage support also added to `--visualizer-size` for consistency), across `internal/render`, `internal/mixer`, `cmd/ytmix`, `internal/mcp`, and `internal/ui`.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `ytmix` (`/home/antigravity/GCherry/ytmix`) — read `AGENTS.md` before building or testing.

**Branch:** `feature/customizable-art-card-geometry` off `main` (merge `origin/main` into this branch if PR #85 merges before our PR).

**Domain docs:** `GLOSSARY.md` (`Art Card`, `Track Visual`, `Mix Backdrop`, `Auto Visualizer`, `Title Overlay`, `Seamless Loop`), `docs/adr/0003-path-d-ffmpeg-auto-visualizer.md`, `docs/adr/0004-per-track-media-segment-concat.md`.

**Related skills:** `tdd`, `code-review`, `coordinator`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| _(none — all decidable scope locked during triage)_ | | | | |

### Resolved

| # | Question | Resolution |
|---|---|---|
| 1 | Custom units for Art Card `W×H` and `X,Y` | Resolved Dec 2, 2026 01:36:22 PM PST — Support **both pixels and percentages** (`WxH` / `W%xH%`, `X,Y` / `X%,Y%`), and add percentage support to `--visualizer-size` (`ParseVisualizerSize`) for consistency. |
| 2 | Title Overlay safe-zone with `bottom-left` Art Card | Resolved Dec 2, 2026 01:36:22 PM PST — Relocate `.ass` Title Overlays to top-left (`Alignment=7`, matching bottom Auto Visualizer behavior) when `bottom-left` Art Card preset is active; keep explicit `X,Y` manual. |
| 3 | Loop generation parity (`loop_local.go`) | Resolved Dec 2, 2026 01:36:22 PM PST — Keep local loop generation at source/square `1080×1080` and let `buildArtCardFilter` Cover-crop (`force_original_aspect_ratio=increase,crop=W:H`) to custom `W×H` (no cache fragmentation). |
| 4 | Base branch & PR #85 overlap | Resolved Dec 2, 2026 01:36:22 PM PST — Branch off `main` now; merge `origin/main` into our branch if PR #85 merges. Include `internal/mcp` parity alongside `render`/`mixer`/`cli`/`ui`. |

## Decisions (confirmed)

| Topic | Decision |
|---|---|
| Named Art Card positions | `center` *(default, backward-compatible)*, `left-half`, `right-half`, `top-left`, `top-right`, `bottom-left`, `bottom-right`; plus custom `X,Y` in pixels (`120,80`) or percentages (`10%,15%`). |
| Named Art Card sizes | `auto` *(default: 64% height square for `center`/`left-half`/`right-half`, 30% height square for corner PiP presets)*, `large` (64% height square), `medium` (48% height square), `small` (30% height square); plus custom `WxH` in pixels (`600x400`) or percentages (`35%x50%`, `30%x30%`). |
| Percentage parsing consistency | Extend `ParseVisualizerSize` to also accept `W%xH%` (e.g. `50%x30%`, `100%x25%`), converting against `maxW × maxH` and clamping/even-aligning identically to pixel `WxH`. |
| Bounds & alignment | All resolved `ArtCardRect` dimensions and coordinates are clamped to `[0, canvasW-W]` / `[0, canvasH-H]` and even-aligned (`evenDim` / `(v/2)*2`) for `yuv420p` H.264 compatibility. Border padding (`pad=iw+4:ih+4:2:2`) is accounted for when clamping overlay coordinates. |
| Title Overlay relocation | `ArtCardUsesTopTitleOverlay(position)` returns `true` for the `bottom-left` named preset (not explicit `X,Y`). Wired into per-segment `.ass` generation in `internal/mixer` alongside `VisualizerUsesTopTitleOverlay`. |
| Seamless Loop parity | `internal/render/loop_local.go` stays unchanged at source/square `1080×1080`; `buildArtCardFilter(cardW, cardH, fps, beatReactive)` Cover-crops to custom `W×H`. |
| Surface coverage | `internal/render`, `internal/mixer`, `cmd/ytmix` (`--art-card-position`, `--art-card-size`), `internal/mcp`, and `internal/ui` (Mix Defaults + per-Track *Visual Source & Framing* + live 16:9 Stage Preview). |

## Grill

**Recorded:** Dec 2, 2026 01:36:45 PM PST

### Design tree

- Units (`pixels` + `%` for Art Card `W×H`, `X,Y`, and Auto Visualizer `W×H`)
  - Exact grammar: `WxH` / `W×H` (integers) and `W%xH%` / `W%×H%` (floats/ints in `(0, 100]`); `X,Y` (integers) and `X%,Y%` (floats/ints in `[0, 100]`).
- Geometry & `yuv420p` safety
  - Border pad adds `+4` px (`2` px each side); overlay `x:y` must stay even-aligned and within `[0, canvasW-(cardW+4)]` when `cardW+4 <= canvasW` (or clamp `cardW`/`cardH` safely when near full canvas).
- Per-Track override precedence
  - Per-Track `ArtCardPosition` / `ArtCardSize` override Mix-wide defaults only when non-empty; empty inherits Mix default; `LayerFullscreen` and `LayerBackdrop` ignore Art Card geometry.
- Title Overlay relocation
  - Per-segment `.ass` `TopAlign` = `vizTopAlign || (layerMode == LayerArtCard && ArtCardUsesTopTitleOverlay(effArtCardPos))`.

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|---|---|---|
| G1 | Critical | Ensure `buildArtCardFilter` + `overlay=X:Y` preserve exact backward-compatible `center` `64%` square geometry when `ArtCardPosition` and `ArtCardSize` are empty/default. | Phase 1 (`ResolveArtCardRect`) |
| G2 | Critical | Enforce even alignment and minimum size (`MinArtCardDim = 64`) on both pixel and percentage inputs so FFmpeg `scale`/`crop`/`overlay` never fails on odd or zero dimensions. | Phase 1 (`ParseArtCardSize`, `ParseArtCardPosition`) |
| G3 | Low-risk | Preserve `GLOSSARY.md` canonical terms (`Art Card`, `Track Visual`, `Mix Backdrop`, `Auto Visualizer`, `Title Overlay`, `Seamless Loop`) in flags, UI labels, and tests. | All Phases |

### Remaining (Other → Open Questions)

_(None — all product decisions were confirmed by the user during triage.)_

## Wave 0: Triage, Plan & Issue Claim <!-- serial -->

**Triggered by:** User — Dec 2, 2026 01:31:09 PM PST

### Phase 0: Triage & Plan Setup

Status: Complete
**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

- [x] Verify codebase state, redundancy, and open PR #85 overlap
- [x] Resolve all 4 open design/scope questions with user
- [x] Create branch `feature/customizable-art-card-geometry` off `main`
- [x] Post AI-disclaimed Agent Brief & kickoff comment on `#79`, assign `@me`, update labels (`ready-for-agent`, `work-started`)
- [x] Write `docs/plans/customizable-art-card-geometry.md` and update `docs/plans/README.md`

#### Verification Plan

- `git branch --show-current` returns `feature/customizable-art-card-geometry`.
- `gh issue view 79 --json labels,assignees` shows `ready-for-agent`, `work-started`, and `@GCherry`.

#### Phase Summary

Triage completed, all 4 design questions locked with the user, branch created off `main`, issue #79 labeled/assigned/briefed, and plan authored with post-write Grill recorded.

## Wave 1: Render Geometry & Filter Pipeline <!-- serial -->

**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

### Phase 1: `internal/render` Art Card Geometry, Percentage Size Parsing & Dual-Path Filters

Status: Not Started
**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

- [ ] Extend `ParseVisualizerSize` in `internal/render/visualizer.go` to support percentage syntax (`W%xH%` / `W%×H%`, e.g. `50%x30%`) alongside named presets and pixel `WxH`, with unit tests in `internal/render/visualizer_test.go`.
- [ ] Create `internal/render/artcard.go` defining:
  - `ArtCardRect`, `ArtCardPositionSpec`, `ArtCardSizeSpec`
  - `DefaultArtCardPosition = "center"`, `DefaultArtCardSize = "auto"`, `MinArtCardDim = 64`
  - `ListArtCardPositions()`, `LookupArtCardPosition()`, `ListArtCardSizes()`, `LookupArtCardSize()`
  - `ParseArtCardPosition(pos string, canvasW, canvasH int)` (presets + `X,Y` pixels + `X%,Y%` percentages)
  - `ParseArtCardSize(size string, position string, canvasW, canvasH int)` (`auto`/`large`/`medium`/`small` + `WxH` pixels + `W%xH%` percentages)
  - `ResolveArtCardRect(canvasW, canvasH int, position, size string) ArtCardRect`
  - `ArtCardUsesTopTitleOverlay(position string) bool`
- [ ] Add `ArtCardPosition` and `ArtCardSize` fields to `TrackSegmentSpec` in `internal/render/segments.go`.
- [ ] Generalize `buildArtCardFilter(cardW, cardH, fps int, beatReactive bool)` in `internal/render/segments.go` and wire `ResolveArtCardRect` + explicit `overlay=X:Y` into both `buildSegmentArgs` (`segments.go`) and `buildVisualizerPipeSegmentArgs` (`viz_pipe.go`).
- [ ] Add comprehensive table-driven unit tests in `internal/render/artcard_test.go` and filtergraph assertions in `internal/render/segments_test.go` and `internal/render/viz_engine_test.go`.

#### Verification Plan

- `go test -v ./internal/render/...` passes, covering:
  - All 7 named Art Card positions, 4 size presets, pixel `WxH` / `X,Y`, percentage `W%xH%` / `X%,Y%`, clamping at canvas edges, even alignment, and invalid input errors.
  - `ParseVisualizerSize` percentage inputs (`50%x30%`, `100%x100%`, out-of-bounds `0%x50%`, `105%x50%`).
  - `ArtCardUsesTopTitleOverlay` returning `true` only for `bottom-left` (and `false` for `center`, `top-left`, `bottom-right`, explicit `X,Y`).
  - `segments.go` and `viz_pipe.go` producing matching `scale=W:H...crop=W:H` and `overlay=X:Y` filtergraphs.

#### Phase Summary

_(write when phase completes)_

## Wave 2: Mixer, CLI & MCP Wiring <!-- serial -->

**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

### Phase 2: `internal/mixer`, `cmd/ytmix`, and `internal/mcp`

Status: Not Started
**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

- [ ] Add `ArtCardPosition` and `ArtCardSize` to `mixer.Config`, `ManifestLayer0` (and `manifestLayer0JSON`), `ManifestTrackEntry`, and `TrackMediaOverride` in `internal/mixer/mixer.go`.
- [ ] Validate Art Card position/size in `mixer.Run` / manifest loading and resolve per-Track effective `ArtCardPosition` / `ArtCardSize` onto `TrackSegmentSpec`.
- [ ] Wire `render.ArtCardUsesTopTitleOverlay(effArtCardPos)` into per-segment `.ass` generation (`TopAlign`) when `layerMode == render.LayerArtCard`.
- [ ] Add `--art-card-position` and `--art-card-size` CLI flags and validation in `cmd/ytmix/main.go`.
- [ ] Expose `artCardPositions` / `artCardSizes` in `internal/mcp/capabilities.go` and wire `artCardPosition` / `artCardSize` in `internal/mcp/plan.go`, `internal/mcp/track_media.go`, and `internal/mcp/render_jobs.go`.
- [ ] Add unit tests in `internal/mixer/mixer_test.go` and `internal/mcp/`.

#### Verification Plan

- `go test ./internal/mixer/... ./cmd/... ./internal/mcp/...` passes, including manifest round-trip JSON, per-Track override precedence, and `bottom-left` Art Card `.ass` `Alignment=7` relocation.

#### Phase Summary

_(write when phase completes)_

## Wave 3: Web UI & Live 16:9 Stage Preview <!-- serial -->

**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

### Phase 3: `internal/ui` Backend & Frontend

Status: Not Started
**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

- [ ] Expose `artCardPositions` and `artCardSizes` in `/api/health` (`internal/ui/server.go`).
- [ ] Wire Mix-wide `artCardPosition` / `artCardSize` and per-Track `artCardPosition` / `artCardSize` overrides in `internal/ui/handlers_render.go` (and `/api/probe` manifest handling if applicable), with validation and handler tests in `internal/ui/handlers_render_test.go`.
- [ ] Add Art Card Position & Size controls (named presets + custom `WxH` / `W%xH%` and `X,Y` / `X%,Y%`, plus percentage hint/support for Auto Visualizer custom size) in Mix Defaults and per-Track *Visual Source & Framing* (`internal/ui/assets/index.html`, `internal/ui/assets/app.js`, `internal/ui/assets/styles.css`).
- [ ] Update the live 16:9 Stage Preview in `app.js` to render Art Card at the exact resolved `ArtCardRect` (matching `ResolveArtCardRect`), relocate the Title Overlay preview to top-left when `bottom-left` Art Card is active, and emit `--art-card-position` / `--art-card-size` in the CLI command preview.

#### Verification Plan

- `go test ./internal/ui/...` passes, verifying `/api/health` catalogs, `/api/render` validation (accepting valid presets/pixels/percentages and rejecting invalid values), and embedded UI asset integrity.

#### Phase Summary

_(write when phase completes)_

## Wave 4: Full Verification, E2E & PR Readiness <!-- serial -->

**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

### Phase 4: Lint, Unit Tests, Synthetic FFmpeg E2E & Main Sync

Status: Not Started
**Triggered by:** Agent — Dec 2, 2026 01:36:45 PM PST

- [ ] Check if PR #85 merged to `origin/main`; if so, merge `origin/main` into `feature/customizable-art-card-geometry` and resolve any conflicts cleanly.
- [ ] Run `gofmt -l .`, `go vet ./...`, `golangci-lint run`, and `go test ./...`.
- [ ] Run synthetic `ffmpeg`/`ffprobe` E2E verification covering:
  - Default `center` Art Card (backward-compatible 64% square).
  - `left-half` and `bottom-left` Art Card with `--overlay-titles` (verifying `Alignment=7` top-left `.ass` relocation and 1080p stream properties).
  - Custom non-square pixel `WxH` + `X,Y` and percentage `W%xH%` + `X%,Y%` Art Card.
  - Percentage `--visualizer-size` (e.g. `50%x30%`).
  - Clean up `test_assets/` and generated outputs.
- [ ] Complete Reviewer pass (`code-review`), Planner `Acceptance Check`, and open PR with `Closes #79`.

#### Verification Plan

- `gofmt -l .` produces empty output.
- `go vet ./...`, `golangci-lint run`, and `go test ./...` all exit `0`.
- `ffprobe` confirms `1920x1080`, `h264`, `yuv420p`, audio stream, and valid `timestamps.txt` on synthetic E2E renders.

#### Phase Summary

_(write when phase completes)_

## Final Recap

_(write when all phases complete)_

## Deployment Plan

_(write when all phases complete)_
