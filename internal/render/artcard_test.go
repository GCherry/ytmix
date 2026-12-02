package render

import (
	"strings"
	"testing"
)

func TestParseArtCardPositionAndValidation(t *testing.T) {
	if len(ListArtCardPositions()) != 7 {
		t.Fatalf("expected 7 art card positions, got %d", len(ListArtCardPositions()))
	}
	if len(ListArtCardSizes()) != 4 {
		t.Fatalf("expected 4 art card sizes, got %d", len(ListArtCardSizes()))
	}

	cases := []struct {
		name       string
		pos        string
		maxW, maxH int
		wantX      int
		wantY      int
		wantCustom bool
		wantNorm   string
		wantErr    bool
	}{
		{"empty defaults to center", "", 1920, 1080, 0, 0, false, "center", false},
		{"center preset", "center", 1920, 1080, 0, 0, false, "center", false},
		{"left-half preset", "LEFT-HALF", 1920, 1080, 0, 0, false, "left-half", false},
		{"right-half preset", "right-half", 1920, 1080, 0, 0, false, "right-half", false},
		{"top-left preset", "top-left", 1920, 1080, 0, 0, false, "top-left", false},
		{"top-right preset", "top-right", 1920, 1080, 0, 0, false, "top-right", false},
		{"bottom-left preset", "bottom-left", 1920, 1080, 0, 0, false, "bottom-left", false},
		{"bottom-right preset", "bottom-right", 1920, 1080, 0, 0, false, "bottom-right", false},
		{"custom pixel coords", "120,80", 1920, 1080, 120, 80, true, "120,80", false},
		{"custom odd pixel coords even-aligned", "121,81", 1920, 1080, 120, 80, true, "120,80", false},
		{"custom zero origin", "0,0", 1920, 1080, 0, 0, true, "0,0", false},
		{"custom percent coords", "10%,15%", 1920, 1080, 192, 162, true, "10%,15%", false},
		{"custom mixed percent and px", "10%,80", 1920, 1080, 192, 80, true, "10%,80", false},
		{"negative coords rejected", "-10,20", 1920, 1080, 0, 0, false, "", true},
		{"out of bounds px rejected", "2000,100", 1920, 1080, 0, 0, false, "", true},
		{"out of bounds percent rejected", "105%,10%", 1920, 1080, 0, 0, false, "", true},
		{"unknown preset rejected", "middle-top", 1920, 1080, 0, 0, false, "", true},
		{"malformed coords rejected", "100,abc", 1920, 1080, 0, 0, false, "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y, isCustom, norm, err := ParseArtCardPosition(tc.pos, tc.maxW, tc.maxH)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got (%d,%d,%s)", tc.pos, x, y, norm)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if x != tc.wantX || y != tc.wantY || isCustom != tc.wantCustom || norm != tc.wantNorm {
				t.Fatalf("got (%d,%d,%v,%q), want (%d,%d,%v,%q)", x, y, isCustom, norm, tc.wantX, tc.wantY, tc.wantCustom, tc.wantNorm)
			}
		})
	}
}

func TestParseArtCardSizeAndValidation(t *testing.T) {
	cases := []struct {
		name       string
		size       string
		pos        string
		maxW, maxH int
		wantW      int
		wantH      int
		wantCustom bool
		wantNorm   string
		wantErr    bool
	}{
		{"empty center defaults to 64% square", "", "center", 1920, 1080, 690, 690, false, "auto", false},
		{"auto left-half uses 64% square", "auto", "left-half", 1920, 1080, 690, 690, false, "auto", false},
		{"auto bottom-left uses 30% square", "auto", "bottom-left", 1920, 1080, 324, 324, false, "auto", false},
		{"large preset 1080p", "large", "top-left", 1920, 1080, 690, 690, false, "large", false},
		{"medium preset 1080p", "medium", "center", 1920, 1080, 518, 518, false, "medium", false},
		{"small preset 1080p", "small", "center", 1920, 1080, 324, 324, false, "small", false},
		{"custom non-square px", "600x400", "center", 1920, 1080, 600, 400, true, "600x400", false},
		{"custom unicode times and odd rounding", "601×401", "center", 1920, 1080, 600, 400, true, "600x400", false},
		{"custom percent 35%x50%", "35%x50%", "center", 1920, 1080, 672, 540, true, "35%x50%", false},
		{"custom percent 4k", "30%x30%", "center", 3840, 2160, 1152, 648, true, "30%x30%", false},
		{"custom min boundary", "64x64", "center", 1920, 1080, 64, 64, true, "64x64", false},
		{"below min rejected", "62x64", "center", 1920, 1080, 0, 0, false, "", true},
		{"above max rejected", "2000x400", "center", 1920, 1080, 0, 0, false, "", true},
		{"percent zero rejected", "0%x30%", "center", 1920, 1080, 0, 0, false, "", true},
		{"percent over 100 rejected", "30%x110%", "center", 1920, 1080, 0, 0, false, "", true},
		{"unknown preset rejected", "giant", "center", 1920, 1080, 0, 0, false, "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, isCustom, norm, err := ParseArtCardSize(tc.size, tc.pos, tc.maxW, tc.maxH)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got (%d,%d,%s)", tc.size, w, h, norm)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if w != tc.wantW || h != tc.wantH || isCustom != tc.wantCustom || norm != tc.wantNorm {
				t.Fatalf("got (%d,%d,%v,%q), want (%d,%d,%v,%q)", w, h, isCustom, norm, tc.wantW, tc.wantH, tc.wantCustom, tc.wantNorm)
			}
		})
	}
}

