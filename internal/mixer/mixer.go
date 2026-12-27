package mixer

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/GCherry/ytmix/internal/audio"
	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
	"github.com/GCherry/ytmix/internal/subtitle"
)

// Track represents a single discovered .mp3 audio file, its probed duration in seconds,
// and its resolved Display Title.
type Track = probe.Track

// NamedTrackFile pairs a local .mp3 file path with its original display filename.
type NamedTrackFile = probe.NamedTrackFile

func prepareRun(ctx context.Context, plan MixPlan, lookPath func(string) (string, error), runner CommandRunner) (context.Context, MixPlan, time.Time, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ctx, plan, time.Time{}, err
	}

	start := time.Now()
	if plan.Path == "" {
		built, err := BuildPlan(PlanInput{
			Config:   plan.Config,
			LookPath: lookPath,
		})
		if err != nil {
			return ctx, plan, start, err
		}
		plan = built
	} else {
		if err := ValidateConfig(plan.Config, lookPath); err != nil {
			return ctx, plan, start, err
		}
	}

	if plan.Path == render.PathD && runner != nil && (!isExecRunners(runner, nil) || strings.EqualFold(strings.TrimSpace(plan.Config.Visualizer), "black")) {
		if err := plan.ValidateVisualizerFilters(ctx, runner, nil); err != nil {
			return ctx, plan, start, err
		}
	}
	if !plan.OutputsPrepared {
		preparedCfg, err := PrepareOutputTargets(plan.Config)
		if err != nil {
			return ctx, plan, start, err
		}
		plan.Config = preparedCfg
		plan.OutPath = preparedCfg.Out
		plan.TimestampsPath = preparedCfg.Timestamps
		plan.OutputsPrepared = true
	}
	return ctx, plan, start, nil
}

func toChapterTracks(tracks []Track) []subtitle.ChapterTrack {
	out := make([]subtitle.ChapterTrack, len(tracks))
	for i, tr := range tracks {
		out[i] = subtitle.ChapterTrack{
			Title:    tr.DisplayTitle,
			Duration: tr.Duration,
		}
	}
	return out
}

// Run executes the full 5-step ytmix Mix pipeline from plan.Config.AudioDir.
func Run(ctx context.Context, plan MixPlan, sink TelemetrySink, lookPath func(string) (string, error), runner CommandRunner, streamRunner StreamRunner) error {
	ctx, plan, start, err := prepareRun(ctx, plan, lookPath, runner)
	if err != nil {
		return err
	}
	cfg := plan.Config

	emitStep(sink, 1, 5, 4, -1, 0, fmt.Sprintf("Probing Tracks in %s...", cfg.AudioDir))
	var tracks []Track
	if cfg.Segmented {
		tracks, err = probe.ProbeTracksWithArt(ctx, cfg.AudioDir, cfg.Shuffle, nil, runner)
	} else {
		tracks, err = probe.ProbeTracks(ctx, cfg.AudioDir, cfg.Shuffle, nil, runner)
	}
	if err != nil {
		return err
	}
	return runPipeline(ctx, plan, tracks, cfg.Segmented, sink, start, runner, streamRunner)
}

// RunWithTracks executes the 5-step ytmix Mix pipeline using an explicit, caller-ordered Track slice.
func RunWithTracks(ctx context.Context, plan MixPlan, tracks []Track, sink TelemetrySink, lookPath func(string) (string, error), runner CommandRunner, streamRunner StreamRunner) error {
	ctx, plan, start, err := prepareRun(ctx, plan, lookPath, runner)
	if err != nil {
		return err
	}
	if len(tracks) < 1 {
		return errors.New("at least one .mp3 Track is required")
	}

	resolved := make([]Track, len(tracks))
	for i, tr := range tracks {
		if err := probe.ValidateTrackFile(tr.Path); err != nil {
			return fmt.Errorf("track %d: %w", i+1, err)
		}
		if strings.TrimSpace(tr.FileName) == "" {
			tr.FileName = filepath.Base(tr.Path)
		}
		if tr.Duration <= 0 || math.IsNaN(tr.Duration) || math.IsInf(tr.Duration, 0) {
			return fmt.Errorf("track %q must have a positive duration (got %v)", tr.FileName, tr.Duration)
		}
		if strings.TrimSpace(tr.DisplayTitle) == "" {
			tr.DisplayTitle = probe.ResolveDisplayTitle("", tr.FileName)
		}
		resolved[i] = tr
	}

	emitStep(sink, 1, 5, 4, -1, 0, fmt.Sprintf("Using %d selected Track(s)...", len(resolved)))
	return runPipeline(ctx, plan, resolved, false, sink, start, runner, streamRunner)
}

