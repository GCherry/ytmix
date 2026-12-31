package mixer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/GCherry/ytmix/internal/loopgen"
	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
)

const (
	// DefaultLoopDurationSec is the canonical un-snapped default seamless loop duration (6s).
	DefaultLoopDurationSec = render.DefaultLoopDurationSec

	maxCloudInlineMediaBytes int64 = 64 << 20
	maxCloudAudioRefBytes    int64 = 16 << 20
)

// Compile-time parity checks across zero-internal-import leaf packages loopgen and render.
const (
	_ = uint(int(render.DefaultLoopDurationSec*100) - int(loopgen.DefaultLoopDurationSec*100))
	_ = uint(int(loopgen.DefaultLoopDurationSec*100) - int(render.DefaultLoopDurationSec*100))
	_ = uint(int(render.MinLoopDurationSec*100) - int(loopgen.MinLoopDurationSec*100))
	_ = uint(int(loopgen.MinLoopDurationSec*100) - int(render.MinLoopDurationSec*100))
	_ = uint(int(render.MaxLoopDurationSec*100) - int(loopgen.MaxLoopDurationSec*100))
	_ = uint(int(loopgen.MaxLoopDurationSec*100) - int(render.MaxLoopDurationSec*100))
)

var loopCopySeq atomic.Uint64

// LoopSpec is the single source of truth for user-configurable Seamless Loop parameters
// across CLI, Studio UI, and MCP (using canonical camelCase JSON keys).
type LoopSpec struct {
	ProviderID        string  `json:"providerId,omitempty"`
	ModelID           string  `json:"modelId,omitempty"`
	Prompt            string  `json:"prompt,omitempty"`
	MotionPreset      string  `json:"motionPreset,omitempty"`
	EffectStyle       string  `json:"effectStyle,omitempty"`
	LayerMode         string  `json:"layerMode,omitempty"`
	MotionSubtlety    int     `json:"motionSubtlety,omitempty"`
	DurationSec       float64 `json:"durationSec,omitempty"`
	Resolution        string  `json:"resolution,omitempty"`
	LockStartEndFrame *bool   `json:"lockStartEndFrame,omitempty"`
	AutoSeamPolish    *bool   `json:"autoSeamPolish,omitempty"`
	SeamOverlapSec    float64 `json:"seamOverlapSec,omitempty"`
	FollowTrackBeat   *bool   `json:"followTrackBeat,omitempty"`
	TrackBPM          float64 `json:"trackBpm,omitempty"`
	IncludeAudioRef   bool    `json:"includeAudioRef,omitempty"`
	ConfirmCostUSD    float64 `json:"confirmCostUsd,omitempty"`
}

