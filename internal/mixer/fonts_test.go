package mixer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GCherry/ytmix/internal/render"
)

func TestRunMaterializesBundledFontsAndPassesFontsDir(t *testing.T) {
	okLookPath := func(string) (string, error) { return "/usr/bin/ffmpeg", nil }
	t.Run("OverlayTitles enabled emits fontsdir with materialized bundled fonts", func(t *testing.T) {
		workDir, audioDir, bgPath := setupStubMixWorkspace(t, "cover.png")
		cfg := Config{
			AudioDir:      audioDir,
			BG:            bgPath,
			Out:           filepath.Join(workDir, "out_fonts.mp4"),
			Timestamps:    filepath.Join(workDir, "timestamps.txt"),
			OverlayTitles: true,
			FontName:      "Playfair Display",
		}

		var sawFontsDir bool
		runner := func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name == "ffprobe" {
				return []byte(`{"format":{"duration":"4.000000","tags":{}}}`), nil
			}
			for _, a := range args {
				if _, after, ok := strings.Cut(a, ":fontsdir='"); ok {
					if escapedDir, _, ok := strings.Cut(after, "'"); ok {
						fontsDir := strings.ReplaceAll(strings.ReplaceAll(escapedDir, `\:`, `:`), `\'`, `'`)
						if st, err := os.Stat(filepath.Join(fontsDir, "PlayfairDisplay.ttf")); err != nil || st.Size() == 0 {
							t.Fatalf("expected materialized PlayfairDisplay.ttf in %q: err=%v", fontsDir, err)
						}
						sawFontsDir = true
					}
				}
			}
			return nil, nil
		}

		var stdout bytes.Buffer
		if err := Run(context.Background(), MixPlan{Config: cfg}, NewCLITelemetry(&stdout, false), okLookPath, &render.FakeMediaExecutor{RunFunc: runner}); err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if !sawFontsDir {
			t.Fatal("expected FFmpeg render command to include :fontsdir='...' with materialized bundled fonts")
		}
	})

	t.Run("OverlayTitles disabled omits fontsdir", func(t *testing.T) {
		workDir, audioDir, bgPath := setupStubMixWorkspace(t, "cover.png")
		cfg := Config{
			AudioDir:      audioDir,
			BG:            bgPath,
			Out:           filepath.Join(workDir, "out_nofonts.mp4"),
			Timestamps:    filepath.Join(workDir, "timestamps.txt"),
			OverlayTitles: false,
		}

		runner := func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name == "ffprobe" {
				return []byte(`{"format":{"duration":"4.000000","tags":{}}}`), nil
			}
			if joined := strings.Join(args, " "); strings.Contains(joined, "fontsdir=") {
				t.Fatalf("did not expect fontsdir= when OverlayTitles is false: %s", joined)
			}
			return nil, nil
		}

		var stdout bytes.Buffer
		if err := Run(context.Background(), MixPlan{Config: cfg}, NewCLITelemetry(&stdout, false), okLookPath, &render.FakeMediaExecutor{RunFunc: runner}); err != nil {
			t.Fatalf("Run error: %v", err)
		}
	})
}
