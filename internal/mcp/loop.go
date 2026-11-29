package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/GCherry/ytmix/internal/loopgen"
	"github.com/GCherry/ytmix/internal/render"
)

// LoopDeps provides optional dependencies for loop estimation and generation MCP tools.
type LoopDeps struct {
	Runner              CommandRunner
	GOOS                string
	LoopCacheDir        string
	ProvidersConfigPath string
}

type estimateTrackLoopInput struct {
	ProviderID  string  `json:"provider_id,omitempty"` // "local" | "gemini" | "fal"
	ModelID     string  `json:"model_id,omitempty"`
	DurationSec float64 `json:"duration_sec,omitempty"`
	Resolution  string  `json:"resolution,omitempty"`
	TrackBPM    float64 `json:"track_bpm,omitempty"`
}

type generateTrackLoopInput struct {
	SourcePath        string  `json:"source_path"`
	AudioPath         string  `json:"audio_path,omitempty"`
	OutputPath        string  `json:"output_path,omitempty"`
	ProviderID        string  `json:"provider_id,omitempty"` // "local" | "gemini" | "fal"
	ModelID           string  `json:"model_id,omitempty"`
	Prompt            string  `json:"prompt,omitempty"`
	MotionPreset      string  `json:"motion_preset,omitempty"` // "whisper" | "gentle" | "atmospheric"
	MotionSubtlety    int     `json:"motion_subtlety,omitempty"`
	DurationSec       float64 `json:"duration_sec,omitempty"`
	Resolution        string  `json:"resolution,omitempty"`
	LockStartEndFrame *bool   `json:"lock_start_end_frame,omitempty"`
	AutoSeamPolish    *bool   `json:"auto_seam_polish,omitempty"`
	SeamOverlapSec    float64 `json:"seam_overlap_sec,omitempty"`
	FollowTrackBeat   *bool   `json:"follow_track_beat,omitempty"`
	TrackBPM          float64 `json:"track_bpm,omitempty"`
}

type generateTrackLoopResult struct {
	OutputPath     string  `json:"output_path"`
	ProviderID     string  `json:"provider_id"`
	ModelID        string  `json:"model_id"`
	DurationSec    float64 `json:"duration_sec"`
	CostUSD        float64 `json:"cost_usd"`
	FromCache      bool    `json:"from_cache"`
	DetectedBPM    float64 `json:"detected_bpm,omitempty"`
	HighConfidence bool    `json:"high_confidence,omitempty"`
	SnappedBeats   int     `json:"snapped_beats,omitempty"`
}

