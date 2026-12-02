package render

import (
	"strings"
	"testing"
)

func TestBuildSubtitlesFilter(t *testing.T) {
	tests := []struct {
		name     string
		assPath  string
		fontsDir string
		want     string
	}{
		{
			name:     "empty fontsDir omits fontsdir option",
			assPath:  "/tmp/titles.ass",
			fontsDir: "",
			want:     "subtitles='/tmp/titles.ass'",
		},
		{
			name:     "whitespace fontsDir omits fontsdir option",
			assPath:  "/tmp/titles.ass",
			fontsDir: "   ",
			want:     "subtitles='/tmp/titles.ass'",
		},
		{
			name:     "posix fontsDir appends fontsdir",
			assPath:  "/tmp/ytmix-1/titles.ass",
			fontsDir: "/tmp/ytmix-1/fonts",
			want:     "subtitles='/tmp/ytmix-1/titles.ass':fontsdir='/tmp/ytmix-1/fonts'",
		},
		{
			name:     "windows paths escape drive colons and apostrophes",
			assPath:  `C:\tmp\O'Brien\titles.ass`,
			fontsDir: `C:\tmp\O'Brien\fonts`,
			want:     `subtitles='C\:/tmp/O\'Brien/titles.ass':fontsdir='C\:/tmp/O\'Brien/fonts'`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := BuildSubtitlesFilter(tc.assPath, tc.fontsDir); got != tc.want {
				t.Fatalf("BuildSubtitlesFilter(%q, %q) =\n  %s\nwant:\n  %s", tc.assPath, tc.fontsDir, got, tc.want)
			}
		})
	}
}

func TestFontsDirThreadedAcrossAllRenderingPaths(t *testing.T) {
	assPath := `C:\tmp\titles.ass`
	fontsDir := `C:\tmp\fonts`
	wantSub := `subtitles='C\:/tmp/titles.ass':fontsdir='C\:/tmp/fonts'`

	t.Run("Path B", func(t *testing.T) {
		args := BuildPathBArgsWithFonts("bg.mp4", "merged.m4a", assPath, fontsDir, "out.mp4", []string{"-c:v", "libx264"})
		if joined := strings.Join(args, " "); !strings.Contains(joined, wantSub) {
			t.Fatalf("Path B args missing %q:\n%s", wantSub, joined)
		}
	})

	t.Run("Path C", func(t *testing.T) {
		args := BuildPathCArgsWithFonts("bg.png", "merged.m4a", assPath, fontsDir, "out.mp4", true)
		if joined := strings.Join(args, " "); !strings.Contains(joined, wantSub) {
			t.Fatalf("Path C args missing %q:\n%s", wantSub, joined)
		}
	})

	t.Run("Path D black", func(t *testing.T) {
		cfg := DefaultVisualizerConfig()
		cfg.Preset = "black"
		cfg.FontsDir = fontsDir
		args := BuildPathDBlackArgs("merged.m4a", assPath, "out.mp4", true, 120, cfg)
		if joined := strings.Join(args, " "); !strings.Contains(joined, wantSub) {
			t.Fatalf("Path D black args missing %q:\n%s", wantSub, joined)
		}
	})

	t.Run("Path D filtergraph", func(t *testing.T) {
		cfg := DefaultVisualizerConfig()
		cfg.FontsDir = fontsDir
		fc, err := BuildPathDFilterComplex(assPath, true, 120, cfg)
		if err != nil {
			t.Fatalf("BuildPathDFilterComplex error: %v", err)
		}
		if !strings.Contains(fc, wantSub) {
			t.Fatalf("Path D filter_complex missing %q:\n%s", wantSub, fc)
		}
	})

	t.Run("Path D raw video pipe", func(t *testing.T) {
		cfg := DefaultVisualizerConfig()
		cfg.FontsDir = fontsDir
		args, err := BuildPathDRawVideoArgs("merged.m4a", assPath, "out.mp4", true, 120, cfg, nil)
		if err != nil {
			t.Fatalf("BuildPathDRawVideoArgs error: %v", err)
		}
		if joined := strings.Join(args, " "); !strings.Contains(joined, wantSub) {
			t.Fatalf("Path D raw video args missing %q:\n%s", wantSub, joined)
		}
	})

	t.Run("Path D preview black", func(t *testing.T) {
		cfg := DefaultVisualizerConfig()
		cfg.Preset = "black"
		args, err := BuildPathDPreviewArgs(PreviewOptions{
			ASSPath:       assPath,
			FontsDir:      fontsDir,
			OutPNGPath:    "preview.png",
			OverlayTitles: true,
			TotalDuration: 60,
			Config:        cfg,
		})
		if err != nil {
			t.Fatalf("BuildPathDPreviewArgs error: %v", err)
		}
		if joined := strings.Join(args, " "); !strings.Contains(joined, wantSub) {
			t.Fatalf("Path D preview args missing %q:\n%s", wantSub, joined)
		}
	})

	t.Run("Segmented post filters", func(t *testing.T) {
		seg := TrackSegmentSpec{
			SegmentASSPath: assPath,
			FontsDir:       fontsDir,
			OverlayTitles:  true,
			SlotDuration:   30,
		}
		filters := buildSegmentPostFilters(seg, Layer0Spec{Mode: Layer0Black}, TransitionCut, 0, 30, false)
		if joined := strings.Join(filters, ","); !strings.Contains(joined, wantSub) {
			t.Fatalf("segment post filters missing %q:\n%s", wantSub, joined)
		}
	})
}
