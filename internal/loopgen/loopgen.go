package loopgen

import (
	"context"
	"fmt"
	"math"
	"strings"
)

// MotionPreset selects subtle-motion prompt scaffolding for AI video generation.
type MotionPreset string

const (
	// MotionWhisper constrains motion to imperceptible ambient micro-movement on a locked tripod.
	MotionWhisper MotionPreset = "whisper"
	// MotionGentle allows subtle environmental motion (rain, candlelight, clouds, foliage) on a fixed horizon.
	MotionGentle MotionPreset = "gentle"
	// MotionAtmospheric permits gentle breathing dolly motion returning smoothly to the opening frame.
	MotionAtmospheric MotionPreset = "atmospheric"
)

// ProviderCapabilities describes what a loop generation provider supports.
type ProviderCapabilities struct {
	SupportsFirstLastFrame bool `json:"supportsFirstLastFrame"`
	SupportsNativeLoopFlag bool `json:"supportsNativeLoopFlag"`
	SupportsReferenceVideo bool `json:"supportsReferenceVideo"`
	SupportsAudioReference bool `json:"supportsAudioReference"`
	MinDurationSec         int  `json:"minDurationSec"`
	MaxDurationSec         int  `json:"maxDurationSec"`
	RequiresAPIKey         bool `json:"requiresApiKey"`
}

// GenerateRequest captures all parameters needed to estimate or generate a seamless loop.
type GenerateRequest struct {
	ProviderID        string       `json:"providerId"`
	ModelID           string       `json:"modelId"`
	SourceImagePath   string       `json:"sourceImagePath,omitempty"`
	SourceImageBytes  []byte       `json:"-"`
	SourceImageMIME   string       `json:"sourceImageMime,omitempty"`
	RefVideoPath      string       `json:"refVideoPath,omitempty"`
	RefVideoBytes     []byte       `json:"-"`
	RefAudioBytes     []byte       `json:"-"`
	Prompt            string       `json:"prompt"`
	MotionPreset      MotionPreset `json:"motionPreset"`
	MotionSubtlety    int          `json:"motionSubtlety"` // 0..100
	DurationSec       float64      `json:"durationSec"`    // 3..10s
	Resolution        string       `json:"resolution"`     // "720p" or "1080p"
	LockStartEndFrame bool         `json:"lockStartEndFrame"`
	AutoSeamPolish    bool         `json:"autoSeamPolish"`
	SeamOverlapSec    float64      `json:"seamOverlapSec"`
	FollowTrackBeat   bool         `json:"followTrackBeat"`
	TrackBPM          float64      `json:"trackBpm"`
	APIKey            string       `json:"-"`
}

// CostEstimate describes the pre-flight USD cost estimate before dispatching a generation job.
type CostEstimate struct {
	ProviderID   string  `json:"providerId"`
	ModelID      string  `json:"modelId"`
	DurationSec  float64 `json:"durationSec"`
	Resolution   string  `json:"resolution"`
	EstimatedUSD float64 `json:"estimatedUsd"`
	Currency     string  `json:"currency"`
	Summary      string  `json:"summary"`
	Cached       bool    `json:"cached"`
}

// ProgressEvent reports asynchronous loop generation progress (for SSE streaming or CLI status).
type ProgressEvent struct {
	Stage    string  `json:"stage"`
	Fraction float64 `json:"fraction"`
	Message  string  `json:"message"`
}

// ProgressFunc receives live asynchronous progress updates from a Provider.
type ProgressFunc func(ProgressEvent)

// GenerateResult returns raw generated MP4 bytes and metadata from a Provider.
type GenerateResult struct {
	VideoBytes  []byte  `json:"-"`
	ProviderID  string  `json:"providerId"`
	ModelID     string  `json:"modelId"`
	DurationSec float64 `json:"durationSec"`
	CostUSD     float64 `json:"costUsd"`
	CacheKey    string  `json:"cacheKey"`
	FromCache   bool    `json:"fromCache"`
}

// Provider defines the boundary for pluggable pure-Go BYOK video loop providers.
type Provider interface {
	ID() string
	DisplayName() string
	Capabilities() ProviderCapabilities
	EstimateCost(req GenerateRequest) CostEstimate
	Generate(ctx context.Context, req GenerateRequest, onProgress ProgressFunc) (GenerateResult, error)
}

// NormalizeMotionPreset maps empty or unknown preset names to MotionGentle.
func NormalizeMotionPreset(p MotionPreset, subtlety int) MotionPreset {
	switch MotionPreset(strings.ToLower(strings.TrimSpace(string(p)))) {
	case MotionWhisper:
		return MotionWhisper
	case MotionGentle:
		return MotionGentle
	case MotionAtmospheric:
		return MotionAtmospheric
	default:
		if subtlety > 0 && subtlety <= 30 {
			return MotionWhisper
		}
		if subtlety >= 65 {
			return MotionAtmospheric
		}
		return MotionGentle
	}
}

// ClampDurationSec clamps loop duration to [3.0, 10.0] seconds with a 5.0s default.
func ClampDurationSec(d float64) float64 {
	if math.IsNaN(d) || math.IsInf(d, 0) || d <= 0 {
		return 5.0
	}
	if d < 3.0 {
		return 3.0
	}
	if d > 10.0 {
		return 10.0
	}
	return math.Round(d*100) / 100
}

// NormalizeResolution returns "720p" or "1080p" (defaulting to "1080p").
func NormalizeResolution(res string) string {
	if strings.EqualFold(strings.TrimSpace(res), "720p") {
		return "720p"
	}
	return "1080p"
}

// BuildSubtleMotionPrompt wraps the user's short creative note with deterministic subtle-motion
// scaffolding designed to prevent camera drift, jump cuts, and flickering on 3-10s seamless loops.
func BuildSubtleMotionPrompt(userPrompt string, preset MotionPreset, lockStartEnd bool) string {
	note := strings.TrimSpace(userPrompt)
	if note == "" {
		note = "subtle ambient atmospheric motion, gentle light shimmer"
	}
	var prefix string
	switch NormalizeMotionPreset(preset, 40) {
	case MotionWhisper:
		prefix = "Locked tripod camera, zero camera movement, zero cuts. Preserve exact composition, lighting, and framing of the input image. Animate only imperceptible ambient micro-motion:"
	case MotionAtmospheric:
		prefix = "Ultra-smooth cinematic breathing drift with zero cuts, preserving subject identity and color palette. Animate subtle atmospheric motion:"
	default:
		prefix = "Fixed horizon, locked tripod framing, zero cuts. Preserve artwork composition and lighting while animating gentle cinemagraph motion:"
	}
	suffix := "Smooth cyclical loop."
	if lockStartEnd {
		suffix = "Smooth cyclical motion returning identically to the opening frame with no jump cut."
	}
	return fmt.Sprintf("%s %s. %s", prefix, strings.TrimRight(note, "."), suffix)
}
