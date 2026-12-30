package render

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeSinePCM(freqHz float64, sampleCount int) ([]float32, []float32) {
	l := make([]float32, sampleCount)
	r := make([]float32, sampleCount)
	for i := 0; i < sampleCount; i++ {
		v := float32(0.8 * math.Sin(2.0*math.Pi*freqHz*float64(i)/float64(vizSampleRate)))
		l[i] = v
		r[i] = v
	}
	return l, r
}

func encodeStereoF32PCM(l, r []float32) []byte {
	n := min(len(l), len(r))
	buf := make([]byte, n*8)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint32(buf[i*8:i*8+4], math.Float32bits(l[i]))
		binary.LittleEndian.PutUint32(buf[i*8+4:i*8+8], math.Float32bits(r[i]))
	}
	return buf
}

func TestAudioAnalyzerFFTPeaks(t *testing.T) {
	cases := []struct {
		name    string
		freqHz  float64
		minBand int
		maxBand int
	}{
		{"low 100Hz", 100.0, 5, 16},
		{"mid 1000Hz", 1000.0, 30, 42},
		{"high 8000Hz", 8000.0, 52, 62},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newAudioAnalyzer()
			l, r := makeSinePCM(tc.freqHz, vizFFTSize)
			var af audioFrame
			for f := 0; f < 4; f++ {
				af = a.Analyze(l[:1600], r[:1600], f, 30)
			}
			peakBand := 0
			peakVal := -1.0
			for b, v := range af.Freq {
				if v > peakVal {
					peakVal = v
					peakBand = b
				}
			}
			if peakVal < 0.35 {
				t.Fatalf("expected strong peak >= 0.35 for %s, got %.3f at band %d", tc.name, peakVal, peakBand)
			}
			if peakBand < tc.minBand || peakBand > tc.maxBand {
				t.Fatalf("peak band for %s = %d (val %.3f), want in [%d, %d]", tc.name, peakBand, peakVal, tc.minBand, tc.maxBand)
			}
			if af.Phase < 0.9 {
				t.Fatalf("identical stereo sine should have Phase >= 0.9, got %.3f", af.Phase)
			}
		})
	}
}

func TestVisualizerPresetsRenderAll13(t *testing.T) {
	presets := []string{
		"ember", "night-line", "night-fog", "lunar-halo",
		"bars", "waves", "cqt", "radial", "spectrogram",
		"3dscope", "histogram", "phase", "vu",
	}
	darkPresets := map[string]bool{
		"ember": true, "night-line": true, "night-fog": true, "lunar-halo": true,
	}

	for _, preset := range presets {
		t.Run(preset, func(t *testing.T) {
			cfgGlow := VisualizerConfig{
				Preset:     preset,
				Theme:      "studio-mint",
				Resolution: Resolution1080p,
				Glow:       true,
				Brightness: 100,
			}
			rGlow := newVisualizerRenderer(cfgGlow, 320, 180)
			var imgGlow []byte
			for i := 0; i < 4; i++ {
				img := rGlow.RenderFrame(syntheticAudioFrame(float64(i) * 0.1))
				imgGlow = append([]byte(nil), img.Pix...)
			}

			nonZero := 0
			for i := 0; i < len(imgGlow); i += 4 {
				if imgGlow[i] > 0 || imgGlow[i+1] > 0 || imgGlow[i+2] > 0 {
					nonZero++
				}
				if imgGlow[i+3] != 255 {
					t.Fatalf("%s: expected opaque alpha 255, got %d", preset, imgGlow[i+3])
				}
			}
			if nonZero == 0 {
				t.Fatalf("%s: rendered completely black frame", preset)
			}

			if darkPresets[preset] {
				// Top-left corner (0,0) must remain literal #000000 OLED black.
				if imgGlow[0] != 0 || imgGlow[1] != 0 || imgGlow[2] != 0 {
					t.Fatalf("%s: corner pixel = (%d,%d,%d), want (0,0,0) true black", preset, imgGlow[0], imgGlow[1], imgGlow[2])
				}
			}

			// Brightness 10% vs 100% must darken active pixels.
			cfgDim := cfgGlow
			cfgDim.Brightness = 10
			rDim := newVisualizerRenderer(cfgDim, 320, 180)
			var imgDim []byte
			for i := 0; i < 4; i++ {
				img := rDim.RenderFrame(syntheticAudioFrame(float64(i) * 0.1))
				imgDim = append([]byte(nil), img.Pix...)
			}
			var sumBright, sumDim uint64
			for i := 0; i < len(imgGlow); i += 4 {
				sumBright += uint64(imgGlow[i]) + uint64(imgGlow[i+1]) + uint64(imgGlow[i+2])
				sumDim += uint64(imgDim[i]) + uint64(imgDim[i+1]) + uint64(imgDim[i+2])
			}
			if sumDim >= sumBright/2 {
				t.Fatalf("%s: 10%% brightness sum (%d) should be much lower than 100%% (%d)", preset, sumDim, sumBright)
			}
		})
	}
}

