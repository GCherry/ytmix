package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
)

type mixTrackInput struct {
	Path         string  `json:"path"`
	FileName     string  `json:"fileName"`
	DisplayTitle string  `json:"displayTitle"`
	DurationSec  float64 `json:"durationSec"`
}

type mixArgs struct {
	AudioDir             string               `json:"audioDir"`
	Tracks               []mixTrackInput      `json:"tracks"`
	BG                   string               `json:"bg"`
	Crossfade            float64              `json:"crossfade"`
	Normalize            bool                 `json:"normalize"`
	OverlayTitles        bool                 `json:"overlayTitles"`
	TitleDuration        int                  `json:"titleDuration"`
	FontName             string               `json:"fontName"`
	Shuffle              bool                 `json:"shuffle"`
	Visualizer           string               `json:"visualizer"`
	VisualizerTheme      string               `json:"visualizerTheme"`
	VisualizerPrimary    string               `json:"visualizerPrimary"`
	VisualizerSecondary  string               `json:"visualizerSecondary"`
	VisualizerBG         string               `json:"visualizerBg"`
	VisualizerResolution string               `json:"visualizerResolution"`
	VisualizerPosition   string               `json:"visualizerPosition"`
	VisualizerSize       string               `json:"visualizerSize"`
	VisualizerGlow       *bool                `json:"visualizerGlow"`
	VisualizerBrightness *int                 `json:"visualizerBrightness"`
	FadeToBlack          string               `json:"fadeToBlack"`
	DimTitles            bool                 `json:"dimTitles"`
	AnimateLoops         bool                 `json:"animateLoops"`
	BeatReactive         bool                 `json:"beatReactive"`
	MotionSubtlety       int                  `json:"motionSubtlety"`
	TrackMedia           string               `json:"trackMedia"`
	Manifest             string               `json:"manifest"`
	TrackMediaLayout     string               `json:"trackMediaLayout"`
	ArtCardPosition      string               `json:"artCardPosition"`
	ArtCardSize          string               `json:"artCardSize"`
	TrackTransition      string               `json:"trackTransition"`
	TrackOverrides       []trackOverrideInput `json:"trackOverrides"`
}

