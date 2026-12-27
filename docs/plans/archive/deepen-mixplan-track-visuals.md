# Deepen Track Visual Precedence and Manifest Planning into `MixPlan`

**Origin:** Dec 27, 2026 — [Issue #94](https://github.com/GCherry/ytmix/issues/94) (`enhancement`, `priority: soon`), selected via Coordinator

Consolidate per-Track override modeling, single-pass `TrackMediaManifest` parsing/serialization, and Track Visual precedence resolution into `internal/mixer` (`MixPlan`), eliminating duplicated resolvers and image-dimension decoders in `internal/ui` and closing schema parity gaps across CLI manifests, Studio UI manifest export, and `internal/mcp`.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read `AGENTS.md` before building or testing.

**Branch:** `refactor/deepen-mixplan-track-visuals` off `main` (`2e030ff`).

**Domain docs:** `GLOSSARY.md`, `docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`, `docs/adr/0004-per-track-media-segment-concat.md`.

**Related skills:** `coordinator`, `real-work`, `triage`, `grill-with-docs`, `tdd`, `code-review`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| _(none)_ | — | — | — | — |

### Resolved

- **G1–G4 (Post-write grill, Dec 27, 2026 09:30:08 AM PST):** Auto-applied `Critical` / `Low-risk` recommendations into **Decisions (confirmed)** and Phases 1–3 below (see `## Grill`).

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Studio UI manifest export (#94 vs #99) | Update `buildTrackMediaManifest()` in `internal/ui/assets/app.js` now to emit all canonical fields, and add canonical Go manifest builder/serializer `BuildTrackMediaManifest` in `internal/mixer` ready for `#99`. Defer adding a Go HTTP manifest endpoint to `#99`. |
| Canonical override schema & `BeatReactive` | Keep backward-compatible wire keys (`file`/`media`/`mode`/`layerMode` in manifests; `trackIndex`/`trackFile`/`mediaPath`/`layerMode` in MCP `trackOverrides`) mapped through one canonical `TrackMediaOverride` + shared `TrackVisualizerOverride` JSON struct in `internal/mixer`. Upgrade `TrackMediaOverride.BeatReactive` from `bool` to `*bool` (tri-state: `nil` inherit, `true` force-on, `false` force-off). |
| Wave 0 Gate | Proceed straight into Engineering (Wave 1) after Wave 0 since zero blocking Open Questions remain; stop at the **Human Merge Gate** (`Release Mode 2`) once the PR is open and CI is green (do not merge to `main`). |
| Path confinement (ADR-0002) | Keep `allowedRoots`, `os.OpenRoot`, session `tempDir` confinement, and non-loopback `403` checks strictly inside `internal/ui` at HTTP intake. Pass `DisableAutoDiscovery: true` into `MixPlan.ResolveSegments` and set `TrackMediaOff` on session-backed segmented renders so `internal/mixer` never scans host disk for sidecars on LAN/session requests. |
| Leaf package boundaries & deps (ADR-0004) | Preserve `internal/probe`, `internal/subtitle`, and `internal/render` as zero-internal-import leaf packages; keep `internal/ui` and `internal/mcp` decoupled; add zero external dependencies (`.golangci.yml` `depguard` strict allowlist). |
| Struct shape in `internal/mixer` | Do not embed a sub-struct in `TrackMediaOverride` (preserves Go composite literal compatibility); share validation and mapping via `ValidateTrackMediaOverride`, `ManifestTrackEntry.ToOverride`, `ManifestTrackEntryFromOverride`, and `TrackVisualizerOverride.ToVisualizerConfig`. |
| Upload dry-run & image metadata reset | Preserve `sessionTrackMedia` clearing `mediaFPS`/`mediaWidth`/`mediaHeight` on multipart image upload (`TestHandleEstimateForwardsSegmentVideoMetadataAndMultipartReset`); skip `ValidateBackgroundFile` in `MixPlan.ResolveSegments` when `SkipFileCheck: true` (preserving `"loop.mp4"` upload estimates) while still running best-effort `decodeImageDimensions` when a file exists on disk. |
| Explicit ID3 auto-layout | Add non-JSON `UseEmbeddedArt bool` on `TrackMediaOverride` so explicit `source: "id3"` retains `isEmbeddedID3 = true` (`Art Card` default under `auto` layout even for widescreen art), skips extraction when `TempDir == ""` (`/api/estimate`), and uses pre-extracted `MediaPath` or extracts into `TempDir` (`/api/render`). |
| MCP error code contract | Return `InvalidParamsError` (`-32602`) for MCP `trackOverrides` schema/field validation failures while continuing to let missing media files surface via `mixer.BuildPlan` → `ErrorToolResult`. |

## Grill

**Recorded:** Dec 27, 2026 09:30:08 AM PST

### Design tree

- Studio UI manifest export scope → update `app.js` now + export Go `BuildTrackMediaManifest` (defer HTTP endpoint to `#99`)
- Override schema shape → backward-compatible wire keys over canonical `TrackMediaOverride` + `TrackVisualizerOverride`
  - `BeatReactive` semantics → `*bool` tri-state (`nil` inherit / `true` on / `false` off)
  - Embedded struct vs flat fields → flat fields on `TrackMediaOverride` + shared validator/converters
- Security boundary between `internal/ui` and `internal/mixer`
  - Host sidecar discovery on session/LAN requests → disabled via `DisableAutoDiscovery: true` and `TrackMediaOff` on session renders
  - File existence validation during `/api/estimate` upload dry-run → bypassed when `SkipFileCheck: true`
- Explicit `source: "id3"` handling across estimate vs render → `UseEmbeddedArt bool` (`json:"-"`)
- Legacy manifest `"mode"` field → accepted on input, normalized to `LayerMode` with `Mode = ""` on output

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Pass `DisableAutoDiscovery: true` from `internal/ui` to `MixPlan.ResolveSegments` and set `TrackMediaOff` (with `Segmented: true`) on session-backed `handleRender` calls so LAN sessions never scan host sidecars. | Decisions / Phase 2 |
| G2 | Critical | Guard `ValidateBackgroundFile` with `!opts.SkipFileCheck` in `MixPlan.ResolveSegments` so upload-mode dry-run estimates (`bgName: "loop.mp4"`) stay intact without weakening non-dry-run validation. | Decisions / Phase 1 |
| G3 | Critical | Add `UseEmbeddedArt bool` (`json:"-"`) on `TrackMediaOverride` so explicit `source: "id3"` keeps ADR-0004 `Art Card` auto-layout semantics and avoids disk extraction during `/api/estimate`. | Decisions / Phase 1 & 2 |
| G4 | Low-risk | Preserve `GLOSSARY.md` canonical terminology and keep flat fields on `TrackMediaOverride` to avoid breaking existing composite literals across tests and callers. | Decisions / Phases 1–3 |

### Remaining (Other → Open Questions)

_(none — all product/trade-off questions were locked in Grill Round 1.)_

## Wave 0: Triage, Branch Setup & Plan Authoring <!-- serial -->

**Triggered by:** User (`/coordinator`) — Dec 27, 2026 09:30:08 AM PST

### Phase 0: Confirm #94, Write Plan, Claim Issue

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Agent (Planner) — Dec 27, 2026 09:30:08 AM PST

- [x] Verify `#94` claims live against `main@2e030ff` (`manifest.go`, `segments.go`, `plan.go`, `handlers_render.go`, `handlers_probe.go`, `mcp/track_media.go`, `mcp/plan.go`, `app.js`).
- [x] Lock design decisions with the user (Q1–Q3: `app.js` + Go serializer, canonical schema + `BeatReactive *bool`, proceed straight into Engineering after Wave 0).
- [x] Create branch `refactor/deepen-mixplan-track-visuals` off `main`.
- [x] Write `docs/plans/deepen-mixplan-track-visuals.md` with same-turn `## Grill` and update `docs/plans/README.md`.
- [x] Claim `#94` (`@me`, `ready-for-agent`, `work-started`, remove `needs-triage`) and post combined `AGENT-BRIEF.md` + kickoff comment.

#### Verification Plan

- `gh issue view 94 --repo GCherry/ytmix --json assignees,labels,comments` confirms `@GCherry`, `ready-for-agent`, `work-started`, and kickoff/brief comment.
- `git branch --show-current` outputs `refactor/deepen-mixplan-track-visuals`.

#### Phase Summary

Completed Wave 0 on Dec 27, 2026: verified all `#94` findings live on `main@2e030ff`, locked Q1–Q3 with the user (full parity in `app.js` + Go serializer, canonical override schema with tri-state `BeatReactive *bool`, proceed straight into Engineering), created branch `refactor/deepen-mixplan-track-visuals`, wrote this plan with `## Grill`, updated `docs/plans/README.md`, claimed `#94` (`@GCherry`, `ready-for-agent`, `work-started`, removed `needs-triage`), and posted kickoff/brief comment (`issuecomment-8126265930`). Zero blocking Open Questions remain; proceeding into Wave 1 Phase 1.

## Wave 1: Implementation & Verification <!-- serial -->

**Triggered by:** Agent (Engineering) — Dec 27, 2026 09:30:08 AM PST

### Phase 1: Canonical Override Schema & Single-Pass `MixPlan` in `internal/mixer`

Status: Complete
**Triggered by:** Agent (Engineering) — Dec 27, 2026 09:30:08 AM PST

- [x] Add `TrackVisualizerOverride` (`ToVisualizerConfig`, `TrackVisualizerOverrideFromConfig`) in `internal/mixer/manifest.go`.
- [x] Upgrade `TrackMediaOverride.BeatReactive` to `*bool` and add non-JSON caller hints (`UseEmbeddedArt`, `MediaWidth`, `MediaHeight`, `MediaFPS`).
- [x] Expand `ManifestTrackEntry` to full parity (15 canonical fields + legacy `Mode` alias, matching all 17 core `TrackMediaOverride` fields) while retaining legacy `Mode` normalization on parse.
- [x] Add `ValidateTrackMediaOverride`, `ManifestTrackEntry.ToOverride`, `ManifestTrackEntryFromOverride`, and `BuildTrackMediaManifest` in `internal/mixer/manifest.go`; route `ParseTrackMediaManifest` and `ValidateConfig` through them.
- [x] Add `PlanInput.ManifestData`, `MixPlan.Manifest`, `MixPlan.EffectiveTrackLayout`, and `MixPlan.EffectiveTrackTransition` in `internal/mixer/plan.go` so manifests are parsed once per plan.
- [x] Export `DecodeImageDimensions` and `ResolveAutoTrackLayerModeFromReader`, add `os.OpenRoot`-confined `decodeImageDimensions`, and add `ResolveSegmentsOptions`, `ResolvedTrackSegments`, and `MixPlan.ResolveSegments` in `internal/mixer/segments.go` (supporting `SkipFileCheck`, `DisableAutoDiscovery`, `UseEmbeddedArt`, pre-seeded dimensions/FPS, and tri-state `BeatReactive`).
- [x] Thread `plan.Manifest` through `internal/mixer/estimator.go` and `internal/mixer/mixer.go` so a full `mixer.Run` parses manifests at most once.
- [x] Add unit tests in `internal/mixer/mixer_test.go` covering 17-field manifest round-trip, legacy `mode` compatibility, single-pass disk deletion after `BuildPlan`, tri-state `BeatReactive`, explicit `UseEmbeddedArt` precedence/layout, reader helpers, and validation rejections.

#### Verification Plan

- `go test -race -count=1 ./internal/mixer` passes (exit `0`, `ok github.com/GCherry/ytmix/internal/mixer 67.402s`).
- Tri-state `BeatReactive`: `nil` inherits Mix-wide `true`, `&true` forces on, `&false` overrides Mix-wide `true` to `false` (verified in `TestCanonicalOverrideManifestAndSinglePassMixPlan`).
- `MotionSubtlety` bounds (`0`, `100` pass; `-1`, `101` fail), `TitleDuration` (`0` passes; `-1` fails), `TrackBPM` (`0` passes; `-1`, `NaN` fail), and `Brightness` (`0` fails explicitly).

#### Phase Summary

Implemented canonical override modeling (`TrackVisualizerOverride`, expanded `ManifestTrackEntry`, flat `TrackMediaOverride` with `BeatReactive *bool` and caller hints, `ValidateTrackMediaOverride`, `BuildTrackMediaManifest`), single-pass manifest retention on `MixPlan`, `os.OpenRoot`-confined `DecodeImageDimensions`/`ResolveAutoTrackLayerModeFromReader`, and `MixPlan.ResolveSegments` across `internal/mixer/{manifest,plan,segments,estimator,mixer}.go`. Verified Red (compile failures before implementation) → Green (`go test -race -count=1 ./internal/mixer`, exit `0`, `67.402s`).

### Phase 2: Deepen `internal/ui` onto `MixPlan.ResolveSegments` & Update `app.js` Manifest Export

Status: Complete
**Triggered by:** Agent (Engineering) — Dec 27, 2026 09:30:08 AM PST

- [x] Remove `image` imports and `decodeImageDimensionsFromFile` in `internal/ui/handlers_probe.go`; reuse `mixer.ResolveAutoTrackLayerModeFromReader` in `resolveAutoLayerModeInDir` and `resolveAutoLayerModeAllowed`.
- [x] Reuse `*mixer.TrackVisualizerOverride` in `trackOverrideDTO` and add `BeatReactive *bool`, `TrackBPM float64`, `MotionSubtlety int` fields.
- [x] Replace `parseTrackVisualizerOverride`, `resolvedUITrack`, `resolveUITrackItem`, `buildEstimateSegments`, and `resolveRenderTrackOverrides` in `internal/ui/handlers_render.go` with one ADR-0002 HTTP-intake adapter `buildUITrackOverrides` (removing unused `internal/subtitle` import).
- [x] Update `handleEstimate` to delegate segmented resolution and metadata seeding to `plan.ResolveSegments` with `DisableAutoDiscovery: true` and `SkipFileCheck: skipFileCheck` (deleting the redundant segment `ffprobe` loop).
- [x] Update `handleRender` to call `s.buildUITrackOverrides(..., true)` and set `trackMediaMode = TrackMediaOff` on session-backed segmented renders (keeping `TrackMediaAuto` only for local `AudioDir` fallback).
- [x] Persist `tr.motionSubtlety` on loop generation completion and update `buildTrackMediaManifest()` in `internal/ui/assets/app.js` to emit full canonical manifest fields (`artCardPosition`, `artCardSize`, `explicitEmpty`, `visualizer`, `overlayTitles`, `dimTitles`, `fontName`, `titleDuration`, `transition`, `beatReactive`, `trackBpm`, `motionSubtlety`).
- [x] Update and add tests in `internal/ui/handlers_render_test.go` and `internal/ui/server_test.go` covering `MixPlan.ResolveSegments` delegation, per-Track `Auto Visualizer` 30 fps bump, per-Track `Title Overlay` overrides, non-loopback `403` isolation, explicit `source: "id3"` `UseEmbeddedArt`, and `app.js` manifest export keys.

#### Verification Plan

- `go test -race -count=1 -v -run 'TestEstimateAndRender|TestHandleEstimate|TestPerTrack|TestHealthAndRender|TestAssetServing|TestSessionTrackMedia' ./internal/ui` → exit `0` (`ok github.com/GCherry/ytmix/internal/ui 1.113s`).
- `go test -count=1 ./internal/ui` → exit `0` (`ok github.com/GCherry/ytmix/internal/ui 53.002s`).
- `node --check internal/ui/assets/app.js` → exit `0` (`app.js syntax: OK`).
- `rg -w "buildEstimateSegments|resolveUITrackItem|resolveRenderTrackOverrides|parseTrackVisualizerOverride|decodeImageDimensionsFromFile|trackVisualizerOverrideDTO|resolveTrackMediaInputs" internal/` → zero matches (exit `0`).

#### Phase Summary

Eliminated duplicated UI Track Visual precedence resolvers (`buildEstimateSegments`, `resolveUITrackItem`, `resolveRenderTrackOverrides`), `parseTrackVisualizerOverride`, `trackVisualizerOverrideDTO`, and `decodeImageDimensionsFromFile` (net `-180+` lines in `handlers_render.go`), routing both `/api/estimate` and `/api/render` through a single ADR-0002 HTTP-intake adapter (`buildUITrackOverrides`) into `MixPlan.ResolveSegments` with `DisableAutoDiscovery: true` and `TrackMediaOff` on session-backed segmented renders. Also fixed the unused `layer0 := plan.Layer0` (`SA4006`) in `handlers_probe.go` and brought `app.js` `buildTrackMediaManifest()` to full canonical manifest parity while persisting `tr.motionSubtlety`.

### Phase 3: Deepen `internal/mcp` Schema Parity & Single-Pass Plan Metadata

Status: Complete
**Triggered by:** Agent (Engineering) — Dec 27, 2026 09:30:08 AM PST

- [x] Expand `trackOverrideInput` and JSON schema in `internal/mcp/track_media.go` to expose `visualizer` (`*mixer.TrackVisualizerOverride`), `overlayTitles`, `dimTitles`, `fontName`, `titleDuration`, `transition`, `beatReactive`, `trackBpm`, and `motionSubtlety`.
- [x] Replace `resolveTrackMediaInputs` with `resolveTrackOverrides(overrides, defaultResolution)` delegating to `mixer.ValidateTrackMediaOverride` and returning `InvalidParamsError` (`-32602`) on validation errors.
- [x] Update `internal/mcp/plan.go` and `internal/mcp/render_jobs.go` to pass `in.VisualizerResolution` and read `plan.EffectiveTrackLayout` / `plan.EffectiveTrackTransition` directly (deleting redundant `mixer.ParseTrackMediaManifest` call in `mcp/plan.go`).
- [x] Add tests in `internal/mcp/plan_test.go` and `internal/mcp/render_jobs_test.go` covering schema parity, full override propagation (including `beatReactive: false`), `-32602` validation errors, and manifest single-pass metadata.

#### Verification Plan

- `gofmt -l .` → exit `0` (empty output).
- `go vet ./...` → exit `0`.
- `$(go env GOPATH)/bin/golangci-lint run` (`v2.15.0` built with `go1.27.4`) → exit `0` (`0 issues.`).
- `go build ./...` (Linux) and `GOOS=darwin go build ./...` (macOS) → exit `0`.
- `go test -race -count=1 ./internal/mcp` → exit `0` (`1.430s` / `1.816s` after guard tests).
- `go test -race -count=1 ./cmd/ytmix ./internal/audio ./internal/loopgen ./internal/mixjob ./internal/probe ./internal/render ./internal/sound ./internal/subtitle` → exit `0` (`cmd/ytmix 1.109s`, `audio 1.042s`, `loopgen 1.059s`, `mixjob 1.035s`, `probe 1.102s`, `render 31.075s`, `sound 1.226s`, `subtitle 1.032s`).
- `go test -race -count=1 -skip '^TestE2E' ./internal/mixer` → exit `0` (`431.664s`).
- `go test -race -count=1 -v -run 'TestE2ESegmentedPerTrackMedia' ./internal/mixer` → exit `0` (`17.11s`, Test A + Test B passed with real FFmpeg/ffprobe `6.1.1-3ubuntu5`).
- `go test -race -count=1 -v -run 'TestE2EPipeline' ./internal/mixer` → exit `0` (`147.46s`, all 7 subtests passed with real FFmpeg/ffprobe).
- `go test -race -count=1 -v -run 'TestE2ESegmentedAnimatedLoopAndBeatReactive' ./internal/mixer` → exit `0` (`100.26s`).
- Full `internal/ui` `-race` (combined with loop tests) is deferred to PR CI (`ubuntu-latest`, `-timeout 20m`) because the initial combined `task-255` hit the 10m VM command timeout while competing with `internal/mixer` E2E; targeted changed-path `internal/ui` `-race` (`1.113s`) and full non-race `internal/ui` (`53.002s`) both exited `0`.
- Leaf-package & isolation checks (`internal/{probe,subtitle,render,loopgen,sound}` zero internal imports, `ui`↔`mcp` zero cross-imports, deleted symbols zero matches, glossary `_Avoid_` zero hits) → exit `0`.

#### Phase Summary

Expanded MCP `trackOverrideInput` and JSON schema to full canonical parity, replaced `resolveTrackMediaInputs` with `resolveTrackOverrides` delegating to `mixer.ValidateTrackMediaOverride` (returning `-32602 InvalidParams`), passed `in.VisualizerResolution` from `plan_mix` and `start_render`, and deleted the redundant `mixer.ParseTrackMediaManifest` call in `internal/mcp/plan.go`. Added fail-closed `ExplicitEmpty && Visualizer != nil` guard in `internal/mixer/manifest.go` with regression tests in `mixer_test.go` and `mcp/plan_test.go`. Fixed 3 `errcheck` type assertions in `mcp/plan_test.go` and 1 `staticcheck` `SA4006` in `ui/handlers_probe.go`.

## Final Recap

- **Issue closed:** [GCherry/ytmix #94](https://github.com/GCherry/ytmix/issues/94) (`refactor(mixer,ui,mcp): deepen Track Visual precedence and manifest planning into MixPlan`).
- **What changed:** Unified Track Visual override modeling (`TrackVisualizerOverride`, expanded 17-field `ManifestTrackEntry` with legacy `mode` normalization, tri-state `BeatReactive *bool`, non-JSON `UseEmbeddedArt`/dimension/FPS hints, `ValidateTrackMediaOverride`, `BuildTrackMediaManifest`), retained single-pass parsed manifests and effective layout/transition on `MixPlan`, exported `DecodeImageDimensions` / `ResolveAutoTrackLayerModeFromReader` + `os.OpenRoot`-confined `decodeImageDimensions`, introduced `MixPlan.ResolveSegments` (`DisableAutoDiscovery`, `SkipFileCheck`, `UseEmbeddedArt`), migrated `internal/ui` (`/api/estimate`, `/api/render`) and `internal/mcp` (`plan_mix`, `start_render`) onto it, deleted 7 duplicated helpers/types across `ui` and `mcp`, and updated `internal/ui/assets/app.js` `buildTrackMediaManifest()` to emit full canonical parity.
- **ADR & Glossary compliance:** Preserved ADR-0002 path confinement (`allowedRoots`, `os.OpenRoot`, `tempDir`, non-loopback `403`, `DisableAutoDiscovery: true`, `TrackMediaOff` on session-backed segmented renders) and ADR-0004 leaf-package boundaries with zero new dependencies.
- **Verification:** `gofmt`, `go vet`, `golangci-lint v2.15.0` (`0 issues`), Linux/macOS builds, `node --check app.js`, all package unit suites under `-race` (with full `internal/ui` non-race + targeted `internal/ui` `-race`), and all three FFmpeg E2E suites (`TestE2EPipeline`, `TestE2ESegmentedPerTrackMedia`, `TestE2ESegmentedAnimatedLoopAndBeatReactive`) exited `0`.
- **Follow-ups:** Downstream `#95` (`MixPlan.Estimate` / encoder probing consolidation) and `#99` (native ES module split of `app.js`, Stage geometry & Go HTTP manifest endpoint using `mixer.BuildTrackMediaManifest`) remain cleanly decoupled.

## Deployment Plan

- **Reversibility:** Two-way door (pure internal Go + embedded JS refactor, backward-compatible with legacy v1 `mode` manifests and existing MCP/UI request payloads); revert the merge PR commit to roll back.
- **Rollout:** Open PR targeting `main` with `Closes #94`, watch GitHub Actions CI (`workflow-lint`, `lint`, `test` on Linux + Windows, `e2e`), and stop at the **Human Merge Gate** (`Release Mode 2`).
- **Post-merge:** `ytmix` is a CLI/local binary with no hosted production deployment; users rebuild via `./scripts/build.sh` or `scripts\build.cmd` after merge.
