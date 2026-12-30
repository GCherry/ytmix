package mixer

import (
	"strings"

	"github.com/GCherry/ytmix/internal/render"
)

// StageVisualizerPreview carries canonical Go-resolved Auto Visualizer geometry for the Studio Stage preview.
type StageVisualizerPreview struct {
	CanvasWidth     int                   `json:"canvasWidth"`
	CanvasHeight    int                   `json:"canvasHeight"`
	Position        string                `json:"position"`
	Size            string                `json:"size"`
	NormalizedSize  string                `json:"normalizedSize"`
	Rect            render.VisualizerRect `json:"rect"`
	IsSub           bool                  `json:"isSub"`
	TopTitleOverlay bool                  `json:"topTitleOverlay"`
	Valid           bool                  `json:"valid"`
	Error           string                `json:"error,omitempty"`
}

// StageArtCardPreview carries canonical Go-resolved Art Card geometry (including border outer size)
// for the Studio Stage preview.
type StageArtCardPreview struct {
	CanvasWidth        int                `json:"canvasWidth"`
	CanvasHeight       int                `json:"canvasHeight"`
	Position           string             `json:"position"`
	Size               string             `json:"size"`
	NormalizedPosition string             `json:"normalizedPosition"`
	NormalizedSize     string             `json:"normalizedSize"`
	Rect               render.ArtCardRect `json:"rect"`
	OuterWidth         int                `json:"outerWidth"`
	OuterHeight        int                `json:"outerHeight"`
	TopTitleOverlay    bool               `json:"topTitleOverlay"`
	Valid              bool               `json:"valid"`
	Error              string             `json:"error,omitempty"`
}

// StageTrackPreview carries per-Track resolved Stage geometry overrides indexed by Track position.
type StageTrackPreview struct {
	TrackIndex int                     `json:"trackIndex"`
	Visualizer *StageVisualizerPreview `json:"visualizer,omitempty"`
	ArtCard    *StageArtCardPreview    `json:"artCard,omitempty"`
}

// StagePreview is the Go source-of-truth Stage geometry payload returned alongside Mix estimates.
type StagePreview struct {
	RenderingPath render.Path            `json:"renderingPath,omitempty"`
	CanvasWidth   int                    `json:"canvasWidth"`
	CanvasHeight  int                    `json:"canvasHeight"`
	Visualizer    StageVisualizerPreview `json:"visualizer"`
	ArtCard       StageArtCardPreview    `json:"artCard"`
	Tracks        []StageTrackPreview    `json:"tracks,omitempty"`
}

func buildStageVisualizerPreview(canvasW, canvasH int, pos, size string) StageVisualizerPreview {
	posKey := strings.ToLower(strings.TrimSpace(pos))
	if posKey == "" {
		posKey = render.DefaultVisualizerPosition
	}
	sizeKey := strings.TrimSpace(size)
	if sizeKey == "" {
		sizeKey = render.DefaultVisualizerSize
	}

	out := StageVisualizerPreview{
		CanvasWidth:    canvasW,
		CanvasHeight:   canvasH,
		Position:       posKey,
		Size:           sizeKey,
		NormalizedSize: render.DefaultVisualizerSize,
		Valid:          true,
	}

	if _, ok := render.LookupVisualizerPosition(posKey); !ok {
		out.Valid = false
		out.Error = "unknown visualizer position"
		posKey = render.DefaultVisualizerPosition
	}
	if _, _, _, normSize, err := render.ParseVisualizerSize(sizeKey, canvasW, canvasH); err != nil {
		out.Valid = false
		if out.Error == "" {
			out.Error = err.Error()
		}
		sizeKey = render.DefaultVisualizerSize
	} else {
		out.NormalizedSize = normSize
		sizeKey = normSize
	}

	rect := render.ResolveVisualizerRect(canvasW, canvasH, posKey, sizeKey)
	out.Rect = rect
	out.IsSub = rect.X != 0 || rect.Y != 0 || rect.Width != canvasW || rect.Height != canvasH
	out.TopTitleOverlay = render.VisualizerUsesTopTitleOverlay(posKey, sizeKey)
	return out
}

