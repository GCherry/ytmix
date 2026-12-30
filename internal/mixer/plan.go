package mixer

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GCherry/ytmix/internal/render"
)

// Config holds the core Mix configuration fields bound by CLI flags or normalized from UI/MCP inputs.
type Config struct {
	AudioDir             string
	BG                   string
	OutDir               string
	Out                  string
	Timestamps           string
	Crossfade            float64
	Normalize            bool
	OverlayTitles        bool
	TitleDuration        int
	FontName             string
	Shuffle              bool
	Visualizer           string
	VisualizerTheme      string
	VisualizerPrimary    string
	VisualizerSecondary  string
	VisualizerBG         string
	VisualizerResolution string
	VisualizerPosition   string
	VisualizerSize       string
	VisualizerGlow       bool
	VisualizerBrightness int
	FadeToBlack          time.Duration
	DimTitles            bool
	TrackMedia           string
	TrackMediaLayout     string
	ArtCardPosition      string
	ArtCardSize          string
	TrackTransition      string
	TrackOverrides       []TrackMediaOverride
	Segmented            bool
	BeatReactive         bool
	MotionSubtlety       int
	AnimateLoops         bool
	LoopProvider         string
	LoopModel            string
	LoopDuration         float64
	LoopPrompt           string
	LoopMaxCostUSD       float64
	LoopCacheDir         string
	ProvidersConfigPath  string
}

// VisualizerConfig constructs the Path D Auto Visualizer configuration implied by c.
func (c Config) VisualizerConfig() render.VisualizerConfig {
	return render.VisualizerConfig{
		Preset:         c.Visualizer,
		Theme:          c.VisualizerTheme,
		PrimaryColor:   c.VisualizerPrimary,
		SecondaryColor: c.VisualizerSecondary,
		BGColor:        c.VisualizerBG,
		Resolution:     c.VisualizerResolution,
		Position:       c.VisualizerPosition,
		Size:           c.VisualizerSize,
		Glow:           c.VisualizerGlow,
		Brightness:     c.VisualizerBrightness,
		FadeToBlack:    c.FadeToBlack,
	}
}

// PlanInput is the single normalized entrypoint input accepted by BuildPlan across CLI, UI, and MCP.
type PlanInput struct {
	Config                Config
	BGMode                string
	Layer0Mode            string
	VisualizerGlow        *bool
	DefaultVisualizerGlow bool
	VisualizerBrightness  *int
	FadeToBlackRaw        string
	FadeToBlackMinutes    *float64
	Segmented             *bool
	Manifest              string
	ManifestData          *TrackMediaManifest
	SkipBinaryCheck       bool
	SkipFileCheck         bool
	PrepareOutputs        bool
	LookPath              func(string) (string, error)
}

// MixPlan is the validated, normalized Mix execution plan shared by CLI, UI, MCP, Estimator, and Run.
type MixPlan struct {
	Config                   Config
	Path                     render.Path
	RenderingPathDetail      string
	Segmented                bool
	Layer0                   render.Layer0Spec
	Visualizer               render.VisualizerConfig
	Manifest                 *TrackMediaManifest
	EffectiveTrackLayout     TrackMediaLayout
	EffectiveTrackTransition render.TrackTransition
	OutPath                  string
	TimestampsPath           string
	OutputsPrepared          bool
	LegacyFFmpegFallback     bool
}

// ValidateVisualizerFilters verifies that all FFmpeg filters required for this plan's Path D preset exist.
// When LegacyFFmpegFallback is true, it checks legacy FFmpeg audio-visualization filters instead.
func (p MixPlan) ValidateVisualizerFilters(ctx context.Context, ex MediaExecutor, cachedFilters map[string]bool) error {
	if p.LegacyFFmpegFallback {
		return ValidateLegacyVisualizerFilters(ctx, p.Config, ex, cachedFilters)
	}
	return ValidateVisualizerFilters(ctx, p.Config, ex, cachedFilters)
}

// Estimate computes a pre-render wall-time estimate for this MixPlan without mutating files.
func (p MixPlan) Estimate(
	ctx context.Context,
	tracks []Track,
	opts EstimateOptions,
) (render.MixEstimate, error) {
	estCtx, err := estimateWithPlan(ctx, p, tracks, opts)
	if err != nil {
		return render.MixEstimate{}, err
	}
	return estCtx.est, nil
}

