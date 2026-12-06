package mixer

import (
	"context"
	"errors"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/GCherry/ytmix/internal/audio"
	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
	"github.com/GCherry/ytmix/internal/subtitle"
)

var calibrationPathFn = DefaultCalibrationPath

// EstimateRequest configures shared Mix duration estimation across CLI, UI, MCP, and mixer.Run.
type EstimateRequest struct {
	Config             Config
	Tracks             []Track
	Path               render.Path
	BGMeta             *probe.BackgroundMeta
	EncoderName        string
	Segmented          bool
	Layer0             *render.Layer0Spec
	Segments           []render.SegmentEstimateInput
	ArtProbed          bool
	SkipFileValidation bool
	LookPath           func(string) (string, error)
	Runner             CommandRunner
}

// EstimateTracks computes a pre-render wall-time estimate using the shared Mix Estimator model
// and calibration cache without mutating files.
func EstimateTracks(ctx context.Context, req EstimateRequest) (render.MixEstimate, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(req.Tracks) < 1 {
		return render.MixEstimate{}, errors.New("at least one .mp3 Track is required")
	}

	cfg := req.Config
	if !req.SkipFileValidation {
		plan, err := BuildPlan(PlanInput{
			Config:   cfg,
			LookPath: req.LookPath,
		})
		if err != nil {
			return render.MixEstimate{}, err
		}
		cfg = plan.Config
		if req.Path == "" {
			req.Path = plan.Path
		}
		if plan.Path == render.PathD && req.Runner != nil && (!isExecRunners(req.Runner, nil) || strings.EqualFold(strings.TrimSpace(cfg.Visualizer), "black")) {
			if err := plan.ValidateVisualizerFilters(ctx, req.Runner, nil); err != nil {
				return render.MixEstimate{}, err
			}
		}
	}

	estCtx, err := buildEstimateContextWithOptions(ctx, cfg, req.Tracks, estimateContextOpts{
		pathOverride: req.Path,
		bgMeta:       req.BGMeta,
		encoderName:  req.EncoderName,
		segmented:    req.Segmented || isSegmentedConfig(cfg),
		layer0:       req.Layer0,
		segInputs:    req.Segments,
		artProbed:    req.ArtProbed,
		runner:       req.Runner,
	})
	if err != nil {
		return render.MixEstimate{}, err
	}
	return estCtx.est, nil
}

// EstimateConfig computes a pre-render wall-time estimate for plan and tracks without mutating files.
func EstimateConfig(
	ctx context.Context,
	plan MixPlan,
	tracks []Track,
	bgMeta *probe.BackgroundMeta,
	lookPath func(string) (string, error),
	runner CommandRunner,
) (render.MixEstimate, error) {
	return EstimateTracks(ctx, EstimateRequest{
		Config:   plan.Config,
		Path:     plan.Path,
		Tracks:   tracks,
		BGMeta:   bgMeta,
		LookPath: lookPath,
		Runner:   runner,
	})
}

type estimateContextOpts struct {
	pathOverride render.Path
	bgMeta       *probe.BackgroundMeta
	encoderName  string
	segmented    bool
	layer0       *render.Layer0Spec
	segInputs    []render.SegmentEstimateInput
	artProbed    bool
	runner       CommandRunner
}

type estimateContext struct {
	est     render.MixEstimate
	enc     *render.EncoderInfo
	bgMeta  probe.BackgroundMeta
	calPath string
	cal     map[string]render.CalibrationEntry
}

func buildEstimateContext(
	ctx context.Context,
	cfg Config,
	tracks []Track,
	bgMeta *probe.BackgroundMeta,
	artProbed bool,
	runner CommandRunner,
) (estimateContext, error) {
	return buildEstimateContextWithOptions(ctx, cfg, tracks, estimateContextOpts{
		bgMeta:    bgMeta,
		segmented: isSegmentedConfig(cfg),
		artProbed: artProbed,
		runner:    runner,
	})
}