func TestVisualizerGlowProducesDistinctCrispOutput(t *testing.T) {
	cfgOn := VisualizerConfig{Preset: "bars", Theme: "studio-mint", Resolution: Resolution1080p, Glow: true, Brightness: 100}
	cfgOff := cfgOn
	cfgOff.Glow = false

	af := syntheticAudioFrame(1.5)
	pixOn := newVisualizerRenderer(cfgOn, 320, 180).RenderFrame(af).Pix
	pixOff := newVisualizerRenderer(cfgOff, 320, 180).RenderFrame(af).Pix
	if bytes.Equal(pixOn, pixOff) {
		t.Fatal("expected glow=true and glow=false to produce distinct output")
	}
}

func TestBuildPathDRawVideoArgs(t *testing.T) {
	args, err := BuildPathDRawVideoArgs(
		"merged.m4a",
		`C:\tmp\O'Brien\titles.ass`,
		"out.mp4",
		true,
		600,
		VisualizerConfig{
			Preset:      "bars",
			Theme:       "studio-mint",
			Resolution:  Resolution4K,
			Glow:        true,
			Brightness:  100,
			FadeToBlack: 5 * time.Minute,
		},
		[]string{"-c:v", "h264_nvenc", "-preset", "p4", "-rc", "vbr", "-cq", "18", "-b:v", "0"},
	)
	if err != nil {
		t.Fatalf("BuildPathDRawVideoArgs failed: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-f rawvideo -pix_fmt rgba -s 3840x2160 -r 30 -i pipe:0",
		"-i merged.m4a",
		"-map 0:v:0 -map 1:a:0",
		"-rc vbr -cq 18 -b:v 0",
		"-colorspace bt709",
		"-movflags +faststart",
		"format=yuv420p",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in args: %s", want, joined)
		}
	}
	subIdx := strings.Index(joined, "subtitles=")
	fadeIdx := strings.Index(joined, "fade=t=out:")
	if subIdx < 0 || fadeIdx < 0 || fadeIdx < subIdx {
		t.Fatalf("expected fade=t=out after subtitles= in args: %s", joined)
	}
}

func TestBuildSegmentRawVideoArgs(t *testing.T) {
	seg := TrackSegmentSpec{
		Index:          0,
		StartSec:       0,
		SlotDuration:   5.0,
		MediaPath:      "cover.png",
		LayerMode:      LayerArtCard,
		SegmentASSPath: "seg_0000.ass",
		OverlayTitles:  true,
	}
	layer0 := Layer0Spec{
		Mode: Layer0Visualizer,
		Visualizer: VisualizerConfig{
			Preset:      "bars",
			Theme:       "studio-mint",
			Resolution:  Resolution1080p,
			Glow:        true,
			Brightness:  100,
			FadeToBlack: 2 * time.Second,
		},
	}
	args, err := BuildSegmentRawVideoArgs(seg, layer0, "seg_0000.mp4", TransitionDip, 30, 1920, 1080, 10.0, nil)
	if err != nil {
		t.Fatalf("BuildSegmentRawVideoArgs failed: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-f rawvideo -pix_fmt rgba -s 1920x1080 -r 30 -i pipe:0",
		"-i cover.png",
		"scale=690:690:force_original_aspect_ratio=increase:flags=lanczos,crop=690:690,setsar=1,fps=30,format=gbrp,pad=iw+4:ih+4:2:2:color=0xffffff@0.20[card]",
		"overlay=612:192",
		"-video_track_timescale 90000",
		"-colorspace bt709",
		"subtitles='seg_0000.ass'",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in args: %s", want, joined)
		}
	}
}

