# AI-Generated Seamless Looping Track Visuals & Beat-Synced Motion Research

**Issue:** [#66](https://github.com/GCherry/ytmix/issues/66)  
**Date:** Nov 28, 2026  
**Baseline Commit:** `ab4c674` (`main`)

---

## 1. Executive Summary

This report investigates how `ytmix` can turn a static image (cover art or uploaded reference image) or a reference video into a smooth, non-janky **3–10s seamless looping `Track Visual` or `Background Visual`**, optionally synchronized to the **beat of the matched `Track`**, while staying true to `ytmix`'s pure-Go, zero-CGo architecture (`AGENTS.md`, `ADR-0001`–`ADR-0004`).

### Key Conclusions (TL;DR)

1. **Google AI Pro / Antigravity Auth Answer (Nuanced "No direct consumer OAuth, Yes via \$10/mo Developer Credits"):**
   - Consumer **Google AI Pro** web/app quota and **Google One AI credits** (Flow/Gemini web) **cannot** be invoked programmatically from a local Go binary (`ytmix`), and Google explicitly excludes agent/external-app quota from consumer AI plans ([Google AI plans — Gemini API](https://aistudio.google.com/docs/google-ai-plans)).
   - **However**, primary **Google AI Pro** subscribers receive **\$10 USD/month in GenAI & Google Cloud developer credits** ([Google Developer Program Benefits FAQ](https://developers.google.com/profile/help/benefits); \$40/mo on AI Ultra 5x, \$100/mo on AI Ultra 20x), claimable inside Google AI Studio and usable with a standard paid `GEMINI_API_KEY` from external tools like `ytmix` (note a current Prepay billing caveat documented in Section 2).
   - **Immediate Phase 1 bridge:** Antigravity + `ytmix mcp` (plus `fal.ai` MCP or Gemini API CLI) can already generate loops on disk and bind them to `Track Visual` overrides via existing `plan_mix` / `start_render_job` MCP tools with zero new Go code.
2. **2026 Frontier Model Landscape Shift:**
   - **Veo 3.1 Preview** in the Gemini API was **shut down on October 22, 2026** and succeeded by **Gemini Omni 1.2 Flash (`gemini-omni-1.2-flash`)**, which natively supports **first + last frame interpolation across 3–10s** (`360p/720p/1080p/4K` at `24 fps`) plus up to 6 reference images and reference video editing at **~\$0.104/s (1080p)** (~\$0.52 per 5s loop — ~19 loops/month covered by Google AI Pro's \$10 credit) ([Gemini Omni Flash docs](https://aistudio.google.com/docs/models/gemini-omni-flash)).
   - **OpenAI Sora API** was **discontinued on September 24, 2026** ([OpenAI Help Center](https://help.openai.com/en/articles/20001152-what-to-know-about-the-sora-discontinuation)) and should not be targeted.
   - **Two pure-Go `net/http` adapters cover almost the entire frontier:** (a) **Direct Google Gemini API** (`GEMINI_API_KEY` → `gemini-omni-1.2-flash`, tapping Google AI Pro monthly credits), and (b) **fal.ai Queue API** (`FAL_KEY` → `MiniMax H3 Max`, `Kling V3 / 4.0`, `ByteDance Seedance 2.5`, `Wan 3.0`, and `Luma Ray 2` behind one key and one uniform async polling contract).
3. **Guaranteeing Non-Janky Subtle Loops:**
   - Best results come from **Image-to-Video with locked start & end frames** (`first_frame == last_frame == static_image`, or Luma's native `loop: true`), paired with a **subtle-motion prompt template** ("locked tripod camera, imperceptible micro-motion only, zero cuts"), dropping the duplicate terminal frame (`trim`), and applying an optional **0.35–0.50s FFmpeg `xfade` seam-repair pass** for reference videos or slightly drifting AI clips.
4. **Beat-Synced Animation Is Very Achievable — Using `ytmix`'s Existing Pure-Go FFT Engine:**
   - `ytmix` already ships a pure-Go 48 kHz PCM decoder + 2048-point radix-2 FFT + 64-band analyzer (`internal/render/viz_fft.go`, `internal/render/viz_pipe.go`) and per-Track segmented rendering (`ADR-0004`).
   - Combining **Tier 1 (BPM-locked loop retiming to 4/8 musical bars)** + **Tier 2 (pure-Go beat-reactive micro-breathe zoom, light/bloom pulse, and subtle speed-warp driven by bass onset energy)** delivers smooth, musical beat-sync on **both AI loops AND static images (at \$0 AI cost)**—with **Tier 3 (native audio-conditioned AI via Seedance 2.5 / Hailuo 3.0)** available as an opt-in frontier mode.

---

## 2. Auth & Billing Feasibility: Google AI Pro / Antigravity Now vs. BYOK Later

### 2.1 Can a Consumer Google AI Pro Account Directly Power `ytmix`?

| Path | Permitted / Possible? | Official Policy & Technical Basis |
|---|---|---|
| **Direct consumer OAuth / scraping Gemini web or Flow credits** | **No** | Per [Google AI plans — Gemini API](https://aistudio.google.com/docs/google-ai-plans), consumer Google AI Pro daily quota applies **only inside the Google AI Studio web interface**. **Google One AI credits** (Flow / consumer app credits) are a separate consumer credit system and do not work in AI Studio or the Gemini API. |
| **Antigravity consumer quota for external agent video calls** | **No** | Official docs state: *"Google AI plans do not include subscription quota for agents like Deep Research or Antigravity Preview. These features require a paid API key, which can draw from your claimed API credits."* ([Google AI plans](https://aistudio.google.com/docs/google-ai-plans)) |
| **Claimed Google AI Pro \$10/mo Developer Credits → `GEMINI_API_KEY`** | **Yes (with Prepay caveat)** | Per [Google Developer Program Benefits FAQ](https://developers.google.com/profile/help/benefits) (Nov 9, 2026) and [Google AI plans](https://aistudio.google.com/docs/google-ai-plans), primary **Google AI Pro** subscribers receive **\$10 USD/month** in GenAI & Google Cloud developer credits (**\$40/mo** on AI Ultra 5x, **\$100/mo** on AI Ultra 20x), valid for 12 months per grant and usable by external applications via a paid `GEMINI_API_KEY`. |
| **Antigravity + `ytmix mcp` bridge (Phase 1)** | **Yes (today)** | Antigravity can invoke `fal.ai`'s official MCP server or the Gemini API (`gemini-omni-1.2-flash`) using the user's claimed API key, save the normalized `.mp4` loop locally, and attach it via `ytmix mcp` (`inspect_background`, `plan_mix`, `start_render_job` with `track_media_overrides`). |

> **Important November 2026 Billing Caveat (Google AI Studio Prepay):**  
> Google AI Studio transitioned paid API access to a Prepay charging model ("Arcade Billing"). While official docs list a \$5 minimum Prepay deposit when activating a new Prepay Cloud Billing account ([Google AI plans](https://aistudio.google.com/docs/google-ai-plans)), multiple developers reported on Nov 28, 2026 seeing a \$30 Prepay prompt or postpaid-vs-prepay credit separation on new AI Studio accounts ([Google AI Developers Forum #206545](https://discuss.ai.google.dev/t/minimum-prepay-amount-raised-to-30-when-claiming-google-ai-pro-10-monthly-api-credit/206545), [#170841](https://discuss.ai.google.dev/t/using-ai-pro-plan-benefit-google-ai-studio-api-credits/170841)). Users claiming the \$10/mo credit should verify credit visibility on the AI Studio Billing page (or route via Vertex AI on their linked Cloud Billing account) and set a hard monthly spend cap before running batch generations.

### 2.2 BYOK Credential Hygiene for `ytmix`

When BYOK is implemented inside `ytmix`:
- **Never** write API keys into `track_media_manifest.json`, CLI command previews (`#cli-preview`), SSE telemetry logs, or repo files.
- **Resolution precedence:**
  1. Process environment variables (`YTMIX_GEMINI_API_KEY` / `GEMINI_API_KEY`, `YTMIX_FAL_KEY` / `FAL_KEY`, `YTMIX_LUMA_API_KEY`, `YTMIX_RUNWAY_API_KEY`).
  2. Optional local user-config file with `0600` permissions outside the repo (e.g., `$XDG_CONFIG_HOME/ytmix/providers.json` or OS keychain in a later polish pass), editable **only** on loopback (`127.0.0.1`/`::1`) — strictly disabled (`403`) on LAN (`--host 0.0.0.0`) consistent with `ADR-0002`.
- Always show **pre-flight estimated cost** (per-clip and batch total) before submitting any metered API call, and support **zero-cost Local Beat-Motion** with no API key configured.

---

## 3. Frontier Video Model Comparison Matrix (Verified Nov 2026)

| Model & Provider | Native Seamless Loop / Frame Lock | Reference Inputs Supported | 3–10s Duration Control | Output Resolution & FPS | Typical Latency | Estimated API Cost (5s / 8s loop) | Notes for `ytmix` |
|---|---|---|---|---|---|---|---|
| **Google Gemini Omni 1.2 Flash** (`gemini-omni-1.2-flash`, direct Gemini API) | **Yes — First + Last Frame interpolation** explicitly supports **3–10s** | Text, up to **6 reference images**, **reference video** (up to 15s) | **3–10s** (first+last frame); up to 15s single-image | 360p, 720p, **1080p**, 4K @ 24 fps | ~15–45s | **720p:** ~\$0.35 / \$0.56 (\$0.07/s)  \n**1080p:** ~\$0.52 / \$0.83 (\$0.104/s) | Replaced shut-down Veo 3.1 Preview (Oct 22, 2026). **Best Phase 1/2 Google option** — draws from Google AI Pro \$10/mo credits ([Docs](https://aistudio.google.com/docs/models/gemini-omni-flash), [Guide](https://aistudio.google.com/docs/omni)). |
| **MiniMax H3 / H3 Max** (via `fal.ai` / Runway Dev) | **Yes — First + Last Frame** (`h3_max` / `MiniMax H3`) | Text, start + end keyframe images; video recast/extend on `fal.ai` | **5–15s** | 480p, 768p, **2K** (`fal.ai`) | **< 3s** for 5s clip on `fal.ai`! | **~\$0.25–\$0.40** (5s @ 480p/768p)  \n**~\$0.50–\$0.75** (5s @ 2K) | Ranked #1 in fal/Artificial Analysis evaluations; sub-3s turnaround makes interactive Studio iteration feel instant ([fal Blog](https://blog.fal.ai/), [Runway Changelog](https://docs.dev.runwayml.com/changelog/)). |
| **Kling V3 (`kling-v3`) & Kling 4.0 (`kling_4`)** (direct / `fal.ai` / Runway Dev) | **Yes — `image` + `image_tail`** (note: `kling-3.0-turbo` rejects `last_frame_url`) | Text, start + end images; reference video on Kling 4.0 | **Any whole second 3–15s** (V3) or **3–30s** (4.0) | 720p, **1080p** (4K on O3) | ~60–150s | **V3 1080p:** ~\$0.70–\$0.85 (5s) / \$1.12–\$1.36 (8s)  \n**4.0 1080p:** ~\$0.94–\$1.18 (5s) | Strong cinematic camera restraint and exact integer-second duration control ([APIMODELS](https://apimodels.app/models/kling-3.0-turbo), [Runway Pricing](https://docs.dev.runwayml.com/guides/pricing/)). |
| **Luma Dream Machine (`ray-2` / `ray-flash-2`) & Agents (`ray-3.2`)** (direct / gateways) | **Yes — Dedicated `loop: true` API flag** + `keyframes: { frame0, frame1 }` | Text, start/end keyframes, extend/interpolate video | **5s / 9s** | 720p, **1080p** | ~45–120s | **Ray Flash 2:** ~\$0.44–\$0.60 (5s)  \n**Ray 2 / 3.2 1080p:** ~\$0.95–\$1.31 (5s) | Only major provider with an explicit boolean `loop: true` API parameter ([Luma Docs](https://docs.lumalabs.ai/docs/video-generation), [Pricing Guide](https://apiframe.ai/guides/luma-api-guide)). |
| **ByteDance Seedance 2.5** (via `fal.ai` / Runway Dev) | **Yes — Optional end-frame control** | Up to **30 images, 10 videos, AND 10 audio tracks** | **4–30s** | 480p, 720p (1080p/4K on US-hosted) | ~45–120s | **Flash:** from ~\$0.67 (5s @ \$0.1345/s)  \n**Full:** higher per resolution | **Unique native audio-reference sync:** accepts an uploaded song clip to drive visual rhythm ([fal Seedance 2.5](https://fal.ai/seedance-2.5), [Runway Changelog](https://docs.dev.runwayml.com/changelog/)). |
| **MiniMax Hailuo 3.0** (`hailuo3` via Runway Dev / `fal.ai`) | **Yes — Keyframe control** | Reference images, reference videos, **and reference audio** | **5–15s** | 768p, **2K** | ~30–90s | **768p:** ~\$0.50 (5s)  \n**2K:** ~\$0.75 (5s) (+ ref surcharge) | Supports multimodal image + video + audio references ([Runway Changelog](https://docs.dev.runwayml.com/changelog/)). |
| **Alibaba Wan 3.0** (`wan3` via `fal.ai` / Runway Dev) | **Image-to-Video + Reference-to-Video** | Text, image, reference video | **5–10s** | 480p, 720p, **1080p** | ~30–90s | **720p:** ~\$0.50 (5s)  \n**1080p:** ~\$1.00 (5s) | Strong visual continuity for preserving static art identity ([fal Explore](https://fal.ai/explore), [Runway Pricing](https://docs.dev.runwayml.com/guides/pricing/)). |
| **OpenAI Sora / Sora 2 API** | N/A | N/A | N/A | N/A | N/A | **Discontinued** | **Shut down Sept 24, 2026** ([OpenAI Help Center](https://help.openai.com/en/articles/20001152-what-to-know-about-the-sora-discontinuation)). Exclude from roadmap. |
| **Local `ytmix` Beat-Motion Engine (Pure Go + FFmpeg)** | **Mathematically 100% seamless** (periodic phase functions) | Any static image or existing video loop | Any duration (exact musical bars) | **1080p / 1440p / 4K @ 30 fps** | ~1–4s local | **\$0.00 (free, offline, zero API key)** | Subtle cinemagraph motion + real-time beat pulse using existing `internal/render/viz_fft.go`. |

---

## 4. Seamless Loop Quality & Subtle Static-to-Animated Recipe

Because the user's preferred aesthetic is **turning a static image into a slightly animated, non-janky loop** (rather than chaotic AI camera sweeps), `ytmix` should enforce a deterministic 4-step **Loop Conditioning & Normalization Pipeline**:

### Step 1 — Start = End Frame Lock + Subtle-Motion Prompt Scaffolding
- Pass the exact same source artwork (or extracted cover art, pre-cropped/scaled to 16:9 `1920x1080` so the model doesn't warp aspect ratio) as **both `first_frame` and `last_frame`** (or `frame0` + `loop: true` on Luma).
- Wrap the user's short creative note (e.g., *"gentle rain on glass, warm coffee steam"*) with a **Motion Intensity preset** that constrains camera drift:
  - **Whisper (15–30%):** *"Locked tripod camera, zero camera movement, zero cuts. Preserve exact composition, lighting, and framing of the input image. Animate only subtle ambient micro-motion: [user motion]. Smooth cyclical motion returning identically to the opening frame."*
  - **Gentle Cinemagraph (35–55%):** Subtle environmental motion (drifting clouds, flickering neon/candlelight, slow foliage/hair sway, floating dust motes) with fixed horizon.
  - **Atmospheric Drift (60–80%):** Gentle breathing dolly-in/out that returns smoothly to start framing.
- **Reference Video Mode:** When the user uploads a **reference video** instead of a static image:
  - Either trim/loop the uploaded video directly with Step 3 (`xfade` seam repair) + Beat Sync (zero AI cost), **or** pass it as a motion/style reference input to `gemini-omni-1.2-flash` / `Kling 4.0` / `Seedance 2.5` to restyle or transfer motion onto a static image.

### Step 2 — Duplicate Terminal Frame Drop
When `first_frame == last_frame`, frame `0` and frame `N-1` are nearly identical, which creates a perceptible 2-frame "hitch" at every loop repeat. Before final normalization, `ytmix` trims the final frame (`trim=end_frame=<N-1>,setpts=PTS-STARTPTS`) so frame `N-2` flows immediately back into frame `0`.

### Step 3 — Deterministic FFmpeg Seam-Repair Fallback (`xfade` Overlap Dissolve)
Even with frame-locking, exposure/grain drift can leave a faint pop at the loop seam (and raw user-uploaded reference videos rarely start and end on the same frame). Comparing the three FFmpeg post-processing options:

| Technique | Seam Smoothness | Artifacts / Trade-offs | Recommendation |
|---|---|---|---|
| **Boomerang (Forward + Reverse)** | Zero pixel jump | Obvious unnatural physics reversal (rain falling upward, smoke reversing) | **Avoid** (only expose as optional toggle for abstract loops) |
| **Optical Flow (`minterpolate`) across seam** | Good on rigid camera motion | Warping/smearing on rain, particles, text, or foliage; slow CPU encode | Use **only** for subtle tempo retiming (`±15%` speed adjustment), not big seam gaps |
| **Temporal Overlap Cross-Dissolve (`0.35–0.50s` head-tail `xfade`)** | **Very smooth**, invisible on subtle ambient motion | Shortens clip by overlap window (`T_out = T_in - d`); slight ghosting only if large objects cross the frame | **Default seam-repair pass** (mandatory for uploaded reference videos; toggleable "Auto Seam Polish" on AI loops) |

**Reference FFmpeg seam-repair filtergraph** (for a clip of duration `T` with overlap `d = 0.4s`):
```text
[0:v]split[main][tail];
[main]trim=start=0.4:end=T,setpts=PTS-STARTPTS[body];
[tail]trim=start=0:end=0.4,setpts=PTS-STARTPTS[head];
[body][head]xfade=transition=fade:duration=0.4:offset=(T-0.8),
scale=1920:1080:force_original_aspect_ratio=increase,crop=1920:1080,
fps=30,setsar=1,format=yuv420p[v]
```

### Step 4 — `ytmix` Rendering Path Compatibility
Every generated or seam-repaired loop is normalized once into the local cache as a **video-only (`-an`)** `1920x1080`, `30 fps`, `yuv420p`, BT.709, `-video_track_timescale 90000` H.264 `.mp4`. Dropping AI-generated audio (`-an`) ensures zero interference with `-map 0:v:0 -map 1:a:0` and enables direct reuse across:
- **Path A** (Stream Copy Loop, `-stream_loop -1 -c:v copy` — near-instant muxing),
- **Path B** (Hardware-Accelerated Overlay Loop with `titles.ass`), and
- **ADR-0004 Per-Track Segmented Rendering** (`Fullscreen` or `Art Card` on Layer 1 over any Layer 0 `Mix Backdrop`).

---

## 5. Beat-Synced Animation Architecture (Following the Matched Track's Beat)

Making a looping animation follow the beat of its matched `Track` is uniquely well-suited to `ytmix` because `internal/render/viz_fft.go` and `internal/render/viz_pipe.go` **already decode 48 kHz stereo PCM and run a 2048-point radix-2 FFT with 64 logarithmic frequency bands in pure Go (zero CGo)**.

We recommend a **3-Tier Beat-Sync Architecture** that degrades gracefully from \$0 local execution to frontier multimodal AI:

### Tier 1 — Tempo-Locked Loop Retiming (Works with Path A/B & Any AI/Uploaded Loop)
- **Pure-Go BPM & Downbeat Estimator (`internal/audio` or `internal/probe`):** Stream the matched Track's PCM through a half-wave rectified spectral-flux onset envelope (focused on `30–180 Hz` kick/bass + `2–6 kHz` transient band) and autocorrelation over `60–160 BPM` to detect `(BPM, downbeatOffsetSec, confidence)`.
- **Musical-Bar Loop Length Selection:** Automatically snap the loop duration to **4 or 8 musical beats** within the 3–10s window:
  - Example: `84 BPM` lo-fi Track → 8 beats = **`5.714s`** (generate 6s AI clip → gentle `0.952x` FFmpeg `setpts` retime — completely imperceptible speed delta, zero artifacts!).
  - Example: `120 BPM` chill house Track → 8 beats = **`4.000s`** (or 16 beats = **`8.000s`**) — exact integer match!
- **Phase Alignment:** Start looping at the Track's detected downbeat phase so subtle cyclical motion breathes on-grid for the entire Track duration—while **still rendering through ultra-fast `-stream_loop -1`**!

### Tier 2 — Real-Time Beat-Reactive Motion Modulation (Pure Go + FFmpeg, Works on AI Loops *and* Static Images at \$0)
When the user enables **Beat-Reactive Pulse** on a Track (either layered on top of an AI loop OR directly animating a static image with zero AI API cost):
- Using `viz_fft.go`'s per-frame `30–150 Hz` bass onset energy smoothed with a fast-attack / musical-release envelope (`attack ~25ms`, `release ~220ms`), modulate subtle visual parameters per frame inside the Track's segment render (`ADR-0004`):
  1. **Micro-Breathe Scale Pulse:** Smooth `1.000x → 1.022x` optical lens breath on kick hits (clamped & damped so it feels like subtle cinematic depth, never jarring TikTok shake).
  2. **Ambient Glow / Luminance Shimmer:** `+3% to +9%` warm highlight lift or soft bloom pulse on downbeats.
  3. **Beat Time-Warp (for Video Loops):** Gently modulate frame playback phase `0.85x ↔ 1.30x` across each beat transient while preserving average loop tempo, making rain, neon reflections, cloth, or fog physically sway in time with the groove.
  4. **Local Subtle Motion (Static Image Only, \$0):** Slow sinusoidal Ken Burns micro-drift + optional subtle floating dust/bokeh/rain overlay + Beat-Reactive Pulse — giving users an instant, free, offline way to animate static cover art to the beat!

### Tier 3 — Native Audio-Conditioned AI Generation (Opt-in Frontier Mode)
- Slice an **8-second representative groove clip** from the matched Track (centered on the highest steady-energy chorus/loop window via `ffmpeg -ss <t> -t 8`) and send it alongside the static image to an audio-reference video model (**ByteDance Seedance 2.5** or **MiniMax Hailuo 3.0** via `fal.ai`).
- **Trade-off:** Higher API cost and harder to lock an exact first==last seamless loop compared to Tier 1 + Tier 2. Best offered as an optional **"AI Audio-Guided"** toggle when a `fal.ai` key is configured.

---

## 6. Proposed Phased Architecture & Fit with `ytmix`

### Package Boundaries (Preserving `AGENTS.md` Acyclic Graph)
- **New leaf package `internal/loopgen`** (zero internal imports, stdlib `net/http` + `crypto/sha256` only — zero new `go.mod` dependencies!):
  - `Provider` interface defined only at the orchestrator boundary (`Submit`, `Poll`, `Download`, `EstimateCost`, `Capabilities`).
  - `GeminiOmniProvider` (`gemini-omni-1.2-flash` Interactions API over `net/http`).
  - `FalQueueProvider` (`https://queue.fal.run/<model_id>` submit → status poll → download over `net/http`, unlocking `MiniMax H3 Max`, `Kling V3/4.0`, `Seedance 2.5`, `Luma Ray 2`, `Wan 3.0`).
  - **Content-addressed local asset cache** (`~/.cache/ytmix/loops/<sha256>/loop.mp4` + `meta.json` keyed by `sha256(image_bytes + ref_video_bytes + prompt + provider + model + duration + motion_level)`): re-rendering a Mix **never re-generates or re-bills** an unchanged loop.
- **BPM / Beat Envelope (`internal/probe` or `internal/render`):**
  - Lightweight pure-Go BPM detector reusing the `viz_fft.go` onset math during Track probing (cached per Track in session state).
  - FFmpeg loop normalizer + `xfade` seam-repair + `setpts` BPM-lock helper in `internal/render/loop.go`.
  - Tier 2 Beat-Reactive frame modulator integrated cleanly into `internal/render/segments.go` (per-Track segment pipeline from `ADR-0004`).

### Phased Rollout Plan

| Phase | Scope | Cost / Auth Required | Deliverable |
|---|---|---|---|
| **Phase 1 (Fastest Path Now)** | **Antigravity + `ytmix mcp` Loop Recipe + Local Beat-Motion & Seam-Repair in `ytmix`** | **\$0** for Local Beat-Motion + uploaded reference video looping; **Google AI Pro \$10/mo credits** (or `fal.ai` MCP) via Antigravity for AI clips | 1. Pure-Go BPM detection + FFmpeg `xfade` seam-repair & BPM-locked retiming  \n2. Local zero-cost Static-to-Subtle-Animated + Beat-Sync mode  \n3. **Selected UX (Option 3):** Bottom Track Visual & Loop Dock inside `01 Tracks & Sequence` (no 4th tab) with `Fullscreen` / `Art Card` / `L0 Only` framing, reference image/video upload, subtle animation + Beat Sync, and collapsible `Fine-tune` controls |
| **Phase 2 (Built-in BYOK Providers)** | **Pure-Go `internal/loopgen` + Cache + Async Job Polling** | User's `GEMINI_API_KEY` (AI Pro credits) and/or `FAL_KEY` | 1. Direct `GeminiOmniProvider` + `FalQueueProvider` (`net/http`)  \n2. Content-addressed loop cache + pre-flight cost calculator  \n3. Async SSE progress updates in `ytmix ui`, CLI `--generate-loops` flag, and `ytmix mcp` `generate_track_loop` tool |
| **Phase 3 (Advanced Multimodal & Batch)** | **Audio-Guided AI & Batch Mix Generation** | `FAL_KEY` (Seedance 2.5 / Hailuo 3.0) | Native Track audio-excerpt upload for AI rhythm guidance, multi-take comparison gallery, and whole-Mix batch queue with spend cap enforcement |

---

## 7. UI/UX Prototype Selection (Locked: Option 3 — Inside `01 Tracks & Sequence` Bottom Dock)

After reviewing two interactive prototype iterations (v1 dedicated 4th tab layouts vs. v2 simplified layouts integrated directly into `01 Tracks & Sequence`), the user selected **Option 3 — Inside `01 Tracks & Sequence` (Bottom Dock)**:

- **Zero new top-level tabs:** Keeps `ytmix ui`'s existing two-tab structure (`01 Tracks & Sequence` and `02+03 Visuals & Overlays`) clean and familiar.
- **Slim, fixed-height Track table:** Rows never jump or expand inline; each Track row retains its existing `Fullscreen` | `Art Card` | `L0 Only` framing pills, displays a subtle `Loop` badge + BPM/sync status subtitle, and selects into the inspector dock on click.
- **Calm Bottom Track Visual & Loop Dock:** Appears directly underneath the Track table for the selected Track with:
  1. **Mode & Framing row:** `Static File` | `Animate Loop` switcher + `Fullscreen` | `Art Card` | `L0 Only` framing controls (synchronized live with the sticky 16:9 Stage Preview, including centered `Art Card` over `#000` or Layer 0 `Mix Backdrop`).
  2. **Reference Asset dropzone:** Upload/drop a static image (`.png`/`.jpg`/`.webp`) or reference video (`.mp4`/`.mov`), defaulting to the Track's embedded cover art/sidecar when present.
  3. **Subtle Animation & Beat Sync row:** Subtle animation style chips + 1-line motion prompt, a single **`Follow Track Beat`** toggle showing the Track's detected BPM and bar-snapped loop length (e.g., `84 BPM · 8 beats = 5.71s`), and the primary **`Generate Loop`** button with pre-flight cost.
  4. **Collapsible `▸ Fine-tune motion, loop seam & AI engine` drawer:** Keeps advanced settings (Motion Subtlety slider, manual 3–10s Loop Length, BYOK/Local Engine selector, `Lock Start == End Frame`, `Auto Seam Polish (0.4s xfade)`) accessible without cluttering the primary workspace.

### Rejected / Deferred Prototype Variants
- **Option 1 (`04 Loop Studio` dedicated tab):** Adds tab switching between Track ordering/framing and loop creation.
- **Option 2 (`Media ▾` inline expanding drawer):** Pushes Track rows down inside the table and feels tighter than the bottom dock.

---

## 8. Locked Decisions & Handoff to `real-work` Plan

All research deliverables and post-research product decisions for Issue [#66](https://github.com/GCherry/ytmix/issues/66) are now locked:

- [x] **UI / UX Layout:** **Option 3 — Inside `01 Tracks & Sequence` (Bottom Dock, no 4th tab)**, preserving `Fullscreen` / centered `Art Card` / `L0 Only` framing and a collapsible `Fine-tune` drawer.
- [x] **Primary Workflow:** Subtle **static image-to-animated loop** (with locked start == end frame) and **reference video upload**, with optional **Beat Sync** matched to the `Track`'s tempo/beat.
- [x] **Wave 1 Provider Scope (Direct API vs. Aggregator):** Ship **Local `$0.00` Beat-Motion + Reference Video Seam Repair + Google Gemini Omni 1.2 Flash (`GEMINI_API_KEY`)** in Wave 1; add **`fal.ai` (`FAL_KEY`)** multi-model aggregator in Wave 2.
- [x] **Target Scope (Visual Layers):** **Both** — per-`Track` `Track Visual` loops inside `01 Tracks & Sequence` (Bottom Dock) **and** an `Animate Loop` option for Layer 0 `Mix Backdrop` inside `02 Background Visual`.
- [x] **Default Beat-Sync Behavior:** **`Follow Track Beat` defaults to On** whenever BPM detection confidence is high (with a one-click toggle to turn it off per `Track`).

**Implementation Plan (Archived):** [`docs/plans/archive/ai-seamless-loop-visuals.md`](../plans/archive/ai-seamless-loop-visuals.md)