func buildEstimateContextWithOptions(
	ctx context.Context,
	cfg Config,
	tracks []Track,
	opts estimateContextOpts,
) (estimateContext, error) {
	var totalAudioSec float64
	for _, tr := range tracks {
		totalAudioSec += tr.Duration
	}
	mixDurSec := totalAudioSec
	if len(tracks) > 0 {
		sched := subtitle.BuildChapterSchedule(toChapterTracks(tracks), cfg.Crossfade)
		mixDurSec = sched.TotalDuration
	}

	vizCfg := cfg.VisualizerConfig()
	calPathFn := calibrationPathFn
	calPath, _ := calPathFn()
	cal := LoadCalibration(calPath)

	if opts.segmented {
		var (
			layer0    render.Layer0Spec
			segInputs []render.SegmentEstimateInput
			segs      []render.TrackSegmentSpec
			err       error
		)
		if opts.layer0 != nil && len(opts.segInputs) > 0 {
			layer0 = *opts.layer0
			segInputs = opts.segInputs
		} else {
			layer0, segs, segInputs, _, err = resolveTrackSegmentsWithMeta(ctx, cfg, tracks, "", opts.artProbed, opts.runner)
			if err != nil {
				return estimateContext{}, err
			}
		}

		pathKind := opts.pathOverride
		if pathKind == "" {
			pathKind = render.PathD
			if layer0.Mode == render.Layer0Media {
				if p, err := render.SelectPath(layer0.BGPath, cfg.OverlayTitles); err == nil {
					pathKind = p
				}
			}
		}

		var resolvedBG probe.BackgroundMeta
		if opts.bgMeta != nil {
			resolvedBG = *opts.bgMeta
		} else if opts.runner != nil && layer0.Mode == render.Layer0Media && layer0.BGKind == render.BackgroundKindVideo {
			if probed, err := probe.ProbeBackgroundVisual(ctx, layer0.BGPath, opts.runner); err == nil {
				resolvedBG = probed
			}
		}

		var encPtr *render.EncoderInfo
		encName := strings.TrimSpace(opts.encoderName)
		if encName == "" {
			encName = "libx264"
			var uniformFPS int
			if len(segs) > 0 {
				uniformFPS = render.ResolveSegmentedFPS(render.SegmentedRenderOptions{
					Layer0:   layer0,
					Segments: segs,
				})
			} else {
				tmpSegs := make([]render.TrackSegmentSpec, len(segInputs))
				for i, si := range segInputs {
					tmpSegs[i] = render.TrackSegmentSpec{
						LayerMode:     si.LayerMode,
						MediaKind:     si.MediaKind,
						OverlayTitles: si.OverlayTitles,
					}
				}
				uniformFPS = render.ResolveSegmentedFPS(render.SegmentedRenderOptions{
					Layer0:   layer0,
					Segments: tmpSegs,
				})
			}
			if uniformFPS > 10 && opts.runner != nil {
				if layer0.Mode == render.Layer0Visualizer && layer0.Visualizer.Preset != "black" {
					enc := render.DetectPathDEncoder(ctx, runtime.GOOS, layer0.Visualizer.Resolution, opts.runner)
					encPtr = &enc
					encName = enc.Name
				} else {
					enc := render.DetectEncoder(ctx, runtime.GOOS, opts.runner)
					encPtr = &enc
					encName = enc.Name
				}
			}
		}

		est := render.EstimateMix(render.EstimateInput{
			Path:           pathKind,
			EncoderName:    encName,
			MixDurationSec: mixDurSec,
			TotalAudioSec:  totalAudioSec,
			TrackCount:     len(tracks),
			Normalize:      cfg.Normalize,
			Crossfade:      cfg.Crossfade,
			OverlayTitles:  cfg.OverlayTitles,
			Visualizer:     layer0.Visualizer,
			CPUCores:       runtime.NumCPU(),
			BG: render.BackgroundEstimateInput{
				DurationSec: resolvedBG.DurationSec,
				FPS:         resolvedBG.FPS,
				Width:       resolvedBG.Width,
				Height:      resolvedBG.Height,
				CodecName:   resolvedBG.CodecName,
				PixFmt:      resolvedBG.PixFmt,
			},
			Segmented: true,
			Layer0:    layer0,
			Segments:  segInputs,
		}, cal)
		return estimateContext{
			est:     est,
			enc:     encPtr,
			bgMeta:  resolvedBG,
			calPath: calPath,
			cal:     cal,
		}, nil
	}

	pathKind := opts.pathOverride
	if pathKind == "" {
		var err error
		pathKind, err = render.SelectPath(cfg.BG, cfg.OverlayTitles)
		if err != nil {
			pathKind = render.PathD
		}
	}

	var resolvedBG probe.BackgroundMeta
	if opts.bgMeta != nil {
		resolvedBG = *opts.bgMeta
	} else if opts.runner != nil && strings.TrimSpace(cfg.BG) != "" && (pathKind == render.PathA || pathKind == render.PathB) {
		if probed, err := probe.ProbeBackgroundVisual(ctx, cfg.BG, opts.runner); err == nil {
			resolvedBG = probed
		}
	}

	var encPtr *render.EncoderInfo
	encName := strings.TrimSpace(opts.encoderName)
	if encName == "" {
		encName = "libx264"
		switch pathKind {
		case render.PathB:
			if opts.runner != nil {
				enc := render.DetectEncoder(ctx, runtime.GOOS, opts.runner)
				encPtr = &enc
				encName = enc.Name
			}
		case render.PathD:
			preset := strings.ToLower(strings.TrimSpace(vizCfg.Preset))
			if preset == "" {
				preset = render.DefaultVisualizerPreset
			}
			if preset != "black" && opts.runner != nil {
				enc := render.DetectPathDEncoder(ctx, runtime.GOOS, vizCfg.Resolution, opts.runner)
				encPtr = &enc
				encName = enc.Name
			}
		}
	}

	est := render.EstimateMix(render.EstimateInput{
		Path:           pathKind,
		EncoderName:    encName,
		MixDurationSec: mixDurSec,
		TotalAudioSec:  totalAudioSec,
		TrackCount:     len(tracks),
		Normalize:      cfg.Normalize,
		Crossfade:      cfg.Crossfade,
		OverlayTitles:  cfg.OverlayTitles,
		Visualizer:     vizCfg,
		CPUCores:       runtime.NumCPU(),
		BG: render.BackgroundEstimateInput{
			DurationSec: resolvedBG.DurationSec,
			FPS:         resolvedBG.FPS,
			Width:       resolvedBG.Width,
			Height:      resolvedBG.Height,
			CodecName:   resolvedBG.CodecName,
			PixFmt:      resolvedBG.PixFmt,
		},
	}, cal)

	return estimateContext{
		est:     est,
		enc:     encPtr,
		bgMeta:  resolvedBG,
		calPath: calPath,
		cal:     cal,
	}, nil
}

