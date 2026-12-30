package mixer

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GCherry/ytmix/internal/audio"
	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
)

func TestCalibrationV1ToV2MigrationAndSegmentedRecording(t *testing.T) {
	tmp := t.TempDir()
	calPath := filepath.Join(tmp, "calibration.json")

	v1Payload, err := json.Marshal(map[string]any{
		"version": 1,
		"entries": map[string]render.CalibrationEntry{
			"audio|loudnorm":                    {Speed: 40.0, Samples: 3},
			"Path A|norm_loop|1080p":            {Speed: 8.0, Samples: 2},
			"Path B|h264_nvenc|1080p":           {Speed: 14.0, Samples: 2},
			"Path C|libx264|2fps":               {Speed: 90.0, Samples: 2},
			"Path D|black-2fps|1080p":           {Speed: 150.0, Samples: 2},
			"Path D|h264_nvenc|1080p":           {Speed: 15.0, Samples: 5}, // obsolete v1 filtergraph bucket
			"Path D|libx264|4k":                 {Speed: 4.0, Samples: 3},  // obsolete v1 filtergraph bucket
			"Path D|libx264|1080p|bars|glow=on": {Speed: 22.0, Samples: 2}, // already granular
		},
	})
	if err != nil {
		t.Fatalf("marshal v1 payload: %v", err)
	}
	if err := os.WriteFile(calPath, v1Payload, 0600); err != nil {
		t.Fatalf("write v1 file: %v", err)
	}

	loaded := LoadCalibration(calPath)
	if _, ok := loaded["Path D|h264_nvenc|1080p"]; ok {
		t.Fatal("expected obsolete v1 Path D|h264_nvenc|1080p bucket to be dropped on load")
	}
	if _, ok := loaded["Path D|libx264|4k"]; ok {
		t.Fatal("expected obsolete v1 Path D|libx264|4k bucket to be dropped on load")
	}
	for _, keep := range []string{
		"audio|loudnorm",
		"Path A|norm_loop|1080p",
		"Path B|h264_nvenc|1080p",
		"Path C|libx264|2fps",
		"Path D|black-2fps|1080p",
		"Path D|libx264|1080p|bars|glow=on",
	} {
		if _, ok := loaded[keep]; !ok {
			t.Fatalf("expected %q to survive v1->v2 migration", keep)
		}
	}

	// Verify v2 -> v3 migration drops stale Segmented|* buckets while preserving valid Path A-D & audio entries.
	v2Path := filepath.Join(tmp, "calibration-v2.json")
	v2Payload, err := json.Marshal(map[string]any{
		"version": 2,
		"entries": map[string]render.CalibrationEntry{
			"audio|loudnorm":                                 {Speed: 40.0, Samples: 3},
			"Path D|libx264|1080p|bars|glow=on":              {Speed: 22.0, Samples: 2},
			"Segmented|h264_nvenc|viz-1440p-3dscope-glow=on": {Speed: 18.0, Samples: 2},
		},
	})
	if err != nil {
		t.Fatalf("marshal v2 payload: %v", err)
	}
	if err := os.WriteFile(v2Path, v2Payload, 0600); err != nil {
		t.Fatalf("write v2 file: %v", err)
	}
	loadedV2 := LoadCalibration(v2Path)
	if _, ok := loadedV2["Segmented|h264_nvenc|viz-1440p-3dscope-glow=on"]; ok {
		t.Fatal("expected stale v2 Segmented|* bucket to be dropped on v2->v3 migration")
	}
	if _, ok := loadedV2["Path D|libx264|1080p|bars|glow=on"]; !ok {
		t.Fatal("expected valid Path D entry to survive v2->v3 migration")
	}

	// Verify segmented calibration recording (including Art Card bucket isolation).
	layer0 := render.Layer0Spec{
		Mode: render.Layer0Visualizer,
		Visualizer: render.VisualizerConfig{
			Preset:     "night-fog",
			Resolution: render.Resolution1080p,
			Glow:       true,
		},
	}
	estSeg := render.MixEstimate{
		Path:         render.PathD,
		EncoderName:  "h264_nvenc",
		VideoWorkSec: 400,
	}
	recordCalibrationResults(
		calPath,
		loaded,
		Config{Segmented: true},
		estSeg,
		600,
		0,
		2.0,
		&etaTracker{renderWallSec: 20.0},
		layer0,
		30,
		true,
	)
	segKey := render.SegmentedCalibrationKey("h264_nvenc", render.SegmentedCalibrationBucketForSegments(layer0, 30, true))
	if got := loaded[segKey].Speed; math.Abs(got-20.0) > 1e-6 {
		t.Fatalf("segmented speed = %v, want 20.0 (key=%q)", got, segKey)
	}

	// Verify SaveCalibration writes version 3.
	rawSaved, err := os.ReadFile(calPath)
	if err != nil {
		t.Fatalf("read saved calibration: %v", err)
	}
	var disk calibrationDisk
	if err := json.Unmarshal(rawSaved, &disk); err != nil {
		t.Fatalf("unmarshal saved calibration: %v", err)
	}
	if disk.Version != 3 {
		t.Fatalf("saved schema version = %d, want 3", disk.Version)
	}
}

