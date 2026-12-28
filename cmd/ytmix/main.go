package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/GCherry/ytmix/internal/mcp"
	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
	"github.com/GCherry/ytmix/internal/sound"
	"github.com/GCherry/ytmix/internal/subtitle"
	"github.com/GCherry/ytmix/internal/ui"
)

var version = "0.1.0"

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(val string) error {
	trimmed := strings.TrimSpace(val)
	if trimmed != "" {
		*s = append(*s, trimmed)
	}
	return nil
}

type pathFlagTargets struct {
	audioDir   *string
	bg         *string
	outDir     *string
	out        *string
	timestamps *string
}

type pathFlagDescriptions struct {
	audioDir   string
	bg         string
	outDir     string
	out        string
	timestamps string
}

func registerPathFlags(fs *flag.FlagSet, targets pathFlagTargets, desc pathFlagDescriptions) {
	fs.StringVar(targets.audioDir, "audio-dir", "./tracks", desc.audioDir)
	fs.StringVar(targets.bg, "bg", "", desc.bg)
	fs.StringVar(targets.outDir, "out-dir", "", desc.outDir)
	fs.StringVar(targets.out, "out", "output.mp4", desc.out)
	fs.StringVar(targets.timestamps, "timestamps", "timestamps.txt", desc.timestamps)
}

func parseFlagSet(fs *flag.FlagSet, args []string, helpOut io.Writer) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) && helpOut != nil {
			fs.SetOutput(helpOut)
			fs.Usage()
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	return nil
}

// UIConfig holds the CLI configuration for the `ytmix ui` local web server subcommand.
type UIConfig struct {
	Host       string
	Port       int
	NoOpen     bool
	AudioDir   string
	BG         string
	OutDir     string
	Out        string
	Timestamps string
	AllowDirs  []string
}

// IsUISubcommand reports whether args invoke the `ui` subcommand.
func IsUISubcommand(args []string) bool {
	return len(args) > 0 && args[0] == "ui"
}

// NewUIFlagSet configures the CLI flag definitions for `ytmix ui`.
func NewUIFlagSet(cfg *UIConfig, output io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("ytmix ui", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintln(out, "Usage: ytmix ui [flags]")
		fmt.Fprintln(out, "Launch the Editorial Mix Studio local web & mobile server.")
		fmt.Fprintln(out, "\nFlags:")
		fs.PrintDefaults()
	}

	fs.StringVar(&cfg.Host, "host", "127.0.0.1", "Bind host address (set 0.0.0.0 for LAN/mobile access).")
	fs.IntVar(&cfg.Port, "port", 8080, "HTTP listen port (0 selects an ephemeral port).")
	fs.BoolVar(&cfg.NoOpen, "no-open", false, "Do not automatically open the browser on startup.")
	registerPathFlags(fs, pathFlagTargets{
		audioDir:   &cfg.AudioDir,
		bg:         &cfg.BG,
		outDir:     &cfg.OutDir,
		out:        &cfg.Out,
		timestamps: &cfg.Timestamps,
	}, pathFlagDescriptions{
		audioDir:   "Default local folder path prefilled in the UI.",
		bg:         "Default local Background Visual path prefilled in the UI.",
		outDir:     "Default output directory prefilled in the UI and allowed for local reads/writes.",
		out:        "Default output .mp4 filename prefilled in the UI.",
		timestamps: "Default Chapter Timestamps filename prefilled in the UI.",
	})
	fs.Var((*stringSliceFlag)(&cfg.AllowDirs), "allow-dir", "Additional local directory allowed for loopback UI browsing and output (repeatable).")
	return fs
}

// ParseUIFlags parses `ytmix ui` subcommand arguments into a UIConfig.
func ParseUIFlags(args []string) (UIConfig, error) {
	return parseUIFlags(args, nil)
}

