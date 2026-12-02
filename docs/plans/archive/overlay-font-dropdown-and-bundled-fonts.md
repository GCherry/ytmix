# Overlay Font Dropdown & Bundled Open-Licensed Fonts

**Origin:** Dec 2, 2026 — [Issue #65](https://github.com/GCherry/ytmix/issues/65) (`feat(ui,subtitle,render): add Overlay Font dropdown of accessible system fonts and bundle additional fonts`)

Replace the plain free-text `Overlay Font` (`--font-name`) input in Editorial Mix Studio with a grouped, searchable font picker backed by pure-Go cross-platform system font discovery (`GET /api/fonts`), embed a curated set of SIL OFL open-licensed fonts via `//go:embed` served to the Web UI via `@font-face`, and pass `fontsdir=` to FFmpeg's `libass` `subtitles=` filter across every `Rendering Path` (single-pass and segmented) so live `Title Overlay` previews match rendered `.mp4` output 1:1.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the `real-work` skill (Section 3) to `docs/plans/archive/overlay-font-dropdown-and-bundled-fonts.md`.

**Repo:** `GCherry/ytmix` (`/home/antigravity/GCherry/ytmix`) — read `AGENTS.md` before building or testing.

**Branch:** `feature/overlay-font-dropdown-and-bundled-fonts` off `main` (worktree: `.worktrees/feature-overlay-font-dropdown-and-bundled-fonts` if parallel work is active).

**Domain docs:** `GLOSSARY.md`, `docs/adr/0001-ffmpeg-rendering-paths-and-ass-subtitles.md`, `docs/adr/0002-embedded-http-ui-and-sse-telemetry.md`, `docs/adr/0004-per-track-media-segment-concat.md`.

**Related skills:** `tdd` (unit tests for SFNT parser, discovery, filter builder, HTTP handlers), `code-review` (pre-merge Standards + Spec review), `real-work` (plan write-back & archival).

## Open Questions

_(All Wave 0 Open Questions resolved — see `### Resolved` below.)_

### Resolved

| # | Question | Resolution |
|---|----------|------------|
| 1 | **Bundled font lineup & size budget** | Resolved Dec 2, 2026 01:38:00 PM PST — User confirmed the 6-font SIL OFL 1.1 Regular-weight `.ttf` starter set (`Inter`, `Playfair Display`, `Oswald`, `JetBrains Mono`, `Space Grotesk`, `Cinzel`; ~0.6–1.2 MB embedded total). |
| 2 | **Per-Track `#track-ov-font` & CLI `--list-fonts` scope** | Resolved Dec 2, 2026 01:38:00 PM PST — User confirmed **Yes** to both: upgrade per-Track `#track-ov-font` to share the same font picker (blank = inherit `Mix` default) and add CLI `--list-fonts` (mirroring `--list-visualizers`). MCP `list_fonts` remains out of scope. |
| 3 | **Sequencing with open PR #85** | Resolved Dec 2, 2026 01:38:00 PM PST — User confirmed waiting for PR #85 (`refactor/mix-plan-mixer-partition`, #55) to merge into `main` before cutting the feature branch and starting Wave 1. |
| 4 | **Triage label & claim state for Issue #65** | Resolved Dec 2, 2026 01:38:00 PM PST — Transitioned Issue #65 from `needs-triage` → `ready-for-agent` with a durable `AGENT-BRIEF` comment; defer `@me` + `work-started` until Wave 1 starts post-PR #85. |
| G1 | Where should bundled fonts and pure-Go system font discovery live without violating `ytmix`'s acyclic package graph? | Resolved Dec 2, 2026 01:35:00 PM PST — Place in leaf package `internal/subtitle` (zero internal imports, `$gostd` only); keep `internal/render` a leaf by passing `fontsDir string` to a shared `BuildSubtitlesFilter(assPath, fontsDir)` helper. See **Grill** `G1`. |
| G2 | How to enumerate host fonts cross-platform without CGo or adding external `go.mod` dependencies? | Resolved Dec 2, 2026 01:35:00 PM PST — Implement a bounded pure-Go SFNT/TrueType/TTC `name` table reader (`nameID=16` / `nameID=1`) scanning standard OS font directories (`Windows`, `macOS`, `Linux`). See **Grill** `G2`. |
| G3 | Which FFmpeg `subtitles=` call sites must receive `fontsdir=`? | Resolved Dec 2, 2026 01:35:00 PM PST — All 7 call sites across `internal/render` (`render.go`, `visualizer.go` ×3 including preview PNG, `viz_pipe.go` ×2, `segments.go`) unified behind `render.BuildSubtitlesFilter(assPath, fontsDir)`. See **Grill** `G3`. |
| G4 | How should multi-word font names and untrusted font filenames be handled in `.ass`, FFmpeg filters, CSS, and HTTP routes? | Resolved Dec 2, 2026 01:35:00 PM PST — Keep `sanitizeFontName` stripping `,`/`\r`/`\n`; escape `fontsDir` via `EscapeFFmpegFilterPath` (ADR-0001 Windows `C\:/` rules); quote `fontFamily` in `app.js` (`"${font}", sans-serif`); serve bundled fonts strictly by allowlisted slug/filename from `embed.FS` (no path traversal). See **Grill** `G4`. |

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| **Pure-Go / Zero CGo & `depguard`** | No new external dependencies (`$gostd` only for SFNT `name` table parsing, OS font directory scanning, and `//go:embed`). Passes `.golangci.yml` strict `depguard` and `CGO_ENABLED=0`. |
| **Package boundaries (acyclic)** | `internal/subtitle` owns bundled font `embed.FS`, license metadata, pure-Go SFNT discovery, and `MaterializeBundledFonts(dir)`. `internal/render` remains a leaf package and owns `BuildSubtitlesFilter(assPath, fontsDir)`. `internal/mixer` materializes bundled fonts into the per-run `tempDir` (auto-cleaned via `defer os.RemoveAll(tempDir)`) and passes `fontsDir` to `internal/render`. |
| **Bundled SIL OFL 1.1 lineup** | 6 curated Regular-weight `.ttf` fonts (~0.6–1.2 MB embedded total) with `OFL.txt` attribution: `Inter` (modern sans), `Playfair Display` (editorial serif), `Oswald` (condensed display), `JetBrains Mono` (monospace), `Space Grotesk` (lo-fi/geometric), `Cinzel` (cinematic serif). |
| **FFmpeg `subtitles=` filter contract** | `BuildSubtitlesFilter(assPath, fontsDir)` omits `:fontsdir=` when `fontsDir == ""` (preserving byte-for-byte backwards compatibility with existing unit tests) and emits `subtitles='<escapedAss>':fontsdir='<escapedDir>'` when non-empty across all 7 `subtitles=` call sites (Path B, Path C, Path D black/filtergraph/preview/pipe, and segmented renders). |
| **API contract (`GET /api/fonts` & bundled font serving)** | `GET /api/fonts` returns JSON `{ "defaultFont": "Arial", "bundled": [...], "system": [...] }` (cached via `sync.Once` on `ui.Server`). Bundled `.ttf` files are served from `embed.FS` at `GET /api/fonts/bundled/{file}` with allowlist validation, `Content-Type: font/ttf`, and `Cache-Control: public, max-age=86400`, plus dynamic `@font-face` registration in the Web UI. |
| **UI & CLI scope** | Upgrade both global `#font-name-input` and per-Track `#track-ov-font` (with explicit blank / `Inherit Mix Default`) to the searchable grouped font picker; add CLI `--list-fonts` flag mirroring `--list-visualizers`. Keep MCP `list_fonts` out of scope. |
| **Fallback & custom font entry** | Preserves `"Arial"` as default `FontName` and allows typing any custom font family name in the combobox so existing CLI/UI/saved workflows never break. |
| **PR #85 sequencing** | Wait for open PR #85 (`refactor/mix-plan-mixer-partition`, #55) to merge into `main` before creating `feature/overlay-font-dropdown-and-bundled-fonts` and starting Wave 1. |

## Grill

**Recorded:** Dec 2, 2026 01:35:00 PM PST

### Design tree

```text
Issue #65: Overlay Font Dropdown & Bundled Fonts
├── 1. Package Ownership & Dependency Graph
│   ├── [G1 Critical] Leaf package placement (`internal/subtitle` for fonts/discovery, `internal/render` takes `fontsDir string`)
│   └── [G2 Critical] Pure-Go zero-CGo discovery (SFNT/TTC `name` table parser + standard OS dirs; zero new `go.mod` deps)
├── 2. FFmpeg Rendering & Subtitle Contract
│   ├── [G3 Critical] All 7 `subtitles=` call sites unified via `render.BuildSubtitlesFilter(assPath, fontsDir)`
│   └── [G4 Critical] Escaping & security (Windows `EscapeFFmpegFilterPath` on `fontsdir`, `.ass` sanitization, CSS quoting, `embed.FS` allowlist)
├── 3. Bundled Font Assets & Licensing
│   ├── [Q1 Other] Curated SIL OFL 1.1 lineup & binary size budget (6 Regular `.ttf` fonts vs. alternatives)
│   └── [G5 Low-risk] License attribution embedded alongside font assets + repo notice
├── 4. UI / CLI / MCP Surface
│   ├── [G6 Low-risk] Cached `GET /api/fonts` (`sync.Once`), `@font-face` 1:1 preview parity, `--font-name` CLI preview sync
│   └── [Q2 Other] Upgrade per-Track `#track-ov-font` picker + add CLI `--list-fonts` flag (MCP out of scope)
└── 5. Delivery & Repo Coordination
    ├── [Q3 Other] Sequence Wave 1 after open PR #85 (`refactor/mix-plan-mixer-partition`) merges
    └── [Q4 Other] GitHub Issue #65 triage transition (`ready-for-agent` vs. immediate `work-started`)
```

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Keep `internal/subtitle` and `internal/render` as acyclic leaf packages per `AGENTS.md`: font catalog + SFNT discovery + `MaterializeBundledFonts` in `internal/subtitle`; `BuildSubtitlesFilter(assPath, fontsDir)` in `internal/render`. | Decisions / Wave 1 (Phases 1A, 1B) |
| G2 | Critical | Parse OpenType/TrueType/TTC `name` tables in pure Go (`$gostd` only) with bounded seeks/file-size caps across Windows/macOS/Linux font directories — no CGo, no `fc-list` hard dependency, no `depguard` exceptions. | Decisions / Phase 1A |
| G3 | Critical | Unify all 7 `subtitles=` filter builders (`render.go`, `visualizer.go` ×3, `viz_pipe.go` ×2, `segments.go`) behind `render.BuildSubtitlesFilter(assPath, fontsDir)` so single-pass, Path D preview PNG, and segmented renders resolve bundled fonts identically. | Decisions / Phase 1B |
| G4 | Critical | Enforce ADR-0001 `EscapeFFmpegFilterPath` on `fontsDir`, preserve `sanitizeFontName`, quote multi-word `fontFamily` in `app.js`, and restrict `/api/fonts/bundled/{file}` to an exact allowlist map from `embed.FS` (fail-closed `404`). | Decisions / Phases 1B, 2, 3 |
| G5 | Low-risk | Bundle SIL OFL 1.1 license text (`OFL.txt`) with the embedded font assets and document attribution in the repository. | Phase 1A |
| G6 | Low-risk | Cache host font discovery on `ui.Server` via `sync.Once` (matching `cachedEncoder` / `cachedFilters`) so `/api/fonts` does not rescan OS font directories on every request. | Decisions / Phase 3 |

### Remaining (Other → Open Questions)

Mirrored in **Open Questions** (`#1`–`#4`) above and asked of the user at the Wave 0 gate:
1. Bundled SIL OFL font lineup & binary size budget (`#1`, Blocking)
2. Per-Track `#track-ov-font` combobox + CLI `--list-fonts` inclusion (`#2`, Blocking)
3. Sequencing with open PR #85 (`#3`, Blocking)
4. Issue #65 triage transition / claim state (`#4`, Non-blocking)

## Parallel Execution

| Wave | Phases | Parallel? | Agent count | Gate |
|------|--------|-----------|-------------|------|
| **0** | 0 | No | 1 | User approves plan & answers Open Questions #1–#3 |
| **1** | 1A, 1B | **Yes** | 2 | After Wave 0 (and PR #85 merge if sequenced) |
| **2** | 2 | No | 1 | After Wave 1 (`internal/subtitle` + `internal/render` green) |
| **3** | 3 | No | 1 | After Wave 2 (`internal/mixer` + CLI green) |
| **4** | 4 | No | 1 | After Wave 3 (full E2E, lint, `code-review`, PR) |

## Wave 0: Triage, Scope Lock & Branch Prep <!-- serial -->

**Triggered by:** User — Dec 2, 2026 01:35:00 PM PST

### Phase 0: Approve Scope, Triage Issue #65 & Prepare Feature Branch

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Dec 2, 2026 01:35:00 PM PST

- [x] Resolve **Open Questions** `#1`–`#4` with the user and record answers in **Decisions (confirmed)** / **Resolved**.
- [x] Update GitHub Issue #65 labels (`needs-triage` → `ready-for-agent`) and post durable `AGENT-BRIEF` comment (`#issuecomment-7359577914`). *(Claim `@me` + `work-started` + kickoff comment when Wave 1 starts after PR #85 merges.)*
- [x] Once PR #85 (`refactor/mix-plan-mixer-partition`, #55) merges to `main`, pull `main`, claim Issue #65 (`@me` + `work-started`), and create feature branch `feature/overlay-font-dropdown-and-bundled-fonts`.

#### Verification Plan

- `gh issue view 65 -R GCherry/ytmix --json labels,assignees` → `labels: ["enhancement", "ready-for-agent", "work-started"]`, `assignees: ["GCherry"]` (exit 0).
- `git status -sb` → `## feature/overlay-font-dropdown-and-bundled-fonts` off `main` @ `12d99b0` (exit 0).

#### Phase Summary

All 4 Wave 0 Open Questions resolved and locked in **Decisions (confirmed)**. Issue #65 triaged to `ready-for-agent`, claimed with `@me` + `work-started` + kickoff comment (`#issuecomment-7359604316`), and feature branch `feature/overlay-font-dropdown-and-bundled-fonts` created cleanly off `main` @ `12d99b0` (post-PR #85 merge). Ready for Wave 1.

## Wave 1: Core Font Catalog, System Discovery & Subtitle Filter `fontsdir=` <!-- parallel: up to 2 tracks -->

**Triggered by:** Agent — Dec 2, 2026 01:35:00 PM PST

### Phase 1A: Pure-Go Font Discovery & Embedded SIL OFL Fonts (`internal/subtitle`)

Status: Complete
**Triggered by:** Agent — Dec 2, 2026 01:40:00 PM PST

- [x] Vendor the approved curated SIL OFL 1.1 `.ttf` font files + `OFL.txt` license attribution under `internal/subtitle/fonts/` and embed via `//go:embed fonts/*.ttf fonts/OFL.txt`.
- [x] Define `FontInfo` (`Family`, `Category`, `File`, `Bundled`) and `FontCatalog` (`DefaultFont`, `Bundled`, `System`) types in `internal/subtitle/fonts.go`.
- [x] Implement `BundledFonts() []FontInfo`, `BundledFontBytes(file string) ([]byte, string, bool)` (exact allowlist lookup, zero path traversal), and `MaterializeBundledFonts(baseDir string) (string, error)` (writes embedded `.ttf` files with `0600` perms into `filepath.Join(baseDir, "fonts")`).
- [x] Implement bounded pure-Go SFNT/TrueType/TTC `name` table parser in `internal/subtitle/font_sfnt.go` (`nameID=16` preferred over `nameID=1`; handles UTF-16BE Windows/Unicode and Mac Roman encodings; enforces max file/table bounds).
- [x] Implement cross-platform `DiscoverSystemFonts(goos string, extraDirs ...string) []string` and `ListFonts(goos string) FontCatalog` scanning standard Windows, macOS, and Linux font directories, deduplicating case-insensitively (excluding bundled families from `System`), sorting alphabetically, and bounding walk depth/symlinks.
- [x] Write table-driven unit tests (`internal/subtitle/fonts_test.go`) covering synthetic TTF/OTF/TTC fixtures, malformed/truncated files, OS directory resolution (`windows`/`darwin`/`linux`), deduplication, allowlist rejection (`../` traversal), and `MaterializeBundledFonts`.

#### Verification Plan

- `go test -v ./internal/subtitle/...` → `PASS` (`0.038s`, exit 0); all 6 real bundled `.ttf` files verified against SFNT `name` table parser.
- `gofmt -l .` & `go vet ./...` → exit 0, zero new `go.mod` dependencies (`$gostd` only).
- Embedded font payload total: `1.8 MB` (6 official `google/fonts` SIL OFL 1.1 `.ttf` files + `OFL.txt`).

#### Phase Summary

Implemented leaf-package bundled font catalog, allowlisted byte lookup, temp-dir materializer, and pure-Go SFNT/TTC `name` table parser in `internal/subtitle/{font_sfnt.go,fonts.go,fonts_test.go}` with 6 embedded SIL OFL 1.1 fonts (`Inter`, `Playfair Display`, `Oswald`, `JetBrains Mono`, `Space Grotesk`, `Cinzel`).

### Phase 1B: Unified `subtitles=...:fontsdir=...` Filter Builder (`internal/render`)

Status: Complete
**Triggered by:** Agent — Dec 2, 2026 01:42:00 PM PST

- [x] Add `BuildSubtitlesFilter(assPath, fontsDir string) string` in `internal/render/render.go`:
  - Returns `subtitles='<escapedAss>'` when `strings.TrimSpace(fontsDir) == ""` (preserving existing output).
  - Returns `subtitles='<escapedAss>':fontsdir='<escapedDir>'` when `fontsDir != ""` (applying `EscapeFFmpegFilterPath` to both paths for Windows `C\:/` and apostrophe safety).
- [x] Thread optional `FontsDir string` through all 7 `subtitles=` call sites in `internal/render`:
  - `render.go` (`buildVideoFilter`, `BuildPathBArgsWithFonts`, `BuildPathCArgsWithFonts`, `RenderOptions.FontsDir`)
  - `visualizer.go` (Path D black sleep screen, Path D FFmpeg filtergraph, `VisualizerConfig.FontsDir`, `PreviewOptions.FontsDir` / `BuildPathDPreviewArgs`)
  - `viz_pipe.go` (Path D Pure-Go frame pipe & `RenderVisualizerPreviewPNG`)
  - `segments.go` (`TrackSegmentSpec.FontsDir`, `SegmentedRenderOptions.FontsDir`, `buildSegmentPostFilters`, `RenderSegmented`)
- [x] Add table-driven unit tests in `internal/render/render_fonts_test.go` covering empty `fontsDir`, POSIX `fontsDir`, and Windows paths with drive letters & apostrophes (`C:\tmp\O'Brien\fonts`) across all rendering paths.

#### Verification Plan

- `go test ./internal/render/...` → `PASS` (exit 0).

#### Phase Summary

Unified all 7 FFmpeg `subtitles=` call sites across `internal/render` behind `BuildSubtitlesFilter(assPath, fontsDir)` while preserving byte-for-byte backwards compatibility when `fontsDir` is empty.

## Wave 2: Mixer Materialization & CLI Support <!-- serial -->

**Triggered by:** Agent — Dec 2, 2026 01:44:00 PM PST

### Phase 2: Materialize Bundled Fonts in `internal/mixer` & Wire CLI

Status: Complete
**Triggered by:** Agent — Dec 2, 2026 01:44:00 PM PST

- [x] In `internal/mixer/mixer.go`, materialize bundled fonts into the per-run `tempDir` via `subtitle.MaterializeBundledFonts(tempDir)` whenever `Title Overlay` rendering is active (either global `OverlayTitles` or any per-Track overlay override) and pass `FontsDir` into all single-pass, Path D, and segmented `internal/render` calls (automatically cleaned up by `defer os.RemoveAll(tempDir)`).
- [x] Wire `FontsDir` into `internal/mcp/plan.go` `preview_visualizer_frame` when `OverlayTitles` is enabled.
- [x] Add `--list-fonts` CLI flag and `PrintFonts` in `cmd/ytmix/main.go` (mirroring `--list-visualizers`) printing Bundled Fonts and detected System Fonts.
- [x] Add unit tests in `internal/mixer/fonts_test.go` and `cmd/ytmix/main_fonts_test.go` asserting `fontsdir=` is present with materialized `.ttf` files when `Title Overlays` are enabled, omitted when disabled, and `--list-fonts` parses/dispatches cleanly.

#### Verification Plan

- `go test -v -run TestRunMaterializesBundledFontsAndPassesFontsDir ./internal/mixer/...` → `PASS` (`0.034s`, exit 0).
- `go test -v -run TestListFontsFlagAndDispatch ./cmd/ytmix/...` → `PASS` (`0.022s`, exit 0).
- `./ytmix --list-fonts` → prints 6 bundled SIL OFL fonts + 36 detected Linux system fonts (exit 0).

#### Phase Summary

Wired `subtitle.MaterializeBundledFonts(tempDir)` into `internal/mixer/mixer.go` and `internal/mcp/plan.go`, and added `--list-fonts` (`PrintFonts`) to `cmd/ytmix/main.go` with unit tests.

## Wave 3: Web UI Font API, `@font-face` & Accessible Combobox <!-- serial -->

**Triggered by:** Agent — Dec 2, 2026 01:47:00 PM PST

### Phase 3: `GET /api/fonts`, Bundled Font Serving & Editorial Mix Studio Picker

Status: Complete
**Triggered by:** Agent — Dec 2, 2026 01:47:00 PM PST

- [x] Add cached font catalog lookup (`fontsOnce sync.Once`, `cachedFonts subtitle.FontCatalog`) on `ui.Server` (with optional injectable `FontLister` in `ui.Config` for deterministic tests).
- [x] Register routes in `internal/ui/server.go` / `internal/ui/handlers_fonts.go`:
  - `GET /api/fonts`: returns JSON `{ defaultFont, bundled: [{ family, category, file, url }], system: [string] }`.
  - `GET /api/fonts/bundled/{file}`: serves embedded `.ttf` bytes via `subtitle.BundledFontBytes` with `Content-Type: font/ttf`, `Cache-Control: public, max-age=86400`, `X-Content-Type-Options: nosniff`, and fail-closed `404` on unknown/traversal names.
- [x] In `internal/ui/assets/app.js`, fetch `/api/fonts` on startup, inject `@font-face` rules for every bundled font, and properly quote `overlayText.style.fontFamily` (`"${effFont}", sans-serif`) so multi-word font names render 1:1 in the 16:9 Stage Preview.
- [x] In `internal/ui/assets/index.html`, `styles.css`, and `app.js`:
  - Replace plain text `#font-name-input` with a searchable grouped dropdown/combobox (**Bundled Fonts** with live preview + category badge, **System Fonts**, and custom font fallback) keeping `#font-name-input` value, live `Title Overlay` preview, render payload `fontName`, and `--font-name` CLI preview in sync.
  - Upgrade per-Track `#track-ov-font` in `01 Tracks & Sequence` to share the same font picker with an explicit blank / `Inherit Mix Default` option.
- [x] Add HTTP handler unit tests in `internal/ui/handlers_fonts_test.go` covering `GET /api/fonts` caching, `GET /api/fonts/bundled/{file}` (valid font, invalid name, `../` traversal), and index combobox markup.

#### Verification Plan

- `go test -v -run TestFontsAPIAndBundledFontServing ./internal/ui/...` → `PASS` (`0.032s`, exit 0).
- Boundary coverage verified: empty font falls back to `"Arial"`, valid bundled `.ttf` serves `200` with `font/ttf` + `nosniff`, unknown/traversal paths return `404`, custom unlisted font family name passes through cleanly.

#### Phase Summary

Implemented `GET /api/fonts` (`sync.Once`-cached), allowlisted `GET /api/fonts/bundled/{file}`, `@font-face` registration, quoted CSS `fontFamily` preview, and reusable searchable grouped `.font-combobox` pickers for both global `#font-name-input` and per-Track `#track-ov-font`.

## Wave 4: End-to-End Verification, Review & Release <!-- serial -->

**Triggered by:** Agent — Dec 2, 2026 01:50:00 PM PST

### Phase 4: Synthetic FFmpeg E2E Verification, Full Test Suite & PR Prep

Status: Complete
**Triggered by:** Agent — Dec 2, 2026 01:50:00 PM PST

- [x] Run full static & unit checks: `gofmt -l .` (clean), `go vet ./...` (exit 0), and `go test` across all 9 Go packages (`cmd/ytmix`, `internal/{audio,loopgen,mcp,mixer,probe,render,subtitle,ui}` — all PASS). *(Note: `golangci-lint` is not installed on this VM; CI runs `golangci-lint v2.15+` on the PR.)*
- [x] Run synthetic `ffmpeg`/`ffprobe` E2E verification across Path A, Path B (`--overlay-titles --font-name "Playfair Display" --normalize`), Path C (`--overlay-titles --font-name "JetBrains Mono"`), and Path D (`--visualizer bars --overlay-titles --font-name "Cinzel"`), verifying `1920x1080` `h264` + `aac` streams, duration, and `timestamps.txt`, then cleaned up `test_assets/` and `ytmix`.
- [x] Update `docs/specs/ytmix_technical_specification.md` with `--list-fonts` and bundled `fontsdir=` behavior.
- [x] Run Coordinator post-build read-only `Reviewer` (`code-review` Round 1 → fixed blocking `selectFont` re-open bug + non-blocking `Tab` close, `#nosec G703`, and `OFL.txt` LF → Round 2 **Approved: 0 Blocking, 0 Non-blocking**), archive plan, and open PR with `Closes #65`.

#### Verification Plan

- `gofmt -l .` → empty output (exit 0).
- `go vet ./...` → exit 0.
- `go test` across all 9 packages (`cmd/ytmix`, `internal/{audio,loopgen,mcp,mixer,probe,render,subtitle,ui}`) → all PASS (exit 0).
- Synthetic `ffmpeg`/`ffprobe` E2E across Path A, Path B (`Playfair Display`), Path C (`JetBrains Mono`), Path D (`Cinzel`) → all 4 `1920x1080` `h264` + `aac` renders succeeded with zero FFmpeg errors and valid `timestamps.txt` (`00:00 Track One`, `00:02 Track Two`).
- `golangci-lint` → deferred to GitHub Actions CI (`golangci-lint` binary not preinstalled on VM).

#### Phase Summary

All static checks, unit tests across all 9 packages, synthetic FFmpeg E2E renders with bundled fonts across Paths A/B/C/D, and two-round read-only `Reviewer` checks passed with zero blocking findings. Plan archived to `docs/plans/archive/overlay-font-dropdown-and-bundled-fonts.md` for PR release.

## Final Recap

Delivered Issue #65 (`feat(ui,subtitle,render): add Overlay Font dropdown of accessible system fonts and bundle additional fonts`) on `feature/overlay-font-dropdown-and-bundled-fonts` (branched off `main` @ `12d99b0` after PR #85):

- **Pure-Go font catalog & discovery (`internal/subtitle`):** Embedded 6 SIL OFL 1.1 fonts (`Inter`, `Playfair Display`, `Oswald`, `JetBrains Mono`, `Space Grotesk`, `Cinzel`) + `OFL.txt` via `//go:embed`, implemented a bounded pure-Go SFNT/TrueType/TTC `name` table reader (`$gostd` only, zero CGo) scanning Windows/macOS/Linux font directories, allowlisted byte lookup, and temp-dir materialization (`0700`/`0600`).
- **Unified FFmpeg `fontsdir=` (`internal/render`, `internal/mixer`, `internal/mcp`):** Unified all 7 `subtitles=` call sites behind `render.BuildSubtitlesFilter(assPath, fontsDir)` (with ADR-0001 Windows `EscapeFFmpegFilterPath`), materialized bundled fonts into the per-run `tempDir` (auto-cleaned via `defer os.RemoveAll`), and added CLI `--list-fonts` (`cmd/ytmix`).
- **Editorial Mix Studio UI (`internal/ui`):** Added `sync.Once`-cached `GET /api/fonts`, allowlisted `GET /api/fonts/bundled/{file}`, `@font-face` injection, quoted CSS `fontFamily` preview, and searchable grouped `.font-combobox` pickers for both global `#font-name-input` and per-Track `#track-ov-font` (`Inherit Mix Default` + custom font fallback).

## Deployment Plan

- **Reversibility:** Two-way door via standard PR revert (no database migrations, no external service state, no `go.mod` dependency changes).
- **Release steps:** Open PR targeting `main` with `Closes #65`, watch GitHub Actions CI (`ci.yml` + `golangci-lint` + `security.yml`), and await maintainer approval & merge (`Risk: Medium` — human merge gate).