func TestArtCardUsesTopTitleOverlay(t *testing.T) {
	cases := []struct {
		pos  string
		want bool
	}{
		{"", false},
		{"center", false},
		{"left-half", false},
		{"right-half", false},
		{"top-left", false},
		{"top-right", false},
		{"bottom-left", true},
		{"BOTTOM-LEFT", true},
		{"bottom-right", false},
		{"96,700", false},
		{"5%,65%", false},
	}
	for _, tc := range cases {
		if got := ArtCardUsesTopTitleOverlay(tc.pos); got != tc.want {
			t.Errorf("ArtCardUsesTopTitleOverlay(%q) = %v, want %v", tc.pos, got, tc.want)
		}
	}
}

func TestResolveArtCardRect(t *testing.T) {
	cases := []struct {
		name string
		w, h int
		pos  string
		size string
		want ArtCardRect
	}{
		// 1080p default center: card=690, outer=694, x=(1920-694)/2=613->612, y=(1080-694)/2=193->192
		{"default center 1080p", 1920, 1080, "", "", ArtCardRect{X: 612, Y: 192, Width: 690, Height: 690}},
		{"left-half auto 1080p", 1920, 1080, "left-half", "auto", ArtCardRect{X: 132, Y: 192, Width: 690, Height: 690}},
		{"right-half auto 1080p", 1920, 1080, "right-half", "auto", ArtCardRect{X: 1092, Y: 192, Width: 690, Height: 690}},
		// Corner PiP auto = 30% of 1080 = 324, outer=328, marginX=96, marginY=54
		{"top-left auto 1080p", 1920, 1080, "top-left", "auto", ArtCardRect{X: 96, Y: 54, Width: 324, Height: 324}},
		{"top-right auto 1080p", 1920, 1080, "top-right", "auto", ArtCardRect{X: 1496, Y: 54, Width: 324, Height: 324}},
		{"bottom-left auto 1080p", 1920, 1080, "bottom-left", "auto", ArtCardRect{X: 96, Y: 698, Width: 324, Height: 324}},
		{"bottom-right auto 1080p", 1920, 1080, "bottom-right", "auto", ArtCardRect{X: 1496, Y: 698, Width: 324, Height: 324}},
		{"custom px non-square and coords", 1920, 1080, "120,80", "600x400", ArtCardRect{X: 120, Y: 80, Width: 600, Height: 400}},
		{"custom percent size and coords", 1920, 1080, "10%,15%", "35%x50%", ArtCardRect{X: 192, Y: 162, Width: 672, Height: 540}},
		{"custom coords clamp inside canvas with border", 1920, 1080, "1800,900", "400x400", ArtCardRect{X: 1516, Y: 676, Width: 400, Height: 400}},
		{"full canvas size clamps inner by 4px border", 1920, 1080, "0,0", "1920x1080", ArtCardRect{X: 0, Y: 0, Width: 1916, Height: 1076}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveArtCardRect(tc.w, tc.h, tc.pos, tc.size)
			if got != tc.want {
				t.Fatalf("ResolveArtCardRect(%d,%d,%q,%q) = %+v, want %+v", tc.w, tc.h, tc.pos, tc.size, got, tc.want)
			}
			if got.X%2 != 0 || got.Y%2 != 0 || got.Width%2 != 0 || got.Height%2 != 0 {
				t.Fatalf("expected even alignment, got %+v", got)
			}
			if got.X+got.Width+ArtCardBorderPx*2 > tc.w || got.Y+got.Height+ArtCardBorderPx*2 > tc.h {
				t.Fatalf("bordered card overflows canvas %dx%d: %+v", tc.w, tc.h, got)
			}
		})
	}
}

func TestArtCardSegmentAndPipeFiltersUseResolvedRect(t *testing.T) {
	seg := TrackSegmentSpec{
		Index:           0,
		StartSec:        0,
		SlotDuration:    10,
		MediaPath:       "cover.png",
		MediaKind:       BackgroundKindImage,
		LayerMode:       LayerArtCard,
		ArtCardPosition: "120,80",
		ArtCardSize:     "600x400",
	}
	layer0 := Layer0Spec{
		Mode: Layer0Visualizer,
		Visualizer: VisualizerConfig{
			Preset:     "bars",
			Resolution: Resolution1080p,
		},
	}

	segArgs, err := BuildSegmentArgs(seg, layer0, "merged.m4a", "seg0.mp4", TransitionCut, 30, 1920, 1080, 10, []string{"-c:v", "libx264"})
	if err != nil {
		t.Fatalf("BuildSegmentArgs error: %v", err)
	}
	segJoined := strings.Join(segArgs, " ")
	if !strings.Contains(segJoined, "scale=600:400:force_original_aspect_ratio=increase:flags=lanczos,crop=600:400") {
		t.Fatalf("expected non-square Art Card scale/crop in segment args, got: %s", segJoined)
	}
	if !strings.Contains(segJoined, "overlay=120:80:shortest=1:format=gbrp") {
		t.Fatalf("expected explicit overlay=120:80 in segment args, got: %s", segJoined)
	}

	pipeArgs, err := BuildSegmentRawVideoArgs(seg, layer0, "seg0.mp4", TransitionCut, 30, 1920, 1080, 10, []string{"-c:v", "libx264"})
	if err != nil {
		t.Fatalf("BuildSegmentRawVideoArgs error: %v", err)
	}
	pipeJoined := strings.Join(pipeArgs, " ")
	if !strings.Contains(pipeJoined, "scale=600:400:force_original_aspect_ratio=increase:flags=lanczos,crop=600:400") {
		t.Fatalf("expected non-square Art Card scale/crop in pipe args, got: %s", pipeJoined)
	}
	if !strings.Contains(pipeJoined, "overlay=120:80:shortest=1:format=gbrp") {
		t.Fatalf("expected explicit overlay=120:80 in pipe args, got: %s", pipeJoined)
	}
}
