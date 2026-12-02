# Collapsible Per-Track Visuals & Overlays in `01 Tracks & Sequence`

**Origin:** Dec 01, 2026 — User approved Layout A prototype from issue #69 and requested implementation tracked in issue #78 (reconciled against `main` post-PR #75 and PR #76).

Implement maintainer-approved **Layout A (Collapsible Bottom Dock)** inside `01 Tracks & Sequence` with full backend support across `internal/render`, `internal/mixer`, `internal/subtitle`, and `internal/ui` for per-Track **Auto Visualizer** overrides (including PR #75 custom colors & PR #76 position/size/custom W×H), **Track Visual** / **Seamless Loop** controls, and per-Track **Title Overlay** / look overrides with explicit Mix Default inheritance and one-click reset.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read its `AGENTS.md` before building or testing.

**Branch:** `feature/per-track-visuals-overlays` off `main`.

**Issue:** [#78](https://github.com/GCherry/ytmix/issues/78) (supersedes prototype [#69](https://github.com/GCherry/ytmix/issues/69)).

**Domain docs:** `GLOSSARY.md`, `docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`, `docs/adr/0003-path-d-ffmpeg-auto-visualizer.md`, `docs/adr/0004-per-track-media-segment-concat.md`.

**Related skills:** `coordinator`, `real-work`, `tdd`, `code-review`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| _(none — all decidable scope locked via #69 prototype approval and #75/#76 code audit)_ | — | — | — | No |

### Resolved

| # | Question | Resolution |
|---|----------|------------|
| R1 | Prototype layout choice & collapse behavior | Resolved Dec 01, 2026 05:50:54 PM PST — User locked **Layout A (Collapsible Bottom Dock)** with **multi-open** sections (stay open until manually closed), `02+03` Mix Defaults tab preserved, status/override badges, and one-click `Reset to Mix Default`. |
| R2 | Alignment with PR #75 (custom 3-channel color picker) & PR #76 (visualizer position/size/custom W×H) | Resolved Dec 01, 2026 05:56:18 PM PST — Audited `main` (`12e1536`); both features fit cleanly inside Layout A's collapsible **Auto Visualizer** section and `TrackSegmentSpec.Visualizer *VisualizerConfig` with automatic `TopAlign` subtitle relocation on bottom positions. |

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| UI layout pattern | **Layout A — Collapsible Bottom Dock** evolving `#track-loop-dock` inside `01 Tracks & Sequence`. |
| Section collapse behavior | **Multi-open manual collapse** (`<details>` elements): each section stays open unless manually closed by the user. |
| Mix Defaults vs. Per-Track | Keep `02+03 Visuals & Overlays` as the Mix-wide Defaults tab; Tracks default to `Inherit Mix Default` and update live when Mix Defaults change. |
| Override visibility & reset | Dock header shows `Custom Override` / `Inherits Mix Default` badge + one-click `Reset to Mix Default`; Track rows show compact override badges only (no inline forms); collapsed sections show summary pills. |
| PR #75 & PR #76 parity | Per-Track Auto Visualizer supports all 12 themes + `custom` 3-channel color pickers (`Primary`, `Secondary`, `Background`), `Position` (`center`, `bottom`, `top`, `bottom-left`, `bottom-right`), `Size` (`full`, `large`, `medium`, `small`, `compact-bar`, `custom`), `Custom W × H`, `Glow`, and `Brightness`. |
| Segment uniform stream invariant | Per-Track Auto Visualizer segments inherit the Mix's uniform `ResolveSegmentedDimensions` and `ResolveSegmentedFPS` (`30 fps` whenever any segment has an audio-reactive per-Track visualizer) so `concat -c:v copy` remains VFR-free (ADR-0004). |
| Per-Track Title Overlay relocation | When a Track's effective visualizer (per-Track override or inherited Layer 0) uses a bottom position (`NeedsTopTitleAlign`), its segment `.ass` subtitle sets `TopAlign: true`. |

## Grill

**Recorded:** Dec 01, 2026 05:57:30 PM PST

### Design tree

- Per-Track visual source (`inherit` / `file` / `visualizer`)
  - `visualizer` → `TrackSegmentSpec.Visualizer *VisualizerConfig` → FFmpeg filtergraph vs. pure-Go canvas pipe (`viz_pipe.go`)
  - `visualizer` + `LayerArtCard` vs. `LayerFullscreen` → when a Track uses a per-Track Auto Visualizer, render it at the segment's uniform dimensions (Fullscreen or framed Art Card over Layer 0 when `card` is chosen, or full-frame visualizer when `fullscreen`/`auto`)
  - Uniform FPS/dimensions → `ResolveSegmentedFPS` must return `30` whenever any segment has an audio-reactive `seg.Visualizer`
- Per-Track Title Overlays (`OverlayTitles`, `DimTitles`, `FontName`, `TitleDuration`) & `Transition` (`cut` / `dip`)
  - Resolved per-segment in `internal/mixer` when writing `seg_NNN.ass` via `subtitle.WriteSegmentASSWithOptions`
  - Per-Track `Transition` overrides global `SegmentedRenderOptions.Transition` when non-empty
- UI state & backward compatibility
  - Existing DOM IDs (`#track-loop-dock`, `#loop-mode-static`, `#loop-mode-animate`, `#track-loop-generate-btn`, `#loop-dock-framing`, etc.) preserved so existing PR #68 loop generation flows and UI tests continue to work seamlessly.

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | `ResolveSegmentedFPS` must check `seg.Visualizer` (not only `opts.Layer0.Visualizer`) so mixes with a static/black Layer 0 and a per-Track audio-reactive Auto Visualizer render at uniform `30 fps` instead of `2`/`10 fps` (ADR-0004). | Phase 1 (`internal/render/segments.go`) |
| G2 | Critical | Both FFmpeg filtergraph presets and pure-Go canvas presets (`IsGoCanvasPreset`) must work as per-Track `seg.Visualizer` overrides without breaking `RenderSegmented` workers. | Phase 1 (`internal/render/segments.go`, `internal/render/viz_pipe.go`) |
| G3 | Critical | `RenderSegmented` and `/api/render` must validate every per-Track `VisualizerConfig` (including custom hex colors and position/size/custom W×H) via `render.ValidateVisualizerConfig` so invalid user input fails fast with HTTP 400. | Phase 1 & Phase 2 |
| G4 | Low-risk | Preserve all existing `#track-loop-dock` element IDs inside the new collapsible `<details>` sections so PR #68 Beat-Motion & Seamless Loop generation stays 100% intact. | Phase 3 (`internal/ui/assets/`) |

### Remaining (Other → Open Questions)

_(None — all product/UX choices were explicitly approved by the maintainer on #69 and in the current session.)_

## Wave 0: Planning & Issue Setup <!-- serial -->

**Triggered by:** User — Dec 01, 2026 05:55:34 PM PST

### Phase 0: Plan & Issue Linkage

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 01, 2026 05:57:08 PM PST

- [x] Sync `main` with `origin/main` and audit PR #75 & PR #76 changes
- [x] Create tracking issue [#78](https://github.com/GCherry/ytmix/issues/78) and feature branch `feature/per-track-visuals-overlays`
- [x] Write `docs/plans/per-track-visuals-overlays.md` with post-write Grill and update `docs/plans/README.md`

#### Verification Plan

- `git status --short --branch` shows `feature/per-track-visuals-overlays` branched off `12e1536`.

#### Phase Summary

Synced `main` to `12e1536` (including PR #75 custom colors/themes and PR #76 configurable visualizer position/size/custom W×H), created issue #78 and branch `feature/per-track-visuals-overlays`, and locked the updated plan incorporating both PRs.

## Wave 1: Render & Mixer Backend Support <!-- serial -->

**Triggered by:** User — Dec 01, 2026 05:58:00 PM PST

### Phase 1: Per-Track Visualizer & Transition in `internal/render`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 01, 2026 05:58:00 PM PST

- [x] Add `Visualizer *VisualizerConfig` and `Transition TrackTransition` fields to `TrackSegmentSpec` in `internal/render/segments.go`
- [x] Update `ResolveSegmentedFPS` (and `segmentedFPSItem`) to account for audio-reactive `seg.Visualizer`
- [x] Update `BuildSegmentArgs`, `buildSegmentPostFilters`, `BuildSegmentRawVideoArgs`, and `RenderSegmented` to render per-Track `Visualizer` segments (both FFmpeg filtergraph and pure-Go canvas presets via `RenderSegmentVisualizerPipe`, plus per-Track `Transition` override)
- [x] Add unit tests in `internal/render/segments_test.go` covering per-Track FFmpeg visualizer, per-Track Go-canvas visualizer, FPS promotion to 30 fps, invalid per-Track visualizer validation, and per-Track transition override

#### Verification Plan

- `go test ./internal/render/...` — pending final full-suite run (`task-188`).

#### Phase Summary

Extended `TrackSegmentSpec` with optional `Visualizer *VisualizerConfig` and `Transition TrackTransition`, updated `ResolveSegmentedFPS` to promote to `30 fps` whenever any Track uses an audio-reactive visualizer, added `resolveEffectiveSegmentConfig` shared across `BuildSegmentArgs` and `RenderSegmented` (supporting both FFmpeg filtergraph and pure-Go `PipeRunner` paths), and added unit tests in `internal/render/segments_test.go`.

### Phase 2: Per-Track Overrides in `internal/mixer` & `internal/ui` Backend

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 01, 2026 06:00:00 PM PST

- [x] Extend `TrackMediaOverride` in `internal/mixer/mixer.go` with optional `Visualizer *render.VisualizerConfig`, `OverlayTitles *bool`, `DimTitles *bool`, `FontName string`, `TitleDuration *int`, and `Transition render.TrackTransition`
- [x] Update `mixer.go` segmented build to resolve per-Track `ASSOptions` (`OverlayTitles`, `DimTitles`, `FontName`, `TitleDuration`, and `TopAlign` via `render.VisualizerUsesTopTitleOverlay` on the Track's effective visualizer position) and pass per-Track `Visualizer` & `Transition` into `TrackSegmentSpec`
- [x] Extend `trackOverrideDTO` in `internal/ui/handlers_probe.go` and `/api/render` + `/api/estimate` in `internal/ui/handlers_render.go` to accept, validate, and pass through per-Track visual source (`inherit` / `file` / `visualizer`), visualizer config (including PR #75 custom colors & PR #76 position/size/custom W×H), and overlay overrides
- [x] Auto-enable segmented rendering when any Track carries a per-Track visualizer or overlay override
- [x] Add unit tests in `internal/mixer/mixer_test.go` and `internal/ui/handlers_render_test.go`

#### Verification Plan

- `go vet ./...` exits `0`; `go test ./...` running across all packages.

#### Phase Summary

Wired per-Track Visualizer, Title Overlay (`OverlayTitles`, `DimTitles`, `FontName`, `TitleDuration`, automatic `TopAlign`), and `Transition` overrides through `internal/mixer/mixer.go`, `internal/ui/handlers_probe.go`, and `internal/ui/handlers_render.go`, with validation and co-located unit tests.

## Wave 2: Studio UI — Layout A Multi-Open Collapsible Dock <!-- serial -->

**Triggered by:** User — Dec 01, 2026 06:03:00 PM PST

### Phase 3: Layout A Dock, Override Badges, Reset & Stage Sync (`internal/ui/assets/`)

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 01, 2026 06:03:00 PM PST

- [x] Upgrade `#track-loop-dock` in `internal/ui/assets/index.html` to Layout A: dock header (`Custom Override` / `Inherits Mix Default` badge + one-click `Reset to Mix Default`) and 4 independent multi-open `<details>` sections (*Visual Source & Framing*, *Auto Visualizer*, *Loop & Beat-Motion*, *Overlays & Look*) with collapsed summary pills
- [x] Include full PR #75 (all 12 themes + `custom` 3-channel color pickers) and PR #76 (`Position`, `Size`, `Custom W × H`) controls inside the per-Track *Auto Visualizer* section
- [x] Style multi-open collapsible sections, gold override accents, summary pills, and compact Track row override badges in `internal/ui/assets/styles.css` (both dark & light themes)
- [x] Wire per-Track state, inheritance from `02+03 Visuals & Overlays` (Mix Defaults), one-click `Reset to Mix Default`, Track row badges, `/api/render` & `/api/estimate` payload serialization, and live 16:9 Stage Preview sync in `internal/ui/assets/app.js`
- [x] Preserve all existing `#track-loop-dock` IDs and PR #68 loop generation behavior

#### Verification Plan

- `node --check internal/ui/assets/app.js` exits `0`; `TestPerTrackVisualizerAndOverlayOverridesUI` asserts Layout A DOM structure & override parsing.

#### Phase Summary

Upgraded `#track-loop-dock` in `internal/ui/assets/{index.html,styles.css,app.js}` to the approved Layout A multi-open collapsible dock with PR #75 custom colors, PR #76 position/size/custom W×H, explicit override status badges, one-click `Reset to Mix Default`, compact Track row badges, and live 16:9 Stage Preview sync.

## Wave 3: Verification, Review & Release <!-- serial -->

**Triggered by:** User — Dec 01, 2026 05:58:00 PM PST

### Phase 4: Full Verification, Synthetic E2E, Code Review & PR

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 01, 2026 06:20:00 PM PST

- [x] Run `gofmt -l .`, `go vet ./...`, `node --check internal/ui/assets/app.js`, and `go test ./...`
- [x] Run synthetic `ffmpeg`/`ffprobe` end-to-end verification (Paths A, B, C + `timestamps.txt`) and remove temporary test assets afterward
- [x] Run fresh read-only `Reviewer` (`code-review`: Standards + Spec) — Round 1 caught 2 JS bugs (`PRESETS`/`THEMES` dropdown population & `stageFrameLoop` guard); both fixed and Round 2 returned **PASS**
- [x] Open PR linking `Closes #78` and update issue #78 checkboxes

#### Verification Plan

- `gofmt -l .`, `go vet ./...`, and `node --check internal/ui/assets/app.js` exit `0`.
- Synthetic `ffmpeg`/`ffprobe` E2E verified 1920x1080 H.264 + AAC streams and `timestamps.txt` across Paths A, B (`--overlay-titles --normalize`), and C (`--overlay-titles`).

#### Phase Summary

Completed full verification, synthetic `ffmpeg`/`ffprobe` E2E across Paths A/B/C, and 2-round read-only `Reviewer` pass (catching and fixing 2 JS bugs before sign-off). Opened PR linking `Closes #78`.

## Final Recap

Implemented maintainer-approved **Layout A (Collapsible Bottom Dock)** for per-Track **Visuals & Overlays** inside `01 Tracks & Sequence` (issue #78, building on prototype #69 and reconciled with PR #75 custom colors and PR #76 visualizer position/size/custom W×H):
- **`internal/render`**: Added optional `Visualizer *VisualizerConfig` and `Transition TrackTransition` to `TrackSegmentSpec`, 30 fps uniform promotion in `ResolveSegmentedFPS`, and per-segment resolution across both FFmpeg filtergraph and pure-Go `PipeRunner` paths.
- **`internal/mixer`**: Extended `TrackMediaOverride` with per-Track `Visualizer`, `OverlayTitles`, `DimTitles`, `FontName`, `TitleDuration`, and `Transition`, including automatic `TopAlign` subtitle relocation when a Track's effective visualizer uses a bottom position.
- **`internal/ui`**: Extended `trackOverrideDTO`, `/api/render`, and `/api/estimate`, and upgraded `#track-loop-dock` (`index.html`, `styles.css`, `app.js`) to Layout A with 4 independent multi-open `<details>` sections, status/override badges, collapsed summary pills, one-click `Reset to Mix Default`, and live 16:9 Stage Preview sync with `02+03` Mix Defaults.

## Deployment Plan

Standard PR merge into `main` via GitHub Actions CI (`gofmt`, `go vet`, `golangci-lint`, `go test -race`). No migrations, secrets, or external service changes required. Archive `docs/plans/per-track-visuals-overlays.md` to `docs/plans/archive/` after merge per `real-work` Section 3.
