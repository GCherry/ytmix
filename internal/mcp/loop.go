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
	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/render"
)

// LoopDeps provides optional dependencies for loop estimation and generation MCP tools.
type LoopDeps struct {
	Runner              CommandRunner
	FramePipeRunner     render.FramePipeRunner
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
	IncludeAudioRef   bool    `json:"include_audio_ref,omitempty"`
	ConfirmCostUSD    float64 `json:"confirm_cost_usd,omitempty"`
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
			ReadOnlyHint:   new(true),
			IdempotentHint: new(true),
			OpenWorldHint:  new(false),
		},
	}, func(_ context.Context, raw json.RawMessage) (CallToolResult, error) {
		var in estimateTrackLoopInput
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &in); err != nil {
				return CallToolResult{}, InvalidParamsError(fmt.Sprintf("invalid estimate_track_loop params: %v", err))
			}
		}
		provID := loopgen.NormalizeProviderID(in.ProviderID)
		switch provID {
		case loopgen.LocalProviderID, loopgen.GeminiProviderID, loopgen.FalProviderID:
		default:
			return CallToolResult{}, InvalidParamsError(fmt.Sprintf("unsupported provider_id %q", provID))
		}
		est, beats := mixer.EstimateLoop(mixer.LoopRequest{
			ProviderID:  provID,
			ModelID:     in.ModelID,
			DurationSec: in.DurationSec,
			Resolution:  in.Resolution,
			TrackBPM:    in.TrackBPM,
		})
		return JSONToolResult(map[string]any{
			"estimate":      est,
			"snapped_beats": beats,
		})
	})

	r.RegisterTool(Tool{
		Name:        "generate_track_loop",
		Description: "Generate or seam-repair a normalized 1920x1080 30fps video-only (-an) seamless 3-10s loop from a static image or reference video using Local Beat-Motion ($0.00), Gemini Omni 1.2 Flash (GEMINI_API_KEY), or fal.ai (FAL_KEY), with content-addressed caching and pre-flight spend confirmation.",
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
				"include_audio_ref":    map[string]any{"type": "boolean"},
				"confirm_cost_usd":     map[string]any{"type": "number", "minimum": 0},
			},
			"additionalProperties": false,
		},
		Annotations: &ToolAnnotations{
			Title:           "Generate Seamless Track Loop",
			ReadOnlyHint:    new(false),
			DestructiveHint: new(false),
			IdempotentHint:  new(true),
			OpenWorldHint:   new(true),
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
		srcBytes, err := readLocalFile(srcPath)
		if err != nil {
			return CallToolResult{}, InvalidParamsError(fmt.Sprintf("read source_path: %v", err))
		}

		res, err := mixer.GenerateLoop(ctx, mixer.LoopRequest{
			ProviderID:        in.ProviderID,
			ModelID:           in.ModelID,
			Prompt:            in.Prompt,
			MotionPreset:      in.MotionPreset,
			MotionSubtlety:    in.MotionSubtlety,
			DurationSec:       in.DurationSec,
			Resolution:        in.Resolution,
			LockStartEndFrame: in.LockStartEndFrame,
			AutoSeamPolish:    in.AutoSeamPolish,
			SeamOverlapSec:    in.SeamOverlapSec,
			FollowTrackBeat:   in.FollowTrackBeat,
			TrackBPM:          in.TrackBPM,
			AudioPath:         in.AudioPath,
			IncludeAudioRef:   in.IncludeAudioRef,
			SourceBytes:       srcBytes,
			SourceName:        filepath.Base(srcPath),
			ConfirmCostUSD:    in.ConfirmCostUSD,
		}, mixer.LoopOptions{
			CacheDir:            deps.LoopCacheDir,
			ProvidersConfigPath: deps.ProvidersConfigPath,
			GOOS:                deps.GOOS,
			Runner:              mixer.CommandRunner(deps.Runner),
			FramePipeRunner:     deps.FramePipeRunner,
		}, nil)
		if err != nil {
			return CallToolResult{}, err
		}

		outPath := res.CachedPath
		if strings.TrimSpace(in.OutputPath) != "" {
			if cpErr := copyFileToPath(res.CachedPath, in.OutputPath); cpErr != nil {
				return CallToolResult{}, cpErr
			}
			outPath = in.OutputPath
		}
		return JSONToolResult(generateTrackLoopResult{
			OutputPath:     outPath,
			ProviderID:     res.ProviderID,
			ModelID:        res.ModelID,
			DurationSec:    res.DurationSec,
			CostUSD:        res.CostUSD,
			FromCache:      res.FromCache,
			DetectedBPM:    res.DetectedBPM,
			HighConfidence: res.HighConfidence,
			SnappedBeats:   res.SnappedBeats,
		})
	})
}

// Note: ytmix mcp runs over local stdio for the local user's agent; source_path and output_path
// are local filesystem paths opened via os.OpenRoot on their parent directory.
func readLocalFile(path string) ([]byte, error) {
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
	data, err := readLocalFile(srcPath)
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
