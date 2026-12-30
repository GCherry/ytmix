package render

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveLocalLoopDimensions(t *testing.T) {
	cases := []struct {
		name           string
		srcW, srcH     int
		reqW, reqH     int
		preserveAspect bool
		wantW, wantH   int
	}{
		{name: "square art card is 1080x1080", srcW: 1024, srcH: 1024, reqW: 1920, reqH: 1080, preserveAspect: true, wantW: 1080, wantH: 1080},
		{name: "4:3 landscape art card locks to 1080x1080 square", srcW: 1600, srcH: 1200, reqW: 1920, reqH: 1080, preserveAspect: true, wantW: 1080, wantH: 1080},
		{name: "3:4 portrait art card locks to 1080x1080 square", srcW: 900, srcH: 1200, reqW: 1920, reqH: 1080, preserveAspect: true, wantW: 1080, wantH: 1080},
		{name: "fullscreen forces 16:9", srcW: 1024, srcH: 1024, reqW: 1920, reqH: 1080, preserveAspect: false, wantW: 1920, wantH: 1080},
		{name: "custom small square cap", srcW: 1000, srcH: 1000, reqW: 640, reqH: 640, preserveAspect: true, wantW: 640, wantH: 640},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h := resolveLocalLoopDimensions(tc.srcW, tc.srcH, tc.reqW, tc.reqH, tc.preserveAspect)
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("got %dx%d, want %dx%d", w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

func makeTestArtwork(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 28, G: 36, B: 48, A: 255})
		}
	}
	return img
}

func sumRGBRect(pix []byte, stride, x0, y0, x1, y1 int) int64 {
	var total int64
	for y := y0; y < y1; y++ {
		row := y * stride
		for x := x0; x < x1; x++ {
			off := row + x*4
			total += int64(pix[off]) + int64(pix[off+1]) + int64(pix[off+2])
		}
	}
	return total
}

func TestLocalLoopRendererStylesAndBeatPulse(t *testing.T) {
	src := makeTestArtwork(240, 240)
	const (
		outW        = 240
		outH        = 240
		totalFrames = 120
	)

	// 1. Warm Glow outer halo must pulse visibly brighter on downbeat (frame 0) than off-beat trough.
	warm := newLocalLoopRenderer(src, outW, outH, LoopStyleWarmGlow, 60, true, 4, true)
	if warm.cardPad <= 0 {
		t.Fatalf("expected non-zero outer glow cardPad for Art Card, got %d", warm.cardPad)
	}
	onBeat := append([]byte(nil), warm.RenderFrame(0, totalFrames)...)
	offBeat := append([]byte(nil), warm.RenderFrame(24, totalFrames)...)
	// Inspect top outer glow band outside artwork rectangle.
	onOuter := sumRGBRect(onBeat, outW*4, warm.artX, 0, warm.artX+warm.artW, warm.artY)
	offOuter := sumRGBRect(offBeat, outW*4, warm.artX, 0, warm.artX+warm.artW, warm.artY)
	if onOuter <= offOuter {
		t.Fatalf("expected Warm Glow outer halo brighter on downbeat (%d) than off-beat (%d)", onOuter, offOuter)
	}

	// 2. Distinct visual styles must produce measurably different frames.
	rain := newLocalLoopRenderer(src, outW, outH, LoopStyleRainMist, 60, true, 4, true)
	ambient := newLocalLoopRenderer(src, outW, outH, LoopStyleAmbientDrift, 60, true, 4, true)
	parallax := newLocalLoopRenderer(src, outW, outH, LoopStyleMicroParallax, 60, true, 4, true)

	fWarm := append([]byte(nil), warm.RenderFrame(3, totalFrames)...)
	fRain := append([]byte(nil), rain.RenderFrame(3, totalFrames)...)
	fAmbient := append([]byte(nil), ambient.RenderFrame(3, totalFrames)...)
	fParallax := append([]byte(nil), parallax.RenderFrame(3, totalFrames)...)

	styles := [][]byte{fWarm, fRain, fAmbient, fParallax}
	for i := 0; i < len(styles); i++ {
		for j := i + 1; j < len(styles); j++ {
			if bytes.Equal(styles[i], styles[j]) {
				t.Fatalf("expected distinct pixel output between style %d and style %d", i, j)
			}
		}
	}

	// 3. Subtlety slider (15 vs 90) must visibly change output intensity.
	lowSub := newLocalLoopRenderer(src, outW, outH, LoopStyleWarmGlow, 15, true, 4, true)
	highSub := newLocalLoopRenderer(src, outW, outH, LoopStyleWarmGlow, 90, true, 4, true)
	lowSum := sumRGBRect(lowSub.RenderFrame(0, totalFrames), outW*4, 0, 0, outW, outH)
	highSum := sumRGBRect(highSub.RenderFrame(0, totalFrames), outW*4, 0, 0, outW, outH)
	if highSum <= lowSum {
		t.Fatalf("expected higher subtlety (90 -> %d) to produce stronger glow than low subtlety (15 -> %d)", highSum, lowSum)
	}
}