func parseUIFlags(args []string, helpOut io.Writer) (UIConfig, error) {
	var cfg UIConfig
	fs := NewUIFlagSet(&cfg, io.Discard)
	if err := parseFlagSet(fs, args, helpOut); err != nil {
		return UIConfig{}, err
	}
	cfg.Host = strings.TrimSpace(cfg.Host)
	if cfg.Host == "" {
		return UIConfig{}, errors.New("--host must not be empty")
	}
	if cfg.Port < 0 || cfg.Port > 65535 {
		return UIConfig{}, fmt.Errorf("--port must be between 0 and 65535 (got %d)", cfg.Port)
	}
	return cfg, nil
}

// IsMCPSubcommand reports whether args invoke the `mcp` subcommand.
func IsMCPSubcommand(args []string) bool {
	return len(args) > 0 && args[0] == "mcp"
}

// NewMCPFlagSet configures the CLI flag definitions for `ytmix mcp`.
func NewMCPFlagSet(output io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("ytmix mcp", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintln(out, "Usage: ytmix mcp")
		fmt.Fprintln(out, "Run ytmix as a stdio Model Context Protocol (MCP) JSON-RPC 2.0 server.")
		fs.PrintDefaults()
	}
	return fs
}

// ParseMCPFlags parses `ytmix mcp` subcommand arguments.
func ParseMCPFlags(args []string) error {
	return parseMCPFlags(args, nil)
}

func parseMCPFlags(args []string, helpOut io.Writer) error {
	fs := NewMCPFlagSet(io.Discard)
	return parseFlagSet(fs, args, helpOut)
}

// IsHelpSubcommand reports whether args invoke the `help` subcommand.
func IsHelpSubcommand(args []string) bool {
	return len(args) > 0 && args[0] == "help"
}

// CLIOptions holds auxiliary CLI mode flags outside mixer.Config.
type CLIOptions struct {
	ListVisualizers bool
	ListFonts       bool
	Estimate        bool
	Sound           string
}

// NewFlagSet configures the CLI flag definitions for ytmix.
func NewFlagSet(cfg *mixer.Config, output io.Writer) *flag.FlagSet {
	return NewCLIFlagSetWithOptions(cfg, nil, output)
}

// NewCLIFlagSet configures the CLI flag definitions for ytmix, including --list-visualizers.
func NewCLIFlagSet(cfg *mixer.Config, listVisualizers *bool, output io.Writer) *flag.FlagSet {
	return newCLIFlagSet(cfg, listVisualizers, nil, nil, nil, output)
}

// NewCLIFlagSetWithOptions configures the CLI flag definitions for ytmix, including --list-visualizers, --list-fonts, --estimate, and --sound.
func NewCLIFlagSetWithOptions(cfg *mixer.Config, opts *CLIOptions, output io.Writer) *flag.FlagSet {
	var dummy CLIOptions
	target := &dummy
	if opts != nil {
		target = opts
	}
	return newCLIFlagSet(cfg, &target.ListVisualizers, &target.ListFonts, &target.Estimate, &target.Sound, output)
}

