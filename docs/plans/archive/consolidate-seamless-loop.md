# Consolidate Seamless Loop Module, Canonical 6s Default, and Streaming Staging

**Origin:** Dec 31, 2026 — [Issue #97](https://github.com/GCherry/ytmix/issues/97) (`refactor(mixer,loopgen,render,ui,mcp): consolidate Seamless Loop module, canonical 6s default, and streaming staging`)

Consolidate `Seamless Loop` orchestration into one cohesive module interface in `internal/mixer` (keeping `internal/loopgen` cloud adapters and `internal/render` local `$0.00` synthesis as zero-internal-import leaf packages), enforce one canonical `DefaultLoopDurationSec = 6.0` across all packages, CLI, Studio UI, and MCP, eliminate triple full-file `[]byte` buffering via streaming `io.TeeReader` + `os.OpenRoot` staging and confined `io.Copy` helpers, and align `internal/mcp/loop.go` to `camelCase` schemas with `effectStyle` / `layerMode` parity and fail-closed legacy `snake_case` input alias translation.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file to `docs/plans/archive/` per the `real-work` skill (Section 3).

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read [AGENTS.md](../../../AGENTS.md) before building or testing.

**Branch:** `refactor/consolidate-seamless-loop` off `origin/main` (`71941a1`).

**Domain docs:** [GLOSSARY.md](../../../GLOSSARY.md), [ADR 0001](../../adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md), [ADR 0002](../../adr/0002-embedded-http-ui-and-sse-telemetry.md), [ADR 0003](../../adr/0003-path-d-ffmpeg-auto-visualizer.md), [ADR 0004](../../adr/0004-per-track-media-segment-concat.md).

**Related skills:** `coordinator`, `real-work`, `tdd`, `code-review`.

## Open Questions

| # | Question | Owner | Resolve by | Blocking? |
|---|----------|-------|------------|-----------|
| _(none)_ | _(all open questions resolved)_ | — | — | — |

### Resolved

- **Q1 (MCP JSON schema & legacy `snake_case` aliases):** Resolved Dec 31, 2026 10:25:03 AM PST — User confirmed publishing canonical `camelCase` in MCP `InputSchema` (`tools/list`) and tool output JSON for `estimate_track_loop` and `generate_track_loop` while transparently accepting legacy `snake_case` input keys as aliases (rejecting duplicate canonical+legacy keys in the same call and unknown fields via `DecodeToolArgs`).
- **Q2 (Coordinator execution & merge gate):** Resolved Dec 31, 2026 10:25:03 AM PST — User confirmed running end-to-end through **Planner (Wave 0) → Engineering (Wave 1, `L1`) → Reviewer (`L2`) → Planner `Acceptance Check` (`T4`) → Release `pre-merge` (`Mode 1`)**, then halting before merging to `main` (`stop (person)`).
- **Q3 (VM toolchain setup):** Resolved Dec 31, 2026 10:30:17 AM PST — Installed `ffmpeg`/`ffprobe` (`6.1.1-3ubuntu5`) via `apt-get` and built `golangci-lint v2.15.0` with `GOTOOLCHAIN=go1.27.4` for CI-parity local lint and E2E verification.

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Canonical duration constants | Export `MinLoopDurationSec = 3.0`, `MaxLoopDurationSec = 10.0`, and `DefaultLoopDurationSec = 6.0` in both `internal/loopgen` and `internal/render` (`loop.go`, `loop_local.go`, `bpm.go`), and re-export `mixer.DefaultLoopDurationSec = render.DefaultLoopDurationSec` with compile-time equality assertions in `internal/mixer/loop.go` so leaf packages keep zero internal imports without drifting. |
| Canonical `mixer.LoopSpec` | Define `mixer.LoopSpec` with `camelCase` JSON tags for all 16 path-free `Seamless Loop` parameters; embed it in `mixer.LoopRequest` and `mcp.generateTrackLoopInput`, and decode directly into `mixer.LoopSpec` in `internal/ui` (deleting `ui.loopRequestDTO`). |
| Streaming staging, cache & copy helpers | Stream sources through `io.TeeReader` + `sha256.New()` into `os.OpenRoot` staging files (`SourcePath` / `SourceReader` / `SourceBytes`), hash via `loopgen.MediaDigests` + `ComputeCacheKeyWithDigests`, commit cached `.mp4` files atomically via `Cache.StoreReader` / `Cache.StoreFile`, stream cloud provider video downloads via `GenerateRequest.OutputVideoWriter`, and expose shared confined `io.Copy` helpers (`mixer.CopyFileToDirConfined`, `mixer.CopyFileConfined`, `copyFileIntoOpenRoot`), deleting `readFileInDir`, `readFileSafe`, `copyIntoDirConfined`, `writeBytesIntoDirConfined`, `readLocalFile`, and `copyFileToPath`. |
| Studio UI streaming & ADR-0002 guards | Stream multipart uploads via `saveUploadedPartInDir` into unique `lsrc_*` temp files inside the session temp dir (explicitly mapping oversize errors to HTTP `413` and removing temp files on error), replace `readTrackFallbackSource` with path-only `resolveTrackFallbackSource`, and keep all `ADR-0002` loopback/allowed-root/session-dir confinement and `originalSourcePath` regeneration intact. |
| MCP schema parity & alias policy | Publish canonical `camelCase` `InputSchema` and output structs on `estimate_track_loop` and `generate_track_loop`, add `effectStyle` (`warm-glow`, `rain-mist`, `ambient-drift`, `micro-parallax`) and `layerMode` (`fullscreen`, `card`) parity on both input and output, translate legacy `snake_case` input aliases fail-closed (rejecting duplicate canonical+legacy keys and unknown fields), and validate enums/bounds before calling `mixer.GenerateLoop`. |
| Leaf-package boundaries & deps | Keep `internal/loopgen` and `internal/render` as zero-internal-import leaf packages, keep `internal/ui` and `internal/mcp` decoupled, and add zero external dependencies. |

## Grill

**Recorded:** Dec 31, 2026 10:28:42 AM PST

### Design tree

```text
Issue #97 (Consolidate Seamless Loop Module, Canonical 6s Default, Streaming Staging)
├── Canonical Duration [Confirmed: DefaultLoopDurationSec = 6.0 across loopgen, render, mixer, CLI, UI, MCP]
│   ├── `loopgen.ClampDurationSec(0)` returns 6.0 (was 5.0)
│   ├── `render/bpm.go` `bpmDefaultFallbackSec` aliases `DefaultLoopDurationSec` (was 5.0)
│   └── Compile-time equality assertions in `internal/mixer/loop.go` prevent drift without breaking leaf boundaries
├── Shared Loop Spec & Streaming Seams [Confirmed: mixer.LoopSpec + io.TeeReader/os.OpenRoot/io.Copy]
│   ├── `loopgen`: `MediaDigests`, `ComputeCacheKeyWithDigests`, atomic `StoreReader`/`StoreFile`, `OutputVideoWriter` (G1, G2)
│   ├── `mixer`: `LoopSpec`, `SourcePath`/`SourceReader`/`SourceBytes`, `OutputDir`/`OutputPath`, `CopyFileToDirConfined`, `CopyFileConfined` (G3)
│   └── `segments.go`: `animateStaticVisualForConfig` passes `SourcePath` directly
├── Studio UI Streaming & ADR-0002 [Confirmed: saveUploadedPartInDir + path-only resolveTrackFallbackSource]
│   ├── Explicit HTTP 413 mapping for `saveUploadedPartInDir` oversize error + temp-file cleanup (G4)
│   └── Delete `loopRequestDTO`, `readFileInDir`, `readFileSafe`, `copyIntoDirConfined`, `writeBytesIntoDirConfined`
└── MCP Schema Parity [Confirmed: canonical camelCase + fail-closed snake_case input aliases]
    ├── Add `effectStyle` and `layerMode` with enum validation
    ├── Reject duplicate canonical+legacy keys and unknown fields (G5)
    └── Delete `readLocalFile` and `copyFileToPath`
```

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Check HTTP `200 <= StatusCode < 300` before streaming `dlResp.Body` into `req.OutputVideoWriter` in `gemini.go` and `fal.go`, and enforce `0 < n <= 128 MiB`, so API error payloads never corrupt `provider_raw.mp4`. | Phase 1A |
| G2 | Critical | Close temporary files before `os.Root.Rename` or `os.Root.Remove` in `Cache.StoreReader` and `copyFileIntoOpenRoot` so Windows CI passes without file-lock errors, and clean up temp files on any error/empty write without clobbering existing cached `loop.mp4`. | Phase 1A / Phase 1B |
| G3 | Critical | Enforce `ConfirmCostUSD` spend gate before reading `stagedSrc` into memory for paid cloud providers, and bound inline base64 cloud source reads to `64 MiB` with an explicit error above the limit. | Phase 1B |
| G4 | Critical | Map `saveUploadedPartInDir`'s oversize error (`"exceeds maximum allowed size"` or `written > maxUploadBytes`) explicitly to HTTP `413` and delete partial `lsrc_*` temp files on every failure/403/0-byte branch. | Phase 1C |
| G5 | Low-risk | Reject ambiguous duplicate canonical + legacy `snake_case` keys and unknown fields fail-closed in `decodeLoopToolArgs`, validating `motionPreset`, `effectStyle`, `layerMode`, `motionSubtlety`, `seamOverlapSec`, `durationSec`, `trackBpm`, and `confirmCostUsd` before calling `mixer.GenerateLoop`. | Phase 1C |

### Remaining (Other → Open Questions)

_(None — all product and design choices were confirmed with the user before writing this plan.)_

## Wave 0: Toolchain Setup, Branch Creation, Plan Authoring & Issue Claim <!-- serial -->

**Triggered by:** User (`/coordinator`) — Dec 31, 2026 10:28:42 AM PST

### Phase 0: Install Toolchain, Create Branch, Author Plan & Claim `#97`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Planner — Dec 31, 2026 10:28:42 AM PST

- [x] Install `ffmpeg`/`ffprobe` and `golangci-lint v2.15.0` (`GOTOOLCHAIN=go1.27.4`) in VM.
- [x] Verify `main` matches `origin/main` (`71941a1`) and create branch `refactor/consolidate-seamless-loop`.
- [x] Author `docs/plans/consolidate-seamless-loop.md` with same-turn `## Grill` (`G1`–`G5`) and register it in `docs/plans/README.md`.
- [x] Triage and claim [Issue #97](https://github.com/GCherry/ytmix/issues/97) (`@GCherry`, `ready-for-agent`, `work-started`, remove `needs-triage`, post kickoff comment).

#### Verification Plan

- `ffmpeg -version`, `ffprobe -version`, and `"$(go env GOPATH)/bin/golangci-lint" --version` (`v2.15.0`) succeed.
- `git branch --show-current` outputs `refactor/consolidate-seamless-loop`.
- `gh issue view 97 -R GCherry/ytmix --json assignees,labels,comments` confirms `@GCherry`, `ready-for-agent`, `work-started`, and kickoff comment.

#### Phase Summary

Installed `ffmpeg`/`ffprobe` (`6.1.1-3ubuntu5`) and `golangci-lint v2.15.0` (built with `go1.27.4`), verified `main` matched `origin/main` (`71941a1`), created isolated branch `refactor/consolidate-seamless-loop`, authored this plan with `## Grill` (`G1`–`G5`), registered it in `docs/plans/README.md`, and claimed Issue #97 (`@GCherry`, `ready-for-agent`, `work-started`, kickoff comment `issuecomment-8262283096`).

## Wave 1: Consolidate Seamless Loop Module, 6s Default & Streaming Staging <!-- serial -->

**Triggered by:** User (`/coordinator`) — Dec 31, 2026 10:28:42 AM PST

### Phase 1A: `internal/loopgen` & `internal/render` Canonical `6.0s` Default and Streaming Storage

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 31, 2026 10:28:42 AM PST

- [x] Export `MinLoopDurationSec = 3.0`, `MaxLoopDurationSec = 10.0`, `DefaultLoopDurationSec = 6.0`, and `GenerateRequest.OutputVideoWriter` in `internal/loopgen/loopgen.go`; update `ClampDurationSec` to default to `DefaultLoopDurationSec`.
- [x] Update `internal/loopgen/gemini.go` and `internal/loopgen/fal.go` to use duration constants and stream video payloads into `OutputVideoWriter` (checking HTTP 2xx before copying, enforcing `0 < n <= 128 MiB`).
- [x] Add `MediaDigests`, `ComputeCacheKeyWithDigests`, atomic `Cache.StoreReader`, and `Cache.StoreFile` in `internal/loopgen/cache.go`; delegate `ComputeCacheKey` and `Cache.Store` to them.
- [x] Export `render.DefaultLoopDurationSec = 6.0` in `internal/render/loop.go` and update `loop.go`, `loop_local.go`, and `bpm.go` (`bpmDefaultMinLoopSec`, `bpmDefaultMaxLoopSec`, `bpmDefaultFallbackSec`, `targetMid`).
- [x] Update/add unit tests in `internal/loopgen/loopgen_test.go`, `internal/render/bpm_test.go`, and `internal/render/loop_test.go` covering `6.0s` default, digest parity, streaming `StoreReader`/`StoreFile` atomicity, and `OutputVideoWriter` streaming/error safety.

#### Verification Plan

- `go test -race -count=1 ./internal/loopgen ./internal/render` exits `0`.

#### Phase Summary

Exported canonical `MinLoopDurationSec`, `MaxLoopDurationSec`, and `DefaultLoopDurationSec = 6.0` in both leaf packages, added streaming `OutputVideoWriter` support with pre-copy HTTP 2xx and `128 MiB` guards in `gemini.go` and `fal.go`, added `MediaDigests` / `ComputeCacheKeyWithDigests` / atomic `StoreReader` / `StoreFile` in `cache.go`, and added unit tests covering all new behaviors. Verified with `go test -race -count=1 ./internal/loopgen ./internal/render` (exit `0`: `internal/loopgen 1.108s`, `internal/render 59.425s`).

### Phase 1B: Deepen `internal/mixer/loop.go` & `internal/mixer/segments.go`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 31, 2026 10:28:42 AM PST

- [x] Add `DefaultLoopDurationSec`, compile-time `loopgen`/`render` constant parity assertions, canonical `LoopSpec`, streaming `LoopRequest` fields (`SourcePath`/`SourceReader`/`SourceBytes`/`OutputDir`/`OutputPath`), and `LoopResult.OutputPath` in `internal/mixer/loop.go`.
- [x] Add shared confined streaming helpers (`copyFileIntoOpenRoot`, `CopyFileToDirConfined`, `CopyFileConfined`, `resolveLoopOutputCopy`) in `internal/mixer/loop.go` with unbroken `os.Root` subdirectory confinement via `root.OpenRoot`, symlink same-file detection, unique atomic temp files, and Windows-safe `Close()` before `Rename()`.
- [x] Refactor `GenerateLoop` to stream sources through `io.TeeReader` + `sha256.New()` into `stageRoot`, look up cache by `ComputeCacheKeyWithDigests`, enforce `ConfirmCostUSD` before bounded (`64 MiB`) cloud inline reads, stream cloud downloads into `provider_raw.mp4` via `OutputVideoWriter`, stream `normalized_loop.mp4` into `cache.StoreReader`, and stream-copy to `OutputPath` via `resolveLoopOutputCopy`.
- [x] Refactor `animateStaticVisualForConfig` in `internal/mixer/segments.go` to pass `SourcePath` directly without `os.OpenRoot`/`ReadFile`.
- [x] Update and expand `internal/mixer/loop_test.go` for `LoopSpec`, un-snapped `6.0s` default duration, streaming `SourceReader`/`SourcePath` cache parity, `OutputDir` traversal rejection, and streaming cloud provider mock download (with `-`/`NUL` encoder-probe guard).

#### Verification Plan

- `go test -race -count=1 -run 'TestEstimateLoop|TestGenerateLoop' ./internal/mixer` exits `0` (with `RealFFmpeg` tests split cleanly without `-race` to stay within the 600s VM timeout).

#### Phase Summary

Consolidated `Seamless Loop` orchestration in `internal/mixer/loop.go` around `LoopSpec` and streaming file staging/caching/output copies, removed full-file `ReadFile` slurping from `animateStaticVisualForConfig`, tightened `resolveLoopOutputCopy` subdirectory confinement via `root.OpenRoot` + shared `copyFileIntoOpenRoot`, and fixed a stray `internal/mixer/-` file caused by an unguarded encoder probe in `TestGenerateLoopCloudProviderStreaming`. Verified:
- `go test -v -race -count=1 -run '^(TestEstimateLoop|TestGenerateLoopSpendConfirmationGate|TestGenerateLoopProbesRealClipDurationAndFrameCount|TestGenerateLoopDefault6sAndStreamingParity|TestGenerateLoopCloudProviderStreaming|TestGenerateLoopInvokesPipeFramesAndPreservesCardDims)$' ./internal/mixer` — exit `0` (`84.363s`).
- `go test -v -count=1 -run '^TestGenerateLoop.*RealFFmpeg$' ./internal/mixer` — exit `0` (`73.281s`: `TestGenerateLoopLocalRealFFmpeg 12.75s`, `TestGenerateLoopArtCardSquareRealFFmpeg 60.51s`; run without `-race` locally after a combined `-race` run hit the 600s command timeout alongside `TestE2E`, matching `collapse-mix-estimation-seam.md` precedent).
- `go test -race -count=1 -run 'TestGenerateLoop(Default6sAndStreamingParity|CloudProviderStreaming)' ./internal/mixer` (post-polish re-run) — exit `0` (`2.064s`).

### Phase 1C: Collapse Helpers & Deepen `internal/ui/handlers_loop.go` and `internal/mcp/loop.go`

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 31, 2026 10:28:42 AM PST

- [x] Delete `loopRequestDTO`, `readFileInDir`, `readFileSafe`, `copyIntoDirConfined`, and `writeBytesIntoDirConfined` from `internal/ui/handlers_loop.go`; decode directly into `mixer.LoopSpec`.
- [x] Stream multipart loop uploads via `saveUploadedPartInDir` into unique `lsrc_*` temp files in session `tempDir` (mapping oversize errors to HTTP `413` and removing temp files on every failure/reject/0-byte path), replace `readTrackFallbackSource` with path-only `resolveTrackFallbackSource` preserving `ADR-0002` checks, promote uploads for `originalSourcePath`, and pass `SourcePath`/`OutputDir`/`OutputPath` to `mixer.GenerateLoop`.
- [x] Delete `readLocalFile` and `copyFileToPath` from `internal/mcp/loop.go`; publish canonical `camelCase` `InputSchema` and output structs with `effectStyle` and `layerMode` parity (input + output); add fail-closed `decodeLoopToolArgs` translating legacy `snake_case` input aliases (rejecting duplicate canonical+legacy keys and unknown fields) plus strict enum/bound validation.
- [x] Update and expand `internal/ui/handlers_loop_test.go` (default `6.0s` estimate = `$0.62`, multipart oversize `413` with zero leaked `lsrc_*` files, omitted `durationSec` = `6.0s`) and `internal/mcp/loop_test.go` (`tools/list` `camelCase` schema, `camelCase` + legacy `snake_case` alias calls, duplicate/unknown/invalid-enum rejections, `effectStyle` + `layerMode: "card"` `1080x1080` output, streaming `outputPath`).

#### Verification Plan

- `go test -race -count=1 ./internal/mcp ./internal/ui` exits `0`.

#### Phase Summary

Collapsed all duplicate byte-slurp/copy helpers in `internal/ui/handlers_loop.go` and `internal/mcp/loop.go`, wired streaming multipart uploads (`saveUploadedPartInDir`, explicit HTTP `413` oversize cleanup) and path-only fallback resolution while keeping `ADR-0002` loopback/allowed-root/session-dir confinement intact, and aligned MCP loop tools to canonical `camelCase` schemas and responses (`effectStyle`/`layerMode` parity + fail-closed `snake_case` input aliases). Fixed one `errcheck` hit in `internal/ui/handlers_loop_test.go:653` and added `effectStyle`/`layerMode` fields to `generateTrackLoopResult`. Verified:
- `go test -race -count=1 ./internal/mcp` — exit `0` (`97.810s`), plus post-polish re-run `go test -race -count=1 -run 'Test(RegisterLoopToolsEstimate|LoopToolsSchemaCamelCaseAndGenerateParity)' ./internal/mcp` — exit `0` (`1.383s`).
- `go test -race -count=1 ./internal/ui` — exit `0` (`23.515s`, re-run after `errcheck` fix).

### Phase 1D: Spec Sync, Full Verification & Issue/Plan Write-Back

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 31, 2026 10:28:42 AM PST

- [x] Update `docs/specs/ytmix_technical_specification.md` (line 56 `6s` default, lines 106–110 `DefaultLoopDurationSec` / `mixer.LoopSpec` / streaming staging, line 145 MCP `camelCase` parity + `snake_case` aliases).
- [x] Run `gofmt -l .`, `go vet ./...`, `"$(go env GOPATH)/bin/golangci-lint" run`, `go build ./...`, `GOOS=darwin go build ./...`, `GOOS=windows go build ./...`, structural boundary checks, deleted-helper `rg` check, `guard.py --check-probes`, full `-race` unit test suites, and real-FFmpeg `TestE2E` suites in `internal/mixer`.
- [x] Sync all 5 `- [x]` checkboxes on [Issue #97](https://github.com/GCherry/ytmix/issues/97), fill `## Final Recap` and `## Deployment Plan`, commit cleanly on `refactor/consolidate-seamless-loop`, and verify `guard.py --check-clean`.

#### Verification Plan

- `gofmt -l .` produces empty output; `go vet ./...`, `golangci-lint run` (`0 issues.`), cross-OS builds, `guard.py --check-probes`, and structural checks all exit `0`.
- `rg -n '\b(loopRequestDTO|readFileInDir|readFileSafe|copyIntoDirConfined|writeBytesIntoDirConfined|readLocalFile|copyFileToPath|bpmDefaultFallbackSec = 5)\b' cmd/ internal/` returns zero matches.
- All unit test suites (`-race`) and `TestE2E` suites pass with exit `0`.

#### Phase Summary

Synced `docs/specs/ytmix_technical_specification.md` and completed full verification (exact outputs below):
- `gofmt -l .` — exit `0` (empty output)
- `go vet ./...` — exit `0`
- `"$(go env GOPATH)/bin/golangci-lint" run` (`v2.15.0`, `go1.27.4`) — exit `0` (`0 issues.`, re-run after polish edits)
- `go build ./...`, `GOOS=darwin go build ./...`, `GOOS=windows go build ./...` — exit `0`
- `git diff go.mod go.sum` — empty
- `go list -f '{{.Imports}}' ./internal/loopgen` / `./internal/render` — zero `github.com/GCherry/ytmix/internal/` imports; `internal/ui` and `internal/mcp` decoupled
- `rg -n '\b(loopRequestDTO|readFileInDir|readFileSafe|copyIntoDirConfined|writeBytesIntoDirConfined|readLocalFile|copyFileToPath|bpmDefaultFallbackSec = 5)\b' cmd/ internal/` — exit `0` (`NONE`)
- `python3 /home/antigravity/GCherry/chill-hq/bin/guard.py --check-probes --root /home/antigravity/GCherry/ytmix --base origin/main` — exit `0` (`[PASS] Zero [DEBUG-...] probes detected.`)
- `go test -race -count=1 ./internal/loopgen ./internal/render` — exit `0` (`1.108s`, `59.425s`)
- `go test -race -count=1 ./cmd/... ./internal/audio ./internal/mixjob ./internal/probe ./internal/sound ./internal/subtitle` — exit `0` (`1.307s`, `1.113s`, `1.075s`, `1.209s`, `1.834s`, `1.132s`)
- `go test -race -count=1 ./internal/mcp` — exit `0` (`97.810s`), post-polish loop tests `1.383s`
- `go test -race -count=1 ./internal/ui` — exit `0` (`23.515s`)
- `go test -race -count=1 -skip '^(TestE2E|TestEstimateLoop|TestGenerateLoop)' ./internal/mixer` — exit `0` (`32.520s`)
- `go test -v -race -count=1 -run '^(TestEstimateLoop|TestGenerateLoopSpendConfirmationGate|TestGenerateLoopProbesRealClipDurationAndFrameCount|TestGenerateLoopDefault6sAndStreamingParity|TestGenerateLoopCloudProviderStreaming|TestGenerateLoopInvokesPipeFramesAndPreservesCardDims)$' ./internal/mixer` — exit `0` (`84.363s`), post-polish `2.064s`
- `go test -v -count=1 -run '^TestGenerateLoop.*RealFFmpeg$' ./internal/mixer` — exit `0` (`73.281s`: verified locally without `-race` to stay within the 600s command limit; GitHub Actions `test` omits `ffmpeg` and `e2e` runs `-run TestE2EPipeline` only)
- `go test -race -count=1 -v -run TestE2E ./internal/mixer` — exit `0` (`562.620s`: `TestE2EPipeline 325.88s`, `TestE2ESegmentedPerTrackMedia 40.39s`, `TestE2ESegmentedAnimatedLoopAndBeatReactive 195.18s`)

## Final Recap

- **What changed:** Consolidated `Seamless Loop` orchestration behind `mixer.LoopSpec` and `mixer.GenerateLoop` while keeping `internal/loopgen` and `internal/render` as zero-internal-import leaf packages and `internal/ui`/`internal/mcp` decoupled. Unified `DefaultLoopDurationSec = 6.0` (`MinLoopDurationSec = 3.0`, `MaxLoopDurationSec = 10.0`) across `loopgen`, `render`, `mixer` (with compile-time parity assertions), CLI, Studio UI, and MCP—fixing the silent `5.0s` vs. `6.0s` mismatch. Eliminated triple full-file `[]byte` buffering via `io.TeeReader` + `sha256.New()` staging, `loopgen.ComputeCacheKeyWithDigests`, atomic `Cache.StoreReader` / `Cache.StoreFile`, streaming `OutputVideoWriter` downloads in `gemini.go` / `fal.go` (HTTP 2xx check before copy, `128 MiB` cap), streaming Studio UI multipart uploads (`saveUploadedPartInDir`, explicit HTTP `413` oversize cleanup), path-only `resolveTrackFallbackSource`, and shared confined `io.Copy` helpers (`copyFileIntoOpenRoot`, `CopyFileToDirConfined`, `CopyFileConfined`), deleting `loopRequestDTO`, `readFileInDir`, `readFileSafe`, `copyIntoDirConfined`, `writeBytesIntoDirConfined`, `readLocalFile`, and `copyFileToPath`. Aligned `internal/mcp/loop.go` to canonical `camelCase` schemas and outputs with `effectStyle`/`layerMode` parity and fail-closed legacy `snake_case` input alias translation.
- **Verification:** `gofmt -l .`, `go vet ./...`, `golangci-lint run` (`0 issues.`), cross-OS builds (`linux`, `darwin`, `windows`), structural import/helper/probe guards, all 11 package `-race` test suites, `TestGenerateLoop.*RealFFmpeg` (`73.281s`, no `-race` locally to avoid 600s timeout), and full real-FFmpeg `TestE2E` (`562.620s`) all passed.
- **Issues caught and resolved during Wave 1:** (1) Fixed `errcheck` on `setSessionTrackMedia` in `internal/ui/handlers_loop_test.go:653`; (2) removed stray `internal/mixer/-` file and guarded `-`/`NUL` encoder probes in `TestGenerateLoopCloudProviderStreaming`; (3) tightened `resolveLoopOutputCopy` subdirectory confinement via `root.OpenRoot` + `copyFileIntoOpenRoot`; (4) added normalized `effectStyle`/`layerMode` output fields to MCP `generateTrackLoopResult`.
- **L2 Round 1 Review fixes (`1922775`):** (1) Enforced strict `requireJSONContentType(r)` (HTTP `415`) on non-multipart `parseLoopGeneratePayload` (`internal/ui/handlers_loop.go:309-311`) with regression test in `internal/ui/handlers_loop_test.go`; (2) rejected wrong-case JSON keys in `decodeLoopToolArgs` (`internal/mcp/loop.go`) with regression test in `internal/mcp/loop_test.go`; (3) returned `bool` from `launchAsyncLoopJob` for airtight `lsrc_*` temp cleanup on `NewOpaqueID` failure; (4) dropped redundant `exceeds maximum allowed size` check already covered by `isPayloadTooLarge`; (5) added guarded `defer` for `srcCloser` (`internal/mixer/loop.go`), explicit `info.IsDir()` check in `Cache.StoreFile` (`internal/loopgen/cache.go`), and `OutputVideoWriter` discard-on-error doc comment (`internal/loopgen/loopgen.go`); (6) clarified CI coverage note for `TestGenerateLoop.*RealFFmpeg`. Re-verified: `gofmt -l .`, `go vet ./...`, `golangci-lint run` (`0 issues.`), `go test -race -count=1 ./internal/loopgen ./internal/mcp ./internal/ui` (`1.111s`, `72.619s`, `21.408s`), and `go test -race -count=1 -run 'TestEstimateLoop|TestGenerateLoopSpendConfirmationGate|TestGenerateLoopProbesRealClipDurationAndFrameCount|TestGenerateLoopDefault6sAndStreamingParity|TestGenerateLoopCloudProviderStreaming' ./internal/mixer` (`1.754s`) all exited `0`.
- **L2 Round 2 Review & Acceptance Check (`T4`):** Reviewer Round 2 (`71941a1...1922775`) passed Axis 1 (Standards: `PASS`) and Axis 2 (Spec: `PASS`) with zero blocking findings. Planner `Acceptance Check` (`T4`) on `1922775` returned `Overall: PASS (all met)`.

## Deployment Plan

- Two-way-door internal refactor on branch `refactor/consolidate-seamless-loop` off `origin/main` (`71941a1`); zero new external dependencies, env vars, or persisted schema migrations.
- Archived to `docs/plans/archive/consolidate-seamless-loop.md` during **Release (`Mode 1 — pre-merge`)**, pushed to `origin`, PR opened targeting `main` with `Closes #97`, GitHub Actions CI watched until green, and paused for human merge approval (`stop (person)`). Note: open PR #109 (`refactor/deepen-mixjob-pubsub-sse`) overlaps `internal/ui/handlers_loop.go` (`launchAsyncLoopJob` / `handleLoopJobEvents`), `internal/ui/handlers_loop_test.go`, and `docs/plans/archive/README.md`; resolve cleanly in whichever PR merges second. Roll back cleanly via `git revert` if ever needed.
