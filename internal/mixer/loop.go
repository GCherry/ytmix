package mixer

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/GCherry/ytmix/internal/loopgen"
	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
)

// LoopRequest captures all user-supplied parameters for estimating or generating a seamless loop.
type LoopRequest struct {
	ProviderID        string
	ModelID           string
	Prompt            string
	MotionPreset      string
	EffectStyle       string
	LayerMode         string
	MotionSubtlety    int
	DurationSec       float64
	Resolution        string
	LockStartEndFrame *bool
	AutoSeamPolish    *bool
	SeamOverlapSec    float64
	FollowTrackBeat   *bool
	TrackBPM          float64
	AudioPath         string
	IncludeAudioRef   bool
	SourceBytes       []byte
	SourceName        string
	ConfirmCostUSD    float64
}

// LoopOptions configures execution environment and caching for GenerateLoop.
type LoopOptions struct {
	WorkDir              string
	CacheDir             string
	ProvidersConfigPath  string
	GOOS                 string
	Executor             MediaExecutor
	LegacyFFmpegFallback bool
	GeminiBaseURL        string
	FalBaseURL           string
}

// LoopResult describes the normalized, cached seamless loop produced by GenerateLoop.
type LoopResult struct {
	CachedPath     string
	ProviderID     string
	ModelID        string
	DurationSec    float64
	Width          int
	Height         int
	CostUSD        float64
	CacheKey       string
	FromCache      bool
	DetectedBPM    float64
	HighConfidence bool
	SnappedBeats   int
}

// EstimateLoop computes a pre-flight USD cost estimate and optional musical-bar beat snap
// for local ($0.00), Gemini Omni 1.2 Flash, or fal.ai loop generation.
func EstimateLoop(req LoopRequest) (loopgen.CostEstimate, int) {
	dur := req.DurationSec
	var beats int
	if req.TrackBPM > 0 && dur <= 0 {
		beats, dur = render.SnapLoopDuration(req.TrackBPM, render.MinLoopDurationSec, render.MaxLoopDurationSec)
	}
	dur = loopgen.ClampDurationSec(dur)
	res := loopgen.NormalizeResolution(req.Resolution)
	provID := loopgen.NormalizeProviderID(req.ProviderID)

	est := loopgen.EstimateCost(loopgen.GenerateRequest{
		ProviderID:  provID,
		ModelID:     req.ModelID,
		DurationSec: dur,
		Resolution:  res,
	})
	return est, beats
}

