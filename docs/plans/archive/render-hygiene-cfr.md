# Internal Render Hygiene & Path D CFR Unification

**Origin:** Dec 5, 2026 — [Issue #57](https://github.com/GCherry/ytmix/issues/57) (slimmed hygiene scope approved by user during `/coordinator` triage).

Eliminate FFmpeg filtergraph CFR/VFR drift between single-pass **Path D** and segmented **Layer 0** **Auto Visualizer** chains, remove the redundant `ffprobe` subprocess on **Path A** by threading probed **Background Visual** duration from `internal/mixer`, deduplicate internal encoder fallback resolution, and delete the unused 12-argument legacy `render.Render(...)` wrapper — while keeping `RenderWithOptions` and `RenderSegmented` explicit and preserving `AGENTS.md` leaf-package boundaries.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read its `AGENTS.md` before building or testing.

**Branch:** `refactor/render-hygiene-cfr` off `main`.

**Domain docs:** [`GLOSSARY.md`](../../../GLOSSARY.md), [`docs/adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md`](../../adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md), [`docs/adr/0003-path-d-ffmpeg-auto-visualizer.md`](../../adr/0003-path-d-ffmpeg-auto-visualizer.md), [`docs/adr/0004-per-track-media-segment-concat.md`](../../adr/0004-per-track-media-segment-concat.md).

**Related skills:** `tdd` (verification), `code-review` (pre-merge), `real-work` (plan lifecycle & archival).

## Open Questions

_(None — all Wave 0 questions resolved.)_

### Resolved

| # | Question | Resolution |
|---|----------|------------|
| 1 | Should `RenderOptions` and `SegmentedRenderOptions` embed a shared `CommonRenderOptions` struct or stay flat? | Resolved Dec 5, 2026 03:25:44 PM PST — User selected Option 1: keep both option structs flat (zero struct-literal churn in callers and tests). |
| G1 | Does adding `fps=30` to `BuildPathDFilterComplex` risk breaking `BuildPathDPreviewArgs` single-frame PNG seeks? | Resolved Dec 5, 2026 03:24:00 PM PST — Auto-applied (`Critical`): place `fps=%d` immediately after glow and before `colorchannelmixer`/`subtitles`/`fade`/`format=yuv420p` (matching `buildLayer0VisualizerChain`), and verify both filtergraph unit tests and PNG preview tests pass. |
| G2 | What happens on Path A when a direct `RenderWithOptions` caller leaves `BGDurationSec <= 0` after `probeMediaDuration` is deleted? | Resolved Dec 5, 2026 03:24:00 PM PST — Auto-applied (`Critical`): `runFFmpegRender` already handles `targetDuration == 0` gracefully with its `subFrac = 0.33` fallback (`render.go:478`), while `mixer.runPipeline` threads `resolvedBG.DurationSec` from `buildEstimateContext`. |
| G3 | Should `escapeConcatPath` / `escapeSegmentConcatPath` and `sidecarPriorities` / `SupportedBackgroundExts` be deduplicated across `probe`, `audio`, and `render`? | Resolved Dec 5, 2026 03:24:00 PM PST — Auto-applied (`Low-risk`): explicitly out of scope to preserve `AGENTS.md` and `ADR-0004` zero-internal-import leaf-package boundaries and anti-bloat rules (no `pkg/`/`utils/`/`common/`/`helpers/`). |

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Refactor scope | **Option B (Slimmed Hygiene Refactor)** — fix concrete defects inside `internal/render` and `internal/mixer`; do NOT merge `RenderWithOptions` and `RenderSegmented` into a single tagged-union entrypoint. |
| Option struct layout | Keep `RenderOptions` and `SegmentedRenderOptions` flat (no embedded `CommonRenderOptions`) to avoid struct-literal churn in callers and tests. |
| Leaf-package boundaries | Preserve `internal/probe` and `internal/render` as zero-internal-import leaf packages (`AGENTS.md`, `ADR-0004`). Keep the 4-line concat path escaper and extension lists local to their respective leaf packages. |
| Live Path D engine | `viz_pipe.go` (`ExecFramePipeRunner`) remains the primary live production engine for audio-reactive **Auto Visualizer** renders; the shared FFmpeg `buildVisualizerChain` unifies PNG previews (`BuildPathDPreviewArgs`) and `PipeRunner == nil` fallback paths with consistent CFR `fps=%d`. |
| Legacy 12-arg wrapper | Delete `render.Render(...)` (0 production callers) and migrate its 7 test call sites in `internal/render/render_test.go` to `RenderWithOptions`. |
| Path A `ffprobe` elimination | Return probed `BackgroundMeta` (or `DurationSec`) from `buildEstimateContext` in `internal/mixer/estimator.go`, pass `BGDurationSec` via `RenderOptions`, and delete `probeMediaDuration` from `internal/render/render.go`. |

## Grill

**Recorded:** Dec 5, 2026 03:24:00 PM PST

### Design tree

```text
Issue #57 (Slimmed Hygiene Scope — Option B)
├── Path D & Layer 0 Visualizer Filtergraph Unification
│   ├── Extract shared buildVisualizerChain(cfg, w, h, fps) inside internal/render
│   ├── G1 (Critical): Place fps=%d before brightness/subtitles/fade/yuv420p so previews & fallback stay CFR
│   └── Deduplicate internal encoder fallback (resolveEncoder) across Path B / Path D / Segmented
├── Path A Duplicate ffprobe Elimination
│   ├── Return resolvedBG from buildEstimateContext → mixer.runPipeline → RenderOptions.BGDurationSec
│   └── G2 (Critical): Confirm targetDuration == 0 fallback in runFFmpegRender when BGDurationSec <= 0
├── Dead API & Option Structs
│   ├── Delete 12-arg render.Render(...) and migrate 7 test call sites
│   └── G4 (Other → Open Question #1): Resolved — keep RenderOptions & SegmentedRenderOptions flat
└── Leaf-Package Invariant
    └── G3 (Low-risk): Explicitly exclude cross-leaf concat/extension DRY per AGENTS.md & ADR-0004
```

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Place `fps=%d` before `colorchannelmixer`/`subtitles`/`fade`/`format=yuv420p` in shared `buildVisualizerChain` and verify `BuildPathDPreviewArgs` + `visualizer_test.go`. | Decisions, Phase 1 |
| G2 | Critical | Rely on `runFFmpegRender`'s `targetDuration == 0` fallback when `BGDurationSec <= 0` so deleting `probeMediaDuration` never panics or breaks direct callers. | Decisions, Phase 2 |
| G3 | Low-risk | Preserve `internal/probe`, `internal/audio`, and `internal/render` leaf-package isolation; do not share 4-line concat escaper or extension lists across leaf packages. | Decisions |

### Remaining (Other → Open Questions)

_(Resolved — G4 / Open Question #1 answered by user: Option 1, flat structs.)_

## Wave 0: Triage, Scope Lock & Plan Approval <!-- serial -->

**Triggered by:** User — Dec 5, 2026 03:24:00 PM PST

### Phase 0: Triage & Wave 0 Gate

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 5, 2026 03:24:00 PM PST

- [x] Verify all 5 claims in Issue #57 against `main` (`87a8c6b`) and present visual pros/cons analysis.
- [x] Author `docs/plans/render-hygiene-cfr.md` with same-turn `## Grill` pass and register in `docs/plans/README.md`.
- [x] Claim Issue #57 (`@GCherry`, `ready-for-agent`, `work-started`, remove `needs-triage`) and post Agent Brief + kickoff comment.
- [x] Resolve Open Question #1 (`CommonRenderOptions` vs flat structs) and obtain user approval to start Wave 1 (`Engineering`).

#### Verification Plan

- Verified `git status -sb` on `refactor/render-hygiene-cfr`: only `docs/plans/render-hygiene-cfr.md` and `docs/plans/README.md` changed (zero code edits).
- Verified Issue #57 updated with `@GCherry`, `ready-for-agent`, `work-started`, and comment `#issuecomment-7447556477`.

#### Phase Summary

Completed triage and Wave 0 gate on Dec 5, 2026 03:25:44 PM PST. User approved Option B (Slimmed Hygiene Refactor) with flat option structs (Option 1) and authorized proceeding into Wave 1 (`Engineering`).

## Wave 1: Implementation (Internal Render & Mixer Hygiene) <!-- serial -->

**Triggered by:** User — Dec 5, 2026 03:25:44 PM PST

### Phase 1: Unify Visualizer Filtergraph Chain (CFR) & Internal Encoder Helper

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 5, 2026 03:25:44 PM PST

- [x] Extract a single internal `buildVisualizerChain(cfg VisualizerConfig, width, height, fps int) (string, string)` helper in `internal/render` that builds `buildPrimaryPresetChain`, optional `Glow` (`gblur` + `blend`), CFR `fps=%d`, and optional `Brightness` (`colorchannelmixer`).
- [x] Refactor `BuildPathDFilterComplex` (`internal/render/visualizer.go`) and `buildLayer0VisualizerChain` (`internal/render/segments.go`) to delegate to `buildVisualizerChain` (`fps = 30` for single-pass Path D; uniform segment `fps` for segmented Layer 0).
- [x] Extract an internal `resolveEncoderArgs(...)` helper inside `internal/render` to deduplicate `opts.Encoder` override vs `DetectEncoder`/`DetectPathDEncoder` fallback across Path B, Path D (pipe & filtergraph), and Segmented rendering.
- [x] Update and add unit tests in `internal/render/visualizer_test.go` asserting CFR `fps=30` presence in `BuildPathDFilterComplex`, preview compatibility in `BuildPathDPreviewArgs`, and glow/brightness parity between single-pass and segmented chains.

#### Verification Plan

- `go test -v -run TestBuildPathDFilterComplexCFRAndSegmentedParity ./internal/render` — Red before edit (failed with `expected CFR fps=30 guard in BuildPathDFilterComplex`), Green after edit (`exit code 0`).
- `go test -race ./internal/render/...` — `exit code 0` (`ok github.com/GCherry/ytmix/internal/render 29.200s`).

#### Phase Summary

Extracted `buildVisualizerChain(cfg, width, height, fps)` in `internal/render/visualizer.go`, deleted duplicate `buildLayer0VisualizerChain` in `internal/render/segments.go`, extracted shared `resolveEncoderArgs(...)` in `internal/render/render.go`, and added `TestBuildPathDFilterComplexCFRAndSegmentedParity` asserting CFR `fps=30` ordering and exact prefix parity with segmented Layer 0.

### Phase 2: Thread Probed `BGDurationSec`, Delete `probeMediaDuration` & Remove 12-Arg `Render(...)`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 5, 2026 03:29:25 PM PST

- [x] Add `BGDurationSec float64` to `render.RenderOptions` (keeping both `RenderOptions` and `SegmentedRenderOptions` flat per Open Question #1).
- [x] Update `buildEstimateContext` / `buildEstimateContextWithOptions` in `internal/mixer/estimator.go` to return `estimateContext` (including probed `probe.BackgroundMeta`), and pass `BGDurationSec: estCtx.bgMeta.DurationSec` into `render.RenderWithOptions` in `internal/mixer/mixer.go`.
- [x] Delete `probeMediaDuration` (and unused `encoding/json` import) from `internal/render/render.go` and use `opts.BGDurationSec` directly on Path A with finite `> 0` guard.
- [x] Delete the unused 12-argument `render.Render(...)` wrapper from `internal/render/render.go` and migrate its 7 test call sites in `internal/render/render_test.go` to `RenderWithOptions`.
- [x] Update Path A tests in `internal/render/render_test.go` to assert `ffprobe` is never invoked when `BGDurationSec` is provided or omitted (`0`).

#### Verification Plan

- `rg -n "\bprobeMediaDuration\b|\bfunc Render\(" internal/ cmd/` — `0 matches`.
- `go test -race ./internal/render/... ./internal/mixer/...` — `exit code 0` (`internal/render` `30.538s`, `internal/mixer` `146.770s`).

#### Phase Summary

Added `BGDurationSec` to `render.RenderOptions`, refactored `buildEstimateContext` / `buildEstimateContextWithOptions` to return `estimateContext` carrying `bgMeta`, threaded `estCtx.bgMeta.DurationSec` from `internal/mixer/mixer.go`, deleted `probeMediaDuration` and the 12-argument `render.Render(...)` wrapper, and migrated all 7 test call sites in `internal/render/render_test.go` with explicit zero-`ffprobe` assertions on Path A.

## Wave 2: Full Verification & Synthetic E2E Gate <!-- serial -->

**Triggered by:** Agent — Dec 5, 2026 03:41:00 PM PST

### Phase 3: Static Checks, Full Test Suite & Synthetic FFmpeg E2E

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 5, 2026 03:41:00 PM PST

- [x] Run `gofmt -l .`, `go vet ./...`, and `go test -timeout 5m ./...` (plus `-race` on 9 of 10 packages; `golangci-lint` deferred to GitHub Actions CI as binary is not installed in VM).
- [x] Run the Section 5 synthetic `ffmpeg`/`ffprobe` verification suite across Path A, Path B, Path C, Path D, and Segmented rendering, asserting streams, 1080p dimensions, CFR/duration, and `timestamps.txt`, then remove temp assets.
- [x] Verify `internal/render` and `internal/probe` still have zero internal imports (`go list -f '{{.ImportPath}}: {{.Imports}}' ./internal/render ./internal/probe`).

#### Verification Plan

- `gofmt -l .` — empty output (`exit code 0`).
- `go vet ./...` — empty output (`exit code 0`).
- `go list -f '{{.ImportPath}}: {{.Imports}}' ./internal/render ./internal/probe` — zero `github.com/GCherry/ytmix/internal/...` imports (`exit code 0`).
- `go test -timeout 5m ./...` (with `ffmpeg` 6.1.1 / `ffprobe` on PATH) — all 10 packages `ok` (`exit code 0`).
- `go test -race` — `cmd/ytmix`, `internal/audio`, `internal/loopgen`, `internal/mcp`, `internal/mixer`, `internal/mixjob`, `internal/probe`, `internal/render`, `internal/subtitle` all `ok` (`exit code 0`); `internal/ui` race test deferred to CI (CPU-bound `TestTrackLoopRegeneratePreservesOriginalStaticSource` exceeds local container timeout under `-race`, passes in `151.174s` without `-race`).
- `golangci-lint run` — deferred to GitHub Actions CI (`golangci-lint` not installed in VM).
- Synthetic CLI E2E (`ffmpeg` 6.1.1 / `ffprobe`):
  - Path A: `h264 1920x1080 30/1`, `aac`, `duration=8.067s`
  - Path B (`--overlay-titles --normalize`): `h264 1920x1080 30/1`, `aac`, `duration=8.000s`
  - Path C (`--overlay-titles`): `h264 1920x1080 10/1`, `aac`, `duration=8.067s`
  - Path D (`--visualizer bars --overlay-titles`): `h264 1920x1080 30/1`, `aac`, `duration=8.033s`
  - Segmented (`--track-media auto --visualizer bars --overlay-titles`): `h264 1920x1080 30/1`, `aac`, `duration=8.067s`
  - `timestamps.txt`: `00:00 Alpha`, `00:04 Beta`; temp workspace cleaned up automatically.

#### Phase Summary

All static checks, leaf-package import invariants, full 10-package `go test` suite, and 5-path synthetic FFmpeg/ffprobe E2E checks passed cleanly with zero regressions.

## Final Recap

Completed the slimmed Issue #57 hygiene refactor on branch `refactor/render-hygiene-cfr`:
- Unified single-pass Path D (`BuildPathDFilterComplex`) and segmented Layer 0 visualizer filtergraph assembly behind `buildVisualizerChain(cfg, width, height, fps)` with consistent CFR `fps=%d` enforcement.
- Consolidated encoder override/fallback selection behind `resolveEncoderArgs(...)` across Path B, Path D, and Segmented rendering.
- Threaded probed `BackgroundMeta.DurationSec` from `internal/mixer/estimator.go` → `internal/mixer/mixer.go` → `render.RenderOptions.BGDurationSec` and deleted `probeMediaDuration` (eliminating duplicate Path A `ffprobe` spawns).
- Deleted the unused 12-argument `render.Render(...)` legacy wrapper and migrated all 7 unit test call sites to `RenderWithOptions`.
- Preserved `internal/probe` and `internal/render` as zero-internal-import leaf packages per `AGENTS.md` and `ADR-0004`.

## Deployment Plan

No runtime config, migration, or deployment steps required. Merge PR closing #57 after GitHub Actions CI (`golangci-lint`, `go vet`, `go test -race`) passes, then archive this plan to `docs/plans/archive/render-hygiene-cfr.md`.
