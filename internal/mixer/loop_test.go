package mixer

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GCherry/ytmix/internal/loopgen"
	"github.com/GCherry/ytmix/internal/render"
)

func TestEstimateLoop(t *testing.T) {
	est, beats := EstimateLoop(LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID: "local",
			TrackBPM:   84,
		},
	})
	if est.ProviderID != loopgen.LocalProviderID || est.EstimatedUSD != 0 {
		t.Fatalf("unexpected local estimate: %+v", est)
	}
	if beats != 8 || est.DurationSec != 5.71 {
		t.Fatalf("expected 8 beats = 5.71s for 84 BPM, got beats=%d dur=%.2f", beats, est.DurationSec)
	}

	// Un-snapped default must be canonical 6.0s across local and paid providers.
	estDef, beatsDef := EstimateLoop(LoopRequest{})
	if beatsDef != 0 || estDef.DurationSec != DefaultLoopDurationSec || estDef.EstimatedUSD != 0 {
		t.Fatalf("unexpected default local estimate: est=%+v beats=%d", estDef, beatsDef)
	}
	estGem, _ := EstimateLoop(LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID: loopgen.GeminiProviderID,
			Resolution: "1080p",
		},
	})
	if estGem.DurationSec != DefaultLoopDurationSec || estGem.EstimatedUSD != 0.62 {
		t.Fatalf("unexpected default gemini 6s estimate: %+v", estGem)
	}
}

func TestGenerateLoopSpendConfirmationGate(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	_, err := GenerateLoop(context.Background(), LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID:     loopgen.GeminiProviderID,
			DurationSec:    5,
			Resolution:     "1080p",
			ConfirmCostUSD: 0.10, // below $0.52 estimate
		},
		SourceBytes: []byte("fake-png"),
		SourceName:  "cover.png",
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
			return nil, os.WriteFile(outPath, []byte("normalized-mp4-bytes"), 0o600)
		default:
			return nil, nil
		}
	}

	res, err := GenerateLoop(context.Background(), LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID:  loopgen.LocalProviderID,
			DurationSec: 5.5,
		},
		SourceBytes: []byte("fake-video"),
		SourceName:  "clip.mp4",
	}, LoopOptions{
		CacheDir: t.TempDir(),
		Executor: &render.FakeMediaExecutor{RunFunc: fakeRunner},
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
		LoopSpec: LoopSpec{
			ProviderID:  loopgen.LocalProviderID,
			DurationSec: 5.5,
		},
		SourceBytes: []byte("fake-video"),
		SourceName:  "clip.mp4",
	}, LoopOptions{
		CacheDir: filepath.Dir(filepath.Dir(res.CachedPath)),
		Executor: &render.FakeMediaExecutor{
			RunFunc: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				called = true
				return nil, nil
			},
		},
	}, nil)
	if err != nil || !res2.FromCache || called {
		t.Fatalf("expected cache hit without executor invocation, got res2=%+v err=%v called=%v", res2, err, called)
	}
}

