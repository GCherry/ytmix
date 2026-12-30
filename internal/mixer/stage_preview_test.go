package mixer

import (
	"testing"

	"github.com/GCherry/ytmix/internal/render"
)

func TestBuildStagePreview(t *testing.T) {
	t.Run("4k 5%x5% visualizer bottom-right and bottom-left art card", func(t *testing.T) {
		cfg := Config{
			Visualizer:           "bars",
			VisualizerResolution: "4k",
			VisualizerPosition:   "bottom-right",
			VisualizerSize:       "5%x5%",
			ArtCardPosition:      "bottom-left",
			ArtCardSize:          "auto",
			TrackOverrides: []TrackMediaOverride{
				{
					TrackIndex: 0,
					Visualizer: &render.VisualizerConfig{
						Preset:   "waves",
						Position: "top",
						Size:     "compact-bar",
					},
				},
				{
					TrackIndex:      1,
					LayerMode:       render.LayerArtCard,
					ArtCardPosition: "121,81",
					ArtCardSize:     "601x401",
				},
				{
					TrackIndex: 99,
					LayerMode:  render.LayerArtCard,
				},
			},
		}
		preview := BuildStagePreview(cfg, "visualizer", 2)
		if preview.RenderingPath != render.PathD || preview.CanvasWidth != 3840 || preview.CanvasHeight != 2160 {
			t.Fatalf("unexpected Stage header: %+v", preview)
		}
		if !preview.Visualizer.Valid || !preview.Visualizer.IsSub || !preview.Visualizer.TopTitleOverlay {
			t.Fatalf("unexpected visualizer flags: %+v", preview.Visualizer)
		}
		if preview.Visualizer.Rect.Width != 192 || preview.Visualizer.Rect.Height != 108 || preview.Visualizer.Rect.X%2 != 0 || preview.Visualizer.Rect.Y%2 != 0 {
			t.Fatalf("expected 4K 5%%x5%% even rect (192x108), got %+v", preview.Visualizer.Rect)
		}
		if !preview.ArtCard.Valid || !preview.ArtCard.TopTitleOverlay || preview.ArtCard.OuterWidth != preview.ArtCard.Rect.Width+4 {
			t.Fatalf("unexpected ArtCard preview: %+v", preview.ArtCard)
		}
		if len(preview.Tracks) != 2 {
			t.Fatalf("expected 2 in-range track previews (index 99 filtered), got %+v", preview.Tracks)
		}
		if preview.Tracks[0].Visualizer == nil || preview.Tracks[0].Visualizer.TopTitleOverlay {
			t.Fatalf("expected top visualizer track preview without topTitleOverlay: %+v", preview.Tracks[0])
		}
		if preview.Tracks[1].ArtCard == nil || preview.Tracks[1].ArtCard.Rect.X != 120 || preview.Tracks[1].ArtCard.Rect.Y != 80 ||
			preview.Tracks[1].ArtCard.Rect.Width != 600 || preview.Tracks[1].ArtCard.Rect.Height != 400 {
			t.Fatalf("expected even-aligned custom ArtCard track preview, got %+v", preview.Tracks[1].ArtCard)
		}
	})

	t.Run("1080p 5%x5% reports invalid and falls back safely", func(t *testing.T) {
		preview := BuildStagePreview(Config{
			BG:                   "cover.png",
			OverlayTitles:        false,
			VisualizerResolution: "1080p",
			VisualizerPosition:   "center",
			VisualizerSize:       "5%x5%",
		}, "upload", 0)
		if preview.RenderingPath != render.PathC {
			t.Fatalf("expected Path C, got %q", preview.RenderingPath)
		}
		if preview.Visualizer.Valid || preview.Visualizer.Error == "" {
			t.Fatalf("expected invalid 5%%x5%% at 1080p, got %+v", preview.Visualizer)
		}
		if preview.Visualizer.Rect != (render.VisualizerRect{X: 0, Y: 0, Width: 1920, Height: 1080}) {
			t.Fatalf("expected safe full-canvas fallback, got %+v", preview.Visualizer.Rect)
		}
	})
}