func TestStreamVisualizerFramesOrderAndCancel(t *testing.T) {
	l, r := makeSinePCM(440, 1600*6)
	pcm := encodeStereoF32PCM(l, r)

	for _, preset := range []string{"bars", "radial"} {
		t.Run(preset, func(t *testing.T) {
			var out bytes.Buffer
			err := StreamVisualizerFrames(
				context.Background(),
				&out,
				VisualizerConfig{Preset: preset, Theme: "studio-mint", Resolution: Resolution1080p, Glow: true, Brightness: 100},
				64, 36, 30, 6,
				bytes.NewReader(pcm),
			)
			if err != nil {
				t.Fatalf("StreamVisualizerFrames(%s) failed: %v", preset, err)
			}
			wantBytes := 6 * 64 * 36 * 4
			if out.Len() != wantBytes {
				t.Fatalf("wrote %d bytes, want %d", out.Len(), wantBytes)
			}
		})
	}

	t.Run("cancels cleanly on broken pipe", func(t *testing.T) {
		lLong, rLong := makeSinePCM(440, 1600*60)
		pcmLong := encodeStereoF32PCM(lLong, rLong)
		pr, pw := io.Pipe()
		_ = pr.Close()
		err := StreamVisualizerFrames(
			context.Background(),
			pw,
			VisualizerConfig{Preset: "bars", Theme: "studio-mint", Resolution: Resolution1080p, Glow: true, Brightness: 100},
			64, 36, 30, 60,
			bytes.NewReader(pcmLong),
		)
		if err == nil {
			t.Fatal("expected error on closed pipe")
		}
	})
}

func TestRenderWithOptionsAndSegmentedPipeDispatch(t *testing.T) {
	l, r := makeSinePCM(440, 1600*2)
	pcm := encodeStereoF32PCM(l, r)

	t.Run("RenderWithOptions dispatches Path D via PipeFrames", func(t *testing.T) {
		execFake := &FakeMediaExecutor{
			PipeFramesFunc: func(ctx context.Context, onStdout func(string), writeFrames func(context.Context, io.Writer) error, _ string, _ ...string) error {
				if err := writeFrames(ctx, io.Discard); err != nil {
					return err
				}
				if onStdout != nil {
					onStdout("out_time_us=1000000")
					onStdout("progress=end")
				}
				return nil
			},
			ExtractPCMFunc: func(_ context.Context, _ string, _, _ float64) (io.ReadCloser, func() error, error) {
				return io.NopCloser(bytes.NewReader(pcm)), func() error { return nil }, nil
			},
		}
		tmp := t.TempDir()
		pathKind, err := RenderWithOptions(context.Background(), RenderOptions{
			MergedAudioPath: filepath.Join(tmp, "merged.m4a"),
			TempDir:         tmp,
			OutPath:         filepath.Join(tmp, "out.mp4"),
			TotalDuration:   0.06,
			GOOS:            "linux",
			Visualizer:      VisualizerConfig{Preset: "bars", Theme: "studio-mint", Resolution: Resolution1080p, Glow: true, Brightness: 100},
			Encoder:         &EncoderInfo{Name: "libx264", Args: []string{"-c:v", "libx264", "-crf", "18"}},
			Executor:        execFake,
		})
		if err != nil {
			t.Fatalf("RenderWithOptions failed: %v", err)
		}
		if pathKind != PathD {
			t.Fatalf("pathKind = %q, want PathD", pathKind)
		}
		pipeCalls := execFake.CallsFor("PipeFrames")
		if len(pipeCalls) != 1 {
			t.Fatalf("expected 1 PipeFrames call, got %d", len(pipeCalls))
		}
		if !strings.Contains(strings.Join(pipeCalls[0].Args, " "), "-f rawvideo") {
			t.Fatalf("expected rawvideo pipe args, got %v", pipeCalls[0].Args)
		}
		if pipeCalls[0].FrameBytes != 2*1920*1080*4 {
			t.Fatalf("pipedBytes = %d, want %d", pipeCalls[0].FrameBytes, 2*1920*1080*4)
		}
		if len(execFake.CallsFor("ExtractPCM")) != 1 {
			t.Fatalf("expected 1 ExtractPCM call, got %d", len(execFake.CallsFor("ExtractPCM")))
		}
	})

	t.Run("RenderSegmented dispatches Layer0Visualizer via PipeFrames", func(t *testing.T) {
		execFake := &FakeMediaExecutor{
			ExtractPCMFunc: func(_ context.Context, _ string, _, _ float64) (io.ReadCloser, func() error, error) {
				return io.NopCloser(bytes.NewReader(pcm)), func() error { return nil }, nil
			},
		}
		tmp := t.TempDir()
		err := RenderSegmented(context.Background(), SegmentedRenderOptions{
			Layer0: Layer0Spec{
				Mode:       Layer0Visualizer,
				Visualizer: VisualizerConfig{Preset: "waves", Theme: "studio-mint", Resolution: Resolution1080p, Glow: true, Brightness: 100},
			},
			Segments: []TrackSegmentSpec{
				{Index: 0, StartSec: 0, SlotDuration: 0.06, LayerMode: LayerBackdrop},
			},
			MergedAudioPath: filepath.Join(tmp, "merged.m4a"),
			TempDir:         tmp,
			OutPath:         filepath.Join(tmp, "out.mp4"),
			TotalDuration:   0.06,
			GOOS:            "linux",
			Encoder:         &EncoderInfo{Name: "libx264", Args: []string{"-c:v", "libx264", "-crf", "18"}},
			Executor:        execFake,
		})
		if err != nil {
			t.Fatalf("RenderSegmented failed: %v", err)
		}
		pipeCalls := execFake.CallsFor("PipeFrames")
		streamCalls := execFake.CallsFor("Stream")
		if len(pipeCalls) != 1 || !strings.Contains(strings.Join(pipeCalls[0].Args, " "), "-f rawvideo") {
			t.Fatalf("expected 1 rawvideo PipeFrames call, got %+v", pipeCalls)
		}
		concatCalls := 0
		for _, c := range streamCalls {
			if strings.Contains(strings.Join(c.Args, " "), "-f concat") {
				concatCalls++
			}
		}
		if concatCalls != 1 {
			t.Fatalf("concatCalls=%d, want 1 (stream calls=%+v)", concatCalls, streamCalls)
		}
	})
}

