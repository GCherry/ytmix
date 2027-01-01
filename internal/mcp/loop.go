package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"

	"github.com/GCherry/ytmix/internal/loopgen"
	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/render"
)

// LoopDeps provides optional dependencies for loop estimation and generation MCP tools.
type LoopDeps struct {
	Executor             mixer.MediaExecutor
	LegacyFFmpegFallback bool
	GOOS                 string
	LoopCacheDir         string
	ProvidersConfigPath  string
}

type estimateTrackLoopInput struct {
	ProviderID  string  `json:"providerId,omitempty"` // "local" | "gemini" | "fal"
	ModelID     string  `json:"modelId,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
	Resolution  string  `json:"resolution,omitempty"`
	TrackBPM    float64 `json:"trackBpm,omitempty"`
}

type estimateTrackLoopResult struct {
	Estimate     loopgen.CostEstimate `json:"estimate"`
	SnappedBeats int                  `json:"snappedBeats"`
}

type generateTrackLoopInput struct {
	mixer.LoopSpec
	SourcePath string `json:"sourcePath"`
	AudioPath  string `json:"audioPath,omitempty"`
	OutputPath string `json:"outputPath,omitempty"`
}

type generateTrackLoopResult struct {
	OutputPath     string  `json:"outputPath"`
	CachedPath     string  `json:"cachedPath"`
	ProviderID     string  `json:"providerId"`
	ModelID        string  `json:"modelId"`
	DurationSec    float64 `json:"durationSec"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	EffectStyle    string  `json:"effectStyle,omitempty"`
	LayerMode      string  `json:"layerMode,omitempty"`
	CostUSD        float64 `json:"costUsd"`
	FromCache      bool    `json:"fromCache"`
	DetectedBPM    float64 `json:"detectedBpm,omitempty"`
	HighConfidence bool    `json:"highConfidence,omitempty"`
	SnappedBeats   int     `json:"snappedBeats,omitempty"`
}

var estimateTrackLoopAliases = map[string]string{
	"provider_id":  "providerId",
	"model_id":     "modelId",
	"duration_sec": "durationSec",
	"track_bpm":    "trackBpm",
}

var generateTrackLoopAliases = map[string]string{
	"source_path":          "sourcePath",
	"audio_path":           "audioPath",
	"output_path":          "outputPath",
	"provider_id":          "providerId",
	"model_id":             "modelId",
	"motion_preset":        "motionPreset",
	"effect_style":         "effectStyle",
	"layer_mode":           "layerMode",
	"motion_subtlety":      "motionSubtlety",
	"duration_sec":         "durationSec",
	"lock_start_end_frame": "lockStartEndFrame",
	"auto_seam_polish":     "autoSeamPolish",
	"seam_overlap_sec":     "seamOverlapSec",
	"follow_track_beat":    "followTrackBeat",
	"track_bpm":            "trackBpm",
	"include_audio_ref":    "includeAudioRef",
	"confirm_cost_usd":     "confirmCostUsd",
}

var estimateTrackLoopKeys = []string{
	"providerId", "modelId", "durationSec", "resolution", "trackBpm",
}