// LoopRequest captures all parameters and streaming source/output bindings for estimating or generating a Seamless Loop.
type LoopRequest struct {
	LoopSpec
	AudioPath    string    `json:"-"`
	SourcePath   string    `json:"-"`
	SourceReader io.Reader `json:"-"`
	SourceBytes  []byte    `json:"-"`
	SourceName   string    `json:"-"`
	OutputDir    string    `json:"-"`
	OutputPath   string    `json:"-"`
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

// LoopResult describes the normalized, cached Seamless Loop produced by GenerateLoop.
type LoopResult struct {
	CachedPath     string
	OutputPath     string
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

// GenerateLoop orchestrates streaming source staging, content-addressed caching, optional BPM detection,
// server-side spend confirmation for paid providers, local $0.00 Beat-Motion / Seam Repair or cloud AI
// generation, ffprobe duration/frame-count inspection, uniform 30fps loop normalization, and optional
// confined output copying.
func GenerateLoop(ctx context.Context, req LoopRequest, opts LoopOptions, onProgress loopgen.ProgressFunc) (LoopResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return LoopResult{}, err
	}

	provID := loopgen.NormalizeProviderID(req.ProviderID)
	switch provID {
	case loopgen.LocalProviderID, loopgen.GeminiProviderID, loopgen.FalProviderID:
	default:
		return LoopResult{}, fmt.Errorf("unsupported loop provider %q", provID)
	}

	srcReader, srcCloser, srcName, err := openLoopSource(req)
	if err != nil {
		return LoopResult{}, err
	}
	srcClosed := false
	defer func() {
		if !srcClosed {
			_ = srcCloser.Close()
		}
	}()

	ex := opts.Executor
	if ex == nil {
		ex = DefaultMediaExecutor
	}
	cmdFn := render.CommandFunc(ex)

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

	kind, _, _ := render.ClassifyBackground(srcName)
	ext, ok := render.CanonicalBackgroundExt(filepath.Ext(srcName))
	if !ok {
		ext = ".png"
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

	// Stream source once into the staging directory while computing its SHA-256 digest.
	stagedName := "source" + ext
	stagedFile, err := stageRoot.OpenFile(stagedName, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return LoopResult{}, fmt.Errorf("create staged loop source: %w", err)
	}
	srcHash := sha256.New()
	written, copyErr := io.Copy(stagedFile, io.TeeReader(srcReader, srcHash))
	stagedCloseErr := stagedFile.Close()
	srcClosed = true
	srcCloseErr := srcCloser.Close()
	if copyErr != nil {
		return LoopResult{}, fmt.Errorf("stage loop source: %w", copyErr)
	}
	if stagedCloseErr != nil {
		return LoopResult{}, fmt.Errorf("close staged loop source: %w", stagedCloseErr)
	}
	if srcCloseErr != nil {
		return LoopResult{}, fmt.Errorf("close loop source: %w", srcCloseErr)
	}
	if written == 0 {
		return LoopResult{}, errors.New("source image or reference video is empty")
	}
	srcHex := hex.EncodeToString(srcHash.Sum(nil))
	stagedSrc := filepath.Join(stageDir, stagedName)
	stagedOut := filepath.Join(stageDir, "normalized_loop.mp4")

	// Optional Tier 3 audio-excerpt slicing (5–8s MP3) for audio-conditioned fal.ai models.
	var refAudioBytes []byte
	var refAudioHex string
	if req.IncludeAudioRef && provID == loopgen.FalProviderID && strings.TrimSpace(req.AudioPath) != "" {
		excerptPath := filepath.Join(stageDir, "audio_excerpt.mp3")
		startSec := 0.0
		if trackDur, _, probeErr := probe.ProbeFile(ctx, req.AudioPath, cmdFn); probeErr == nil && trackDur > dur+4.0 {
			startSec = math.Round(trackDur*0.15*10) / 10
		}
		if exErr := render.ExtractAudioExcerpt(ctx, req.AudioPath, excerptPath, startSec, dur, ex); exErr == nil {
			if data, readErr := readConfinedBounded(stageRoot, "audio_excerpt.mp3", maxCloudAudioRefBytes); readErr == nil && len(data) > 0 {
				refAudioBytes = data
				audSum := sha256.Sum256(data)
				refAudioHex = hex.EncodeToString(audSum[:])
			}
		}
	}

	digests := loopgen.MediaDigests{
		RefAudioSHA256: refAudioHex,
	}
	if kind == render.BackgroundKindVideo {
		digests.RefVideoSHA256 = srcHex
	} else {
		digests.SourceImageSHA256 = srcHex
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
		SourceImageMIME:   imageMIMEFromName(srcName),
		RefAudioBytes:     refAudioBytes,
	}

	cache, err := loopgen.NewCache(opts.CacheDir)
	if err != nil {
		return LoopResult{}, err
	}
	cacheKey := loopgen.ComputeCacheKeyWithDigests(genReq, digests)
	if cachedPath, meta, ok := cache.Lookup(cacheKey); ok {
		outPath, cpErr := resolveLoopOutputCopy(cachedPath, req.OutputDir, req.OutputPath)
		if cpErr != nil {
			return LoopResult{}, cpErr
		}
		if onProgress != nil {
			onProgress(loopgen.ProgressEvent{Stage: "complete", Fraction: 1.0, Message: "Loaded cached seamless loop ($0.00)."})
		}
		outW, outH := meta.Width, meta.Height
		if outW <= 0 || outH <= 0 {
			outW, outH = 1920, 1080
		}
		return LoopResult{
			CachedPath:     cachedPath,
			OutputPath:     outPath,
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

	// Server-side pre-flight cost confirmation gate for paid providers on cache misses
	// (enforced before loading inline base64 source bytes into memory).
	if loopgen.IsPaidProvider(provID) {
		est := loopgen.EstimateCost(genReq)
		if est.EstimatedUSD > 0 && req.ConfirmCostUSD+0.001 < est.EstimatedUSD {
			return LoopResult{}, fmt.Errorf(
				"paid provider %q estimated cost is $%.2f, which exceeds confirmed spend limit $%.2f; confirm cost before generating",
				provID, est.EstimatedUSD, req.ConfirmCostUSD,
			)
		}
		inlineBytes, readErr := readConfinedBounded(stageRoot, stagedName, maxCloudInlineMediaBytes)
		if readErr != nil {
			return LoopResult{}, fmt.Errorf("load loop source for cloud provider %q: %w", provID, readErr)
		}
		if kind == render.BackgroundKindVideo {
			genReq.RefVideoBytes = inlineBytes
		} else {
			genReq.SourceImageBytes = inlineBytes
		}
	}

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
		genRes, err = generateCloudProviderToFile(ctx, stageRoot, stageDir, func(r loopgen.GenerateRequest) (loopgen.GenerateResult, error) {
			return prov.Generate(ctx, r, onProgress)
		}, genReq, stagedOut, dur, lockStartEnd, overlapSec, opts.GOOS, ex, onProgress)
		if err != nil {
			return LoopResult{}, err
		}

	case loopgen.FalProviderID:
		keys, _ := loopgen.ResolveProviderKeys(opts.ProvidersConfigPath)
		genReq.APIKey = keys.FalKey
		prov := loopgen.NewFalQueueProvider()
		if strings.TrimSpace(opts.FalBaseURL) != "" {
			prov.BaseURL = opts.FalBaseURL
		}
		genRes, err = generateCloudProviderToFile(ctx, stageRoot, stageDir, func(r loopgen.GenerateRequest) (loopgen.GenerateResult, error) {
			return prov.Generate(ctx, r, onProgress)
		}, genReq, stagedOut, dur, lockStartEnd, overlapSec, opts.GOOS, ex, onProgress)
		if err != nil {
			return LoopResult{}, err
		}
	}

	normFile, err := stageRoot.Open("normalized_loop.mp4")
	if err != nil {
		return LoopResult{}, fmt.Errorf("open normalized loop: %w", err)
	}
	cachedPath, storeErr := cache.StoreReader(cacheKey, normFile, loopgen.CacheMetadata{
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
	_ = normFile.Close()
	if storeErr != nil {
		return LoopResult{}, storeErr
	}
	outPath, err := resolveLoopOutputCopy(cachedPath, req.OutputDir, req.OutputPath)
	if err != nil {
		return LoopResult{}, err
	}
	if onProgress != nil {
		onProgress(loopgen.ProgressEvent{Stage: "complete", Fraction: 1.0, Message: "Seamless loop ready."})
	}
	return LoopResult{
		CachedPath:     cachedPath,
		OutputPath:     outPath,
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

type noopCloser struct{}

func (noopCloser) Close() error { return nil }

type multiCloser []io.Closer

func (m multiCloser) Close() error {
	var firstErr error
	for _, c := range m {
		if c == nil {
			continue
		}
		if err := c.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func openLoopSource(req LoopRequest) (io.Reader, io.Closer, string, error) {
	name := strings.TrimSpace(req.SourceName)
	switch {
	case req.SourceReader != nil:
		if name == "" {
			name = "source.png"
		}
		return req.SourceReader, noopCloser{}, name, nil
	case len(req.SourceBytes) > 0:
		if name == "" {
			name = "source.png"
		}
		return bytes.NewReader(req.SourceBytes), noopCloser{}, name, nil
	case strings.TrimSpace(req.SourcePath) != "":
		absSrc, err := filepath.Abs(strings.TrimSpace(req.SourcePath))
		if err != nil {
			return nil, nil, "", fmt.Errorf("resolve loop source path: %w", err)
		}
		if name == "" {
			name = filepath.Base(absSrc)
		}
		// #nosec G304 G703 -- parent directory is opened via os.OpenRoot and file opened by literal base filename.
		root, err := os.OpenRoot(filepath.Dir(absSrc))
		if err != nil {
			return nil, nil, "", fmt.Errorf("open loop source directory: %w", err)
		}
		f, err := root.Open(filepath.Base(absSrc))
		if err != nil {
			_ = root.Close()
			return nil, nil, "", fmt.Errorf("open loop source file: %w", err)
		}
		info, err := f.Stat()
		if err != nil || info.IsDir() {
			_ = f.Close()
			_ = root.Close()
			if err != nil {
				return nil, nil, "", fmt.Errorf("stat loop source file: %w", err)
			}
			return nil, nil, "", errors.New("loop source path is a directory")
		}
		return f, multiCloser{f, root}, name, nil
	default:
		return nil, nil, "", errors.New("source image or reference video is required to generate a loop")
	}
}

func readConfinedBounded(root *os.Root, relName string, maxBytes int64) ([]byte, error) {
	f, err := root.Open(relName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("media payload exceeds %d bytes", maxBytes)
	}
	return data, nil
}

func generateCloudProviderToFile(
	ctx context.Context,
	stageRoot *os.Root,
	stageDir string,
	runFn func(loopgen.GenerateRequest) (loopgen.GenerateResult, error),
	genReq loopgen.GenerateRequest,
	stagedOut string,
	targetDur float64,
	lockStartEnd bool,
	overlapSec float64,
	goos string,
	ex MediaExecutor,
	onProgress loopgen.ProgressFunc,
) (loopgen.GenerateResult, error) {
	rawFile, err := stageRoot.OpenFile("provider_raw.mp4", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return loopgen.GenerateResult{}, fmt.Errorf("create raw provider loop file: %w", err)
	}
	genReq.OutputVideoWriter = rawFile
	genRes, genErr := runFn(genReq)
	closeErr := rawFile.Close()
	if genErr != nil {
		_ = stageRoot.Remove("provider_raw.mp4")
		return loopgen.GenerateResult{}, genErr
	}
	if closeErr != nil {
		_ = stageRoot.Remove("provider_raw.mp4")
		return loopgen.GenerateResult{}, fmt.Errorf("close raw provider loop file: %w", closeErr)
	}
	if err := normalizeProviderOutputFile(ctx, filepath.Join(stageDir, "provider_raw.mp4"), stagedOut, targetDur, lockStartEnd, overlapSec, goos, ex, onProgress); err != nil {
		return loopgen.GenerateResult{}, err
	}
	return genRes, nil
}

func normalizeProviderOutputFile(
	ctx context.Context,
	rawPath string,
	stagedOut string,
	targetDur float64,
	lockStartEnd bool,
	overlapSec float64,
	goos string,
	ex MediaExecutor,
	onProgress loopgen.ProgressFunc,
) error {
	if onProgress != nil {
		onProgress(loopgen.ProgressEvent{Stage: "normalize", Fraction: 0.94, Message: "Normalizing loop to 1080p 30fps seamless MP4..."})
	}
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

func isValidSingleFileName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\:`) || strings.ContainsRune(name, '\x00') {
		return false
	}
	for _, r := range name {
		if r < 0x20 {
			return false
		}
	}
	return true
}

func canonicalMaybeMissing(path string) string {
	cleaned := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return resolved
	}
	parent := filepath.Dir(cleaned)
	if parent != cleaned {
		if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
			return filepath.Join(resolvedParent, filepath.Base(cleaned))
		}
	}
	return cleaned
}

func copyFileIntoOpenRoot(dstRoot *os.Root, destDirAbs, destName, srcPath string) (string, error) {
	if !isValidSingleFileName(destName) {
		return "", fmt.Errorf("invalid destination filename %q", destName)
	}
	trimmedSrc := strings.TrimSpace(srcPath)
	if trimmedSrc == "" {
		return "", errors.New("source file path is required")
	}
	absSrc, err := filepath.Abs(trimmedSrc)
	if err != nil {
		return "", fmt.Errorf("resolve source file: %w", err)
	}
	if canonicalMaybeMissing(filepath.Join(destDirAbs, destName)) == canonicalMaybeMissing(absSrc) {
		info, statErr := dstRoot.Stat(destName)
		if statErr != nil || info.IsDir() || info.Size() == 0 {
			if statErr != nil {
				return "", fmt.Errorf("stat destination file: %w", statErr)
			}
			return "", errors.New("destination file is empty or a directory")
		}
		return filepath.Join(destDirAbs, destName), nil
	}

	// #nosec G304 G703 -- source parent directory is opened via os.OpenRoot and file opened by literal base filename.
	srcRoot, err := os.OpenRoot(filepath.Dir(absSrc))
	if err != nil {
		return "", fmt.Errorf("open source dir: %w", err)
	}
	defer func() { _ = srcRoot.Close() }()
	srcFile, err := srcRoot.Open(filepath.Base(absSrc))
	if err != nil {
		return "", fmt.Errorf("open source file: %w", err)
	}
	defer func() { _ = srcFile.Close() }()
	info, err := srcFile.Stat()
	if err != nil {
		return "", fmt.Errorf("stat source file: %w", err)
	}
	if info.IsDir() {
		return "", errors.New("source path is a directory")
	}

	tmpName := fmt.Sprintf(".%s.%d.tmp", destName, loopCopySeq.Add(1))
	tmpFile, err := dstRoot.OpenFile(tmpName, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("create temp copy file: %w", err)
	}
	_, copyErr := io.Copy(tmpFile, srcFile)
	closeErr := tmpFile.Close()
	if copyErr != nil {
		_ = dstRoot.Remove(tmpName)
		return "", fmt.Errorf("stream file copy: %w", copyErr)
	}
	if closeErr != nil {
		_ = dstRoot.Remove(tmpName)
		return "", fmt.Errorf("close temp copy file: %w", closeErr)
	}
	if err := dstRoot.Rename(tmpName, destName); err != nil {
		_ = dstRoot.Remove(tmpName)
		return "", fmt.Errorf("commit copied file: %w", err)
	}
	return filepath.Join(destDirAbs, destName), nil
}

// CopyFileToDirConfined atomically streams srcPath into destDir/destName using os.OpenRoot confinement
// and io.Copy without buffering the full file in memory.
func CopyFileToDirConfined(destDir, destName, srcPath string) (string, error) {
	if !isValidSingleFileName(destName) {
		return "", fmt.Errorf("invalid destination filename %q", destName)
	}
	trimmedDir := strings.TrimSpace(destDir)
	if trimmedDir == "" {
		return "", errors.New("destination directory is required")
	}
	absDestDir, err := filepath.Abs(trimmedDir)
	if err != nil {
		return "", fmt.Errorf("resolve destination dir: %w", err)
	}
	// #nosec G304 G703 -- destination directory is opened via os.OpenRoot and target is validated as a single filename.
	dstRoot, err := os.OpenRoot(absDestDir)
	if err != nil {
		return "", fmt.Errorf("open destination dir: %w", err)
	}
	defer func() { _ = dstRoot.Close() }()
	return copyFileIntoOpenRoot(dstRoot, absDestDir, destName, srcPath)
}

// CopyFileConfined creates dstPath's parent directory if needed and atomically streams srcPath to dstPath
// using os.OpenRoot confinement and io.Copy.
func CopyFileConfined(srcPath, dstPath string) (string, error) {
	trimmedDst := strings.TrimSpace(dstPath)
	if trimmedDst == "" {
		return "", errors.New("destination path is required")
	}
	absDst, err := filepath.Abs(trimmedDst)
	if err != nil {
		return "", fmt.Errorf("resolve destination path: %w", err)
	}
	base := filepath.Base(absDst)
	if !isValidSingleFileName(base) {
		return "", fmt.Errorf("invalid destination path %q", dstPath)
	}
	dir := filepath.Dir(absDst)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("create destination directory: %w", err)
	}
	return CopyFileToDirConfined(dir, base, srcPath)
}

func resolveLoopOutputCopy(cachedPath, outputDir, outputPath string) (string, error) {
	trimmedOut := strings.TrimSpace(outputPath)
	if trimmedOut == "" {
		return cachedPath, nil
	}
	trimmedDir := strings.TrimSpace(outputDir)
	if trimmedDir == "" {
		return CopyFileConfined(cachedPath, trimmedOut)
	}
	if isValidSingleFileName(trimmedOut) {
		return CopyFileToDirConfined(trimmedDir, trimmedOut, cachedPath)
	}
	absDir, err := filepath.Abs(trimmedDir)
	if err != nil {
		return "", fmt.Errorf("resolve output directory: %w", err)
	}
	var candidate string
	if filepath.IsAbs(trimmedOut) {
		candidate = filepath.Clean(trimmedOut)
	} else {
		candidate = filepath.Join(absDir, trimmedOut)
	}
	rel, err := filepath.Rel(absDir, candidate)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("output path %q escapes output directory %q", outputPath, outputDir)
	}
	base := filepath.Base(candidate)
	if !isValidSingleFileName(base) {
		return "", fmt.Errorf("invalid output filename %q", outputPath)
	}
	// #nosec G304 G703 -- absDir is opened via os.OpenRoot and subdirectory creation/opening stay confined beneath absDir.
	root, err := os.OpenRoot(absDir)
	if err != nil {
		return "", fmt.Errorf("open output directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	relSubDir := filepath.Dir(rel)
	if relSubDir == "." {
		return copyFileIntoOpenRoot(root, absDir, base, cachedPath)
	}
	if err := root.MkdirAll(relSubDir, 0o750); err != nil {
		return "", fmt.Errorf("create output subdirectory: %w", err)
	}
	subRoot, err := root.OpenRoot(relSubDir)
	if err != nil {
		return "", fmt.Errorf("open output subdirectory: %w", err)
	}
	defer func() { _ = subRoot.Close() }()
	return copyFileIntoOpenRoot(subRoot, filepath.Join(absDir, relSubDir), base, cachedPath)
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
