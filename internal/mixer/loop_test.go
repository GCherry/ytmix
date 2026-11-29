package mixer

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GCherry/ytmix/internal/loopgen"
)

func TestEstimateLoop(t *testing.T) {
	est, beats := EstimateLoop(LoopRequest{
		ProviderID: "local",
		TrackBPM:   84,
	})
	if est.ProviderID != loopgen.LocalProviderID || est.EstimatedUSD != 0 {
		t.Fatalf("unexpected local estimate: %+v", est)
	}
	if beats != 8 || est.DurationSec != 5.71 {
		t.Fatalf("expected 8 beats = 5.71s for 84 BPM, got beats=%d dur=%.2f", beats, est.DurationSec)
	}
}

func TestGenerateLoopSpendConfirmationGate(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	_, err := GenerateLoop(context.Background(), LoopRequest{
		ProviderID:     loopgen.GeminiProviderID,
		DurationSec:    5,
		Resolution:     "1080p",
		SourceBytes:    []byte("fake-png"),
		SourceName:     "cover.png",
		ConfirmCostUSD: 0.10, // below $0.52 estimate
	}, LoopOptions{
		CacheDir: t.TempDir(),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "exceeds confirmed spend limit") {
		t.Fatalf("expected spend confirmation error, got: %v", err)
	}
}

func TestGenerateLoopProbesRealClipDurationAndFrameCount(t *testing.T) {
	var ffmpegArgs []string
	fakeRunner := func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "ffprobe":
			return json.Marshal(map[string]any{
				"format": map[string]any{"duration": "4.80"},
				"streams": []map[string]any{
					{
						"codec_type":     "video",
						"codec_name":     "h264",
						"width":          1280,
						"height":         720,
						"avg_frame_rate": "30/1",
						"nb_frames":      "144",
						"pix_fmt":        "yuv420p",
					},
				},
			})
		case "ffmpeg":
			outPath := args[len(args)-1]
			if outPath == "-" || outPath == "NUL" {
				return nil, nil
			}
			ffmpegArgs = append([]string(nil), args...)
			// #nosec G304 -- test writes fake output to temp path passed by mixer.
			return nil, os.WriteFile(outPath, []byte("normalized-mp4-bytes"), 0o600)
		default:
			return nil, nil
		}
	}

	res, err := GenerateLoop(context.Background(), LoopRequest{
		ProviderID:  loopgen.LocalProviderID,
		DurationSec: 5.5,
		SourceBytes: []byte("fake-video"),
		SourceName:  "clip.mp4",
	}, LoopOptions{
		CacheDir: t.TempDir(),
		Runner:   fakeRunner,
		GOOS:     "linux",
	}, nil)
	if err != nil {
		t.Fatalf("GenerateLoop(local video): %v", err)
	}
	if res.FromCache || res.CostUSD != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	joined := strings.Join(ffmpegArgs, " ")
	// Real clip duration 4.80s with 0.4s overlap => offset = 4.80 - 0.80 = 4, and retime setpts before fps=30.
	if !strings.Contains(joined, "offset=4") {
		t.Fatalf("expected ffprobe'd real clip duration 4.80s to produce offset=4, got: %s", joined)
	}
	if !strings.Contains(joined, "setpts=") {
		t.Fatalf("expected retiming setpts for 4.4s -> 5.5s target, got: %s", joined)
	}
	if strings.LastIndex(joined, "setpts=") > strings.Index(joined, "fps=30") {
		t.Fatalf("expected setpts before fps=30, got: %s", joined)
	}

	// Second call hits cache without invoking ffmpeg.
	called := false
	res2, err := GenerateLoop(context.Background(), LoopRequest{
		ProviderID:  loopgen.LocalProviderID,
		DurationSec: 5.5,
		SourceBytes: []byte("fake-video"),
		SourceName:  "clip.mp4",
	}, LoopOptions{
		CacheDir: filepath.Dir(filepath.Dir(res.CachedPath)),
		Runner: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			called = true
			return nil, nil
		},
	}, nil)
	if err != nil || !res2.FromCache || called {
		t.Fatalf("expected cache hit without runner invocation, got res2=%+v err=%v called=%v", res2, err, called)
	}
}

func TestGenerateLoopLocalRealFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not available")
	}
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "art.png")
	if out, err := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=0x1e293b:s=640x360:d=1", "-frames:v", "1", imgPath).CombinedOutput(); err != nil {
		t.Fatalf("create synthetic image: %v (%s)", err, string(out))
	}
	imgBytes, err := os.ReadFile(imgPath)
	if err != nil {
		t.Fatalf("read synthetic image: %v", err)
	}
	res, err := GenerateLoop(context.Background(), LoopRequest{
		ProviderID:      loopgen.LocalProviderID,
		DurationSec:     3.0,
		MotionSubtlety:  40,
		FollowTrackBeat: new(true),
		TrackBPM:        120,
		SourceBytes:     imgBytes,
		SourceName:      "art.png",
	}, LoopOptions{
		CacheDir: filepath.Join(tmp, "cache"),
	}, nil)
	if err != nil {
		t.Fatalf("GenerateLoop local real ffmpeg: %v", err)
	}
	if _, err := os.Stat(res.CachedPath); err != nil {
		t.Fatalf("cached loop missing: %v", err)
	}
}