func buildMixInputSchemaProperties(requireTrackPath bool) map[string]any {
	trackItem := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Local path to the .mp3 Track file (probed via ffprobe if durationSec is omitted).",
			},
			"fileName": map[string]any{
				"type":        "string",
				"description": "Optional filename used for fallback Display Title derivation.",
			},
			"displayTitle": map[string]any{
				"type":        "string",
				"description": "Optional Display Title override for Chapter Timestamps and Title Overlays.",
			},
			"durationSec": map[string]any{
				"type":             "number",
				"description":      "Optional Track duration in seconds (> 0). Probed via ffprobe when omitted.",
				"exclusiveMinimum": 0,
			},
		},
		"additionalProperties": false,
	}
	tracksDesc := "Explicit ordered list of Tracks (mutually exclusive with audioDir). Each item requires durationSec > 0 or a local .mp3 path to probe."
	if requireTrackPath {
		trackItem["required"] = []string{"path"}
		tracksDesc = "Explicit ordered list of .mp3 Tracks (mutually exclusive with audioDir). Preserves Track order and Display Title overrides without modifying files on disk."
	}

	props := map[string]any{
		"audioDir": map[string]any{
			"type":        "string",
			"description": "Directory containing input .mp3 Tracks (mutually exclusive with tracks).",
		},
		"tracks": map[string]any{
			"type":        "array",
			"description": tracksDesc,
			"minItems":    1,
			"items":       trackItem,
		},
		"bg": map[string]any{
			"type":        "string",
			"description": "Optional Background Visual path (.jpg, .jpeg, .png, .webp, .mp4, .mov, .gif). Omit to use Path D Auto Visualizer.",
		},
		"crossfade": map[string]any{
			"type":        "number",
			"description": "Crossfade duration in seconds between Tracks (default 0).",
			"default":     0,
			"minimum":     0,
		},
		"normalize": map[string]any{
			"type":        "boolean",
			"description": "Normalize each Track to -14 LUFS before merging.",
			"default":     false,
		},
		"overlayTitles": map[string]any{
			"type":        "boolean",
			"description": "Burn Display Titles via .ass Title Overlays (switches video Background Visuals from Path A to Path B).",
			"default":     false,
		},
		"titleDuration": map[string]any{
			"type":        "integer",
			"description": "Seconds to display each Title Overlay (0 = full Track).",
			"default":     0,
			"minimum":     0,
		},
		"fontName": map[string]any{
			"type":        "string",
			"description": "Font family name for .ass Title Overlays (default Arial).",
			"default":     "Arial",
		},
		"shuffle": map[string]any{
			"type":        "boolean",
			"description": "Randomize discovered audioDir Track order.",
			"default":     false,
		},
		"visualizer": map[string]any{
			"type":        "string",
			"description": "Path D Auto Visualizer preset ID when bg is omitted (default bars).",
		},
		"visualizerTheme": map[string]any{
			"type":        "string",
			"description": "Path D Color Theme ID (default studio-mint).",
		},
		"visualizerPrimary": map[string]any{
			"type":        "string",
			"description": "Optional custom Path D primary hex color (e.g. #3EE6B5) overriding visualizerTheme.",
		},
		"visualizerSecondary": map[string]any{
			"type":        "string",
			"description": "Optional custom Path D secondary hex color (e.g. #E8BE5A) overriding visualizerTheme.",
		},
		"visualizerBg": map[string]any{
			"type":        "string",
			"description": "Optional custom Path D background hex color (e.g. #0B0C0D) overriding visualizerTheme.",
		},
		"visualizerResolution": map[string]any{
			"type":        "string",
			"description": "Path D output resolution (1080p, 1440p, 4k; default 1080p).",
		},
		"visualizerPosition": map[string]any{
			"type":        "string",
			"description": "Path D visualizer placement (center, bottom, top, bottom-left, bottom-right; default center).",
		},
		"visualizerSize": map[string]any{
			"type":        "string",
			"description": "Path D visualizer size preset (full, large, medium, small, compact-bar) or custom WxH / W%xH% (e.g. 1200x260 or 50%x30%; default full).",
		},
		"visualizerGlow": map[string]any{
			"type":        "boolean",
			"description": "Apply subtle glow blur on Path D Auto Visualizer presets (default true).",
			"default":     true,
		},
		"visualizerBrightness": map[string]any{
			"type":        "integer",
			"description": "Global Path D visualizer brightness percentage in 10..100 (default 100).",
			"default":     100,
			"minimum":     render.MinVisualizerBrightness,
			"maximum":     render.MaxVisualizerBrightness,
		},
		"fadeToBlack": map[string]any{
			"type":        "string",
			"description": "Go duration string (e.g. \"15m\") to fade Path D video and titles to #000000 black (0 disables).",
		},
		"dimTitles": map[string]any{
			"type":        "boolean",
			"description": "Use low-luminance translucent warm-gray ASS styling for Title Overlays.",
			"default":     false,
		},
		"animateLoops": map[string]any{
			"type":        "boolean",
			"description": "Convert static Background Visual and Track Visual images into cached 30 fps Seamless Loops before rendering.",
			"default":     false,
		},
		"beatReactive": map[string]any{
			"type":        "boolean",
			"description": "Detect Track BPM and apply subtle beat-synced motion and musical-bar loop snapping (activates segmented 30 fps rendering).",
			"default":     false,
		},
		"motionSubtlety": map[string]any{
			"type":        "integer",
			"description": "Subtlety percentage (0..100) for local loop animation and beat-reactive motion (0 inherits default).",
			"default":     0,
			"minimum":     0,
			"maximum":     100,
		},
	}
	addTrackMediaSchemaProperties(props)
	return props
}