// GenerateLoop orchestrates content-addressed caching, optional BPM detection, server-side
// spend confirmation for paid providers, local $0.00 Beat-Motion / Seam Repair or cloud AI
// generation, ffprobe duration/frame-count inspection, and uniform 30fps loop normalization.
func GenerateLoop(ctx context.Context, req LoopRequest, opts LoopOptions, onProgress loopgen.ProgressFunc) (LoopResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return LoopResult{}, err
	}
	if len(req.SourceBytes) == 0 {
		return LoopResult{}, errors.New("source image or reference video bytes are required to generate a loop")
	}

	ex := opts.Executor
	if ex == nil {
		ex = DefaultMediaExecutor
	}
	cmdFn := render.CommandFunc(ex)

	provID := loopgen.NormalizeProviderID(req.ProviderID)
	switch provID {
	case loopgen.LocalProviderID, loopgen.GeminiProviderID, loopgen.FalProviderID:
	default:
		return LoopResult{}, fmt.Errorf("unsupported loop provider %q", provID)
	}

	// Detect BPM from AudioPath when not supplied by caller.
	bpm := req.TrackBPM
	var highConf bool
	if bpm <= 0 && strings.TrimSpace(req.AudioPath) != "" {
		if bpmRes, bpmErr := render.DetectTrackBPM(ctx, req.AudioPath, ex); bpmErr == nil {
			bpm = bpmRes.BPM
			highConf = bpmRes.HighConfidence
		}
	}
	followBeat := highConf
	if req.FollowTrackBeat != nil {
		followBeat = *req.FollowTrackBeat
	}

	dur := req.DurationSec
	var beats int
	if followBeat && bpm > 0 && dur <= 0 {
		beats, dur = render.SnapLoopDuration(bpm, render.MinLoopDurationSec, render.MaxLoopDurationSec)
	}
	dur = loopgen.ClampDurationSec(dur)

	lockStartEnd := true
	if req.LockStartEndFrame != nil {
		lockStartEnd = *req.LockStartEndFrame
	}
	autoSeam := true
	if req.AutoSeamPolish != nil {
		autoSeam = *req.AutoSeamPolish
	}
	overlapSec := req.SeamOverlapSec
	if autoSeam && overlapSec <= 0 {
		overlapSec = render.DefaultLoopOverlapSec
	}
	if !autoSeam {
		overlapSec = 0
	}

	srcName := strings.TrimSpace(req.SourceName)
	if srcName == "" {
		srcName = "source.png"
	}
	kind, _, _ := render.ClassifyBackground(srcName)
	var imgBytes, refVidBytes []byte
	if kind == render.BackgroundKindVideo {
		refVidBytes = req.SourceBytes
	} else {
		imgBytes = req.SourceBytes
	}

	stageDir, err := os.MkdirTemp(opts.WorkDir, "ytmix-loopgen-*")
	if err != nil {
		return LoopResult{}, fmt.Errorf("create loop staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	stageRoot, err := os.OpenRoot(stageDir)
	if err != nil {
		return LoopResult{}, fmt.Errorf("open loop staging dir: %w", err)
	}
	defer func() { _ = stageRoot.Close() }()

	// Optional Tier 3 audio-excerpt slicing (5–8s MP3) for audio-conditioned fal.ai models.
	var refAudioBytes []byte
	if req.IncludeAudioRef && provID == loopgen.FalProviderID && strings.TrimSpace(req.AudioPath) != "" {
		excerptPath := filepath.Join(stageDir, "audio_excerpt.mp3")
		startSec := 0.0
		if trackDur, _, probeErr := probe.ProbeFile(ctx, req.AudioPath, cmdFn); probeErr == nil && trackDur > dur+4.0 {
			startSec = math.Round(trackDur*0.15*10) / 10
		}
		if exErr := render.ExtractAudioExcerpt(ctx, req.AudioPath, excerptPath, startSec, dur, ex); exErr == nil {
			if data, readErr := stageRoot.ReadFile("audio_excerpt.mp3"); readErr == nil && len(data) > 0 {
				refAudioBytes = data
			}
		}
	}

	genReq := loopgen.GenerateRequest{
		ProviderID:        provID,
		ModelID:           strings.TrimSpace(req.ModelID),
		Prompt:            req.Prompt,
		MotionPreset:      loopgen.NormalizeMotionPreset(loopgen.MotionPreset(req.MotionPreset), req.MotionSubtlety),
		EffectStyle:       string(render.NormalizeLocalLoopStyle(req.EffectStyle)),
		LayerMode:         strings.ToLower(strings.TrimSpace(req.LayerMode)),
		MotionSubtlety:    req.MotionSubtlety,
		DurationSec:       dur,
		Resolution:        loopgen.NormalizeResolution(req.Resolution),
		LockStartEndFrame: lockStartEnd,
		AutoSeamPolish:    autoSeam,
		SeamOverlapSec:    overlapSec,
		FollowTrackBeat:   followBeat,
		TrackBPM:          bpm,
		SourceImageBytes:  imgBytes,
		SourceImageMIME:   imageMIMEFromName(srcName),
		RefVideoBytes:     refVidBytes,
		RefAudioBytes:     refAudioBytes,
	}

	cache, err := loopgen.NewCache(opts.CacheDir)
	if err != nil {
		return LoopResult{}, err
	}
	cacheKey := loopgen.ComputeCacheKey(genReq, imgBytes, refVidBytes)
	if cachedPath, meta, ok := cache.Lookup(cacheKey); ok {
		if onProgress != nil {
			onProgress(loopgen.ProgressEvent{Stage: "complete", Fraction: 1.0, Message: "Loaded cached seamless loop ($0.00)."})
		}
		outW, outH := meta.Width, meta.Height
		if outW <= 0 || outH <= 0 {
			outW, outH = 1920, 1080
		}
		return LoopResult{
			CachedPath:     cachedPath,
			ProviderID:     meta.ProviderID,
			ModelID:        meta.ModelID,
			DurationSec:    meta.DurationSec,
			Width:          outW,
			Height:         outH,
			CostUSD:        0,
			CacheKey:       cacheKey,
			FromCache:      true,
			DetectedBPM:    bpm,
			HighConfidence: highConf,
			SnappedBeats:   beats,
		}, nil
	}

	// Server-side pre-flight cost confirmation gate for paid providers on cache misses.
	if loopgen.IsPaidProvider(provID) {
		est := loopgen.EstimateCost(genReq)
		if est.EstimatedUSD > 0 && req.ConfirmCostUSD+0.001 < est.EstimatedUSD {
			return LoopResult{}, fmt.Errorf(
				"paid provider %q estimated cost is $%.2f, which exceeds confirmed spend limit $%.2f; confirm cost before generating",
				provID, est.EstimatedUSD, req.ConfirmCostUSD,
			)
		}
	}

	ext, ok := render.CanonicalBackgroundExt(filepath.Ext(srcName))
	if !ok {
		ext = ".png"
	}
	stagedName := "source" + ext
	if err := stageRoot.WriteFile(stagedName, req.SourceBytes, 0o600); err != nil {
		return LoopResult{}, fmt.Errorf("stage loop source: %w", err)
	}
	stagedSrc := filepath.Join(stageDir, stagedName)
	stagedOut := filepath.Join(stageDir, "normalized_loop.mp4")

	var genRes loopgen.GenerateResult
	outW, outH := 1920, 1080
	preserveAspect := strings.EqualFold(strings.TrimSpace(req.LayerMode), string(render.LayerArtCard))
	switch provID {
	case loopgen.LocalProviderID:
		if onProgress != nil {
			onProgress(loopgen.ProgressEvent{Stage: "render", Fraction: 0.25, Message: "Rendering $0.00 local seamless loop..."})
		}
		if kind == render.BackgroundKindVideo {
			clipDur, frameCount := probeLoopClipMetrics(ctx, stagedSrc, dur, ex)
			if err := render.NormalizeLoop(ctx, render.LoopNormalizeOptions{
				InputPath:         stagedSrc,
				OutputPath:        stagedOut,
				ClipDurationSec:   clipDur,
				FrameCount:        frameCount,
				OverlapSec:        overlapSec,
				TargetDurationSec: dur,
				GOOS:              opts.GOOS,
				Executor:          ex,
			}); err != nil {
				return LoopResult{}, err
			}
		} else {
			localOpts := render.LocalAnimateLoopOptions{
				InputPath:            stagedSrc,
				OutputPath:           stagedOut,
				DurationSec:          dur,
				EffectStyle:          render.NormalizeLocalLoopStyle(req.EffectStyle),
				MotionSubtlety:       req.MotionSubtlety,
				PreserveAspect:       preserveAspect,
				FollowTrackBeat:      followBeat,
				TrackBPM:             bpm,
				GOOS:                 opts.GOOS,
				Executor:             ex,
				LegacyFFmpegFallback: opts.LegacyFFmpegFallback,
			}
			if !opts.LegacyFFmpegFallback {
				w, h, beatErr := render.GenerateLocalBeatMotionLoop(ctx, localOpts)
				if beatErr != nil {
					return LoopResult{}, beatErr
				}
				outW, outH = w, h
			} else if err := render.GenerateLocalAnimatedLoop(ctx, localOpts); err != nil {
				return LoopResult{}, err
			}
		}
		genRes = loopgen.GenerateResult{
			ProviderID:  loopgen.LocalProviderID,
			ModelID:     "ytmix-local-beat-motion",
			DurationSec: dur,
			CostUSD:     0,
			CacheKey:    cacheKey,
		}

	case loopgen.GeminiProviderID:
		keys, _ := loopgen.ResolveProviderKeys(opts.ProvidersConfigPath)
		genReq.APIKey = keys.GeminiAPIKey
		prov := loopgen.NewGeminiOmniProvider()
		if strings.TrimSpace(opts.GeminiBaseURL) != "" {
			prov.BaseURL = opts.GeminiBaseURL
		}
		var genErr error
		genRes, genErr = prov.Generate(ctx, genReq, onProgress)
		if genErr != nil {
			return LoopResult{}, genErr
		}
		if err := normalizeProviderOutput(ctx, stageRoot, stageDir, genRes.VideoBytes, stagedOut, dur, lockStartEnd, overlapSec, opts.GOOS, ex, onProgress); err != nil {
			return LoopResult{}, err
		}

	case loopgen.FalProviderID:
		keys, _ := loopgen.ResolveProviderKeys(opts.ProvidersConfigPath)
		genReq.APIKey = keys.FalKey
		prov := loopgen.NewFalQueueProvider()
		if strings.TrimSpace(opts.FalBaseURL) != "" {
			prov.BaseURL = opts.FalBaseURL
		}
		var genErr error
		genRes, genErr = prov.Generate(ctx, genReq, onProgress)
		if genErr != nil {
			return LoopResult{}, genErr
		}
		if err := normalizeProviderOutput(ctx, stageRoot, stageDir, genRes.VideoBytes, stagedOut, dur, lockStartEnd, overlapSec, opts.GOOS, ex, onProgress); err != nil {
			return LoopResult{}, err
		}
	}

	mp4Bytes, err := stageRoot.ReadFile("normalized_loop.mp4")
	if err != nil {
		return LoopResult{}, fmt.Errorf("read normalized loop: %w", err)
	}
	cachedPath, err := cache.Store(cacheKey, mp4Bytes, loopgen.CacheMetadata{
		CacheKey:    cacheKey,
		ProviderID:  genRes.ProviderID,
		ModelID:     genRes.ModelID,
		Prompt:      req.Prompt,
		DurationSec: genRes.DurationSec,
		Resolution:  genReq.Resolution,
		Width:       outW,
		Height:      outH,
		CostUSD:     genRes.CostUSD,
	})
	if err != nil {
		return LoopResult{}, err
	}
	if onProgress != nil {
		onProgress(loopgen.ProgressEvent{Stage: "complete", Fraction: 1.0, Message: "Seamless loop ready."})
	}
	return LoopResult{
		CachedPath:     cachedPath,
		ProviderID:     genRes.ProviderID,
		ModelID:        genRes.ModelID,
		DurationSec:    genRes.DurationSec,
		Width:          outW,
		Height:         outH,
		CostUSD:        genRes.CostUSD,
		CacheKey:       cacheKey,
		FromCache:      false,
		DetectedBPM:    bpm,
		HighConfidence: highConf,
		SnappedBeats:   beats,
	}, nil
}

func normalizeProviderOutput(
	ctx context.Context,
	stageRoot *os.Root,
	stageDir string,
	rawBytes []byte,
	stagedOut string,
	targetDur float64,
	lockStartEnd bool,
	overlapSec float64,
	goos string,
	ex MediaExecutor,
	onProgress loopgen.ProgressFunc,
) error {
	if err := stageRoot.WriteFile("provider_raw.mp4", rawBytes, 0o600); err != nil {
		return fmt.Errorf("write raw provider loop: %w", err)
	}
	if onProgress != nil {
		onProgress(loopgen.ProgressEvent{Stage: "normalize", Fraction: 0.94, Message: "Normalizing loop to 1080p 30fps seamless MP4..."})
	}
	rawPath := filepath.Join(stageDir, "provider_raw.mp4")
	clipDur, frameCount := probeLoopClipMetrics(ctx, rawPath, targetDur, ex)
	return render.NormalizeLoop(ctx, render.LoopNormalizeOptions{
		InputPath:         rawPath,
		OutputPath:        stagedOut,
		ClipDurationSec:   clipDur,
		FrameCount:        frameCount,
		DropTerminalFrame: lockStartEnd,
		OverlapSec:        overlapSec,
		TargetDurationSec: targetDur,
		GOOS:              goos,
		Executor:          ex,
	})
}

func probeLoopClipMetrics(ctx context.Context, clipPath string, fallbackDur float64, ex MediaExecutor) (float64, int) {
	meta, err := probe.ProbeBackgroundVisual(ctx, clipPath, render.CommandFunc(ex))
	if err != nil {
		return fallbackDur, 0
	}
	clipDur := meta.DurationSec
	if clipDur <= 0 {
		clipDur = fallbackDur
	}
	frameCount := 0
	if meta.NBFrames > 0 && meta.NBFrames <= math.MaxInt {
		frameCount = int(meta.NBFrames)
	}
	return clipDur, frameCount
}

func imageMIMEFromName(name string) string {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/png"
	}
}
