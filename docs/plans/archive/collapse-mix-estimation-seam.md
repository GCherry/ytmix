# Collapse Mix Estimation, Segmented FPS, and Encoder Probing into `MixPlan.Estimate`

**Origin:** Dec 28, 2026 — [Issue #95](https://github.com/GCherry/ytmix/issues/95) (`enhancement`, `priority: soon`), requested via Coordinator

Collapse Mix estimation, resolution-keyed hardware encoder caching, Backdrop `Seamless Loop` awareness, and segmented FPS calculation into `MixPlan.Estimate` (`internal/mixer`) and `ResolveSegmentedFPS` (`internal/render`), fixing the 4 concrete runtime bugs documented in `#95` and consolidating duplicated Mix tool schema/intake/probing across `internal/mcp`'s `plan_mix` and `start_render`.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last step of every agent, including subagents: mark checkboxes `- [x]`; set phase status; write **Phase Summary**; record **Verification Plan** results. When all phases are done, fill **Final Recap** and **Deployment Plan**, then archive this file per the real-work skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read `AGENTS.md` before building or testing.

**Branch:** `refactor/collapse-mix-estimation-seam` off `main` (`80a9313`).

**Domain docs:** `GLOSSARY.md`, `docs/adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md`, `docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`, `docs/adr/0003-path-d-ffmpeg-auto-visualizer.md`, `docs/adr/0004-per-track-media-segment-concat.md`.

**Related skills:** `coordinator`, `real-work`, `tdd`, `code-review`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| _(none)_ | — | — | — | — |

### Resolved

- All 5 Done-When criteria and scope boundaries are locked in `#95`. User explicitly authorized completing and merging once CI passes.

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Single segmented FPS calculation | Remove `segmentedFPSItem` / `resolveUniformSegmentedFPS` indirection and make `render.ResolveSegmentedFPS` the single source of truth; export `render.ResolveSegmentedEstimateFPS`, `render.SegmentedUsesReactiveVisualizer`, and `render.EstimateUsesReactiveVisualizer`. |
| Resolution-keyed encoder cache | Introduce `mixer.EncoderCache` with mutex-guarded map (keys `"default"`, `"pathd:1080p"`, `"pathd:1440p"`, `"pathd:4k"`) and in-flight coalescing without holding the mutex during `runner` calls. Never cache when `runner == nil` or `ctx.Err() != nil`; return cloned `Args` slices; select on `ctx.Done()` while waiting on an in-flight probe. |
| `MixPlan.Estimate` interface | Update `MixPlan.Estimate(ctx, tracks, EstimateOptions)` to absorb `BGMeta`, `BackdropLoopPath`/`BackdropLoopActive`, `EncoderCache`, `Mix Backdrop` reconciliation, `AnimateLoops`, and `DisableAutoDiscovery`. Keep `EstimateRequest`/`EstimateTracks` and `EstimateConfig` delegating through the same core. |
| ADR-0002 UI boundary | Keep `allowedRoots`, `openFileInDir` session-loop confinement, and non-loopback `403` checks inside `internal/ui/handlers_probe.go`. Upload mode passes client `BGMeta` so server filesystem is never probed. |
| MCP schema & intake parity | Extract `internal/mcp/mix_input.go` with shared `mixTrackInput`, `mixArgs`, `buildMixInputSchemaProperties(requireTrackPath)`, `validateMixArgs`, `buildMixPlanInput`, and `resolveMixTracks`. `startRenderArgs` embeds `mixArgs` plus only `outDir`, `out`, `timestamps`. |
| Leaf package boundaries & deps | Preserve `internal/probe`, `internal/subtitle`, and `internal/render` as zero-internal-import leaf packages; keep `internal/ui` and `internal/mcp` decoupled; add zero external dependencies. |

## Grill

**Recorded:** Dec 28, 2026

### Design tree

- Segmented FPS drift (`render/estimate.go` vs `render/segments.go`) → unify on `render.ResolveSegmentedFPS` via `segmentSpecsFromEstimateInput`
- `ui.Server.pathDEncoderOnce` 4K/1440p VideoToolbox freeze → `mixer.EncoderCache` keyed by canonical resolution with in-flight coalescing
- `MixPlan.Estimate` shallow seam & `ui.handleEstimate` duplication → `EstimateOptions` absorbs encoder selection, `Mix Backdrop` reconciliation, `AnimateLoops`, and `Backdrop Seamless Loop` awareness
- `ui.estimateRequest` / `app.js` missing Backdrop loop, `beatReactive`, and Stage geometry fields → full parity in Go DTO + `app.js`
- `mcp` `plan_mix` vs `start_render` schema/probing drift → shared `internal/mcp/mix_input.go`

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Do not hold `EncoderCache.mu` during `runner` execution; coalesce concurrent probes per key; never cache nil-runner or cancelled-context probes; clone returned `Args` slice; unblock cancelled waiters on `ctx.Done()`. | Phase 1 |
| G2 | Critical | Keep session `backdrop_loop.mp4` confined via `openFileInDir(sessTempDir, loopPath)` in `ui.handleEstimate` so LAN `useBackdropLoop` works without exposing host paths. | Phase 2 |
| G3 | Critical | Preserve `plan.Estimate` `bgMeta` bypass in upload mode (use client `BGMeta` when `!useBackdropLoop`, never probe host disk). | Phase 2 |
| G4 | Low-risk | Validate `cfg.MotionSubtlety` in `0..100` in `mixer.ValidateConfig` and carry `BeatReactive`/`MotionSubtlety` in `buildLayer0SpecFromConfig`. | Phase 1 |

### Remaining (Other → Open Questions)

_(none)_

## Wave 0: Branch Setup, Plan Authoring & Issue Claim <!-- serial -->

**Triggered by:** User (`/coordinator`) — Dec 28, 2026

### Phase 0: Verify `#95`, Create Branch, Write Plan, Claim Issue

Status: Complete
**Triggered by:** Agent (Planner / Engineering) — Dec 28, 2026

- [x] Verify `#95` findings live against `main@a0e91ac` (rebased cleanly onto `80a9313`, which only bumped `codeql-action` in `.github/workflows/security.yml`).
- [x] Install `ffmpeg`/`ffprobe` (`6.1.1-3ubuntu5`) and `golangci-lint` `v2.15.0` (built with `go1.27.4`) in VM.
- [x] Create branch `refactor/collapse-mix-estimation-seam` off `origin/main` (`80a9313`).
- [x] Write `docs/plans/collapse-mix-estimation-seam.md` and update `docs/plans/README.md`.
- [x] Claim `#95` (`@me`, `work-started`, `ready-for-agent`, remove `needs-triage`) and post kickoff comment (`issuecomment-8153902977`).

#### Verification Plan

- `gh issue view 95 -R GCherry/ytmix --json assignees,labels,comments` confirms assignment, labels, and kickoff comment.
- `git branch --show-current` outputs `refactor/collapse-mix-estimation-seam`.

#### Phase Summary

Verified all 4 bugs and 5 Done-When criteria from `#95` live on `main@a0e91ac`, rebased branch `refactor/collapse-mix-estimation-seam` onto `origin/main@80a9313`, installed `ffmpeg`/`ffprobe` `6.1.1-3ubuntu5` and `golangci-lint` `v2.15.0` (`go1.27.4`), wrote this plan with `## Grill`, updated `docs/plans/README.md`, and claimed `#95` with kickoff comment `issuecomment-8153902977`.

## Wave 1: Implementation & Verification <!-- serial -->

**Triggered by:** Agent (Engineering) — Dec 28, 2026

### Phase 1: Unify Segmented FPS in `internal/render` & Deepen `MixPlan.Estimate` + `EncoderCache` in `internal/mixer`

Status: Complete
**Triggered by:** Agent (Engineering) — Dec 28, 2026

- [x] Add `isReactiveVisualizerConfig`, `SegmentedUsesReactiveVisualizer`, and unify `ResolveSegmentedFPS` in `internal/render/segments.go` (removing `segmentedFPSItem` / `resolveUniformSegmentedFPS`).
- [x] Expand `SegmentEstimateInput` (`BeatReactive`, `HasReactiveViz`, `Visualizer`), add `segmentSpecsFromEstimateInput`, `ResolveSegmentedEstimateFPS`, `EstimateUsesReactiveVisualizer`, and update `estimateSegmentedVideo` in `internal/render/estimate.go`.
- [x] Add mutex-guarded resolution-keyed `EncoderCache` in `internal/mixer/encoder_cache.go` with in-flight coalescing, cancellation-safe waiting, and defensive slice cloning.
- [x] Validate `MotionSubtlety` (`0..100`) in `internal/mixer/plan.go`, carry `BeatReactive`/`MotionSubtlety` in `internal/mixer/manifest.go` `buildLayer0SpecFromConfig`, and populate `BeatReactive`/`HasReactiveViz`/`Visualizer` on `estInputs[i]` in `internal/mixer/segments.go`.
- [x] Deepen `MixPlan.Estimate(ctx, tracks, EstimateOptions)` in `internal/mixer/plan.go` and `internal/mixer/estimator.go`; update `internal/mixer/mixer.go`, `cmd/ytmix/main.go`, and `internal/mixer/mixer_test.go`.
- [x] Add regression tests in `internal/render/estimate_test.go` and `internal/mixer/estimator_test.go` (beat-reactive FPS, per-Track reactive visualizer FPS, `EncoderCache` darwin Intel bitrates + `-race` concurrency + cancelled waiter/context safety, Backdrop Seamless Loop & `AnimateLoops` estimation).

#### Verification Plan

- `go test -race -count=1 ./internal/render` → exit `0` (`53.047s`).
- `go test -race -count=1 -run 'TestEncoderCache|TestMixPlanEstimate|TestEstimateTracks' ./internal/mixer` → exit `0` (`1.098s`).
- `go test -race -count=1 -skip '^(TestE2E|TestGenerateLoop.*RealFFmpeg)' ./internal/mixer` → exit `0` (`86.924s`).
- `go test -count=1 -run '^TestGenerateLoop.*RealFFmpeg' ./internal/mixer` → exit `0` (`70.009s`).
- `go test -race -count=1 -v -run 'TestE2EPipeline' ./internal/mixer` → exit `0` (`275.172s`, all 7 subtests).
- `go test -race -count=1 -v -run '^(TestE2ESegmentedPerTrackMedia|TestE2ESegmentedAnimatedLoopAndBeatReactive)$' ./internal/mixer` → exit `0` (`228.121s`).

#### Phase Summary

Unified segmented FPS calculation directly inside `render.ResolveSegmentedFPS` (eliminating `segmentedFPSItem` and `resolveUniformSegmentedFPS`) and exposed `ResolveSegmentedEstimateFPS` / `EstimateUsesReactiveVisualizer` / `SegmentedUsesReactiveVisualizer`. Added `mixer.EncoderCache` keyed by mode and canonical resolution (`"default"`, `"pathd:1080p"`, `"pathd:1440p"`, `"pathd:4k"`), coalescing concurrent probes without holding the mutex across FFmpeg calls. Deepened `MixPlan.Estimate(ctx, tracks, EstimateOptions)` to own `Mix Backdrop` reconciliation, Backdrop `Seamless Loop` awareness, `AnimateLoops` Path C → Path A/B upgrade, and hardware encoder selection. Fixed `SA1012` in `estimator_test.go` and hardened `inFlight` waits against caller cancellation.

### Phase 2: Resolution-Keyed Cache & Thin `handleEstimate` in `internal/ui` + `app.js` Parity

Status: Complete
**Triggered by:** Agent (Engineering) — Dec 28, 2026

- [x] Replace `encoderOnce` / `pathDEncoderOnce` on `ui.Server` with `encoderCache *mixer.EncoderCache` in `internal/ui/server.go`.
- [x] Expand `estimateRequest` with `VisualizerPosition`, `VisualizerSize`, `ArtCardPosition`, `ArtCardSize`, `UseBackdropLoop`, `BeatReactive`, `MotionSubtlety` and collapse `handleEstimate` in `internal/ui/handlers_probe.go` onto `plan.Estimate(...)` while preserving ADR-0002 confinement.
- [x] Update `detectRenderingPath`, `buildTrackOverridesPayload`, and `buildEstimatePayload` in `internal/ui/assets/app.js` for Backdrop Seamless Loop, `beatReactive`/`trackBpm`/`motionSubtlety`, and Stage geometry parity.
- [x] Update `internal/ui/server_test.go:169` embedded `/app.js` token assertions and add regression tests for resolution-keyed `detectPathDEncoder` (`darwin` Intel fallback, `-race`), `/api/estimate` `useBackdropLoop` (loopback, LAN, missing loop 400, segmented), `beatReactive`, and Stage geometry validation.

#### Verification Plan

- `node --check internal/ui/assets/app.js` → exit `0`.
- `go test -race -count=1 -skip '^Test(LoopGenerateSecurityAndSpendConfirmation|TrackLoopRegenerate)' ./internal/ui` → exit `0` (`1.437s`).
- `go test -count=1 ./internal/ui` → exit `0` (`108.108s`, including all 3 real-FFmpeg loop-generation tests).

#### Phase Summary

Replaced `ui.Server`'s single `sync.Once` Path D cache with `mixer.EncoderCache` so switching `1080p` → `1440p` → `4k` resolves ADR-0003 VideoToolbox fallback bitrates (`16000k` / `24000k` / `36000k`). Collapsed `handleEstimate` onto `plan.Estimate(...)` while keeping session `backdrop_loop.mp4` confined via `openFileInDir` (allowing LAN `useBackdropLoop` without exposing host paths) and keeping upload-mode dry runs on client `BGMeta`. Added matching `app.js` payload/path-detection fields and regression tests.

### Phase 3: Consolidate `internal/mcp` Shared Mix Input Schema, Track Probing & `PlanInput` Mapping

Status: Complete
**Triggered by:** Agent (Engineering) — Dec 28, 2026

- [x] Create `internal/mcp/mix_input.go` with `mixTrackInput`, `mixArgs`, `buildMixInputSchemaProperties(requireTrackPath)`, `validateMixArgs`, `buildMixPlanInput`, and `resolveMixTracks`.
- [x] Refactor `internal/mcp/plan.go` and `internal/mcp/render_jobs.go` to reuse `internal/mcp/mix_input.go` (deleting `resolvePlanTracks` and `resolveRenderTracks`) and call `plan.Estimate(ctx, tracks, mixer.EstimateOptions{...})`.
- [x] Add parity and regression tests in `internal/mcp/plan_test.go` and `internal/mcp/render_jobs_test.go` (schema parity across `plan_mix`/`start_render`, `visualizerPosition`/`visualizerSize`, `beatReactive`, `animateLoops`, `motionSubtlety` bounds, `RunWithTracksFn` forwarding).

#### Verification Plan

- `go test -race -count=1 ./internal/mcp` → exit `0` (`2.471s`).

#### Phase Summary

Extracted `internal/mcp/mix_input.go` as the single source of truth for `plan_mix` and `start_render` schema properties, argument validation, `mixer.PlanInput` mapping, and batched `ffprobe` track resolution, closing the `visualizerPosition`/`visualizerSize`/`animateLoops`/`beatReactive`/`motionSubtlety` parity gaps. `startRenderArgs` embeds `mixArgs` plus only `outDir`, `out`, and `timestamps`. Fixed unchecked type assertion in `plan_test.go` (`errcheck`).

## Verification Evidence

- `gofmt -l .` → exit `0` (empty output)
- `go vet ./...` → exit `0`
- `$(go env GOPATH)/bin/golangci-lint run` (`v2.15.0`, built with `go1.27.4`) → exit `0` (`0 issues.`)
- `go build ./...` → exit `0`
- `GOOS=darwin go build ./...` → exit `0`
- `node --check internal/ui/assets/app.js` → exit `0`
- Structural hygiene checks:
  - `go list -f '{{.Imports}}' ./internal/render` → zero `github.com/GCherry/ytmix/internal/` imports
  - `go list -f '{{.Imports}}' ./internal/ui` → zero `internal/mcp` imports
  - `go list -f '{{.Imports}}' ./internal/mcp` → zero `internal/ui` imports
  - `git diff go.mod go.sum` → empty
  - `rg -n '\b(resolvePlanTracks|resolveRenderTracks|resolveSegmentedEstimateFPS|pathDEncoderOnce|resolveUniformSegmentedFPS|segmentedFPSItem)\b' cmd/ internal/` → `NONE`
- Race & unit test suites:
  - `go test -race -count=1 ./cmd/ytmix` → exit `0` (`1.192s`)
  - `go test -race -count=1 ./internal/audio` → exit `0` (`1.100s`)
  - `go test -race -count=1 ./internal/loopgen` → exit `0` (`1.203s`)
  - `go test -race -count=1 ./internal/mcp` → exit `0` (`2.471s`, re-run after `plan_test.go` lint fix)
  - `go test -race -count=1 ./internal/mixjob` → exit `0` (`1.045s`)
  - `go test -race -count=1 ./internal/probe` → exit `0` (`1.124s`)
  - `go test -race -count=1 ./internal/render` → exit `0` (`53.047s`)
  - `go test -race -count=1 ./internal/sound` → exit `0` (`1.453s`)
  - `go test -race -count=1 ./internal/subtitle` → exit `0` (`1.068s`)
  - `go test -race -count=1 -skip '^Test(LoopGenerateSecurityAndSpendConfirmation|TrackLoopRegenerate)' ./internal/ui` → exit `0` (`1.422s`, re-run after Round 1 fix; confirms upload-mode `bgProbes == 0`)
  - `go test -count=1 ./internal/ui` → exit `0` (`108.108s`, covers the 3 real-FFmpeg loop-generation tests skipped under `-race` locally; full `-race` run executes in PR CI on `ubuntu-latest` without `ffmpeg`)
  - `go test -race -count=1 -skip '^(TestE2E|TestGenerateLoop.*RealFFmpeg)' ./internal/mixer` → exit `0` (`89.187s`, re-run after Round 1 fix covering `SkipFileCheck` video BG probing, `Layer0Black` backdrop guard, and cancelled in-flight encoder-cache waiter)
  - `go test -count=1 -run '^TestGenerateLoop.*RealFFmpeg' ./internal/mixer` → exit `0` (`70.009s`)
- Round 1 review fixes (verified with `gofmt`, `go vet`, `golangci-lint` `0 issues.`, `go build ./...`, `GOOS=darwin go build ./...`, `node --check internal/ui/assets/app.js`, and the `-race` runs above):
  - Removed `!opts.skipFileCheck &&` from both `probe.ProbeBackgroundVisual` guards in `internal/mixer/estimator.go` so `mixer.runPipeline` (`SkipFileCheck: true`, `BGMeta: nil`) continues to `ffprobe` real video Background Visuals while upload-mode `ui.handleEstimate` still hits `opts.bgMeta != nil` first.
  - Tightened `backdropLoopAppliesToPlan` so explicit `Layer0Black` and `Layer0Visualizer` are never overridden by `BackdropLoopPath`.
  - Wrapped `EncoderCache.getOrProbe` cleanup (`inFlight` delete, `close(call.done)`, cache insert) in `defer` with a `completed` flag so panics cannot deadlock waiters, and added a cancelled in-flight waiter regression test.
- FFmpeg E2E pipeline suites (`ffmpeg 6.1.1-3ubuntu5`, run on commit `2d49834`):
  - `go test -race -count=1 -v -run 'TestE2EPipeline' ./internal/mixer` → exit `0` (`275.172s`, all 7 subtests passed)
  - `go test -race -count=1 -v -run '^(TestE2ESegmentedPerTrackMedia|TestE2ESegmentedAnimatedLoopAndBeatReactive)$' ./internal/mixer` → exit `0` (`228.121s`: `TestE2ESegmentedPerTrackMedia` `32.81s`, `TestE2ESegmentedAnimatedLoopAndBeatReactive` `194.10s`)
- Note: Full `internal/ui` and `internal/mixer` `-race` combined with real-FFmpeg loop-generation tests were split locally to stay under the VM's 600s per-command limit; exact CI matrix (`ubuntu-latest` `-race -timeout 20m`, `windows-latest`, `e2e`) runs on the PR before merge.

## Final Recap

Collapsed Mix estimation, resolution-keyed hardware encoder caching, Backdrop `Seamless Loop` awareness, and segmented FPS resolution into `MixPlan.Estimate` (`internal/mixer`) and `ResolveSegmentedFPS` (`internal/render`), fixing all 4 runtime bugs identified in `#95`:
1. `ui.Server.detectPathDEncoder` now uses `mixer.EncoderCache` keyed by canonical resolution (`1080p`/`1440p`/`4k`) instead of freezing on a single `sync.Once`, restoring ADR-0003 VideoToolbox fallback bitrates (`16000k`/`24000k`/`36000k`).
2. `render.ResolveSegmentedEstimateFPS` delegates directly to `render.ResolveSegmentedFPS` (including `BeatReactive` and per-Track reactive `Auto Visualizer`), removing the `2/10 fps` vs. `30 fps` mismatch.
3. `ui.estimateRequest`, `ui.handleEstimate`, and `app.js` now pass and reconcile `useBackdropLoop`, `beatReactive`, `motionSubtlety`, `visualizerPosition`, `visualizerSize`, `artCardPosition`, and `artCardSize` while preserving ADR-0002 confinement.
4. `internal/mcp/mix_input.go` consolidates JSON Schema, validation, `PlanInput` mapping, and batched `ffprobe` track resolution across `plan_mix` and `start_render`, closing all parity gaps (`visualizerPosition`, `visualizerSize`, `animateLoops`, `beatReactive`, `motionSubtlety`).

## Deployment Plan

Pure internal Go + embedded JS refactor (`two-way door`; zero external dependency or schema changes). Archive this plan to `docs/plans/archive/`, open PR targeting `main` with `Closes #95`, wait for green GitHub Actions CI (`workflow-lint`, `lint`, `test` on Linux + Windows, `e2e`), squash-merge with `--delete-branch --match-head-commit`, and verify post-merge `main` CI health. Roll back cleanly by reverting the squash-merge commit if ever needed.