var generateTrackLoopKeys = []string{
	"sourcePath", "audioPath", "outputPath", "providerId", "modelId", "prompt",
	"motionPreset", "effectStyle", "layerMode", "motionSubtlety", "durationSec",
	"resolution", "lockStartEndFrame", "autoSeamPolish", "seamOverlapSec",
	"followTrackBeat", "trackBpm", "includeAudioRef", "confirmCostUsd",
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
				"providerId":  map[string]any{"type": "string", "enum": []string{"local", "gemini", "fal"}},
				"modelId":     map[string]any{"type": "string"},
				"durationSec": map[string]any{"type": "number", "minimum": loopgen.MinLoopDurationSec, "maximum": loopgen.MaxLoopDurationSec, "default": mixer.DefaultLoopDurationSec},
				"resolution":  map[string]any{"type": "string", "enum": []string{"720p", "1080p"}},
				"trackBpm":    map[string]any{"type": "number", "minimum": 0},
			},
			"additionalProperties": false,
		},
		Annotations: &ToolAnnotations{
			Title:          "Estimate Track Loop Cost",
			ReadOnlyHint:   new(true),
			IdempotentHint: new(true),
			OpenWorldHint:  new(false),
		},
	}, func(ctx context.Context, raw json.RawMessage) (CallToolResult, error) {
		if ctx != nil && ctx.Err() != nil {
			return CallToolResult{}, ctx.Err()
		}
		in, err := decodeLoopToolArgs[estimateTrackLoopInput](raw, estimateTrackLoopKeys, estimateTrackLoopAliases)
		if err != nil {
			return CallToolResult{}, err
		}
		provID, err := validateLoopEstimateFields(in.ProviderID, in.DurationSec, in.Resolution, in.TrackBPM)
		if err != nil {
			return CallToolResult{}, InvalidParamsError(err.Error())
		}
		est, beats := mixer.EstimateLoop(mixer.LoopRequest{
			LoopSpec: mixer.LoopSpec{
				ProviderID:  provID,
				ModelID:     in.ModelID,
				DurationSec: in.DurationSec,
				Resolution:  in.Resolution,
				TrackBPM:    in.TrackBPM,
			},
		})
		return JSONToolResult(estimateTrackLoopResult{
			Estimate:     est,
			SnappedBeats: beats,
		})
	})

	r.RegisterTool(Tool{
		Name:        "generate_track_loop",
		Description: "Generate or seam-repair a normalized video-only (-an) 30fps seamless 3-10s loop (default 6.0s; 1920x1080 fullscreen or 1080x1080 Art Card) from a static image or reference video using Local Beat-Motion ($0.00), Gemini Omni 1.2 Flash (GEMINI_API_KEY), or fal.ai (FAL_KEY), with content-addressed caching and pre-flight spend confirmation.",
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"sourcePath"},
			"properties": map[string]any{
				"sourcePath":        map[string]any{"type": "string"},
				"audioPath":         map[string]any{"type": "string"},
				"outputPath":        map[string]any{"type": "string"},
				"providerId":        map[string]any{"type": "string", "enum": []string{"local", "gemini", "fal"}},
				"modelId":           map[string]any{"type": "string"},
				"prompt":            map[string]any{"type": "string"},
				"motionPreset":      map[string]any{"type": "string", "enum": []string{"whisper", "gentle", "atmospheric"}},
				"effectStyle":       map[string]any{"type": "string", "enum": []string{string(render.LoopStyleWarmGlow), string(render.LoopStyleRainMist), string(render.LoopStyleAmbientDrift), string(render.LoopStyleMicroParallax)}},
				"layerMode":         map[string]any{"type": "string", "enum": []string{string(render.LayerFullscreen), string(render.LayerArtCard)}},
				"motionSubtlety":    map[string]any{"type": "integer", "minimum": 0, "maximum": 100},
				"durationSec":       map[string]any{"type": "number", "minimum": loopgen.MinLoopDurationSec, "maximum": loopgen.MaxLoopDurationSec, "default": mixer.DefaultLoopDurationSec},
				"resolution":        map[string]any{"type": "string", "enum": []string{"720p", "1080p"}},
				"lockStartEndFrame": map[string]any{"type": "boolean"},
				"autoSeamPolish":    map[string]any{"type": "boolean"},
				"seamOverlapSec":    map[string]any{"type": "number", "minimum": 0, "maximum": render.MaxLoopOverlapSec},
				"followTrackBeat":   map[string]any{"type": "boolean"},
				"trackBpm":          map[string]any{"type": "number", "minimum": 0},
				"includeAudioRef":   map[string]any{"type": "boolean"},
				"confirmCostUsd":    map[string]any{"type": "number", "minimum": 0},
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
		if ctx != nil && ctx.Err() != nil {
			return CallToolResult{}, ctx.Err()
		}
		in, err := decodeLoopToolArgs[generateTrackLoopInput](raw, generateTrackLoopKeys, generateTrackLoopAliases)
		if err != nil {
			return CallToolResult{}, err
		}
		provID, err := validateLoopGenerateFields(in)
		if err != nil {
			return CallToolResult{}, InvalidParamsError(err.Error())
		}
		srcPath := strings.TrimSpace(in.SourcePath)
		spec := in.LoopSpec
		spec.ProviderID = provID

		// Note: ytmix mcp runs over local stdio for the local user's agent; mixer.GenerateLoop streams
		// sourcePath and outputPath via os.OpenRoot on their parent directories.
		res, err := mixer.GenerateLoop(ctx, mixer.LoopRequest{
			LoopSpec:   spec,
			AudioPath:  strings.TrimSpace(in.AudioPath),
			SourcePath: srcPath,
			SourceName: filepath.Base(srcPath),
			OutputPath: strings.TrimSpace(in.OutputPath),
		}, mixer.LoopOptions{
			CacheDir:             deps.LoopCacheDir,
			ProvidersConfigPath:  deps.ProvidersConfigPath,
			GOOS:                 deps.GOOS,
			Executor:             deps.Executor,
			LegacyFFmpegFallback: deps.LegacyFFmpegFallback,
		}, nil)
		if err != nil {
			return CallToolResult{}, err
		}

		outPath := res.OutputPath
		if outPath == "" {
			outPath = res.CachedPath
		}
		var effStyle string
		if res.ProviderID == loopgen.LocalProviderID || strings.TrimSpace(spec.EffectStyle) != "" {
			effStyle = string(render.NormalizeLocalLoopStyle(spec.EffectStyle))
		}
		return JSONToolResult(generateTrackLoopResult{
			OutputPath:     outPath,
			CachedPath:     res.CachedPath,
			ProviderID:     res.ProviderID,
			ModelID:        res.ModelID,
			DurationSec:    res.DurationSec,
			Width:          res.Width,
			Height:         res.Height,
			EffectStyle:    effStyle,
			LayerMode:      strings.ToLower(strings.TrimSpace(spec.LayerMode)),
			CostUSD:        res.CostUSD,
			FromCache:      res.FromCache,
			DetectedBPM:    res.DetectedBPM,
			HighConfidence: res.HighConfidence,
			SnappedBeats:   res.SnappedBeats,
		})
	})
}

