package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GCherry/ytmix/internal/loopgen"
)

func TestProvidersEndpointLoopbackIsolationAndMasking(t *testing.T) {
	t.Setenv("YTMIX_GEMINI_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("YTMIX_FAL_KEY", "")
	t.Setenv("FAL_KEY", "")

	cfgPath := filepath.Join(t.TempDir(), "providers.json")

	// Non-loopback (--host 0.0.0.0) must reject GET and PUT /api/providers with 403 (ADR-0002).
	lanSrv, err := NewServer(Config{
		Host:                "0.0.0.0",
		WorkspaceDir:        t.TempDir(),
		LookPath:            func(s string) (string, error) { return "/usr/bin/" + s, nil },
		ProvidersConfigPath: cfgPath,
	})
	if err != nil {
		t.Fatalf("NewServer(lan): %v", err)
	}
	defer lanSrv.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/providers", nil)
	req.RemoteAddr = "192.168.1.50:12345"
	rr := httptest.NewRecorder()
	lanSrv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on LAN GET /api/providers, got %d (%s)", rr.Code, rr.Body.String())
	}

	// Loopback allows saving & reading masked status without ever echoing raw keys.
	localSrv, err := NewServer(Config{
		Host:                "127.0.0.1",
		WorkspaceDir:        t.TempDir(),
		LookPath:            func(s string) (string, error) { return "/usr/bin/" + s, nil },
		ProvidersConfigPath: cfgPath,
	})
	if err != nil {
		t.Fatalf("NewServer(local): %v", err)
	}
	defer localSrv.Close()

	putBody := `{"geminiApiKey":"super-secret-gemini-key","falKey":"super-secret-fal-key"}`
	putReq := httptest.NewRequest(http.MethodPut, "/api/providers", strings.NewReader(putBody))
	putReq.RemoteAddr = "127.0.0.1:54321"
	putReq.Header.Set("Content-Type", "application/json")
	putRR := httptest.NewRecorder()
	localSrv.Handler().ServeHTTP(putRR, putReq)
	if putRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on loopback PUT /api/providers, got %d (%s)", putRR.Code, putRR.Body.String())
	}
	if strings.Contains(putRR.Body.String(), "super-secret") {
		t.Fatalf("raw API key leaked in PUT /api/providers response: %s", putRR.Body.String())
	}
	var st loopgen.ProviderKeyStatus
	if err := json.Unmarshal(putRR.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !st.GeminiConfigured || st.GeminiSource != "config" || !st.FalConfigured || st.FalSource != "config" {
		t.Fatalf("unexpected provider status: %+v", st)
	}
}

func TestLoopEstimateEndpoint(t *testing.T) {
	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: t.TempDir(),
		LookPath:     func(s string) (string, error) { return "/usr/bin/" + s, nil },
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	cases := []struct {
		name     string
		body     string
		wantCost float64
	}{
		{name: "local is free", body: `{"providerId":"local","durationSec":6}`, wantCost: 0},
		{name: "gemini 5s 1080p", body: `{"providerId":"gemini","durationSec":5,"resolution":"1080p"}`, wantCost: 0.52},
		{name: "fal minimax 5s 1080p", body: `{"providerId":"fal","modelId":"fal-ai/minimax-h3-max","durationSec":5,"resolution":"1080p"}`, wantCost: 0.55},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/sessions/s1/tracks/t1/loop/estimate", bytes.NewBufferString(tc.body))
			req.RemoteAddr = "127.0.0.1:50000"
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d (%s)", rr.Code, rr.Body.String())
			}
			var est loopgen.CostEstimate
			if err := json.Unmarshal(rr.Body.Bytes(), &est); err != nil {
				t.Fatalf("decode estimate: %v", err)
			}
			if est.EstimatedUSD != tc.wantCost {
				t.Fatalf("EstimatedUSD = %.2f, want %.2f", est.EstimatedUSD, tc.wantCost)
			}
		})
	}
}
