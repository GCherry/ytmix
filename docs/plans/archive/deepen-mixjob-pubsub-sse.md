# Deepen `mixjob` Replayable Pub/Sub, Delete Shadow UI Job State & Unify SSE Framing

**Origin:** Dec 31, 2026 — [Issue #98](https://github.com/GCherry/ytmix/issues/98) (`enhancement`, `priority: later`), requested via `/coordinator`

Deepen `internal/mixjob` with a generic replayable `EventStream[T]`, `Job.Subscribe()`, and optional retained `WorkspaceDir` / colliding-output snapshotting (`os.OpenRoot`) so `internal/ui` deletes its shadow `renderJob` store and 4-callback synchronization dance (`Prepare`, `OnEvent`, `OnFinish`, `OnEvict`), and route both Mix render SSE (`handleRenderEvents`) and async `Seamless Loop` SSE (`handleLoopJobEvents`) through one shared multi-line-safe SSE writer and streamer.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file to `docs/plans/archive/` per the `real-work` skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read [AGENTS.md](../../../AGENTS.md) before building or testing.

**Branch:** `refactor/deepen-mixjob-pubsub-sse` off `origin/main` (`71941a1`).

**Domain docs:** [GLOSSARY.md](../../../GLOSSARY.md), [ADR 0002](../../adr/0002-embedded-http-ui-and-sse-telemetry.md).

**Related skills:** `coordinator`, `triage`, `real-work`, `codebase-design`, `tdd`, `code-review`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| _(none)_ | — | — | — | — |

### Resolved

- **Verified still needed & zero dependents (Dec 31, 2026 10:27:44 AM PST):** Confirmed on `origin/main@71941a1` that `internal/ui` still maintains a shadow `renderJob` map synced via `Prepare`/`OnEvent`/`OnFinish`/`OnEvict` and `handleLoopJobEvents` still writes raw `fmt.Fprintf` SSE frames without multi-line `data:` splitting, pre-canceled replay checks, or terminal-event exit. Zero GitHub native blockers/dependents, zero open PRs, and zero overlap with `#97`'s request intake/staging code (`handlers_loop.go:1-594`).

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Generic replayable event stream | Add `internal/mixjob/stream.go` exporting `EventStream[T any]` (`NewEventStream`, `Emit`, `EmitProgress`, `Finish`, `Subscribe`, `Close`, `SubscriberCount`) reused by both `mixjob.Job` and `ui.loopJob`. |
| Remove shadow `ui.renderJob` callbacks | Delete `StartSpec.{Prepare,OnEvent,OnFinish}` from `internal/mixjob` (keeping `ManagerConfig.OnEvict` for `internal/mcp`). Add optional `SessionID`, `WorkspaceDir`, `OutName`, `TimestampsName`, and `PreserveCollidingOutputs` on `mixjob.StartSpec` (`Snapshot`, `Job`, `Manager.ActiveSessionID()`). |
| Transport-neutral `internal/mixjob` | Keep `internal/mixjob` importing only Go stdlib, `internal/mixer`, and `internal/render` (zero `net/http` or URL strings). All HTTP/SSE formatting, same-origin checks, and download headers remain in `internal/ui`. |
| Shared multi-line-safe SSE framing | Extract `writeSSEEvent` (stripping `\r`/`\n` from event names and normalizing `\r\n`/`\r` to `\n` before splitting `data:` lines) and `streamSSEEvents[T]` in `internal/ui/handlers_render.go`, reused by both `handleRenderEvents` and `handleLoopJobEvents` with `requireSameOrigin(r)`. |
| UI `loopJob` retention | Retain `ui.jobStore.loopJobs` (`maxLoopJobs = 16`, non-exclusive async `Seamless Loop` jobs) backed directly by `*mixjob.EventStream[sseEvent]` so `loopJobs` share the exact replayable pub/sub implementation without polluting `mixjob.Manager`'s single-active-Mix slot lock. |
| ADR-0002 artifact isolation | Preserve colliding completed jobs' `OutPath`/`TimestampsPath` via `os.OpenRoot`-confined independent copies (`mix.mp4`/`timestamps.txt`, never hardlinks) inside each job's `WorkspaceDir`, keeping single-active-Mix `409 Conflict`, 5-job retention, and graceful `WaitGroup` drain. |

## Grill

**Recorded:** Dec 31, 2026 10:27:44 AM PST

### Design tree

```text
Issue #98 (Deepen mixjob Replayable Pub/Sub & Unify SSE Framing)
├── Replayable Pub/Sub (`internal/mixjob/stream.go`)
│   ├── Single-close subscriber channel ownership (G1)
│   ├── Non-blocking fan-out with guaranteed terminal delivery (G2)
│   └── Latest-progress snapshot overwrite (never inflates history)
├── Lifecycle & Workspace Ownership (`internal/mixjob/mixjob.go`)
│   ├── Strict acyclic lock hierarchy: Manager.mu / Job.mu -> EventStream.mu (G3)
│   ├── PreserveCollidingOutputs via os.OpenRoot before ring commit/eviction (G6)
│   └── ActiveSessionID() tracking + idempotent Job.cleanup() on eviction/Close()
├── UI Shadow-State Deletion (`internal/ui/{jobs,server,handlers_render,handlers_loop}.go`)
│   ├── Delete renderJob, registerRenderJob, evictRenderJob, preserveCollidingArtifacts, Prepare/OnEvent/OnFinish
│   ├── Format EventComplete from live job.Snapshot() post-collision paths (G5)
│   └── Migrate loopJob onto *mixjob.EventStream[sseEvent]
└── Shared SSE Writer & Streamer (`internal/ui/handlers_render.go`)
    ├── Normalize \r\n and bare \r + strip CR/LF from event name (G4)
    ├── requireSameOrigin(r) on both /api/render/{id}/events and /api/loop-jobs/{id}/events
    └── Pre-canceled context check, write-error exit, and terminal complete/error exit
```

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Guarantee single-close safety on subscriber channels in `mixjob.EventStream[T]` by deleting `sub` from `s.subs` before `close(sub)` under `s.mu` and making `unsubscribe()` check `if _, ok := s.subs[sub]; ok` inside `sync.Once`, preventing double-close panics when `Finish()`/`Close()` races with `defer unsubscribe()`. | Decisions / Phase 1 |
| G2 | Critical | Prevent slow-subscriber backpressure from dropping terminal `complete`/`error` events in `EventStream.Finish`: if a subscriber's 32-slot channel is full of unread incremental frames, evict one oldest buffered item (`select { case <-ch: default: }`) before sending the terminal event and closing the channel. | Phase 1 |
| G3 | Critical | Enforce strict acyclic lock hierarchy (`Manager.mu` never nests `Job.mu` or `EventStream.mu` and never holds `Manager.mu` during `os.OpenRoot` file copies, `os.RemoveAll`, or `OnEvict`; `Job.mu` -> `EventStream.mu` is strictly one-way; `EventStream.mu` is a pure leaf lock). | Phase 1 |
| G4 | Critical | Normalize `\r\n` and bare `\r` (Windows CRLF and FFmpeg carriage-return lines) as well as `\n` in `writeSSEEvent` (and strip `\r`/`\n` from `ev.name`) per WHATWG SSE §9.2.6 so multi-line payloads on Linux, macOS, and Windows always emit valid `data: <line>\n` frames. | Phase 2 |
| G5 | Critical | On `EventComplete` SSE formatting in `internal/ui`, read `TimestampsPath`, `WorkspaceDir`, `OutName`, and `TimestampsName` from `job.Snapshot()` (live post-collision-snapshot paths) rather than the pre-collision `ev.Snapshot`, so late SSE subscribers reconnecting after a consecutive colliding local render still receive Job 1's preserved `timestampsText`. | Phase 2 |
| G6 | Low-risk | Keep `internal/mixjob` transport-neutral (stdlib + `internal/mixer` + `internal/render` only; zero `net/http` or URL strings) while letting `mixjob.Manager` own optional `WorkspaceDir`, `PreserveCollidingOutputs`, `SessionID` (`ActiveSessionID()`), `OutName`, and `TimestampsName`, eliminating all 4 UI sync callbacks (`Prepare`/`OnEvent`/`OnFinish`/`OnEvict`) and manual rollback boilerplate. | Decisions / Phase 1 / Phase 2 |

### Remaining (Other → Open Questions)

_(none)_

## Wave 0: Toolchain Setup, Branch Creation, Plan Authoring & Issue Claim <!-- serial -->

**Triggered by:** User (`/coordinator`) — Dec 31, 2026 10:27:44 AM PST

### Phase 0: Install Tools, Create Branch, Write Plan, Triage & Claim `#98`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent (Planner) — Dec 31, 2026 10:27:44 AM PST

- [x] Install `ffmpeg`/`ffprobe` and `golangci-lint` `v2.15.0` (built with `go1.27.4`) matching `.github/workflows/ci.yml`.
- [x] Create branch `refactor/deepen-mixjob-pubsub-sse` off `origin/main` (`71941a1`).
- [x] Author `docs/plans/deepen-mixjob-pubsub-sse.md` with same-turn `## Grill` (`G1`–`G6`) and update `docs/plans/README.md`.
- [x] Triage and claim `#98` (`@me`, `ready-for-agent`, `work-started`, remove `needs-triage`, post AI-disclaimed Agent Brief & Kickoff comment).

#### Verification Plan

- `ffmpeg -version`, `ffprobe -version`, and `"$(go env GOPATH)/bin/golangci-lint" --version` (`2.15.0`, `go1.27.4`) succeed.
- `git branch --show-current` outputs `refactor/deepen-mixjob-pubsub-sse`.
- `gh issue view 98 -R GCherry/ytmix --json assignees,labels,comments` shows `@GCherry`, `ready-for-agent`, `work-started`, and the kickoff brief.

#### Phase Summary

Installed `ffmpeg`/`ffprobe` (`6.1.1-3ubuntu5`) and `golangci-lint` `v2.15.0` (built with `go1.27.4`), created branch `refactor/deepen-mixjob-pubsub-sse` off `origin/main` (`71941a1f5311063c00e9192f24a918ae68225c5a`), authored `docs/plans/deepen-mixjob-pubsub-sse.md` with `## Grill` (`G1`–`G6`) and registered it in `docs/plans/README.md`, and triaged/claimed `#98` (`@GCherry`, `ready-for-agent`, `work-started`, kickoff comment `issuecomment-8262260408`).

## Wave 1: Implementation & Verification <!-- serial -->

**Triggered by:** Agent (Engineering) — Dec 31, 2026 10:27:44 AM PST

### Phase 1: Deepen `internal/mixjob` with Replayable `EventStream[T]`, `Job.Subscribe()`, and Workspace/Output Snapshotting

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent (Engineering) — Dec 31, 2026 10:27:44 AM PST

- [x] Create `internal/mixjob/stream.go` implementing generic `EventStream[T]` with replay history, latest-progress overwrite, non-blocking fan-out, guaranteed terminal delivery under backpressure (`G2`), and single-close safe `unsubscribe` / `Close` (`G1`).
- [x] Deepen `internal/mixjob/mixjob.go` with `EventKind`, `Event`, `Job.Subscribe`, `Job.SubscriberCount`, `Job.cleanup`, `Manager.ActiveSessionID`, `SessionID`/`WorkspaceDir`/`OutName`/`TimestampsName`/`PreserveCollidingOutputs` on `StartSpec` (with `os.OpenRoot`-confined colliding output snapshotting outside `Manager.mu` per `G3`), and remove `StartSpec.{Prepare,OnEvent,OnFinish}`.
- [x] Update `internal/mixjob/mixjob_test.go` (`TestTelemetrySnapshotReductionAndThrottle`, `TestManagerPreserveCollidingOutputsAndFailureRollback`) and add `TestJobSubscribeReplayBackpressureAndUnsubscribeRace`.

#### Verification Plan

- `go test -race -count=1 -v ./internal/mixjob` exits `0`.
- `go list -f '{{.ImportPath}}: {{.Imports}}' ./internal/mixjob` shows zero `net/http`, `internal/ui`, or `internal/mcp` imports.

#### Phase Summary

Added generic replayable `EventStream[T]` in `internal/mixjob/stream.go` (32-slot buffered channels, single-close deletion before `close(ch)` under `s.mu` + `sync.Once`, terminal-event eviction of one stale frame under backpressure, latest-progress overwrite cleared on `Finish`). Deepened `internal/mixjob/mixjob.go` with `EventKind`, `Event`, `Job.Subscribe`, `Job.SubscriberCount`, idempotent `Job.cleanup`, `Manager.ActiveSessionID`, `os.OpenRoot`-confined `preserveCollidingOutputs` outside `Manager.mu`, `job.finish` strictly before `m.releaseActive` before `close(job.done)`, and removed `StartSpec.{Prepare,OnEvent,OnFinish}`. Updated `internal/mixjob/mixjob_test.go` (TDD Red confirmed before implementation) and verified `go test -race -count=1 -v ./internal/mixjob` (`ok 1.058s`, all 9 tests pass).

### Phase 2: Delete Shadow `ui.renderJob` Mirroring & Unify Multi-Line-Safe SSE Streaming in `internal/ui`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent (Engineering) — Dec 31, 2026 10:27:44 AM PST

- [x] Refactor `internal/ui/jobs.go` to remove `renderJob`, `jobStatus`, `jobStore.jobs`, `jobStore.activeSessionID`, and sync/snapshot helpers; add `loopJob` backed by `*mixjob.EventStream[sseEvent]` and wire `activeSessionFn`.
- [x] Refactor `internal/ui/server.go` to remove `OnEvict: store.evictRenderJob` and assign `store.activeSessionFn = s.renderJobs.ActiveSessionID`.
- [x] Refactor `internal/ui/handlers_render.go` to call `s.renderJobs.Start` directly without callbacks/rollback, delete `emitRenderTelemetrySSE`/`finishRenderJobSSE`, add `marshalSSEEvent` + `formatRenderSSEEvent` (reading live `job.Snapshot()` paths on `EventComplete` per `G5`), harden `writeSSEEvent` (`G4`), extract shared `streamSSEEvents[T]`, enforce `requireSameOrigin(r)` on `handleRenderEvents`, and migrate `serveJobArtifact`/`openJobArtifact` onto `s.renderJobs.Snapshot`.
- [x] Refactor `internal/ui/handlers_loop.go` to back `launchAsyncLoopJob` with `newLoopJob` + `EventStream[sseEvent]` and route `handleLoopJobEvents` through `streamSSEEvents`.
- [x] Update `internal/ui/server_test.go` and `internal/ui/handlers_render_test.go`; add `TestWriteSSEEventMultiLineFraming`, `TestHandleLoopJobEventsMultiLineErrorAndLifecycle`, cross-origin `403` SSE assertions, and late-reconnect `timestampsText` verification in `TestConsecutiveLocalRendersPreservePriorJobArtifacts`.
- [x] Run full Stage 4 verification (`gofmt`, `go vet`, `golangci-lint run`, cross-platform `go build`, JS ESM syntax check, `go test -race -count=1` across every package + `TestE2EPipeline`, import boundary check, `guard.py --check-probes`, `guard.py --role engineering`).

#### Verification Plan

- All Stage 4 commands exit `0` with `golangci-lint run` reporting `0 issues.`.
- `git status` is clean after committing on `refactor/deepen-mixjob-pubsub-sse`.

#### Phase Summary

Deleted shadow `renderJob` / `jobStatus` / `jobStore.jobs` / `registerRenderJob` / `evictRenderJob` / `preserveCollidingArtifacts` / `sameCleanPath` / `snapshotArtifactToDir` / `emitRenderTelemetrySSE` / `finishRenderJobSSE` across `internal/ui/{jobs,server,handlers_render,handlers_loop}.go`. Added minimal `loopJob` backed by `*mixjob.EventStream[sseEvent]`, unified Mix render SSE and async `Seamless Loop` SSE behind `streamSSEEvents[T]` + CR/LF-safe `writeSSEEvent` (with `requireSameOrigin(r)` on both endpoints and live `job.Snapshot()` path reads on `EventComplete`), and removed 2 dead assignments (`outPath`, `tsPath`) flagged by `ineffassign` plus ran `gofmt -w` on `internal/ui/handlers_loop_test.go`. Full `internal/ui` `-race` suite and all repository/E2E tests passed.

## Verification Evidence

All checks run in `/home/antigravity/GCherry/ytmix` on `refactor/deepen-mixjob-pubsub-sse` (`go1.27.4`, `ffmpeg`/`ffprobe` `6.1.1-3ubuntu5`, `golangci-lint` `v2.15.0` built with `go1.27.4`, 4 vCPUs):

- `gofmt -l .` — **Passed** (exit `0`, empty output after `gofmt -w internal/ui/handlers_loop_test.go`).
- `go vet ./...` — **Passed** (exit `0`, empty output).
- `golangci-lint run` — **Passed** (exit `0`, `0 issues.` after removing 2 dead assignments in `internal/ui/handlers_render.go`).
- `go build ./... && GOOS=darwin go build ./... && GOOS=windows go build ./...` — **Passed** (exit `0`).
- `for f in internal/ui/assets/*.js; do node --input-type=module --check < "$f" || exit 1; done` — **Passed** (exit `0`, `JS_OK`).
- `go list -f '{{.ImportPath}}: {{.Imports}}' ./internal/...` — **Passed** (exit `0`; `internal/mixjob` imports `[context crypto/rand encoding/hex errors fmt github.com/GCherry/ytmix/internal/mixer github.com/GCherry/ytmix/internal/render io os path/filepath strings sync time]`, zero `net/http`/`internal/ui`/`internal/mcp`; acyclic boundaries preserved).
- `python3 /home/antigravity/GCherry/chill-hq/bin/guard.py --check-probes --root /home/antigravity/GCherry/ytmix --base origin/main` — **Passed** (exit `0`, `[PASS] Zero [DEBUG-...] probes detected.`).
- `python3 /home/antigravity/GCherry/chill-hq/bin/guard.py --role engineering --root /home/antigravity/GCherry/ytmix --base origin/main` — **Passed** (exit `0`, `[PASS] Role 'engineering' write-scope check passed.`).
- `go test -race -count=1` coverage across all packages and E2E suites (exit `0` on every package; note: initial combined `-skip '^TestE2EPipeline$'` run timed out at `600s` due to CPU contention with concurrent `TestE2EPipeline`, so remaining packages were re-run cleanly sequentially):
  - `cmd/ytmix`: `ok` (`1.080s`)
  - `internal/audio`: `ok` (`1.067s`)
  - `internal/loopgen`: `ok` (`1.075s`)
  - `internal/mcp`: `ok` (`103.515s`)
  - `internal/mixjob` (`-v`): `ok` (`1.058s`, all 9 tests incl. `TestManagerPreserveCollidingOutputsAndFailureRollback` and `TestJobSubscribeReplayBackpressureAndUnsubscribeRace`)
  - `internal/ui`: `ok` (`17.073s`, re-run after `ineffassign` cleanup)
  - `internal/probe`: `ok` (`1.110s`)
  - `internal/render`: `ok` (`37.184s`)
  - `internal/sound`: `ok` (`1.218s`)
  - `internal/subtitle`: `ok` (`1.036s`)
  - `internal/mixer` (`-skip '^(TestE2E|TestGenerateLoop.*RealFFmpeg)'`): `ok` (`52.969s`)
  - `internal/mixer` (`-run '^TestGenerateLoop.*RealFFmpeg'`): `ok` (`394.748s`)
  - `internal/mixer` (`-v -run '^(TestE2ESegmentedPerTrackMedia|TestE2ESegmentedAnimatedLoopAndBeatReactive)$'`): `ok` (`125.141s`; `TestA` `14.83s`, `TestB` `3.96s`, animated loop + beat-reactive `105.24s`)
  - `internal/mixer` (`-v -run 'TestE2EPipeline'`): `ok` (`250.069s`; all 7 subtests: Path A `5.45s`, Path B `7.72s`, Path C `5.56s`, Path D bars `21.89s`, Path D black `2.18s`, Path D ember `102.47s`, Path D waves 1440p `100.44s`)
- **Post-Review (`L2` Round 1) fixes re-verified** (fixed TOCTOU `st.activeSessionFn()` read inside `jobStore.mu` in `internal/ui/jobs.go`, concurrent `Close()` `ErrClosed` return in `internal/mixjob/mixjob.go`, generalized `"start render job: %v"` error in `handleRender`, shared `sanitizeSSEEventName` in `handlers_render.go`, and added `TestAddSessionProtectsActiveRenderSessionFromEviction`, `TestServeJobArtifactRejectsCancelledJobWithConflict`, and live multi-line terminal error subtest in `handlers_loop_test.go`):
  - `test -z "$(gofmt -l .)"` — **Passed** (exit `0`, `GOFMT_OK`).
  - `go vet ./...` — **Passed** (exit `0`).
  - `golangci-lint run` — **Passed** (exit `0`, `0 issues.`).
  - `go test -race -count=1 ./internal/mixjob ./internal/ui` — **Passed** (exit `0`; `internal/mixjob` `1.082s`, `internal/ui` `12.203s`).
  - `python3 /home/antigravity/GCherry/chill-hq/bin/guard.py --check-probes --root /home/antigravity/GCherry/ytmix --base origin/main` — **Passed** (exit `0`).

## Final Recap

- Added generic replayable `EventStream[T]` in `internal/mixjob/stream.go` (32-slot buffered channels, single-close deletion before `close(ch)` under `s.mu` + `sync.Once`, guaranteed terminal delivery via stale-item eviction under backpressure, latest-progress overwrite cleared on `Finish`).
- Deepened `internal/mixjob/mixjob.go` with `EventKind`, `Event`, `Job.Subscribe()`, `Job.SubscriberCount()`, idempotent `Job.cleanup()`, `Manager.ActiveSessionID()`, optional `SessionID`/`WorkspaceDir`/`OutName`/`TimestampsName`/`PreserveCollidingOutputs` (`os.OpenRoot`-confined independent copies outside `Manager.mu`), `job.finish` strictly before `m.releaseActive`, and removed `StartSpec.{Prepare,OnEvent,OnFinish}`.
- Deleted shadow `ui.renderJob` mirroring and 4-callback synchronization boilerplate across `internal/ui/{jobs,server,handlers_render,handlers_loop}.go`; migrated `ui.loopJob` onto `*mixjob.EventStream[sseEvent]`, consulted `activeSessionFn` inside `jobStore.mu` in `addSession` (Round 1 fix, acyclic order `jobStore.mu -> Manager.mu`), returned `ErrClosed` if `Close()` raced during `preserveCollidingOutputs`, generalized the `handleRender` error message to `"start render job: %v"`, and removed dead `outPath`/`tsPath` assignments.
- Unified Mix render SSE (`handleRenderEvents`) and async `Seamless Loop` SSE (`handleLoopJobEvents`) behind `streamSSEEvents[T]` and CR/LF-safe `writeSSEEvent` (normalizing `\r\n`/`\r` and stripping CR/LF from event names), enforced `requireSameOrigin(r)` on both endpoints, and read live post-collision `job.Snapshot()` paths on `EventComplete` so late subscribers retain preserved `timestampsText`.
- Expanded tests in `internal/mixjob/mixjob_test.go`, `internal/ui/server_test.go`, `internal/ui/handlers_render_test.go`, and `internal/ui/handlers_loop_test.go` covering replay/backpressure/unsubscribe races, colliding-output snapshotting and rollback, CR/LF multi-line SSE framing, terminal stream exit, cross-origin `403`, and late-reconnect `timestampsText`. Zero new Go/JS dependencies and zero wire-contract regressions.

## Deployment Plan

Two-way door internal Go refactor and SSE framing bugfix with zero database migrations, CLI changes, or new runtime dependencies. Ship via squash-merged PR closing `#98` after independent `Reviewer` (`L2`), `Acceptance Check` (`T4`), and full GitHub Actions CI (`ubuntu-latest`, `windows-latest`, `actionlint`, `golangci-lint`, `FFmpeg E2E Pipeline`, CodeQL) pass. Archive this plan to `docs/plans/archive/deepen-mixjob-pubsub-sse.md` prior to opening the PR. Rollback is a single `git revert` of the squash commit.