func runPipeline(ctx context.Context, plan MixPlan, tracks []Track, artProbed bool, sink TelemetrySink, start time.Time, runner CommandRunner, streamRunner StreamRunner) error {
	cfg := plan.Config
	tempDir, err := os.MkdirTemp("", "ytmix-*")
	if err != nil {
		return fmt.Errorf("create temp workspace: %w", err)
	}
	defer os.RemoveAll(tempDir)

	estCtx, err := buildEstimateContextWithOptions(ctx, cfg, tracks, estimateContextOpts{
		segmented: isSegmentedConfig(cfg),
		manifest:  plan.Manifest,
		artProbed: artProbed,
		runner:    runner,
	})
	if err != nil {
		return err
	}
	est, encPtr, calPath, cal := estCtx.est, estCtx.enc, estCtx.calPath, estCtx.cal
	bounds := computeStageBounds(est.Weights)

	step2Detail := fmt.Sprintf("Processing & merging %d Track(s) (normalize=%v, crossfade=%.2fs)...", len(tracks), cfg.Normalize, cfg.Crossfade)
	estCopy := est
	emitTelemetry(sink, TelemetryEvent{
		Kind:              EventStep,
		Step:              2,
		TotalSteps:        5,
		Progress:          bounds.step2Start,
		Message:           fmt.Sprintf("[2/5] %s", step2Detail),
		Detail:            step2Detail,
		RemainingSec:      est.PointSec,
		EstimatedTotalSec: est.PointSec,
		Estimate:          &estCopy,
	})
	audioStart := time.Now()
	tracker := &etaTracker{
		est:         est,
		mixDuration: est.MixDurationSec,
		audioStart:  audioStart,
	}
	var normDoneAt time.Time
	var onNormProgress func(completed, total int)
	normShare := 0.5
	if est.AudioSec > 0 {
		normShare = est.NormalizeSec / est.AudioSec
	}
	if !cfg.Normalize {
		normShare = 0
	}
	if cfg.Normalize {
		onNormProgress = func(completed, total int) {
			now := time.Now()
			if completed == total {
				normDoneAt = now
			}
			if sink == nil || total <= 0 {
				return
			}
			pct := min(bounds.step2Start+int(math.Round(float64(bounds.audioSpan)*normShare*(float64(completed)/float64(total)))), bounds.step3Start-1)
			rem := tracker.updateNormalize(completed, total, tracks, now)
			emitTelemetry(sink, TelemetryEvent{
				Kind:              EventProgress,
				Step:              2,
				TotalSteps:        5,
				Progress:          pct,
				Substage:          "normalize",
				TotalDurationSec:  est.MixDurationSec,
				RemainingSec:      rem,
				EstimatedTotalSec: est.PointSec,
			})
		}
	}

	var audioStream audio.StreamRunner
	if streamRunner != nil {
		audioStream = audio.StreamRunner(streamRunner)
	}
	var onMergeProgress func(audio.MergeProgress)
	if sink != nil && audioStream != nil {
		onMergeProgress = func(p audio.MergeProgress) {
			mergeFrac := 0.0
			if est.MixDurationSec > 0 && p.OutTimeSec > 0 {
				mergeFrac = clamp01(p.OutTimeSec / est.MixDurationSec)
			} else if p.Done {
				mergeFrac = 1.0
			}
			overallAudioFrac := normShare + (1.0-normShare)*mergeFrac
			pct := min(bounds.step2Start+int(math.Round(float64(bounds.audioSpan)*overallAudioFrac)), bounds.step3Start-1)
			rem := tracker.updateMerge(p)
			emitTelemetry(sink, TelemetryEvent{
				Kind:              EventProgress,
				Step:              2,
				TotalSteps:        5,
				Progress:          pct,
				Substage:          "merge_audio",
				OutTimeSec:        p.OutTimeSec,
				TotalDurationSec:  est.MixDurationSec,
				Speed:             p.Speed,
				RemainingSec:      rem,
				EstimatedTotalSec: est.PointSec,
			})
		}
	}

	mergedAudioPath, updatedTracks, err := audio.ProcessAndMergeWithStream(ctx, tracks, tempDir, cfg.Normalize, cfg.Crossfade, runner, audioStream, onNormProgress, onMergeProgress)
	if err != nil {
		return err
	}
	audioDoneAt := time.Now()
	var normElapsed, mergeElapsed float64
	if cfg.Normalize && !normDoneAt.IsZero() {
		normElapsed = normDoneAt.Sub(audioStart).Seconds()
		mergeElapsed = audioDoneAt.Sub(normDoneAt).Seconds()
	} else {
		mergeElapsed = audioDoneAt.Sub(audioStart).Seconds()
	}

	emitStep(sink, 3, 5, bounds.step3Start, math.Max(0, est.PointSec-time.Since(start).Seconds()), est.PointSec, fmt.Sprintf("Writing Chapter Timestamps to %s...", cfg.Timestamps))
	sched, err := subtitle.WriteChapters(cfg.Timestamps, toChapterTracks(updatedTracks), cfg.Crossfade)
	if err != nil {
		return err
	}

	var assPath string
	var layer0 render.Layer0Spec
	var segments []render.TrackSegmentSpec
	var transition render.TrackTransition

	bgDurationSec := estCtx.bgMeta.DurationSec
	if cfg.Segmented {
		// Preserve original .mp3 paths & embedded art metadata while adopting re-probed normalized durations.
		tracksForSegs := make([]Track, len(tracks))
		for i, tr := range tracks {
			if i < len(updatedTracks) {
				tr.Duration = updatedTracks[i].Duration
				if strings.TrimSpace(updatedTracks[i].DisplayTitle) != "" {
					tr.DisplayTitle = updatedTracks[i].DisplayTitle
				}
			}
			tracksForSegs[i] = tr
		}
		if cfg.OverlayTitles {
			emitStep(sink, 4, 5, bounds.step4Start, math.Max(0, est.PointSec-time.Since(start).Seconds()), est.PointSec, fmt.Sprintf("Preparing per-Track segments & Title Overlays (.ass) in %s...", tempDir))
		} else {
			emitStep(sink, 4, 5, bounds.step4Start, math.Max(0, est.PointSec-time.Since(start).Seconds()), est.PointSec, "Resolving per-Track segments (--overlay-titles=false).")
		}
		resolved, err := plan.ResolveSegments(ctx, tracksForSegs, ResolveSegmentsOptions{
			TempDir:   tempDir,
			ArtProbed: artProbed,
			Runner:    runner,
		})
		if err != nil {
			return err
		}
		layer0 = resolved.Layer0
		segments = resolved.Segments
		transition = resolved.Transition
	} else {
		if cfg.AnimateLoops && strings.TrimSpace(cfg.BG) != "" {
			if bgKind, _, kErr := render.ClassifyBackground(cfg.BG); kErr == nil && bgKind == render.BackgroundKindImage {
				audioForBG := ""
				if len(tracks) > 0 {
					audioForBG = tracks[0].Path
				}
				loopRes, animErr := animateStaticVisualForConfig(ctx, cfg, cfg.BG, audioForBG, 0, string(render.LayerFullscreen), tempDir, runner)
				if animErr != nil {
					return fmt.Errorf("animate Background Visual: %w", animErr)
				}
				cfg.BG = loopRes.CachedPath
				if loopRes.DurationSec > 0 {
					bgDurationSec = loopRes.DurationSec
				}
			}
		}
		if cfg.OverlayTitles {
			assPath = filepath.Join(tempDir, "titles.ass")
			emitStep(sink, 4, 5, bounds.step4Start, math.Max(0, est.PointSec-time.Since(start).Seconds()), est.PointSec, fmt.Sprintf("Generating Title Overlays (.ass) at %s...", assPath))
			topAlign := strings.TrimSpace(cfg.BG) == "" &&
				!strings.EqualFold(strings.TrimSpace(cfg.Visualizer), "black") &&
				render.VisualizerUsesTopTitleOverlay(cfg.VisualizerPosition, cfg.VisualizerSize)
			if err := subtitle.WriteASSWithOptions(assPath, sched.Cues, sched.TotalDuration, subtitle.ASSOptions{
				TitleDuration: cfg.TitleDuration,
				FontName:      cfg.FontName,
				DimTitles:     cfg.DimTitles,
				TopAlign:      topAlign,
			}); err != nil {
				return err
			}
		} else {
			emitStep(sink, 4, 5, bounds.step4Start, math.Max(0, est.PointSec-time.Since(start).Seconds()), est.PointSec, "Skipping Title Overlays (--overlay-titles=false).")
		}
	}

	emitStep(sink, 5, 5, bounds.step5Start, math.Max(0, est.VideoSec), est.PointSec, fmt.Sprintf("Rendering Mix video to %s...", cfg.Out))
	var renderStream render.StreamRunner
	if streamRunner != nil {
		renderStream = render.StreamRunner(streamRunner)
	}
	renderStart := time.Now()
	tracker.mixDuration = sched.TotalDuration
	tracker.renderStart = renderStart
	tracker.substageStart = renderStart
	var onRenderProgress render.ProgressFunc
	if sink != nil || sched.TotalDuration >= minCalibratedMixSec {
		onRenderProgress = func(u render.ProgressUpdate) {
			var rem float64
			if cfg.Segmented {
				rem = tracker.updateSegmented(u)
			} else {
				rem = tracker.update(u)
			}
			if sink == nil {
				return
			}
			pct := max(bounds.step5Start+int(math.Round(u.Fraction*float64(bounds.step5Span))), bounds.step5Start)
			if pct > 99 {
				pct = 99
			}
			emitTelemetry(sink, TelemetryEvent{
				Kind:              EventProgress,
				Step:              5,
				TotalSteps:        5,
				Progress:          pct,
				Substage:          u.Substage,
				OutTimeSec:        u.OutTimeSec,
				TotalDurationSec:  sched.TotalDuration,
				Speed:             u.Speed,
				RemainingSec:      rem,
				EstimatedTotalSec: est.PointSec,
			})
		}
	}

	var pipeRunner render.FramePipeRunner
	if isExecRunners(runner, streamRunner) {
		pipeRunner = render.ExecFramePipeRunner
	}

	var fontsDir string
	needsFonts := cfg.OverlayTitles
	if cfg.Segmented && !needsFonts {
		for _, seg := range segments {
			if seg.OverlayTitles {
				needsFonts = true
				break
			}
		}
	}
	if needsFonts {
		var fontErr error
		fontsDir, fontErr = subtitle.MaterializeBundledFonts(tempDir)
		if fontErr != nil {
			return fontErr
		}
	}

	var renderLabel string
	var uniformFPS int
	if cfg.Segmented {
		uniformFPS = render.ResolveSegmentedFPS(render.SegmentedRenderOptions{
			Layer0:   layer0,
			Segments: segments,
		})
		if err := render.RenderSegmented(ctx, render.SegmentedRenderOptions{
			Layer0:          layer0,
			Segments:        segments,
			MergedAudioPath: mergedAudioPath,
			TempDir:         tempDir,
			FontsDir:        fontsDir,
			OutPath:         cfg.Out,
			Transition:      transition,
			TotalDuration:   sched.TotalDuration,
			GOOS:            runtime.GOOS,
			Encoder:         encPtr,
			Runner:          runner,
			StreamRunner:    renderStream,
			PipeRunner:      pipeRunner,
			OnProgress:      onRenderProgress,
		}); err != nil {
			return err
		}
		tracker.renderWallSec = time.Since(renderStart).Seconds()
		renderLabel = "Segmented (Option A)"
	} else {
		pathKind, err := render.RenderWithOptions(ctx, render.RenderOptions{
			BGPath:          cfg.BG,
			BGDurationSec:   bgDurationSec,
			MergedAudioPath: mergedAudioPath,
			ASSPath:         assPath,
			FontsDir:        fontsDir,
			TempDir:         tempDir,
			OutPath:         cfg.Out,
			OverlayTitles:   cfg.OverlayTitles,
			TotalDuration:   sched.TotalDuration,
			GOOS:            runtime.GOOS,
			Visualizer:      cfg.VisualizerConfig(),
			Encoder:         encPtr,
			NormWeight:      est.Weights.PathANormSub,
			Runner:          runner,
			StreamRunner:    renderStream,
			PipeRunner:      pipeRunner,
			OnProgress:      onRenderProgress,
		})
		if err != nil {
			return err
		}
		if pathKind == render.PathA {
			if !tracker.muxStart.IsZero() {
				tracker.muxWallSec = time.Since(tracker.muxStart).Seconds()
			}
		} else {
			tracker.renderWallSec = time.Since(renderStart).Seconds()
		}
		renderLabel = string(pathKind)
	}
	if calPath != "" && sched.TotalDuration >= minCalibratedMixSec {
		hasArtCard := false
		for _, seg := range segments {
			if seg.LayerMode == render.LayerArtCard {
				hasArtCard = true
				break
			}
		}
		recordCalibrationResults(calPath, cal, cfg, est, sched.TotalDuration, normElapsed, mergeElapsed, tracker, layer0, uniformFPS, hasArtCard)
	}

	doneMsg := fmt.Sprintf("Done! Rendered %s via %s in %s (audio duration %.2fs, chapters: %s).",
		cfg.Out, renderLabel, time.Since(start).Round(time.Millisecond), sched.TotalDuration, cfg.Timestamps)
	emitTelemetry(sink, TelemetryEvent{
		Kind:              EventDone,
		Step:              5,
		TotalSteps:        5,
		Progress:          100,
		Message:           doneMsg,
		TotalDurationSec:  sched.TotalDuration,
		RemainingSec:      0,
		EstimatedTotalSec: est.PointSec,
	})
	return nil
}
