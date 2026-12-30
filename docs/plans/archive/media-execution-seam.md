# Unify Media Execution Seam and Auto Visualizer Availability

**Origin:** Dec 30, 2026 — [Issue #96](https://github.com/GCherry/ytmix/issues/96) (`refactor(mixer,render,cli,ui,mcp): replace reflect runner sniffing with one media execution seam and unify Auto Visualizer availability`)

Replace `reflect.ValueOf(...).Pointer()` runner sniffing (`isExecRunners` and `internal/mcp/plan.go:621`) and loose subprocess runner functions with a single `MediaExecutor` seam in `internal/render` (`OSMediaExecutor` for production, `FakeMediaExecutor` for tests), keep legacy FFmpeg Path D filtergraphs and `zoompan` strictly behind explicit `LegacyFFmpegFallback` opt-in flags, and align **Auto Visualizer** availability and `Filter` display metadata across CLI, `--estimate`, Studio UI, and MCP.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file to `docs/plans/archive/` per the `real-work` skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read [AGENTS.md](../../../AGENTS.md) before building or testing.

**Branch:** `refactor/media-execution-seam` off `main`.

**Domain docs:** [GLOSSARY.md](../../../GLOSSARY.md), [ADR 0001](../../adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md), [ADR 0003](../../adr/0003-path-d-ffmpeg-auto-visualizer.md), [ADR 0004](../../adr/0004-per-track-media-segment-concat.md).

**Related skills:** `architect` / `codebase-design` (seam shape), `tdd` (red-green verification), `code-review` (Standards + Spec), `real-work` (write-back & archival).

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| _(none)_ | _(all open questions resolved)_ | — | — | — |

### Resolved

- **Open Question #1 (Toolchain Availability):** Resolved Dec 30, 2026 — Installed `ffmpeg` (`7:6.1.1-3ubuntu5` via `apt-get`, providing `ffmpeg` and `ffprobe`) and rebuilt `golangci-lint` `v2.15.0` with `GOTOOLCHAIN=go1.27.4` so `golangci-lint run` and real-FFmpeg `TestE2E` suites executed locally in Phase 1D.
- **Q1 (Full Clean Cutover):** Resolved Dec 30, 2026 05:32:27 AM PST — User confirmed full clean cutover to `MediaExecutor` across `internal/render`, `internal/mixer`, `internal/mixjob`, `internal/ui`, `internal/mcp`, and `cmd/ytmix` (delete loose `Runner`/`StreamRunner`/`FramePipeRunner`/`PCMExtractor` fields and redundant `Exec*` wrappers).
- **Q2 (Legacy FFmpeg Fallbacks):** Resolved Dec 30, 2026 05:32:27 AM PST — User confirmed retaining legacy FFmpeg Path D filtergraph and `zoompan` fallbacks strictly behind an explicit `LegacyFFmpegFallback: true` opt-in flag plus `LegacyPresetAvailable(presetID, available)` per [ADR 0003](../../adr/0003-path-d-ffmpeg-auto-visualizer.md).
- **Q3 (`VisualizerSpec.Filter` Metadata):** Resolved Dec 30, 2026 05:32:27 AM PST — User confirmed updating the 13 Pure-Go **Auto Visualizer** entries' `Filter` display string to `"pure-go"` (keeping `"black"` as `"color=c=black"`) across CLI, Studio UI, and MCP.

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Unified seam location | Define `MediaExecutor` (`Run`, `Stream`, `PipeFrames`, `ExtractPCM`), production `OSMediaExecutor` (`DefaultMediaExecutor`), and mutex-safe `FakeMediaExecutor` (with `RecordedCall`, bounded default synthetic PCM, and `SynthesizeBeatPCM`) inside zero-internal-import leaf package `internal/render` (`executor.go`, `executor_fake.go`). Alias `type MediaExecutor = render.MediaExecutor` in `internal/mixer`. Keep leaf packages `internal/probe` and `internal/audio` on plain function signatures (`exec.Run` / `exec.Stream`) so acyclic package boundaries in [AGENTS.md](../../../AGENTS.md) remain intact. |
| Full clean cutover | Cut over `internal/render`, `internal/mixer`, `internal/mixjob`, `internal/ui`, `internal/mcp`, and `cmd/ytmix` directly to `MediaExecutor`. Delete `isExecRunners`, every `reflect.ValueOf(...).Pointer()` check (`internal/mixer/runner.go:79-87`, `internal/mcp/plan.go:621`), loose `Runner`/`StreamRunner`/`FramePipeRunner`/`PCMExtractor` struct fields, and redundant `Exec*` / `defaultCommandRunner` wrappers. |
| Explicit legacy FFmpeg fallbacks | Pure-Go frame piping (`PipeFrames` + `ExtractPCM` / `RenderVisualizerPreviewPNG` / `GenerateLocalBeatMotionLoop`) executes unconditionally by default for both `OSMediaExecutor` and `FakeMediaExecutor`. Retain legacy FFmpeg Path D filtergraph (`BuildPathDArgs`, `BuildPathDPreviewArgs`, segmented legacy filtergraph) and local `zoompan` (`BuildLocalAnimateLoopArgs`) fallbacks strictly behind `LegacyFFmpegFallback: true` plus `LegacyPresetAvailable(presetID, available)`. |
| Auto Visualizer availability & `Filter` metadata | In `internal/render/visualizer.go`, set `Filter: "pure-go"`, `Required: nil`, and `LegacyRequired: [...]` on all 13 audio-reactive **Auto Visualizer** entries; keep `"black"` on `Filter: "color=c=black"`, `Required: []string{"color"}`. Update `PresetAvailable` / `ValidateVisualizerFilters` so the 13 Pure-Go entries report available whenever `ffmpeg` is present (even without `a3dscope`/`showcqt`), while `"black"` still requires `"color"`. Update offline fallback entries in `internal/ui/assets/app.js` (lines 27–40) to `filter: "pure-go"`. |
| Triage & issue hygiene | Move [Issue #96](https://github.com/GCherry/ytmix/issues/96) from `needs-triage` to `ready-for-agent`, assign `@me`, apply `work-started`, and post the kickoff comment linking this plan and `refactor/media-execution-seam`. |
| Docs & ADR sync | Update [ADR 0003](../../adr/0003-path-d-ffmpeg-auto-visualizer.md), [ytmix_technical_specification.md](../../specs/ytmix_technical_specification.md), and [AGENTS.md](../../../AGENTS.md) (if runner/seam descriptions change) to match the `MediaExecutor` seam and `PresetAvailable` semantics. |

## Grill

**Recorded:** Dec 30, 2026 05:35:10 AM PST

### Design tree

```text
Issue #96 (Unified MediaExecutor Seam & Auto Visualizer Availability)
├── Seam Ownership [Confirmed: `internal/render` leaf package; alias in `internal/mixer`; `probe`/`audio` stay on `exec.Run`/`exec.Stream`]
│   ├── `OSMediaExecutor` (`DefaultMediaExecutor`) for production `os/exec` subprocess calls
│   └── `FakeMediaExecutor` (mutex-safe, `RecordedCall`, bounded PCM + `SynthesizeBeatPCM`) for tests (G1, G3)
├── Full Cutover [Confirmed: no compatibility shims]
│   ├── Delete `isExecRunners` and all `reflect.ValueOf(...).Pointer()` checks (`mixer/runner.go:79`, `mcp/plan.go:621`)
│   ├── Route `render.DetectTrackBPM` through `MediaExecutor` across `mixer/segments.go`, `mixer/loop.go`, `ui/handlers_loop.go` (G2)
│   └── Default `mcp` `preview_visualizer_frame` to `RenderVisualizerPreviewPNG` unless `LegacyFFmpegFallback: true` (G2)
├── Legacy FFmpeg Fallbacks [Confirmed: explicit `LegacyFFmpegFallback: true` + `LegacyPresetAvailable`]
│   ├── `RenderOptions`, `SegmentedRenderOptions`, `LocalAnimateLoopOptions`, `PreviewOptions`
│   └── Keep `LegacyRequired` on the 13 audio-reactive `VisualizerSpec` entries for legacy validation
├── Auto Visualizer Availability & Display Metadata [Confirmed: `"pure-go"` vs `"color=c=black"`]
│   ├── `PresetAvailable` requires `"color"` only for `"black"`; returns `true, ""` for Pure-Go when `avail != nil` (G4)
│   ├── `ValidateVisualizerFilters` skips spawning `ffmpeg -filters` for Pure-Go unless legacy validation runs (G4)
│   └── Sync fallback `filter` strings in `internal/ui/assets/app.js` lines 27–40 (G5)
└── Verification & Docs
    ├── Update ADR 0003, `ytmix_technical_specification.md`, and `AGENTS.md` (if needed) (G5)
    └── Run `gofmt -l .`, `go vet ./...`, `golangci-lint run`, `go test -race ./...`, and `internal/mixer/e2e_test.go`
```

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Make `FakeMediaExecutor.ExtractPCM` default to a small bounded synthetic stereo 48 kHz `f32le` PCM buffer (2 frames = 3,200 stereo samples = 25,600 bytes) instead of matching `durationSec`, preventing OOM on long mock **Tracks**, while providing `SynthesizeBeatPCM(bpm, durSec)` for BPM detection unit tests. | Decisions / Phase 1A |
| G2 | Critical | Pass `MediaExecutor` to `render.DetectTrackBPM` at every call site (`internal/mixer/segments.go:207,521`, `internal/mixer/loop.go:119`, `internal/ui/handlers_loop.go:143`) and remove the `reflect.ValueOf(deps.Runner).Pointer()` branch in `internal/mcp/plan.go:621` (defaulting `preview_visualizer_frame` to `RenderVisualizerPreviewPNG` with explicit `LegacyFFmpegFallback` opt-in). | Decisions / Phase 1B / Phase 1C |
| G3 | Low-risk | Because `MediaExecutor.Stream` is always implemented on both `OSMediaExecutor` and `FakeMediaExecutor`, `runFFmpegRender` consistently passes `-progress pipe:1` through `exec.Stream` (matching production), and `FakeMediaExecutor` guards recorded calls and handlers with a mutex for `-race` safety under parallel `errgroup` goroutines (`probe`, `audio`, `render.RenderSegmented`). | Phase 1A / Phase 1B |
| G4 | Low-risk | Keep `PresetAvailable("black", avail)` enforcing `"color"` (failing cleanly when `"color"` is absent or `avail == nil`), while the 13 Pure-Go entries (`Required: nil`) return `true, ""` whenever `avail != nil` (even an empty map from an FFmpeg build lacking `a3dscope`/`showcqt`). Skip redundant `ffmpeg -filters` spawning in `ValidateVisualizerFilters` for Pure-Go non-`black` calls unless legacy validation (`ValidateLegacyVisualizerFilters`) is requested. | Decisions / Phase 1A / Phase 1B |
| G5 | Low-risk | Update offline fallback `filter` strings in `internal/ui/assets/app.js` (lines 27–40) alongside `internal/render/visualizer.go` and sync [ADR 0003](../../adr/0003-path-d-ffmpeg-auto-visualizer.md) + [ytmix_technical_specification.md](../../specs/ytmix_technical_specification.md) so Studio UI, CLI, MCP, and specs agree completely. | Decisions / Phase 1C / Phase 1D |

### Remaining (Other → Open Questions)

_(None — all product and design trade-offs were confirmed with the user before writing this plan.)_

## Wave 0: Triage, Architecture Lock & Plan Approval <!-- serial -->

**Triggered by:** User / Planner — Dec 30, 2026 05:35:10 AM PST

### Phase 0: Triage `#96`, Grill Decisions & Author Plan

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Planner — Dec 30, 2026 05:35:10 AM PST

- [x] Verify `ytmix` `main` is clean (`47cbeee`) and create branch `refactor/media-execution-seam`.
- [x] Confirm locked design choices with user (full `MediaExecutor` cutover, `LegacyFFmpegFallback: true` + `LegacyPresetAvailable`, and `"pure-go"` `Filter` metadata).
- [x] Author `docs/plans/media-execution-seam.md` with same-turn `## Grill` (`G1`–`G5`) and register it in `docs/plans/README.md`.
- [x] Triage and claim [Issue #96](https://github.com/GCherry/ytmix/issues/96) (`ready-for-agent`, `work-started`, `@me`, kickoff comment).
- [x] Obtain user approval of `docs/plans/media-execution-seam.md` before **Engineering** starts Wave 1.

#### Verification Plan

- `git status --short --branch` confirms branch `refactor/media-execution-seam` with only `docs/plans/media-execution-seam.md` and `docs/plans/README.md` changed (zero Go/JS/ADR/spec edits).
- `gh issue view 96 -R GCherry/ytmix --json assignees,labels,comments` confirms `@GCherry`, `ready-for-agent`, `work-started` (no `needs-triage`), and the kickoff comment.
- Zero `ytmix/GLOSSARY.md` or `chill-hq/GLOSSARY.md` `_Avoid_` term violations in `docs/plans/media-execution-seam.md`.

#### Phase Summary

User approved `docs/plans/media-execution-seam.md` on Dec 30, 2026 (`12:12 PM PST`). Branch `refactor/media-execution-seam` is clean off `main` (`47cbeee`) and `Issue #96` is triaged and claimed (`@GCherry`, `ready-for-agent`, `work-started`). Advancing to Wave 1 (**Engineering** Phases `1A`–`1D`). Note: encoder detection lives in `internal/render/render.go` (no separate `internal/render/encoder.go`).

## Wave 1: Unified Media Execution Seam & Auto Visualizer Availability <!-- serial -->

**Triggered by:** User / Engineering — Dec 30, 2026 12:14:41 PM PST

### Phase 1A: Introduce `MediaExecutor` Seam & Pure-Go Availability in `internal/render`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 30, 2026 12:14:41 PM PST

- [x] Add `internal/render/executor.go` defining `MediaExecutor` (`Run`, `Stream`, `PipeFrames`, `ExtractPCM`), `OSMediaExecutor`, and `DefaultMediaExecutor`.
- [x] Add `internal/render/executor_fake.go` defining mutex-safe `FakeMediaExecutor`, `RecordedCall`, bounded default synthetic stereo 48 kHz `f32le` PCM (2 frames = 3,200 stereo samples = 25,600 bytes), and `SynthesizeBeatPCM(bpm, durSec)`.
- [x] Migrate `internal/render/render.go`, `segments.go`, `viz_pipe.go`, `bpm.go`, `loop.go`, and `loop_local.go` (encoder detection lives in `render.go`) to accept `MediaExecutor`; delete `render.StreamRunner`, `FramePipeRunner`, `PCMExtractor`, `ExecFramePipeRunner`, `ExecPCMExtractor`, and `defaultCommandRunner`.
- [x] Add explicit `LegacyFFmpegFallback bool` opt-in on `RenderOptions`, `SegmentedRenderOptions`, `LocalAnimateLoopOptions`, and `PreviewOptions`; keep Pure-Go frame piping / `RenderVisualizerPreviewPNG` / `GenerateLocalBeatMotionLoop` unconditional by default for both `OSMediaExecutor` and `FakeMediaExecutor`.
- [x] Ensure `runFFmpegRender` routes `-progress pipe:1` consistently through `exec.Stream`.
- [x] Update `visualizerCatalog` in `internal/render/visualizer.go`: set `Filter: "pure-go"`, `Required: nil`, and `LegacyRequired: [...]` on all 13 audio-reactive entries; keep `"black"` on `Filter: "color=c=black"` and `Required: []string{"color"}`.
- [x] Update `PresetAvailable` (`"black"` requires `"color"` and non-nil map; the 13 Pure-Go entries return `true, ""` whenever `available != nil`) and add `LegacyPresetAvailable(presetID, available)` using `LegacyRequired`.
- [x] Update `internal/render/*_test.go` to use `FakeMediaExecutor`, testing Pure-Go defaults, `LegacyFFmpegFallback: true`, `SynthesizeBeatPCM`, `PresetAvailable` on stripped filter maps, and `LegacyPresetAvailable`.

#### Verification Plan

- `go test -race ./internal/render/...` passes.
- `PresetAvailable("3dscope", map[string]bool{})` returns `(true, "")`; `PresetAvailable("black", map[string]bool{})` returns `(false, "color")`; `LegacyPresetAvailable("3dscope", map[string]bool{})` returns `(false, "a3dscope")`.

#### Phase Summary

Implemented `internal/render/executor.go`, `internal/render/executor_fake.go`, and `internal/render/executor_test.go`, migrated `bpm.go`, `loop.go`, `loop_local.go`, `render.go`, `viz_pipe.go`, `segments.go`, and `visualizer.go`, and updated all `internal/render/*_test.go`. Verified with `go test -race ./internal/render/...` (exit `0`, `15.900s`).

### Phase 1B: Cut Over `internal/mixer` and `internal/mixjob`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 30, 2026

- [x] Replace `internal/mixer/runner.go` (`CommandRunner`, `StreamRunner`, `ExecCommandRunner`, `ExecStreamRunner`, `isExecRunners`, and `reflect` import) with `type MediaExecutor = render.MediaExecutor` and `DefaultMediaExecutor`.
- [x] Cut over `mixer.Run`, `mixer.RunWithTracks`, `mixer.EstimateTracks`, `mixer.EstimateConfig`, `MixPlan.Estimate`, `MixPlan.ResolveSegments`, `mixer.ResolveTrackSegments`, `MixPlan.ValidateVisualizerFilters`, `mixer.ValidateVisualizerFilters`, `EncoderCache`, and `mixer.GenerateLoop` to `MediaExecutor` (passing `exec.Run` / `exec.Stream` to `internal/probe` and `internal/audio`).
- [x] Update `ValidateVisualizerFilters` to skip spawning `ffmpeg -filters` for Pure-Go non-`black` entries and add `ValidateLegacyVisualizerFilters` for explicit legacy fallback validation.
- [x] Remove `isExecRunners` branches in `internal/mixer/mixer.go`, `internal/mixer/estimator.go`, and `internal/mixer/segments.go`; wire `render.DetectTrackBPM` through `MediaExecutor` in `internal/mixer/segments.go` and `internal/mixer/loop.go`; default `GenerateLoop` to `GenerateLocalBeatMotionLoop` unless `LegacyFFmpegFallback: true`.
- [x] Cut over `internal/mixjob/mixjob.go` (`RunFunc`, `RunWithTracksFunc`, `ManagerConfig`, `Manager`) to `mixer.MediaExecutor`.
- [x] Update `internal/mixer/*_test.go` and `internal/mixjob/mixjob_test.go` to use `render.FakeMediaExecutor`; assert unit tests execute Pure-Go Path D `PipeFrames`/`ExtractPCM` and `DetectTrackBPM` directly (plus explicit `LegacyFFmpegFallback: true` coverage).

#### Verification Plan

- `go test -race ./internal/mixer/... ./internal/mixjob/...` passes (excluding real-FFmpeg E2E if gated/uninstalled until Phase 1D).
- `mixer` unit tests verify both `PipeFrames` and `ExtractPCM` are recorded on `FakeMediaExecutor` for non-`black` Path D runs and `DetectTrackBPM` runs through `ExtractPCM`.

#### Phase Summary

Migrated `internal/mixer` and `internal/mixjob` to `MediaExecutor` / `DefaultMediaExecutor` and fixed `LegacyFFmpegFallback` propagation in `internal/mixer/mixer.go:44` when rebuilding an empty `MixPlan`. Verified with `go test -race -skip '^TestE2EPipeline$' ./internal/mixer/... ./internal/mixjob/...` (exit `0`: `internal/mixer 65.076s`, `internal/mixjob 1.029s`).

### Phase 1C: Cut Over `cmd/ytmix`, `internal/ui`, and `internal/mcp`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 30, 2026

- [x] Cut over `cmd/ytmix/main.go` (`cliDeps`, `RunEstimate`, `PrintVisualizers`, `runUIServer`, `runMCPServer`) to `mixer.MediaExecutor` / `render.DefaultMediaExecutor`.
- [x] Cut over `internal/ui/server.go`, `handlers_render.go`, `handlers_probe.go`, and `handlers_loop.go` to `ui.Config.Executor` (`mixer.MediaExecutor`), including `render.DetectTrackBPM(r.Context(), tr.Path, s.cfg.Executor)` at `handlers_loop.go:143`, `/api/health`, and `/api/render`.
- [x] Update the 13 offline fallback `filter` strings in `internal/ui/assets/app.js` (lines 28–40; keeping `"black"` as `"color=c=black"` on line 27) to `"pure-go"`.
- [x] Cut over `internal/mcp/registry.go`, `capabilities.go`, `inspect.go`, `plan.go`, `render_jobs.go`, `resources_prompts.go`, and `loop.go` to `MediaExecutor`; delete the `reflect.ValueOf(deps.Runner).Pointer()` branch at `internal/mcp/plan.go` and default `preview_visualizer_frame` to `RenderVisualizerPreviewPNG` with explicit `LegacyFFmpegFallback` opt-in.
- [x] Update `cmd/ytmix/main_test.go`, `internal/ui/*_test.go`, and `internal/mcp/*_test.go` to use `render.FakeMediaExecutor`; assert `3dscope` reports available and runs across CLI, `--estimate`, Studio UI (`/api/health` + `/api/render`), and MCP (`get_capabilities`, `ytmix://presets`, `preview_visualizer_frame`, `start_render`) when `a3dscope` is absent, while `"black"` rejects missing `"color"`.

#### Verification Plan

- `go test -race ./cmd/ytmix/... ./internal/ui/... ./internal/mcp/...` passes.
- Zero references to `isExecRunners`, `reflect.ValueOf`, or removed `ExecCommandRunner` / `ExecStreamRunner` / `ExecFramePipeRunner` / `ExecPCMExtractor` identifiers remain.

#### Phase Summary

Completed the cutover across `cmd/ytmix`, `internal/ui` (including `internal/ui/assets/app.js` lines 28–40), and `internal/mcp` (removing unused `internal/render` import in `internal/mcp/loop.go`). Also fixed two real test assumptions surfaced by running the Pure-Go path in unit tests: `makeMultipart` in `internal/ui/handlers_loop_test.go` now encodes a valid 8×8 PNG instead of `"fake-png"` (with `firstFrameWriter` stopping cleanly after frame 0 in the two regeneration tests to avoid 90-frame `-race` timeouts), and `TestStartRenderValidationErrors` in `internal/mcp/render_jobs_test.go` now returns valid `ffprobe` JSON for the Pure-Go `3dscope` job check. Verified:
- `go test -race ./cmd/ytmix/...` — exit `0` (`1.110s`)
- `go test -race ./internal/ui/...` — exit `0` (`TestPathDServerHealthRenderLANAndTrackAudio` `1.92s`)
- `go test -race ./internal/mcp/...` — exit `0` (`36.006s`)
- `rg -n "isExecRunners|reflect\.ValueOf|ExecCommandRunner|ExecStreamRunner|ExecFramePipeRunner|ExecPCMExtractor" cmd internal` — exit `1` (`0` matches)

### Phase 1D: Docs/ADR Sync & Full Verification

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 30, 2026

- [x] Update [docs/adr/0003-path-d-ffmpeg-auto-visualizer.md](../../adr/0003-path-d-ffmpeg-auto-visualizer.md) (seam amendment recording `MediaExecutor`, `LegacyFFmpegFallback`, `LegacyPresetAvailable`, and `"pure-go"` `Filter` metadata).
- [x] Update [docs/specs/ytmix_technical_specification.md](../../specs/ytmix_technical_specification.md) and [AGENTS.md](../../../AGENTS.md) if runner/seam descriptions changed.
- [x] Resolve Open Question #1 (verify `ffmpeg`, `ffprobe`, and `golangci-lint` availability; installed locally and executed full checks).
- [x] Run full repository verification (`gofmt -l .`, `go vet ./...`, `golangci-lint run`, `go test -race ./...`, and `internal/mixer/e2e_test.go` covering Paths A/B/C/D, Dual-Layer segmented, and **Seamless Loop**).
- [x] Verify zero `isExecRunners` / `reflect.ValueOf(...).Pointer()` hits across the repo (`rg -n "isExecRunners|reflect\.ValueOf" cmd internal`).
- [x] Sync completed checkboxes onto [Issue #96](https://github.com/GCherry/ytmix/issues/96).

#### Verification Plan

- `gofmt -l .` produces empty output.
- `go vet ./...`, `golangci-lint run`, and `go test -race ./...` exit `0`.
- `rg -n "isExecRunners|reflect\.ValueOf" cmd internal` returns zero matches.
- `internal/mixer/e2e_test.go` passes via `go test -v ./internal/mixer -run TestE2E` (when `ffmpeg`/`ffprobe` are available).

#### Phase Summary

Updated [ADR 0003](../../adr/0003-path-d-ffmpeg-auto-visualizer.md) (Issue #96 amendment), [ytmix_technical_specification.md](../../specs/ytmix_technical_specification.md) (Sections 2, 4, and 6), and [AGENTS.md](../../../AGENTS.md) (`Directory Boundaries` for `internal/mixer` and `internal/render`). Installed `ffmpeg` (`7:6.1.1-3ubuntu5`) and rebuilt `golangci-lint` `v2.15.0` with `GOTOOLCHAIN=go1.27.4` (resolving Open Question #1). Exact verification results:
- `gofmt -l .` — exit `0`, empty output
- `go vet ./...` — exit `0`
- `golangci-lint run` (`v2.15.0`, built with `go1.27.4`) — exit `0`, `0 issues.`
- `go build ./...` — exit `0`
- `GOOS=darwin go build ./...` — exit `0`
- `rg -n "isExecRunners|reflect\.ValueOf" cmd internal` — exit `1` (`0` matches)
- `go test -race -count=1 -skip '^TestE2E' ./...` — exit `0` (`cmd/ytmix 1.126s`, `internal/audio 1.070s`, `internal/loopgen 1.127s`, `internal/mcp 109.137s`, `internal/mixer 523.525s`, `internal/mixjob 1.063s`, `internal/probe 1.255s`, `internal/render 94.955s`, `internal/sound 1.751s`, `internal/subtitle 1.105s`, `internal/ui 33.729s`)
- `go test -race -count=1 -v -run TestE2E ./internal/mixer` — exit `0` (`376.340s`: `TestE2EPipeline` `264.70s` covering Paths A–D including `bars`, `black`, `ember`, and `waves` 1440p QHD; `TestE2ESegmentedPerTrackMedia` `17.90s`; `TestE2ESegmentedAnimatedLoopAndBeatReactive` `92.61s`)

## Final Recap

- **What changed:** Unified subprocess execution behind `render.MediaExecutor` (`Run`, `Stream`, `PipeFrames`, `ExtractPCM`) with `OSMediaExecutor` (`DefaultMediaExecutor`) and mutex-safe `FakeMediaExecutor` (`SynthesizeBeatPCM`, bounded 2-frame synthetic PCM), aliased in `internal/mixer` while keeping `internal/probe` and `internal/audio` decoupled leaf packages. Cut over `internal/render`, `internal/mixer`, `internal/mixjob`, `cmd/ytmix`, `internal/ui`, and `internal/mcp`, removing `isExecRunners`, every `reflect.ValueOf(...).Pointer()` check, loose `Runner`/`StreamRunner`/`FramePipeRunner`/`PCMExtractor` fields, `mcp.CommandRunner`, and redundant `Exec*` wrappers. Pure-Go Path D frame piping, `RenderVisualizerPreviewPNG`, and `GenerateLocalBeatMotionLoop` now execute unconditionally by default, with legacy FFmpeg filtergraphs and `zoompan` retained strictly behind `LegacyFFmpegFallback: true` + `LegacyPresetAvailable`. All 13 audio-reactive **Auto Visualizer** entries report `Filter: "pure-go"` (`Required: nil`, `LegacyRequired: [...]`) consistently across CLI, `--estimate`, Studio UI (`internal/ui/assets/app.js` synced), and MCP, while `"black"` stays on `Filter: "color=c=black"` / `Required: []string{"color"}`.
- **Verification:** `gofmt -l .` (empty), `go vet ./...`, `golangci-lint run` (`0 issues.`), `go build ./...`, `GOOS=darwin go build ./...`, `rg` (0 hits for `isExecRunners`/`reflect.ValueOf`), `go test -race -count=1 -skip '^TestE2E' ./...` (all 11 packages passed), and `go test -race -count=1 -v -run TestE2E ./internal/mixer` (all 3 E2E suites passed with real `ffmpeg`/`ffprobe`).
- **Key bug caught during Wave 1:** `prepareRun` in `internal/mixer/mixer.go:44` originally dropped `LegacyFFmpegFallback` when rebuilding an empty `MixPlan`; fixed by copying `built.LegacyFFmpegFallback = plan.LegacyFFmpegFallback`. Also surfaced and fixed invalid `"fake-png"` upload bytes in `internal/ui/handlers_loop_test.go` that had been masked by the old legacy `zoompan` fallback.
- **L2 Round 1 Review fixes:** Routed `decodeStaticImageRGBA`'s FFmpeg decode fallback in `internal/render/loop_local.go` through `MediaExecutor.Run` (removing `"os/exec"` from `loop_local.go` so `internal/render/executor.go` is the sole `os/exec` site in `internal/render`) with regression test `TestDecodeStaticImageFallbackUsesMediaExecutor`, and forwarded `plan.LegacyFFmpegFallback` into `animateStaticVisualForConfig` (`internal/mixer/segments.go:218,528`, `internal/mixer/mixer.go:297`).
- **Base sync (`origin/main` `284ba01`, PR #107):** After syncing the ES-module split, the 13 offline fallback `filter: "pure-go"` strings live in `internal/ui/assets/state.js` (replacing `app.js`).

## Deployment Plan

- Wave 1 changes are committed locally on `refactor/media-execution-seam` off `main` (`47cbeee`).
- Pending **Reviewer (`L2`)** and **Planner `Acceptance Check` (`T4`)**, followed by human approval before **Release** pushes the branch, opens a PR closing `#96`, confirms CI (`lint` + `ubuntu-latest` + `windows-latest` test matrix), merges, cleans up the branch, and archives this plan to `docs/plans/archive/`.
- No runtime configuration migrations, env vars, or external service deployments are required.

