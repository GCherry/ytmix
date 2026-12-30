# AGENTS.md — ytmix

Instructions for coding agents working in `ytmix`.

## Project Overview

`ytmix` is a minimal-dependency Go (`1.27+`) CLI tool (pure Go, zero CGo) that wraps `ffmpeg` and `ffprobe` to compile a directory of `.mp3` audio files and a background visual (static image or looping video/GIF) into a 1080p `.mp4` video with YouTube chapter timestamps (`timestamps.txt`).

## Source-of-Truth Docs

- **Technical spec:** Read [`docs/specs/ytmix_technical_specification.md`](docs/specs/ytmix_technical_specification.md) before implementing or changing CLI flags, audio/subtitle/video pipeline steps, or hardware acceleration behavior.
- **Pipeline blueprint:** See [`docs/specs/ytmix_architecture_pipeline_blueprint.html`](docs/specs/ytmix_architecture_pipeline_blueprint.html) for the visual architecture overview.
- **Feature plans:** Multi-step feature plans live in `docs/plans/` (create with `real-work`, archive completed plans to `docs/plans/archive/`).

## Build, Test & Verification

Prerequisite: `go` (`1.27+`), `ffmpeg`, and `ffprobe` must be available on `PATH`. Install `golangci-lint` (`v2.15+`, matching `.github/workflows/ci.yml`) on `PATH` to run CI-parity linting locally.

```powershell
# Build binary on Windows (stops any running ytmix.exe processes—such as background `ytmix.exe mcp` or `ytmix.exe ui`—that lock ytmix.exe, then builds)
scripts\build.cmd
# Or build and launch immediately:
scripts\build.cmd ui

# Or directly when no ytmix.exe process is running:
go build -o ytmix.exe ./cmd/ytmix

# Format, static checks, lint & unit tests
gofmt -l .
go vet ./...
golangci-lint run
go test ./...
```

*(On macOS/Linux: `./scripts/build.sh` or `go build -o ytmix ./cmd/ytmix`.)*

- **End-to-end verification:** Whenever you implement or modify the rendering, audio, or subtitle pipeline, run the automated synthetic `ffmpeg`/`ffprobe` verification suites defined in Section 5 of [`docs/specs/ytmix_technical_specification.md`](docs/specs/ytmix_technical_specification.md) (`internal/mixer/e2e_test.go`), covering all four Rendering Paths (**Path A**: stream-copy video loop, **Path B**: video loop with Title Overlays + Loudness Normalization, **Path C**: static image with Title Overlays, **Path D**: Auto Visualizer & blackout) plus **Dual-Layer** segmented rendering and local **Seamless Loop** / beat-reactive suites, asserting streams, resolution, duration, BT.709 signaling, and `timestamps.txt` via `ffprobe`.

## Architecture & Go Conventions

1. **Directory Boundaries & Acyclic Dependencies**:
   - `cmd/ytmix/main.go`: CLI flag parsing, subcommand dispatch (`ui`, `mcp`), signal handling (`context.Context`), and top-level execution ONLY. No business logic or FFmpeg filter strings in `main`.
   - `internal/ui`: Embedded stdlib `net/http` studio (`ytmix ui`), `embed.FS` assets, host/path security boundary, and SSE telemetry. Imports `internal/mixjob`, `internal/mixer`, `internal/probe`, `internal/render`, `internal/subtitle`, and `internal/loopgen` (must not import `internal/mcp`).
   - `internal/mcp`: Stdio MCP server (`ytmix mcp`), tool registry, preset/theme resources, and guided Mix workflow prompts. Imports `internal/mixjob`, `internal/mixer`, `internal/probe`, `internal/render`, `internal/subtitle`, and `internal/loopgen` (must not import `internal/ui`).
   - `internal/mixjob`: Shared async Mix render job lifecycle, bounded job ring, and progress telemetry for `internal/ui` and `internal/mcp`. Imports `internal/mixer` and `internal/render` only.
   - `internal/mixer`: Orchestrates the Mix workflow and Seamless Loop estimation/generation/caching, holds `Config` and telemetry/calibration, and aliases `probe.Track` / `probe.NamedTrackFile` plus `render.MediaExecutor` / `DefaultMediaExecutor`. Imports `internal/probe`, `internal/audio`, `internal/subtitle`, `internal/render`, and `internal/loopgen`.
   - `internal/probe`: Owns `Track` / `NamedTrackFile`, `.mp3` validation, bounded-parallel `ffprobe` Track/Background Visual probing, and `Display Title` resolution. Leaf package (no internal imports).
   - `internal/audio`: Pure functions for building FFmpeg audio filtergraphs (`acrossfade`, `loudnorm`) and concat lists, plus bounded-parallel normalization and merge execution over `[]probe.Track`. Imports `internal/probe` only.
   - `internal/subtitle`: Generates YouTube chapter timestamps and `.ass` subtitle files from cohesive `ChapterTrack` / `TitleCue` inputs. Leaf package (no internal imports).
   - `internal/render`: Owns the `MediaExecutor` seam (`OSMediaExecutor` / `DefaultMediaExecutor`, mutex-safe `FakeMediaExecutor`), constructs and executes FFmpeg commands, pure-Go BPM estimation, local seamless loop animation/normalization, and Path D / segmented rendering. Leaf package (no internal imports).
   - `internal/loopgen`: Pure-Go stdlib BYOK loop provider clients (Google Gemini Interactions API `gemini-omni-1.2-flash`, `fal.ai` Queue API), `os.OpenRoot`-confined LRU content-addressed cache, and `0600` credential resolution/redaction. Leaf package (no internal imports).
   - `internal/sound`: Pure-Go 44.1 kHz 16-bit PCM WAV synthesizer and bounded, non-fatal OS audio player (`afplay`, PowerShell `Media.SoundPlayer` via env var, Linux `paplay`/`pw-play`/`aplay`/`ffplay`, or TTY terminal bell) for CLI `--sound` completion and error cues. Leaf package (no internal imports).