func TestGenerateLocalBeatMotionLoopMockPipe(t *testing.T) {
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "square.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, makeTestArtwork(200, 200)); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	execFake := &FakeMediaExecutor{}
	outW, outH, err := GenerateLocalBeatMotionLoop(context.Background(), LocalAnimateLoopOptions{
		InputPath:       imgPath,
		OutputPath:      filepath.Join(tmp, "out.mp4"),
		Width:           320,
		Height:          180,
		FPS:             10,
		DurationSec:     3.0,
		EffectStyle:     LoopStyleWarmGlow,
		MotionSubtlety:  55,
		PreserveAspect:  true,
		FollowTrackBeat: true,
		TrackBPM:        120,
		EncoderArgs:     []string{"-c:v", "libx264"},
		Executor:        execFake,
	})
	if err != nil {
		t.Fatalf("GenerateLocalBeatMotionLoop: %v", err)
	}
	if outW != 180 || outH != 180 {
		t.Fatalf("expected square 180x180 preserved aspect output, got %dx%d", outW, outH)
	}
	pipeCalls := execFake.CallsFor("PipeFrames")
	if len(pipeCalls) != 1 {
		t.Fatalf("expected 1 PipeFrames call, got %d", len(pipeCalls))
	}
	wantBytes := int64(180 * 180 * 4 * 30)
	if pipeCalls[0].FrameBytes != wantBytes {
		t.Fatalf("piped %d RGBA bytes, want %d", pipeCalls[0].FrameBytes, wantBytes)
	}
	joined := strings.Join(pipeCalls[0].Args, " ")
	for _, want := range []string{"-f rawvideo", "-pix_fmt rgba", "-s 180x180", "-r 10", "-i pipe:0", "-an"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in ffmpeg pipe args: %s", want, joined)
		}
	}
}

func TestScaleCoverRGBALanczos3CoverZeroBars(t *testing.T) {
	// Wide 320x120 artwork (bright teal) scaled with Cover into a 108x108 square must fill all edges with zero dark bars.
	src := image.NewRGBA(image.Rect(0, 0, 320, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 320; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 40, G: 180, B: 170, A: 255})
		}
	}
	dst := scaleCoverRGBA(src, 108, 108)
	if dst.Bounds().Dx() != 108 || dst.Bounds().Dy() != 108 {
		t.Fatalf("expected 108x108 dst, got %dx%d", dst.Bounds().Dx(), dst.Bounds().Dy())
	}
	for _, pt := range [][2]int{{0, 0}, {107, 0}, {0, 107}, {107, 107}, {54, 54}} {
		c := dst.RGBAAt(pt[0], pt[1])
		if c.G < 150 || c.B < 140 {
			t.Fatalf("expected cover-cropped edge/center pixel at (%d,%d) to stay bright teal without bars, got %+v", pt[0], pt[1], c)
		}
	}
}

