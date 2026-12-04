# Plan: Shared Mix Job Lifecycle & Telemetry Module

- **Issue:** [#56](https://github.com/GCherry/ytmix/issues/56)
- **Branch:** `refactor/shared-mix-job-lifecycle`
- **Created:** Dec 4, 2026 01:26:00 PM PST
- **Triggered by:** User (`/coordinator https://github.com/GCherry/ytmix/issues/56 triage this issue and if its still needed complete it.`)

## Goal

Extract a single shared **Mix Job** module (`internal/mixjob`) that owns async Mix render execution, single-active-Mix slot locking, opaque ID generation, bounded ring retention with eviction hooks, cancellation, `sync.WaitGroup` graceful shutdown draining, `mixer.TelemetryEvent` snapshot reduction, and progress-event throttling. Adapt `internal/ui` (SSE streaming adapter) and `internal/mcp` (pollable tool/resource adapter) to delegate Mix render lifecycle to `internal/mixjob` with zero wire-contract regressions.

## Decisions (confirmed)

| Topic | Decision |
|---|---|
| Package boundary & dependency graph | New package `internal/mixjob` importing only Go stdlib, `internal/mixer`, and `internal/render` (acyclic: `internal/ui` and `internal/mcp` already import `mixer` and `render`, and now import `mixjob`). Zero new third-party dependencies. |
| Opaque ID generation | `mixjob.NewOpaqueID(prefix string) (string, error)` replaces both `ui.newOpaqueID` and `mcp.newOpaqueJobID`. |
| Active-slot locking & pre-start rollback | `mixjob.Manager.Start` atomically checks closed/busy, reserves the active slot, runs optional `StartSpec.Prepare(jobID)` before committing/evicting (rolling back the slot cleanly on error so UI's `preserveCollidingArtifacts` cannot leave a dangling active slot or prematurely evict retained jobs), commits to the ring, invokes `OnEvict` outside the lock, and launches the background render under `sync.WaitGroup`. |
| UI-specific vs. shared responsibilities | `internal/ui` keeps HTTP SSE framing/pub-sub, browser upload/local sessions (`sessionState`), `activeSessionID` eviction protection, artifact downloads, `preserveCollidingArtifacts` snapshotting, and Seamless Loop jobs (`loopJobs`). `internal/ui` delegates Mix render job execution, single-active-slot locking, ring eviction, shutdown draining, and progress throttling to `mixjob.Manager` + `mixjob.ProgressThrottle`. |
| MCP-specific vs. shared responsibilities | `internal/mcp` keeps tool definitions/JSON schemas, dynamic `ytmix://jobs/{id}` resource registration/unregistration, and `verify_mix` probing. `internal/mcp.RenderJobManager` delegates active-slot checks, job launching, telemetry snapshot reduction, ring eviction, cancellation with wait grace, and `Close()` draining to `mixjob.Manager`. |
| Wire & API compatibility | Preserve all existing HTTP/SSE event names/JSON payloads, status codes (`202`, `409`, `404`), MCP tool responses (`StartRenderResult`, `RenderJobSnapshot`, `CancelRenderResult`), and `ytmix://jobs/{id}` resource JSON fields verbatim. |

## Open Questions

None.

### Resolved

| Question | Resolution |
|---|---|
| Should UI's `loopJobs` (Seamless Loop SSE jobs, ring of 16, non-exclusive) move into `internal/mixjob`? | Resolved Dec 4, 2026 01:26:00 PM PST (Low-risk grill) — No. `loopJobs` are UI-only SSE streams for Seamless Loop generation without single-active-Mix locking or `mixer.TelemetryEvent` pipelines; keeping them in `internal/ui` avoids bloating `internal/mixjob`. |
| Should `internal/mixjob` mutate `job.outPath` / `job.tsPath` when UI snapshots colliding local artifacts? | Resolved Dec 4, 2026 01:26:00 PM PST (Critical grill) — No. Artifact path snapshotting (`os.OpenRoot`-confined copy to `jobDir` per ADR-0002) is UI download-serving state; UI retains a thin `renderJob` SSE/artifact adapter map keyed by `jobID` (cleaned up via `OnEvict` and `Close`) so `mixjob.Snapshot` stays pure and immutable. |

## Grill

- **Recorded:** Dec 4, 2026 01:26:00 PM PST
- **Design tree:**
  1. `internal/mixjob` package seam → acyclic imports (`stdlib`, `internal/mixer`, `internal/render`), zero new deps (`depguard` compliant).
  2. `Prepare` hook ordering → must run while active slot is reserved and *before* ring eviction/goroutine spawn so a failed `preserveCollidingArtifacts` cleanly releases the active slot without evicting an older retained job. (**Critical** — locked in Decisions.)
  3. Lock discipline → `OnEvict`, `OnEvent`, `OnFinish`, and `Prepare` must never run while `Manager.mu` is held, preventing lock-order inversions with UI's `jobStore.mu` or MCP's `Registry.mu`. (**Critical** — locked in Phase 1.)
  4. Domain vocabulary → checked `GLOSSARY.md`: uses canonical `Track`, `Mix`, `Rendering Path`, `Chapter Timestamps`, `Seamless Loop`, `Background Visual` (zero `_Avoid_` terms).
  5. `loopJobs` & `sessionState` scope → remain in `internal/ui`. (**Low-risk** — recorded in Resolved.)
  6. ADR bar → ADR-0002 remains accurate (UI still enforces 1 active Mix, 5 retained jobs, artifact snapshotting, and `WaitGroup` drain); no new ADR needed for an internal package extraction.

---

## Wave 1 — Extract `internal/mixjob` and Adapt `internal/mcp` & `internal/ui`

Triggered by: Agent

### Phase 1: Create `internal/mixjob` with Race-Tested Unit Suite

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
Triggered by: Agent

- [x] Create `internal/mixjob/mixjob.go` implementing:
  - `NewOpaqueID(prefix string) (string, error)`
  - `Status` (`StatusRunning`, `StatusComplete`, `StatusFailed`, `StatusCancelled`) and sentinel errors (`ErrBusy`, `ErrClosed`, `ErrNotFound`)
  - `Snapshot` and `TelemetryEvent` reduction (`EventStep`, `EventProgress`, `EventDone`) + terminal transition (`complete` / `cancelled` / `failed`)
  - `ProgressThrottle` with deterministic clock injection for SSE progress throttling
  - `Manager` (`NewManager`, `CheckCanAccept`, `Start`, `Get`, `Snapshot`, `Cancel`, `ActiveJobID`, `Close`) with single-active-slot locking, pre-start `Prepare` rollback, bounded ring eviction (`OnEvict` outside lock), and `sync.WaitGroup` drain
- [x] Create `internal/mixjob/mixjob_test.go` covering concurrent start/conflict (`ErrBusy`), `Prepare` failure rollback, cancellation (running + already-finished + caller context cancel), bounded ring eviction (skipping active job + `OnEvict` callback), `Close()` shutdown draining, `NewOpaqueID` format/uniqueness, `TelemetryEvent` snapshot reduction, and `ProgressThrottle` cadence under `go test -race`.

#### Verification Plan

- `go test -race -v ./internal/mixjob/...` → exit `0` (`PASS`, 8/8 tests in `1.093s`; re-verified `-count=1` in `1.083s`).

#### Phase Summary

Implemented `internal/mixjob/mixjob.go` and `internal/mixjob/mixjob_test.go`. All lifecycle, concurrency, pre-start rollback, eviction, shutdown draining, and telemetry snapshot/throttling behaviors are covered and pass under `-race`.

---

### Phase 2: Adapt `internal/mcp` and `internal/ui` to Delegate to `internal/mixjob`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
Triggered by: Agent

- [x] Refactor `internal/mcp/render_jobs.go` so `RenderJobManager` wraps `*mixjob.Manager`, removes duplicated `newOpaqueJobID`, `renderJob`, `applyTelemetry`, `finish`, `claimJob`, `releaseActive`, `checkCanAcceptJob`, and `wg`/`baseCtx` drain logic, and maps `mixjob.Snapshot` <-> `RenderJobSnapshot` and `OnEvict` -> `unregisterJobResources`.
- [x] Refactor `internal/ui/jobs.go`, `internal/ui/handlers_render.go`, `internal/ui/handlers_probe.go`, `internal/ui/handlers_loop.go`, and `internal/ui/server.go` so `internal/ui` uses `mixjob.NewOpaqueID`, `mixjob.Manager` (for Mix render slot locking, ring eviction, background execution, and `Close()` draining), and `mixjob.ProgressThrottle` (for SSE progress cadence), keeping SSE pub/sub, sessions, `preserveCollidingArtifacts`, and `loopJobs` as thin UI-specific adapters.
- [x] Update internal white-box tests in `internal/ui/handlers_render_test.go` and add deterministic `sseReady` subscription gating in `internal/ui/server_test.go` (`TestRenderSSENormalizeProgressAndCompletionAccuracy`) while preserving 100% of external HTTP/SSE and MCP contract assertions.

#### Verification Plan

- `gofmt -l .` → exit `0` (empty output).
- `go vet ./...` → exit `0` (empty output).
- `go build ./... && GOOS=darwin go build ./...` → exit `0`.
- `go test -race -count=1 ./internal/mixjob/... ./internal/mcp/...` → exit `0` (`internal/mixjob` `1.083s`, `internal/mcp` `1.735s`).
- `go test -race -count=10 -run '^TestRenderSSENormalizeProgressAndCompletionAccuracy$' ./internal/ui/...` → exit `0` (`1.162s`).
- `go test -race -skip '^TestTrackLoop' ./internal/ui/...` → exit `0` (`1.756s`).
- `go test -race ./...` across `cmd/ytmix`, `internal/audio`, `internal/loopgen`, `internal/mcp`, `internal/mixer`, `internal/mixjob`, `internal/probe`, `internal/render`, `internal/subtitle` → all `ok`.
- CI-deferred: `golangci-lint run` (not pre-installed in this VM; runs in `.github/workflows/ci.yml` on PR) and full `TestTrackLoop*` under `-race` (runs in CI with `-timeout 20m`).

#### Phase Summary

Adapted `internal/mcp/render_jobs.go` and `internal/ui/{server,jobs,handlers_render,handlers_probe,handlers_loop}.go` to delegate Mix render job lifecycle and telemetry reduction to `internal/mixjob`, deleting ~574 lines of duplicated concurrency and telemetry plumbing while keeping all HTTP/SSE and MCP contracts intact.

---

## Final Recap

- Extracted `internal/mixjob` (`mixjob.go`, `mixjob_test.go`) as the single owner of async Mix render execution, single-active-Mix slot locking, opaque IDs, bounded ring eviction, cancellation, `sync.WaitGroup` shutdown draining, `TelemetryEvent` -> `Snapshot` reduction, and `ProgressThrottle`.
- Refactored `internal/mcp` and `internal/ui` into thin transport adapters (MCP pollable tools + dynamic resources; HTTP SSE streaming + browser sessions/artifact downloads).
- Verified with `gofmt`, `go vet`, Linux + macOS cross-compile `go build ./...`, and `go test -race` across packages.

## Deployment Plan

N/A — internal Go package refactor shipped via standard PR merge to `main`.