2. **Anti-Bloat Rules (Strict)**:
   - Do NOT create a `pkg/`, `utils/`, `common/`, or `helpers/` package. Put functions in the domain package that uses them.
   - Do NOT create interfaces preemptively. Only define an interface at the consumer site if mocking an external binary (`ffmpeg` / `ffprobe`) is required for testing.
   - Keep pure string/filter generation separate from `os/exec` calls so filter builders can be tested with simple table-driven unit tests.

3. **Testing Standards**:
   - Co-locate tests with the code they test (`internal/audio/audio_test.go`), not in a root `ytmix_test.go` file.
   - Store static test fixtures in root `testdata/`.

## Architectural & Coding Conventions

- **Minimal, vetted pure-Go dependencies:** Prefer Go standard library packages; any external dependency must be pure Go (zero CGo), vetted, and explicitly allowlisted in `.golangci.yml` (`depguard`, currently `golang.org/x/sync/errgroup` and `golang.org/x/image/vector`). Shell out to `ffmpeg` and `ffprobe` via `os/exec` rather than adding CGo bindings.
- **Deterministic temp workspace:** Create a per-run temp directory (`os.MkdirTemp("", "ytmix-*")`) for intermediate files (`merged_audio.m4a`, `concat_list.txt`, `norm_loop.mp4`, `titles.ass`, normalized tracks) and always clean it up with `defer os.RemoveAll(tempDir)`.
- **Subtitle overlays:** Generate `.ass` subtitle files (`titles.ass`) for `--overlay-titles` instead of `drawtext` filters to avoid shell/filter escaping bugs.
- **Stream mapping:** Explicitly pass `-map 0:v:0 -map 1:a:0` on final video mux/encode commands so stray audio streams in background videos are stripped.
- **Cross-platform encoder selection:** Detect OS/encoders (`h264_videotoolbox` on `darwin`, `h264_nvenc` if available on `windows`/`linux`, `libx264` fallback) as specified in Section 2 of the spec.

## Agent skills

### Issue tracker

GitHub Issues (`GCherry/ytmix`) via the `gh` CLI or GitHub MCP tools. See [`docs/agents/issue-tracker.md`](docs/agents/issue-tracker.md).

### Triage labels

Canonical five roles (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`) plus `work-started` and priority labels (`priority: now`, `priority: soon`, `priority: later`). See [`docs/agents/triage-labels.md`](docs/agents/triage-labels.md).

### Domain docs

Single-context (`GLOSSARY.md` + `docs/adr/` at the repo root). See [`docs/agents/domain.md`](docs/agents/domain.md).

### Shared skills

Shared engineering and coordination skills live in `chill-hq/.agents/skills/` (never duplicated in this repo). Standalone sessions in `ytmix` read them through the local git-ignored `.agents/skills` junction (plus `.claude/skills` / `.cursor/skills`); commit files under `.agents/skills/` here only for intentional `ytmix`-specific overrides.