func newCLIFlagSet(cfg *mixer.Config, listVisualizers *bool, listFonts *bool, estimate *bool, soundOpt *string, output io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("ytmix", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintln(out, "Usage:")
		fmt.Fprintln(out, "  ytmix [flags]           Compile .mp3 Tracks and a Background Visual into a 1080p .mp4 Mix")
		fmt.Fprintln(out, "  ytmix ui [flags]        Launch the Editorial Mix Studio local web & mobile UI")
		fmt.Fprintln(out, "  ytmix mcp               Run ytmix as a stdio Model Context Protocol (MCP) server")
		fmt.Fprintln(out, "  ytmix help [command]    Show help for ytmix or a subcommand")
		fmt.Fprintln(out, "\nFlags:")
		fs.PrintDefaults()
	}

	registerPathFlags(fs, pathFlagTargets{
		audioDir:   &cfg.AudioDir,
		bg:         &cfg.BG,
		outDir:     &cfg.OutDir,
		out:        &cfg.Out,
		timestamps: &cfg.Timestamps,
	}, pathFlagDescriptions{
		audioDir:   "Directory containing input .mp3 files.",
		bg:         "Optional path to Background Visual (.jpg, .jpeg, .png, .webp, .mp4, .mov, .gif). Omit to use Path D Auto Visualizer.",
		outDir:     "Directory where relative --out and --timestamps paths are written.",
		out:        "Output .mp4 video path (relative paths resolve inside --out-dir when set).",
		timestamps: "Output file path for YouTube Chapter Timestamps (relative paths resolve inside --out-dir when set).",
	})
	fs.Float64Var(&cfg.Crossfade, "crossfade", 0, "Crossfade duration in seconds between Tracks.")
	fs.BoolVar(&cfg.Normalize, "normalize", false, "Normalize each Track to -14 LUFS.")
	fs.BoolVar(&cfg.OverlayTitles, "overlay-titles", false, "Burn Display Titles into the bottom-left corner via .ass subtitles.")
	fs.IntVar(&cfg.TitleDuration, "title-duration", 0, "Seconds to display each Display Title (0 = full Track).")
	fs.StringVar(&cfg.FontName, "font-name", "Arial", "Font family name used in the .ass subtitle script.")
	fs.BoolVar(&cfg.Shuffle, "shuffle", false, "Randomize Track order instead of sorting alphabetically.")
	fs.StringVar(&cfg.Visualizer, "visualizer", "", "Path D Auto Visualizer preset when --bg is omitted (default bars; see --list-visualizers).")
	fs.StringVar(&cfg.VisualizerTheme, "visualizer-theme", render.DefaultVisualizerTheme, "Path D Color Theme (see --list-visualizers; 12 built-in themes).")
	fs.StringVar(&cfg.VisualizerPrimary, "visualizer-primary", "", "Optional custom Path D primary hex color (e.g. #3EE6B5) overriding --visualizer-theme.")
	fs.StringVar(&cfg.VisualizerSecondary, "visualizer-secondary", "", "Optional custom Path D secondary hex color (e.g. #E8BE5A) overriding --visualizer-theme.")
	fs.StringVar(&cfg.VisualizerBG, "visualizer-bg", "", "Optional custom Path D background hex color (e.g. #0B0C0D) overriding --visualizer-theme.")
	fs.StringVar(&cfg.VisualizerResolution, "visualizer-resolution", render.DefaultVisualizerResolution, "Path D output resolution (1080p, 1440p, 4k).")
	fs.StringVar(&cfg.VisualizerPosition, "visualizer-position", render.DefaultVisualizerPosition, "Path D visualizer placement (center, bottom, top, bottom-left, bottom-right).")
	fs.StringVar(&cfg.VisualizerSize, "visualizer-size", render.DefaultVisualizerSize, "Path D visualizer size preset (full, large, medium, small, compact-bar) or custom WxH / W%xH% (e.g. 1200x260 or 50%x30%).")
	fs.BoolVar(&cfg.VisualizerGlow, "visualizer-glow", true, "Apply subtle glow blur on Path D Auto Visualizer presets.")
	fs.IntVar(&cfg.VisualizerBrightness, "visualizer-brightness", render.DefaultVisualizerBrightness, "Global Path D visualizer brightness percentage in 10..100.")
	fs.DurationVar(&cfg.FadeToBlack, "fade-to-black", 0, "Fade Path D video and burned Title Overlays to #000000 black after this duration (e.g. 15m; 0 disables).")
	fs.BoolVar(&cfg.DimTitles, "dim-titles", false, "Use low-luminance translucent warm-gray ASS styling for Title Overlays.")
	fs.StringVar(&cfg.TrackMedia, "track-media", string(mixer.TrackMediaOff), "Per-Track visual attachment mode: off, auto (sidecar/ID3), or <manifest.json>.")
	fs.StringVar(&cfg.TrackMediaLayout, "track-media-layout", string(mixer.TrackMediaLayoutAuto), "Default layout for per-Track visuals: auto, fullscreen, or card.")
	fs.StringVar(&cfg.ArtCardPosition, "art-card-position", render.DefaultArtCardPosition, "Art Card layout preset (center, left-half, right-half, top-left, top-right, bottom-left, bottom-right) or custom X,Y in pixels or percentages (e.g. 120,80 or 10%,15%).")
	fs.StringVar(&cfg.ArtCardSize, "art-card-size", render.DefaultArtCardSize, "Art Card size preset (auto, large, medium, small) or custom WxH / W%xH% (e.g. 600x400 or 35%x50%).")
	fs.StringVar(&cfg.TrackTransition, "track-transition", string(render.TransitionCut), "Visual transition across Track segment boundaries: cut or dip.")
	fs.BoolVar(&cfg.AnimateLoops, "animate-loops", false, "Convert static Background Visual / Track Visual images into cached 30fps seamless loops before rendering.")
	fs.BoolVar(&cfg.BeatReactive, "beat-reactive", false, "Detect Track BPM and apply subtle beat-synced luminance pulse & musical-bar loop snapping.")
	fs.IntVar(&cfg.MotionSubtlety, "motion-subtlety", 40, "Subtlety percentage (0..100) for local loop animation and beat-reactive motion.")
	fs.StringVar(&cfg.LoopProvider, "loop-provider", "local", "Seamless loop generation provider: local ($0.00 default), gemini (GEMINI_API_KEY), or fal (FAL_KEY).")
	fs.StringVar(&cfg.LoopModel, "loop-model", "", "Optional model override for --loop-provider (e.g. gemini-omni-1.2-flash or fal-ai/minimax-h3-max).")
	fs.Float64Var(&cfg.LoopDuration, "loop-duration", 0, "Target seamless loop duration in seconds (3..10; 0 auto-snaps to musical bars or defaults to 6s).")
	fs.StringVar(&cfg.LoopPrompt, "loop-prompt", "", "Optional subtle-motion creative prompt for AI loop generation.")
	fs.Float64Var(&cfg.LoopMaxCostUSD, "loop-max-cost", 0, "Pre-flight per-loop USD spend confirmation cap required when using paid --loop-provider (gemini/fal).")

	var dummyList bool
	listTarget := &dummyList
	if listVisualizers != nil {
		listTarget = listVisualizers
	}
	fs.BoolVar(listTarget, "list-visualizers", false, "List all built-in Path D Auto Visualizer presets and Color Themes and exit.")

	var dummyListFonts bool
	listFontsTarget := &dummyListFonts
	if listFonts != nil {
		listFontsTarget = listFonts
	}
	fs.BoolVar(listFontsTarget, "list-fonts", false, "List bundled open-licensed fonts and detected host system fonts and exit.")

	var dummyEstimate bool
	estimateTarget := &dummyEstimate
	if estimate != nil {
		estimateTarget = estimate
	}
	fs.BoolVar(estimateTarget, "estimate", false, "Probe Tracks and Background Visual, print the estimated render duration breakdown, and exit without rendering.")

	var dummySound string
	soundTarget := &dummySound
	if soundOpt != nil {
		soundTarget = soundOpt
	}
	fs.StringVar(soundTarget, "sound", "", "Play a completion sound when Mix processing finishes: chime, tape, ding, ambient, bell, none, or a local .wav file path.")
	return fs
}

