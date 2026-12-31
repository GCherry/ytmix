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
	// FalProviderID is the canonical provider ID for the fal.ai Queue API aggregator.
	FalProviderID = "fal"
	// DefaultFalModel is MiniMax H3 Max on fal.ai (<3s turnaround for 5s clips).
	DefaultFalModel = "fal-ai/minimax-h3-max"
	defaultFalBase  = "https://queue.fal.run"
)

// FalQueueProvider implements Provider against the fal.ai Queue API over stdlib net/http,
// unlocking MiniMax H3 Max, Kling V3/4.0, Seedance 2.5, Wan 3.0, and Luma Ray 2 behind one FAL_KEY.
type FalQueueProvider struct {
	BaseURL      string
	HTTPClient   *http.Client
	PollInterval time.Duration
}

// NewFalQueueProvider returns a FalQueueProvider with sensible defaults.
func NewFalQueueProvider() *FalQueueProvider {
	return &FalQueueProvider{
		BaseURL:      defaultFalBase,
		HTTPClient:   &http.Client{Timeout: 90 * time.Second},
		PollInterval: 2 * time.Second,
	}
}

func (p *FalQueueProvider) ID() string          { return FalProviderID }
func (p *FalQueueProvider) DisplayName() string { return "fal.ai Queue API (Multi-Model)" }

func (p *FalQueueProvider) Capabilities() ProviderCapabilities {
	return ProviderCapabilities{
		SupportsFirstLastFrame: true,
		SupportsNativeLoopFlag: true,
		SupportsReferenceVideo: true,
		SupportsAudioReference: true,
		MinDurationSec:         int(MinLoopDurationSec),
		MaxDurationSec:         int(MaxLoopDurationSec),
		RequiresAPIKey:         true,
	}
}

func (p *FalQueueProvider) EstimateCost(req GenerateRequest) CostEstimate {
	dur := ClampDurationSec(req.DurationSec)
	res := NormalizeResolution(req.Resolution)
	model := strings.TrimSpace(req.ModelID)
	if model == "" {
		model = DefaultFalModel
	}
	rate := 0.12
	lower := strings.ToLower(model)
	switch {
	case strings.Contains(lower, "minimax"):
		rate = 0.08
		if res == "1080p" {
			rate = 0.11
		}
	case strings.Contains(lower, "kling"):
		rate = 0.15
	case strings.Contains(lower, "seedance"):
		rate = 0.135
	case strings.Contains(lower, "luma"):
		rate = 0.19
	case strings.Contains(lower, "wan"):
		rate = 0.10
		if res == "1080p" {
			rate = 0.18
		}
	}
	usd := math.Round(dur*rate*100) / 100
	return CostEstimate{
		ProviderID:   FalProviderID,
		ModelID:      model,
		DurationSec:  dur,
		Resolution:   res,
		EstimatedUSD: usd,
		Currency:     "USD",
		Summary:      fmt.Sprintf("~$%.2f (%s %.1fs @ %s)", usd, model, dur, res),
	}
}

type falSubmitResp struct {
	RequestID   string `json:"request_id"`
	StatusURL   string `json:"status_url"`
	ResponseURL string `json:"response_url"`
}

type falStatusResp struct {
	Status      string `json:"status"`
	ResponseURL string `json:"response_url"`
	Error       string `json:"error,omitempty"`
}

type falResultResp struct {
	Video struct {
		URL string `json:"url"`
	} `json:"video"`
}