func TestETATrackerStep2AndStep5Convergence(t *testing.T) {
	t.Run("Step 2 normalize projects from observed track throughput", func(t *testing.T) {
		tr := &etaTracker{
			est: render.MixEstimate{
				NormalizeSec: 20.0,
				MergeSec:     10.0,
				VideoSec:     60.0,
				PointSec:     90.0,
			},
			mixDuration: 600,
			audioStart:  time.Now().Add(-20 * time.Second),
		}
		tracks := []Track{
			{Duration: 300},
			{Duration: 300},
		}
		// 1 of 2 tracks (300s of 600s) took 20s (15x), so remaining normalize is ~20s + 10s merge + 60s video = ~90s.
		// Contrast with 1 track taking 40s (7.5x): remaining normalize ~40s + 10s + 60s = ~110s.
		trSlow := *tr
		trSlow.audioStart = time.Now().Add(-40 * time.Second)
		remFast := tr.updateNormalize(1, 2, tracks, time.Now())
		remSlow := trSlow.updateNormalize(1, 2, tracks, time.Now())
		if remSlow <= remFast+15.0 {
			t.Fatalf("expected slower observed normalize throughput to increase remaining ETA (fast=%.1fs, slow=%.1fs)", remFast, remSlow)
		}
	})

	t.Run("Step 2 merge uses -progress speed and adds VideoSec", func(t *testing.T) {
		tr := &etaTracker{
			est: render.MixEstimate{
				MergeSec:       12.0,
				VideoSec:       45.0,
				MixDurationSec: 600.0,
			},
			mixDuration: 600.0,
		}
		// At 60s out of 600s at 10x speed -> remaining merge = 540/10 = 54s, plus 45s video = 99s.
		rem := tr.updateMerge(audio.MergeProgress{OutTimeSec: 60.0, Speed: "10.0x"})
		if math.Abs(rem-99.0) > 1.5 {
			t.Fatalf("merge ETA = %.2fs, want ~99.0s", rem)
		}
		remDone := tr.updateMerge(audio.MergeProgress{OutTimeSec: 600.0, Speed: "10.0x", Done: true})
		if math.Abs(remDone-45.0) > 0.1 {
			t.Fatalf("merge Done ETA = %.2fs, want 45.0s (VideoSec)", remDone)
		}
	})

	t.Run("Step 5 single-pass converges quickly without double-EMA lag", func(t *testing.T) {
		tr := &etaTracker{
			est:           render.MixEstimate{VideoSec: 40.0}, // wrong 15x prior on 600s mix
			mixDuration:   600.0,
			renderStart:   time.Now().Add(-20 * time.Second),
			substageStart: time.Now().Add(-20 * time.Second),
		}
		// After just 4s of output at real 5.0x cumulative speed -> (600-4)/5 = 119.2s (rampFloor=3.0s -> 100% live).
		rem := tr.update(render.ProgressUpdate{Substage: "render", OutTimeSec: 4.0, Speed: "5.0x"})
		if math.Abs(rem-119.2) > 1.0 {
			t.Fatalf("single-pass ETA after 4s = %.2fs, want ~119.2s (not anchored to 40s prior)", rem)
		}
	})

	t.Run("Step 5 segmented adapts live ETA across segment and concat phases", func(t *testing.T) {
		tr := &etaTracker{
			est:         render.MixEstimate{VideoSec: 60.0, MixDurationSec: 600.0},
			mixDuration: 600.0,
			renderStart: time.Now().Add(-30 * time.Second),
		}
		// Fraction=0.46 is 50% of the 0.92 segment phase in 30s elapsed -> ~30s seg remaining + ~1.35s concat = ~31.35s.
		remMid := tr.updateSegmented(render.ProgressUpdate{Substage: "segment_0000", Fraction: 0.46})
		if math.Abs(remMid-31.35) > 2.0 {
			t.Fatalf("segmented mid-phase ETA = %.2fs, want ~31.35s", remMid)
		}
		// At the end of segment rendering (Fraction=0.92), remaining time should be ~concat (~1.35s), NOT 8% of elapsed.
		remEndSeg := tr.updateSegmented(render.ProgressUpdate{Substage: "segment_0003", Fraction: 0.92})
		if remEndSeg > 3.0 {
			t.Fatalf("segmented end-of-segments ETA = %.2fs, want ~1.35s (concat only)", remEndSeg)
		}
		// During concat substage with speed=300x and 300s/600s done -> 1.0s remaining.
		remConcat := tr.updateSegmented(render.ProgressUpdate{Substage: "concat", Fraction: 0.96, OutTimeSec: 300.0, Speed: "300.0x"})
		if math.Abs(remConcat-1.0) > 0.2 {
			t.Fatalf("segmented concat ETA = %.2fs, want ~1.0s", remConcat)
		}
		if remDone := tr.updateSegmented(render.ProgressUpdate{Substage: "concat", Fraction: 1.0, Done: true}); remDone != 0 {
			t.Fatalf("segmented concat done ETA = %.2fs, want 0", remDone)
		}
	})

	t.Run("Step 5 segmented begins blending early for slow heavy renders before 2% progress", func(t *testing.T) {
		tr := &etaTracker{
			est:         render.MixEstimate{VideoSec: 600.0, MixDurationSec: 485.0},
			mixDuration: 485.0,
			renderStart: time.Now().Add(-15 * time.Second),
		}
		// 1% of segment work (Fraction = 0.0092) after 15s elapsed -> liveRem ~ 1485s; blend = 1.0 at elapsed=15s.
		remSlow := tr.updateSegmented(render.ProgressUpdate{Substage: "segment_0000", Fraction: 0.0092})
		if remSlow < 1200.0 {
			t.Fatalf("expected slow segmented render to adapt toward live throughput (~1485s) before 2%% progress, got %.2fs", remSlow)
		}
		// Crossing segFrac == 0.02 (Fraction = 0.0184) at elapsed=20s must stay on live throughput (~980s), not snap back to preRem (~588s).
		trCross := &etaTracker{
			est:         render.MixEstimate{VideoSec: 600.0, MixDurationSec: 485.0},
			mixDuration: 485.0,
			renderStart: time.Now().Add(-20 * time.Second),
		}
		remAt2Pct := trCross.updateSegmented(render.ProgressUpdate{Substage: "segment_0000", Fraction: 0.0184})
		if remAt2Pct < 900.0 {
			t.Fatalf("expected crossing segFrac==0.02 at elapsed=20s to stay on live ETA (~980s), not snap back to preRem, got %.2fs", remAt2Pct)
		}
	})
}