// FormatEstimateReport formats a multi-line dry-run breakdown for this MixPlan.
func (p MixPlan) FormatEstimateReport(trackCount int, est render.MixEstimate) string {
	return FormatEstimateReport(p, trackCount, est)
}

// BuildPlan normalizes, validates, resolves Layer 0 / Track Visual precedence, and selects the Rendering Path
// in one place for CLI, UI, MCP, Estimator, and Run.
func BuildPlan(in PlanInput) (MixPlan, error) {
	cfg := in.Config

	// 1. Normalize FadeToBlack across duration, string (MCP), and minutes float (UI).
	if strings.TrimSpace(in.FadeToBlackRaw) != "" {
		d, err := ParseFadeToBlack(in.FadeToBlackRaw)
		if err != nil {
			return MixPlan{}, err
		}
		cfg.FadeToBlack = d
	} else if in.FadeToBlackMinutes != nil {
		d, err := ParseFadeToBlackMinutes(*in.FadeToBlackMinutes)
		if err != nil {
			return MixPlan{}, err
		}
		cfg.FadeToBlack = d
	}
	if cfg.FadeToBlack < 0 {
		return MixPlan{}, fmt.Errorf("--fade-to-black must be >= 0 (got %s)", cfg.FadeToBlack)
	}

	// 2. Normalize VisualizerGlow and VisualizerBrightness pointers.
	if in.VisualizerGlow != nil {
		cfg.VisualizerGlow = *in.VisualizerGlow
	} else if in.DefaultVisualizerGlow {
		cfg.VisualizerGlow = true
	}
	if in.VisualizerBrightness != nil {
		b := *in.VisualizerBrightness
		if b < render.MinVisualizerBrightness || b > render.MaxVisualizerBrightness {
			return MixPlan{}, fmt.Errorf("visualizerBrightness must be between %d and %d (got %d)",
				render.MinVisualizerBrightness, render.MaxVisualizerBrightness, b)
		}
		cfg.VisualizerBrightness = b
	}

	// 3. Normalize FontName default.
	if strings.TrimSpace(cfg.FontName) == "" {
		cfg.FontName = "Arial"
	} else {
		cfg.FontName = strings.TrimSpace(cfg.FontName)
	}

	// 4. Reconcile BGMode / Layer0Mode (UI) with BG / Visualizer.
	effectiveBGMode, err := ResolveEffectiveBGMode(in.BGMode, in.Layer0Mode)
	if err != nil {
		return MixPlan{}, err
	}
	switch effectiveBGMode {
	case "black":
		if strings.TrimSpace(cfg.BG) != "" {
			return MixPlan{}, errors.New("--bg cannot be used with black backdrop mode")
		}
		if viz := strings.TrimSpace(cfg.Visualizer); viz != "" && !strings.EqualFold(viz, "black") {
			return MixPlan{}, errors.New("black backdrop mode conflicts with non-black visualizer preset")
		}
		cfg.BG = ""
		cfg.Visualizer = "black"
	case "visualizer":
		if strings.TrimSpace(cfg.BG) != "" {
			return MixPlan{}, errors.New("--bg and --visualizer cannot be used together")
		}
		cfg.BG = ""
	case "upload", "local":
		if strings.TrimSpace(cfg.Visualizer) != "" {
			return MixPlan{}, errors.New("--bg and --visualizer cannot be used together")
		}
	}

	// 5. Reconcile TrackMedia and Manifest (MCP) + Segmented pointer (UI).
	manifest := strings.TrimSpace(in.Manifest)
	trackMedia := strings.TrimSpace(cfg.TrackMedia)
	if manifest != "" && trackMedia != "" {
		return MixPlan{}, errors.New("trackMedia and manifest are mutually exclusive; provide only one")
	}
	if manifest != "" {
		if strings.EqualFold(manifest, string(TrackMediaOff)) || strings.EqualFold(manifest, string(TrackMediaAuto)) {
			return MixPlan{}, errors.New("manifest must be a .json file path (use trackMedia for \"off\" or \"auto\")")
		}
		cfg.TrackMedia = manifest
	}
	if in.Segmented != nil {
		cfg.Segmented = *in.Segmented
	}

	// 6. Validate core config invariants and binary availability.
	lookPath := in.LookPath
	if in.SkipBinaryCheck {
		lookPath = func(bin string) (string, error) {
			return bin, nil
		}
	}
	if err := ValidateConfig(cfg, lookPath); err != nil {
		return MixPlan{}, err
	}

	// 7. Resolve segmented mode, apply manifest Layer 0, and verify referenced files.
	var parsedManifest *TrackMediaManifest
	if isSegmentedConfig(cfg) {
		cfg.Segmented = true
		if in.ManifestData != nil {
			mCopy := *in.ManifestData
			parsedManifest = &mCopy
			cfg = applyManifestLayer0(cfg, parsedManifest.Layer0)
		} else if !in.SkipFileCheck && isManifestPath(cfg.TrackMedia) {
			pm, err := ParseTrackMediaManifest(cfg.TrackMedia)
			if err != nil {
				return MixPlan{}, err
			}
			parsedManifest = &pm
			cfg = applyManifestLayer0(cfg, parsedManifest.Layer0)
		}
		if !in.SkipFileCheck {
			for i, ov := range cfg.TrackOverrides {
				if strings.TrimSpace(ov.MediaPath) != "" {
					if err := ValidateBackgroundFile(ov.MediaPath); err != nil {
						return MixPlan{}, fmt.Errorf("track override %d: %w", i, err)
					}
				}
			}
		}
	}

	var manifestVal TrackMediaManifest
	if parsedManifest != nil {
		manifestVal = *parsedManifest
	}
	effLayout, err := effectiveTrackLayout(cfg, manifestVal)
	if err != nil {
		return MixPlan{}, err
	}
	effTransition, err := effectiveTrackTransition(cfg, manifestVal)
	if err != nil {
		return MixPlan{}, err
	}

	if !in.SkipFileCheck && strings.TrimSpace(cfg.BG) != "" {
		if err := ValidateBackgroundFile(cfg.BG); err != nil {
			return MixPlan{}, err
		}
	}

	// 8. Select Rendering Path, validate Layer 0 & VisualizerConfig, and resolve/prepare output paths.
	pathKind, err := render.SelectPath(cfg.BG, cfg.OverlayTitles)
	if err != nil {
		return MixPlan{}, err
	}

	layer0, err := buildLayer0SpecFromConfig(cfg)
	if err != nil {
		return MixPlan{}, err
	}

	var vizCfg render.VisualizerConfig
	if strings.TrimSpace(cfg.BG) == "" {
		vizCfg, err = render.ValidateVisualizerConfig(cfg.VisualizerConfig())
		if err != nil {
			return MixPlan{}, err
		}
	}

	var outPath, tsPath string
	outputsPrepared := false
	if in.PrepareOutputs {
		preparedCfg, err := PrepareOutputTargets(cfg)
		if err != nil {
			return MixPlan{}, err
		}
		cfg = preparedCfg
		outPath = cfg.Out
		tsPath = cfg.Timestamps
		outputsPrepared = true
	} else {
		outPath, tsPath, err = ResolveOutputPaths(cfg)
		if err != nil {
			return MixPlan{}, err
		}
	}

	return MixPlan{
		Config:                   cfg,
		Path:                     pathKind,
		RenderingPathDetail:      DescribeRenderingPath(pathKind),
		Segmented:                cfg.Segmented,
		Layer0:                   layer0,
		Visualizer:               vizCfg,
		Manifest:                 parsedManifest,
		EffectiveTrackLayout:     effLayout,
		EffectiveTrackTransition: effTransition,
		OutPath:                  outPath,
		TimestampsPath:           tsPath,
		OutputsPrepared:          outputsPrepared,
	}, nil
}

