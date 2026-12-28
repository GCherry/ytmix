package render

import (
	"math"
	"testing"
)

func TestParseFFmpegSpeed(t *testing.T) {
	cases := []struct {
		in     string
		want   float64
		wantOK bool
	}{
		{"2.45x", 2.45, true},
		{" 1.44e+03x ", 1440, true},
		{"0.85X", 0.85, true},
		{"N/A", 0, false},
		{"", 0, false},
		{"0x", 0, false},
		{"-1.2x", 0, false},
		{"NaNx", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseFFmpegSpeed(tc.in)
		if ok != tc.wantOK || (ok && math.Abs(got-tc.want) > 1e-6) {
			t.Errorf("ParseFFmpegSpeed(%q) = (%v, %v), want (%v, %v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestEstimateMix(t *testing.T) {
	t.Run("Path A long Mix shifts weight to Step 2 audio and computes loop cycles", func(t *testing.T) {
		est := EstimateMix(EstimateInput{
			Path:           PathA,
			EncoderName:    "libx264",
			MixDurationSec: 3600,
			TotalAudioSec:  3610,
			TrackCount:     10,
			Normalize:      true,
			Crossfade:      1,
			CPUCores:       8,
			BG: BackgroundEstimateInput{
				DurationSec: 12,
				FPS:         30,
				Width:       1920,
				Height:      1080,
			},
		}, nil)

		if est.AudioSec <= est.VideoSec {
			t.Fatalf("expected Path A 60m Mix audio (%v) > video (%v)", est.AudioSec, est.VideoSec)
		}
		if est.LoopCycles != 300 {
			t.Fatalf("LoopCycles = %d, want 300", est.LoopCycles)
		}
		if est.Weights.Audio <= 0.75 {
			t.Fatalf("expected Audio weight > 0.75 on Path A 60m Mix, got %v", est.Weights.Audio)
		}
		if est.LowSec >= est.PointSec || est.PointSec >= est.HighSec {
			t.Fatalf("expected Low < Point < High, got %+v", est)
		}
	})

	t.Run("Path B scales linearly with Background Visual FPS", func(t *testing.T) {
		est30 := EstimateMix(EstimateInput{
			Path:           PathB,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     4,
			OverlayTitles:  true,
			CPUCores:       8,
			BG:             BackgroundEstimateInput{DurationSec: 10, FPS: 30, Width: 1920, Height: 1080},
		}, nil)
		est60 := EstimateMix(EstimateInput{
			Path:           PathB,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     4,
			OverlayTitles:  true,
			CPUCores:       8,
			BG:             BackgroundEstimateInput{DurationSec: 10, FPS: 60, Width: 1920, Height: 1080},
		}, nil)
		if est60.VideoSec <= est30.VideoSec*1.7 {
			t.Fatalf("expected 60fps Path B video (%v) to be ~2x 30fps (%v)", est60.VideoSec, est30.VideoSec)
		}
	})

	t.Run("Path C 10fps overlay is slower than 2fps stillimage", func(t *testing.T) {
		est2 := EstimateMix(EstimateInput{
			Path:           PathC,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     3,
			OverlayTitles:  false,
			CPUCores:       8,
		}, nil)
		est10 := EstimateMix(EstimateInput{
			Path:           PathC,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     3,
			OverlayTitles:  true,
			CPUCores:       8,
		}, nil)
		if est10.VideoSec <= est2.VideoSec*1.8 {
			t.Fatalf("expected Path C 10fps (%v) significantly slower than 2fps (%v)", est10.VideoSec, est2.VideoSec)
		}
	})

	t.Run("Path D scales with resolution and black preset stays fast", func(t *testing.T) {
		estBlack := EstimateMix(EstimateInput{
			Path:           PathD,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     3,
			CPUCores:       8,
			Visualizer:     VisualizerConfig{Preset: "black", Resolution: Resolution1080p},
		}, nil)
		est1080 := EstimateMix(EstimateInput{
			Path:           PathD,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     3,
			CPUCores:       8,
			Visualizer:     VisualizerConfig{Preset: "bars", Resolution: Resolution1080p, Glow: true},
		}, nil)
		est4K := EstimateMix(EstimateInput{
			Path:           PathD,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     3,
			CPUCores:       8,
			Visualizer:     VisualizerConfig{Preset: "bars", Resolution: Resolution4K, Glow: true},
		}, nil)
		if est1080.VideoSec <= estBlack.VideoSec*3 {
			t.Fatalf("expected reactive Path D (%v) much slower than black (%v)", est1080.VideoSec, estBlack.VideoSec)
		}
		if est4K.VideoSec <= est1080.VideoSec*2.5 {
			t.Fatalf("expected 4K Path D (%v) much slower than 1080p (%v)", est4K.VideoSec, est1080.VideoSec)
		}
	})

	t.Run("calibrated speeds tighten confidence bounds and shift PointSec", func(t *testing.T) {
		cal := map[string]CalibrationEntry{
			CalibrationKey(PathB, "libx264", Resolution1080p): {Speed: 5.0, Samples: 3},
		}
		uncal := EstimateMix(EstimateInput{
			Path:           PathB,
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     2,
			OverlayTitles:  true,
			CPUCores:       8,
			BG:             BackgroundEstimateInput{DurationSec: 10, FPS: 30, Width: 1920, Height: 1080},
		}, nil)
		withCal := EstimateMix(EstimateInput{
			Path:           PathB,
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     2,
			OverlayTitles:  true,
			CPUCores:       8,
			BG:             BackgroundEstimateInput{DurationSec: 10, FPS: 30, Width: 1920, Height: 1080},
		}, cal)

		if !withCal.Calibrated || uncal.Calibrated {
			t.Fatalf("expected calibrated flags (uncal=%v, withCal=%v)", uncal.Calibrated, withCal.Calibrated)
		}
		if withCal.VideoSec <= uncal.VideoSec {
			t.Fatalf("expected slower calibrated speed (5x) to raise VideoSec (%v > %v)", withCal.VideoSec, uncal.VideoSec)
		}
		uncalSpread := (uncal.HighSec - uncal.LowSec) / uncal.PointSec
		calSpread := (withCal.HighSec - withCal.LowSec) / withCal.PointSec
		if calSpread >= uncalSpread {
			t.Fatalf("expected narrower spread when calibrated (%v < %v)", calSpread, uncalSpread)
		}
	})

	t.Run("CalibrationKey separates PathC 2fps vs 10fps and PathD black tiers", func(t *testing.T) {
		k2 := CalibrationKey(PathC, "libx264", "2fps")
		k10 := CalibrationKey(PathC, "libx264", "10fps")
		if k2 == k10 {
			t.Fatalf("PathC keys collided: %q == %q", k2, k10)
		}
		b2 := CalibrationKey(PathD, "black-2fps", Resolution1080p)
		b10 := CalibrationKey(PathD, "black-10fps", Resolution1080p)
		if b2 == b10 {
			t.Fatalf("PathD black keys collided: %q == %q", b2, b10)
		}
	})

	t.Run("PathB 60fps, PathD 4K, and PathA norm_loop+mux converge without double-counting", func(t *testing.T) {
		inB := EstimateInput{
			Path:           PathB,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     2,
			OverlayTitles:  true,
			CPUCores:       8,
			BG:             BackgroundEstimateInput{DurationSec: 10, FPS: 60, Width: 1920, Height: 1080},
		}
		preB := EstimateMix(inB, nil)
		observedWallB := 120.0 // 5.0x realtime -> normalized work speed = VideoWorkSec / 120 = 10.0
		calB := map[string]CalibrationEntry{
			CalibrationKey(PathB, "libx264", Resolution1080p): {Speed: preB.VideoWorkSec / observedWallB, Samples: 2},
		}
		postB := EstimateMix(inB, calB)
		if !postB.Calibrated || math.Abs(postB.VideoSec-observedWallB) > 1.0 {
			t.Fatalf("PathB 60fps converged VideoSec=%v, want ~%v (calibrated=%v)", postB.VideoSec, observedWallB, postB.Calibrated)
		}

		inD := EstimateInput{
			Path:           PathD,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     2,
			CPUCores:       8,
			Visualizer:     VisualizerConfig{Preset: "bars", Resolution: Resolution4K, Glow: true},
		}
		preD := EstimateMix(inD, nil)
		observedWallD := 300.0
		calD := map[string]CalibrationEntry{
			PathDCalibrationKey("libx264", "bars", true, Resolution4K): {Speed: preD.VideoWorkSec / observedWallD, Samples: 2},
		}
		postD := EstimateMix(inD, calD)
		if !postD.Calibrated || math.Abs(postD.VideoSec-observedWallD) > 1.0 {
			t.Fatalf("PathD 4K converged VideoSec=%v, want ~%v (calibrated=%v)", postD.VideoSec, observedWallD, postD.Calibrated)
		}

		inA := EstimateInput{
			Path:           PathA,
			EncoderName:    "libx264",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     2,
			CPUCores:       8,
			BG:             BackgroundEstimateInput{DurationSec: 12, FPS: 30, Width: 1920, Height: 1080},
		}
		calA := map[string]CalibrationEntry{
			CalibrationKey(PathA, "norm_loop", Resolution1080p): {Speed: 8.0, Samples: 2},
			CalibrationKey(PathA, "mux", Resolution1080p):       {Speed: 600.0, Samples: 2},
		}
		postA := EstimateMix(inA, calA)
		if !postA.Calibrated {
			t.Fatalf("expected PathA to be Calibrated=true when norm_loop and mux both have >=2 samples")
		}
	})

	t.Run("PathDCalibrationKey isolates presets and glow while coupling hardware priors to CPU cores", func(t *testing.T) {
		kBarsGlow := PathDCalibrationKey("h264_nvenc", "bars", true, Resolution1080p)
		kBarsNoGlow := PathDCalibrationKey("h264_nvenc", "bars", false, Resolution1080p)
		kFogGlow := PathDCalibrationKey("h264_nvenc", "night-fog", true, Resolution1080p)
		if kBarsGlow == kBarsNoGlow || kBarsGlow == kFogGlow {
			t.Fatalf("expected distinct PathD keys, got %q, %q, %q", kBarsGlow, kBarsNoGlow, kFogGlow)
		}

		cal := map[string]CalibrationEntry{
			kFogGlow: {Speed: 4.0, Samples: 3},
		}
		estBars := EstimateMix(EstimateInput{
			Path:           PathD,
			EncoderName:    "h264_nvenc",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     2,
			CPUCores:       8,
			Visualizer:     VisualizerConfig{Preset: "bars", Resolution: Resolution1080p, Glow: true},
		}, cal)
		if estBars.Calibrated {
			t.Fatalf("expected night-fog calibration not to poison bars preset")
		}

		est2Core := EstimateMix(EstimateInput{
			Path:           PathD,
			EncoderName:    "h264_nvenc",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     2,
			CPUCores:       2,
			Visualizer:     VisualizerConfig{Preset: "bars", Resolution: Resolution1080p, Glow: true},
		}, nil)
		est16Core := EstimateMix(EstimateInput{
			Path:           PathD,
			EncoderName:    "h264_nvenc",
			MixDurationSec: 600,
			TotalAudioSec:  600,
			TrackCount:     2,
			CPUCores:       16,
			Visualizer:     VisualizerConfig{Preset: "bars", Resolution: Resolution1080p, Glow: true},
		}, nil)
		if est2Core.VideoSec <= est16Core.VideoSec*1.5 {
			t.Fatalf("expected hardware-encoded PathD to scale with CPU cores (2-core=%v, 16-core=%v)", est2Core.VideoSec, est16Core.VideoSec)
		}
	})

	t.Run("Segmented estimation uses LPT parallel makespan rather than naive serial sum", func(t *testing.T) {
		est1 := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     1,
			CPUCores:       8, // 4 workers
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Visualizer, Visualizer: VisualizerConfig{Preset: "bars", Resolution: Resolution1080p, Glow: true}},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 300, LayerMode: LayerBackdrop},
			},
		}, nil)

		est4Equal := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 1200,
			TotalAudioSec:  1200,
			TrackCount:     4,
			CPUCores:       8, // 4 workers
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Visualizer, Visualizer: VisualizerConfig{Preset: "bars", Resolution: Resolution1080p, Glow: true}},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 300, LayerMode: LayerBackdrop},
				{SlotDurationSec: 300, LayerMode: LayerBackdrop},
				{SlotDurationSec: 300, LayerMode: LayerBackdrop},
				{SlotDurationSec: 300, LayerMode: LayerBackdrop},
			},
		}, nil)

		// 4 equal 300s segments on 4 workers should take ~1.36x of 1 segment (NOT 4x serial!).
		if est4Equal.VideoSec >= est1.VideoSec*1.8 {
			t.Fatalf("expected 4 parallel segments (%v) << 4x single segment (%v)", est4Equal.VideoSec, est1.VideoSec)
		}

		// Skewed tracks (one 900s + three 100s) should be dominated by the 900s segment rather than total/4.
		estSkewed := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 1200,
			TotalAudioSec:  1200,
			TrackCount:     4,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Visualizer, Visualizer: VisualizerConfig{Preset: "bars", Resolution: Resolution1080p, Glow: true}},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 900, LayerMode: LayerBackdrop},
				{SlotDurationSec: 100, LayerMode: LayerBackdrop},
				{SlotDurationSec: 100, LayerMode: LayerBackdrop},
				{SlotDurationSec: 100, LayerMode: LayerBackdrop},
			},
		}, nil)
		if estSkewed.VideoSec <= est4Equal.VideoSec*1.8 {
			t.Fatalf("expected skewed 900s+3x100s (%v) >> balanced 4x300s (%v)", estSkewed.VideoSec, est4Equal.VideoSec)
		}

		// Layer0Media video backdrop inherits in.BG 4K/60fps weight on backdrop segments and keeps bucket at 1080p.
		l0Video := Layer0Spec{
			Mode:       Layer0Media,
			BGKind:     BackgroundKindVideo,
			Visualizer: VisualizerConfig{Resolution: Resolution4K}, // should be ignored for Layer0Media
		}
		if gotBucket := SegmentedCalibrationBucket(l0Video, 30); gotBucket != "video-1080p" {
			t.Fatalf("SegmentedCalibrationBucket(Layer0Media) = %q, want video-1080p", gotBucket)
		}
		estL0HD := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     1,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         l0Video,
			BG:             BackgroundEstimateInput{FPS: 30, Width: 1920, Height: 1080},
			Segments:       []SegmentEstimateInput{{SlotDurationSec: 300, LayerMode: LayerBackdrop}},
		}, nil)
		estL04K60 := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     1,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         l0Video,
			BG:             BackgroundEstimateInput{FPS: 60, Width: 3840, Height: 2160},
			Segments:       []SegmentEstimateInput{{SlotDurationSec: 300, LayerMode: LayerBackdrop}},
		}, nil)
		if estL04K60.VideoSec <= estL0HD.VideoSec*2.0 {
			t.Fatalf("expected 4K 60fps Layer0 video backdrop (%v) > 2x 1080p 30fps (%v)", estL04K60.VideoSec, estL0HD.VideoSec)
		}
	})

	t.Run("Segmented estimation sums per-segment render estimates and respects uniform FPS", func(t *testing.T) {
		estStill2 := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     2,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Black},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 150, LayerMode: LayerFullscreen, MediaKind: BackgroundKindImage},
				{SlotDurationSec: 150, LayerMode: LayerBackdrop},
			},
		}, nil)

		estStill10 := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     2,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Black},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 150, LayerMode: LayerFullscreen, MediaKind: BackgroundKindImage, OverlayTitles: true},
				{SlotDurationSec: 150, LayerMode: LayerBackdrop},
			},
		}, nil)

		estReactiveViz := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     2,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Visualizer, Visualizer: VisualizerConfig{Preset: "bars", Resolution: Resolution1080p, Glow: true}},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 150, LayerMode: LayerArtCard, MediaKind: BackgroundKindImage},
				{SlotDurationSec: 150, LayerMode: LayerBackdrop},
			},
		}, nil)

		estReactiveViz4K := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     2,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Visualizer, Visualizer: VisualizerConfig{Preset: "bars", Resolution: Resolution4K, Glow: true}},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 150, LayerMode: LayerArtCard, MediaKind: BackgroundKindImage},
				{SlotDurationSec: 150, LayerMode: LayerBackdrop},
			},
		}, nil)

		if estStill10.VideoSec <= estStill2.VideoSec*1.5 {
			t.Fatalf("expected 10fps segmented (%v) slower than 2fps segmented (%v)", estStill10.VideoSec, estStill2.VideoSec)
		}
		if estReactiveViz.VideoSec <= estStill10.VideoSec*2.0 {
			t.Fatalf("expected reactive visualizer segmented (%v) slower than 10fps still (%v)", estReactiveViz.VideoSec, estStill10.VideoSec)
		}
		if estReactiveViz4K.VideoSec <= estReactiveViz.VideoSec*2.5 {
			t.Fatalf("expected 4K segmented (%v) slower than 1080p segmented (%v)", estReactiveViz4K.VideoSec, estReactiveViz.VideoSec)
		}
		if estReactiveViz.LoopCycles != 0 {
			t.Fatalf("expected LoopCycles=0 in segmented mode, got %d", estReactiveViz.LoopCycles)
		}
		if estReactiveViz.LowSec >= estReactiveViz.PointSec || estReactiveViz.PointSec >= estReactiveViz.HighSec {
			t.Fatalf("expected Low < Point < High, got %+v", estReactiveViz)
		}
	})

	t.Run("Segmented estimation scales proportionally with summed segment durations and supports calibration", func(t *testing.T) {
		in := EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 200,
			TotalAudioSec:  200,
			TrackCount:     2,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Media, BGKind: BackgroundKindVideo},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 100, LayerMode: LayerArtCard, MediaKind: BackgroundKindImage},
				{SlotDurationSec: 100, LayerMode: LayerBackdrop},
			},
		}
		inDouble := in
		inDouble.MixDurationSec = 400
		inDouble.TotalAudioSec = 400
		inDouble.Segments = []SegmentEstimateInput{
			{SlotDurationSec: 200, LayerMode: LayerArtCard, MediaKind: BackgroundKindImage},
			{SlotDurationSec: 200, LayerMode: LayerBackdrop},
		}

		est1 := EstimateMix(in, nil)
		est2 := EstimateMix(inDouble, nil)
		if est2.VideoSec <= est1.VideoSec*1.8 || est2.VideoSec >= est1.VideoSec*2.1 {
			t.Fatalf("expected doubled segment durations to ~2x VideoSec (est1=%v, est2=%v)", est1.VideoSec, est2.VideoSec)
		}

		cal := map[string]CalibrationEntry{
			CalibrationKey(PathB, "libx264", Resolution1080p): {Speed: 6.0, Samples: 3},
		}
		estCal := EstimateMix(in, cal)
		if !estCal.Calibrated {
			t.Fatalf("expected Calibrated=true when PathB key has >=2 samples")
		}
		if estCal.VideoSec <= est1.VideoSec {
			t.Fatalf("expected slower calibrated speed (6x) to raise VideoSec (%v > %v)", estCal.VideoSec, est1.VideoSec)
		}
	})

	t.Run("Layer0Black honors Visualizer.Resolution 4k in segmented estimation", func(t *testing.T) {
		est1080 := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     1,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Black, Visualizer: VisualizerConfig{Preset: "black", Resolution: Resolution1080p}},
			Segments:       []SegmentEstimateInput{{SlotDurationSec: 300, LayerMode: LayerBackdrop}},
		}, nil)
		est4K := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     1,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Black, Visualizer: VisualizerConfig{Preset: "black", Resolution: Resolution4K}},
			Segments:       []SegmentEstimateInput{{SlotDurationSec: 300, LayerMode: LayerBackdrop}},
		}, nil)
		if est4K.VideoSec <= est1080.VideoSec {
			t.Fatalf("expected 4K Layer0Black estimate (%v) > 1080p (%v)", est4K.VideoSec, est1080.VideoSec)
		}
	})

	t.Run("Segmented 3dscope 1440p Art Card avoids PathD calibration poisoning and reflects heavy compositing cost", func(t *testing.T) {
		in := EstimateInput{
			Path:           PathD,
			EncoderName:    "libx264",
			MixDurationSec: 485.09,
			TotalAudioSec:  485.09,
			TrackCount:     3,
			CPUCores:       8,
			Segmented:      true,
			Layer0: Layer0Spec{
				Mode: Layer0Visualizer,
				Visualizer: VisualizerConfig{
					Preset:     "3dscope",
					Resolution: Resolution1440p,
					Glow:       true,
				},
			},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 162.0, LayerMode: LayerArtCard, MediaKind: BackgroundKindImage},
				{SlotDurationSec: 161.5, LayerMode: LayerBackdrop},
				{SlotDurationSec: 161.59, LayerMode: LayerBackdrop},
			},
		}
		// Poisoning check: a fast single-pass Path D calibration entry must NOT affect segmented visualizer estimation.
		poisonCal := map[string]CalibrationEntry{
			PathDCalibrationKey("libx264", "3dscope", true, Resolution1440p): {Speed: 24.0, Samples: 5},
		}
		estUncal := EstimateMix(in, nil)
		estWithPathDCal := EstimateMix(in, poisonCal)
		if !estUncal.Segmented {
			t.Fatal("expected MixEstimate.Segmented=true")
		}
		if estWithPathDCal.Calibrated {
			t.Fatal("expected single-pass PathD calibration not to mark segmented visualizer as calibrated")
		}
		if math.Abs(estUncal.VideoSec-estWithPathDCal.VideoSec) > 1e-6 {
			t.Fatalf("single-pass PathD calibration leaked into segmented estimate: uncal=%v withPathDCal=%v", estUncal.VideoSec, estWithPathDCal.VideoSec)
		}
		// Must predict realistic multi-minute render time (not ~39s).
		if estUncal.VideoSec < 600.0 {
			t.Fatalf("expected segmented 1440p 3dscope + Art Card VideoSec >= 600s, got %.1fs", estUncal.VideoSec)
		}

		// Art Card bucket must be isolated from backdrop-only bucket.
		bCard := SegmentedCalibrationBucketForSegments(in.Layer0, 30, true)
		bBackdrop := SegmentedCalibrationBucketForSegments(in.Layer0, 30, false)
		if bCard == bBackdrop {
			t.Fatalf("expected distinct Art Card vs backdrop buckets, got %q", bCard)
		}
	})

	t.Run("Sub-1.0x single-sample calibration converges rapidly via geometric blend", func(t *testing.T) {
		in := EstimateInput{
			Path:           PathD,
			EncoderName:    "libx264",
			MixDurationSec: 485.0,
			TotalAudioSec:  485.0,
			TrackCount:     3,
			CPUCores:       8,
			Segmented:      true,
			Layer0: Layer0Spec{
				Mode: Layer0Visualizer,
				Visualizer: VisualizerConfig{
					Preset:     "3dscope",
					Resolution: Resolution1440p,
					Glow:       true,
				},
			},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 162.0, LayerMode: LayerArtCard, MediaKind: BackgroundKindImage},
				{SlotDurationSec: 161.5, LayerMode: LayerBackdrop},
				{SlotDurationSec: 161.5, LayerMode: LayerBackdrop},
			},
		}
		pre := EstimateMix(in, nil)
		observedWall := 1742.0 // 29m 2s
		obsWorkSpeed := pre.VideoWorkSec / observedWall
		key := SegmentedCalibrationKey("libx264", SegmentedCalibrationBucketForSegments(in.Layer0, 30, true))

		// Sample 1: should converge close to observedWall (within 25%) rather than staying dragged toward prior.
		post1 := EstimateMix(in, map[string]CalibrationEntry{
			key: {Speed: obsWorkSpeed, Samples: 1},
		})
		if post1.Calibrated {
			t.Fatal("expected single sample to keep Calibrated=false")
		}
		if math.Abs(post1.VideoSec-observedWall)/observedWall > 0.25 {
			t.Fatalf("1-sample calibrated VideoSec=%.1fs too far from observed %.1fs", post1.VideoSec, observedWall)
		}

		// Sample 2: exact convergence and Calibrated=true.
		post2 := EstimateMix(in, map[string]CalibrationEntry{
			key: {Speed: obsWorkSpeed, Samples: 2},
		})
		if !post2.Calibrated || math.Abs(post2.VideoSec-observedWall) > 3.0 {
			t.Fatalf("2-sample calibrated VideoSec=%.1fs (calibrated=%v), want ~%.1fs", post2.VideoSec, post2.Calibrated, observedWall)
		}
	})

	t.Run("Video Background Visual segmented Art Card scales above backdrop-only video", func(t *testing.T) {
		l0Video := Layer0Spec{Mode: Layer0Media, BGKind: BackgroundKindVideo}
		estBackdrop := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     2,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         l0Video,
			BG:             BackgroundEstimateInput{FPS: 30, Width: 2560, Height: 1440},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 150, LayerMode: LayerBackdrop},
				{SlotDurationSec: 150, LayerMode: LayerBackdrop},
			},
		}, nil)
		estArtCard := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 300,
			TotalAudioSec:  300,
			TrackCount:     2,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         l0Video,
			BG:             BackgroundEstimateInput{FPS: 30, Width: 2560, Height: 1440},
			Segments: []SegmentEstimateInput{
				{SlotDurationSec: 150, LayerMode: LayerArtCard, MediaKind: BackgroundKindImage},
				{SlotDurationSec: 150, LayerMode: LayerArtCard, MediaKind: BackgroundKindImage},
			},
		}, nil)
		if estArtCard.VideoSec <= estBackdrop.VideoSec*1.4 {
			t.Fatalf("expected video BG Art Card (%v) significantly slower than backdrop-only (%v)", estArtCard.VideoSec, estBackdrop.VideoSec)
		}
	})

	t.Run("ResolveSegmentedEstimateFPS and EstimateUsesReactiveVisualizer match ResolveSegmentedFPS for BeatReactive and per-Track visualizers", func(t *testing.T) {
		barsViz := VisualizerConfig{Preset: "bars", Resolution: Resolution1080p}
		blackViz := VisualizerConfig{Preset: "black", Resolution: Resolution1080p}
		cases := []struct {
			name        string
			layer0      Layer0Spec
			segEst      []SegmentEstimateInput
			segSpec     []TrackSegmentSpec
			wantFPS     int
			wantReactVz bool
		}{
			{
				name:    "static image with per-Track BeatReactive promotes to 30 fps",
				layer0:  Layer0Spec{Mode: Layer0Black},
				segEst:  []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerFullscreen, MediaKind: BackgroundKindImage, BeatReactive: true}},
				segSpec: []TrackSegmentSpec{{SlotDuration: 120, LayerMode: LayerFullscreen, MediaKind: BackgroundKindImage, BeatReactive: true}},
				wantFPS: 30,
			},
			{
				name:    "Layer0 BeatReactive promotes backdrop segments to 30 fps",
				layer0:  Layer0Spec{Mode: Layer0Media, BGKind: BackgroundKindImage, BeatReactive: true},
				segEst:  []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerBackdrop}},
				segSpec: []TrackSegmentSpec{{SlotDuration: 120, LayerMode: LayerBackdrop}},
				wantFPS: 30,
			},
			{
				name:        "static mix with per-Track Visualizer struct promotes to 30 fps reactive",
				layer0:      Layer0Spec{Mode: Layer0Black},
				segEst:      []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerBackdrop, Visualizer: &barsViz}},
				segSpec:     []TrackSegmentSpec{{SlotDuration: 120, LayerMode: LayerBackdrop, Visualizer: &barsViz}},
				wantFPS:     30,
				wantReactVz: true,
			},
			{
				name:        "static mix with per-Track HasReactiveViz flag promotes to 30 fps reactive",
				layer0:      Layer0Spec{Mode: Layer0Black},
				segEst:      []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerBackdrop, HasReactiveViz: true}},
				segSpec:     []TrackSegmentSpec{{SlotDuration: 120, LayerMode: LayerBackdrop, Visualizer: &barsViz}},
				wantFPS:     30,
				wantReactVz: true,
			},
			{
				name:    "per-Track black visualizer stays at 2 fps without titles",
				layer0:  Layer0Spec{Mode: Layer0Black},
				segEst:  []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerBackdrop, Visualizer: &blackViz}},
				segSpec: []TrackSegmentSpec{{SlotDuration: 120, LayerMode: LayerBackdrop, Visualizer: &blackViz}},
				wantFPS: 2,
			},
			{
				name:    "per-Track black visualizer with titles stays at 10 fps",
				layer0:  Layer0Spec{Mode: Layer0Black},
				segEst:  []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerBackdrop, Visualizer: &blackViz, OverlayTitles: true}},
				segSpec: []TrackSegmentSpec{{SlotDuration: 120, LayerMode: LayerBackdrop, Visualizer: &blackViz, OverlayTitles: true}},
				wantFPS: 10,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				estIn := EstimateInput{
					EncoderName:    "libx264",
					MixDurationSec: 120,
					TotalAudioSec:  120,
					TrackCount:     1,
					CPUCores:       8,
					Segmented:      true,
					Layer0:         tc.layer0,
					Segments:       tc.segEst,
				}
				gotEstFPS := ResolveSegmentedEstimateFPS(estIn)
				gotRenFPS := ResolveSegmentedFPS(SegmentedRenderOptions{Layer0: tc.layer0, Segments: tc.segSpec})
				if gotEstFPS != tc.wantFPS || gotRenFPS != tc.wantFPS {
					t.Fatalf("FPS mismatch: est=%d render=%d want=%d", gotEstFPS, gotRenFPS, tc.wantFPS)
				}
				if got, want := EstimateUsesReactiveVisualizer(estIn), SegmentedUsesReactiveVisualizer(tc.layer0, tc.segSpec); got != tc.wantReactVz || want != tc.wantReactVz {
					t.Fatalf("reactive viz mismatch: est=%v render=%v want=%v", got, want, tc.wantReactVz)
				}
			})
		}

		// Verify VideoSec reflects the 30 fps beat-reactive and per-Track visualizer bump over 2 fps static.
		baseEst := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 120,
			TotalAudioSec:  120,
			TrackCount:     1,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Black},
			Segments:       []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerFullscreen, MediaKind: BackgroundKindImage}},
		}, nil)
		beatEst := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 120,
			TotalAudioSec:  120,
			TrackCount:     1,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Black},
			Segments:       []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerFullscreen, MediaKind: BackgroundKindImage, BeatReactive: true}},
		}, nil)
		vizEst := EstimateMix(EstimateInput{
			EncoderName:    "libx264",
			MixDurationSec: 120,
			TotalAudioSec:  120,
			TrackCount:     1,
			CPUCores:       8,
			Segmented:      true,
			Layer0:         Layer0Spec{Mode: Layer0Black},
			Segments:       []SegmentEstimateInput{{SlotDurationSec: 120, LayerMode: LayerBackdrop, Visualizer: &barsViz}},
		}, nil)
		if beatEst.VideoSec <= baseEst.VideoSec*1.5 {
			t.Fatalf("expected beat-reactive VideoSec (%.2f) >> static 2fps (%.2f)", beatEst.VideoSec, baseEst.VideoSec)
		}
		if vizEst.VideoSec <= beatEst.VideoSec {
			t.Fatalf("expected per-Track reactive visualizer VideoSec (%.2f) > beat-reactive static (%.2f)", vizEst.VideoSec, beatEst.VideoSec)
		}
	})
}
