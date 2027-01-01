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
	"net/url"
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

// GeminiOmniProvider calls the Google Gemini Interactions API (/v1beta/interactions) for
// gemini-omni-1.2-flash video generation using pure Go stdlib net/http.
// Note: live paid-account end-to-end execution requires a billed GEMINI_API_KEY and is not run in CI.
type GeminiOmniProvider struct {
	BaseURL      string
	HTTPClient   *http.Client
	PollInterval time.Duration
}

// NewGeminiOmniProvider returns a GeminiOmniProvider with sensible defaults.
func NewGeminiOmniProvider() *GeminiOmniProvider {
	return &GeminiOmniProvider{
		BaseURL:      defaultGeminiBase,
		HTTPClient:   &http.Client{Timeout: 120 * time.Second},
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
		MinDurationSec:         int(MinLoopDurationSec),
		MaxDurationSec:         int(MaxLoopDurationSec),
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

type geminiInteractionPart struct {
	Type     string `json:"type"`
	Data     string `json:"data,omitempty"`
	URI      string `json:"uri,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Text     string `json:"text,omitempty"`
}

type geminiInteractionResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
	OutputVideo *struct {
		Data     string `json:"data,omitempty"`
		URI      string `json:"uri,omitempty"`
		MimeType string `json:"mime_type,omitempty"`
	} `json:"output_video,omitempty"`
	Steps []struct {
		Type    string                  `json:"type"`
		Content []geminiInteractionPart `json:"content,omitempty"`
	} `json:"steps,omitempty"`
}

func (r geminiInteractionResponse) extractVideo() (b64Data, uri string) {
	if r.OutputVideo != nil {
		if r.OutputVideo.Data != "" || r.OutputVideo.URI != "" {
			return r.OutputVideo.Data, r.OutputVideo.URI
		}
	}
	for _, step := range r.Steps {
		for _, part := range step.Content {
			if strings.EqualFold(part.Type, "video") && (part.Data != "" || part.URI != "") {
				return part.Data, part.URI
			}
		}
	}
	return "", ""
}

func sameOriginHost(baseURL, targetURL string) bool {
	b, err1 := url.Parse(baseURL)
	t, err2 := url.Parse(targetURL)
	if err1 != nil || err2 != nil || b.Host == "" || t.Host == "" {
		return false
	}
	return strings.EqualFold(b.Host, t.Host)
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
		client = &http.Client{Timeout: 120 * time.Second}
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
	mimeType := strings.TrimSpace(req.SourceImageMIME)
	if mimeType == "" {
		mimeType = "image/png"
	}

	// Build Google Interactions API multimodal input list.
	// Per official Gemini Omni 1.2 Flash docs: passing two images enables first/last-frame
	// interpolation (3–10s), and duration must include the "s" suffix (e.g. "6s").
	var inputParts []map[string]string
	task := "image_to_video"
	if len(req.SourceImageBytes) > 0 {
		encoded := base64.StdEncoding.EncodeToString(req.SourceImageBytes)
		imgPart := map[string]string{
			"type":      "image",
			"data":      encoded,
			"mime_type": mimeType,
		}
		inputParts = append(inputParts, imgPart)
		if req.LockStartEndFrame {
			inputParts = append(inputParts, imgPart)
		}
	}
	if len(req.RefVideoBytes) > 0 {
		task = "reference_to_video"
		inputParts = append(inputParts, map[string]string{
			"type":      "video",
			"data":      base64.StdEncoding.EncodeToString(req.RefVideoBytes),
			"mime_type": "video/mp4",
		})
	}
	inputParts = append(inputParts, map[string]string{
		"type": "text",
		"text": BuildSubtleMotionPrompt(req.Prompt, req.MotionPreset, req.LockStartEndFrame),
	})

	durSecInt := max(3, min(10, int(math.Round(dur))))
	payload := map[string]any{
		"model":      model,
		"background": true,
		"store":      true,
		"response_format": map[string]any{
			"type":         "video",
			"duration":     fmt.Sprintf("%ds", durSecInt),
			"aspect_ratio": "16:9",
			"resolution":   res,
			"delivery":     "uri",
		},
		"generation_config": map[string]any{
			"video_config": map[string]any{
				"task": task,
			},
		},
		"input": inputParts,
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("marshal gemini interactions request: %w", err)
	}

	if onProgress != nil {
		onProgress(ProgressEvent{Stage: "submit", Fraction: 0.10, Message: "Submitting loop request to Gemini Omni 1.2 Flash..."})
	}

	submitURL := fmt.Sprintf("%s/interactions", baseURL)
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
	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return GenerateResult{}, fmt.Errorf("read gemini submit response: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return GenerateResult{}, fmt.Errorf("gemini API HTTP %d: %s", resp.StatusCode, RedactSecrets(strings.TrimSpace(string(respBody)), apiKey))
	}

	var op geminiInteractionResponse
	if err := json.Unmarshal(respBody, &op); err != nil {
		return GenerateResult{}, fmt.Errorf("parse gemini interaction response: %w", err)
	}

	// Poll GET /v1beta/interactions/{id} until status reaches terminal state.
	for attempt := 0; !strings.EqualFold(op.Status, "completed"); attempt++ {
		st := strings.ToLower(strings.TrimSpace(op.Status))
		if st == "failed" || st == "cancelled" || st == "canceled" {
			if op.Error != nil {
				return GenerateResult{}, fmt.Errorf("gemini generation error (%d): %s", op.Error.Code, RedactSecrets(op.Error.Message, apiKey))
			}
			return GenerateResult{}, fmt.Errorf("gemini interaction ended with status %q", op.Status)
		}
		if strings.TrimSpace(op.ID) == "" {
			return GenerateResult{}, errors.New("gemini interaction missing interaction id")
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

		pollURL := fmt.Sprintf("%s/interactions/%s", baseURL, url.PathEscape(strings.TrimLeft(op.ID, "/")))
		pollReq, err := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		if err != nil {
			return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
		}
		pollReq.Header.Set("x-goog-api-key", apiKey)

		pollResp, err := client.Do(pollReq)
		if err != nil {
			return GenerateResult{}, fmt.Errorf("gemini poll failed: %s", RedactSecrets(err.Error(), apiKey))
		}
		pollBody, err := io.ReadAll(io.LimitReader(pollResp.Body, 64<<20))
		_ = pollResp.Body.Close()
		if err != nil {
			return GenerateResult{}, fmt.Errorf("read gemini poll response: %w", err)
		}
		if pollResp.StatusCode < 200 || pollResp.StatusCode >= 300 {
			return GenerateResult{}, fmt.Errorf("gemini poll HTTP %d: %s", pollResp.StatusCode, RedactSecrets(strings.TrimSpace(string(pollBody)), apiKey))
		}
		op = geminiInteractionResponse{}
		if err := json.Unmarshal(pollBody, &op); err != nil {
			return GenerateResult{}, fmt.Errorf("parse gemini poll JSON: %w", err)
		}
	}

	if op.Error != nil {
		return GenerateResult{}, fmt.Errorf("gemini generation error (%d): %s", op.Error.Code, RedactSecrets(op.Error.Message, apiKey))
	}

	b64Data, videoURI := op.extractVideo()
	var videoBytes []byte
	switch {
	case b64Data != "":
		if req.OutputVideoWriter != nil {
			dec := base64.NewDecoder(base64.StdEncoding, strings.NewReader(b64Data))
			n, copyErr := io.Copy(req.OutputVideoWriter, io.LimitReader(dec, maxProviderVideoBytes+1))
			if copyErr != nil {
				return GenerateResult{}, fmt.Errorf("decode gemini inline video stream: %w", copyErr)
			}
			if n == 0 {
				return GenerateResult{}, errors.New("gemini inline video payload is empty")
			}
			if n > maxProviderVideoBytes {
				return GenerateResult{}, fmt.Errorf("gemini inline video payload exceeds %d bytes", maxProviderVideoBytes)
			}
		} else {
			videoBytes, err = base64.StdEncoding.DecodeString(b64Data)
			if err != nil {
				return GenerateResult{}, fmt.Errorf("decode gemini inline video bytes: %w", err)
			}
		}
	case videoURI != "":
		if onProgress != nil {
			onProgress(ProgressEvent{Stage: "download", Fraction: 0.92, Message: "Downloading generated loop..."})
		}
		dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURI, nil)
		if err != nil {
			return GenerateResult{}, errors.New(RedactSecrets(err.Error(), apiKey))
		}
		// Only attach x-goog-api-key when downloading from the Gemini API host itself, never cross-origin URLs.
		if sameOriginHost(baseURL, videoURI) {
			dlReq.Header.Set("x-goog-api-key", apiKey)
		}
		dlResp, err := client.Do(dlReq)
		if err != nil {
			return GenerateResult{}, fmt.Errorf("download gemini video failed: %s", RedactSecrets(err.Error(), apiKey))
		}
		if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
			_ = dlResp.Body.Close()
			return GenerateResult{}, fmt.Errorf("gemini video download HTTP %d", dlResp.StatusCode)
		}
		if req.OutputVideoWriter != nil {
			n, copyErr := io.Copy(req.OutputVideoWriter, io.LimitReader(dlResp.Body, maxProviderVideoBytes+1))
			_ = dlResp.Body.Close()
			if copyErr != nil {
				return GenerateResult{}, fmt.Errorf("stream gemini video download: %w", copyErr)
			}
			if n == 0 {
				return GenerateResult{}, errors.New("gemini video download is empty")
			}
			if n > maxProviderVideoBytes {
				return GenerateResult{}, fmt.Errorf("gemini video download exceeds %d bytes", maxProviderVideoBytes)
			}
		} else {
			videoBytes, err = io.ReadAll(io.LimitReader(dlResp.Body, maxProviderVideoBytes))
			_ = dlResp.Body.Close()
			if err != nil {
				return GenerateResult{}, fmt.Errorf("read gemini video stream: %w", err)
			}
		}
	default:
		return GenerateResult{}, errors.New("gemini interaction completed without video data or uri")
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