func buildStageArtCardPreview(canvasW, canvasH int, pos, size string) StageArtCardPreview {
	posKey := strings.TrimSpace(pos)
	if posKey == "" {
		posKey = render.DefaultArtCardPosition
	}
	sizeKey := strings.TrimSpace(size)
	if sizeKey == "" {
		sizeKey = render.DefaultArtCardSize
	}

	out := StageArtCardPreview{
		CanvasWidth:        canvasW,
		CanvasHeight:       canvasH,
		Position:           posKey,
		Size:               sizeKey,
		NormalizedPosition: render.DefaultArtCardPosition,
		NormalizedSize:     render.DefaultArtCardSize,
		Valid:              true,
	}

	effPos := render.DefaultArtCardPosition
	if _, _, _, normPos, err := render.ParseArtCardPosition(posKey, canvasW, canvasH); err != nil {
		out.Valid = false
		out.Error = err.Error()
	} else {
		out.NormalizedPosition = normPos
		effPos = normPos
	}

	effSize := render.DefaultArtCardSize
	if _, _, _, normSize, err := render.ParseArtCardSize(sizeKey, effPos, canvasW, canvasH); err != nil {
		out.Valid = false
		if out.Error == "" {
			out.Error = err.Error()
		}
	} else {
		out.NormalizedSize = normSize
		effSize = normSize
	}

	rect := render.ResolveArtCardRect(canvasW, canvasH, effPos, effSize)
	out.Rect = rect
	out.OuterWidth = rect.Width + render.ArtCardBorderPx*2
	out.OuterHeight = rect.Height + render.ArtCardBorderPx*2
	out.TopTitleOverlay = render.ArtCardUsesTopTitleOverlay(effPos)
	return out
}

// BuildStagePreview computes canonical Stage preview rects, overlay relocation, and Rendering Path
// from cfg using internal/render's unified box-layout rules.
func BuildStagePreview(cfg Config, bgMode string, trackCount int) StagePreview {
	canvasW, canvasH := 1920, 1080
	if resSpec, ok := render.LookupResolution(cfg.VisualizerResolution); ok {
		canvasW, canvasH = resSpec.Width, resSpec.Height
	}

	mode := strings.ToLower(strings.TrimSpace(bgMode))
	var pathKind render.Path
	switch mode {
	case "black", "visualizer":
		pathKind = render.PathD
	default:
		if strings.TrimSpace(cfg.BG) != "" {
			if p, err := render.SelectPath(cfg.BG, cfg.OverlayTitles); err == nil {
				pathKind = p
			}
		} else if strings.TrimSpace(cfg.Visualizer) != "" {
			pathKind = render.PathD
		}
	}

	out := StagePreview{
		RenderingPath: pathKind,
		CanvasWidth:   canvasW,
		CanvasHeight:  canvasH,
		Visualizer:    buildStageVisualizerPreview(canvasW, canvasH, cfg.VisualizerPosition, cfg.VisualizerSize),
		ArtCard:       buildStageArtCardPreview(canvasW, canvasH, cfg.ArtCardPosition, cfg.ArtCardSize),
	}

	if len(cfg.TrackOverrides) > 0 {
		tracks := make([]StageTrackPreview, 0, len(cfg.TrackOverrides))
		for _, ov := range cfg.TrackOverrides {
			if trackCount > 0 && (ov.TrackIndex < 0 || ov.TrackIndex >= trackCount) {
				continue
			}
			tp := StageTrackPreview{TrackIndex: ov.TrackIndex}
			if ov.Visualizer != nil {
				vp := buildStageVisualizerPreview(canvasW, canvasH, ov.Visualizer.Position, ov.Visualizer.Size)
				tp.Visualizer = &vp
			}
			if strings.TrimSpace(ov.ArtCardPosition) != "" || strings.TrimSpace(ov.ArtCardSize) != "" || ov.LayerMode == render.LayerArtCard {
				pos := strings.TrimSpace(ov.ArtCardPosition)
				if pos == "" {
					pos = cfg.ArtCardPosition
				}
				size := strings.TrimSpace(ov.ArtCardSize)
				if size == "" {
					size = cfg.ArtCardSize
				}
				ap := buildStageArtCardPreview(canvasW, canvasH, pos, size)
				tp.ArtCard = &ap
			}
			if tp.Visualizer != nil || tp.ArtCard != nil {
				tracks = append(tracks, tp)
			}
		}
		if len(tracks) > 0 {
			out.Tracks = tracks
		}
	}

	return out
}
