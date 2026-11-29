package loopgen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

const (
	// GeminiProviderID is the canonical provider ID for Google Gemini Omni 1.2 Flash.
	GeminiProviderID = "gemini"
	// DefaultGeminiModel is the default Gemini video loop model (replacing shut-down Veo 3.1 Preview).
	DefaultGeminiModel = "gemini-omni-1.2-flash"
	defaultGeminiBase  = "https://generativelanguage.googleapis.com/v1beta"
)

// GeminiOmniProvider implements Provider against the Google Gemini Omni 1.2 Flash Interactions API
// using pure Go stdlib net/http.
type GeminiOmniProvider struct {
	BaseURL      string
	HTTPClient   *http.Client
	PollInterval time.Duration
}

// NewGeminiOmniProvider returns a GeminiOmniProvider with sensible defaults.
func NewGeminiOmniProvider() *GeminiOmniProvider {
	return &GeminiOmniProvider{
		BaseURL:      defaultGeminiBase,
		HTTPClient:   &http.Client{Timeout: 90 * time.Second},
		PollInterval: 3 * time.Second,
	}
}

func (p *GeminiOmniProvider) ID() string          { return GeminiProviderID }
func (p *GeminiOmniProvider) DisplayName() string { return "Google Gemini Omni 1.2 Flash" }

func (p *GeminiOmniProvider) Capabilities() ProviderCapabilities {
	return ProviderCapabilities{
		SupportsFirstLastFrame: true,
		SupportsNativeLoopFlag: false,
		SupportsReferenceVideo: true,
		SupportsAudioReference: false,
		MinDurationSec:         3,
		MaxDurationSec:         10,
		RequiresAPIKey:         true,
	}
}

func (p *GeminiOmniProvider) EstimateCost(req GenerateRequest) CostEstimate {
	dur := ClampDurationSec(req.DurationSec)
	res := NormalizeResolution(req.Resolution)
	model := strings.TrimSpace(req.ModelID)
	if model == "" {
		model = DefaultGeminiModel
	}
	rate := 0.104 // 1080p ~$0.104/s
	if res == "720p" {
		rate = 0.070 // 720p ~$0.07/s
	}
	usd := math.Round(dur*rate*100) / 100
	return CostEstimate{
		ProviderID:   GeminiProviderID,
		ModelID:      model,
		DurationSec:  dur,
		Resolution:   res,
		EstimatedUSD: usd,
		Currency:     "USD",
		Summary:      fmt.Sprintf("~$%.2f (%s %.1fs @ %s)", usd, model, dur, res),
	}
}

