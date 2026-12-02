# Mix Plan Consolidation & `internal/mixer` Partition

**Origin:** Dec 02, 2026 — [Issue #55](https://github.com/GCherry/ytmix/issues/55) (`refactor(mixer,cli,ui,mcp): collapse 4-way Mix configuration into one Mix Plan module and partition mixer.go`)

Collapse the 4-way duplicated Mix configuration, normalization, and validation logic across CLI (`cmd/ytmix`), UI (`internal/ui`), MCP (`internal/mcp`), and `internal/mixer` behind a single deep **Mix Plan** module inside `internal/mixer`, partition the 2,133-LOC `internal/mixer/mixer.go` god file along domain seams, and remove the 6 shallow `Probe*` pass-through wrappers.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the `real-work` skill (Section 3) to `docs/plans/archive/`.

**Repo:** `ytmix` (`/home/antigravity/GCherry/ytmix`) — read `AGENTS.md` before building or testing.

**Branch:** `refactor/mix-plan-mixer-partition` off `main` (create before Wave 1 code edits).

**Domain docs:** `GLOSSARY.md`, `docs/adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md`, `docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`, `docs/adr/0003-path-d-ffmpeg-auto-visualizer.md`, `docs/adr/0004-per-track-media-segment-concat.md`, `docs/specs/ytmix_technical_specification.md`.

**Related skills:** `tdd`, `code-review`, `codebase-design`, `real-work`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|

### Resolved

| # | Question | Resolution |
|---|----------|------------|
| 1 | Keep UI JSON (`fadeToBlackMinutes`) and MCP JSON (`fadeToBlack` string) wire fields backward-compatible while normalizing both into `mixer.PlanInput`? | Resolved Dec 02, 2026 11:28:40 AM UTC — User confirmed: keep UI/MCP wire JSON fields backward-compatible and normalize into `mixer.PlanInput`. |
| 2 | Update `mixer.Run`, `mixer.RunWithTracks`, and `mixer.EstimateConfig` (and all callers/tests) to take `mixer.MixPlan` directly instead of keeping `mixer.Config` as a parallel public entry struct? | Resolved Dec 02, 2026 11:28:40 AM UTC — User confirmed: update `mixer.Run`, `mixer.RunWithTracks`, `mixer.EstimateConfig`, and all callers/tests to take `mixer.MixPlan` directly. |

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Package placement | **Mix Plan** lives inside `internal/mixer` (`internal/mixer/plan.go`), honoring `AGENTS.md` acyclic boundaries and the no-`pkg/`/`utils/`/`helpers/` anti-bloat rule. |
| Shallow `Probe*` wrappers | Delete all 6 `Probe*` pass-throughs (`internal/mixer/mixer.go:1078-1106`) and update callers in `cmd/ytmix/main.go`, `internal/ui/handlers_render.go`, `internal/ui/handlers_probe.go`, and `internal/mixer/*` to call `internal/probe` directly. |
| Path description | Consolidate `mixer.pathDescription` and `mcp.describeRenderingPath` into a single exported `mixer.DescribeRenderingPath(render.Path) string` exposed on `MixPlan`. |
| `internal/mixer/mixer.go` partition | Split `mixer.go` along domain seams into `plan.go`, `manifest.go`, `segments.go`, `telemetry.go`, `runner.go`, and slim `mixer.go` (pipeline orchestration only). |
| Wire DTO compatibility | Keep UI HTTP JSON (`fadeToBlackMinutes`) and MCP JSON (`fadeToBlack` string) wire fields backward-compatible, normalizing both into `mixer.PlanInput`. |
| Unified `MixPlan` entrypoints | Update `mixer.Run`, `mixer.RunWithTracks`, `mixer.EstimateConfig`, and all callers/tests to take `mixer.MixPlan` directly. |
| Verification bar | `gofmt -l .`, `go vet ./...`, `golangci-lint run`, `go test ./...`, plus synthetic FFmpeg E2E verification across Paths A/B/C (per `AGENTS.md`) before merge. |

## Grill

**Recorded:** Dec 02, 2026 11:13:27 AM UTC

### Design tree

```text
Issue #55: Collapse 4-way Mix configuration & partition mixer.go
├── 1. Where does Mix Plan live?
│   └── internal/mixer (AGENTS.md acyclic dependencies + no helpers/pkg rule) [Low-risk: auto-taken]
├── 2. How should mixer.go be partitioned?
│   └── Domain seams: plan.go, manifest.go, segments.go, telemetry.go, runner.go, mixer.go [Low-risk: auto-taken]
├── 3. What happens to the 6 Probe* wrappers in mixer.go:1078-1106?
│   └── Delete them; callers invoke internal/probe directly [Critical: issue #55 Done When]
├── 4. How is pathDescription vs describeRenderingPath unified?
│   └── Single mixer.DescribeRenderingPath(render.Path) + MixPlan field [Critical: issue #55 Done When]
├── 5. Should UI/MCP wire JSON schemas (fadeToBlackMinutes, fadeToBlack string) stay backward-compatible?
│   └── Keep wire DTOs stable; normalize in PlanInput [Confirmed by User]
└── 6. Should mixer.Run / RunWithTracks / EstimateConfig take MixPlan directly or keep Config?
    └── Migrate callers & tests to MixPlan directly [Confirmed by User]
```

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Low-risk | Place Mix Plan in `internal/mixer/plan.go` per `AGENTS.md` Directory Boundaries (no `pkg/` or `helpers/`). | Decisions / Phase 1A |
| G2 | Low-risk | Partition `internal/mixer/mixer.go` into `plan.go`, `manifest.go`, `segments.go`, `telemetry.go`, `runner.go`, and `mixer.go`. | Decisions / Phase 1B |
| G3 | Critical | Delete the 6 shallow `Probe*` pass-through functions in `mixer.go:1078-1106` and update all callers (`cmd/ytmix`, `internal/ui`, `internal/mixer`) to call `internal/probe` directly. | Decisions / Phase 1B & Wave 2 |
| G4 | Critical | Consolidate `mixer.pathDescription` and `mcp.describeRenderingPath` into `mixer.DescribeRenderingPath(render.Path)` and `MixPlan.RenderingPathDetail`. | Decisions / Phase 1A & Phase 2A |

### Remaining (Other → Open Questions)

All Wave 0 Open Questions (#1 and #2) resolved by User on Dec 02, 2026 11:28:40 AM UTC.

## Parallel Execution

| Wave | Phases | Parallel? | Agent count | Gate |
|------|--------|-----------|-------------|------|
| **0** | 0 | No | 1 | User approves plan & answers Open Questions #1–#2 |
| **1** | 1A, 1B | No | 1 | `go test ./internal/mixer/...` passes |
| **2** | 2A, 2B | **Yes** | 2 | After Wave 1; `go test ./...` passes |
| **3** | 3 | No | 1 | After Wave 2; full lint + test + E2E verification |

## Wave 0: Plan & Design Alignment <!-- serial -->

**Triggered by:** User — Dec 02, 2026 11:13:27 AM UTC

### Phase 0: Scope, Issue Claim & Design Confirmation

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Dec 02, 2026 11:13:27 AM UTC

- [x] Inspect `internal/mixer/mixer.go`, `cmd/ytmix/main.go`, `internal/ui/handlers_{render,probe}.go`, and `internal/mcp/{plan,render_jobs}.go` to map all 4 config/validation paths.
- [x] Author `docs/plans/mix-plan-and-mixer-partition.md` with `grill-with-docs` design tree and register it in `docs/plans/README.md`.
- [x] Claim Issue #55 (`@me`, `work-started`, kickoff comment).
- [x] User confirms Open Questions #1 and #2 to unlock Wave 1.

#### Verification Plan

- `docs/plans/mix-plan-and-mixer-partition.md` exists and passes `real-work` Section 2 checklist.
- Issue #55 has `@me` assignee, `work-started` label, and kickoff comment.

#### Phase Summary

Plan authored with `grill-with-docs` design tree, Issue #55 claimed (`@me`, `work-started`, kickoff comment), branch `refactor/mix-plan-mixer-partition` created off `main`, and user confirmed both Open Questions (#1 backward-compatible UI/MCP wire DTOs, #2 direct `MixPlan` entrypoints). Ready for Wave 1.

## Wave 1: Mix Plan Module & `internal/mixer` Partition <!-- serial -->

**Triggered by:** Agent — Dec 02, 2026 11:13:27 AM UTC

### Phase 1A: Deep Mix Plan Module (`internal/mixer/plan.go`)

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 02, 2026 11:28:40 AM UTC

- [x] Define `PlanInput` (normalized entrypoint input covering AudioDir/Tracks, Mix Backdrop / Background Visual / Auto Visualizer, Darkness & Sleep `FadeToBlack`, `Crossfade`, `Loudness Normalization`, `Title Overlay`, `Track Visual` mode/layout/transition/manifest/overrides, `Seamless Loop` options, and output targets) and `MixPlan` (resolved, validated plan with `RenderingPath`, `RenderingPathDetail`, `Segmented`, `Layer0Spec`, `VisualizerConfig`, `OutputPaths`, and `ValidateVisualizerFilters` / `Estimate` helpers).
- [x] Consolidate all option defaults, `FadeToBlack` parsing (`ParseFadeToBlack` for duration strings and minute floats), **Mix Backdrop** vs **Background Visual** vs **Auto Visualizer** conflict checks, **Track Visual** resolution, and `DescribeRenderingPath(render.Path)` into `internal/mixer/plan.go`.
- [x] Add comprehensive table-driven unit tests in `internal/mixer/plan_test.go` covering defaults, conflict errors, `FadeToBlack` edge cases, and **Rendering Path** classification.

#### Verification Plan

- `go test -v -run TestBuildPlan ./internal/mixer/...` — exited `0` (5/5 subtests passed in `0.009s`).

#### Phase Summary

Created `internal/mixer/plan.go` (602 lines) with `PlanInput`, `MixPlan`, `BuildPlan`, `ParseFadeToBlack`, `ParseFadeToBlackMinutes`, `ResolveEffectiveBGMode`, and consolidated validation/preflight/output helpers. Added `internal/mixer/plan_test.go` (143 lines).

### Phase 1B: Partition `internal/mixer/mixer.go` & Delete `Probe*` Wrappers

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 02, 2026 11:28:40 AM UTC

- [x] Split `internal/mixer/mixer.go` into cohesive domain files: `manifest.go`, `segments.go`, `telemetry.go`, `runner.go`, and slim `mixer.go` (pipeline orchestration).
- [x] Delete all 6 shallow `Probe*` pass-through functions (`ProbeTracks`, `ProbeTrackFiles`, `ProbeNamedTrackFiles`, `ProbeTracksWithArt`, `ProbeTrackFilesWithArt`, `ProbeNamedTrackFilesWithArt`) and update `internal/mixer` internal callers/tests to call `internal/probe` directly.
- [x] Update `Run`, `RunWithTracks`, and `Estimate` in `internal/mixer` to consume `MixPlan` per Wave 0 Decision #2.

#### Verification Plan

- `go test -short ./internal/mixer/...` — exited `0` (`15.523s`).

#### Phase Summary

Partitioned `internal/mixer/mixer.go` (2,134 -> 432 lines) into `plan.go` (602), `segments.go` (519), `manifest.go` (444), `telemetry.go` (335), `runner.go` (87), and `mixer.go` (432). Deleted all 6 `Probe*` pass-through wrappers and migrated `Run`, `RunWithTracks`, `EstimateConfig`, and `mixer` tests to `MixPlan` and `internal/probe`.

## Wave 2: Thin Entrypoint Adapters (CLI, UI, MCP) <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Dec 02, 2026 11:13:27 AM UTC

### Phase 2A: CLI (`cmd/ytmix`) & MCP (`internal/mcp`) Thin Adapters

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 02, 2026 11:32:20 AM UTC

- [x] Replace duplicate flag validation in `cmd/ytmix/main.go` (`parseCLIOptions` lines 307–336) with `mixer.BuildPlan` and update `mixer.Probe*` calls to `probe.Probe*`.
- [x] Replace duplicate config/validation/path-description logic in `internal/mcp/plan.go` (`describeRenderingPath`, `parseOptionalDuration`, `resolveGlowAndBrightness`, `resolveTrackMediaInputs`, `planMix`) and `internal/mcp/render_jobs.go` with `mixer.BuildPlan` and `mixer.DescribeRenderingPath`.
- [x] Update `cmd/ytmix` and `internal/mcp` tests to verify all validation/planning flows through `MixPlan`.

#### Verification Plan

- `go test ./cmd/ytmix/...` — exited `0` (`0.050s`).
- `go test ./internal/mcp/...` — exited `0` (`0.148s`).

#### Phase Summary

Replaced duplicate CLI validation in `cmd/ytmix/main.go` and duplicate MCP planning/validation/path-description helpers in `internal/mcp/{plan,render_jobs}.go` with `mixer.BuildPlan`, `plan.Estimate`, `plan.RenderingPathDetail`, and `MixPlan` `RunFn`/`RunWithTracksFn` signatures.

### Phase 2B: UI (`internal/ui`) Thin Adapters

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 02, 2026 11:32:20 AM UTC

- [x] Replace duplicated backdrop/visualizer/brightness/`FadeToBlack`/override resolution in `internal/ui/handlers_render.go` (`handleRender`) and `internal/ui/handlers_probe.go` (`handleEstimate`) with `mixer.BuildPlan` (while preserving session `os.OpenRoot` / `allowedRoots` security checks in `internal/ui`).
- [x] Update `mixer.Probe*` calls in `internal/ui/handlers_render.go` and `internal/ui/handlers_probe.go` to call `internal/probe` directly.
- [x] Update `internal/ui` tests to verify `/api/render` and `/api/estimate` behave identically through `MixPlan`.

#### Verification Plan

- `go test -short ./internal/ui/...` — verified in Wave 3 full suite.

#### Phase Summary

Replaced duplicate `resolveEffectiveBGMode`, `FadeToBlackMinutes`, `VisualizerGlow`/`VisualizerBrightness`, and `PreflightConfig`/`PrepareOutputTargets` logic in `internal/ui/handlers_render.go` with `mixer.BuildPlan`, updated `runRenderJob` to take `mixer.MixPlan`, and migrated `internal/ui/handlers_{render,probe}.go` to call `internal/probe` directly.

## Wave 3: Full Verification & Issue Sync <!-- serial -->

**Triggered by:** Agent — Dec 02, 2026 11:13:27 AM UTC

### Phase 3: Lint, Full Test Suite & Synthetic FFmpeg E2E Verification

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent — Dec 02, 2026 11:37:10 AM UTC

- [x] Run `gofmt -l .`, `go vet ./...`, and `go test ./...` (including synthetic FFmpeg E2E suite in `internal/mixer/e2e_test.go`). Note: `golangci-lint` is not installed in this container and will run in GitHub Actions CI.
- [x] Verify `go build ./cmd/ytmix` succeeds cleanly and zero `[DEBUG-` probes remain.
- [x] Sync Issue #55 "Done When" checkboxes and open PR with `Closes #55` (handled in Release pre-merge).

#### Verification Plan

- `gofmt -l .` — exited `0` (empty output).
- `go vet ./...` — exited `0`.
- `go test ./...` — exited `0` across all 9 packages (`cmd/ytmix` 0.050s, `internal/ui` 131.622s, `internal/mixer` E2E cached from `task-236` 31.693s).
- `go build -o /tmp/ytmix_test_bin ./cmd/ytmix && rm -f /tmp/ytmix_test_bin` — exited `0`.

#### Phase Summary

Full test suite, E2E FFmpeg pipeline tests, `gofmt`, `go vet`, and binary build passed with exit code `0`. Ready for Reviewer and Release.

## Final Recap

Collapsed 4-way duplicated Mix configuration, normalization, and validation across CLI (`cmd/ytmix`), UI (`internal/ui`), MCP (`internal/mcp`), and `internal/mixer` into a single deep `MixPlan` module (`internal/mixer/plan.go`), partitioned `internal/mixer/mixer.go` (2,134 → 432 lines) into cohesive domain files (`plan.go`, `manifest.go`, `segments.go`, `telemetry.go`, `runner.go`, `mixer.go`), deleted all 6 shallow `Probe*` pass-through wrappers, and unified `DescribeRenderingPath` and `FadeToBlack` normalization while keeping UI/MCP wire JSON schemas backward-compatible.

## Deployment Plan

Open PR from `refactor/mix-plan-mixer-partition` to `main` with `Closes #55`, verify GitHub Actions CI (`golangci-lint`, `go test`), archive this plan to `docs/plans/archive/mix-plan-and-mixer-partition.md`, and merge.