// ParseFlags parses CLI arguments into a mixer.Config.
func ParseFlags(args []string) (mixer.Config, error) {
	cfg, _, err := ParseCLIOptions(args)
	return cfg, err
}

// ParseCLIFlags parses CLI arguments into a mixer.Config and reports whether --list-visualizers was requested.
func ParseCLIFlags(args []string) (mixer.Config, bool, error) {
	cfg, opts, err := ParseCLIOptions(args)
	return cfg, opts.ListVisualizers, err
}

// ParseCLIOptions parses CLI arguments into a mixer.Config and auxiliary CLIOptions.
func ParseCLIOptions(args []string) (mixer.Config, CLIOptions, error) {
	return parseCLIOptions(args, nil)
}

func parseCLIOptions(args []string, helpOut io.Writer) (mixer.Config, CLIOptions, error) {
	var cfg mixer.Config
	var opts CLIOptions
	fs := NewCLIFlagSetWithOptions(&cfg, &opts, io.Discard)
	if err := parseFlagSet(fs, args, helpOut); err != nil {
		return mixer.Config{}, CLIOptions{}, err
	}
	if _, err := sound.ParseSpec(opts.Sound); err != nil {
		return mixer.Config{}, CLIOptions{}, err
	}
	plan, err := mixer.BuildPlan(mixer.PlanInput{
		Config:               cfg,
		VisualizerBrightness: &cfg.VisualizerBrightness,
		SkipBinaryCheck:      true,
		SkipFileCheck:        true,
	})
	if err != nil {
		return mixer.Config{}, CLIOptions{}, err
	}
	return plan.Config, opts, nil
}