func TestEstimateTracksSharedEntrypoint(t *testing.T) {
	est, err := EstimateTracks(context.Background(), EstimateRequest{
		Config: Config{
			Crossfade:            1.0,
			Normalize:            true,
			OverlayTitles:        true,
			Visualizer:           "bars",
			VisualizerTheme:      "studio-mint",
			VisualizerResolution: render.Resolution1080p,
			VisualizerGlow:       true,
		},
		Tracks: []Track{
			{Duration: 180, DisplayTitle: "One"},
			{Duration: 240, DisplayTitle: "Two"},
		},
		BGMeta:             &probe.BackgroundMeta{},
		EncoderName:        "h264_nvenc",
		SkipFileValidation: true,
	})
	if err != nil {
		t.Fatalf("EstimateTracks failed: %v", err)
	}
	if est.Path != render.PathD || est.EncoderName != "h264_nvenc" || est.PointSec <= 0 {
		t.Fatalf("unexpected EstimateTracks result: %+v", est)
	}
}

func TestEncoderCacheResolutionKeyingAndConcurrency(t *testing.T) {
	var probes atomic.Int32
	ex := &render.FakeMediaExecutor{
		RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			probes.Add(1)
			joined := strings.Join(args, " ")
			if strings.Contains(joined, "-q:v 80") {
				return nil, errors.New("intel mac: -q:v unsupported")
			}
			return nil, nil
		},
	}

	cache := NewEncoderCache(context.Background(), "darwin")

	// Sequential calls across resolutions must each return ADR-0003 resolution-scaled VideoToolbox bitrates.
	wantBitrates := []struct {
		res     string
		bitrate string
	}{
		{render.Resolution1080p, "16000k"},
		{render.Resolution1440p, "24000k"},
		{render.Resolution4K, "36000k"},
	}
	for _, tc := range wantBitrates {
		info := cache.DetectPathDEncoder(context.Background(), tc.res, ex)
		if info.Name != "h264_videotoolbox" {
			t.Fatalf("res=%s: encoder=%q, want h264_videotoolbox", tc.res, info.Name)
		}
		if !slices.Contains(info.Args, tc.bitrate) {
			t.Fatalf("res=%s: args=%v missing bitrate %s", tc.res, info.Args, tc.bitrate)
		}
		// Mutating returned Args must not corrupt cached entry.
		info.Args[0] = "MUTATED"
		again := cache.DetectPathDEncoder(context.Background(), tc.res, ex)
		if again.Args[0] == "MUTATED" {
			t.Fatalf("res=%s: cached Args slice was not cloned", tc.res)
		}
	}
	// Each resolution probes twice (-q:v 80 failure + plain videotoolbox success) = 6 total calls.
	if got := probes.Load(); got != 6 {
		t.Fatalf("expected 6 probe calls across 3 resolutions, got %d", got)
	}

	// Concurrent callers on a fresh cache coalesce per resolution key (1 probe pair per key).
	probes.Store(0)
	raceCache := NewEncoderCache(context.Background(), "darwin")
	var wg sync.WaitGroup
	for range 8 {
		for _, tc := range wantBitrates {
			wg.Add(1)
			go func(res, bitrate string) {
				defer wg.Done()
				info := raceCache.DetectPathDEncoder(context.Background(), res, ex)
				if !slices.Contains(info.Args, bitrate) {
					t.Errorf("concurrent res=%s: args=%v missing bitrate %s", res, info.Args, bitrate)
				}
			}(tc.res, tc.bitrate)
		}
	}
	wg.Wait()
	if got := probes.Load(); got != 6 {
		t.Fatalf("expected coalesced concurrent calls to run 6 probes total, got %d", got)
	}

	// Cancelled context must not poison cache.
	probes.Store(0)
	cancelCache := &EncoderCache{
		goos:     "darwin",
		cached:   make(map[string]render.EncoderInfo, 4),
		inFlight: make(map[string]*encoderProbeCall, 4),
	}
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	gotCancelled := cancelCache.DetectPathDEncoder(cancelledCtx, render.Resolution4K, ex)
	if gotCancelled.Name != "libx264" {
		t.Fatalf("expected libx264 on cancelled ctx, got %q", gotCancelled.Name)
	}
	gotHealthy := cancelCache.DetectPathDEncoder(context.Background(), render.Resolution4K, ex)
	if gotHealthy.Name != "h264_videotoolbox" || !slices.Contains(gotHealthy.Args, "36000k") {
		t.Fatalf("expected cancelled probe not to poison cache, got %+v", gotHealthy)
	}
	// Cancelled waiter unblocks immediately on ctx.Done() without waiting for a slow in-flight probe.
	releaseProbe := make(chan struct{})
	probeStarted := make(chan struct{})
	waiterCache := NewEncoderCache(context.Background(), "darwin")
	slowEx := &render.FakeMediaExecutor{
		RunFunc: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			select {
			case <-probeStarted:
			default:
				close(probeStarted)
			}
			<-releaseProbe
			return nil, nil
		},
	}
	var leaderWG sync.WaitGroup
	leaderWG.Add(1)
	go func() {
		defer leaderWG.Done()
		_ = waiterCache.DetectPathDEncoder(context.Background(), render.Resolution4K, slowEx)
	}()
	<-probeStarted
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	cancelWaiter()
	gotWaiter := waiterCache.DetectPathDEncoder(waiterCtx, render.Resolution4K, slowEx)
	if gotWaiter.Name != "libx264" {
		t.Fatalf("expected cancelled in-flight waiter to return libx264 immediately, got %q", gotWaiter.Name)
	}
	close(releaseProbe)
	leaderWG.Wait()
}