func TestGenerateLoopDefault6sAndStreamingParity(t *testing.T) {
	tmp := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 40, G: 70, B: 100, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	srcPath := filepath.Join(tmp, "source.png")
	if err := os.WriteFile(srcPath, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	var pipeArgs []string
	ex := &render.FakeMediaExecutor{
		PipeFramesFunc: func(ctx context.Context, _ func(string), writeFrames func(context.Context, io.Writer) error, _ string, args ...string) error {
			pipeArgs = append([]string(nil), args...)
			// Stop after verifying args to keep test fast under -race.
			_ = ctx
			_ = writeFrames
			return os.WriteFile(args[len(args)-1], []byte("mock-6s-mp4"), 0o600)
		},
	}

	cacheDir := filepath.Join(tmp, "cache")
	outDir := filepath.Join(tmp, "out")
	if err := os.MkdirAll(outDir, 0o750); err != nil {
		t.Fatal(err)
	}

	// 1. SourceBytes with omitted DurationSec defaults to 6.0s (180 frames at 30 fps).
	resBytes, err := GenerateLoop(context.Background(), LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID: loopgen.LocalProviderID,
		},
		SourceBytes: pngBuf.Bytes(),
		SourceName:  "source.png",
		OutputDir:   outDir,
		OutputPath:  "from_bytes.mp4",
	}, LoopOptions{
		CacheDir: cacheDir,
		GOOS:     "linux",
		Executor: ex,
	}, nil)
	if err != nil {
		t.Fatalf("GenerateLoop(bytes): %v", err)
	}
	if resBytes.DurationSec != DefaultLoopDurationSec {
		t.Fatalf("DurationSec = %v, want %v", resBytes.DurationSec, DefaultLoopDurationSec)
	}
	if joined := strings.Join(pipeArgs, " "); !strings.Contains(joined, "-frames:v 180") {
		t.Fatalf("expected 180 frames (6.0s @ 30fps), got: %s", joined)
	}
	copied1, err := os.ReadFile(resBytes.OutputPath)
	if err != nil || string(copied1) != "mock-6s-mp4" {
		t.Fatalf("expected streamed output copy, got %q err=%v", string(copied1), err)
	}

	// 2. SourcePath and SourceReader must produce the exact same CacheKey and hit cache.
	resPath, err := GenerateLoop(context.Background(), LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID: loopgen.LocalProviderID,
		},
		SourcePath: srcPath,
		OutputDir:  outDir,
		OutputPath: "from_path.mp4",
	}, LoopOptions{CacheDir: cacheDir, GOOS: "linux", Executor: ex}, nil)
	if err != nil || !resPath.FromCache || resPath.CacheKey != resBytes.CacheKey {
		t.Fatalf("SourcePath cache parity failed: res=%+v wantKey=%s err=%v", resPath, resBytes.CacheKey, err)
	}
	resReader, err := GenerateLoop(context.Background(), LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID: loopgen.LocalProviderID,
		},
		SourceReader: bytes.NewReader(pngBuf.Bytes()),
		SourceName:   "source.png",
		OutputDir:    outDir,
		OutputPath:   "from_reader.mp4",
	}, LoopOptions{CacheDir: cacheDir, GOOS: "linux", Executor: ex}, nil)
	if err != nil || !resReader.FromCache || resReader.CacheKey != resBytes.CacheKey {
		t.Fatalf("SourceReader cache parity failed: res=%+v wantKey=%s err=%v", resReader, resBytes.CacheKey, err)
	}
	copied3, err := os.ReadFile(resReader.OutputPath)
	if err != nil || string(copied3) != "mock-6s-mp4" {
		t.Fatalf("expected cached output copy, got %q err=%v", string(copied3), err)
	}

	// 3. OutputDir confinement must reject traversal names.
	if _, err := GenerateLoop(context.Background(), LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID: loopgen.LocalProviderID,
		},
		SourcePath: srcPath,
		OutputDir:  outDir,
		OutputPath: "../escape.mp4",
	}, LoopOptions{CacheDir: cacheDir, GOOS: "linux", Executor: ex}, nil); err == nil {
		t.Fatal("expected OutputDir traversal error for ../escape.mp4")
	}

	// 4. Same-file CopyFileToDirConfined is a safe no-op.
	samePath, err := CopyFileToDirConfined(outDir, "from_bytes.mp4", resBytes.OutputPath)
	if err != nil || samePath != resBytes.OutputPath {
		t.Fatalf("expected same-file copy no-op, got path=%q err=%v", samePath, err)
	}
}

