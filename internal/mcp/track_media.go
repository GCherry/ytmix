package mcp

import (
	"fmt"
	"strings"

	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/render"
)

type trackOverrideInput struct {
	TrackIndex      *int                           `json:"trackIndex,omitempty"`
	TrackFile       string                         `json:"trackFile,omitempty"`
	MediaPath       string                         `json:"mediaPath,omitempty"`
	LayerMode       string                         `json:"layerMode,omitempty"`
	ArtCardPosition string                         `json:"artCardPosition,omitempty"`
	ArtCardSize     string                         `json:"artCardSize,omitempty"`
	ExplicitEmpty   bool                           `json:"explicitEmpty,omitempty"`
	Visualizer      *mixer.TrackVisualizerOverride `json:"visualizer,omitempty"`
	OverlayTitles   *bool                          `json:"overlayTitles,omitempty"`
	DimTitles       *bool                          `json:"dimTitles,omitempty"`
	FontName        string                         `json:"fontName,omitempty"`
	TitleDuration   *int                           `json:"titleDuration,omitempty"`
	Transition      string                         `json:"transition,omitempty"`
	BeatReactive    *bool                          `json:"beatReactive,omitempty"`
	TrackBPM        float64                        `json:"trackBpm,omitempty"`
	MotionSubtlety  int                            `json:"motionSubtlety,omitempty"`
}

func addTrackMediaSchemaProperties(props map[string]any) {
	props["trackMedia"] = map[string]any{
		"type":        "string",
		"description": "Per-Track visual discovery mode: \"off\" (default, standard Paths A-D), \"auto\" (discover sidecar images/videos and embedded ID3 cover art), or a local .json track-media manifest path. Mutually exclusive with manifest.",
		"default":     string(mixer.TrackMediaOff),
	}
	props["manifest"] = map[string]any{
		"type":        "string",
		"description": "Optional local .json track-media manifest file path (shorthand for passing a .json manifest via trackMedia). Mutually exclusive with trackMedia.",
	}
	props["trackMediaLayout"] = map[string]any{
		"type":        "string",
		"description": "Default Layer 1 framing layout for per-Track visuals: \"auto\" (Art Card for ID3/near-square, Fullscreen for widescreen), \"fullscreen\", or \"card\" (default auto).",
		"enum": []string{
			string(mixer.TrackMediaLayoutAuto),
			string(mixer.TrackMediaLayoutFullscreen),
			string(mixer.TrackMediaLayoutCard),
		},
		"default": string(mixer.TrackMediaLayoutAuto),
	}
	props["artCardPosition"] = map[string]any{
		"type":        "string",
		"description": "Mix-wide default Art Card position preset (center, left-half, right-half, top-left, top-right, bottom-left, bottom-right) or custom X,Y in pixels or percentages (e.g. 120,80 or 10%,15%; default center).",
		"default":     render.DefaultArtCardPosition,
	}
	props["artCardSize"] = map[string]any{
		"type":        "string",
		"description": "Mix-wide default Art Card size preset (auto, large, medium, small) or custom WxH / W%xH% (e.g. 600x400 or 35%x50%; default auto).",
		"default":     render.DefaultArtCardSize,
	}
	props["trackTransition"] = map[string]any{
		"type":        "string",
		"description": "Visual transition between consecutive Track segments when per-Track media is active: \"cut\" (default) or \"dip\" (0.5s black dip).",
		"enum": []string{
			string(render.TransitionCut),
			string(render.TransitionDip),
		},
		"default": string(render.TransitionCut),
	}
	props["trackOverrides"] = map[string]any{
		"type":        "array",
		"description": "Optional per-Track Layer 1 visual and overlay overrides applied on top of trackMedia/manifest discovery. Each entry targets a Track by 0-based trackIndex or trackFile.",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trackIndex": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"description": "0-based index of the target Track (alternative to trackFile).",
				},
				"trackFile": map[string]any{
					"type":        "string",
					"description": "Filename or path of the target Track (alternative to trackIndex).",
				},
				"mediaPath": map[string]any{
					"type":        "string",
					"description": "Optional local image, video, or GIF path attached to this Track.",
				},
				"layerMode": map[string]any{
					"type":        "string",
					"description": "Layer 1 composition mode: \"fullscreen\", \"card\" (Art Card over Layer 0), or \"backdrop\" (L0 Only).",
					"enum": []string{
						string(render.LayerFullscreen),
						string(render.LayerArtCard),
						string(render.LayerBackdrop),
					},
				},
				"artCardPosition": map[string]any{
					"type":        "string",
					"description": "Optional per-Track Art Card position preset or custom X,Y (pixels or percentages).",
				},
				"artCardSize": map[string]any{
					"type":        "string",
					"description": "Optional per-Track Art Card size preset or custom WxH / W%xH%.",
				},
				"explicitEmpty": map[string]any{
					"type":        "boolean",
					"description": "When true, forces this Track to L0 Only (backdrop) and suppresses auto-discovered sidecar/ID3 media.",
					"default":     false,
				},
				"visualizer": map[string]any{
					"type":        "object",
					"description": "Optional per-Track Auto Visualizer override replacing Layer 0 for this Track segment.",
					"properties": map[string]any{
						"preset": map[string]any{
							"type":        "string",
							"description": "Auto Visualizer preset ID (e.g. bars, waves, radial, black).",
						},
						"theme": map[string]any{
							"type":        "string",
							"description": "Color Theme preset ID or \"custom\" when supplying custom hex colors.",
						},
						"primaryColor": map[string]any{
							"type":        "string",
							"description": "Custom primary hex color (#RRGGBB).",
						},
						"secondaryColor": map[string]any{
							"type":        "string",
							"description": "Custom secondary hex color (#RRGGBB).",
						},
						"bgColor": map[string]any{
							"type":        "string",
							"description": "Custom background hex color (#RRGGBB).",
						},
						"position": map[string]any{
							"type":        "string",
							"description": "Visualizer anchor preset (center, bottom, top, bottom-left, bottom-right).",
						},
						"size": map[string]any{
							"type":        "string",
							"description": "Visualizer size preset (full, large, medium, small, compact-bar) or custom WxH / W%xH%.",
						},
						"glow": map[string]any{
							"type":        "boolean",
							"description": "Enable subtle glow (default true).",
						},
						"brightness": map[string]any{
							"type":        "integer",
							"minimum":     render.MinVisualizerBrightness,
							"maximum":     render.MaxVisualizerBrightness,
							"description": "Visualizer brightness percentage (10-100; default 100).",
						},
					},
					"additionalProperties": false,
				},
				"overlayTitles": map[string]any{
					"type":        "boolean",
					"description": "Optional per-Track Title Overlay visibility override.",
				},
				"dimTitles": map[string]any{
					"type":        "boolean",
					"description": "Optional per-Track dimmed Title Overlay override.",
				},
				"fontName": map[string]any{
					"type":        "string",
					"description": "Optional per-Track Title Overlay font family name.",
				},
				"titleDuration": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"description": "Optional per-Track Title Overlay display duration in seconds (0 = full Track).",
				},
				"transition": map[string]any{
					"type":        "string",
					"description": "Optional per-Track outgoing transition override: \"cut\" or \"dip\".",
					"enum": []string{
						string(render.TransitionCut),
						string(render.TransitionDip),
					},
				},
				"beatReactive": map[string]any{
					"type":        "boolean",
					"description": "Optional tri-state beat-reactive motion override (true forces on, false forces off, omit to inherit Mix default).",
				},
				"trackBpm": map[string]any{
					"type":        "number",
					"minimum":     0,
					"description": "Optional per-Track BPM override for beat-reactive motion (0 = auto-detect).",
				},
				"motionSubtlety": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"maximum":     100,
					"description": "Optional per-Track beat-reactive motion subtlety (1-100; 0 inherits Mix default).",
				},
			},
			"additionalProperties": false,
		},
	}
}