// RunEstimate executes a zero-side-effect dry-run estimate without creating output directories or running FFmpeg render.
func RunEstimate(ctx context.Context, plan mixer.MixPlan, w io.Writer, lookPath func(string) (string, error), runner mixer.CommandRunner) error {
	built, err := mixer.BuildPlan(mixer.PlanInput{
		Config:   plan.Config,
		LookPath: lookPath,
	})
	if err != nil {
		return err
	}
	if built.Path == render.PathD && runner != nil {
		if err := built.ValidateVisualizerFilters(ctx, runner, nil); err != nil {
			return err
		}
	}
	var tracks []mixer.Track
	if built.Segmented {
		tracks, err = probe.ProbeTracksWithArt(ctx, built.Config.AudioDir, built.Config.Shuffle, nil, runner)
	} else {
		tracks, err = probe.ProbeTracks(ctx, built.Config.AudioDir, built.Config.Shuffle, nil, runner)
	}
	if err != nil {
		return err
	}
	est, err := built.Estimate(ctx, tracks, mixer.EstimateOptions{
		ArtProbed:            built.Segmented,
		SkipFilterValidation: true,
		LookPath:             lookPath,
		Runner:               runner,
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, built.FormatEstimateReport(len(tracks), est))
	return err
}

// PrintVisualizers prints all built-in Path D Auto Visualizer presets (with live FFmpeg filter availability) and Color Themes.
func PrintVisualizers(ctx context.Context, w io.Writer, lookPath func(string) (string, error), runner mixer.CommandRunner) error {
	var avail map[string]bool
	hasFFmpeg := false
	if lookPath != nil && runner != nil {
		if _, err := lookPath("ffmpeg"); err == nil {
			if detected, err := render.DetectFilters(ctx, runner); err == nil {
				avail = detected
				hasFFmpeg = true
			}
		}
	}

	if _, err := fmt.Fprintln(w, "Path D Auto Visualizer Presets (--visualizer):"); err != nil {
		return err
	}
	for _, spec := range render.ListVisualizers() {
		status := "unknown (ffmpeg not on PATH)"
		if hasFFmpeg {
			if ok, missing := render.PresetAvailable(spec.ID, avail); ok {
				status = "ready"
			} else {
				status = fmt.Sprintf("unavailable (missing %s)", missing)
			}
		}
		if _, err := fmt.Fprintf(w, "  %-12s  %-8s  %-18s  %-14s  %s\n", spec.ID, spec.Category, spec.Filter, status, spec.Description); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintln(w, "\nPath D Color Themes (--visualizer-theme):"); err != nil {
		return err
	}
	for _, th := range render.ListThemes() {
		if _, err := fmt.Fprintf(w, "  %-14s  %-24s  primary=%s secondary=%s bg=%s\n", th.ID, th.Name, th.Primary, th.Secondary, th.BG); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintln(w, "\nPath D Output Resolutions (--visualizer-resolution):"); err != nil {
		return err
	}
	for _, res := range render.ListResolutions() {
		if _, err := fmt.Fprintf(w, "  %-8s  %-14s  %dx%d  %s\n", res.ID, res.Name, res.Width, res.Height, res.Description); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintln(w, "\nPath D Visualizer Positions (--visualizer-position):"); err != nil {
		return err
	}
	for _, pos := range render.ListVisualizerPositions() {
		if _, err := fmt.Fprintf(w, "  %-14s  %-16s  %s\n", pos.ID, pos.Name, pos.Description); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintln(w, "\nPath D Visualizer Sizes (--visualizer-size; also accepts custom WxH e.g. 1200x260):"); err != nil {
		return err
	}
	for _, sz := range render.ListVisualizerSizes() {
		if _, err := fmt.Fprintf(w, "  %-14s  %-22s  %s\n", sz.ID, sz.Name, sz.Description); err != nil {
			return err
		}
	}
	return nil
}

// PrintFonts prints bundled open-licensed fonts and detected host system fonts for --font-name.
func PrintFonts(w io.Writer, goos string) error {
	catalog := subtitle.ListFonts(goos)
	if _, err := fmt.Fprintf(w, "Default Title Overlay font: %s\n\nBundled Open-Licensed Fonts (SIL OFL 1.1 — always available):\n", catalog.DefaultFont); err != nil {
		return err
	}
	for _, f := range catalog.Bundled {
		if _, err := fmt.Fprintf(w, "  %-20s [%s]\n", f.Family, f.Category); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "\nSystem Fonts (%d detected on %s):\n", len(catalog.System), goos); err != nil {
		return err
	}
	if len(catalog.System) == 0 {
		if _, err := fmt.Fprintln(w, "  (none detected)"); err != nil {
			return err
		}
		return nil
	}
	for _, fam := range catalog.System {
		if _, err := fmt.Fprintf(w, "  %s\n", fam); err != nil {
			return err
		}
	}
	return nil
}

type cliDeps struct {
	stdin            io.Reader
	stdout           io.Writer
	stderr           io.Writer
	isTTY            bool
	goos             string
	lookPath         func(string) (string, error)
	runner           mixer.CommandRunner
	streamRunner     mixer.StreamRunner
	printVisualizers func(context.Context, io.Writer, func(string) (string, error), mixer.CommandRunner) error
	printFonts       func(io.Writer, string) error
	runEstimate      func(context.Context, mixer.MixPlan, io.Writer, func(string) (string, error), mixer.CommandRunner) error
	runMix           func(context.Context, mixer.MixPlan, mixer.TelemetrySink, func(string) (string, error), mixer.CommandRunner, mixer.StreamRunner) error
	playSound        func(context.Context, sound.Spec, sound.Kind, sound.Options) error
	runUI            func(context.Context, UIConfig, io.Writer) error
	runMCP           func(context.Context, io.Reader, io.Writer, io.Writer, func(string) (string, error), mcp.CommandRunner, string) error
}

func defaultCLIDeps() cliDeps {
	return cliDeps{
		stdin:            os.Stdin,
		stdout:           os.Stdout,
		stderr:           os.Stderr,
		isTTY:            isCharDevice(os.Stdout),
		goos:             runtime.GOOS,
		lookPath:         exec.LookPath,
		runner:           mixer.ExecCommandRunner,
		streamRunner:     mixer.ExecStreamRunner,
		printVisualizers: PrintVisualizers,
		printFonts:       PrintFonts,
		runEstimate:      RunEstimate,
		runMix:           mixer.Run,
		playSound:        sound.Play,
		runUI:            runUIServer,
		runMCP:           runMCPServer,
	}
}

func (d cliDeps) withDefaults() cliDeps {
	if d.stdin == nil {
		d.stdin = strings.NewReader("")
	}
	if d.stdout == nil {
		d.stdout = io.Discard
	}
	if d.stderr == nil {
		d.stderr = io.Discard
	}
	if d.goos == "" {
		d.goos = runtime.GOOS
	}
	if d.printVisualizers == nil {
		d.printVisualizers = PrintVisualizers
	}
	if d.printFonts == nil {
		d.printFonts = PrintFonts
	}
	if d.runEstimate == nil {
		d.runEstimate = RunEstimate
	}
	if d.runMix == nil {
		d.runMix = mixer.Run
	}
	if d.playSound == nil {
		d.playSound = sound.Play
	}
	if d.runUI == nil {
		d.runUI = runUIServer
	}
	if d.runMCP == nil {
		d.runMCP = runMCPServer
	}
	return d
}

func runHelpCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintf(stderr, "Error: unexpected arguments: %s\n", strings.Join(args[1:], " "))
		return 2
	}
	if len(args) == 0 {
		NewCLIFlagSetWithOptions(&mixer.Config{}, &CLIOptions{}, stdout).Usage()
		return 0
	}
	switch args[0] {
	case "-h", "--help":
		NewCLIFlagSetWithOptions(&mixer.Config{}, &CLIOptions{}, stdout).Usage()
		return 0
	case "ui":
		NewUIFlagSet(&UIConfig{}, stdout).Usage()
		return 0
	case "mcp":
		NewMCPFlagSet(stdout).Usage()
		return 0
	default:
		fmt.Fprintf(stderr, "Error: unknown help topic %q\n\n", args[0])
		NewCLIFlagSetWithOptions(&mixer.Config{}, &CLIOptions{}, stderr).Usage()
		return 2
	}
}

func run(ctx context.Context, args []string, deps cliDeps) int {
	deps = deps.withDefaults()

	if IsHelpSubcommand(args) {
		return runHelpCommand(args[1:], deps.stdout, deps.stderr)
	}

	if IsMCPSubcommand(args) {
		if err := parseMCPFlags(args[1:], deps.stderr); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			fmt.Fprintf(deps.stderr, "Error: %v\n", err)
			return 2
		}
		if err := deps.runMCP(ctx, deps.stdin, deps.stdout, deps.stderr, deps.lookPath, deps.runner, deps.goos); err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintf(deps.stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	}

	if IsUISubcommand(args) {
		uiCfg, err := parseUIFlags(args[1:], deps.stderr)
		if err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			fmt.Fprintf(deps.stderr, "Error: %v\n", err)
			return 2
		}
		if err := deps.runUI(ctx, uiCfg, deps.stdout); err != nil {
			fmt.Fprintf(deps.stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	}

	cfg, opts, err := parseCLIOptions(args, deps.stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(deps.stderr, "Error: %v\n", err)
		return 2
	}
	if opts.ListVisualizers {
		if err := deps.printVisualizers(ctx, deps.stdout, deps.lookPath, deps.runner); err != nil {
			fmt.Fprintf(deps.stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	}
	if opts.ListFonts {
		if err := deps.printFonts(deps.stdout, deps.goos); err != nil {
			fmt.Fprintf(deps.stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	}
	plan := mixer.MixPlan{Config: cfg}
	if opts.Estimate {
		if err := deps.runEstimate(ctx, plan, deps.stdout, deps.lookPath, deps.runner); err != nil {
			fmt.Fprintf(deps.stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	}

	soundSpec, _ := sound.ParseSpec(opts.Sound)
	soundOpts := sound.Options{
		GOOS:     deps.goos,
		IsTTY:    deps.isTTY,
		Stderr:   deps.stderr,
		LookPath: deps.lookPath,
	}

	if err := deps.runMix(ctx, plan, mixer.NewCLITelemetry(deps.stdout, deps.isTTY), deps.lookPath, deps.runner, deps.streamRunner); err != nil {
		if deps.isTTY {
			fmt.Fprintln(deps.stdout)
		}
		fmt.Fprintf(deps.stderr, "Error: %v\n", err)
		if soundSpec.Enabled() && !errors.Is(err, context.Canceled) && !errors.Is(ctx.Err(), context.Canceled) {
			_ = deps.playSound(context.Background(), soundSpec, sound.KindError, soundOpts)
		}
		return 1
	}
	if soundSpec.Enabled() {
		_ = deps.playSound(ctx, soundSpec, sound.KindComplete, soundOpts)
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if code := run(ctx, os.Args[1:], defaultCLIDeps()); code != 0 {
		os.Exit(code)
	}
}

func isCharDevice(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func runUIServer(ctx context.Context, uiCfg UIConfig, out io.Writer) error {
	srv, err := ui.NewServer(ui.Config{
		Host:            uiCfg.Host,
		Port:            uiCfg.Port,
		AudioDir:        uiCfg.AudioDir,
		BG:              uiCfg.BG,
		OutDir:          uiCfg.OutDir,
		Out:             uiCfg.Out,
		Timestamps:      uiCfg.Timestamps,
		AllowDirs:       uiCfg.AllowDirs,
		IncludeHomeRoot: true,
		LookPath:        exec.LookPath,
		Runner:          mixer.ExecCommandRunner,
		StreamRunner:    mixer.ExecStreamRunner,
		FramePipeRunner: render.ExecFramePipeRunner,
		GOOS:            runtime.GOOS,
	})
	if err != nil {
		return err
	}
	defer srv.Close()

	listenAddr := net.JoinHostPort(uiCfg.Host, strconv.Itoa(uiCfg.Port))
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", listenAddr, err)
	}
	defer func() { _ = ln.Close() }()

	actualPort := uiCfg.Port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}
	displayHost := uiCfg.Host
	isWildcardBind := displayHost == "0.0.0.0" || displayHost == "::"
	if isWildcardBind {
		displayHost = "127.0.0.1"
	}
	url := fmt.Sprintf("http://%s", net.JoinHostPort(displayHost, strconv.Itoa(actualPort)))
	fmt.Fprintf(out, "Editorial Mix Studio listening on %s (bound: %s)\n", url, ln.Addr().String())
	if !uiCfg.NoOpen && !isWildcardBind {
		openBrowserBestEffort(ctx, url)
	}

	httpSrv := srv.HTTPServer(ln.Addr().String())
	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		srv.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		return <-errCh
	}
}

func openBrowserBestEffort(ctx context.Context, url string) {
	if !strings.HasPrefix(url, "http://") {
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		// #nosec G204 -- opens validated local http:// URL in system browser via discrete args.
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		// #nosec G204 -- opens validated local http:// URL in system browser via discrete args.
		cmd = exec.CommandContext(ctx, "open", url)
	default:
		// #nosec G204 -- opens validated local http:// URL in system browser via discrete args.
		cmd = exec.CommandContext(ctx, "xdg-open", url)
	}
	_ = cmd.Start()
}

func runMCPServer(
	ctx context.Context,
	in io.Reader,
	out io.Writer,
	errOut io.Writer,
	lookPath func(string) (string, error),
	runner mcp.CommandRunner,
	goos string,
) error {
	srv := mcp.NewServer(mcp.ServerConfig{
		In:     in,
		Out:    out,
		ErrOut: errOut,
		Info: mcp.ServerInfo{
			Name:    "ytmix",
			Version: version,
		},
	})
	mcp.RegisterCapabilitiesTool(srv.Registry, mcp.CapabilitiesDeps{
		LookPath: lookPath,
		Runner:   runner,
		GOOS:     goos,
	})
	mcp.RegisterInspectTools(srv.Registry, mcp.InspectDeps{
		Runner: runner,
	})
	mcp.RegisterPlanTools(srv.Registry, mcp.PlanDeps{
		LookPath: lookPath,
		Runner:   runner,
	})
	mcp.RegisterResourcesAndPrompts(srv.Registry, mcp.ResourcesPromptsDeps{
		LookPath: lookPath,
		Runner:   runner,
	})
	mcp.RegisterLoopTools(srv.Registry, mcp.LoopDeps{
		Runner:          runner,
		FramePipeRunner: render.ExecFramePipeRunner,
		GOOS:            goos,
	})
	mgr := mcp.RegisterRenderTools(srv.Registry, mcp.RenderDeps{
		LookPath:     lookPath,
		Runner:       runner,
		StreamRunner: mixer.ExecStreamRunner,
	})
	defer mgr.Close()
	return srv.Serve(ctx)
}
