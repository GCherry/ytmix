# Auto Visualizer Color Themes (#62) & Custom Color Picker

**Origin:** Dec 1, 2026 — User request + GitHub Issue [#62](https://github.com/GCherry/ytmix/issues/62)

Add the 5 new built-in **Auto Visualizer** (`Path D`) Color Themes from Issue #62 (`gold-white`, `summer-vibe`, `fall-vibe`, `winter-vibe`, `spring-vibe` — bringing the built-in catalog from 7 to 12) **and** add a 3-channel custom color picker (`Primary`, `Secondary`, `Background`, with `Glow` auto-derived from `Primary`) across the Pure-Go frame-pipe renderer, FFmpeg filtergraph fallback, CLI, Web Studio UI, and MCP server.

## For Future Agents

The plan file is the source of truth — a chat summary is not a handoff. Last
step of every agent, including subagents: mark checkboxes `- [x]`; set phase
status; write **Phase Summary**; record **Verification Plan** results. When all
phases are done, fill **Final Recap** and **Deployment Plan**, then archive this
file per the `real-work` skill (Section 3, to `docs/plans/archive/`).

**Repo:** `ytmix` (`/home/antigravity/GCherry/ytmix`) — read `AGENTS.md` before building or testing.

**Branch:** `feature/visualizer-color-themes-and-picker` off `main` (worktree: `.worktrees/feature/visualizer-color-themes-and-picker` if parallel work is active).

**Domain docs:** `GLOSSARY.md` (`Auto Visualizer`, `Rendering Path` / `Path D`, `Mix Backdrop`), `docs/specs/ytmix_technical_specification.md`.

**Related skills:** `tdd` (verification), `code-review` (pre-merge).

## Open Questions

_(All open questions resolved — see below.)_

### Resolved

| # | Question | Resolution |
|---|---|---|
| 1 | FFmpeg `showspectrum` fallback `spectrumColor` for custom colors | Resolved Dec 1, 2026 04:00:00 PM PST — Set `spectrumColor = "intensity"` (luminance-neutral) in `ResolveTheme` whenever custom hex colors are supplied; Pure-Go production renderer uses `Primary`/`Secondary` directly. See Phase 1 Summary. |

## Decisions (confirmed)

| Topic | Decision |
|-------|----------|
| Built-in presets (#62) | Keep all 7 existing Color Themes and add the 5 new themes from Issue #62 (`gold-white`, `summer-vibe`, `fall-vibe`, `winter-vibe`, `spring-vibe`) for 12 total built-in themes. |
| Custom color picker relationship | Keep the preset selector in Web Studio UI and add a `Custom` option (plus live color pickers that pre-fill from the active preset when switching to `Custom`). |
| Color channels exposed | 3 channels: `Primary`, `Secondary`, and `Background` (`BG`). `Glow` is auto-derived from `Primary` (`rgba(r, g, b, 0.45)`), matching `ThemeSpec`. |
| CLI & MCP representation | Add explicit flags `--visualizer-primary`, `--visualizer-secondary`, `--visualizer-bg` (and matching JSON/MCP fields `visualizerPrimary`, `visualizerSecondary`, `visualizerBg`) that override `--visualizer-theme` when set. |
| Partial override semantics | Any subset of `--visualizer-primary` / `--visualizer-secondary` / `--visualizer-bg` may be supplied; unset channels inherit from the resolved `--visualizer-theme` (default `studio-mint`). |
| Hex validation & normalization | Normalize `#RRGGBB` or `RRGGBB` (case-insensitive) to uppercase `#RRGGBB`; reject malformed hex strings (wrong length, non-hex chars, 3-digit shorthand if unsupported) with a clear validation error in `ValidateVisualizerConfig`. |
| Single theme resolution seam | Add `ResolveTheme(cfg VisualizerConfig) ThemeSpec` in `internal/render/visualizer.go` and route `viz_presets.go`, `visualizer.go`, and `segments.go` through it so all rendering paths stay in sync. |

## Grill

**Recorded:** Dec 1, 2026 03:57:00 PM PST

### Design tree

- **Theme catalog & custom overrides**
  - Built-in catalog: 7 existing + 5 new from #62 = 12 `ThemeSpec` entries
  - Custom colors: 3 hex fields on `VisualizerConfig` (`PrimaryColor`, `SecondaryColor`, `BGColor`)
  - Resolution: `ResolveTheme(cfg)` merges base `LookupTheme(cfg.Theme)` with any non-empty custom hex overrides and recomputes `Glow`, `primaryHex`, `secondaryHex`, `r`, `g`, `b`
  - Validation: `ValidateVisualizerConfig` rejects malformed hex (fail-closed)
- **Surfaces**
  - Pure-Go renderer (`viz_presets.go`): already uses `parseHexColor` — switch from `LookupTheme` to `ResolveTheme`
  - FFmpeg fallback (`visualizer.go`, `segments.go`): switch from `LookupTheme` to `ResolveTheme`
  - CLI (`cmd/ytmix/main.go`): add `--visualizer-primary`, `--visualizer-secondary`, `--visualizer-bg`
  - Web Studio UI (`internal/ui`): `Custom` option + 3 `<input type="color">` + hex inputs in `index.html`, live canvas preview in `app.js`, pass through `handlers_probe.go` & `handlers_render.go`
  - MCP (`internal/mcp`): expose fields in `plan.go` and `render_jobs.go`, update `capabilities_test.go` for 12 themes
  - Docs: update `docs/specs/ytmix_technical_specification.md` and `GLOSSARY.md` (12 Color Themes + custom color flags)

### Auto-taken (Critical / Low-risk)

| # | Class | Rec | Where applied |
|---|-------|-----|---------------|
| G1 | Critical | Fail-closed hex validation in `ValidateVisualizerConfig` (`#RRGGBB` / `RRGGBB` only; reject invalid strings before FFmpeg/renderer execution) | Decisions / Phase 1 |
| G2 | Critical | Honor `GLOSSARY.md` canonical terms (`Auto Visualizer`, `Rendering Path` / `Path D`, `Mix Backdrop`) and update `GLOSSARY.md` + `ytmix_technical_specification.md` count from 7 to 12 | Decisions / Phase 3 |
| G3 | Low-risk | Centralize `ResolveTheme(cfg VisualizerConfig) ThemeSpec` in `internal/render/visualizer.go` and call from `viz_presets.go`, `visualizer.go`, and `segments.go` | Decisions / Phase 1 |
| G4 | Low-risk | Support partial channel overrides (any 1, 2, or 3 of `Primary`/`Secondary`/`BG` inherit remaining channels from `--visualizer-theme`) | Decisions / Phase 1 |

### Remaining (Other → Open Questions)

- Row #1 in **Open Questions** (`showspectrum` fallback `spectrumColor` for custom colors — resolved in Phase 1).

## Wave 0: Plan & Issue Kickoff <!-- serial -->

**Triggered by:** User — Dec 1, 2026 03:57:00 PM PST

### Phase 0: Approve Plan & Claim Issue #62

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** User — Dec 1, 2026 03:57:00 PM PST

- [x] Lock scope decisions (12 presets + 3-channel custom color picker + explicit CLI/MCP overrides).
- [x] Author `docs/plans/visualizer-color-themes-and-picker.md` and register in `docs/plans/README.md`.
- [x] Claim Issue #62 (`@me`, `work-started`, kickoff comment).
- [x] User approves Wave 0 to begin Wave 1 (`Engineering`).

#### Verification Plan

- `docs/plans/visualizer-color-themes-and-picker.md` exists with `## Grill`, `## Decisions (confirmed)`, and runnable `Verification Plan` blocks.
- `gh issue view 62` shows `@GCherry` assigned, `work-started` label, and kickoff comment.

#### Phase Summary

Wave 0 plan authored, Issue #62 claimed, and user approved Wave 0 on Dec 1, 2026 03:58:40 PM PST.

## Wave 1: Core Renderer, CLI, UI, MCP & Docs <!-- serial -->

**Triggered by:** Engineering — Dec 1, 2026 03:59:00 PM PST

### Phase 1: Render Catalog (#62) & Custom Color Resolution (`internal/render`)

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 1, 2026 03:59:00 PM PST

- [x] Add the 5 new `ThemeSpec` entries to `themeCatalog` in `internal/render/visualizer.go`:
  - `gold-white` ("Gold & White")
  - `summer-vibe` ("Summer Vibe")
  - `fall-vibe` ("Fall Vibe")
  - `winter-vibe` ("Winter Vibe")
  - `spring-vibe` ("Spring Vibe")
- [x] Add `PrimaryColor`, `SecondaryColor`, and `BGColor` fields to `VisualizerConfig` in `internal/render/visualizer.go`.
- [x] Implement hex normalization/validation helper (`#RRGGBB` / `RRGGBB` → `#RRGGBB`, `0xRRGGBB`, `r, g, b`) and enforce it in `ValidateVisualizerConfig`.
- [x] Implement `ResolveTheme(cfg VisualizerConfig) ThemeSpec` in `internal/render/visualizer.go` (merges `LookupTheme(cfg.Theme)` with any non-empty custom color overrides, recomputing `Glow`, `primaryHex`, `secondaryHex`, `r`, `g`, `b`, and fallback `spectrumColor` when customized).
- [x] Update `newVisualizerRenderer` (`internal/render/viz_presets.go`), `BuildPathDFilterComplex` (`internal/render/visualizer.go`), and `buildLayer0VisualizerChain` (`internal/render/segments.go`) to use `ResolveTheme`.
- [x] Add table-driven unit tests in `internal/render/visualizer_test.go` covering all 12 built-in themes, valid/invalid hex formats (both ends: `#000000`, `#FFFFFF`, lowercase, missing `#`, invalid chars/length), partial overrides, and `BuildPathDFilterComplex` / `newVisualizerRenderer` output.

#### Verification Plan

- `go test -v -run "TestVisualizerCatalogAndValidation|TestResolveThemeCustomColors" ./internal/render/... && go test ./internal/render/...` → `exit 0` (`PASS ok github.com/GCherry/ytmix/internal/render 1.811s`).
- Adjustable settings verified at both ends: `PrimaryColor`, `SecondaryColor`, `BGColor` normalized from `#000000`, `ffffff`, `#1a2b3c` and rejected on `#FFF`, `#GGGGGG`, `red`, `#12345`.

#### Phase Summary

Added the 5 Issue #62 Color Themes (12 total), added `PrimaryColor`/`SecondaryColor`/`BGColor` to `VisualizerConfig` with fail-closed `normalizeHexColor` validation in `ValidateVisualizerConfig`, centralized theme resolution in `ResolveTheme`, and routed `viz_presets.go`, `visualizer.go`, and `segments.go` through it. All `internal/render` tests pass.

### Phase 2: CLI, Mixer, Web Studio UI & MCP (`cmd/ytmix`, `internal/mixer`, `internal/ui`, `internal/mcp`)

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 1, 2026 04:01:00 PM PST

- [x] Wire `VisualizerPrimary`, `VisualizerSecondary`, and `VisualizerBG` through `internal/mixer` (`Config`, `ManifestLayer0`, `VisualizerConfig` mapping) and `cmd/ytmix/main.go` (`--visualizer-primary`, `--visualizer-secondary`, `--visualizer-bg` flags + `--list-visualizers` / help text).
- [x] Update `internal/ui/handlers_probe.go` and `internal/ui/handlers_render.go` to accept and forward `visualizerPrimary`, `visualizerSecondary`, and `visualizerBg` in probe/preview/render requests.
- [x] Update `internal/ui/assets/index.html`, `internal/ui/assets/styles.css`, and `internal/ui/assets/app.js`:
  - Sync fallback `THEMES` list to all 12 themes.
  - Add a `Custom Colors…` option to `#viz-theme-select` and reveal a compact 3-swatch color picker row for `Primary`, `Secondary`, `Background` using `<input type="color">` + editable hex code inputs (with responsive mobile stacking).
  - Seed the 3 pickers from the previously selected preset when switching to `Custom`; auto-switch to `Custom` when editing any picker directly.
  - Wire live `<canvas>` preview, CLI command preview (`--visualizer-primary`, `--visualizer-secondary`, `--visualizer-bg`), manifest export, `/api/estimate`, and `/api/render` payloads.
- [x] Update `internal/mcp/plan.go` and `internal/mcp/render_jobs.go` to accept `visualizerPrimary`, `visualizerSecondary`, and `visualizerBg` (and update schema descriptions).
- [x] Update `internal/ui/server_test.go` (`len(health.VisualizerThemes) == 12`), `internal/mcp/capabilities_test.go` (`len(got.VisualizerThemes) == 12`), `internal/mcp/resources_prompts_test.go` (`len(gotThemes.Themes) == 12`), `cmd/ytmix/main_test.go`, and `internal/mixer/mixer_test.go`.

#### Verification Plan

- `gofmt -l .` → `exit 0` (empty output).
- `go vet ./...` → `exit 0`.
- `node --check internal/ui/assets/app.js` → `exit 0` (`app.js syntax OK`).
- `go build -o /tmp/ytmix-check ./cmd/ytmix && /tmp/ytmix-check --list-visualizers` → `exit 0` (lists all 14 presets, 12 Color Themes, 3 resolutions).
- `go test ./...` across all 9 packages → `exit 0`:
  - `cmd/ytmix` (`0.043s`), `internal/audio` (`0.046s`), `internal/loopgen` (`0.058s`), `internal/mcp` (`0.180s`), `internal/mixer` (`15.431s`), `internal/probe` (`0.089s`), `internal/render` (`1.811s`), `internal/subtitle` (`0.016s`), `internal/ui` (`126.160s`).
- *CI-deferred / VM-unavailable scope:* `golangci-lint` and `ffmpeg`/`ffprobe` are not installed on this cloud VM; CI workflow `.github/workflows/ci.yml` will execute `golangci-lint` and full race/integration checks on the PR.

#### Phase Summary

Wired the 5 new built-in themes and 3-channel custom hex color overrides across CLI, mixer/manifests, Web Studio UI (HTML/CSS/JS + Go handlers), and MCP (`plan_mix`, `preview_visualizer_frame`, `start_render`). All 9 Go packages pass unit tests, `go vet`, `gofmt`, and `node --check`.

### Phase 3: Documentation & Final Verification (`docs/specs`, `GLOSSARY.md`)

Status: Complete <!-- Not Started | In Progress | Complete | Abandoned -->
**Triggered by:** Engineering — Dec 1, 2026 04:04:00 PM PST

- [x] Update `docs/specs/ytmix_technical_specification.md` to document all 12 Color Themes and `--visualizer-primary` / `--visualizer-secondary` / `--visualizer-bg`.
- [x] Update `GLOSSARY.md` (`Rendering Path` Path D description: `7 Color Themes` → `12 Color Themes` + custom color overrides).
- [x] Sync Issue #62 checklist items and verify all `Done when` criteria are met.

#### Verification Plan

- `gofmt -l .` → `exit 0`, `go vet ./...` → `exit 0`, `go test ./...` → `exit 0` across all 9 packages.

#### Phase Summary

Updated `docs/specs/ytmix_technical_specification.md` and `GLOSSARY.md` to reflect 12 Color Themes and custom color picker/override flags.

## Final Recap

Implemented GitHub Issue #62 (5 new Auto Visualizer Color Themes: `gold-white`, `summer-vibe`, `fall-vibe`, `winter-vibe`, `spring-vibe` → 12 total) plus a 3-channel custom color picker (`Primary`, `Secondary`, `Background`, with auto-derived `Glow`) across `internal/render`, `internal/mixer`, `cmd/ytmix`, `internal/ui`, `internal/mcp`, `docs/specs/ytmix_technical_specification.md`, and `GLOSSARY.md`. All 9 Go packages pass `go test`, `go vet`, and `gofmt`.

## Deployment Plan

Open Pull Request from `feature/visualizer-color-themes-and-picker` → `main` with `Closes #62`, verify CI (`golangci-lint`, `go test -race`), archive this plan to `docs/plans/archive/visualizer-color-themes-and-picker.md` on merge, and clean up the feature branch.
