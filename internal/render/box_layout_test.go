package render

import "testing"

func TestBoxLayoutHelpers(t *testing.T) {
	t.Run("evenPos preserves zero and aligns down", func(t *testing.T) {
		for _, tc := range []struct{ in, want int }{
			{0, 0},
			{1, 0},
			{2, 2},
			{613, 612},
			{1919, 1918},
		} {
			if got := evenPos(tc.in); got != tc.want {
				t.Errorf("evenPos(%d) = %d, want %d", tc.in, got, tc.want)
			}
		}
	})

	t.Run("parseCustomBoxSize handles px, unicode times, percentages, and error kinds", func(t *testing.T) {
		cases := []struct {
			name       string
			raw        string
			maxW, maxH int
			minW, minH int
			wantW      int
			wantH      int
			wantNorm   string
			wantErr    boxParseErrKind
		}{
			{"4k 5%x5% valid", "5%x5%", 3840, 2160, 160, 90, 192, 108, "5%x5%", boxErrNone},
			{"1080p 5%x5% below min", "5%x5%", 1920, 1080, 160, 90, 0, 0, "", boxErrOutOfBounds},
			{"unicode times odd px", "601×401", 1920, 1080, 64, 64, 600, 400, "600x400", boxErrNone},
			{"mixed pct and px", "50%x261", 1920, 1080, 160, 90, 960, 260, "50%x260", boxErrNone},
			{"not a pair", "600", 1920, 1080, 64, 64, 0, 0, "", boxErrNotPair},
			{"invalid token", "600xabc", 1920, 1080, 64, 64, 0, 0, "", boxErrInvalidToken},
			{"zero pct rejected", "0%x50%", 1920, 1080, 64, 64, 0, 0, "", boxErrInvalidToken},
			{"over 100 pct rejected", "105%x50%", 1920, 1080, 64, 64, 0, 0, "", boxErrInvalidToken},
			{"out of bounds px", "2000x300", 1920, 1080, 160, 90, 0, 0, "", boxErrOutOfBounds},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				w, h, norm, errKind := parseCustomBoxSize(tc.raw, tc.maxW, tc.maxH, tc.minW, tc.minH)
				if errKind != tc.wantErr || w != tc.wantW || h != tc.wantH || norm != tc.wantNorm {
					t.Fatalf("parseCustomBoxSize(%q) = (%d,%d,%q,%v), want (%d,%d,%q,%v)",
						tc.raw, w, h, norm, errKind, tc.wantW, tc.wantH, tc.wantNorm, tc.wantErr)
				}
			})
		}
	})

	t.Run("parseCustomBoxCoords handles zero, odd px, percent, and error kinds", func(t *testing.T) {
		cases := []struct {
			name       string
			raw        string
			maxW, maxH int
			wantX      int
			wantY      int
			wantNorm   string
			wantErr    boxParseErrKind
		}{
			{"zero origin", "0,0", 1920, 1080, 0, 0, "0,0", boxErrNone},
			{"odd pixels even aligned", "121,81", 1920, 1080, 120, 80, "120,80", boxErrNone},
			{"percent coords", "10%,15%", 1920, 1080, 192, 162, "10%,15%", boxErrNone},
			{"not a pair", "100", 1920, 1080, 0, 0, "", boxErrNotPair},
			{"invalid token", "100,xyz", 1920, 1080, 0, 0, "", boxErrInvalidToken},
			{"negative out of bounds", "-2,10", 1920, 1080, 0, 0, "", boxErrOutOfBounds},
			{"above canvas out of bounds", "1922,10", 1920, 1080, 0, 0, "", boxErrOutOfBounds},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				x, y, norm, errKind := parseCustomBoxCoords(tc.raw, tc.maxW, tc.maxH)
				if errKind != tc.wantErr || x != tc.wantX || y != tc.wantY || norm != tc.wantNorm {
					t.Fatalf("parseCustomBoxCoords(%q) = (%d,%d,%q,%v), want (%d,%d,%q,%v)",
						tc.raw, x, y, norm, errKind, tc.wantX, tc.wantY, tc.wantNorm, tc.wantErr)
				}
			})
		}
	})

	t.Run("placeBoxOnCanvas aligns and clamps all 9 anchors", func(t *testing.T) {
		anchors := []struct {
			anchor string
			wantX  int
			wantY  int
		}{
			{"center", 760, 440},
			{"top", 760, 54},
			{"bottom", 760, 826},
			{"left-half", 280, 440},
			{"right-half", 1240, 440},
			{"top-left", 96, 54},
			{"top-right", 1424, 54},
			{"bottom-left", 96, 826},
			{"bottom-right", 1424, 826},
		}
		for _, tc := range anchors {
			x, y := placeBoxOnCanvas(1920, 1080, 400, 200, tc.anchor, 0, 0, false)
			if x != tc.wantX || y != tc.wantY {
				t.Errorf("anchor %q: got (%d,%d), want (%d,%d)", tc.anchor, x, y, tc.wantX, tc.wantY)
			}
			if x%2 != 0 || y%2 != 0 {
				t.Errorf("anchor %q not even-aligned: (%d,%d)", tc.anchor, x, y)
			}
		}

		// Oversized box clamps cleanly to (0,0), and custom offset clamps inside canvas.
		if x, y := placeBoxOnCanvas(1920, 1080, 2000, 1200, "center", 0, 0, false); x != 0 || y != 0 {
			t.Errorf("oversized box got (%d,%d), want (0,0)", x, y)
		}
		if x, y := placeBoxOnCanvas(1920, 1080, 400, 200, "", 1800, 1000, true); x != 1520 || y != 880 {
			t.Errorf("custom clamp got (%d,%d), want (1520,880)", x, y)
		}
		if x, y := placeBoxOnCanvas(1920, 1080, 400, 200, "", 121, 81, true); x != 120 || y != 80 {
			t.Errorf("odd custom offset got (%d,%d), want (120,80)", x, y)
		}
	})
}

func TestVisualizer5PctAt4KAndEvenAlignment(t *testing.T) {
	w, h, isCustom, norm, err := ParseVisualizerSize("5%x5%", 3840, 2160)
	if err != nil {
		t.Fatalf("expected 5%%x5%% valid at 4K, got error: %v", err)
	}
	if !isCustom || w != 192 || h != 108 || norm != "5%x5%" {
		t.Fatalf("got (%d,%d,%v,%q), want (192,108,true,\"5%%x5%%\")", w, h, isCustom, norm)
	}
	rect := ResolveVisualizerRect(3840, 2160, "bottom-right", "5%x5%")
	if rect.Width != 192 || rect.Height != 108 || rect.X%2 != 0 || rect.Y%2 != 0 {
		t.Fatalf("unexpected 4K 5%%x5%% rect: %+v", rect)
	}
	// Odd-delta centering (e.g. 1920 - 502 = 1418 -> 709 -> 708).
	oddRect := ResolveVisualizerRect(1920, 1080, "center", "502x302")
	if oddRect.X != 708 || oddRect.Y != 388 {
		t.Fatalf("expected even-aligned center (708,388), got %+v", oddRect)
	}
}