func resolveTrackOverrides(overrides []trackOverrideInput, defaultResolution string) ([]mixer.TrackMediaOverride, error) {
	if len(overrides) == 0 {
		return nil, nil
	}
	canvasW, canvasH := 1920, 1080
	if resSpec, ok := render.LookupResolution(defaultResolution); ok {
		canvasW, canvasH = resSpec.Width, resSpec.Height
	}
	resolved := make([]mixer.TrackMediaOverride, len(overrides))
	for i, ov := range overrides {
		trackFile := strings.TrimSpace(ov.TrackFile)
		if ov.TrackIndex == nil && trackFile == "" {
			return nil, InvalidParamsError(fmt.Sprintf("trackOverrides[%d] must specify trackIndex or trackFile", i))
		}
		if ov.TrackIndex != nil && *ov.TrackIndex < 0 {
			return nil, InvalidParamsError(fmt.Sprintf("trackOverrides[%d].trackIndex must be >= 0", i))
		}
		mediaPath := strings.TrimSpace(ov.MediaPath)
		var vizCfg *render.VisualizerConfig
		if ov.Visualizer != nil {
			var err error
			vizCfg, err = ov.Visualizer.ToVisualizerConfig(defaultResolution)
			if err != nil {
				return nil, InvalidParamsError(fmt.Sprintf("trackOverrides[%d].visualizer: %v", i, err))
			}
		}
		var mediaKind render.BackgroundKind
		if mediaPath != "" {
			kind, _, err := render.ClassifyBackground(mediaPath)
			if err != nil {
				return nil, InvalidParamsError(fmt.Sprintf("trackOverrides[%d].mediaPath: %v", i, err))
			}
			mediaKind = kind
		}
		var layerMode render.TrackLayerMode
		if strings.TrimSpace(ov.LayerMode) != "" {
			normMode, err := render.ValidateTrackLayerMode(render.TrackLayerMode(ov.LayerMode))
			if err != nil {
				return nil, InvalidParamsError(fmt.Sprintf("trackOverrides[%d].layerMode: %v", i, err))
			}
			layerMode = normMode
		}
		trackIdx := 0
		if ov.TrackIndex != nil {
			trackIdx = *ov.TrackIndex
		}
		explicitEmpty := ov.ExplicitEmpty || (mediaPath == "" && layerMode == render.LayerBackdrop && vizCfg == nil)
		candidate := mixer.TrackMediaOverride{
			TrackIndex:      trackIdx,
			TrackFile:       trackFile,
			MediaPath:       mediaPath,
			MediaKind:       mediaKind,
			LayerMode:       layerMode,
			ArtCardPosition: ov.ArtCardPosition,
			ArtCardSize:     ov.ArtCardSize,
			ExplicitEmpty:   explicitEmpty,
			Visualizer:      vizCfg,
			OverlayTitles:   ov.OverlayTitles,
			DimTitles:       ov.DimTitles,
			FontName:        ov.FontName,
			TitleDuration:   ov.TitleDuration,
			Transition:      render.TrackTransition(strings.TrimSpace(ov.Transition)),
			BeatReactive:    ov.BeatReactive,
			TrackBPM:        ov.TrackBPM,
			MotionSubtlety:  ov.MotionSubtlety,
		}
		validated, err := mixer.ValidateTrackMediaOverride(candidate, canvasW, canvasH, render.DefaultArtCardPosition)
		if err != nil {
			return nil, InvalidParamsError(fmt.Sprintf("trackOverrides[%d]: %v", i, err))
		}
		resolved[i] = validated
	}
	return resolved, nil
}