func TestGenerateLocalAnimatedLoopDefaultAndLegacyOptIn(t *testing.T) {
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "art.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, makeTestArtwork(160, 120)); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	execFake := &FakeMediaExecutor{}
	err = GenerateLocalAnimatedLoop(context.Background(), LocalAnimateLoopOptions{
		InputPath:      imgPath,
		OutputPath:     filepath.Join(tmp, "out.mp4"),
		Width:          320,
		Height:         180,
		FPS:            10,
		DurationSec:    3.0,
		EffectStyle:    LoopStyleRainMist,
		PreserveAspect: true,
		EncoderArgs:    []string{"-c:v", "libx264"},
		Executor:       execFake,
	})
	if err != nil {
		t.Fatalf("GenerateLocalAnimatedLoop default: %v", err)
	}
	if len(execFake.CallsFor("PipeFrames")) != 1 || len(execFake.CallsFor("Run")) != 0 {
		t.Fatalf("expected default Pure-Go PipeFrames=1 Run=0, got pipe=%d run=%d", len(execFake.CallsFor("PipeFrames")), len(execFake.CallsFor("Run")))
	}

	legacyFake := &FakeMediaExecutor{}
	err = GenerateLocalAnimatedLoop(context.Background(), LocalAnimateLoopOptions{
		InputPath:            imgPath,
		OutputPath:           filepath.Join(tmp, "legacy.mp4"),
		Width:                320,
		Height:               180,
		FPS:                  10,
		DurationSec:          3.0,
		EffectStyle:          LoopStyleRainMist,
		PreserveAspect:       true,
		EncoderArgs:          []string{"-c:v", "libx264"},
		Executor:             legacyFake,
		LegacyFFmpegFallback: true,
	})
	if err != nil {
		t.Fatalf("GenerateLocalAnimatedLoop legacy: %v", err)
	}
	runCalls := legacyFake.CallsFor("Run")
	if len(runCalls) != 1 || len(legacyFake.CallsFor("PipeFrames")) != 0 {
		t.Fatalf("expected legacy opt-in Run=1 PipeFrames=0, got run=%d pipe=%d", len(runCalls), len(legacyFake.CallsFor("PipeFrames")))
	}
	if !strings.Contains(strings.Join(runCalls[0].Args, " "), "zoompan=") {
		t.Fatalf("expected zoompan filter in legacy args: %v", runCalls[0].Args)
	}
}

func TestDecodeStaticImageFallbackUsesMediaExecutor(t *testing.T) {
	tmp := t.TempDir()
	webpPath := filepath.Join(tmp, "cover.webp")
	if err := os.WriteFile(webpPath, []byte("not-a-stdlib-image"), 0o600); err != nil {
		t.Fatal(err)
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, makeTestArtwork(160, 120)); err != nil {
		t.Fatal(err)
	}
	fakeExec := &FakeMediaExecutor{
		RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name != "ffmpeg" {
				t.Fatalf("expected ffmpeg fallback call, got %q", name)
			}
			return pngBuf.Bytes(), nil
		},
	}

	outW, outH, err := GenerateLocalBeatMotionLoop(context.Background(), LocalAnimateLoopOptions{
		InputPath:      webpPath,
		OutputPath:     filepath.Join(tmp, "out.mp4"),
		Width:          320,
		Height:         180,
		FPS:            10,
		DurationSec:    3.0,
		EffectStyle:    LoopStyleWarmGlow,
		PreserveAspect: true,
		EncoderArgs:    []string{"-c:v", "libx264"},
		Executor:       fakeExec,
	})
	if err != nil {
		t.Fatalf("GenerateLocalBeatMotionLoop webp fallback: %v", err)
	}
	if outW != 180 || outH != 180 {
		t.Fatalf("got %dx%d, want 180x180", outW, outH)
	}
	runCalls := fakeExec.CallsFor("Run")
	if len(runCalls) != 1 {
		t.Fatalf("expected exactly 1 MediaExecutor.Run call for decode fallback, got %d", len(runCalls))
	}
	joined := strings.Join(runCalls[0].Args, " ")
	for _, want := range []string{"-i " + webpPath, "-frames:v 1", "-f image2pipe", "-vcodec png", "pipe:1"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in decode fallback args: %s", want, joined)
		}
	}
	if len(fakeExec.CallsFor("PipeFrames")) != 1 {
		t.Fatalf("expected 1 PipeFrames call, got %d", len(fakeExec.CallsFor("PipeFrames")))
	}
}
