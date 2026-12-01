package loopgen

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheDeterminismAndRoundTrip(t *testing.T) {
	cache, err := NewCache(t.TempDir())
	if err != nil {
		t.Fatalf("NewCache error: %v", err)
	}
	req := GenerateRequest{
		ProviderID:        GeminiProviderID,
		ModelID:           DefaultGeminiModel,
		Prompt:            "gentle rain on window",
		MotionPreset:      MotionGentle,
		MotionSubtlety:    40,
		DurationSec:       5.71,
		Resolution:        "1080p",
		LockStartEndFrame: true,
	}
	k1 := ComputeCacheKey(req, []byte("img-a"), nil)
	k2 := ComputeCacheKey(req, []byte("img-a"), nil)
	k3 := ComputeCacheKey(req, []byte("img-b"), nil)
	if k1 != k2 || k1 == k3 {
		t.Fatalf("unexpected cache keys: k1=%s k2=%s k3=%s", k1, k2, k3)
	}
	reqStyle := req
	reqStyle.EffectStyle = "rain-mist"
	if ComputeCacheKey(reqStyle, []byte("img-a"), nil) == k1 {
		t.Fatal("expected EffectStyle change to produce a distinct cache key")
	}
	reqCard := req
	reqCard.LayerMode = "card"
	if ComputeCacheKey(reqCard, []byte("img-a"), nil) == k1 {
		t.Fatal("expected LayerMode change to produce a distinct cache key")
	}

	if _, _, ok := cache.Lookup(k1); ok {
		t.Fatalf("expected cache miss before Store")
	}
	savedPath, err := cache.Store(k1, []byte("fake-mp4-bytes"), CacheMetadata{
		ProviderID:  GeminiProviderID,
		ModelID:     DefaultGeminiModel,
		Prompt:      req.Prompt,
		DurationSec: req.DurationSec,
		Resolution:  req.Resolution,
		CostUSD:     0.59,
	})
	if err != nil {
		t.Fatalf("Store error: %v", err)
	}
	gotPath, meta, ok := cache.Lookup(k1)
	if !ok || gotPath != savedPath || meta.ModelID != DefaultGeminiModel {
		t.Fatalf("cache hit mismatch: ok=%v path=%q meta=%+v", ok, gotPath, meta)
	}

	// Verify LRU eviction removes oldest entry when MaxBytes is exceeded.
	cache.MaxBytes = 500
	time.Sleep(15 * time.Millisecond)
	if _, err := cache.Store(k3, make([]byte, 300), CacheMetadata{ProviderID: LocalProviderID}); err != nil {
		t.Fatalf("Store(k3): %v", err)
	}
	if _, _, ok := cache.Lookup(k1); ok {
		t.Fatalf("expected oldest cache key k1 to be evicted once MaxBytes exceeded")
	}
	if _, _, ok := cache.Lookup(k3); !ok {
		t.Fatalf("expected newest cache key k3 to remain cached")
	}
}

func TestEstimateCostUnified(t *testing.T) {
	if est := EstimateCost(GenerateRequest{ProviderID: "", DurationSec: 6}); est.ProviderID != LocalProviderID || est.EstimatedUSD != 0 {
		t.Fatalf("unexpected local estimate: %+v", est)
	}
	if est := EstimateCost(GenerateRequest{ProviderID: GeminiProviderID, DurationSec: 5, Resolution: "1080p"}); est.EstimatedUSD != 0.52 {
		t.Fatalf("unexpected gemini estimate: %+v", est)
	}
	if est := EstimateCost(GenerateRequest{ProviderID: FalProviderID, ModelID: DefaultFalModel, DurationSec: 5, Resolution: "1080p"}); est.EstimatedUSD != 0.55 {
		t.Fatalf("unexpected fal estimate: %+v", est)
	}
}

func TestCredentialsPrecedencePermissionsAndRedaction(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "providers.json")
	if err := SaveProviderKeys(cfgPath, ProviderKeys{GeminiAPIKey: "cfg-secret-1234", FalKey: "fal-cfg-5678"}, true); err != nil {
		t.Fatalf("SaveProviderKeys error: %v", err)
	}
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Fatalf("expected 0600 permissions, got %o", perm)
		}
	}

	t.Setenv("YTMIX_GEMINI_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("YTMIX_FAL_KEY", "")
	t.Setenv("FAL_KEY", "")

	keys, status := ResolveProviderKeys(cfgPath)
	if keys.GeminiAPIKey != "cfg-secret-1234" || status.GeminiSource != "config" {
		t.Fatalf("expected config fallback, got keys=%+v status=%+v", keys, status)
	}

	t.Setenv("GEMINI_API_KEY", "env-secret-9999")
	keys, status = ResolveProviderKeys(cfgPath)
	if keys.GeminiAPIKey != "env-secret-9999" || status.GeminiSource != "env" {
		t.Fatalf("expected env precedence, got keys=%+v status=%+v", keys, status)
	}

	redacted := RedactSecrets("failed calling API with env-secret-9999 and fal-cfg-5678", keys.GeminiAPIKey, keys.FalKey)
	if strings.Contains(redacted, "env-secret-9999") || strings.Contains(redacted, "fal-cfg-5678") {
		t.Fatalf("secret leaked after RedactSecrets: %q", redacted)
	}
}