func TestMixPlanEstimateDeepenedSeam(t *testing.T) {
	okLookPath := func(bin string) (string, error) { return "/usr/bin/" + bin, nil }
	tmp := t.TempDir()
	coverPNG := filepath.Join(tmp, "cover.png")
	loopMP4 := filepath.Join(tmp, "backdrop_loop.mp4")
	for _, p := range []string{coverPNG, loopMP4} {
		if err := os.WriteFile(p, []byte("media"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	tracks := []Track{
		{Duration: 120, DisplayTitle: "One"},
		{Duration: 180, DisplayTitle: "Two"},
	}

	var bgProbed int
	var hwEncProbed bool
	ex := &render.FakeMediaExecutor{
		RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
			joined := strings.Join(args, " ")
			if name == "ffprobe" {
				bgProbed++
				return []byte(`{"format":{"duration":"6.0"},"streams":[{"codec_type":"video","codec_name":"h264","width":1920,"height":1080,"avg_frame_rate":"30/1"}]}`), nil
			}
			if name == "ffmpeg" && strings.Contains(joined, "h264_") {
				hwEncProbed = true
				return nil, errors.New("no hwaccel")
			}
			return nil, nil
		},
	}

	t.Run("SkipFileCheck true still probes real video Background Visual when BGMeta is nil", func(t *testing.T) {
		bgProbed = 0
		planA, err := BuildPlan(PlanInput{Config: Config{BG: loopMP4, OverlayTitles: false}, LookPath: okLookPath})
		if err != nil {
			t.Fatal(err)
		}
		estCtx, err := estimateWithPlan(context.Background(), planA, tracks, EstimateOptions{
			SkipFileCheck:        true,
			SkipFilterValidation: true,
			Executor:             ex,
		})
		if err != nil {
			t.Fatal(err)
		}
		if bgProbed != 1 || estCtx.bgMeta.DurationSec != 6.0 || estCtx.est.LoopDurationSec != 6.0 || estCtx.est.LoopCycles != 50 || estCtx.est.PathANormWorkSec <= 0 {
			t.Fatalf("expected SkipFileCheck=true (mixer.runPipeline path) to still ffprobe video BG: bgProbed=%d bgMeta=%+v est=%+v", bgProbed, estCtx.bgMeta, estCtx.est)
		}

		// Segmented video Layer 0 must also still probe when SkipFileCheck is true and BGMeta is nil.
		bgProbed = 0
		planSegVideo, err := BuildPlan(PlanInput{Config: Config{BG: loopMP4, Segmented: true}, LookPath: okLookPath})
		if err != nil {
			t.Fatal(err)
		}
		segCtx, err := estimateWithPlan(context.Background(), planSegVideo, tracks, EstimateOptions{
			SkipFileCheck:        true,
			SkipFilterValidation: true,
			Executor:             ex,
		})
		if err != nil {
			t.Fatal(err)
		}
		if bgProbed != 1 || segCtx.bgMeta.DurationSec != 6.0 {
			t.Fatalf("expected segmented SkipFileCheck=true to still ffprobe video BG: bgProbed=%d bgMeta=%+v", bgProbed, segCtx.bgMeta)
		}

		// Explicit Layer0Black must not be overridden by BackdropLoopPath when Visualizer is empty.
		if backdropLoopAppliesToPlan(Config{}, render.Layer0Black, loopMP4, true) {
			t.Fatal("expected backdropLoopAppliesToPlan to return false for Layer0Black")
		}
	})

	t.Run("Backdrop Seamless Loop upgrades Path C to Path A/B and probes loop mp4", func(t *testing.T) {
		planC, err := BuildPlan(PlanInput{Config: Config{BG: coverPNG, OverlayTitles: false}, LookPath: okLookPath})
		if err != nil {
			t.Fatal(err)
		}
		if planC.Path != render.PathC {
			t.Fatalf("want Path C before backdrop loop, got %q", planC.Path)
		}
		bgProbed = 0
		estA, err := planC.Estimate(context.Background(), tracks, EstimateOptions{
			BackdropLoopPath:   loopMP4,
			BackdropLoopActive: true,
			LookPath:           okLookPath,
			Executor:           ex,
		})
		if err != nil {
			t.Fatal(err)
		}
		if estA.Path != render.PathA || bgProbed != 1 || estA.LoopDurationSec != 6.0 || estA.LoopFPS != 30 {
			t.Fatalf("unexpected Backdrop Loop Path A estimate: est=%+v bgProbed=%d", estA, bgProbed)
		}

		planCTitles, err := BuildPlan(PlanInput{Config: Config{BG: coverPNG, OverlayTitles: true}, LookPath: okLookPath})
		if err != nil {
			t.Fatal(err)
		}
		estB, err := planCTitles.Estimate(context.Background(), tracks, EstimateOptions{
			BackdropLoopPath:   loopMP4,
			BackdropLoopActive: true,
			LookPath:           okLookPath,
			Executor:           ex,
		})
		if err != nil {
			t.Fatal(err)
		}
		if estB.Path != render.PathB {
			t.Fatalf("expected Path B when OverlayTitles + BackdropLoopActive, got %+v", estB)
		}
	})

	t.Run("Backdrop Seamless Loop promotes segmented Layer 0 to 30 fps video", func(t *testing.T) {
		planSeg, err := BuildPlan(PlanInput{Config: Config{BG: coverPNG, Segmented: true}, LookPath: okLookPath})
		if err != nil {
			t.Fatal(err)
		}
		estStatic, err := planSeg.Estimate(context.Background(), tracks, EstimateOptions{
			SkipFileCheck: true,
			LookPath:      okLookPath,
			Executor:      ex,
		})
		if err != nil {
			t.Fatal(err)
		}
		estLoop, err := planSeg.Estimate(context.Background(), tracks, EstimateOptions{
			BackdropLoopPath:   loopMP4,
			BackdropLoopActive: true,
			LookPath:           okLookPath,
			Executor:           ex,
		})
		if err != nil {
			t.Fatal(err)
		}
		if estLoop.Path != render.PathA || estLoop.VideoSec <= estStatic.VideoSec*1.5 {
			t.Fatalf("expected segmented backdrop loop Path A video estimate (%.2fs) >> static (%.2fs)", estLoop.VideoSec, estStatic.VideoSec)
		}
	})

	t.Run("BeatReactive promotes segmented Mix to 30 fps and triggers encoder probe", func(t *testing.T) {
		hwEncProbed = false
		planStatic, err := BuildPlan(PlanInput{Config: Config{BG: coverPNG, Segmented: true}, LookPath: okLookPath})
		if err != nil {
			t.Fatal(err)
		}
		estStatic, err := planStatic.Estimate(context.Background(), tracks, EstimateOptions{SkipFileCheck: true, LookPath: okLookPath, Executor: ex})
		if err != nil {
			t.Fatal(err)
		}
		planBeat, err := BuildPlan(PlanInput{Config: Config{BG: coverPNG, BeatReactive: true}, LookPath: okLookPath})
		if err != nil {
			t.Fatal(err)
		}
		estBeat, err := planBeat.Estimate(context.Background(), tracks, EstimateOptions{SkipFileCheck: true, LookPath: okLookPath, Executor: ex})
		if err != nil {
			t.Fatal(err)
		}
		if !estBeat.Segmented || !hwEncProbed || estBeat.VideoSec <= estStatic.VideoSec*1.5 {
			t.Fatalf("expected BeatReactive segmented 30fps + encoder probe: estBeat=%+v estStatic=%+v hwEncProbed=%v", estBeat, estStatic, hwEncProbed)
		}
	})

	t.Run("AnimateLoops upgrades non-segmented Path C to Path A/B without probing static image", func(t *testing.T) {
		bgProbed = 0
		planAnim, err := BuildPlan(PlanInput{Config: Config{BG: coverPNG, AnimateLoops: true}, LookPath: okLookPath})
		if err != nil {
			t.Fatal(err)
		}
		estAnim, err := planAnim.Estimate(context.Background(), tracks, EstimateOptions{LookPath: okLookPath, Executor: ex})
		if err != nil {
			t.Fatal(err)
		}
		if estAnim.Path != render.PathA || bgProbed != 0 {
			t.Fatalf("expected AnimateLoops Path C -> Path A without probing png, got est=%+v bgProbed=%d", estAnim, bgProbed)
		}
	})
}