// ParseFadeToBlack parses an optional duration string (e.g. "15m", "900s") for FadeToBlack.
func ParseFadeToBlack(raw string) (time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, fmt.Errorf("fadeToBlack must be a valid Go duration (e.g. \"15m\", \"900s\"): %w", err)
	}
	if d < 0 {
		return 0, fmt.Errorf("fadeToBlack must be >= 0 (got %s)", d)
	}
	return d, nil
}

// ParseFadeToBlackMinutes converts a non-negative minute value (used by the Studio UI) into a time.Duration.
func ParseFadeToBlackMinutes(minutes float64) (time.Duration, error) {
	maxFadeMinutes := float64(math.MaxInt64) / float64(time.Minute)
	if math.IsNaN(minutes) || math.IsInf(minutes, 0) || minutes < 0 || minutes > maxFadeMinutes {
		return 0, fmt.Errorf("fadeToBlackMinutes must be between 0 and %g (got %v)", maxFadeMinutes, minutes)
	}
	return time.Duration(math.Round(minutes * float64(time.Minute))), nil
}

// ResolveEffectiveBGMode reconciles UI bgMode and layer0Mode fields into a canonical mode string.
func ResolveEffectiveBGMode(bgModeRaw, layer0ModeRaw string) (string, error) {
	bgMode := strings.ToLower(strings.TrimSpace(bgModeRaw))
	switch bgMode {
	case "", "black", "upload", "local", "visualizer":
	default:
		return "", fmt.Errorf("unsupported bgMode %q (expected black, upload, local, or visualizer)", bgModeRaw)
	}
	l0Mode := strings.ToLower(strings.TrimSpace(layer0ModeRaw))
	switch l0Mode {
	case "", "black", "upload", "local", "visualizer":
	default:
		return "", fmt.Errorf("unsupported layer0Mode %q (expected black, upload, local, or visualizer)", layer0ModeRaw)
	}
	if bgMode != "" && l0Mode != "" && bgMode != l0Mode {
		return "", fmt.Errorf("conflicting bgMode %q and layer0Mode %q", bgModeRaw, layer0ModeRaw)
	}
	if l0Mode != "" {
		return l0Mode, nil
	}
	return bgMode, nil
}