func (p *FalQueueProvider) Generate(ctx context.Context, req GenerateRequest, onProgress ProgressFunc) (GenerateResult, error) {
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		return GenerateResult{}, errors.New("FAL_KEY is required for fal.ai Queue API")
	}
	if len(req.SourceImageBytes) == 0 && len(req.RefVideoBytes) == 0 {
		return GenerateResult{}, errors.New("a source image or reference video is required")
	}

	baseURL := strings.TrimRight(p.BaseURL, "/")
	if baseURL == "" {
		baseURL = defaultFalBase
	}
	client := p.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	pollInterval := p.PollInterval
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}

	model := strings.TrimSpace(req.ModelID)
	if model == "" {
		model = DefaultFalModel
	}
	dur := ClampDurationSec(req.DurationSec)
	res := NormalizeResolution(req.Resolution)
	mime := strings.TrimSpace(req.SourceImageMIME)
	if mime == "" {
		mime = "image/png"
	}

	durInt := max(3, min(10, int(math.Round(dur))))
	var durVal any = fmt.Sprintf("%d", durInt)
	if strings.Contains(strings.ToLower(model), "kling/v4") {
		durVal = durInt
	}
	payload := map[string]any{
		"prompt":       BuildSubtleMotionPrompt(req.Prompt, req.MotionPreset, req.LockStartEndFrame),
		"duration":     durVal,
		"aspect_ratio": "16:9",
		"resolution":   res,
	}
	if len(req.SourceImageBytes) > 0 {
		dataURI := fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(req.SourceImageBytes))
		payload["image_url"] = dataURI
		if req.LockStartEndFrame {
			payload["end_image_url"] = dataURI
		}
	}
	if len(req.RefVideoBytes) > 0 {
		payload["video_url"] = "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(req.RefVideoBytes)
	}
	if strings.Contains(strings.ToLower(model), "luma") && req.LockStartEndFrame {
		payload["loop"] = true
	}
	if len(req.RefAudioBytes) > 0 {
		payload["audio_url"] = "data:audio/mpeg;base64," + base64.StdEncoding.EncodeToString(req.RefAudioBytes)
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("marshal fal request: %w", err)
	}

	if onProgress != nil {
		onProgress(ProgressEvent{Stage: "submit", Fraction: 0.10, Message: fmt.Sprintf("Submitting loop to %s...", model)})
	}

	submitURL := fmt.Sprintf("%s/%s", baseURL, strings.TrimLeft(model, "/"))
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, submitURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Key "+apiKey)

	resp, err := client.Do(httpReq)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("fal submit failed: %s", RedactSecrets(err.Error(), apiKey))
	}
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if err != nil {
		return GenerateResult{}, fmt.Errorf("read fal submit response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return GenerateResult{}, fmt.Errorf("fal API HTTP %d: %s", resp.StatusCode, RedactSecrets(strings.TrimSpace(string(respBody)), apiKey))
	}

	var sub falSubmitResp
	if err := json.Unmarshal(respBody, &sub); err != nil {
		return GenerateResult{}, fmt.Errorf("parse fal submit JSON: %w", err)
	}
	statusURL := sub.StatusURL
	responseURL := sub.ResponseURL
	if statusURL == "" && sub.RequestID != "" {
		statusURL = fmt.Sprintf("%s/%s/requests/%s/status", baseURL, strings.TrimLeft(model, "/"), sub.RequestID)
	}
	if responseURL == "" && sub.RequestID != "" {
		responseURL = fmt.Sprintf("%s/%s/requests/%s", baseURL, strings.TrimLeft(model, "/"), sub.RequestID)
	}
	if statusURL == "" || responseURL == "" {
		return GenerateResult{}, errors.New("fal submit response missing status/response URLs")
	}

	for attempt := 0; ; attempt++ {
		if onProgress != nil {
			frac := math.Min(0.85, 0.20+0.10*float64(attempt))
			onProgress(ProgressEvent{Stage: "poll", Fraction: frac, Message: fmt.Sprintf("Waiting on %s...", model)})
		}
		select {
		case <-ctx.Done():
			return GenerateResult{}, ctx.Err()
		case <-time.After(pollInterval):
		}

		stReq, err := http.NewRequestWithContext(ctx, http.MethodGet, statusURL, nil)
		if err != nil {
			return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
		}
		if sameOriginHost(baseURL, statusURL) {
			stReq.Header.Set("Authorization", "Key "+apiKey)
		}
		stResp, err := client.Do(stReq)
		if err != nil {
			return GenerateResult{}, fmt.Errorf("fal poll failed: %s", RedactSecrets(err.Error(), apiKey))
		}
		stBody, err := io.ReadAll(io.LimitReader(stResp.Body, 2<<20))
		_ = stResp.Body.Close()
		if err != nil {
			return GenerateResult{}, fmt.Errorf("read fal poll response: %w", err)
		}
		if stResp.StatusCode < 200 || stResp.StatusCode >= 300 {
			return GenerateResult{}, fmt.Errorf("fal poll HTTP %d: %s", stResp.StatusCode, RedactSecrets(strings.TrimSpace(string(stBody)), apiKey))
		}
		var st falStatusResp
		if err := json.Unmarshal(stBody, &st); err != nil {
			return GenerateResult{}, fmt.Errorf("parse fal status JSON: %w", err)
		}
		if st.ResponseURL != "" {
			responseURL = st.ResponseURL
		}
		switch strings.ToUpper(strings.TrimSpace(st.Status)) {
		case "COMPLETED":
			goto fetchResult
		case "FAILED", "CANCELLED":
			return GenerateResult{}, fmt.Errorf("fal job %s: %s", st.Status, RedactSecrets(st.Error, apiKey))
		}
	}

fetchResult:
	resReq, err := http.NewRequestWithContext(ctx, http.MethodGet, responseURL, nil)
	if err != nil {
		return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
	}
	if sameOriginHost(baseURL, responseURL) {
		resReq.Header.Set("Authorization", "Key "+apiKey)
	}
	resResp, err := client.Do(resReq)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("fal result fetch failed: %s", RedactSecrets(err.Error(), apiKey))
	}
	resBody, err := io.ReadAll(io.LimitReader(resResp.Body, 4<<20))
	_ = resResp.Body.Close()
	if err != nil {
		return GenerateResult{}, fmt.Errorf("read fal result JSON: %w", err)
	}
	if resResp.StatusCode < 200 || resResp.StatusCode >= 300 {
		return GenerateResult{}, fmt.Errorf("fal result HTTP %d", resResp.StatusCode)
	}

	var out falResultResp
	if err := json.Unmarshal(resBody, &out); err != nil {
		return GenerateResult{}, fmt.Errorf("parse fal result JSON: %w", err)
	}
	if strings.TrimSpace(out.Video.URL) == "" {
		return GenerateResult{}, errors.New("fal result missing video.url")
	}

	if onProgress != nil {
		onProgress(ProgressEvent{Stage: "download", Fraction: 0.92, Message: "Downloading generated loop..."})
	}
	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, out.Video.URL, nil)
	if err != nil {
		return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
	}
	dlResp, err := client.Do(dlReq)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("download fal video failed: %s", RedactSecrets(err.Error(), apiKey))
	}
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		_ = dlResp.Body.Close()
		return GenerateResult{}, fmt.Errorf("fal video download HTTP %d", dlResp.StatusCode)
	}
	var videoBytes []byte
	if req.OutputVideoWriter != nil {
		n, copyErr := io.Copy(req.OutputVideoWriter, io.LimitReader(dlResp.Body, maxProviderVideoBytes+1))
		_ = dlResp.Body.Close()
		if copyErr != nil {
			return GenerateResult{}, fmt.Errorf("stream fal video download: %w", copyErr)
		}
		if n == 0 {
			return GenerateResult{}, errors.New("fal video download is empty")
		}
		if n > maxProviderVideoBytes {
			return GenerateResult{}, fmt.Errorf("fal video download exceeds %d bytes", maxProviderVideoBytes)
		}
	} else {
		videoBytes, err = io.ReadAll(io.LimitReader(dlResp.Body, maxProviderVideoBytes))
		_ = dlResp.Body.Close()
		if err != nil {
			return GenerateResult{}, fmt.Errorf("read fal video stream: %w", err)
		}
	}

	est := p.EstimateCost(req)
	if onProgress != nil {
		onProgress(ProgressEvent{Stage: "complete", Fraction: 1.0, Message: "Loop generated."})
	}
	return GenerateResult{
		VideoBytes:  videoBytes,
		ProviderID:  FalProviderID,
		ModelID:     model,
		DurationSec: dur,
		CostUSD:     est.EstimatedUSD,
	}, nil
}
