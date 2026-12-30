package mixer

import (
	"strconv"
	"strings"
	"time"

	"github.com/GCherry/ytmix/internal/render"
)

// CLISynthesisOptions supplies UI/caller context outside mixer.Config when building
// an equivalent canonical `ytmix` CLI invocation.
type CLISynthesisOptions struct {
	// BGMode reconciles Layer 0 mode ("black", "visualizer", "upload", "local", or "").
	BGMode string
	// BGDisplayPath overrides cfg.BG for display (e.g. uploaded filename or "<background-visual>").
	BGDisplayPath string
	// PerTrackEnabled forces emitting `--track-media` even when cfg.TrackMedia is empty/off.
	PerTrackEnabled bool
	// HasCustomTrackOverrides overrides NeedsTrackMediaManifest(cfg) when a caller tracks
	// explicit user customizations separately from post-resolution Empty/Auto flags.
	HasCustomTrackOverrides *bool
	// Sound carries the optional CLI `--sound` preset or path (omitted when empty or "none").
	Sound string
	// OmitOutDir suppresses `--out-dir` (e.g. non-loopback LAN Studio sessions).
	OmitOutDir bool
}

// NormalizeOutputFilename trims raw, rejects directory-like values, and appends defaultExt
// when the basename has no extension.
func NormalizeOutputFilename(raw, defaultExt, fallback string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || hasTrailingPathSeparator(trimmed) {
		return fallback
	}
	slash := strings.ReplaceAll(trimmed, `\`, "/")
	base := slash
	if idx := strings.LastIndex(slash, "/"); idx >= 0 {
		base = slash[idx+1:]
	}
	if base == "" || base == "." || base == ".." {
		return fallback
	}
	if !strings.Contains(base, ".") {
		return trimmed + defaultExt
	}
	return trimmed
}

// NeedsTrackMediaManifest reports whether cfg requires a track_media_manifest.json file
// rather than `--track-media auto`.
func NeedsTrackMediaManifest(cfg Config) bool {
	if isManifestPath(cfg.TrackMedia) {
		return true
	}
	for _, ov := range cfg.TrackOverrides {
		if ov.Visualizer != nil ||
			strings.TrimSpace(ov.MediaPath) != "" ||
			ov.ExplicitEmpty ||
			strings.TrimSpace(string(ov.LayerMode)) != "" ||
			strings.TrimSpace(ov.ArtCardPosition) != "" ||
			strings.TrimSpace(ov.ArtCardSize) != "" ||
			ov.OverlayTitles != nil ||
			ov.DimTitles != nil ||
			strings.TrimSpace(ov.FontName) != "" ||
			ov.TitleDuration != nil ||
			strings.TrimSpace(string(ov.Transition)) != "" ||
			(ov.BeatReactive != nil && *ov.BeatReactive) ||
			ov.TrackBPM > 0 ||
			ov.MotionSubtlety > 0 {
			return true
		}
	}
	return false
}

func formatFadeToBlackFlag(d time.Duration) string {
	if d > 0 && d%time.Minute == 0 {
		return strconv.FormatInt(int64(d/time.Minute), 10) + "m"
	}
	return d.String()
}

// BuildCLIArgs synthesizes the canonical `ytmix` CLI argv slice matching cfg and opts.
func BuildCLIArgs(cfg Config, opts CLISynthesisOptions) []string {
	audioDir := strings.TrimSpace(cfg.AudioDir)
	if audioDir == "" {
		audioDir = "./tracks"
	}
	args := []string{"ytmix", "--audio-dir", audioDir}

	mode := strings.ToLower(strings.TrimSpace(opts.BGMode))
	if mode == "" {
		switch {
		case strings.EqualFold(strings.TrimSpace(cfg.Visualizer), "black"):
			mode = "black"
		case strings.TrimSpace(cfg.BG) == "" && strings.TrimSpace(opts.BGDisplayPath) == "" && strings.TrimSpace(cfg.Visualizer) != "":
			mode = "visualizer"
		default:
			mode = "local"
		}
	}

	res := strings.TrimSpace(cfg.VisualizerResolution)
	canvasW, canvasH := 1920, 1080
	if resSpec, ok := render.LookupResolution(res); ok {
		res = resSpec.ID
		canvasW, canvasH = resSpec.Width, resSpec.Height
	}

	switch mode {
	case "black":
		args = append(args, "--visualizer", "black")
		if res != "" && res != render.DefaultVisualizerResolution {
			args = append(args, "--visualizer-resolution", res)
		}
	case "visualizer":
		viz := strings.TrimSpace(cfg.Visualizer)
		if viz == "" {
			viz = render.DefaultVisualizerPreset
		}
		args = append(args, "--visualizer", viz)
		if res != "" && res != render.DefaultVisualizerResolution {
			args = append(args, "--visualizer-resolution", res)
		}
		if !strings.EqualFold(viz, "black") {
			p := strings.TrimSpace(cfg.VisualizerPrimary)
			sec := strings.TrimSpace(cfg.VisualizerSecondary)
			bg := strings.TrimSpace(cfg.VisualizerBG)
			if p != "" || sec != "" || bg != "" {
				if p != "" {
					args = append(args, "--visualizer-primary", p)
				}
				if sec != "" {
					args = append(args, "--visualizer-secondary", sec)
				}
				if bg != "" {
					args = append(args, "--visualizer-bg", bg)
				}
			} else if th := strings.TrimSpace(cfg.VisualizerTheme); th != "" && th != render.DefaultVisualizerTheme {
				args = append(args, "--visualizer-theme", th)
			}

			if pos := strings.TrimSpace(cfg.VisualizerPosition); pos != "" && pos != render.DefaultVisualizerPosition {
				args = append(args, "--visualizer-position", pos)
			}
			if sz := strings.TrimSpace(cfg.VisualizerSize); sz != "" && sz != render.DefaultVisualizerSize {
				if _, _, _, normSz, err := render.ParseVisualizerSize(sz, canvasW, canvasH); err == nil {
					sz = normSz
				}
				if sz != render.DefaultVisualizerSize {
					args = append(args, "--visualizer-size", sz)
				}
			}
			if !cfg.VisualizerGlow {
				args = append(args, "--visualizer-glow=false")
			}
			if cfg.VisualizerBrightness > 0 && cfg.VisualizerBrightness < render.DefaultVisualizerBrightness {
				args = append(args, "--visualizer-brightness", strconv.Itoa(cfg.VisualizerBrightness))
			}
			if cfg.FadeToBlack > 0 {
				args = append(args, "--fade-to-black", formatFadeToBlackFlag(cfg.FadeToBlack))
			}
		}
	default:
		bg := strings.TrimSpace(opts.BGDisplayPath)
		if bg == "" {
			bg = strings.TrimSpace(cfg.BG)
		}
		if bg == "" {
			bg = "<background-visual>"
		}
		args = append(args, "--bg", bg)
	}

	tmLower := strings.ToLower(strings.TrimSpace(cfg.TrackMedia))
	if opts.PerTrackEnabled || cfg.Segmented || isManifestPath(cfg.TrackMedia) || tmLower == string(TrackMediaAuto) {
		hasCustom := NeedsTrackMediaManifest(cfg)
		if opts.HasCustomTrackOverrides != nil {
			hasCustom = *opts.HasCustomTrackOverrides
		}
		target := "auto"
		if hasCustom {
			target = "track_media_manifest.json"
		}
		args = append(args, "--track-media", target)
		if layout := strings.TrimSpace(cfg.TrackMediaLayout); layout != "" && layout != string(TrackMediaLayoutAuto) {
			args = append(args, "--track-media-layout", layout)
		}
		if cardPos := strings.TrimSpace(cfg.ArtCardPosition); cardPos != "" && cardPos != render.DefaultArtCardPosition {
			args = append(args, "--art-card-position", cardPos)
		}
		if cardSize := strings.TrimSpace(cfg.ArtCardSize); cardSize != "" && cardSize != render.DefaultArtCardSize {
			args = append(args, "--art-card-size", cardSize)
		}
		if tr := strings.TrimSpace(cfg.TrackTransition); tr != "" && tr != string(render.TransitionCut) {
			args = append(args, "--track-transition", tr)
		}
	}

	if !opts.OmitOutDir {
		if outDir := strings.TrimSpace(cfg.OutDir); outDir != "" {
			args = append(args, "--out-dir", outDir)
		}
	}
	out := NormalizeOutputFilename(cfg.Out, ".mp4", "output.mp4")
	args = append(args, "--out", out)
	ts := NormalizeOutputFilename(cfg.Timestamps, ".txt", "timestamps.txt")
	if ts != "timestamps.txt" {
		args = append(args, "--timestamps", ts)
	}
	if cfg.Crossfade > 0 {
		args = append(args, "--crossfade", strconv.FormatFloat(cfg.Crossfade, 'f', -1, 64))
	}
	if cfg.Normalize {
		args = append(args, "--normalize")
	}
	if cfg.OverlayTitles {
		args = append(args, "--overlay-titles")
		if cfg.DimTitles {
			args = append(args, "--dim-titles")
		}
		if cfg.TitleDuration > 0 {
			args = append(args, "--title-duration", strconv.Itoa(cfg.TitleDuration))
		}
		if font := strings.TrimSpace(cfg.FontName); font != "" && font != "Arial" {
			args = append(args, "--font-name", font)
		}
	}
	if cfg.Shuffle {
		args = append(args, "--shuffle")
	}

	if cfg.AnimateLoops {
		args = append(args, "--animate-loops")
	}
	if cfg.BeatReactive {
		args = append(args, "--beat-reactive")
	}
	if cfg.MotionSubtlety > 0 && cfg.MotionSubtlety != 40 {
		args = append(args, "--motion-subtlety", strconv.Itoa(cfg.MotionSubtlety))
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.LoopProvider))
	if provider != "" && provider != "local" {
		args = append(args, "--loop-provider", provider)
		if model := strings.TrimSpace(cfg.LoopModel); model != "" {
			args = append(args, "--loop-model", model)
		}
		if cfg.LoopMaxCostUSD > 0 {
			args = append(args, "--loop-max-cost", strconv.FormatFloat(cfg.LoopMaxCostUSD, 'f', 2, 64))
		}
	}
	if cfg.LoopDuration > 0 {
		args = append(args, "--loop-duration", strconv.FormatFloat(cfg.LoopDuration, 'f', -1, 64))
	}
	if prompt := strings.TrimSpace(cfg.LoopPrompt); prompt != "" {
		args = append(args, "--loop-prompt", prompt)
	}
	if snd := strings.TrimSpace(opts.Sound); snd != "" && !strings.EqualFold(snd, "none") {
		args = append(args, "--sound", snd)
	}
	return args
}

func quoteCLIToken(tok string) string {
	if tok == "" {
		return `""`
	}
	if strings.ContainsAny(tok, " \t\r\n#<>"+"\"'&|;()$`") {
		escaped := strings.ReplaceAll(tok, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		return `"` + escaped + `"`
	}
	return tok
}

// FormatCLICommand renders args as a shell-safe single-line command string.
func FormatCLICommand(args []string) string {
	if len(args) == 0 {
		return ""
	}
	quoted := make([]string, len(args))
	for i, tok := range args {
		quoted[i] = quoteCLIToken(tok)
	}
	return strings.Join(quoted, " ")
}