func validateMixArgs(in mixArgs) error {
	audioDir := strings.TrimSpace(in.AudioDir)
	hasAudioDir := audioDir != ""
	hasTracks := len(in.Tracks) > 0
	if hasAudioDir && (hasTracks || in.Tracks != nil) {
		return InvalidParamsError("audioDir and tracks are mutually exclusive; provide only one")
	}
	if !hasAudioDir && !hasTracks {
		if in.Tracks != nil {
			return InvalidParamsError("tracks must contain at least one Track")
		}
		return InvalidParamsError("either audioDir or tracks is required")
	}
	if math.IsNaN(in.Crossfade) || math.IsInf(in.Crossfade, 0) || in.Crossfade < 0 {
		return InvalidParamsError("crossfade must be a finite number >= 0")
	}
	if in.TitleDuration < 0 {
		return InvalidParamsError("titleDuration must be >= 0")
	}
	if in.MotionSubtlety < 0 || in.MotionSubtlety > 100 {
		return InvalidParamsError(fmt.Sprintf("motionSubtlety must be between 0 and 100 (got %d)", in.MotionSubtlety))
	}
	return nil
}

func buildMixPlanInput(
	in mixArgs,
	outDir, out, timestamps string,
	lookPath func(string) (string, error),
	skipBinaryCheck bool,
) (mixer.PlanInput, error) {
	resolvedOverrides, err := resolveTrackOverrides(in.TrackOverrides, in.VisualizerResolution)
	if err != nil {
		return mixer.PlanInput{}, err
	}
	return mixer.PlanInput{
		Config: mixer.Config{
			AudioDir:             strings.TrimSpace(in.AudioDir),
			BG:                   strings.TrimSpace(in.BG),
			OutDir:               strings.TrimSpace(outDir),
			Out:                  strings.TrimSpace(out),
			Timestamps:           strings.TrimSpace(timestamps),
			Crossfade:            in.Crossfade,
			Normalize:            in.Normalize,
			OverlayTitles:        in.OverlayTitles,
			TitleDuration:        in.TitleDuration,
			FontName:             in.FontName,
			Shuffle:              in.Shuffle,
			Visualizer:           strings.TrimSpace(in.Visualizer),
			VisualizerTheme:      in.VisualizerTheme,
			VisualizerPrimary:    in.VisualizerPrimary,
			VisualizerSecondary:  in.VisualizerSecondary,
			VisualizerBG:         in.VisualizerBG,
			VisualizerResolution: in.VisualizerResolution,
			VisualizerPosition:   in.VisualizerPosition,
			VisualizerSize:       in.VisualizerSize,
			DimTitles:            in.DimTitles,
			AnimateLoops:         in.AnimateLoops,
			BeatReactive:         in.BeatReactive,
			MotionSubtlety:       in.MotionSubtlety,
			TrackMedia:           in.TrackMedia,
			TrackMediaLayout:     in.TrackMediaLayout,
			ArtCardPosition:      strings.TrimSpace(in.ArtCardPosition),
			ArtCardSize:          strings.TrimSpace(in.ArtCardSize),
			TrackTransition:      in.TrackTransition,
			TrackOverrides:       resolvedOverrides,
		},
		VisualizerGlow:        in.VisualizerGlow,
		DefaultVisualizerGlow: true,
		VisualizerBrightness:  in.VisualizerBrightness,
		FadeToBlackRaw:        in.FadeToBlack,
		Manifest:              in.Manifest,
		SkipBinaryCheck:       skipBinaryCheck,
		LookPath:              lookPath,
	}, nil
}

type resolveMixTracksOptions struct {
	RequirePath bool
	LookPath    func(string) (string, error)
	Executor    mixer.MediaExecutor
	HasFFprobe  bool
}