func isManifestPath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if strings.EqualFold(trimmed, string(TrackMediaOff)) || strings.EqualFold(trimmed, string(TrackMediaAuto)) {
		return false
	}
	return true
}

func isSegmentedConfig(cfg Config) bool {
	if cfg.Segmented || cfg.BeatReactive || len(cfg.TrackOverrides) > 0 {
		return true
	}
	return isManifestPath(cfg.TrackMedia) || strings.EqualFold(strings.TrimSpace(cfg.TrackMedia), string(TrackMediaAuto))
}

// ValidateTrackMediaLayout validates and normalizes a --track-media-layout value.
func ValidateTrackMediaLayout(layout string) (TrackMediaLayout, error) {
	norm := TrackMediaLayout(strings.ToLower(strings.TrimSpace(layout)))
	switch norm {
	case "", TrackMediaLayoutAuto:
		return TrackMediaLayoutAuto, nil
	case TrackMediaLayoutFullscreen, TrackMediaLayoutCard:
		return norm, nil
	default:
		return "", fmt.Errorf("unknown --track-media-layout %q (supported: auto, fullscreen, card)", layout)
	}
}

// ValidateTrackMedia validates the --track-media value (off, auto, or a .json manifest path).
func ValidateTrackMedia(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, string(TrackMediaOff)) || strings.EqualFold(trimmed, string(TrackMediaAuto)) {
		return nil
	}
	if strings.ContainsRune(trimmed, '\x00') || hasTrailingPathSeparator(trimmed) {
		return fmt.Errorf("invalid --track-media manifest path %q", raw)
	}
	if !strings.EqualFold(filepath.Ext(trimmed), ".json") {
		return fmt.Errorf("invalid --track-media %q (expected off, auto, or a .json manifest path)", raw)
	}
	return nil
}

