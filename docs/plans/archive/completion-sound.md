# Completion Sound Notification When Mix Processing Finishes

**Origin:** Dec 6, 2026 — [GCherry/ytmix#60](https://github.com/GCherry/ytmix/issues/60)

Add non-fatal, pure-Go completion (and error) sound notifications when Mix processing finishes across both the CLI (`--sound`) and Web UI (`ytmix ui` Web Audio API), while keeping `ytmix mcp` strictly silent.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the real-work skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read its `AGENTS.md` before building or testing.

**Branch:** `feature/completion-sound` off `main`.

**Domain docs:** `GLOSSARY.md` (canonical terms: Mix, Track, Rendering Path), `docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`.

**Related skills:** `tdd` (verification), `code-review` (pre-merge), `coordinator`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|

### Resolved

| # | Question | Owner | Resolution |
|---|----------|-------|------------|
| 1 | Target surfaces | User | Resolved Dec 6, 2026 06:21:34 AM PST — CLI + Web UI together (pure-Go PCM WAV + OS player on CLI; Web Audio API on UI; MCP stays silent). |
| 2 | Default behavior | User | Resolved Dec 6, 2026 06:21:34 AM PST — Opt-in on CLI (`--sound`), enabled by default in Web UI (toggleable, persisted in `localStorage`). |
| 3 | Presets & custom audio | User | Resolved Dec 6, 2026 06:21:34 AM PST — Built-in synthesized presets (`chime`, `tape`, `ding`, `ambient`, `bell`, `none`) + custom local `.wav` file path on CLI (`--sound /path/to/file.wav`). |
| 4 | Error cue on render failure | User | Resolved Dec 6, 2026 06:21:34 AM PST — Yes, play a distinct muted descending two-tone cue (`E4 → C4`, soft triangle wave) on render failure. |

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Target surfaces | CLI (`cmd/ytmix/main.go`) and Web UI (`internal/ui/assets/{index.html,styles.css,app.js}`); `ytmix mcp` remains strictly silent. |
| Package boundary | New leaf package `internal/sound` (zero internal imports, pure Go stdlib only, compliant with `.golangci.yml` `depguard`). |
| CLI flag contract | `--sound <preset|path>` on `CLIOptions` (opt-in; empty or `none` disables). Built-in presets: `chime` (Warm Studio Chime), `tape` (Analog Bell / Tape Cue), `ding` (Minimal Two-Tone Ding), `ambient` (Ambient Chord Swell), `bell` (terminal `\a`), `none` (silent). Any other value is validated as an existing readable `.wav` file path before Mix execution begins. |
| Error cue behavior | On Mix failure (excluding user `context.Canceled`), play the built-in muted descending two-tone cue (`E4 → C4`, soft triangle wave) whenever sound is enabled (or `\a` for `--sound bell`). Never play on Ctrl+C / `context.Canceled`. |
| Non-fatal & bounded playback | CLI playback uses a `5s` timeout (`context.WithTimeout(context.Background(), 5*time.Second)`), skips playback when `CI=true`/`CI=1`, writes `\a` to `stderr` only when `isTTY`, and treats any OS player error as non-fatal (never alters exit code). |
| Injection-safe OS playback | macOS: `afplay <path>`. Windows: `powershell -NoProfile -NonInteractive -Command "(New-Object Media.SoundPlayer $env:YTMIX_SOUND_FILE).PlaySync()"` with path passed via env var (zero shell interpolation). Linux: probe `paplay` → `pw-play` → `aplay` → `ffplay -nodisp -autoexit -loglevel quiet`. |
| Web UI controls & persistence | Compact completion sound controls in the render dock: enable toggle (default `true`, `localStorage` key `ytmix.sound.enabled`), preset selector (`chime` default, `tape`, `ding`, `ambient`, `localStorage` key `ytmix.sound.preset`), and `Preview` button. Autoplay unlocked by creating/resuming a dedicated `AudioContext` synchronously inside `startRender()` (click handler) and Preview click. |
| Pure Go / zero CGo | Zero new external Go dependencies; 44.1 kHz 16-bit mono PCM `.wav` synthesis implemented in pure Go (`math`, `encoding/binary`). |

## Grill

**Recorded:** Dec 6, 2026 06:22:30 AM PST

### Design tree

- Root: Completion sound notification for `ytmix` (#60)
  - Surface selection → CLI + Web UI; MCP silent (User confirmed)
  - Default behavior → CLI opt-in (`--sound`), Web UI on by default (User confirmed)
  - Sound catalog → Built-in synthesized presets (`chime`, `tape`, `ding`, `ambient`, `bell`, `none`) + CLI custom `.wav` path (User confirmed)
  - Error cue → Distinct muted descending two-tone `E4 → C4` on failure, suppressed on `context.Canceled` (User confirmed + G1)
  - CLI safety & security → Env-var path passing for Windows PowerShell (`G2`), early `.wav` validation (`G3`), `CI` guard & non-fatal bounded `5s` playback (`G4`)
  - Web UI audio graph isolation → Dedicated `AudioContext` for notification cues separate from `#audition-audio` `MediaElementAudioSourceNode` (`G5`)

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Suppress error cue when `errors.Is(err, context.Canceled)` so Ctrl+C does not chime on exit | Decisions, Phase 1B |
| G2 | Critical | Pass custom/temp `.wav` path to Windows PowerShell via `YTMIX_SOUND_FILE` env var instead of string interpolation to prevent command injection and satisfy `gosec` | Decisions, Phase 1A |
| G3 | Low-risk | Validate `--sound` preset name or `.wav` file existence/extension during CLI option parsing so typos fail fast before a multi-minute Mix render | Decisions, Phase 1B |
| G4 | Low-risk | Guard CLI sound playback against `CI=true`/`CI=1` and restrict `--sound bell` `\a` output to `stderr` when `isTTY` so piped stdout is never corrupted | Decisions, Phase 1A & 1B |
| G5 | Low-risk | Use a dedicated lazy `soundAudioCtx` in `app.js` instead of coupling to `#audition-audio`'s `ensureAudioGraph()` so completion sound works without needing a Track loaded in the audition player | Decisions, Phase 2 |

### Remaining (Other → Open Questions)

None — all 4 product/UX decisions were explicitly confirmed by the user prior to plan authoring.

## Wave 1: Pure-Go Sound Engine & CLI Integration <!-- serial -->

**Triggered by:** User — Dec 6, 2026 06:22:30 AM PST

### Phase 1A: `internal/sound` Leaf Package (PCM WAV Synthesis & OS Playback)

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Dec 6, 2026 06:22:30 AM PST

- [x] Create `internal/sound/sound.go` defining preset constants (`chime`, `tape`, `ding`, `ambient`, `bell`, `none`), `Kind` (`KindComplete`, `KindError`), `Spec` parsing/validation (`ParseSpec(raw string) (Spec, error)`), and `PresetNames()`.
- [x] Implement pure-Go 44.1 kHz 16-bit mono PCM `.wav` synthesizer (`SynthesizeWAV(preset string, kind Kind) ([]byte, error)`) for `chime`, `tape`, `ding`, `ambient`, and `KindError` (`E4 → C4` soft triangle wave) with smooth ADSR envelopes and clipping protection.
- [x] Implement bounded, non-fatal OS playback (`Player` / `Play(ctx, spec, kind, opts)`):
  - Skip on `none`/empty or `CI=true`/`CI=1`.
  - Handle `bell` via `\a` to `stderr` when `isTTY`.
  - Write synthesized WAV to temp file (cleaned up via `defer os.Remove`) or use validated custom `.wav` path for `KindComplete` (and synthesized error WAV for `KindError`).
  - Select OS command (`darwin`: `afplay`; `windows`: `powershell` with `YTMIX_SOUND_FILE` env var; `linux`: probe `paplay` → `pw-play` → `aplay` → `ffplay`) with injectable `lookPath` and command runner for deterministic unit testing.
  - Bound playback with `5s` timeout.
- [x] Add comprehensive table-driven unit tests in `internal/sound/sound_test.go` covering:
  - `ParseSpec` for all built-in presets, case-insensitivity, empty/`none`, valid `.wav` file, missing file, directory, and non-`.wav` extension.
  - WAV RIFF/WAVE header integrity, sample rate/bit depth, non-zero PCM energy, and bounded duration for every preset + error cue.
  - OS player command selection across `darwin`, `windows`, `linux` (each fallback priority), `CI` suppression, `bell` TTY/non-TTY handling, and non-fatal error behavior.

#### Verification Plan

- `go test -v ./internal/sound/...` — PASS (`0.088s`, all 4 test groups & 25 subtests passed).
- `go vet ./internal/sound/...` — PASS (exit 0, zero warnings).

#### Phase Summary

Implemented pure-Go leaf package `internal/sound` (`sound.go`, `sound_test.go`) with zero external dependencies, 44.1 kHz 16-bit mono PCM WAV synthesis for all 4 musical presets plus the muted `E4 → C4` error cue, injection-safe OS player dispatch (`afplay`, PowerShell via `YTMIX_SOUND_FILE`, Linux `paplay` → `pw-play` → `aplay` → `ffplay`), `5s` bounded timeout, `CI` suppression, and TTY-guarded terminal bell.

### Phase 1B: CLI Flag (`--sound`) & Mix Completion Wiring

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Dec 6, 2026 06:22:30 AM PST

- [x] Add `Sound string` to `CLIOptions` and `--sound` flag in `cmd/ytmix/main.go` (outside `mixer.Config` so `ytmix mcp` remains silent).
- [x] Validate `--sound` via `sound.ParseSpec` in `parseCLIOptions` so invalid presets or missing `.wav` paths fail fast with exit code `2`.
- [x] Add injectable `playSound` hook to `cliDeps` (defaulting to `sound.Play`) and invoke it after `deps.runMix(...)`:
  - On `err == nil`: play `sound.KindComplete` (non-fatal; never changes exit code `0`).
  - On `err != nil && !errors.Is(err, context.Canceled)`: play `sound.KindError` (non-fatal; preserves exit code `1`).
- [x] Add unit tests in `cmd/ytmix/main_test.go` verifying `--sound` parsing/validation, `KindComplete` on success, `KindError` on failure, silence on `context.Canceled`, silence when `--sound` omitted or `none`, and silence for `ytmix mcp`.

#### Verification Plan

- `go test -v -run TestCLISoundNotifications ./cmd/ytmix/... && go test ./cmd/ytmix/...` — PASS (`0.054s`, all 7 subtests passed).

#### Phase Summary

Wired `--sound` into `CLIOptions` and `cliDeps.playSound` in `cmd/ytmix/main.go` with fail-fast validation, non-fatal completion/error playback, `context.Canceled` suppression, and complete isolation from `ytmix mcp`. Verified with `TestCLISoundNotifications`.

## Wave 2: Web UI Web Audio API Sound Controls & Documentation <!-- serial -->

**Triggered by:** User — Dec 6, 2026 06:22:30 AM PST

### Phase 2: Web UI Sound Controls, Web Audio Synthesis & Docs

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Dec 6, 2026 06:22:30 AM PST

- [x] Add compact Completion Sound controls to `internal/ui/assets/index.html` and matching styling in `internal/ui/assets/styles.css` (toggle checkbox default ON, preset `<select>` with `chime`/`tape`/`ding`/`ambient`, and `Preview` button).
- [x] Implement Web Audio API synthesis & autoplay unlock in `internal/ui/assets/app.js`:
  - Persist toggle (`ytmix.sound.enabled`, default `true`) and preset (`ytmix.sound.preset`, default `chime`) in `localStorage`.
  - Unlock/resume a dedicated `soundAudioCtx` synchronously inside `startRender()` (click handler) and `Preview` button click.
  - Synthesize matching `chime`, `tape`, `ding`, `ambient` presets and muted descending `E4 → C4` error cue via `OscillatorNode` + `GainNode` envelopes.
  - Trigger completion sound in the Mix SSE `"complete"` handler (`app.js`) and error cue in the Mix SSE `"error"` handler (only when `e.data` indicates a render failure, not a silent disconnect).
- [x] Add/update UI asset tests in `internal/ui/server_test.go` (`TestCompletionSoundAssets`) verifying the embedded HTML and JS contain the sound toggle, preset selector, preview button, storage keys, and SSE triggers.
- [x] Update `AGENTS.md` (package list for `internal/sound`) and `docs/specs/ytmix_technical_specification.md` (document `--sound` CLI flag and Web UI completion sound).

#### Verification Plan

- `gofmt -l .` — empty output (exit 0).
- `go vet ./...` — zero warnings (exit 0).
- `go test ./...` — all 11 packages pass (exit 0).
- `go build -o ytmix ./cmd/ytmix && rm -f ytmix` — builds cleanly (exit 0).
- `node --check internal/ui/assets/app.js` — syntax OK (exit 0).

#### Phase Summary

Added Editorial Mix Studio render-dock Completion Sound controls (`index.html`, `styles.css`), dedicated Web Audio API synthesis + `localStorage` persistence + click-handler autoplay unlock (`app.js`), embedded asset test `TestCompletionSoundAssets` (`internal/ui/server_test.go`), and documentation updates in `AGENTS.md` and `docs/specs/ytmix_technical_specification.md`.

## Final Recap

Implemented pure-Go completion and error sound notifications for [GCherry/ytmix#60](https://github.com/GCherry/ytmix/issues/60) across both execution surfaces:
- **CLI (`--sound`)**: Opt-in flag supporting `chime`, `tape`, `ding`, `ambient`, `bell`, `none`, and custom local `.wav` file paths via the new zero-dependency `internal/sound` leaf package (`44.1 kHz` 16-bit PCM WAV synthesis, injection-safe OS audio player dispatch, `5s` timeout, `CI` suppression, `context.Canceled` error-cue suppression, and non-fatal playback).
- **Web UI (`ytmix ui`)**: Enabled-by-default Completion Sound toggle, preset selector (`chime`, `tape`, `ding`, `ambient`), and `Preview` button in `.render-dock`, backed by a dedicated Web Audio API `AudioContext` unlocked on `Render Mix` click and persisted in `localStorage`.
- **MCP (`ytmix mcp`)**: Unchanged and strictly silent.

## Deployment Plan

Two-way door (standard PR merge to `main`, cleanly revertible via PR revert). No migrations, secrets, external dependencies, or post-merge manual steps required.