func resolveMixTracks(ctx context.Context, in mixArgs, opts resolveMixTracksOptions) ([]probe.Track, error) {
	audioDir := strings.TrimSpace(in.AudioDir)
	if audioDir != "" {
		info, statErr := os.Stat(audioDir)
		if statErr != nil {
			return nil, fmt.Errorf("cannot access audioDir %q: %w", audioDir, statErr)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("audioDir %q is not a directory", audioDir)
		}
		if opts.LookPath != nil && !opts.HasFFprobe {
			return nil, errors.New(`required binary "ffprobe" not found on PATH`)
		}
		return probe.ProbeTracks(ctx, audioDir, in.Shuffle, nil, render.CommandFunc(opts.Executor))
	}

	tracks := make([]probe.Track, len(in.Tracks))
	type pendingProbe struct {
		index           int
		hasCustomTitle  bool
		customTitle     string
		namedTrackInput probe.NamedTrackFile
	}
	var pending []pendingProbe

	for i, item := range in.Tracks {
		if math.IsNaN(item.DurationSec) || math.IsInf(item.DurationSec, 0) || item.DurationSec < 0 {
			return nil, InvalidParamsError(fmt.Sprintf("tracks[%d].durationSec must be a finite number >= 0", i))
		}
		fileName := strings.TrimSpace(item.FileName)
		trackPath := strings.TrimSpace(item.Path)
		displayTitle := strings.TrimSpace(item.DisplayTitle)

		if opts.RequirePath {
			if trackPath == "" {
				return nil, InvalidParamsError(fmt.Sprintf("tracks[%d].path is required", i))
			}
			if err := probe.ValidateTrackFile(trackPath); err != nil {
				return nil, fmt.Errorf("tracks[%d]: %w", i, err)
			}
		}

		if item.DurationSec == 0 {
			if trackPath == "" {
				return nil, InvalidParamsError(fmt.Sprintf("tracks[%d] must provide durationSec > 0 or a non-empty path", i))
			}
			if !opts.RequirePath {
				if err := probe.ValidateTrackFile(trackPath); err != nil {
					return nil, fmt.Errorf("tracks[%d]: %w", i, err)
				}
			}
			if fileName == "" {
				fileName = filepath.Base(trackPath)
			}
			pending = append(pending, pendingProbe{
				index:          i,
				hasCustomTitle: displayTitle != "",
				customTitle:    displayTitle,
				namedTrackInput: probe.NamedTrackFile{
					Path:     trackPath,
					FileName: fileName,
				},
			})
			continue
		}

		if fileName == "" && trackPath != "" {
			fileName = filepath.Base(trackPath)
		}
		if displayTitle == "" {
			if fileName == "" {
				return nil, InvalidParamsError(fmt.Sprintf("tracks[%d]: fileName, path, or displayTitle is required", i))
			}
			displayTitle = probe.ResolveDisplayTitle("", fileName)
		}
		tracks[i] = probe.Track{
			Path:         trackPath,
			FileName:     fileName,
			Duration:     item.DurationSec,
			DisplayTitle: displayTitle,
		}
	}

	if len(pending) > 0 {
		if opts.LookPath != nil && !opts.HasFFprobe {
			return nil, errors.New(`required binary "ffprobe" not found on PATH`)
		}
		if opts.Executor == nil {
			return nil, errors.New("ffprobe media executor is required when explicit tracks omit durationSec")
		}
		namedFiles := make([]probe.NamedTrackFile, len(pending))
		for i, p := range pending {
			namedFiles[i] = p.namedTrackInput
		}
		probed, err := probe.ProbeNamedTrackFiles(ctx, namedFiles, render.CommandFunc(opts.Executor))
		if err != nil {
			return nil, err
		}
		for i, p := range pending {
			tr := probed[i]
			if p.hasCustomTitle {
				tr.DisplayTitle = p.customTitle
			}
			tracks[p.index] = tr
		}
	}

	return tracks, nil
}
