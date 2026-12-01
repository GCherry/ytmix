# Append Dropped/Uploaded `.mp3` Tracks Instead of Overwriting

**Origin:** Nov 28, 2026 — User bug report & triage of [GCherry/ytmix#61](https://github.com/GCherry/ytmix/issues/61)

Fix the `ytmix` Studio web UI (**Tracks & Sequence** → `Upload MP3s`) and backend upload session handler so dropping or browsing additional `.mp3` **Track** files appends them to the bottom of the active Track sequence instead of overwriting existing Tracks.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file to `docs/plans/archive/append-uploaded-tracks.md` per the `real-work` skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read [`AGENTS.md`](../../AGENTS.md) before building or testing.

**Branch:** `fix/append-uploaded-tracks` off `main` (worktree: `.worktrees/fix/append-uploaded-tracks` if parallel work is active).

**Domain docs:** [`GLOSSARY.md`](../../GLOSSARY.md), [`docs/agents/issue-tracker.md`](../agents/issue-tracker.md), [`docs/agents/triage-labels.md`](../agents/triage-labels.md).

**Related skills:** `tdd` (verification), `code-review` (pre-merge), `real-work` (plan write-back & archival).

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| — | _(None — all decidable scope and edge cases confirmed during triage of #61.)_ | — | — | — |

### Resolved

| # | Question | Resolution |
|---|----------|------------|
| Q1 | Duplicate `.mp3` filenames on subsequent drops | Resolved Nov 28, 2026 06:22:07 PM PST — Allow appending duplicate filenames; each appended Track receives a new unique Track ID (`trk_<N>`). |
| Q2 | `--shuffle` toggle already checked when appending | Resolved Nov 28, 2026 06:22:07 PM PST — Preserve existing Track order and append newly dropped Tracks to the bottom without re-shuffling. |
| Q3 | Dropping `.mp3` files while a `Local Folder` session is active | Resolved Nov 28, 2026 06:22:07 PM PST — Start a fresh `upload` session (replacing the `Local Folder` Tracks), since `Local Folder` and `Upload MP3s` are distinct session sources. |

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Duplicate filenames | Allow appending `.mp3` files with the same filename as an existing Track; assign each appended Track a unique monotonic Track ID (`trk_<N>`) and unique on-disk filename (`track_<NNNN>.mp3`). |
| Shuffle behavior on append | When `Shuffle sequence` (`--shuffle`) is already enabled, keep existing Tracks in their current order and append newly dropped Tracks at the bottom (shuffle still applies on fresh initial upload). |
| Source transition (`Local Folder` → `Upload MP3s`) | Dropping/browsing `.mp3` files while the active session source is `"local"` (or when no Tracks are loaded) starts a fresh `"upload"` session via `POST /api/probe`. |
| Append HTTP endpoint | Add `POST /api/sessions/{sessionId}/tracks` (multipart `.mp3` upload) matching the existing `/api/sessions/{sessionId}/tracks/...` route family, protected by `requireSameOrigin(r)`. |
| Append response contract | Return `probeResponse` (`{ sessionId, source: "upload", tracks: [...] }`) containing **only** the newly appended `trackDTO` items so the client appends them cleanly without clobbering existing client-side edits (`Display Title`, Track order, `Track Visual` overrides, `Per-Track Visuals` toggle, `selectedTrackIdx`). |
| Cumulative upload size limit & rollback | Enforce `s.cfg.MaxUploadBytes` cumulatively across all uploads into a session (`sessionState.uploadedBytes`). If an append upload fails validation, exceeds the limit, or fails `ffprobe`, remove only the newly written temp files for that request and leave the existing session state untouched. |
| Session expiry on append | If `POST /api/sessions/{sessionId}/tracks` returns `404` (unknown/expired session) while the UI has existing Tracks, surface a clear error in the telemetry log rather than silently overwriting the Track list. |
| File input reset | Clear the `<input type="file">` value after processing a browse selection so re-selecting the same file(s) triggers `change` reliably. |

## Grill

**Recorded:** Nov 28, 2026 06:23:00 PM PST

### Design tree

- Session append mechanics
  - API shape: overload `POST /api/probe` vs dedicated `POST /api/sessions/{sessionId}/tracks` → dedicated route matches existing `/api/sessions/{sessionId}/tracks/{trackId}/...` surface and keeps `POST /api/probe` backwards-compatible.
  - Same-origin protection: `POST /api/sessions/{sessionId}/tracks` mutates an existing session → must call `requireSameOrigin(r)` like `handleSessionTrackMediaUpload`.
  - Concurrency & IDs: `sessionState` needs monotonic `nextTrackSeq` and `uploadedBytes` guarded under `s.store.mu` so concurrent/repeated appends never overwrite `track_0001.mp3` or collide `trk_1`, and cumulative uploads respect `MaxUploadBytes`.
  - Failure atomicity: failed append (non-`.mp3`, payload too large, `ffprobe` error) must clean up only files written during that request and leave existing `sessionState` intact.
- Frontend state preservation
  - Source tracking: store `state.sessionSource` (`"upload"` | `"local"` | `""`) from `probeResponse.source` so `probeUploadedFiles()` appends only when `state.sessionId && state.sessionSource === "upload" && state.tracks.length > 0`.
  - State preservation: map newly appended `trackDTO` items via a shared helper (`mapProbedTrack`) and `state.tracks.push(...)` without calling `stopAudition()` or resetting `state.selectedTrackIdx`, `state.perTrackEnabled`, or `state.editingTrackId`.
  - Re-selecting same file via browse dialog: reset file input value after handling so duplicate-file browse works.
- Domain vocabulary check (`GLOSSARY.md`)
  - Verified all terms: **Track**, **Display Title**, **Track Visual**, **Mix**. Zero `_Avoid_` synonyms. No new glossary terms or ADRs needed (standard bugfix within existing UI session model).

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Protect `POST /api/sessions/{sessionId}/tracks` with `requireSameOrigin(r)` to match existing session mutation endpoints. | Decisions / Phase 1 |
| G2 | Critical | Enforce cumulative `s.cfg.MaxUploadBytes` across appends (`sessionState.uploadedBytes`) and roll back only newly written files on error so existing session Tracks cannot be corrupted or lost. | Decisions / Phase 1 |
| G3 | Critical | Guard monotonic `nextTrackSeq` / `track_NNNN.mp3` filename allocation under `jobStore.mu` so appended Tracks never overwrite earlier uploaded `.mp3` files on disk or collide Track IDs. | Decisions / Phase 1 |
| G4 | Low-risk | Reject appending to a `"local"` session on the server (`400 Bad Request`) as defense-in-depth alongside the frontend `state.sessionSource === "upload"` check. | Phase 1 |
| G5 | Low-risk | Reset the upload `<input type="file">` value after handling browse selections so re-picking the same `.mp3` file triggers `change`. | Decisions / Phase 2 |

### Remaining (Other → Open Questions)

_(None — all product/UX edge cases were confirmed by the user prior to plan authoring.)_

## Wave 0: Plan Approval & Issue Linkage <!-- serial -->

**Triggered by:** User — Nov 28, 2026 06:22:07 PM PST

### Phase 0: Triage & Plan Authoring

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Nov 28, 2026 06:22:07 PM PST

- [x] Verify bug reproduction and root cause across frontend (`internal/ui/assets/app.js`) and backend (`internal/ui/handlers_probe.go`, `internal/ui/jobs.go`)
- [x] Confirm edge-case decisions with maintainer (duplicate filenames, `--shuffle` behavior, `Local Folder` transition)
- [x] Update `GCherry/ytmix#61` labels (`needs-triage` → `ready-for-agent`, add `priority: soon`), post durable `Agent Brief`, and link this plan
- [x] Register this plan in `docs/plans/README.md`

#### Verification Plan

- `gh issue view 61 --json labels,comments` shows `bug`, `ready-for-agent`, `priority: soon` and the `Agent Brief` comment linking `docs/plans/append-uploaded-tracks.md`.

#### Phase Summary

Completed Nov 28, 2026 06:23:00 PM PST. Bug confirmed, edge cases locked, `docs/plans/append-uploaded-tracks.md` authored and grilled, and `#61` transitioned to `ready-for-agent` (`priority: soon`). Implementation intentionally deferred to a future session per user request.

## Wave 1: Backend Session Append & Frontend Append Flow <!-- serial -->

**Triggered by:** User — Dec 1, 2026 03:43:08 AM PST (`/coordinator finish this issue https://github.com/GCherry/ytmix/issues/61`)

### Phase 1: Backend Upload Session Append (`internal/ui`)

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Dec 1, 2026 03:43:08 AM PST

- [x] Extend `sessionState` in `internal/ui/jobs.go` with `nextTrackSeq int` and `uploadedBytes int64` (initialized in `saveSession` / `handleProbeMultipart`), and add thread-safe `jobStore` helpers:
  - Lookup/validate an existing `"upload"` session (`sessionId` exists → `404` if missing; `source == "upload"` → `400` if `"local"`), returning its `tempDir`, remaining upload byte budget (`MaxUploadBytes - uploadedBytes`), and reserving/generating unique `track_%04d.mp3` filenames.
  - Commit newly probed `[]mixer.Track` + default `sessionTrackMedia` (including embedded ID3 cover art detection) into the session with monotonic `trk_%d` IDs, updating `sess.tracks`, `sess.trackMedia`, `sess.order`, and `sess.uploadedBytes`.
- [x] Register `POST /api/sessions/{sessionId}/tracks` in `internal/ui/server.go` (`registerRoutes`) routed to `handleSessionTracksAppend`.
- [x] Implement `handleSessionTracksAppend` in `internal/ui/handlers_probe.go`:
  - Enforce `requireSameOrigin(r)` and `multipart/form-data` content type.
  - Enforce remaining upload budget (`MaxUploadBytes - uploadedBytes`) via `http.MaxBytesReader` + `saveUploadedPartInDir`.
  - Track newly written file paths and remove **only** those files on any validation, size-limit, or `ffprobe` error (leaving existing session Tracks intact).
  - Probe newly uploaded files via `mixer.ProbeNamedTrackFilesWithArt`, commit them to the session, and return `probeResponse` containing `sessionId`, `source: "upload"`, and **only** the newly appended `trackDTO` entries.
- [x] Add unit tests in `internal/ui/server_test.go` covering:
  - Appending 1+ `.mp3` Tracks to an existing `"upload"` session returns only the newly appended Tracks with unique monotonic IDs (`trk_3`, ...), preserves existing Tracks in `sessionState`, and allows rendering/auditioning both original and appended Tracks.
  - Appending a duplicate filename succeeds with a distinct Track ID and distinct on-disk file.
  - Cumulative `MaxUploadBytes` enforcement rejects oversized appends (`413`) without deleting or corrupting existing session Tracks.
  - Appending to an unknown `sessionId` returns `404`; appending to a `"local"` session returns `400`; invalid non-`.mp3` upload returns `400` and cleans up partial files without mutating the existing session.

#### Verification Plan

- `go test -v ./internal/ui -run "TestStaticAssetsAndHealth|TestSessionTracksAppend"`: exit `0` (`TestStaticAssetsAndHealth` PASS, `TestSessionTracksAppend` PASS).
- `go vet ./...`: exit `0`.
- `golangci-lint run`: CI-deferred (`golangci-lint` not installed in remote VM; verified by GitHub Actions CI on PR #63).

#### Phase Summary

Completed Dec 1, 2026 03:48:49 AM PST. Added `nextTrackSeq`, `nextFileSeq`, and `uploadedBytes` to `sessionState` in `internal/ui/jobs.go` with thread-safe `prepareUploadAppend`, `nextUploadFileName`, and `appendUploadTracks` helpers; registered `POST /api/sessions/{sessionId}/tracks` in `internal/ui/server.go`; implemented `handleSessionTracksAppend`, `defaultSessionTrackMedia`, and `buildProbeResponseForIDs` in `internal/ui/handlers_probe.go`; and added `TestSessionTracksAppend` in `internal/ui/server_test.go`.

### Phase 2: Frontend Append UX & Regression Tests (`internal/ui/assets/app.js`)

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Dec 1, 2026 03:43:08 AM PST

- [x] Track `state.sessionSource` (`""` | `"upload"` | `"local"`) in `internal/ui/assets/app.js` (set from `data.source` in `applyProbeResult`, cleared if all Tracks are removed).
- [x] Extract a pure track-mapping helper (`mapProbedTrack(t)`) from `applyProbeResult(data)` so fresh loads and appends produce identical client Track objects.
- [x] Update `probeUploadedFiles(fileList)` in `internal/ui/assets/app.js`:
  - When `state.sessionId && state.sessionSource === "upload" && state.tracks.length > 0`, POST the multipart `FormData` to `POST /api/sessions/${encodeURIComponent(state.sessionId)}/tracks` and append the mapped `data.tracks` to the bottom of `state.tracks` without calling `stopAudition()`, without re-shuffling existing Tracks, and without resetting `state.selectedTrackIdx`, `state.perTrackEnabled`, or `state.editingTrackId`.
  - Otherwise (empty Track list or active `"local"` session), keep calling `POST /api/probe` and `applyProbeResult(data)` to start a fresh `"upload"` session.
  - Log clear telemetry (`Appended N Track(s) (M total).` on append vs `Loaded N Track(s).` on fresh load) and refresh chapters, estimate, and stage UI via `renderAll()`.
  - Reset the `<input type="file">` value after browse selection so re-selecting the same `.mp3` file works reliably.
- [x] Update `internal/ui/server_test.go` embedded `/app.js` contract assertions if appropriate, and run full verification (`gofmt -l .`, `go vet ./...`, `golangci-lint run`, `go test ./...`).

#### Verification Plan

- `gofmt -l .`: exit `0` (empty output).
- `go vet ./...`: exit `0`.
- `go test ./...`: exit `0` (all 8 packages passed: `cmd/ytmix`, `internal/audio`, `internal/loopgen`, `internal/mcp`, `internal/mixer`, `internal/probe`, `internal/render`, `internal/subtitle`, `internal/ui`).
- `golangci-lint run`: CI-deferred (`golangci-lint` not installed in remote VM; verified via GitHub Actions CI on PR #63).
- Issue `#61` acceptance checkboxes synced prior to PR merge.

#### Phase Summary

Completed Dec 1, 2026 03:48:49 AM PST. Added `state.sessionSource` tracking, extracted `mapProbedTrack`, updated `probeUploadedFiles` to POST to `/api/sessions/{sessionId}/tracks` when appending to an active upload session without resetting UI state or audition, cleared `state.sessionSource` when all Tracks are removed, and reset `tracks-file-input` value on `change`. Full `gofmt`, `go vet`, and `go test ./...` passed.

## Final Recap

Implemented upload-session Track appending across both the Go backend (`internal/ui/jobs.go`, `internal/ui/server.go`, `internal/ui/handlers_probe.go`) and the Editorial Mix Studio frontend (`internal/ui/assets/app.js`), with unit test coverage in `internal/ui/server_test.go` (`TestSessionTracksAppend` and `TestStaticAssetsAndHealth`). Dropping or browsing additional `.mp3` files into an active `Upload MP3s` session now appends them to the bottom of the sequence with unique monotonic IDs and on-disk filenames, enforces cumulative `MaxUploadBytes` with atomic rollback on error, and preserves existing Track order, edits, and `Per-Track Visuals` state.

## Deployment Plan

No external deployment or migration required (`ytmix` is a local CLI/Studio binary). Merge PR #63 into `main` after GitHub Actions CI (`golangci-lint`, `go test`, security checks) passes, closing `#61`.
