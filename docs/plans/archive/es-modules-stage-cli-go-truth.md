# Split Monolithic `app.js` into Native ES Modules and Move Stage Geometry & CLI Truth to Go

**Origin:** Dec 30, 2026 — [Issue #99](https://github.com/GCherry/ytmix/issues/99) (`enhancement`, `priority: soon`), requested via Coordinator

Unify 2D box parsing, anchoring, clamping, and even-pixel alignment inside `internal/render`, move canonical CLI synthesis, `TrackMediaManifest` detection, and resolved Stage preview geometry to Go (`internal/mixer` and `internal/ui`'s `POST /api/estimate`), and partition the 5,622-line `internal/ui/assets/app.js` closure into 7 cohesive, acyclic native ES modules served from `embed.FS` with zero bundler or external dependencies.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read its `AGENTS.md` before building or testing.

**Branch:** `refactor/es-modules-stage-cli-go-truth` off `origin/main` (`47cbeee`).

**Domain docs:** `GLOSSARY.md`, `docs/adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md`, `docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`, `docs/adr/0003-path-d-ffmpeg-auto-visualizer.md`, `docs/adr/0004-per-track-media-segment-concat.md`.

**Related skills:** `coordinator`, `triage`, `real-work`, `architect`, `codebase-design`, `tdd`, `code-review`, `modern-web-guidance`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| _(none)_ | — | — | — | — |

### Resolved

- All 4 Done-When criteria and scope boundaries are locked in `#99`. Prerequisites `#94` (`PR #104`) and `#95` (`PR #106`) are merged on `origin/main@47cbeee`. Maintainer explicitly authorized triaging, building, and merging `#99` once CI passes.

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Unified 2D box layout in `internal/render` | Extract `internal/render/box_layout.go` (`evenPos`, `parsePixelOrPercentToken`, `parseCustomBoxSize`, `parseCustomBoxCoords`, `placeBoxOnCanvas`) shared by `Art Card` (`artcard.go`) and `Auto Visualizer` (`visualizer.go`), keeping all exported signatures and flag-specific error messages unchanged and preserving `internal/render` as a zero-internal-import leaf package. |
| Canonical Go CLI synthesis & Stage preview | Add `internal/mixer/cli.go` (`NormalizeOutputFilename`, `NeedsTrackMediaManifest`, `CLISynthesisOptions`, `BuildCLIArgs`, `FormatCLICommand`) and `internal/mixer/stage_preview.go` (`BuildStagePreview`), keeping `internal/mixer` decoupled from `internal/sound` and `internal/ui`. |
| Enriched `POST /api/estimate` contract | Embed `render.MixEstimate` inside `estimateResponse` alongside `cliCommand`, `cliArgs`, `manifest`, and `stage`. Keep all existing `!previewOnly` validation (`400`/`403`/`415`) intact; support `previewOnly: true` for 0-Track or placeholder `<background-visual>` UI hydration without touching `ffprobe`, `ffmpeg`, or host files. |
| Native ES modules via `embed.FS` | Partition `internal/ui/assets/app.js` into a strictly acyclic 7-module DAG (`state.js`, `sound_fonts.js`, `canvas_presets.js`, `file_browser.js`, `stage_tracks.js`, `loop_dock.js`, `app.js`) with zero `_`/`.` filename prefixes, loaded via `<script type="module" src="/app.js"></script>` and served with `Content-Type: text/javascript; charset=utf-8` and `X-Content-Type-Options: nosniff`. |
| Delete duplicate JS domain builders | Remove `renderCLI` and `buildTrackMediaManifest` from client JS completely; keep even-aligned optimistic local rect fallback only for active slider/input drags while debounced `/api/estimate` returns canonical Go rects, CLI command, and manifest JSON. |
| ADR-0002 path isolation | Never leak server temp directory paths (`/tmp/ytmix-ui-session-...`) or unauthorized LAN paths into `cliCommand` or `manifest`; use `tm.mediaName` (or `tm.originalSourceName` with `--animate-loops`) for uploaded media and omit `outDir` when `!localAllowed`. |

## Grill

**Recorded:** Dec 30, 2026 05:11:30 AM PST

### Design tree

- `internal/render` duplicated box math (`artcard.go` vs `visualizer.go`) → shared `box_layout.go` leaf helper preserving exported signatures and flag-specific error strings.
- Percentage `Auto Visualizer` size mismatch (`10%..100%` clamp in JS vs `>= 160x90` px floor in Go) → Go returns canonical `Stage` rects and normalized `--visualizer-size`; JS optimistic fallback computes resolution-aware `minVisualizerPctForRes` (`>= 160x90`) and preserves `customUnit` in `getEffectiveStageVisualizer` and `renderVisualizerControls`.
- Odd-pixel `Auto Visualizer` offset drift → `placeBoxOnCanvas` / `evenPos` in Go and `Math.floor(x / 2) * 2` in JS optimistic fallback.
- `renderCLI` drift & missing flags → `internal/mixer/cli.go` emits `--animate-loops`, `--beat-reactive`, `--motion-subtlety`, `--loop-provider`, `--loop-model`, `--loop-duration`, `--loop-prompt`, `--loop-max-cost`, `--sound`, and shell-safe quoting for `#RRGGBB` and `<background-visual>`.
- `hasCustomTrackOverrides` vs `buildUITrackOverrides` setting `ExplicitEmpty = true` on uncustomized Tracks lacking sidecar/ID3 art → compute `hasCustomTrackOverrides` in `internal/ui` directly from actual user customizations (`upload`, `local`, `isLoop`, `explicitEmpty`, `layerPinned`, `visualizer`, `backdrop`, Art Card overrides, Title Overlay overrides, `beatReactive`, `trackBpm`, `motionSubtlety`).
- `embed.FS` monolith split → 7 strictly acyclic ES modules with explicit `GET /<module>.js` routes serving `text/javascript; charset=utf-8`.

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Compute `hasCustomTrackOverrides` from explicit user customizations instead of post-`buildUITrackOverrides` `ExplicitEmpty`, so auto-paired folders emit `--track-media auto` while customized Tracks emit `track_media_manifest.json`. | Decisions / Phase 2 |
| G2 | Critical | Never leak session temp paths or unauthorized LAN paths into `cliCommand` or `manifest`; keep `localPathsAllowed` checks enforced on both `previewOnly` and full `/api/estimate`. | Decisions / Phase 2 |
| G3 | Critical | Quote `#RRGGBB` hex colors and `<background-visual>` in `FormatCLICommand` so `#` cannot start shell comments in bash/zsh/PowerShell. | Phase 2 |
| G4 | Critical | Never prefix embedded ES module files with `_` or `.` so `//go:embed assets/*` bundles every module. | Phase 3 |
| G5 | Low-risk | Preserve `internal/mixer` decoupled from `internal/sound` (pass `Sound` string through `CLISynthesisOptions`) and keep `internal/render` as a zero-internal-import leaf package. | Phase 1 / Phase 2 |
| G6 | Low-risk | Guard `window`/`document`/`localStorage` in `state.js` so pure schedule/geometry helpers are directly importable under `node` for smoke verification. | Phase 3 |

### Remaining (Other → Open Questions)

_(none)_

## Wave 0: Toolchain Setup, Branch Creation, Plan Authoring & Issue Claim <!-- serial -->

**Triggered by:** User (`/coordinator`) — Dec 30, 2026 05:11:30 AM PST

### Phase 0: Install Tools, Create Branch, Write Plan, Triage & Claim `#99`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent (Planner) — Dec 30, 2026 05:11:30 AM PST

- [x] Install `ffmpeg`/`ffprobe` and `golangci-lint` `v2.15.0` in VM (matching `.github/workflows/ci.yml`).
- [x] Create isolated branch `refactor/es-modules-stage-cli-go-truth` off `origin/main` (`47cbeee`).
- [x] Write `docs/plans/es-modules-stage-cli-go-truth.md` with `## Grill` and update `docs/plans/README.md`.
- [x] Triage and claim `#99` (`@me`, `ready-for-agent`, `work-started`, remove `needs-triage`, post AI-disclaimed Agent Brief & Kickoff comment).

#### Verification Plan

- `ffmpeg -version`, `ffprobe -version`, and `$(go env GOPATH)/bin/golangci-lint --version` (`v2.15.0`) succeed.
- `git branch --show-current` outputs `refactor/es-modules-stage-cli-go-truth`.
- `gh issue view 99 -R GCherry/ytmix --json assignees,labels,comments` shows `@GCherry`, `ready-for-agent`, `work-started`, and the kickoff brief.

#### Phase Summary

Installed `ffmpeg`/`ffprobe` `6.1.1-3ubuntu5` and `golangci-lint` `v2.15.0` (rebuilt with `GOTOOLCHAIN=go1.27.4` to match `go.mod`), created branch `refactor/es-modules-stage-cli-go-truth` off `origin/main` (`47cbeee`), authored this plan and linked it in `docs/plans/README.md`, and triaged/claimed `#99` with `@GCherry`, `ready-for-agent`, `work-started`, and kickoff brief (`issuecomment-8221985003`).

## Wave 1: Implementation & Verification <!-- serial -->

**Triggered by:** Agent (Engineering) — Dec 30, 2026 05:11:30 AM PST

### Phase 1: Unify 2D Box Parsing, Anchoring, Clamping & Even-Pixel Alignment in `internal/render`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent (Engineering) — Dec 30, 2026 05:11:30 AM PST

- [x] Create `internal/render/box_layout.go` (`evenPos`, `parsePixelOrPercentToken`, `boxParseErrKind`, `parseCustomBoxSize`, `parseCustomBoxCoords`, `placeBoxOnCanvas`).
- [x] Refactor `internal/render/artcard.go` and `internal/render/visualizer.go` to delegate to `box_layout.go` with identical exported signatures and flag-specific error messages.
- [x] Add `internal/render/box_layout_test.go` and verify `5%x5%` at 4K (`192x108`), `1080p` rejection, even alignment across all 9 anchors, custom `X,Y`/`%`, and border clamping.

#### Verification Plan

- `go test -race -count=1 ./internal/render` exits `0`.
- `internal/render` continues to have zero internal imports.

#### Phase Summary

Extracted shared 2D box geometry helpers into `internal/render/box_layout.go`, refactored `internal/render/artcard.go` (removing unused `strconv` import) and `internal/render/visualizer.go` onto it while preserving exported APIs and flag-specific errors, and added `internal/render/box_layout_test.go`. Verified `go test -race -count=1 ./internal/render` (exit `0`, `35.566s`) and zero internal imports via `go list`.

### Phase 2: Canonical Go CLI Synthesis, Stage Preview & `/api/estimate` Enrichment

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent (Engineering) — Dec 30, 2026 05:11:30 AM PST

- [x] Create `internal/mixer/cli.go` (`NormalizeOutputFilename`, `NeedsTrackMediaManifest`, `CLISynthesisOptions`, `BuildCLIArgs`, `FormatCLICommand`) and `internal/mixer/cli_test.go`.
- [x] Create `internal/mixer/stage_preview.go` (`StageVisualizerPreview`, `StageArtCardPreview`, `StageTrackPreview`, `StagePreview`, `BuildStagePreview`) and `internal/mixer/stage_preview_test.go`.
- [x] Persist `loopProvider`/`loopModel` (and `backdropLoopProvider`/`backdropLoopModel`/`backdropLoopOrigName`) in `internal/ui/jobs.go` and `internal/ui/handlers_loop.go`.
- [x] Expand `estimateRequest` and return `estimateResponse` (embedding `render.MixEstimate` + `cliCommand`, `cliArgs`, `manifest`, `stage`) from `POST /api/estimate` in `internal/ui/handlers_probe.go`, preserving all `!previewOnly` validation, adding `previewOnly: true` zero-probe hydration, computing `hasCustomTrackOverrides` without false positives from uncustomized `ExplicitEmpty`, and keeping ADR-0002 path hygiene.
- [x] Add unit and HTTP parity tests in `internal/mixer/{cli,stage_preview}_test.go` and `internal/ui/server_test.go`.

#### Verification Plan

- `go test -race -count=1 ./internal/mixer -run 'Test(BuildCLI|FormatCLI|NeedsTrackMediaManifest|BuildStagePreview|EncoderCache|MixPlanEstimate)'` exits `0`.
- Fast `internal/ui` `-race` tests pass.

#### Phase Summary

Added canonical CLI synthesis (`internal/mixer/cli.go`) and Stage preview geometry (`internal/mixer/stage_preview.go`) with unit tests, persisted loop provider/model/origin metadata across `internal/ui/{jobs.go,handlers_loop.go}`, and enriched `POST /api/estimate` in `internal/ui/handlers_probe.go` with `estimateResponse`, `previewOnly: true`, `computeHasCustomTrackOverrides`, and ADR-0002 path hygiene (switching `effBGMode` chain to a tagged `switch` to satisfy `QF1003`). Verified `internal/mixer` unit suite (`-race`) and `internal/ui` suites (`-race`: `1.508s`, full plain: `61.356s`).

### Phase 3: Split `internal/ui/assets/app.js` into Native ES Modules & Wire Go Preview Truth

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent (Engineering) — Dec 30, 2026 05:11:30 AM PST

- [x] Switch `internal/ui/assets/index.html` to `<script type="module" src="/app.js"></script>`.
- [x] Register explicit `GET /<module>.js` routes in `internal/ui/server.go` for all 7 modules with `Content-Type: text/javascript; charset=utf-8` and `X-Content-Type-Options: nosniff`.
- [x] Partition `internal/ui/assets/app.js` into an acyclic 7-module DAG: `state.js`, `sound_fonts.js`, `canvas_presets.js`, `file_browser.js`, `stage_tracks.js`, `loop_dock.js`, `app.js`.
- [x] Delete JS `renderCLI` and `buildTrackMediaManifest`; fix custom `%` visualizer size floor (`>= 160x90`), `customUnit` propagation, `renderVisualizerControls` `%` input handling, and even-aligned optimistic `x`/`y` fallback.
- [x] Update the 3 existing asset-token assertions (`server_test.go`, `handlers_render_test.go`) and add `TestEmbeddedESModuleGraphAndMimeTypes` and `TestEstimateCanonicalCLIManifestAndStagePreviewParity`.

#### Verification Plan

- `for f in internal/ui/assets/*.js; do node --check "$f"; done` exits `0`.
- Node ES module smoke test importing `state.js` pure helpers exits `0`.
- `go test -race -count=1 -skip '^Test(LoopGenerateSecurityAndSpendConfirmation|TrackLoopRegenerate)' ./internal/ui` exits `0`.
- `go test -count=1 ./internal/ui` exits `0`.

#### Phase Summary

Split the 5,622-line `internal/ui/assets/app.js` closure into 7 strictly acyclic native ES modules served from `embed.FS` with `Content-Type: text/javascript; charset=utf-8` and `X-Content-Type-Options: nosniff`, wired Go-backed CLI/manifest/Stage preview hydration plus a `lastResolvedEstimateKey` freshness guard in `downloadManifestJSON` to eliminate the 140ms debounce stale-export race, updated the 3 existing asset assertions, and added `TestEmbeddedESModuleGraphAndMimeTypes` and `TestEstimateCanonicalCLIManifestAndStagePreviewParity`. All JS syntax checks, Node ESM smoke test, and `internal/ui` tests passed.

## Verification Evidence

All checks run in `/home/antigravity/GCherry/ytmix` on `refactor/es-modules-stage-cli-go-truth` (`go1.27.4`, `ffmpeg`/`ffprobe` `6.1.1-3ubuntu5`, `golangci-lint` `v2.15.0` built with `go1.27.4`, `node` `v22.23.5`):

- `gofmt -l .` — **Passed** (empty output).
- `go vet ./...` — **Passed** (exit `0`).
- `$(go env GOPATH)/bin/golangci-lint run` — **Passed** (`0 issues.`).
- `go build ./... && GOOS=darwin go build ./... && GOOS=windows go build ./...` — **Passed** (exit `0`).
- `for f in internal/ui/assets/*.js; do node --input-type=module --check < "$f"; done` — **Passed** (all 7 modules parse cleanly in strict ES module mode after removing duplicate `appendLog` and importing `playCompletionSound` in `stage_tracks.js`).
- Cross-module ES import audit (`python3` scan of exported bindings vs imports across all 7 modules) — **Passed** (zero missing bindings).
- Node ESM smoke test importing `internal/ui/assets/state.js` (`minVisualizerPctForRes`, `resolveStageVisualizerRect`, `resolveStageArtCardRect`, `resolveStageTopTitleOverlay`) — **Passed** (`STATE_ESM_SMOKE_OK`).
- `python3 /home/antigravity/GCherry/chill-hq/bin/guard.py --check-probes --root /home/antigravity/GCherry/ytmix --base origin/main` — **Passed** (zero `[DEBUG-...]` probes).
- `go test -race -count=1 ./cmd/ytmix ./internal/audio ./internal/loopgen ./internal/mcp ./internal/mixjob ./internal/probe ./internal/render ./internal/sound ./internal/subtitle` — **Passed** (`cmd/ytmix` 1.066s, `audio` 1.042s, `loopgen` 1.063s, `mcp` 1.336s, `mixjob` 1.033s, `probe` 1.097s, `render` 35.566s, `sound` 1.261s, `subtitle` 1.033s).
- `go test -race -count=1 -skip '^Test(LoopGenerateSecurityAndSpendConfirmation|TrackLoopRegenerate)' ./internal/ui` — **Passed** (`1.499s`, re-run after Round-1 review fixes covering `Sound: "none"`, ID3 manifest media sanitization, `useBackdropLoop` metadata propagation, empty-session `previewOnly: true`, and LAN `AudioDir` redaction to `--audio-dir ./tracks`).
- `go test -count=1 ./internal/ui` — **Passed** (`61.356s` pre-review-fix; Round-1 review fix touched `handlers_probe.go` + `stage_tracks.js` + `server_test.go`, verified by `internal/ui -race` above and full CI on PR).
- `go test -race -count=1 -skip '^(TestE2E|TestGenerateLoop.*RealFFmpeg)' ./internal/mixer` — **Passed** (`66.597s`).
- `go test -count=1 -run '^TestGenerateLoop.*RealFFmpeg' ./internal/mixer` — **Passed** (`37.690s`).
- `go test -race -count=1 -v -run 'TestE2EPipeline' ./internal/mixer` — **Passed** (`161.744s`, all 7 subtests: Path A, B, C, D bars, D black, D ember + dimmer + fade + dim titles, D waves 1440p QHD + glow + titles).
- `go test -race -count=1 -v -run '^(TestE2ESegmentedPerTrackMedia|TestE2ESegmentedAnimatedLoopAndBeatReactive)$' ./internal/mixer` — **Passed** (`132.031s`; `TestA` 17.12s, `TestB` 4.09s, animated loop + beat-reactive 109.74s).
- Package boundary check (`go list -f '{{.ImportPath}}: {{.Imports}}' ./...`) — **Passed** (`internal/render` remains a zero-internal-import leaf; `internal/mixer` decoupled from `sound`/`ui`; `ui` and `mcp` decoupled).

## Final Recap

- Unified 2D box parsing, anchoring, clamping, and even-pixel alignment into [box_layout.go](../../internal/render/box_layout.go), delegating from `artcard.go` and `visualizer.go` with preserved exported signatures and flag-specific errors.
- Added canonical Go CLI synthesis (`internal/mixer/cli.go`) and Stage preview geometry (`internal/mixer/stage_preview.go`), persisted loop provider/model/origin metadata (`internal/ui/jobs.go`, `internal/ui/handlers_loop.go`), and enriched `POST /api/estimate` (`internal/ui/handlers_probe.go`) with `cliCommand`, `cliArgs`, portable `manifest`, resolved `stage`, `previewOnly: true` (including empty `trackIds` on active sessions), ID3 display-label exclusion from exported manifests, LAN `AudioDir` redaction, and `computeHasCustomTrackOverrides` (avoiding false positives from uncustomized `ExplicitEmpty`).
- Partitioned the 5,622-line `internal/ui/assets/app.js` closure into 7 strictly acyclic native ES modules (`app.js`, `canvas_presets.js`, `file_browser.js`, `loop_dock.js`, `sound_fonts.js`, `stage_tracks.js`, `state.js`) served from `embed.FS` with `Content-Type: text/javascript; charset=utf-8` and `X-Content-Type-Options: nosniff`, deleted JS `renderCLI` and `buildTrackMediaManifest`, fixed custom `%` floor / `customUnit` / `%` input handling / even-aligned optimistic `x`/`y` fallback, fixed `downloadManifestJSON` freshness + retry unlock, removed duplicate `appendLog`, and imported `playCompletionSound`.
- Updated the 3 existing asset-token tests and added `TestEmbeddedESModuleGraphAndMimeTypes` and `TestEstimateCanonicalCLIManifestAndStagePreviewParity` in `internal/ui/server_test.go`. Zero new Go dependencies (`go.mod` / `go.sum` untouched) and zero Node/bundler dependencies.

## Deployment Plan

Two-way door pure refactor + bug fix with zero database migrations, CLI breaking changes, or new runtime dependencies. Ship via squash-merged PR closing `#99` after independent `Reviewer` (`L2`), `Acceptance Check` (`T4`), and full GitHub Actions CI (`ubuntu-latest`, `windows-latest`, `actionlint`, `golangci-lint`, `FFmpeg E2E Pipeline`) pass. Archive this plan to `docs/plans/archive/es-modules-stage-cli-go-truth.md` prior to opening the PR. Rollback is a single `git revert` of the squash commit.