// etaTracker unifies live Step 2 (normalize + merge) and Step 5 (single-pass + segmented)
// remaining-time estimation using observed FFmpeg throughput and minimal pre-render blend lag.
type etaTracker struct {
	est             render.MixEstimate
	mixDuration     float64
	audioStart      time.Time
	renderStart     time.Time
	muxStart        time.Time
	lastSubstage    string
	substageStart   time.Time
	lastSpeed       float64
	normLoopWallSec float64
	muxWallSec      float64
	renderWallSec   float64
}

func (t *etaTracker) updateNormalize(completed, total int, tracks []Track, now time.Time) float64 {
	if total <= 0 {
		return math.Max(0, t.est.PointSec)
	}
	var totalAudioSec float64
	for _, tr := range tracks {
		totalAudioSec += tr.Duration
	}
	frac := clamp01(float64(completed) / float64(total))
	if totalAudioSec <= 0 {
		return math.Max(0, t.est.NormalizeSec*(1.0-frac)+t.est.MergeSec+t.est.VideoSec)
	}
	completedAudioSec := totalAudioSec * frac
	preNormRem := math.Max(0, t.est.NormalizeSec*(1.0-frac))
	remNorm := preNormRem

	if !t.audioStart.IsZero() && completedAudioSec > 0 {
		elapsed := now.Sub(t.audioStart).Seconds()
		if elapsed > 0.2 {
			observedSpeed := completedAudioSec / elapsed
			liveNormRem := math.Max(0, (totalAudioSec-completedAudioSec)/observedSpeed)
			blend := clamp01(frac / 0.20)
			remNorm = (1.0-blend)*preNormRem + blend*liveNormRem
		}
	}
	return math.Max(0, remNorm+t.est.MergeSec+t.est.VideoSec)
}

func (t *etaTracker) updateMerge(p audio.MergeProgress) float64 {
	targetDur := t.mixDuration
	if targetDur <= 0 {
		targetDur = t.est.MixDurationSec
	}
	frac := 0.0
	if targetDur > 0 && p.OutTimeSec > 0 {
		frac = clamp01(p.OutTimeSec / targetDur)
	} else if p.Done {
		frac = 1.0
	}
	preMergeRem := math.Max(0, t.est.MergeSec*(1.0-frac))
	remMerge := preMergeRem
	if sp, ok := render.ParseFFmpegSpeed(p.Speed); ok && targetDur > 0 {
		liveMergeRem := math.Max(0, (targetDur-p.OutTimeSec)/sp)
		rampFloor := math.Min(3.0, math.Max(0.5, 0.02*targetDur))
		blend := clamp01(p.OutTimeSec / rampFloor)
		remMerge = (1.0-blend)*preMergeRem + blend*liveMergeRem
	}
	if p.Done {
		remMerge = 0
	}
	return math.Max(0, remMerge+t.est.VideoSec)
}

