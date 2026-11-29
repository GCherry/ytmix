# AI Seamless Looping Track Visuals & Beat-Synced Motion

**Origin:** Nov 29, 2026 — Issue [#66](https://github.com/GCherry/ytmix/issues/66) and research report [`docs/research/ai-seamless-loop-visuals.md`](../../research/ai-seamless-loop-visuals.md)

Implement seamless 3–10s animated looping visuals for both per-`Track` `Track Visual`s (Layer 1) and Mix-wide `Background Visual` / `Mix Backdrop` (Layer 0), combining zero-cost local Beat-Synced motion + FFmpeg `xfade` seam repair with BYOK Google Gemini Omni 1.2 Flash (`GEMINI_API_KEY`) in Wave 1 and `fal.ai` (`FAL_KEY`) in Wave 2, surfaced in `ytmix ui` via Option 3 (Bottom Dock inside `01 Tracks & Sequence` + `Animate Loop` inside `02 Background Visual`), CLI, and `ytmix mcp`.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `ytmix` (`/home/antigravity/GCherry/ytmix` or local checkout) — read `AGENTS.md` and `.golangci.yml` before building or testing.

**Branch:** `feature/ai-seamless-loop-visuals` off `main` (`fc19f5c`).

**Domain docs:** [`GLOSSARY.md`](../../../GLOSSARY.md), [`docs/adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md`](../../adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md), [`docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`](../../adr/0002-embedded-http-ui-and-sse-telemetry.md), [`docs/adr/0004-per-track-media-segment-concat.md`](../../adr/0004-per-track-media-segment-concat.md), [`docs/research/ai-seamless-loop-visuals.md`](../../research/ai-seamless-loop-visuals.md).

**Related skills:** `tdd` (unit & FFmpeg integration tests), `code-review` (pre-merge Standards + Spec review), `diagnosing-bugs` (FFmpeg filtergraph or provider HTTP failures).

## Open Questions

_(All Wave 0–4 questions resolved or bounded cleanly by unit-tested provider adapters.)_

### Resolved

| # | Question | Resolution |
|---|---|---|
| R1 | Wave 1 provider scope (direct API vs. aggregator) | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Local `$0.00` Beat-Motion + Reference Video Seam Repair + Google Gemini Omni 1.2 Flash (`GEMINI_API_KEY`) in Wave 1; add `fal.ai` (`FAL_KEY`) in Wave 2. |
| R2 | Target visual layers (`Track Visual` vs. `Background Visual` / `Mix Backdrop`) | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Both — per-`Track` `Track Visual` loops in `01 Tracks & Sequence` (Bottom Dock) plus `Animate Loop` for Layer 0 `Mix Backdrop` in `02 Background Visual`. |
| R3 | Default `Follow Track Beat` toggle behavior | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Default **On** when BPM detection confidence is high (with one-click toggle off). |
| R4 | UI/UX layout & primary workflow | Resolved Nov 29, 2026 05:09:45 AM PST — User locked: Option 3 (Bottom Dock inside `01 Tracks & Sequence`, no 4th tab), static image-to-animated loop + reference video upload + collapsible `Fine-tune` drawer. |
| R5 | BPM high-confidence calibration (`0.35` threshold) & power-of-2 bar snapping | Resolved Nov 29, 2026 07:40:08 AM PST — Calibrated in `internal/render/bpm.go` and verified across 84 BPM, 120 BPM, and beatless ambient drone PCM fixtures in `internal/render/bpm_test.go`. |
| R6 | Gemini Omni 1.2 Flash & `fal.ai` Queue API contracts | Resolved Nov 29, 2026 07:41:51 AM PST — Implemented in `internal/loopgen/gemini.go` and `internal/loopgen/fal.go` with `httptest.NewServer` coverage and error secret redaction. |

## Decisions (confirmed)

| Topic | Decision |
|---|---|
| Package boundary (`internal/loopgen`) | New zero-internal-import leaf package (`net/http`, `crypto/sha256`, Go stdlib only — zero new `go.mod` / `depguard` entries). Define `Provider` interface only at the `internal/loopgen` consumer/dispatcher boundary. |
| Normalization contract | All generated or seam-repaired loops normalize to video-only (`-an`), `1920x1080`, `30 fps`, `yuv420p`, BT.709, `-video_track_timescale 90000` H.264 `.mp4` so they drop directly into `Path A`, `Path B`, and `ADR-0004` segmented `concat -c:v copy`. |
| Uniform segmented FPS (`ADR-0004`) | `ResolveSegmentedFPS` returns `30 fps` whenever any `Track` segment uses a generated/animated loop or Beat-Reactive motion, preventing VFR/timebase drift across `concat`. |
| Credential hygiene & loopback isolation (`ADR-0002`) | Env vars (`YTMIX_GEMINI_API_KEY` / `GEMINI_API_KEY`, `YTMIX_FAL_KEY` / `FAL_KEY`) take precedence over optional `0600` user config outside the repo (`$XDG_CONFIG_HOME/ytmix/providers.json`). Reading/writing provider keys via `ytmix ui` is strictly loopback-only (`403` on non-loopback `--host 0.0.0.0`), same-origin checked, and keys are never written to `track_media_manifest.json`, `#cli-preview`, or SSE logs. |
| Content-addressed loop cache | Store generated loops under `os.UserCacheDir()/ytmix/loops/<sha256>/` (`loop.mp4` + `meta.json`), accessed via `os.OpenRoot` (`ADR-0002`), keyed on `sha256(sourceBytes + refVideoBytes + prompt + provider + model + duration + motionLevel + seamConfig)` so re-renders never re-bill unchanged loops. |
| UI layout (`ytmix ui`) | Option 3 — Bottom `Track Visual` & Loop Dock inside `01 Tracks & Sequence` (no 4th tab, fixed-height Track table rows, `Fullscreen` / `Art Card` / `L0 Only` framing, collapsible `Fine-tune` drawer) + `Animate Loop` controls inside `02 Background Visual` (Layer 0 `Mix Backdrop`). Offline system fonts only (`ADR-0002`). |

## Grill

**Recorded:** Nov 29, 2026 06:38:00 AM PST

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|---|---|---|
| G1 | Critical | Enforce loopback-only (`403` on non-loopback), same-origin checks, `os.OpenRoot` cache I/O, and strict secret redaction across manifests, CLI previews, SSE logs, and error messages per `ADR-0002`. | `internal/loopgen/credentials.go`, `internal/loopgen/cache.go`, `internal/ui/handlers_loop.go` |
| G2 | Critical | Enforce `ResolveSegmentedFPS` = `30 fps` for animated/beat-reactive segments (`ADR-0004`). | `internal/render/segments.go` |
| G3 | Critical | Keep `internal/loopgen` a strict zero-internal-import leaf package with zero new `go.mod` dependencies (`AGENTS.md`, `.golangci.yml` `depguard`). | `internal/loopgen/*` |
| G4 | Low-risk | Reuse existing `internal/render/viz_fft.go` radix-2 FFT / spectral-flux math for pure-Go BPM detection and keep pure FFmpeg filtergraph builders separate from `os/exec`. | `internal/render/bpm.go`, `internal/render/loop.go` |
| G5 | Low-risk | Enforce canonical `GLOSSARY.md` terms across all UI labels, MCP schemas, and tests. | All Waves |

## Wave 0: Plan Approval & Branch Setup <!-- serial -->

**Triggered by:** User — Nov 29, 2026 07:35:20 AM PST

### Phase 0: Approve Plan & Prepare Implementation Branch

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Nov 29, 2026 07:35:20 AM PST

- [x] Merge PR #67 (`research/issue-66-ai-loop-visuals` → `main`) closing research Issue #66.
- [x] User approves this plan (`docs/plans/ai-seamless-loop-visuals.md`) and confirms Wave 1 start.
- [x] Create implementation branch `feature/ai-seamless-loop-visuals` off updated `main` (`fc19f5c`).

#### Verification Plan

- `gh pr merge 67 --squash --delete-branch --match-head-commit d9e7b47db74b324c21ee9517f9616a15b2f65e1c` (exit `0`, Issue #66 `CLOSED`).
- Baseline `go test ./...` exited `0` across all 8 baseline packages on Go `1.27.4`.

#### Phase Summary

Merged PR #67 (`fc19f5c`), deleted merged branch, verified Issue #66 closed, created `feature/ai-seamless-loop-visuals`, and confirmed clean baseline test pass.

## Wave 1: Local `$0.00` Beat-Motion, BPM Detection & Loop Seam Repair <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 07:36:30 AM PST

### Phase 1A: Pure-Go BPM & Downbeat Detector

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:36:30 AM PST

- [x] Added pure-Go `DetectTrackBPM` & `DetectBPMFromPCM` in `internal/render/bpm.go` reusing `viz_fft.go`'s `newAudioAnalyzer` & `readStereoF32Frame`.
- [x] Implemented power-of-2 musical-bar `SnapLoopDuration` (`4, 8, 16, 32` beats within `[3.0, 10.0]`s).
- [x] Calibrated `HighConfidence` (`>= 0.35`) and verified against synthetic 84 BPM, 120 BPM, and beatless ambient drone PCM fixtures in `internal/render/bpm_test.go`.

#### Verification Plan

- `go test -v -run "TestDetectBPMFromPCM|TestSnapLoopDuration" ./internal/render/...` — exit `0` (`PASS`, `0.21s`).

#### Phase Summary

Implemented zero-CGo BPM/downbeat estimator and power-of-2 bar duration snapping in `internal/render/bpm.go` with full unit coverage.

### Phase 1B & 1C: FFmpeg Loop Normalization, `xfade` Seam Repair, Local `$0.00` Animated Loops & Segmented Beat-Reactive Support

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:37:00 AM PST

- [x] Added pure filtergraph builders (`BuildLoopNormalizeArgs`, `BuildLocalAnimateLoopArgs`, `BuildBeatPulseFilter`) and runners (`NormalizeLoop`, `GenerateLocalAnimatedLoop`) in `internal/render/loop.go`.
- [x] Extended `Layer0Spec` and `TrackSegmentSpec` with `BeatReactive`, `TrackBPM`, and `MotionSubtlety`; updated `ResolveSegmentedFPS` (`30 fps` when beat-reactive) and `buildSegmentPostFilters` in `internal/render/segments.go`.
- [x] Verified real FFmpeg 6.1.1 generation + `xfade` seam repair + `ffprobe` assertion (`video-only`, `yuv420p`, `30 fps`, `-an`) in `TestLocalAnimateAndNormalizeLoopFFmpegIntegration`.

#### Verification Plan

- `go test -v -run "TestBuildLoopNormalizeArgs|TestBuildLocalAnimateLoopArgs|TestBuildBeatPulseFilter|TestLocalAnimateAndNormalizeLoopFFmpegIntegration" ./internal/render/...` — exit `0` (`PASS`, `0.93s`).
- `go test ./internal/render/...` — exit `0` (`PASS`, `17.937s`).

#### Phase Summary

Shipped deterministic FFmpeg loop normalization, head-tail `xfade` seam repair, zero-cost local periodic sinusoidal animation, and `ADR-0004` uniform-30fps Beat-Reactive segment support.

## Wave 2: Pure-Go `internal/loopgen` BYOK Engine (Gemini Omni 1.2 Flash + Cache) <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 07:40:20 AM PST

### Phase 2A & 2B: Leaf Package `internal/loopgen`, Cache, Credentials & Gemini Omni 1.2 Flash

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:40:20 AM PST

- [x] Created zero-internal-import leaf package `internal/loopgen` (Go stdlib only — zero new `go.mod` deps).
- [x] Implemented `os.OpenRoot`-confined content-addressed `Cache` (`internal/loopgen/cache.go`), `0600` credential resolver + `RedactSecrets` (`internal/loopgen/credentials.go`), and subtle-motion prompt scaffolding (`internal/loopgen/loopgen.go`).
- [x] Implemented `GeminiOmniProvider` (`internal/loopgen/gemini.go`) targeting `gemini-omni-1.2-flash` with pre-flight `EstimateCost`, `firstFrame`/`lastFrame` lock, async polling, and sanitized error handling.

#### Verification Plan

- `go test -v ./internal/loopgen/... && go vet ./internal/loopgen/...` — exit `0` (`PASS`, `0.034s`).

#### Phase Summary

Built pure-Go leaf package `internal/loopgen` with content-addressed caching, loopback-safe `0600` credential management, secret redaction, and `httptest`-verified `GeminiOmniProvider`.

## Wave 3: `ytmix ui` (Option 3 Bottom Dock + Layer 0) & `ytmix mcp` Integration <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 07:42:00 AM PST

### Phase 3A & 3B: Studio UI Option 3 Bottom Dock, Layer 0 Animate Loop, Backend APIs & MCP Tools

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:42:00 AM PST

- [x] Added `/api/providers` (loopback-only `403` on LAN, masked status only), `/api/sessions/{sessionId}/tracks/{trackId}/bpm`, `/api/sessions/{sessionId}/tracks/{trackId}/loop/{estimate,generate}`, and `/api/sessions/{sessionId}/backdrop/loop/{estimate,generate}` in `internal/ui/handlers_loop.go` & `internal/ui/server.go`.
- [x] Implemented Option 3 Bottom `Track Visual` & Loop Dock inside `01 Tracks & Sequence` (no 4th tab) and Layer 0 `Animate Loop` inside `02 Background Visual` in `internal/ui/assets/{index.html,styles.css,app.js}`.
- [x] Added `estimate_track_loop` and `generate_track_loop` MCP tools in `internal/mcp/loop.go`, unit-tested in `internal/mcp/loop_test.go`, and registered in `cmd/ytmix/main.go`.

#### Verification Plan

- `go test -v ./internal/ui/... ./internal/mcp/...` — exit `0` (`PASS`).
- Full suite: `gofmt -s -w . && test -z "$(gofmt -l .)" && go vet ./... && go test ./... && go build ./cmd/ytmix` — exit `0` across all 9 packages (including `internal/mixer` 121.5s FFmpeg E2E tests).

#### Phase Summary

Delivered full Studio UI Option 3 Bottom Dock, Layer 0 `Mix Backdrop` loop animation, loopback-isolated `/api/providers`, and MCP loop generation tools.

## Wave 4: Wave 2 Provider Expansion — `fal.ai` Queue API <!-- serial -->

**Triggered by:** Agent — Nov 29, 2026 07:41:00 AM PST

### Phase 4A: `FalQueueProvider` (`FAL_KEY`) & Multi-Model Selector

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:41:00 AM PST

- [x] Implemented `FalQueueProvider` in `internal/loopgen/fal.go` supporting `MiniMax H3 Max`, `Kling V3`, `Seedance 2.5`, `Wan 3.0`, and `Luma Ray 2` (`loop: true`) over stdlib `net/http`.
- [x] Exposed `fal.ai` models in `ytmix ui` (`Fine-tune` AI engine selector & Layer 0 selector) and `ytmix mcp` (`estimate_track_loop`, `generate_track_loop`).
- [x] Verified `FalQueueProvider` submit → status poll → download flow via `httptest.NewServer` in `TestFalQueueProviderHappyPath`.

#### Verification Plan

- `go test -v -run TestFalQueueProviderHappyPath ./internal/loopgen/...` — exit `0` (`PASS`, `0.01s`).

#### Phase Summary

Completed `FalQueueProvider` and wired multi-model selection across `ytmix ui` and `ytmix mcp`.

## Final Recap

Implemented the complete AI Seamless Looping `Track Visual` & `Mix Backdrop` + Beat-Synced Motion architecture across all 4 waves with zero new external Go dependencies:
- **Pure-Go BPM & Loop Engine (`internal/render`):** `bpm.go`, `loop.go`, and `segments.go` beat-reactive support (`30 fps` uniform concat, `xfade` seam repair, zero-cost periodic local animation).
- **Pure-Go BYOK Leaf Package (`internal/loopgen`):** `GeminiOmniProvider` (`gemini-omni-1.2-flash`), `FalQueueProvider` (`MiniMax H3 Max`, `Kling V3`, `Seedance 2.5`, `Wan 3.0`, `Luma Ray 2`), `os.OpenRoot` content-addressed cache, and `0600` credential resolver with strict secret redaction.
- **Editorial Mix Studio UI (`internal/ui`):** Option 3 Bottom Dock inside `01 Tracks & Sequence` (zero new top-level tabs), Layer 0 `Animate Loop` inside `02 Background Visual`, and loopback-only `/api/providers`.
- **MCP Integration (`internal/mcp`, `cmd/ytmix`):** `estimate_track_loop` and `generate_track_loop` tools ready for Antigravity and external agents.

## Deployment Plan

Standard PR merge into `main` after GitHub Actions CI (`Format, Vet & Lint` including `golangci-lint`, `Build & Unit Tests` on Ubuntu + Windows, `FFmpeg E2E Pipeline`, and `CodeQL` / `govulncheck`) passes cleanly. Zero database migrations or breaking CLI changes; `--track-media` and loop generation remain opt-in with zero regression to existing Paths A–D.