// RegisterLoopTools registers estimate_track_loop and generate_track_loop on r.
func RegisterLoopTools(r *Registry, deps LoopDeps) {
	if r == nil {
		return
	}

	r.RegisterTool(Tool{
		Name:        "estimate_track_loop",
		Description: "Pre-flight USD cost estimate and musical-bar loop duration snap for local ($0.00), Google Gemini Omni 1.2 Flash, or fal.ai seamless loop generation.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"provider_id":  map[string]any{"type": "string", "enum": []string{"local", "gemini", "fal"}},
				"model_id":     map[string]any{"type": "string"},
				"duration_sec": map[string]any{"type": "number", "minimum": 3, "maximum": 10},
				"resolution":   map[string]any{"type": "string", "enum": []string{"720p", "1080p"}},
				"track_bpm":    map[string]any{"type": "number"},
			},
			"additionalProperties": false,
		},
		Annotations: &ToolAnnotations{
			Title:          "Estimate Track Loop Cost",
			ReadOnlyHint:   BoolPtr(true),
			IdempotentHint: BoolPtr(true),
			OpenWorldHint:  BoolPtr(false),
		},
	}, func(_ context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in estimateTrackLoopInput
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &in); err != nil {
				return CallToolResult{}, InvalidParamsError(fmt.Sprintf("invalid estimate_track_loop params: %v", err))
			}
		}
		dur := in.DurationSec
		var beats int
		if in.TrackBPM > 0 && dur <= 0 {
			beats, dur = render.SnapLoopDuration(in.TrackBPM, render.MinLoopDurationSec, render.MaxLoopDurationSec)
		}
		dur = loopgen.ClampDurationSec(dur)
		res := loopgen.NormalizeResolution(in.Resolution)
		provID := strings.ToLower(strings.TrimSpace(in.ProviderID))
		if provID == "" {
			provID = "local"
		}
		var est loopgen.CostEstimate
		switch provID {
		case "local":
			est = loopgen.CostEstimate{
				ProviderID:   "local",
				ModelID:      "ytmix-local-beat-motion",
				DurationSec:  dur,
				Resolution:   res,
				EstimatedUSD: 0,
				Currency:     "USD",
				Summary:      fmt.Sprintf("$0.00 (Local Beat-Motion %.1fs @ %s)", dur, res),
			}
		case loopgen.GeminiProviderID:
			est = loopgen.NewGeminiOmniProvider().EstimateCost(loopgen.GenerateRequest{
				ProviderID:  provID,
				ModelID:     in.ModelID,
				DurationSec: dur,
				Resolution:  res,
			})
		case loopgen.FalProviderID:
			est = loopgen.NewFalQueueProvider().EstimateCost(loopgen.GenerateRequest{
				ProviderID:  provID,
				ModelID:     in.ModelID,
				DurationSec: dur,
				Resolution:  res,
			})
		default:
			return CallToolResult{}, InvalidParamsError(fmt.Sprintf("unsupported provider_id %q", provID))
		}
		return JSONToolResult(map[string]any{
			"estimate":      est,
			"snapped_beats": beats,
		})
	})

	r.RegisterTool(Tool{
		Name:        "generate_track_loop",
		Description: "Generate or seam-repair a normalized 1920x1080 30fps video-only (-an) seamless 3-10s loop from a static image or reference video using Local Beat-Motion ($0.00), Gemini Omni 1.2 Flash (GEMINI_API_KEY), or fal.ai (FAL_KEY), with content-addressed caching.",
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"source_path"},
			"properties": map[string]any{
				"source_path":          map[string]any{"type": "string"},
				"audio_path":           map[string]any{"type": "string"},
				"output_path":          map[string]any{"type": "string"},
				"provider_id":          map[string]any{"type": "string", "enum": []string{"local", "gemini", "fal"}},
				"model_id":             map[string]any{"type": "string"},
				"prompt":               map[string]any{"type": "string"},
				"motion_preset":        map[string]any{"type": "string", "enum": []string{"whisper", "gentle", "atmospheric"}},
				"motion_subtlety":      map[string]any{"type": "integer", "minimum": 0, "maximum": 100},
				"duration_sec":         map[string]any{"type": "number", "minimum": 3, "maximum": 10},
				"resolution":           map[string]any{"type": "string", "enum": []string{"720p", "1080p"}},
				"lock_start_end_frame": map[string]any{"type": "boolean"},
				"auto_seam_polish":     map[string]any{"type": "boolean"},
				"seam_overlap_sec":     map[string]any{"type": "number", "minimum": 0, "maximum": 0.5},
				"follow_track_beat":    map[string]any{"type": "boolean"},
				"track_bpm":            map[string]any{"type": "number"},
			},
			"additionalProperties": false,
		},
		Annotations: &ToolAnnotations{
			Title:           "Generate Seamless Track Loop",
			ReadOnlyHint:    BoolPtr(false),
			DestructiveHint: BoolPtr(false),
			IdempotentHint:  BoolPtr(true),
			OpenWorldHint:   BoolPtr(true),
		},
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in generateTrackLoopInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return CallToolResult{}, InvalidParamsError(fmt.Sprintf("invalid generate_track_loop params: %v", err))
		}
		srcPath := strings.TrimSpace(in.SourcePath)
		if srcPath == "" {
			return CallToolResult{}, InvalidParamsError("source_path is required")
		}
		srcBytes, err := readLocalFileConfined(srcPath)
		if err != nil {
			return CallToolResult{}, InvalidParamsError(fmt.Sprintf("read source_path: %v", err))
		}

		bpm := in.TrackBPM
		var highConf bool
		if bpm <= 0 && strings.TrimSpace(in.AudioPath) != "" {
			if bpmRes, bpmErr := render.DetectTrackBPM(ctx, in.AudioPath, nil); bpmErr == nil {
				bpm = bpmRes.BPM
				highConf = bpmRes.HighConfidence
			}
		}
		followBeat := highConf
		if in.FollowTrackBeat != nil {
			followBeat = *in.FollowTrackBeat
		}

		dur := in.DurationSec
		var beats int
		if followBeat && bpm > 0 && dur <= 0 {
			beats, dur = render.SnapLoopDuration(bpm, render.MinLoopDurationSec, render.MaxLoopDurationSec)
		}
		dur = loopgen.ClampDurationSec(dur)

		lockStartEnd := true
		if in.LockStartEndFrame != nil {
			lockStartEnd = *in.LockStartEndFrame
		}
		autoSeam := true
		if in.AutoSeamPolish != nil {
			autoSeam = *in.AutoSeamPolish
		}
		overlapSec := in.SeamOverlapSec
		if autoSeam && overlapSec <= 0 {
			overlapSec = render.DefaultLoopOverlapSec
		}
		if !autoSeam {
			overlapSec = 0
		}

		provID := strings.ToLower(strings.TrimSpace(in.ProviderID))
		if provID == "" {
			provID = "local"
		}
		kind, _, _ := render.ClassifyBackground(srcPath)
		var imgBytes, refVidBytes []byte
		if kind == render.BackgroundKindVideo {
			refVidBytes = srcBytes
		} else {
			imgBytes = srcBytes
		}

		genReq := loopgen.GenerateRequest{
			ProviderID:        provID,
			ModelID:           in.ModelID,
			Prompt:            in.Prompt,
			MotionPreset:      loopgen.NormalizeMotionPreset(loopgen.MotionPreset(in.MotionPreset), in.MotionSubtlety),
			MotionSubtlety:    in.MotionSubtlety,
			DurationSec:       dur,
			Resolution:        loopgen.NormalizeResolution(in.Resolution),
			LockStartEndFrame: lockStartEnd,
			AutoSeamPolish:    autoSeam,
			SeamOverlapSec:    overlapSec,
			FollowTrackBeat:   followBeat,
			TrackBPM:          bpm,
			SourceImageBytes:  imgBytes,
			RefVideoBytes:     refVidBytes,
		}

		cache, err := loopgen.NewCache(deps.LoopCacheDir)
		if err != nil {
			return CallToolResult{}, err
		}
		cacheKey := loopgen.ComputeCacheKey(genReq, imgBytes, refVidBytes)
		if cachedPath, meta, ok := cache.Lookup(cacheKey); ok {
			outPath := cachedPath
			if strings.TrimSpace(in.OutputPath) != "" {
				if cpErr := copyFileToPath(cachedPath, in.OutputPath); cpErr != nil {
					return CallToolResult{}, cpErr
				}
				outPath = in.OutputPath
			}
			return JSONToolResult(generateTrackLoopResult{
				OutputPath:     outPath,
				ProviderID:     meta.ProviderID,
				ModelID:        meta.ModelID,
				DurationSec:    meta.DurationSec,
				CostUSD:        0,
				FromCache:      true,
				DetectedBPM:    bpm,
				HighConfidence: highConf,
				SnappedBeats:   beats,
			})
		}

		tempDir, err := os.MkdirTemp("", "ytmix-mcp-loop-*")
		if err != nil {
			return CallToolResult{}, err
		}
		defer os.RemoveAll(tempDir)
		stagedOut := filepath.Join(tempDir, "loop.mp4")

		var res loopgen.GenerateResult
		switch provID {
		case "local":
			if kind == render.BackgroundKindVideo {
				if err := render.NormalizeLoop(ctx, render.LoopNormalizeOptions{
					InputPath:         srcPath,
					OutputPath:        stagedOut,
					ClipDurationSec:   dur,
					OverlapSec:        overlapSec,
					TargetDurationSec: dur,
					GOOS:              deps.GOOS,
					Runner:            deps.Runner,
				}); err != nil {
					return CallToolResult{}, err
				}
			} else {
				if err := render.GenerateLocalAnimatedLoop(ctx, render.LocalAnimateLoopOptions{
					InputPath:       srcPath,
					OutputPath:      stagedOut,
					DurationSec:     dur,
					MotionSubtlety:  in.MotionSubtlety,
					FollowTrackBeat: followBeat,
					TrackBPM:        bpm,
					GOOS:            deps.GOOS,
					Runner:          deps.Runner,
				}); err != nil {
					return CallToolResult{}, err
				}
			}
			res = loopgen.GenerateResult{
				ProviderID:  "local",
				ModelID:     "ytmix-local-beat-motion",
				DurationSec: dur,
				CostUSD:     0,
			}

		case loopgen.GeminiProviderID, loopgen.FalProviderID:
			keys, _ := loopgen.ResolveProviderKeys(deps.ProvidersConfigPath)
			var prov loopgen.Provider
			if provID == loopgen.GeminiProviderID {
				genReq.APIKey = keys.GeminiAPIKey
				prov = loopgen.NewGeminiOmniProvider()
			} else {
				genReq.APIKey = keys.FalKey
				prov = loopgen.NewFalQueueProvider()
			}
			genRes, err := prov.Generate(ctx, genReq, nil)
			if err != nil {
				return CallToolResult{}, err
			}
			rawOut := filepath.Join(tempDir, "raw.mp4")
			if err := os.WriteFile(rawOut, genRes.VideoBytes, 0o600); err != nil {
				return CallToolResult{}, err
			}
			if err := render.NormalizeLoop(ctx, render.LoopNormalizeOptions{
				InputPath:         rawOut,
				OutputPath:        stagedOut,
				ClipDurationSec:   dur,
				DropTerminalFrame: lockStartEnd,
				OverlapSec:        overlapSec,
				TargetDurationSec: dur,
				GOOS:              deps.GOOS,
				Runner:            deps.Runner,
			}); err != nil {
				return CallToolResult{}, err
			}
			res = genRes

		default:
			return CallToolResult{}, InvalidParamsError(fmt.Sprintf("unsupported provider_id %q", provID))
		}

		mp4Bytes, err := readLocalFileConfined(stagedOut)
		if err != nil {
			return CallToolResult{}, err
		}
		cachedPath, err := cache.Store(cacheKey, mp4Bytes, loopgen.CacheMetadata{
			CacheKey:    cacheKey,
			ProviderID:  res.ProviderID,
			ModelID:     res.ModelID,
			Prompt:      in.Prompt,
			DurationSec: res.DurationSec,
			Resolution:  genReq.Resolution,
			CostUSD:     res.CostUSD,
		})
		if err != nil {
			return CallToolResult{}, err
		}

		outPath := cachedPath
		if strings.TrimSpace(in.OutputPath) != "" {
			if err := copyFileToPath(cachedPath, in.OutputPath); err != nil {
				return CallToolResult{}, err
			}
			outPath = in.OutputPath
		}
		return JSONToolResult(generateTrackLoopResult{
			OutputPath:     outPath,
			ProviderID:     res.ProviderID,
			ModelID:        res.ModelID,
			DurationSec:    res.DurationSec,
			CostUSD:        res.CostUSD,
			FromCache:      false,
			DetectedBPM:    bpm,
			HighConfidence: highConf,
			SnappedBeats:   beats,
		})
	})
}

func readLocalFileConfined(path string) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(filepath.Base(abs))
}

func copyFileToPath(srcPath, dstPath string) error {
	data, err := readLocalFileConfined(srcPath)
	if err != nil {
		return err
	}
	absDst, err := filepath.Abs(dstPath)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absDst)
	base := filepath.Base(absDst)
	if base == "" || base == "." {
		return errors.New("invalid output_path")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return root.WriteFile(base, data, 0o600)
}