func decodeLoopToolArgs[T any](raw json.RawMessage, canonicalKeys []string, legacyAliases map[string]string) (T, error) {
	var zero T
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, nullID) {
		return DecodeToolArgs[T](raw)
	}
	if !hasJSONObjectPrefix(trimmed) {
		return zero, InvalidParamsError("invalid tool arguments: expected JSON object")
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	var rawMap map[string]json.RawMessage
	if err := dec.Decode(&rawMap); err != nil {
		return zero, InvalidParamsError(fmt.Sprintf("invalid tool arguments: %v", err))
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return zero, InvalidParamsError("invalid tool arguments: unexpected trailing data")
	}

	allowed := make(map[string]bool, len(canonicalKeys))
	for _, k := range canonicalKeys {
		allowed[k] = true
	}
	normalized := make(map[string]json.RawMessage, len(rawMap))
	for k, v := range rawMap {
		if _, isLegacy := legacyAliases[k]; isLegacy {
			continue
		}
		if !allowed[k] {
			return zero, InvalidParamsError(fmt.Sprintf("invalid tool arguments: unknown field %q", k))
		}
		normalized[k] = v
	}
	for legacyKey, canonicalKey := range legacyAliases {
		val, ok := rawMap[legacyKey]
		if !ok {
			continue
		}
		if _, dup := rawMap[canonicalKey]; dup {
			return zero, InvalidParamsError(fmt.Sprintf("ambiguous parameters: cannot specify both %q and legacy alias %q", canonicalKey, legacyKey))
		}
		normalized[canonicalKey] = val
	}

	reencoded, err := json.Marshal(normalized)
	if err != nil {
		return zero, InvalidParamsError(fmt.Sprintf("invalid tool arguments: %v", err))
	}
	return DecodeToolArgs[T](reencoded)
}