func (t *etaTracker) update(u render.ProgressUpdate) float64 {
	now := time.Now()
	if u.Substage != t.lastSubstage {
		if t.lastSubstage == "" && !t.renderStart.IsZero() {
			t.substageStart = t.renderStart
		} else if u.Substage == "mux" && !t.muxStart.IsZero() {
			t.substageStart = t.muxStart
		} else {
			t.substageStart = now
		}
		t.lastSubstage = u.Substage
		t.lastSpeed = 0
	}
	elapsedSub := now.Sub(t.substageStart).Seconds()
	switch u.Substage {
	case "norm_loop":
		t.normLoopWallSec = elapsedSub
		if u.Done {
			t.muxStart = now
		}
	case "mux":
		if !t.muxStart.IsZero() {
			elapsedSub = now.Sub(t.muxStart).Seconds()
		}
		t.muxWallSec = elapsedSub
	case "render":
		t.renderWallSec = elapsedSub
	}

	// FFmpeg -progress speed= is already a cumulative average from t=0; use a light
	// 0.75/0.25 filter without double-EMA lag so throughput changes converge within 2 ticks.
	if sp, ok := render.ParseFFmpegSpeed(u.Speed); ok {
		if t.lastSpeed <= 0 {
			t.lastSpeed = sp
		} else {
			t.lastSpeed = 0.75*sp + 0.25*t.lastSpeed
		}
	}

	targetDur := t.mixDuration
	preSubDur := t.est.VideoSec
	switch u.Substage {
	case "norm_loop":
		if t.est.LoopDurationSec > 0 {
			targetDur = t.est.LoopDurationSec
		} else {
			targetDur = 0
		}
		preSubDur = t.est.PathANormSec
	case "mux":
		preSubDur = t.est.PathAMuxSec
	}

	subFrac := 0.0
	if targetDur > 0 && u.OutTimeSec > 0 {
		subFrac = clamp01(u.OutTimeSec / targetDur)
	} else if u.Done {
		subFrac = 1
	}
	preRem := math.Max(0, preSubDur*(1.0-subFrac))

	rem := preRem
	if t.lastSpeed > 0 && targetDur > 0 {
		liveRem := math.Max(0, (targetDur-u.OutTimeSec)/t.lastSpeed)
		rampFloor := math.Min(3.0, math.Max(0.5, 0.02*targetDur))
		blend := clamp01(u.OutTimeSec / rampFloor)
		rem = (1.0-blend)*preRem + blend*liveRem
	}
	if u.Substage == "norm_loop" {
		rem += t.est.PathAMuxSec
	}
	if u.Done && u.Substage != "norm_loop" {
		rem = 0
	}
	return rem
}