// ValidateConfig validates Mix configuration invariants and checks ffmpeg/ffprobe availability.
func ValidateConfig(cfg Config, lookPath func(string) (string, error)) error {
	bg := strings.TrimSpace(cfg.BG)
	viz := strings.TrimSpace(cfg.Visualizer)
	if bg != "" {
		if viz != "" {
			return errors.New("--bg and --visualizer cannot be used together (omit --bg for Path D Auto Visualizer, or omit --visualizer to use a Background Visual file)")
		}
		if _, _, err := render.ClassifyBackground(bg); err != nil {
			return err
		}
	} else {
		if _, err := render.ValidateVisualizerConfig(cfg.VisualizerConfig()); err != nil {
			return err
		}
	}
	if err := ValidateTrackMedia(cfg.TrackMedia); err != nil {
		return err
	}
	if _, err := ValidateTrackMediaLayout(cfg.TrackMediaLayout); err != nil {
		return err
	}
	if _, err := render.ValidateTrackTransition(render.TrackTransition(cfg.TrackTransition)); err != nil {
		return err
	}
	canvasW, canvasH := 1920, 1080
	if resSpec, ok := render.LookupResolution(cfg.VisualizerResolution); ok {
		canvasW, canvasH = resSpec.Width, resSpec.Height
	}
	_, _, _, normArtPos, err := render.ParseArtCardPosition(cfg.ArtCardPosition, canvasW, canvasH)
	if err != nil {
		return err
	}
	if _, _, _, _, err := render.ParseArtCardSize(cfg.ArtCardSize, normArtPos, canvasW, canvasH); err != nil {
		return err
	}
	for i, ov := range cfg.TrackOverrides {
		if _, err := ValidateTrackMediaOverride(ov, canvasW, canvasH, normArtPos); err != nil {
			return fmt.Errorf("track override %d: %w", i, err)
		}
	}
	if math.IsNaN(cfg.Crossfade) || math.IsInf(cfg.Crossfade, 0) || cfg.Crossfade < 0 {
		return fmt.Errorf("--crossfade must be >= 0 (got %v)", cfg.Crossfade)
	}
	if cfg.TitleDuration < 0 {
		return fmt.Errorf("--title-duration must be >= 0 (got %d)", cfg.TitleDuration)
	}
	if cfg.MotionSubtlety < 0 || cfg.MotionSubtlety > 100 {
		return fmt.Errorf("--motion-subtlety must be between 0 and 100 (got %d)", cfg.MotionSubtlety)
	}
	if lookPath != nil {
		for _, bin := range []string{"ffmpeg", "ffprobe"} {
			if _, err := lookPath(bin); err != nil {
				return fmt.Errorf("required binary %q not found on PATH: %w", bin, err)
			}
		}
	}
	return nil
}

// ValidateBackgroundFile verifies bgPath exists and references a regular file rather than a directory.
func ValidateBackgroundFile(bgPath string) error {
	cleanPath := filepath.Clean(bgPath)
	base := filepath.Base(cleanPath)
	if base == "." || base == string(filepath.Separator) {
		return fmt.Errorf("background visual path %q is a directory, expected a file", bgPath)
	}
	// #nosec G703 -- callers validate and confine bgPath (CLI flag or ui allowedRoots/server temp file) before preflight; os.OpenRoot confines Stat to base.
	root, err := os.OpenRoot(filepath.Dir(cleanPath))
	if err != nil {
		return fmt.Errorf("cannot access Background Visual %q: %w", bgPath, err)
	}
	defer func() { _ = root.Close() }()
	bgInfo, err := root.Stat(base)
	if err != nil {
		return fmt.Errorf("cannot access Background Visual %q: %w", bgPath, err)
	}
	if bgInfo.IsDir() {
		return fmt.Errorf("background visual path %q is a directory, expected a file", bgPath)
	}
	return nil
}

// ValidateVisualizerFilters verifies that all FFmpeg filters required for cfg's Path D preset exist.
// Pure-Go audio-reactive presets require no optional FFmpeg audio filters and return nil immediately;
// "black" checks the "color" filter using cachedFilters or `ffmpeg -hide_banner -filters` via ex.
func ValidateVisualizerFilters(ctx context.Context, cfg Config, ex MediaExecutor, cachedFilters map[string]bool) error {
	vizCfg, err := render.ValidateVisualizerConfig(cfg.VisualizerConfig())
	if err != nil {
		return err
	}
	spec, _ := render.LookupVisualizer(vizCfg.Preset)
	if len(spec.Required) == 0 {
		return nil
	}
	filters := cachedFilters
	if filters == nil {
		if ex == nil {
			return errors.New("media executor is required to probe FFmpeg visualizer filters")
		}
		filters, err = render.DetectFilters(ctx, ex)
		if err != nil {
			return err
		}
	}
	if ok, missing := render.PresetAvailable(vizCfg.Preset, filters); !ok {
		return fmt.Errorf("auto visualizer %q requires FFmpeg filter %q which is not available in this ffmpeg build (run --list-visualizers to inspect available presets)", vizCfg.Preset, missing)
	}
	return nil
}

// ValidateLegacyVisualizerFilters verifies that all legacy FFmpeg filtergraph filters required for
// cfg's Path D preset exist (used only when LegacyFFmpegFallback is opted in).
func ValidateLegacyVisualizerFilters(ctx context.Context, cfg Config, ex MediaExecutor, cachedFilters map[string]bool) error {
	vizCfg, err := render.ValidateVisualizerConfig(cfg.VisualizerConfig())
	if err != nil {
		return err
	}
	filters := cachedFilters
	if filters == nil {
		if ex == nil {
			return errors.New("media executor is required to probe FFmpeg visualizer filters")
		}
		filters, err = render.DetectFilters(ctx, ex)
		if err != nil {
			return err
		}
	}
	if ok, missing := render.LegacyPresetAvailable(vizCfg.Preset, filters); !ok {
		return fmt.Errorf("auto visualizer %q requires FFmpeg filter %q which is not available in this ffmpeg build (run --list-visualizers to inspect available presets)", vizCfg.Preset, missing)
	}
	return nil
}

