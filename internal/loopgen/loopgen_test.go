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
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-gemini-secret" {
			http.Error(w, "invalid key test-gemini-secret", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, ":predictLongRunning"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "operations/loop-123",
				"done": false,
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/operations/loop-123"):
			if polls.Add(1) < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{"name": "operations/loop-123", "done": false})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "operations/loop-123",
				"done": true,
				"response": map[string]any{
					"videoBytes": base64.StdEncoding.EncodeToString([]byte("mp4-gemini-payload")),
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
	if string(res.VideoBytes) != "mp4-gemini-payload" {
		t.Fatalf("unexpected video payload: %q", string(res.VideoBytes))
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "minimax"):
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
}