func TestGenerateLoopCloudProviderStreaming(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-cloud-key")
	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "cover.png")
	if err := os.WriteFile(srcPath, []byte("png-data"), 0o600); err != nil {
		t.Fatal(err)
	}

	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("raw-gemini-video-bytes"))
	}))
	defer cdn.Close()

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":     "inter_1",
			"status": "completed",
			"output_video": map[string]any{
				"uri": cdn.URL + "/loop.mp4",
			},
		})
	}))
	defer api.Close()

	var sawRaw []byte
	ex := &render.FakeMediaExecutor{
		RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
			switch name {
			case "ffprobe":
				return json.Marshal(map[string]any{
					"format": map[string]any{"duration": "6.0"},
					"streams": []map[string]any{
						{"codec_type": "video", "codec_name": "h264", "width": 1920, "height": 1080, "avg_frame_rate": "30/1", "nb_frames": "180", "pix_fmt": "yuv420p"},
					},
				})
			case "ffmpeg":
				outPath := args[len(args)-1]
				if outPath == "-" || outPath == "NUL" {
					return nil, nil
				}
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "-i" {
						sawRaw, _ = os.ReadFile(args[i+1])
					}
				}
				return nil, os.WriteFile(outPath, []byte("normalized-cloud-mp4"), 0o600)
			}
			return nil, nil
		},
	}

	cacheDir := filepath.Join(tmp, "cache")
	req := LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID:     loopgen.GeminiProviderID,
			Resolution:     "1080p",
			ConfirmCostUSD: 1.00,
		},
		SourcePath: srcPath,
		OutputPath: filepath.Join(tmp, "nested", "cloud_loop.mp4"),
	}
	opts := LoopOptions{
		CacheDir:      cacheDir,
		GOOS:          "linux",
		Executor:      ex,
		GeminiBaseURL: api.URL,
	}

	res, err := GenerateLoop(context.Background(), req, opts, nil)
	if err != nil {
		t.Fatalf("GenerateLoop(gemini streaming): %v", err)
	}
	if res.FromCache || res.DurationSec != DefaultLoopDurationSec || string(sawRaw) != "raw-gemini-video-bytes" {
		t.Fatalf("unexpected cloud result: res=%+v sawRaw=%q", res, string(sawRaw))
	}
	outBytes, err := os.ReadFile(res.OutputPath)
	if err != nil || string(outBytes) != "normalized-cloud-mp4" {
		t.Fatalf("unexpected cloud output copy: %q err=%v", string(outBytes), err)
	}

	resHit, err := GenerateLoop(context.Background(), req, opts, nil)
	if err != nil || !resHit.FromCache {
		t.Fatalf("expected cache hit on second cloud call, got res=%+v err=%v", resHit, err)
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
		LoopSpec: LoopSpec{
			ProviderID:      loopgen.LocalProviderID,
			DurationSec:     3.0,
			MotionSubtlety:  40,
			FollowTrackBeat: new(true),
			TrackBPM:        120,
		},
		SourceBytes: imgBytes,
		SourceName:  "art.png",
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

func TestGenerateLoopInvokesPipeFramesAndPreservesCardDims(t *testing.T) {
	tmp := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 160; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 50, G: 80, B: 110, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	pipeCalled := false
	zoompanCalled := false
	cacheDir := filepath.Join(tmp, "cache")
	req := LoopRequest{
		LoopSpec: LoopSpec{
			ProviderID:      loopgen.LocalProviderID,
			EffectStyle:     "ambient-drift",
			LayerMode:       string(render.LayerArtCard),
			DurationSec:     3.0,
			MotionSubtlety:  50,
			FollowTrackBeat: new(true),
			TrackBPM:        120,
		},
		SourceBytes: pngBuf.Bytes(),
		SourceName:  "cover.png",
	}
	opts := LoopOptions{
		CacheDir: cacheDir,
		GOOS:     "linux",
		Executor: &render.FakeMediaExecutor{
			RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if strings.Contains(strings.Join(args, " "), "zoompan") {
					zoompanCalled = true
				}
				return nil, nil
			},
			PipeFramesFunc: func(ctx context.Context, _ func(string), writeFrames func(context.Context, io.Writer) error, _ string, args ...string) error {
				pipeCalled = true
				var raw bytes.Buffer
				if err := writeFrames(ctx, &raw); err != nil {
					return err
				}
				return os.WriteFile(args[len(args)-1], []byte("mock-square-mp4"), 0o600)
			},
		},
	}

	res, err := GenerateLoop(context.Background(), req, opts, nil)
	if err != nil {
		t.Fatalf("GenerateLoop: %v", err)
	}
	if !pipeCalled || zoompanCalled {
		t.Fatalf("expected PipeFrames=true zoompan=false, got pipe=%v zoompan=%v", pipeCalled, zoompanCalled)
	}
	if res.Width != 1080 || res.Height != 1080 {
		t.Fatalf("expected square 1080x1080 Art Card dimensions, got %dx%d", res.Width, res.Height)
	}

	// Cache hit must also preserve square 1080x1080 dimensions.
	res2, err := GenerateLoop(context.Background(), req, opts, nil)
	if err != nil || !res2.FromCache {
		t.Fatalf("expected cache hit, got res2=%+v err=%v", res2, err)
	}
	if res2.Width != 1080 || res2.Height != 1080 {
		t.Fatalf("expected cached square 1080x1080 dimensions, got %dx%d", res2.Width, res2.Height)
	}
}

func TestGenerateLoopArtCardSquareRealFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not available")
	}
	tmp := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 32, G: 58, B: 88, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	cacheDir := filepath.Join(tmp, "cache")
	var firstBytes []byte
	for _, style := range []string{"warm-glow", "rain-mist", "ambient-drift", "micro-parallax"} {
		res, err := GenerateLoop(context.Background(), LoopRequest{
			LoopSpec: LoopSpec{
				ProviderID:      loopgen.LocalProviderID,
				EffectStyle:     style,
				LayerMode:       string(render.LayerArtCard),
				DurationSec:     3.0,
				MotionSubtlety:  60,
				FollowTrackBeat: new(true),
				TrackBPM:        120,
			},
			SourceBytes: pngBuf.Bytes(),
			SourceName:  "wide.png",
		}, LoopOptions{
			CacheDir: cacheDir,
			Executor: DefaultMediaExecutor,
		}, nil)
		if err != nil {
			t.Fatalf("GenerateLoop(art card, %s): %v", style, err)
		}
		if res.Width != 1080 || res.Height != 1080 {
			t.Fatalf("style %s: got %dx%d, want 1080x1080", style, res.Width, res.Height)
		}
		probeOut, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0",
			"-show_entries", "stream=width,height,r_frame_rate,pix_fmt,color_space",
			"-of", "json", res.CachedPath).Output()
		if err != nil {
			t.Fatalf("ffprobe %s: %v", style, err)
		}
		var parsed struct {
			Streams []struct {
				Width      int    `json:"width"`
				Height     int    `json:"height"`
				RFrameRate string `json:"r_frame_rate"`
				PixFmt     string `json:"pix_fmt"`
				ColorSpace string `json:"color_space"`
			} `json:"streams"`
		}
		if err := json.Unmarshal(probeOut, &parsed); err != nil || len(parsed.Streams) == 0 {
			t.Fatalf("parse ffprobe %s: %v (%s)", style, err, string(probeOut))
		}
		st := parsed.Streams[0]
		if st.Width != 1080 || st.Height != 1080 || st.RFrameRate != "30/1" || st.PixFmt != "yuv420p" || st.ColorSpace != "bt709" {
			t.Fatalf("style %s unexpected ffprobe stream: %+v", style, st)
		}
		mp4Bytes, err := os.ReadFile(res.CachedPath)
		if err != nil {
			t.Fatal(err)
		}
		if firstBytes == nil {
			firstBytes = mp4Bytes
		} else if bytes.Equal(firstBytes, mp4Bytes) {
			t.Fatalf("style %s produced identical MP4 bytes to warm-glow", style)
		}
	}
}
