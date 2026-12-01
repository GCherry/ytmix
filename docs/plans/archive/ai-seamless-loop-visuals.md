# AI Seamless Looping Track Visuals & Beat-Synced Motion

**Origin:** Nov 29, 2026 — Issue [#66](https://github.com/GCherry/ytmix/issues/66) and research report [`docs/research/ai-seamless-loop-visuals.md`](../research/ai-seamless-loop-visuals.md)

Implement seamless 3–10s animated looping visuals for both per-`Track` `Track Visual`s (Layer 1) and Mix-wide `Background Visual` / `Mix Backdrop` (Layer 0), combining zero-cost local Beat-Synced motion + FFmpeg `xfade` seam repair with BYOK Google Gemini Omni 1.2 Flash (`GEMINI_API_KEY`) in Wave 1 and `fal.ai` (`FAL_KEY`) in Wave 2, surfaced in `ytmix ui` via Option 3 (Bottom Dock inside `01 Tracks & Sequence` + `Animate Loop` inside `02 Background Visual`), CLI, and `ytmix mcp`.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `ytmix` (`/home/antigravity/GCherry/ytmix` or local checkout) — read `AGENTS.md` and `.golangci.yml` before building or testing.

**Branch:** `feature/ai-seamless-loop-visuals` off `main` (`fc19f5c`).

**Domain docs:** [`GLOSSARY.md`](../../GLOSSARY.md), [`docs/adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md`](../adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md), [`docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`](../adr/0002-embedded-http-ui-and-sse-telemetry.md), [`docs/adr/0004-per-track-media-segment-concat.md`](../adr/0004-per-track-media-segment-concat.md), [`docs/research/ai-seamless-loop-visuals.md`](../research/ai-seamless-loop-visuals.md).

**Related skills:** `tdd` (unit & FFmpeg integration tests), `code-review` (pre-merge Standards + Spec review), `diagnosing-bugs` (FFmpeg filtergraph or provider HTTP failures).

## Open Questions

None.

### Resolved

| # | Question | Resolution |
|---|---|---|
| Q1 | Non-square image fit inside fixed square Art Card | Resolved Nov 29, 2026 08:11:03 PM EST — User locked **A: Cover** (center-crop edge-to-edge inside fixed square Art Card with zero bars; square images uncropped). |
| R1 | Wave 1 provider scope (direct API vs. aggregator) | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Local `$0.00` Beat-Motion + Reference Video Seam Repair + Google Gemini Omni 1.2 Flash (`GEMINI_API_KEY`) in Wave 1; add `fal.ai` (`FAL_KEY`) in Wave 2. |
| R2 | Target visual layers (`Track Visual` vs. `Background Visual` / `Mix Backdrop`) | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Both — per-`Track` `Track Visual` loops in `01 Tracks & Sequence` (Bottom Dock) plus `Animate Loop` for Layer 0 `Mix Backdrop` in `02 Background Visual`. |
| R3 | Default `Follow Track Beat` toggle behavior | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Default **On** when BPM detection confidence is high (with one-click toggle off). |
| R4 | UI/UX layout & primary workflow | Resolved Nov 29, 2026 05:09:45 AM PST — User locked: Option 3 (Bottom Dock inside `01 Tracks & Sequence`, no 4th tab), static image-to-animated loop + reference video upload + collapsible `Fine-tune` drawer. |
| R5 | BPM high-confidence calibration (`0.35` threshold) & power-of-2 bar snapping | Resolved Nov 29, 2026 07:40:08 AM PST — Calibrated in `internal/render/bpm.go` and verified across 84 BPM, 120 BPM, and beatless ambient drone PCM fixtures in `internal/render/bpm_test.go`. |
| R6 | Gemini Omni 1.2 Flash & `fal.ai` Queue API contracts | Resolved Nov 29, 2026 (post-review) — Aligned `internal/loopgen/gemini.go` to official Google Interactions API (`POST /v1beta/interactions` + `GET /v1beta/interactions/{id}`, `duration: "<N>s"`, two-image keyframe interpolation, same-host `x-goog-api-key` guard) and `internal/loopgen/fal.go` (`video_url`, `audio_url`, model-appropriate `duration`, same-host auth guard), verified via `httptest.NewServer`. Live billed API smoke tests require a user-funded key outside CI. |

## Decisions (confirmed)

| Topic | Decision |
|---|---|
| Package boundary (`internal/loopgen`) | Zero-internal-import leaf package (`net/http`, `crypto/sha256`, Go stdlib only — zero new `go.mod` / `depguard` entries). No preemptive producer-side interface (`AGENTS.md`); orchestration lives in `internal/mixer/loop.go`. |
| Normalization contract | All generated or seam-repaired loops probe actual clip duration & frame count via `ffprobe`, apply `setpts` retiming **before** `fps=30`, and normalize to video-only (`-an`), `1920x1080`, `30 fps`, `yuv420p`, BT.709, `-video_track_timescale 90000` H.264 `.mp4` so they drop directly into `Path A`, `Path B`, and `ADR-0004` segmented `concat -c:v copy`. |
| Uniform segmented FPS (`ADR-0004`) | `ResolveSegmentedFPS` returns `30 fps` whenever any `Track` segment or Layer 0 uses a generated/animated loop or Beat-Reactive motion, preventing VFR/timebase drift across `concat`. |
| Credential hygiene, billing & loopback isolation (`ADR-0002`) | Env vars (`YTMIX_GEMINI_API_KEY` / `GEMINI_API_KEY`, `YTMIX_FAL_KEY` / `FAL_KEY`) take precedence over optional `0600` user config outside the repo (`$XDG_CONFIG_HOME/ytmix/providers.json`). `/api/providers`, local fallback reads, and paid cloud loop generation (`gemini`/`fal`) are strictly loopback-only (`403` on non-loopback `--host 0.0.0.0`), same-origin checked, spend-confirmation gated (`confirmCostUsd` / `--loop-max-cost`), and never echo secrets. |
| Content-addressed LRU loop cache | Store generated loops under `os.UserCacheDir()/ytmix/loops/<sha256>/` (`loop.mp4` + `meta.json`), confined via `os.OpenRoot` (`ADR-0002`) with a `2 GiB` LRU eviction cap (`DefaultMaxCacheBytes`), keyed on source/ref/audio hashes + parameters so re-renders never re-bill unchanged loops. |
| UI layout (`ytmix ui`) | Option 3 — Bottom `Track Visual` & Loop Dock inside `01 Tracks & Sequence` (event-driven sync via `renderAll()`, framing pills, `Loop`/BPM Track row badges, async SSE progress) + `Animate Loop` inside `02 Background Visual` wired live into Stage Preview and `/api/render` (`useBackdropLoop`). Offline system fonts only (`ADR-0002`). |

## Grill

**Recorded:** Nov 29, 2026 06:38:00 AM PST

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|---|---|---|
| G1 | Critical | Enforce loopback-only (`403` on non-loopback), same-origin checks, `http.MaxBytesReader`, `os.OpenRoot` cache I/O, server-side spend confirmation, and strict secret redaction per `ADR-0002`. | `internal/loopgen/credentials.go`, `internal/loopgen/cache.go`, `internal/mixer/loop.go`, `internal/ui/handlers_loop.go` |
| G2 | Critical | Enforce `ResolveSegmentedFPS` = `30 fps` for animated/beat-reactive segments (`ADR-0004`). | `internal/render/segments.go` |
| G3 | Critical | Keep `internal/loopgen` a strict zero-internal-import leaf package with zero new `go.mod` dependencies and no preemptive interfaces (`AGENTS.md`, `.golangci.yml` `depguard`). | `internal/loopgen/*` |
| G4 | Low-risk | Reuse existing `internal/render/viz_fft.go` radix-2 FFT / spectral-flux math for pure-Go BPM detection and keep pure FFmpeg filtergraph builders separate from `os/exec`. | `internal/render/bpm.go`, `internal/render/loop.go` |
| G5 | Low-risk | Enforce canonical `GLOSSARY.md` terms across all UI labels, CLI flags, MCP schemas, specs, and tests. | All Waves |

## Wave 0: Plan Approval & Branch Setup <!-- serial -->

**Triggered by:** User — Nov 29, 2026 07:35:20 AM PST

### Phase 0: Approve Plan & Prepare Implementation Branch

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Nov 29, 2026 07:35:20 AM PST

- [x] Merge PR #67 (`research/issue-66-ai-loop-visuals` → `main`) closing research Issue #66.
- [x] User approves this plan and confirms Wave 1 start.
- [x] Create implementation branch `feature/ai-seamless-loop-visuals` off updated `main` (`fc19f5c`).

#### Verification Plan

- `gh pr merge 67 --squash --delete-branch --match-head-commit d9e7b47db74b324c21ee9517f9616a15b2f65e1c` (exit `0`, Issue #66 `CLOSED`).
- Baseline `go test ./...` exited `0` across all 8 baseline packages on Go `1.27.4`.

#### Phase Summary

Merged PR #67 (`fc19f5c`), deleted merged branch, verified Issue #66 closed, created `feature/ai-seamless-loop-visuals`, and confirmed clean baseline test pass.

## Wave 1: Local `$0.00` Beat-Motion, BPM Detection & Loop Seam Repair <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 07:36:30 AM PST

### Phase 1A: Pure-Go BPM & Beat-Phase Detector

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:36:30 AM PST

- [x] Added pure-Go `DetectTrackBPM` & `DetectBPMFromPCM` in `internal/render/bpm.go` reusing `viz_fft.go`'s `newAudioAnalyzer` & `readStereoF32Frame`.
- [x] Implemented power-of-2 musical-bar `SnapLoopDuration` (`4, 8, 16, 32` beats within `[3.0, 10.0]`s).
- [x] Calibrated `HighConfidence` (`>= 0.35`) and verified against synthetic 84 BPM, 120 BPM, and beatless ambient drone PCM fixtures in `internal/render/bpm_test.go`.

#### Verification Plan

- `go test -v -run "TestDetectBPMFromPCM|TestSnapLoopDuration" ./internal/render/...` — exit `0` (`PASS`).

#### Phase Summary

Implemented zero-CGo BPM/beat-phase estimator and power-of-2 bar duration snapping in `internal/render/bpm.go` with full unit coverage.

### Phase 1B & 1C: FFmpeg Loop Normalization, `xfade` Seam Repair, Local `$0.00` Animated Loops & Segmented Beat-Reactive Support

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:37:00 AM PST

- [x] Added pure filtergraph builders (`BuildLoopNormalizeArgs` with `setpts` before `fps=30`, `BuildLocalAnimateLoopArgs`, `BuildBeatPulseFilter`, `BuildAudioExcerptArgs`) and runners in `internal/render/loop.go`.
- [x] Extended `Layer0Spec` and `TrackSegmentSpec` with `BeatReactive`, `TrackBPM`, and `MotionSubtlety` (wired end-to-end through `internal/mixer`, `internal/ui`, and CLI `--beat-reactive`), updated `ResolveSegmentedFPS` (`30 fps`), and verified Layer 0 fallback pulse in `internal/render/segments.go`.
- [x] Verified real FFmpeg 6.1.1 generation + `xfade` seam repair + segmented animated-loop/beat-reactive Mix E2E (`TestLocalAnimateAndNormalizeLoopFFmpegIntegration`, `TestE2ESegmentedAnimatedLoopAndBeatReactive`).

#### Verification Plan

- `go test -v -run "TestBuildLoopNormalizeArgs|TestBuildAudioExcerptArgs|TestBuildSegmentArgsLayer0BeatReactive|TestBuildLocalAnimateLoopArgs|TestBuildBeatPulseFilter|TestLocalAnimateAndNormalizeLoopFFmpegIntegration" ./internal/render/...` — exit `0` (`PASS`).
- `go test -v -run TestE2ESegmentedAnimatedLoopAndBeatReactive ./internal/mixer/...` — exit `0` (`PASS`, `11.02s`, `1920x1080`, `30 fps`, `bt709`).

#### Phase Summary

Shipped deterministic FFmpeg loop normalization (probing real clip duration & frame count with `setpts` before `fps`), head-tail `xfade` seam repair, zero-cost local periodic sinusoidal animation, and end-to-end wired `ADR-0004` uniform-30fps Beat-Reactive segment rendering.

## Wave 2: Pure-Go `internal/loopgen` BYOK Engine (Gemini Omni 1.2 Flash + LRU Cache) <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 07:40:20 AM PST

### Phase 2A & 2B: Leaf Package `internal/loopgen`, LRU Cache, Credentials & Gemini Interactions API

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:40:20 AM PST

- [x] Created zero-internal-import leaf package `internal/loopgen` (Go stdlib only — zero new `go.mod` deps, no preemptive interfaces).
- [x] Implemented `os.OpenRoot`-confined LRU content-addressed `Cache` (`DefaultMaxCacheBytes = 2 GiB`), `0600` credential resolver + `RedactSecrets`, unified `EstimateCost`, and subtle-motion prompt scaffolding.
- [x] Implemented `GeminiOmniProvider` targeting official Google Interactions API (`POST /v1beta/interactions` + `GET /v1beta/interactions/{id}`, `gemini-omni-1.2-flash`, `duration: "<N>s"`, two-image first/last-frame lock, same-host `x-goog-api-key` download guard) with `httptest.NewServer` coverage.

#### Verification Plan

- `go test -v ./internal/loopgen/... && go vet ./internal/loopgen/...` — exit `0` (`PASS`).

#### Phase Summary

Built pure-Go leaf package `internal/loopgen` with LRU content-addressed caching, loopback-safe `0600` credential management, secret redaction, and Interactions API `GeminiOmniProvider`.

## Wave 3: `ytmix ui` (Option 3 Bottom Dock + Layer 0), CLI Flags, `ytmix mcp` & Spec Sync <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 07:42:00 AM PST

### Phase 3A & 3B: Shared Mixer Orchestration, Studio UI, CLI Flags, MCP Tools & Docs Sync

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:42:00 AM PST

- [x] Centralized loop estimation, caching, `ffprobe` real clip duration/frame-count probing, spend confirmation (`ConfirmCostUSD`), and Tier 3 audio-excerpt slicing in `internal/mixer/loop.go`.
- [x] Wired Phase 3B CLI flags (`--animate-loops`, `--beat-reactive`, `--motion-subtlety`, `--loop-provider`, `--loop-model`, `--loop-duration`, `--loop-prompt`, `--loop-max-cost`) in `cmd/ytmix/main.go` and `internal/mixer/mixer.go`.
- [x] Hardened `internal/ui/handlers_loop.go` (`ADR-0002` loopback `403` on `/api/providers`, paid providers, and local fallback reads; `http.MaxBytesReader`; `?async=1` SSE job streaming via `/api/loop-jobs/{id}/events`) and wired `useBackdropLoop` + per-Track `BeatReactive`/`TrackBPM` into `internal/ui/handlers_render.go`.
- [x] Fixed `internal/ui/assets/{index.html,app.js}` (`selectedTrackIdx`, `previewSrc`, auto `perTrackEnabled`, event-driven `renderAll()` sync without polling, Bottom Dock framing pills, Track row `Loop`/BPM badges, Layer 0 backdrop preview/render, pre-flight spend confirmation, SSE progress).
- [x] Refactored `internal/mcp/loop.go` (`estimate_track_loop`, `generate_track_loop`) onto `mixer.EstimateLoop` / `mixer.GenerateLoop`.
- [x] Updated `docs/specs/ytmix_technical_specification.md`, `AGENTS.md`, and `GLOSSARY.md`.

#### Verification Plan

- `node --check internal/ui/assets/app.js` — exit `0`.
- `go test ./internal/ui/... ./internal/mcp/... ./cmd/ytmix/... ./internal/mixer/...` — exit `0`.

#### Phase Summary

Delivered shared `internal/mixer` loop orchestration, end-to-end wired Studio UI Option 3 Bottom Dock & Layer 0 Mix Backdrop loop, CLI flags, MCP tools, security/billing guardrails, and synced technical specification, `AGENTS.md`, and `GLOSSARY.md`.

## Wave 4: Wave 2 Provider Expansion — `fal.ai` Queue API & Tier 3 Audio Excerpts <!-- serial -->

**Triggered by:** Agent — Nov 29, 2026 07:41:00 AM PST

### Phase 4A: `FalQueueProvider` (`FAL_KEY`), `video_url` Reference & Tier 3 Audio-Excerpt Slicing

Status: Complete
**Triggered by:** Agent — Nov 29, 2026 07:41:00 AM PST

- [x] Implemented `FalQueueProvider` in `internal/loopgen/fal.go` supporting `MiniMax H3 Max`, `Kling V3/4.0`, `Seedance 2.5`, `Wan 3.0`, and `Luma Ray 2` (`loop: true`), serializing `image_url`, `end_image_url`, `video_url` (`RefVideoBytes`), and `audio_url` (`RefAudioBytes`) with same-origin auth guards.
- [x] Added opt-in Tier 3 audio-excerpt slicing (`render.ExtractAudioExcerpt` orchestrated in `mixer.GenerateLoop` when `IncludeAudioRef` is set).
- [x] Exposed `fal.ai` models in `ytmix ui`, CLI `--loop-provider fal`, and `ytmix mcp`.
- [x] Verified `FalQueueProvider` submit → status poll → download flow and `video_url`/`audio_url` serialization via `httptest.NewServer` in `TestFalQueueProviderHappyPath`.

#### Verification Plan

- `go test -v -run TestFalQueueProviderHappyPath ./internal/loopgen/...` — exit `0` (`PASS`).

#### Phase Summary

Completed `FalQueueProvider` (including `video_url` & Tier 3 audio-excerpt slicing) and wired multi-model selection across CLI, `ytmix ui`, and `ytmix mcp`.

## Wave 5: Art Card Square Framing, Local Beat-Motion Production Wiring & Prototype Pulsing Glow

Status: Complete
**Triggered by:** User triage on `feature/ai-seamless-loop-visuals` (`5afbdf4`) — Nov 29, 2026

### Context / Triaged Root Causes (verified at `5afbdf4`)

1. **Master Bug (`GenerateLocalBeatMotionLoop` dead code in production):** `cmd/ytmix/main.go:599` and `internal/ui/server.go:124-125` set `Runner = mixer.ExecCommandRunner` (non-nil); `internal/ui/handlers_loop.go:684` and `internal/mcp/loop.go:186` pass it to `mixer.GenerateLoop`; `internal/mixer/loop.go:291` (`if opts.Runner == nil`) and `internal/render/loop.go:390` (`if opts.Runner == nil || opts.FramePipeRunner != nil`) both miss, falling through to `BuildLocalAnimateLoopArgs` (`zoompan`), which ignores `EffectStyle` (`warm-glow`, `rain-mist`, `ambient-drift`, `micro-parallax`) and forces `1920x1080` with `#0b0c0e` pillarboxes.
2. **Secondary Bug (Style re-generation fallback):** `internal/ui/handlers_loop.go:382-440` overwrites `sessionTrackMedia.filePath` with `loop_<trackId>.mp4` (`mediaKind: video`), so re-generating without re-uploading feeds the video into `mixer/loop.go:264` → `render.NormalizeLoop`, ignoring `EffectStyle` and cropping to `1920x1080`. Also `loopState.refFile` (`internal/ui/assets/app.js:3464`) is global rather than per-track, and `setStageMediaSlot` (`app.js:1465-1468`) does not call `vidEl.load()` / `vidEl.play()`.
3. **Art Card Square Geometry & Scaling Quality:** `.stage-l1-card` (`internal/ui/assets/styles.css:1856-1877`) uses `aspect-ratio: auto; height: 58%` instead of fixed `1 / 1` (`height: 64%`); `internal/render/segments.go:526-531` and `internal/render/viz_pipe.go:251-257` use a 16:9 box (`width*62/100` × `height*62/100`) without `:flags=lanczos`; `internal/render/loop_local.go:477-495` (`blitArtwork`) uses nearest-neighbor sampling (`int(sx+0.5)`) and `scaleCoverRGBA` (`loop_local.go:160-229`) uses 2×2 bilinear instead of Lanczos3.
4. **Prototype Pulsating Image + Border Glow:** `loop_local.go:330-331` beat zoom amplitude is ~0.25% at 40% subtlety vs. prototype's crisp `scale = 1.01 + pulse*0.024 + sin(rad)*0.008*subtlety` + warm inner radial bloom + pulsing outer border halo (`rgba(232,190,90, 0.14 + env*0.24)`, `shadowBlur: 32 + env*14`). Stage `.stage-l1-card` has a static black shadow and `segments.go` uses flat `pad=iw+16:ih+16:8:8:color=0x111316@0.85`.

### Tasks

- [x] Add `FramePipeRunner render.FramePipeRunner` to `mixer.LoopOptions`, `ui.Config`, and `mcp.LoopDeps` (defaulting to `render.ExecFramePipeRunner` in production) and route `local` static-image generation through `GenerateLocalBeatMotionLoop` whenever `FramePipeRunner != nil || Runner == nil`; persist `Width`/`Height` in `loopgen.CacheMetadata`.
- [x] Preserve `originalSourcePath` on `sessionTrackMedia` (`internal/ui/jobs.go`, `internal/ui/handlers_probe.go`, `internal/ui/handlers_loop.go`) so regenerating with a new `EffectStyle` always starts from the static image; key `loopState.refFiles` per `track.id` and call `vidEl.load(); vidEl.play().catch(() => {})` in `setStageMediaSlot` (`internal/ui/assets/app.js`).
- [x] Make Art Card a fixed centered square across `loop_local.go` (square `1080x1080` output), `styles.css` (`.stage-l1-card { height: 64%; aspect-ratio: 1 / 1; overflow: hidden; }`, `.stage-l1-card-media` `object-fit: cover`), `segments.go`, and `viz_pipe.go` (`cardSize := evenDim(height * 64 / 100)` with `:flags=lanczos` + Cover crop per `Q1 = A`).
- [x] Upgrade `loop_local.go` scaling quality: separable 2-pass Lanczos3 static resize (`scaleCoverRGBA`) + bilinear sub-pixel `blitArtwork` (replacing nearest-neighbor).
- [x] Match prototype's beat-synced pulsating image (`+2.4%` downbeat pop + inner bloom) and pulsing style-colored outer border glow in `loop_local.go`, Stage Preview (`app.js`/`styles.css`), and final segmented FFmpeg render (`segments.go`/`viz_pipe.go` via shared `buildArtCardFilter`).
- [x] Add integration tests in `internal/ui/handlers_loop_test.go`, `internal/mixer/loop_test.go`, and `internal/render/loop_local_test.go` verifying distinct rendered frames per style, square Art Card dimensions, and re-generation from preserved static source; verify with real `ffmpeg`/`ffprobe` check.

#### Verification Plan

- `gofmt -l D:\CodingWorkspace\ytmix\ytmix` — exit `0` (empty output).
- `go -C D:\CodingWorkspace\ytmix\ytmix vet ./...` — exit `0`.
- `node --check D:\CodingWorkspace\ytmix\ytmix\internal\ui\assets\app.js` — exit `0`.
- `golangci-lint run` (v2.15.0) — exit `0` (`0 issues`).
- `go -C D:\CodingWorkspace\ytmix\ytmix test ./...` — exit `0` across all 9 packages (`cmd/ytmix`, `internal/audio`, `internal/loopgen`, `internal/mcp`, `internal/mixer`, `internal/probe`, `internal/render`, `internal/subtitle`, `internal/ui`).
- `go -C D:\CodingWorkspace\ytmix\ytmix build -o NUL ./cmd/ytmix` — exit `0`.
- Real `ffmpeg`/`ffprobe` verification (`TestGenerateLoopArtCardSquareRealFFmpeg` in `internal/mixer/loop_test.go`) — exit `0`, verified `1080x1080`, `30/1` fps, `yuv420p`, `bt709`, and distinct rendered MP4 output across all 4 styles (`warm-glow`, `rain-mist`, `ambient-drift`, `micro-parallax`).

#### Phase Summary

Wired `FramePipeRunner` across `mixer`, `ui`, `mcp`, and `cmd/ytmix` so production `$0.00` local loop generation runs `GenerateLocalBeatMotionLoop` instead of `zoompan`, preserved `originalSourcePath` + per-track `refFiles` + `<video>` `load()`/`play()` reload for multi-style regeneration, locked Art Card geometry to a centered `1:1` square (`1080x1080` Cover per `Q1 = A`), upgraded `loop_local.go` to separable Lanczos3 + bilinear sub-pixel `blitArtwork`, and matched the prototype's `+2.4%` beat pulse and style-colored border halo across `loop_local.go`, Stage Preview, and segmented FFmpeg rendering.

## Final Recap

Implemented and review-hardened the AI Seamless Looping `Track Visual` & `Mix Backdrop` + Beat-Synced Motion architecture across all 5 waves with zero new external Go dependencies:
- **Pure-Go BPM & Loop Engine (`internal/render`):** `bpm.go`, `loop.go` (`setpts` before `fps=30`, `xfade` seam repair, periodic `$0.00` local animation, Tier 3 audio excerpt slicing), `loop_local.go` (Lanczos3 + bilinear sub-pixel `blitArtwork`, fixed square `1080x1080` Cover Art Card, prototype-matched `+2.4%` beat pulse and 4-style outer/inner border glow), and `segments.go`/`viz_pipe.go` (uniform `30 fps`, square `64%` Lanczos Cover Art Card via `buildArtCardFilter`, Layer 0 & Layer 1 beat pulse).
- **Shared Orchestration & CLI (`internal/mixer`, `cmd/ytmix`):** `mixer/loop.go` (`FramePipeRunner` production wiring, `ffprobe` real clip duration/frame count, spend confirmation gate, LRU cache lookup/store preserving `Width`/`Height`), `mixer.go` (`--animate-loops`, `--beat-reactive`, `--motion-subtlety`, `--loop-*` flags), and real FFmpeg E2E (`TestE2ESegmentedAnimatedLoopAndBeatReactive`, `TestGenerateLoopArtCardSquareRealFFmpeg`).
- **Pure-Go BYOK Leaf Package (`internal/loopgen`):** Interactions API `GeminiOmniProvider`, `FalQueueProvider`, `os.OpenRoot` LRU cache (`2 GiB`, with `Width`/`Height` metadata), and `0600` credential resolver with secret redaction.
- **Editorial Mix Studio UI & MCP (`internal/ui`, `internal/mcp`):** Event-driven Option 3 Bottom Dock with framing pills, preserved `originalSourcePath` + per-track `refFiles`, `<video>` reload + style-colored Stage Preview glow, SSE progress, wired Layer 0 `Mix Backdrop` loop preview/render, `ADR-0002` loopback isolation on credentials & paid providers, and thin MCP tools (`FramePipeRunner` wired).

## Deployment Plan

Standard PR merge into `main` after GitHub Actions CI (`Format, Vet & Lint` including `golangci-lint`, `Build & Unit Tests` on Ubuntu + Windows, `FFmpeg E2E Pipeline`, and `CodeQL` / `govulncheck`) passes cleanly and human merge approval is given. Note: live billed Gemini Omni / `fal.ai` smoke tests require user-supplied funded keys outside CI.