func TestRenderVisualizerPreviewPNG(t *testing.T) {
	tmp := t.TempDir()
	outPNG := filepath.Join(tmp, "preview.png")
	err := RenderVisualizerPreviewPNG(context.Background(), PreviewOptions{
		IsLavfi:       true,
		OutPNGPath:    outPNG,
		OffsetSec:     3.0,
		TotalDuration: 30.0,
		Config: VisualizerConfig{
			Preset:     "bars",
			Theme:      "studio-mint",
			Resolution: Resolution1440p,
			Glow:       true,
			Brightness: 100,
		},
	}, nil)
	if err != nil {
		t.Fatalf("RenderVisualizerPreviewPNG failed: %v", err)
	}
	f, err := os.Open(outPNG)
	if err != nil {
		t.Fatalf("open PNG: %v", err)
	}
	defer func() { _ = f.Close() }()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatalf("decode PNG config: %v", err)
	}
	if cfg.Width != 2560 || cfg.Height != 1440 {
		t.Fatalf("PNG dimensions = %dx%d, want 2560x1440", cfg.Width, cfg.Height)
	}
}

func TestVisualizerRendererSubRectPlacement(t *testing.T) {
	cases := []struct {
		name     string
		preset   string
		position string
		size     string
	}{
		{"cqt bottom compact-bar", "cqt", "bottom", "compact-bar"},
		{"bars bottom-left small", "bars", "bottom-left", "small"},
		{"radial bottom-right custom", "radial", "bottom-right", "480x320"},
		{"ember top custom", "ember", "top", "800x240"},
	}

	af := syntheticAudioFrame(2.5)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := VisualizerConfig{
				Preset:     tc.preset,
				Theme:      "studio-mint",
				Resolution: Resolution1080p,
				Position:   tc.position,
				Size:       tc.size,
				Glow:       true,
				Brightness: 100,
			}
			r := newVisualizerRenderer(cfg, 1920, 1080)
			if !r.isSubRect {
				t.Fatalf("expected isSubRect=true for %s/%s", tc.position, tc.size)
			}
			img := r.RenderFrame(af)
			if img.Bounds().Dx() != 1920 || img.Bounds().Dy() != 1080 {
				t.Fatalf("frame size = %dx%d, want 1920x1080", img.Bounds().Dx(), img.Bounds().Dy())
			}
			// Verify bright visualizer pixels exist inside r.rect.
			brightInside := 0
			for y := r.rect.Y; y < r.rect.Y+r.rect.Height; y += 4 {
				for x := r.rect.X; x < r.rect.X+r.rect.Width; x += 4 {
					c := img.RGBAAt(x, y)
					if int(c.R)+int(c.G)+int(c.B) > 90 {
						brightInside++
					}
				}
			}
			if brightInside == 0 {
				t.Fatalf("expected rendered visualizer pixels inside rect %+v, found 0", r.rect)
			}
		})
	}
}

func BenchmarkRenderBars1080p(b *testing.B) {
	r := newVisualizerRenderer(DefaultVisualizerConfig(), 1920, 1080)
	af := syntheticAudioFrame(2.5)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = r.RenderFrame(af)
	}
}

func BenchmarkRenderBars4K(b *testing.B) {
	cfg := DefaultVisualizerConfig()
	cfg.Resolution = Resolution4K
	r := newVisualizerRenderer(cfg, 3840, 2160)
	af := syntheticAudioFrame(2.5)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = r.RenderFrame(af)
	}
}