func TestGeminiOmniProviderHappyPathAndSanitizedErrors(t *testing.T) {
	// Separate CDN server verifies x-goog-api-key is NOT sent to cross-origin video URIs.
	var cdnSawKey atomic.Bool
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "" {
			cdnSawKey.Store(true)
		}
		_, _ = w.Write([]byte("mp4-gemini-cdn-payload"))
	}))
	defer cdn.Close()

	var polls atomic.Int32
	var gotDuration string
	var gotImageCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-gemini-secret" {
			http.Error(w, "invalid key test-gemini-secret", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/interactions":
			var body struct {
				Model          string `json:"model"`
				ResponseFormat struct {
					Duration string `json:"duration"`
				} `json:"response_format"`
				Input []struct {
					Type string `json:"type"`
				} `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			gotDuration = body.ResponseFormat.Duration
			gotImageCount = 0
			for _, p := range body.Input {
				if p.Type == "image" {
					gotImageCount++
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "inter_123",
				"status": "in_progress",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/interactions/inter_123":
			if polls.Add(1) < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": "inter_123", "status": "in_progress"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "inter_123",
				"status": "completed",
				"steps": []map[string]any{
					{
						"type": "model_output",
						"content": []map[string]any{
							{"type": "video", "uri": cdn.URL + "/loop.mp4"},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prov := NewGeminiOmniProvider()
	prov.BaseURL = srv.URL
	prov.PollInterval = 5 * time.Millisecond

	est := prov.EstimateCost(GenerateRequest{DurationSec: 5, Resolution: "1080p"})
	if est.EstimatedUSD != 0.52 {
		t.Fatalf("expected $0.52 for 5s 1080p, got $%.2f", est.EstimatedUSD)
	}

	res, err := prov.Generate(context.Background(), GenerateRequest{
		SourceImageBytes:  []byte("png"),
		Prompt:            "warm coffee steam",
		DurationSec:       5,
		Resolution:        "1080p",
		LockStartEndFrame: true,
		APIKey:            "test-gemini-secret",
	}, nil)
	if err != nil {
		t.Fatalf("Gemini Generate failed: %v", err)
	}
	if gotDuration != "5s" || gotImageCount != 2 {
		t.Fatalf("unexpected Interactions API payload: duration=%q images=%d", gotDuration, gotImageCount)
	}
	if string(res.VideoBytes) != "mp4-gemini-cdn-payload" {
		t.Fatalf("unexpected video payload: %q", string(res.VideoBytes))
	}
	if cdnSawKey.Load() {
		t.Fatal("x-goog-api-key was leaked to cross-origin CDN download URL")
	}

	// Verify inline base64 decoding path as well.
	inlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":     "inter_inline",
			"status": "completed",
			"output_video": map[string]any{
				"data": base64.StdEncoding.EncodeToString([]byte("mp4-inline-bytes")),
			},
		})
	}))
	defer inlineSrv.Close()
	provInline := NewGeminiOmniProvider()
	provInline.BaseURL = inlineSrv.URL
	resInline, err := provInline.Generate(context.Background(), GenerateRequest{
		SourceImageBytes: []byte("png"),
		APIKey:           "test-gemini-secret",
	}, nil)
	if err != nil || string(resInline.VideoBytes) != "mp4-inline-bytes" {
		t.Fatalf("inline decode failed: err=%v payload=%q", err, string(resInline.VideoBytes))
	}

	// Verify API key is redacted from error strings on 401.
	_, err = prov.Generate(context.Background(), GenerateRequest{
		SourceImageBytes: []byte("png"),
		APIKey:           "wrong-secret-key",
	}, nil)
	if err == nil || strings.Contains(err.Error(), "wrong-secret-key") {
		t.Fatalf("expected sanitized 401 error, got: %v", err)
	}
}

func TestFalQueueProviderHappyPath(t *testing.T) {
	var srvURL string
	var sawVideoURL, sawAudioURL bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "minimax"):
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if v, ok := body["video_url"].(string); ok && strings.HasPrefix(v, "data:video/mp4;base64,") {
				sawVideoURL = true
			}
			if v, ok := body["audio_url"].(string); ok && strings.HasPrefix(v, "data:audio/mpeg;base64,") {
				sawAudioURL = true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request_id":   "req-1",
				"status_url":   srvURL + "/status/req-1",
				"response_url": srvURL + "/result/req-1",
			})
		case r.URL.Path == "/status/req-1":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "COMPLETED"})
		case r.URL.Path == "/result/req-1":
			_ = json.NewEncoder(w).Encode(map[string]any{"video": map[string]any{"url": srvURL + "/video.mp4"}})
		case r.URL.Path == "/video.mp4":
			_, _ = w.Write([]byte("mp4-fal-payload"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	prov := NewFalQueueProvider()
	prov.BaseURL = srv.URL
	prov.PollInterval = 5 * time.Millisecond

	res, err := prov.Generate(context.Background(), GenerateRequest{
		SourceImageBytes:  []byte("png"),
		RefVideoBytes:     []byte("ref-mp4"),
		RefAudioBytes:     []byte("ref-mp3"),
		ModelID:           DefaultFalModel,
		DurationSec:       5,
		Resolution:        "1080p",
		LockStartEndFrame: true,
		APIKey:            "fal-secret-key",
	}, nil)
	if err != nil {
		t.Fatalf("Fal Generate failed: %v", err)
	}
	if string(res.VideoBytes) != "mp4-fal-payload" {
		t.Fatalf("unexpected fal video payload: %q", string(res.VideoBytes))
	}
	if !sawVideoURL || !sawAudioURL {
		t.Fatalf("expected fal payload to serialize video_url and audio_url, got video=%v audio=%v", sawVideoURL, sawAudioURL)
	}
}
