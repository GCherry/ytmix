package render

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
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
		{name: "square art card preserves 1:1", srcW: 1024, srcH: 1024, reqW: 1920, reqH: 1080, preserveAspect: true, wantW: 1080, wantH: 1080},
		{name: "4:3 art card preserves aspect", srcW: 1600, srcH: 1200, reqW: 1920, reqH: 1080, preserveAspect: true, wantW: 1440, wantH: 1080},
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

	if bytes.Equal(fWarm, fRain) || bytes.Equal(fWarm, fAmbient) || bytes.Equal(fWarm, fParallax) || bytes.Equal(fRain, fAmbient) {
		t.Fatal("expected distinct pixel output across Warm Glow, Rain & Mist, Ambient Drift, and Micro Parallax styles")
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

	var capturedArgs []string
	var totalBytes int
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
		FramePipeRunner: func(ctx context.Context, _ func(string), writeFrames func(context.Context, io.Writer) error, _ string, args ...string) error {
			capturedArgs = append([]string(nil), args...)
			var buf bytes.Buffer
			if err := writeFrames(ctx, &buf); err != nil {
				return err
			}
			totalBytes = buf.Len()
			return nil
		},
	})
	if err != nil {
		t.Fatalf("GenerateLocalBeatMotionLoop: %v", err)
	}
	if outW != 180 || outH != 180 {
		t.Fatalf("expected square 180x180 preserved aspect output, got %dx%d", outW, outH)
	}
	wantBytes := 180 * 180 * 4 * 30
	if totalBytes != wantBytes {
		t.Fatalf("piped %d RGBA bytes, want %d", totalBytes, wantBytes)
	}
	joined := strings.Join(capturedArgs, " ")
	for _, want := range []string{"-f rawvideo", "-pix_fmt rgba", "-s 180x180", "-r 10", "-i pipe:0", "-an"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in ffmpeg pipe args: %s", want, joined)
		}
	}
}