func validateLoopEstimateFields(providerID string, durationSec float64, resolution string, trackBPM float64) (string, error) {
	provID := loopgen.NormalizeProviderID(providerID)
	switch provID {
	case loopgen.LocalProviderID, loopgen.GeminiProviderID, loopgen.FalProviderID:
	default:
		return "", fmt.Errorf("unsupported providerId %q", provID)
	}
	if math.IsNaN(durationSec) || math.IsInf(durationSec, 0) || (durationSec != 0 && (durationSec < loopgen.MinLoopDurationSec || durationSec > loopgen.MaxLoopDurationSec)) {
		return "", fmt.Errorf("durationSec must be 0 (auto/default %.1fs) or between %.0f and %.0f", mixer.DefaultLoopDurationSec, loopgen.MinLoopDurationSec, loopgen.MaxLoopDurationSec)
	}
	if res := strings.ToLower(strings.TrimSpace(resolution)); res != "" && res != "720p" && res != "1080p" {
		return "", fmt.Errorf("unsupported resolution %q (expected 720p or 1080p)", resolution)
	}
	if math.IsNaN(trackBPM) || math.IsInf(trackBPM, 0) || trackBPM < 0 {
		return "", errors.New("trackBpm must be a non-negative finite number")
	}
	return provID, nil
}

func validateLoopGenerateFields(in generateTrackLoopInput) (string, error) {
	if strings.TrimSpace(in.SourcePath) == "" {
		return "", errors.New("sourcePath is required")
	}
	provID, err := validateLoopEstimateFields(in.ProviderID, in.DurationSec, in.Resolution, in.TrackBPM)
	if err != nil {
		return "", err
	}
	if p := strings.ToLower(strings.TrimSpace(in.MotionPreset)); p != "" {
		switch loopgen.MotionPreset(p) {
		case loopgen.MotionWhisper, loopgen.MotionGentle, loopgen.MotionAtmospheric:
		default:
			return "", fmt.Errorf("unsupported motionPreset %q", in.MotionPreset)
		}
	}
	if es := strings.ToLower(strings.TrimSpace(in.EffectStyle)); es != "" {
		switch render.LocalLoopStyle(es) {
		case render.LoopStyleWarmGlow, render.LoopStyleRainMist, render.LoopStyleAmbientDrift, render.LoopStyleMicroParallax:
		default:
			return "", fmt.Errorf("unsupported effectStyle %q (expected warm-glow, rain-mist, ambient-drift, or micro-parallax)", in.EffectStyle)
		}
	}
	if lm := strings.ToLower(strings.TrimSpace(in.LayerMode)); lm != "" {
		switch render.TrackLayerMode(lm) {
		case render.LayerFullscreen, render.LayerArtCard:
		default:
			return "", fmt.Errorf("unsupported layerMode %q (expected fullscreen or card)", in.LayerMode)
		}
	}
	if in.MotionSubtlety < 0 || in.MotionSubtlety > 100 {
		return "", errors.New("motionSubtlety must be between 0 and 100")
	}
	if math.IsNaN(in.SeamOverlapSec) || math.IsInf(in.SeamOverlapSec, 0) || in.SeamOverlapSec < 0 || in.SeamOverlapSec > render.MaxLoopOverlapSec {
		return "", fmt.Errorf("seamOverlapSec must be between 0 and %.2f", render.MaxLoopOverlapSec)
	}
	if math.IsNaN(in.ConfirmCostUSD) || math.IsInf(in.ConfirmCostUSD, 0) || in.ConfirmCostUSD < 0 {
		return "", errors.New("confirmCostUsd must be a non-negative finite number")
	}
	return provID, nil
}
