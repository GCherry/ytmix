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

**Branch:** `feature/ai-seamless-loop-visuals` off `main` (create after PR #67 merges, or use `.worktrees/feature-ai-seamless-loop-visuals` if parallel work is active).

**Domain docs:** [`GLOSSARY.md`](../../GLOSSARY.md), [`docs/adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md`](../adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md), [`docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`](../adr/0002-embedded-http-ui-and-sse-telemetry.md), [`docs/adr/0004-per-track-media-segment-concat.md`](../adr/0004-per-track-media-segment-concat.md), [`docs/research/ai-seamless-loop-visuals.md`](../research/ai-seamless-loop-visuals.md).

**Related skills:** `tdd` (unit & FFmpeg integration tests), `code-review` (pre-merge Standards + Spec review), `diagnosing-bugs` (FFmpeg filtergraph or provider HTTP failures).

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| 1 | Exact Gemini Omni 1.2 Flash (`gemini-omni-1.2-flash`) Interactions API JSON request/response field names for `first_frame` + `last_frame` interpolation and async polling status states at implementation time | Agent | Phase 2A | No |
| 2 | Exact BPM confidence threshold calibration (e.g., autocorrelation peak-to-median ratio `>= 0.35`) across ambient/beatless Tracks vs. percussive lo-fi/house Tracks so `Follow Track Beat` auto-enables cleanly without false positives | Agent | Phase 1A | No |
| 3 | Exact `fal.ai` Queue API model slugs and pricing tables for `MiniMax H3 Max`, `Kling V3/4.0`, and `Seedance 2.5` when Wave 4 begins | Agent | Phase 4A | No |

### Resolved

| # | Question | Resolution |
|---|---|---|
| R1 | Wave 1 provider scope (direct API vs. aggregator) | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Local `$0.00` Beat-Motion + Reference Video Seam Repair + Google Gemini Omni 1.2 Flash (`GEMINI_API_KEY`) in Wave 1; add `fal.ai` (`FAL_KEY`) in Wave 2. |
| R2 | Target visual layers (`Track Visual` vs. `Background Visual` / `Mix Backdrop`) | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Both — per-`Track` `Track Visual` loops in `01 Tracks & Sequence` (Bottom Dock) plus `Animate Loop` for Layer 0 `Mix Backdrop` in `02 Background Visual`. |
| R3 | Default `Follow Track Beat` toggle behavior | Resolved Nov 29, 2026 06:36:18 AM PST — User locked: Default **On** when BPM detection confidence is high (with one-click toggle off). |
| R4 | UI/UX layout & primary workflow | Resolved Nov 29, 2026 05:09:45 AM PST — User locked: Option 3 (Bottom Dock inside `01 Tracks & Sequence`, no 4th tab), static image-to-animated loop + reference video upload + collapsible `Fine-tune` drawer. |

## Decisions (confirmed)

| Topic | Decision |
|---|---|
| Package boundary (`internal/loopgen`) | New zero-internal-import leaf package (`net/http`, `crypto/sha256`, Go stdlib only — zero new `go.mod` / `depguard` entries). Define `Provider` interface only at the `internal/loopgen` consumer/dispatcher boundary. |
| Normalization contract | All generated or seam-repaired loops normalize to video-only (`-an`), `1920x1080`, `30 fps`, `yuv420p`, BT.709, `-video_track_timescale 90000` H.264 `.mp4` so they drop directly into `Path A`, `Path B`, and `ADR-0004` segmented `concat -c:v copy`. |
| Uniform segmented FPS (`ADR-0004`) | `ResolveSegmentedFPS` returns `30 fps` whenever any `Track` segment uses a generated/animated loop or Beat-Reactive motion, preventing VFR/timebase drift across `concat`. |
| Audio-synced beat alignment (`ADR-0004`) | Tier 2 Beat-Reactive modulation reads audio envelopes from `merged_audio.m4a` sliced at `-ss <StartSec> -t <SlotDuration>` so beat pulses remain phase-locked after `Loudness Normalization` and `Crossfade`. |
| Credential hygiene & loopback isolation (`ADR-0002`) | Env vars (`YTMIX_GEMINI_API_KEY` / `GEMINI_API_KEY`, `YTMIX_FAL_KEY` / `FAL_KEY`) take precedence over optional `0600` user config outside the repo (`$XDG_CONFIG_HOME/ytmix/providers.json`). Reading/writing provider keys via `ytmix ui` is strictly loopback-only (`403` on non-loopback `--host 0.0.0.0`), same-origin checked, and keys are never written to `track_media_manifest.json`, `#cli-preview`, or SSE logs. |
| Content-addressed loop cache | Store generated loops under `os.UserCacheDir()/ytmix/loops/<sha256>/` (`loop.mp4` + `meta.json`), accessed via `os.OpenRoot` (`ADR-0002`), keyed on `sha256(sourceBytes + refVideoBytes + prompt + provider + model + duration + motionLevel + seamConfig)` so re-renders never re-bill unchanged loops. |
| Pre-flight cost guard | Every paid provider generation request exposes an estimated USD cost before dispatch and requires explicit confirmation / spend-cap check; Local Beat-Motion always displays `$0.00` and works with zero API keys configured. |
| UI layout (`ytmix ui`) | Option 3 — Bottom `Track Visual` & Loop Dock inside `01 Tracks & Sequence` (no 4th tab, fixed-height Track table rows, `Fullscreen` / `Art Card` / `L0 Only` framing, collapsible `Fine-tune` drawer) + `Animate Loop` controls inside `02 Background Visual` (Layer 0 `Mix Backdrop`). Offline system fonts only (`ADR-0002`). |
| Default Beat-Sync | `Follow Track Beat` defaults **On** when BPM confidence exceeds the calibrated threshold, and **Off** (with a subtle "Free-run" label) on ambient/beatless Tracks; always toggleable per `Track`. |
| Wave 1 vs. Wave 2 providers | Wave 1 ships Local `$0.00` Beat-Motion + Reference Video Seam Repair + Google Gemini Omni 1.2 Flash (`GEMINI_API_KEY`). Wave 2 (Wave 4 in this plan) adds `fal.ai` Queue API (`FAL_KEY`) + opt-in Tier 3 audio-conditioned AI. |

## Grill

**Recorded:** Nov 29, 2026 06:38:00 AM PST

### Design tree

```text
AI Seamless Looping Visuals & Beat-Synced Motion
├── 1. Acyclic package graph & zero-CGo compliance (AGENTS.md, .golangci.yml)
│   ├── Where does BPM detection live? → Pure-Go helper in internal/audio or internal/render reusing viz_fft.go onset math (no circular imports)
│   ├── Where do BYOK HTTP clients & cache live? → New leaf package internal/loopgen (stdlib net/http + crypto/sha256 only)
│   └── Do we need new go.mod deps? → No (strict depguard allowlist stays untouched)
├── 2. Rendering Path & ADR-0004 compatibility
│   ├── Stream parameters for -c:v copy concat → 1920x1080, 30 fps, yuv420p, BT.709, -an, timescale 90000
│   ├── Beat-Sync drift under --normalize / --crossfade → Slice merged_audio.m4a per Track slot (not raw .mp3)
│   └── Layer 0 Mix Backdrop + Layer 1 Track Visual → Both accept normalized loop .mp4 outputs seamlessly
├── 3. Security & Credential Isolation (ADR-0002)
│   ├── LAN exposure (--host 0.0.0.0) → 403 on provider key config/read endpoints & local cache path leaks
│   ├── Secret redaction → Strip API keys from manifest JSON, CLI preview, SSE telemetry, and HTTP error bodies
│   └── File I/O safety → os.OpenRoot confinement for cache and session uploads
└── 4. Glossary & Domain Discipline (GLOSSARY.md)
    └── Use Track, Track Visual, Background Visual, Mix Backdrop, Art Card, Mix, Crossfade, Loudness Normalization, Rendering Path (zero _Avoid_ terms)
```

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|---|---|---|
| G1 | Critical | Enforce loopback-only (`403` on non-loopback), same-origin checks, `os.OpenRoot` cache I/O, and strict secret redaction across manifests, CLI previews, SSE logs, and error messages per `ADR-0002`. | Decisions (confirmed), Phase 2A, Phase 3A |
| G2 | Critical | Enforce `ResolveSegmentedFPS` = `30 fps` for animated/beat-reactive segments and slice `merged_audio.m4a` per Track slot for Tier 2 Beat-Reactive modulation so `Loudness Normalization` and `Crossfade` never desync beat pulses (`ADR-0004`). | Decisions (confirmed), Phase 1B, Phase 1C |
| G3 | Critical | Keep `internal/loopgen` a strict zero-internal-import leaf package with zero new `go.mod` dependencies (`AGENTS.md`, `.golangci.yml` `depguard`) and avoid `pkg/`/`utils/` packages. | Decisions (confirmed), Phase 2A |
| G4 | Low-risk | Reuse existing `internal/render/viz_fft.go` radix-2 FFT / spectral-flux math for pure-Go BPM detection rather than duplicating FFT code, and keep pure FFmpeg filtergraph builders separate from `os/exec` for table-driven unit tests (`AGENTS.md`). | Phase 1A, Phase 1B |
| G5 | Low-risk | Enforce canonical `GLOSSARY.md` terms (`Track`, `Track Visual`, `Background Visual`, `Mix Backdrop`, `Art Card`, `Mix`, `Rendering Path`) across all new flags, UI labels, MCP schemas, and tests. | All Waves |

### Remaining (Other → Open Questions)

None — all product preferences were locked by the user before plan creation; only irreducible runtime/API unknowns remain in **Open Questions** (`Blocking? No`).

## Parallel Execution

| Wave | Phases | Parallel? | Agent count | Gate |
|------|--------|-----------|-------------|------|
| **0** | 0 | No | 1 | User approves `docs/plans/ai-seamless-loop-visuals.md` |
| **1** | 1A, 1B | **Yes** | 2 | After Wave 0; 1C runs after 1A + 1B |
| **1 (tail)** | 1C | No | 1 | After 1A + 1B complete |
| **2** | 2A, 2B | **Yes** | 2 | After Wave 0 (independent leaf package + cache) |
| **3** | 3A, 3B | **Yes** | 2 | After Waves 1 & 2 complete |
| **4** | 4A | No | 1 | After Wave 3 complete (Wave 2 provider expansion: `fal.ai`) |

## Wave 0: Plan Approval & Branch Setup <!-- serial -->

**Triggered by:** User — Nov 29, 2026 06:38:00 AM PST

### Phase 0: Approve Plan & Prepare Implementation Branch

Status: Not Started <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Nov 29, 2026 06:38:00 AM PST

- [ ] Merge PR #67 (`research/issue-66-ai-loop-visuals` → `main`) closing research Issue #66.
- [ ] User approves this plan (`docs/plans/ai-seamless-loop-visuals.md`) and confirms Wave 1 start.
- [ ] Create implementation branch `feature/ai-seamless-loop-visuals` off updated `main` (and open a tracking implementation issue referencing #66 if desired).

#### Verification Plan

- `git status` is clean on `feature/ai-seamless-loop-visuals` branched from `main` containing `docs/plans/ai-seamless-loop-visuals.md`.
- `go test ./...` passes on baseline `main` before edits begin.

#### Phase Summary

_(write when phase completes)_

## Wave 1: Local `$0.00` Beat-Motion, BPM Detection & Loop Seam Repair <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

### Phase 1A: Pure-Go BPM & Downbeat Detector

Status: Not Started
**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

- [ ] Add pure-Go BPM, downbeat offset, and confidence estimator (`BPMResult{BPM, DownbeatSec, Confidence, HighConfidence}`) reusing the 48 kHz PCM + radix-2 FFT / spectral-flux onset math from `internal/render/viz_fft.go` (or a clean leaf helper without introducing import cycles).
- [ ] Implement musical-bar loop duration snapping helper (`SnapLoopDuration(bpm float64, minSec, maxSec float64) (beats int, sec float64)`) snapping to 4, 8, or 16 beats within `[3.0, 10.0]` seconds.
- [ ] Calibrate `HighConfidence` threshold across synthetic click-track fixtures (e.g., 84 BPM, 120 BPM) and flat/ambient sine/noise fixtures (confirming `HighConfidence == false` on beatless audio).
- [ ] Expose BPM probe metadata cleanly through `internal/probe` / `internal/mixer` session state so `ytmix ui` can default `Follow Track Beat` to **On** when `HighConfidence == true`.

#### Verification Plan

- `go test -v ./internal/render/... ./internal/probe/... ./internal/mixer/...` passes table-driven unit tests verifying 84 BPM and 120 BPM synthetic tracks within `±1.5 BPM`, `HighConfidence == false` on ambient/flat audio, and `SnapLoopDuration` boundaries (`[3.0, 10.0]`s).
- Adjustable setting check: `minSec`/`maxSec` (`3.0`–`10.0`s) and `BPM` (`60`–`160`) tested at both ends and out-of-range clamped safely.

#### Phase Summary

_(write when phase completes)_

### Phase 1B: FFmpeg Loop Normalization, Terminal-Frame Drop & `xfade` Seam Repair

Status: Not Started
**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

- [ ] Add pure FFmpeg filtergraph builders in `internal/render/loop.go` (kept separate from `os/exec` per `AGENTS.md`):
  - Terminal duplicate-frame drop (`trim=end_frame=<N-1>,setpts=PTS-STARTPTS`) for frame-locked AI loops.
  - Configurable temporal overlap cross-dissolve (`0.35–0.50s` `xfade=transition=fade`) for uploaded reference videos and optional "Auto Seam Polish" on AI loops.
  - Gentle BPM-locked `setpts` retiming (clamped to safe speed delta range, e.g., `0.80x`–`1.25x`) + mandatory normalization to `1920x1080`, `30 fps`, `setsar=1`, `yuv420p`, BT.709, `-an`, `-video_track_timescale 90000`.
- [ ] Add `NormalizeLoop(ctx, opts)` runner executing the filtergraph via `os/exec` with hardware encoder selection (`h264_videotoolbox`, `h264_nvenc`, `libx264` fallback).
- [ ] Add table-driven unit tests for all filtergraph builders and synthetic `ffmpeg`/`ffprobe` tests asserting output stream is video-only (`-an`), `1920x1080`, `30 fps`, `yuv420p`, and matches expected post-`xfade` duration.

#### Verification Plan

- `go test -v ./internal/render/...` passes pure filtergraph tests and synthetic `ffmpeg`/`ffprobe` loop normalization tests.
- Adjustable settings tested at both ends: `overlapSec` (`0.0` disabled, `0.35`s, `0.50`s, clamped against short clips) and `targetDurationSec` (`3.0`s–`10.0`s).

#### Phase Summary

_(write when phase completes)_

### Phase 1C: Local `$0.00` Subtle Static-to-Animated & Tier 2 Beat-Reactive Segment Renderer

Status: Not Started
**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

- [ ] Add Local `$0.00` subtle static-to-animated generator in `internal/render/loop.go` (periodic sinusoidal micro-breathe zoom / subtle drift + optional ambient particle shimmer) producing mathematically seamless `1920x1080 30fps` loops with zero API keys.
- [ ] Integrate Tier 2 Beat-Reactive modulation (clamped micro-breathe scale `1.000x`–`1.022x`, subtle luminance lift `+3%`–`+9%`, damped `25ms` attack / `220ms` release envelope) into `internal/render/segments.go` reading segment-sliced `merged_audio.m4a` (`-ss <StartSec> -t <SlotDuration>` per `ADR-0004`).
- [ ] Update `ResolveSegmentedFPS` in `internal/render/segments.go` so any `Track` segment with an animated loop or Beat-Reactive motion selects `30 fps` uniformly across the `Mix`.
- [ ] Verify both Layer 1 (`Track Visual` in `Fullscreen` and `Art Card`) and Layer 0 (`Mix Backdrop` / `Background Visual`) accept normalized loops cleanly across `Path A`, `Path B`, and segmented concat.

#### Verification Plan

- `go test -v ./internal/render/... ./internal/mixer/...` passes unit & segmented render tests.
- Run synthetic `ffmpeg`/`ffprobe` E2E verification across `Path A`, `Path B`, `Path C`, and segmented per-`Track` animated loop (confirming `1920x1080`, `30 fps`, no stray audio streams, and accurate `timestamps.txt`).
- Adjustable settings tested at both ends: `MotionSubtlety` (`0`–`100%`, mapped to Whisper/Gentle/Atmospheric presets) and `FollowTrackBeat` (`true`/`false`).

#### Phase Summary

_(write when phase completes)_

## Wave 2: Pure-Go `internal/loopgen` BYOK Engine (Gemini Omni 1.2 Flash + Cache) <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

### Phase 2A: Leaf Package `internal/loopgen` Core, Cache & Credential Store

Status: Not Started
**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

- [ ] Create leaf package `internal/loopgen` (zero internal imports, stdlib only — verify `golangci-lint` `depguard` passes).
- [ ] Define `GenerateRequest`, `GenerateResult`, `CostEstimate`, `ProviderCapabilities`, and `Provider` interface at the orchestrator boundary.
- [ ] Implement content-addressed local loop cache under `os.UserCacheDir()/ytmix/loops/<sha256>/` (`loop.mp4` + `meta.json`) using `os.OpenRoot` (`ADR-0002`), keying on source media hashes + prompt + provider + model + duration + motion preset + seam options.
- [ ] Implement credential resolver (`YTMIX_GEMINI_API_KEY` / `GEMINI_API_KEY` env precedence over optional `0600` `$XDG_CONFIG_HOME/ytmix/providers.json`) with redaction helper ensuring keys never appear in errors, logs, or JSON metadata.
- [ ] Add subtle-motion prompt scaffolding builder (`Whisper`, `Gentle Cinemagraph`, `Atmospheric Drift`) enforcing locked-tripod, start==end return cues.

#### Verification Plan

- `go test -v ./internal/loopgen/...` passes cache hit/miss, hash determinism, `0600` config permission, and secret-redaction tests.
- `golangci-lint run` exits `0` confirming strict `depguard` allowlist and zero `gosec` findings.

#### Phase Summary

_(write when phase completes)_

### Phase 2B: Google Gemini Omni 1.2 Flash Provider (`GEMINI_API_KEY`)

Status: Not Started
**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

- [ ] Implement `GeminiOmniProvider` in `internal/loopgen/gemini.go` over stdlib `net/http` targeting `gemini-omni-1.2-flash` with:
  - Pre-flight `EstimateCost` (`720p` ~$0.07/s, `1080p` ~$0.104/s across `3–10s`).
  - Pre-scaling/framing static image to 16:9 and passing identical `first_frame` + `last_frame` (plus optional reference video input).
  - Async submit → poll (context-cancellable with progress callbacks) → download MP4 flow.
  - Strict error sanitization (never echo API keys or auth headers in returned errors).
- [ ] Write `httptest.NewServer` unit tests covering happy path (submit → pending → complete → download), rate-limit/4xx/5xx errors, context cancellation, and cache short-circuiting.

#### Verification Plan

- `go test -v ./internal/loopgen/...` passes all `httptest` mock server tests with zero network calls required.
- Adjustable settings tested at both ends: `DurationSec` (`3`–`10`s), `Resolution` (`720p`/`1080p`), and `LockStartEndFrame` (`true`/`false`).

#### Phase Summary

_(write when phase completes)_

## Wave 3: `ytmix ui` (Option 3 Bottom Dock + Layer 0), CLI & `ytmix mcp` Integration <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

### Phase 3A: `ytmix ui` Backend Loop APIs & Option 3 Studio UI

Status: Not Started
**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

- [ ] Add session-scoped HTTP endpoints in `internal/ui/`:
  - `POST /api/sessions/{sessionId}/tracks/{trackId}/loop/estimate` & `POST .../loop/generate` (async job with SSE progress events, returning cached/normalized loop preview URL and auto-attaching as the `Track`'s `Track Visual`).
  - `POST /api/sessions/{sessionId}/backdrop/loop/estimate` & `POST .../backdrop/loop/generate` for Layer 0 `Mix Backdrop` (`Background Visual`).
  - Loopback-only (`403` on non-loopback `--host 0.0.0.0`, same-origin checked per `ADR-0002`) provider status/key check endpoint (`GET`/`PUT /api/providers`, returning masked key status only — never raw secrets).
- [ ] Implement **Option 3 — Bottom `Track Visual` & Loop Dock** in `internal/ui/assets/` (`index.html`, `app.js`, `styles.css`):
  - Keep `01 Tracks & Sequence` and `02+03 Visuals & Overlays` (zero new top-level tabs) with slim fixed-height Track table rows showing `Fullscreen` | `Art Card` | `L0 Only` pills plus subtle `Loop` badge & BPM/sync subtitle.
  - Bottom inspector dock for the selected `Track`: `Static File` | `Animate Loop` switcher, `Fullscreen` | `Art Card` | `L0 Only` controls synced live with the 16:9 Stage Preview, Reference Image/Video dropzone (defaulting to embedded cover art/sidecar), subtle animation presets + 1-line prompt, `Follow Track Beat` toggle (defaulting **On** when BPM `HighConfidence` is true, showing e.g. `84 BPM · 8 beats = 5.71s`), pre-flight cost + `Generate Loop` button, and collapsible `▸ Fine-tune motion, loop seam & AI engine` drawer (Motion Subtlety %, 3–10s duration, engine selector, `Lock Start == End Frame`, `Auto Seam Polish (0.4s xfade)`).
- [ ] Mirror `Animate Loop` controls inside `02 Background Visual` for Layer 0 `Mix Backdrop` (using the same pre-flight cost, engine selector, and SSE progress flow).

#### Verification Plan

- `go test -v ./internal/ui/...` passes handler tests including loopback `403` isolation on `/api/providers`, same-origin checks, async SSE job lifecycle, and manifest redaction.
- Verify zero external network/font requests in `internal/ui/assets/*` (`ADR-0002`).

#### Phase Summary

_(write when phase completes)_

### Phase 3B: CLI Flags, `ytmix mcp` Tool & Technical Spec Sync

Status: Not Started
**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

- [ ] Wire optional CLI loop flags in `cmd/ytmix/main.go` and `internal/mixer` (preserving zero-regression default behavior when omitted; never printing API keys in CLI previews or logs).
- [ ] Add `generate_track_loop` (and `estimate_track_loop`) tools to `internal/mcp/` so Antigravity and external MCP agents can generate/normalize cached loops for Layer 1 `Track Visual` or Layer 0 `Mix Backdrop` and pass them directly into `plan_mix` / `start_render_job`.
- [ ] Update `docs/specs/ytmix_technical_specification.md` (and `GLOSSARY.md` only if a new canonical term is needed) to document the loop normalization pipeline, `internal/loopgen` leaf package, and new CLI/UI/MCP contracts.

#### Verification Plan

- `go test -v ./cmd/ytmix/... ./internal/mcp/... ./internal/mixer/...` passes all unit and schema tests.
- Full repo verification suite: `gofmt -l .`, `go vet ./...`, `golangci-lint run`, `go test ./...`, plus synthetic FFmpeg E2E across Paths A, B, C, and segmented animated loop.

#### Phase Summary

_(write when phase completes)_

## Wave 4: Wave 2 Provider Expansion — `fal.ai` Queue API & Tier 3 Audio-Guided AI <!-- serial -->

**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

### Phase 4A: `FalQueueProvider` (`FAL_KEY`) & Optional Audio-Guided Generation

Status: Not Started
**Triggered by:** Agent — Nov 29, 2026 06:38:00 AM PST

- [ ] Implement `FalQueueProvider` in `internal/loopgen/fal.go` over stdlib `net/http` (`https://queue.fal.run/<model_id>` submit → status poll → result download) supporting `MiniMax H3 Max`, `Kling V3/4.0`, `Seedance 2.5`, `Wan 3.0`, and `Luma Ray 2` (`loop: true`).
- [ ] Add opt-in Tier 3 audio-excerpt slicing (`ffmpeg -ss <t> -t 8` around peak steady-energy window) for audio-conditioned models (`Seedance 2.5` / `Hailuo 3.0`) with explicit cost warning.
- [ ] Expose `fal.ai` models in the `Fine-tune` AI engine selector (in both `01 Tracks & Sequence` Bottom Dock and `02 Background Visual`) and `ytmix mcp` `generate_track_loop`.

#### Verification Plan

- `go test -v ./internal/loopgen/... ./internal/ui/... ./internal/mcp/...` passes `httptest` mock tests for `FalQueueProvider` submit/poll/download, error sanitization, and audio-excerpt slicing.
- `gofmt -l . && go vet ./... && golangci-lint run && go test ./...` all exit `0`.

#### Phase Summary

_(write when phase completes)_

## Final Recap

_(write when all phases complete)_

## Deployment Plan

_(write when all phases complete)_