// ResolveOutputPaths resolves effective --out and --timestamps file paths using --out-dir when set.
// Relative --out and --timestamps paths resolve inside --out-dir, while absolute paths override it.
func ResolveOutputPaths(cfg Config) (string, string, error) {
	if strings.ContainsRune(cfg.OutDir, '\x00') || strings.ContainsRune(cfg.Out, '\x00') || strings.ContainsRune(cfg.Timestamps, '\x00') {
		return "", "", errors.New("output path must not contain null bytes")
	}

	outDir := strings.TrimSpace(cfg.OutDir)
	rawOut := strings.TrimSpace(cfg.Out)
	if rawOut == "" {
		rawOut = "output.mp4"
	}
	if hasTrailingPathSeparator(rawOut) {
		return "", "", fmt.Errorf("--out path %q must reference a file, not a directory", rawOut)
	}

	rawTS := strings.TrimSpace(cfg.Timestamps)
	if rawTS == "" {
		rawTS = "timestamps.txt"
	}
	if hasTrailingPathSeparator(rawTS) {
		return "", "", fmt.Errorf("--timestamps path %q must reference a file, not a directory", rawTS)
	}

	outPath := rawOut
	tsPath := rawTS
	if outDir != "" {
		if !filepath.IsAbs(outPath) {
			outPath = filepath.Join(outDir, outPath)
		}
		if !filepath.IsAbs(tsPath) {
			tsPath = filepath.Join(outDir, tsPath)
		}
	}

	outPath = filepath.Clean(outPath)
	tsPath = filepath.Clean(tsPath)
	if outPath == "." || outPath == ".." {
		return "", "", fmt.Errorf("--out path %q must reference a file, not a directory", rawOut)
	}
	if tsPath == "." || tsPath == ".." {
		return "", "", fmt.Errorf("--timestamps path %q must reference a file, not a directory", rawTS)
	}
	return outPath, tsPath, nil
}

func hasTrailingPathSeparator(p string) bool {
	return strings.HasSuffix(p, "/") || strings.HasSuffix(p, `\`)
}

// PrepareOutputTargets resolves --out and --timestamps, validates they do not target existing
// directories, creates missing parent directories, and verifies writability upfront.
func PrepareOutputTargets(cfg Config) (Config, error) {
	if outDir := strings.TrimSpace(cfg.OutDir); outDir != "" {
		if info, err := os.Stat(outDir); err == nil && !info.IsDir() {
			return cfg, fmt.Errorf("--out-dir path %q exists and is not a directory", outDir)
		}
	}

	outPath, tsPath, err := ResolveOutputPaths(cfg)
	if err != nil {
		return cfg, err
	}
	if err := ensureOutputTarget("--out", outPath); err != nil {
		return cfg, err
	}
	if err := ensureOutputTarget("--timestamps", tsPath); err != nil {
		return cfg, err
	}

	cfg.Out = outPath
	cfg.Timestamps = tsPath
	return cfg, nil
}

func ensureOutputTarget(flagName, targetPath string) error {
	if info, err := os.Stat(targetPath); err == nil && info.IsDir() {
		return fmt.Errorf("%s path %q is a directory, expected a file", flagName, targetPath)
	}

	parent := filepath.Dir(targetPath)
	if pInfo, err := os.Stat(parent); err == nil && !pInfo.IsDir() {
		return fmt.Errorf("parent path %q for %s exists and is not a directory", parent, flagName)
	}
	// #nosec G301 -- user-facing output directory uses standard 0755 permissions.
	if err := os.MkdirAll(parent, 0755); err != nil {
		return fmt.Errorf("create parent directory %q for %s: %w", parent, flagName, err)
	}

	probeFile, err := os.CreateTemp(parent, ".ytmix-write-check-*")
	if err != nil {
		return fmt.Errorf("output directory %q for %s is not writable: %w", parent, flagName, err)
	}
	probeName := probeFile.Name()
	_ = probeFile.Close()
	_ = os.Remove(probeName)
	return nil
}