type geminiSubmitResponse struct {
	Name  string `json:"name"`
	Done  bool   `json:"done"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
	Response *struct {
		VideoURL   string `json:"videoUrl,omitempty"`
		VideoBytes string `json:"videoBytes,omitempty"`
	} `json:"response,omitempty"`
}

func (p *GeminiOmniProvider) Generate(ctx context.Context, req GenerateRequest, onProgress ProgressFunc) (GenerateResult, error) {
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		return GenerateResult{}, errors.New("GEMINI_API_KEY is required for Google Gemini Omni 1.2 Flash")
	}
	if len(req.SourceImageBytes) == 0 && len(req.RefVideoBytes) == 0 {
		return GenerateResult{}, errors.New("a source image or reference video is required")
	}

	baseURL := strings.TrimRight(p.BaseURL, "/")
	if baseURL == "" {
		baseURL = defaultGeminiBase
	}
	client := p.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	pollInterval := p.PollInterval
	if pollInterval <= 0 {
		pollInterval = 3 * time.Second
	}

	model := strings.TrimSpace(req.ModelID)
	if model == "" {
		model = DefaultGeminiModel
	}
	dur := ClampDurationSec(req.DurationSec)
	res := NormalizeResolution(req.Resolution)
	mime := strings.TrimSpace(req.SourceImageMIME)
	if mime == "" {
		mime = "image/png"
	}

	prompt := BuildSubtleMotionPrompt(req.Prompt, req.MotionPreset, req.LockStartEndFrame)
	payload := map[string]any{
		"prompt":          prompt,
		"durationSeconds": dur,
		"resolution":      res,
		"aspectRatio":     "16:9",
	}
	if len(req.SourceImageBytes) > 0 {
		encoded := base64.StdEncoding.EncodeToString(req.SourceImageBytes)
		frameObj := map[string]string{"mimeType": mime, "data": encoded}
		payload["firstFrame"] = frameObj
		if req.LockStartEndFrame {
			payload["lastFrame"] = frameObj
		}
	}
	if len(req.RefVideoBytes) > 0 {
		payload["referenceVideo"] = map[string]string{
			"mimeType": "video/mp4",
			"data":     base64.StdEncoding.EncodeToString(req.RefVideoBytes),
		}
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("marshal gemini request: %w", err)
	}

	if onProgress != nil {
		onProgress(ProgressEvent{Stage: "submit", Fraction: 0.10, Message: "Submitting loop request to Gemini Omni 1.2 Flash..."})
	}

	submitURL := fmt.Sprintf("%s/models/%s:predictLongRunning", baseURL, model)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, submitURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", apiKey)

	resp, err := client.Do(httpReq)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("gemini submit failed: %s", RedactSecrets(err.Error(), apiKey))
	}
	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return GenerateResult{}, fmt.Errorf("read gemini submit response: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return GenerateResult{}, fmt.Errorf("gemini API HTTP %d: %s", resp.StatusCode, RedactSecrets(strings.TrimSpace(string(respBody)), apiKey))
	}

	var op geminiSubmitResponse
	if err := json.Unmarshal(respBody, &op); err != nil {
		return GenerateResult{}, fmt.Errorf("parse gemini operation response: %w", err)
	}

	// Poll until operation completes.
	for attempt := 0; !op.Done; attempt++ {
		if op.Name == "" {
			return GenerateResult{}, errors.New("gemini operation missing operation name")
		}
		if onProgress != nil {
			frac := math.Min(0.85, 0.20+0.08*float64(attempt))
			onProgress(ProgressEvent{Stage: "poll", Fraction: frac, Message: "Rendering seamless loop on Gemini Omni 1.2 Flash..."})
		}
		select {
		case <-ctx.Done():
			return GenerateResult{}, ctx.Err()
		case <-time.After(pollInterval):
		}

		pollURL := fmt.Sprintf("%s/%s", baseURL, strings.TrimLeft(op.Name, "/"))
		pollReq, err := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		if err != nil {
			return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
		}
		pollReq.Header.Set("x-goog-api-key", apiKey)

		pollResp, err := client.Do(pollReq)
		if err != nil {
			return GenerateResult{}, fmt.Errorf("gemini poll failed: %s", RedactSecrets(err.Error(), apiKey))
		}
		pollBody, err := io.ReadAll(io.LimitReader(pollResp.Body, 4<<20))
		_ = pollResp.Body.Close()
		if err != nil {
			return GenerateResult{}, fmt.Errorf("read gemini poll response: %w", err)
		}
		if pollResp.StatusCode < 200 || pollResp.StatusCode >= 300 {
			return GenerateResult{}, fmt.Errorf("gemini poll HTTP %d: %s", pollResp.StatusCode, RedactSecrets(strings.TrimSpace(string(pollBody)), apiKey))
		}
		op = geminiSubmitResponse{}
		if err := json.Unmarshal(pollBody, &op); err != nil {
			return GenerateResult{}, fmt.Errorf("parse gemini poll JSON: %w", err)
		}
	}

	if op.Error != nil {
		return GenerateResult{}, fmt.Errorf("gemini generation error (%d): %s", op.Error.Code, RedactSecrets(op.Error.Message, apiKey))
	}
	if op.Response == nil {
		return GenerateResult{}, errors.New("gemini completed without video payload")
	}

	var videoBytes []byte
	switch {
	case op.Response.VideoBytes != "":
		videoBytes, err = base64.StdEncoding.DecodeString(op.Response.VideoBytes)
		if err != nil {
			return GenerateResult{}, fmt.Errorf("decode gemini inline video bytes: %w", err)
		}
	case op.Response.VideoURL != "":
		if onProgress != nil {
			onProgress(ProgressEvent{Stage: "download", Fraction: 0.92, Message: "Downloading generated loop..."})
		}
		dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, op.Response.VideoURL, nil)
		if err != nil {
			return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
		}
		dlReq.Header.Set("x-goog-api-key", apiKey)
		dlResp, err := client.Do(dlReq)
		if err != nil {
			return GenerateResult{}, fmt.Errorf("download gemini video failed: %s", RedactSecrets(err.Error(), apiKey))
		}
		videoBytes, err = io.ReadAll(io.LimitReader(dlResp.Body, 128<<20))
		_ = dlResp.Body.Close()
		if err != nil {
			return GenerateResult{}, fmt.Errorf("read gemini video stream: %w", err)
		}
		if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
			return GenerateResult{}, fmt.Errorf("gemini video download HTTP %d", dlResp.StatusCode)
		}
	default:
		return GenerateResult{}, errors.New("gemini response contained neither videoBytes nor videoUrl")
	}

	est := p.EstimateCost(req)
	if onProgress != nil {
		onProgress(ProgressEvent{Stage: "complete", Fraction: 1.0, Message: "Loop generated."})
	}
	return GenerateResult{
		VideoBytes:  videoBytes,
		ProviderID:  GeminiProviderID,
		ModelID:     model,
		DurationSec: dur,
		CostUSD:     est.EstimatedUSD,
	}, nil
}