func (t *etaTracker) updateSegmented(u render.ProgressUpdate) float64 {
	const segStageMaxFrac = 0.92
	now := time.Now()
	frac := clamp01(u.Fraction)
	targetDur := t.mixDuration
	if targetDur <= 0 {
		targetDur = t.est.MixDurationSec
	}
	estConcatSec := 0.15 + targetDur/500.0
	if u.Substage == "concat" {
		if u.Done {
			return 0
		}
		if sp, ok := render.ParseFFmpegSpeed(u.Speed); ok && targetDur > 0 {
			return math.Max(0, (targetDur-u.OutTimeSec)/sp)
		}
		concatFrac := clamp01((frac - segStageMaxFrac) / (1.0 - segStageMaxFrac))
		return math.Max(0, estConcatSec*(1.0-concatFrac))
	}

	segFrac := clamp01(frac / segStageMaxFrac)
	preSegSec := math.Max(0, t.est.VideoSec-estConcatSec)
	preRem := preSegSec*(1.0-segFrac) + estConcatSec
	if t.renderStart.IsZero() {
		return preRem
	}
	elapsed := now.Sub(t.renderStart).Seconds()
	t.renderWallSec = elapsed
	if elapsed <= 0.3 {
		return preRem
	}
	// Start blending live throughput once 2% of segment work completes, or after 5s with at least
	// 0.5% progress so very slow heavy renders adapt smoothly instead of freezing and jumping.
	// Combine both ramps monotonically so crossing segFrac == 0.02 never snaps back toward preRem.
	var blend float64
	if segFrac >= 0.02 {
		blend = math.Max(blend, clamp01((segFrac-0.02)/0.06))
	}
	if segFrac >= 0.005 && elapsed >= 5.0 {
		blend = math.Max(blend, clamp01((elapsed-5.0)/10.0))
	}
	if blend <= 0 {
		return preRem
	}
	liveRem := math.Max(0, elapsed*(1.0-segFrac)/segFrac) + estConcatSec
	return (1.0-blend)*preRem + blend*liveRem
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func recordCalibrationResults(
	calPath string,
	cal map[string]render.CalibrationEntry,
	cfg Config,
	est render.MixEstimate,
	mixDur float64,
	normElapsed float64,
	mergeElapsed float64,
	tracker *etaTracker,
	layer0 render.Layer0Spec,
	uniformFPS int,
	hasArtCard bool,
) {
	if calPath == "" || cal == nil || mixDur < minCalibratedMixSec {
		return
	}
	now := time.Now().UTC()
	changed := false
	if cfg.Normalize && normElapsed > 0.2 {
		audioWork := est.TotalAudioSec
		if audioWork <= 0 {
			audioWork = mixDur
		}
		if RecordObservedSpeed(cal, render.AudioCalibrationKey("loudnorm"), audioWork/normElapsed, mixDur, now) {
			changed = true
		}
	}
	if mergeElapsed > 0.2 {
		mergeKey := "concat"
		if cfg.Crossfade > 0 {
			mergeKey = "acrossfade"
		}
		if RecordObservedSpeed(cal, render.AudioCalibrationKey(mergeKey), mixDur/mergeElapsed, mixDur, now) {
			changed = true
		}
	}

	if cfg.Segmented {
		videoWork := est.VideoWorkSec
		if videoWork <= 0 {
			videoWork = mixDur
		}
		if tracker != nil && tracker.renderWallSec > 0.2 {
			bucket := render.SegmentedCalibrationBucketForSegments(layer0, uniformFPS, hasArtCard)
			if RecordObservedSpeed(cal, render.SegmentedCalibrationKey(est.EncoderName, bucket), videoWork/tracker.renderWallSec, mixDur, now) {
				changed = true
			}
		}
	} else {
		videoWork := est.VideoWorkSec
		if videoWork <= 0 {
			videoWork = mixDur
		}

		switch est.Path {
		case render.PathA:
			if est.PathANormWorkSec > 0 && tracker.normLoopWallSec > 0.05 {
				if RecordObservedSpeed(cal, render.CalibrationKey(render.PathA, "norm_loop", render.Resolution1080p), est.PathANormWorkSec/tracker.normLoopWallSec, mixDur, now) {
					changed = true
				}
			}
			if tracker.muxWallSec > 0.05 {
				if RecordObservedSpeed(cal, render.CalibrationKey(render.PathA, "mux", render.Resolution1080p), mixDur/tracker.muxWallSec, mixDur, now) {
					changed = true
				}
			}
		case render.PathB:
			if tracker.renderWallSec > 0.2 {
				if RecordObservedSpeed(cal, render.CalibrationKey(render.PathB, est.EncoderName, render.Resolution1080p), videoWork/tracker.renderWallSec, mixDur, now) {
					changed = true
				}
			}
		case render.PathC:
			if tracker.renderWallSec > 0.2 {
				tag := "2fps"
				if cfg.OverlayTitles {
					tag = "10fps"
				}
				if RecordObservedSpeed(cal, render.CalibrationKey(render.PathC, "libx264", tag), videoWork/tracker.renderWallSec, mixDur, now) {
					changed = true
				}
			}
		case render.PathD:
			if tracker.renderWallSec > 0.2 {
				if strings.EqualFold(strings.TrimSpace(cfg.Visualizer), "black") {
					encKey := "black-2fps"
					if cfg.OverlayTitles {
						encKey = "black-10fps"
					}
					if RecordObservedSpeed(cal, render.CalibrationKey(render.PathD, encKey, cfg.VisualizerResolution), videoWork/tracker.renderWallSec, mixDur, now) {
						changed = true
					}
				} else {
					key := render.PathDCalibrationKey(est.EncoderName, cfg.Visualizer, cfg.VisualizerGlow, cfg.VisualizerResolution)
					if RecordObservedSpeed(cal, key, videoWork/tracker.renderWallSec, mixDur, now) {
						changed = true
					}
				}
			}
		}
	}

	if changed {
		_ = SaveCalibration(calPath, cal)
	}
}
