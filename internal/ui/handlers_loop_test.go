package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GCherry/ytmix/internal/loopgen"
	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/render"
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
		wantDur  float64
		wantCost float64
	}{
		{name: "local is free", body: `{"providerId":"local","durationSec":6}`, wantDur: 6, wantCost: 0},
		{name: "gemini omitted duration defaults to 6s", body: `{"providerId":"gemini","resolution":"1080p"}`, wantDur: 6, wantCost: 0.62},
		{name: "gemini 5s 1080p", body: `{"providerId":"gemini","durationSec":5,"resolution":"1080p"}`, wantDur: 5, wantCost: 0.52},
		{name: "fal minimax 5s 1080p", body: `{"providerId":"fal","modelId":"fal-ai/minimax-h3-max","durationSec":5,"resolution":"1080p"}`, wantDur: 5, wantCost: 0.55},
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
			if est.DurationSec != tc.wantDur || est.EstimatedUSD != tc.wantCost {
				t.Fatalf("got DurationSec=%.2f EstimatedUSD=%.2f, want %.2f / %.2f", est.DurationSec, est.EstimatedUSD, tc.wantDur, tc.wantCost)
			}
		})
	}
}

func TestLoopGenerateSecurityAndSpendConfirmation(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-secret")
	tmp := t.TempDir()

	// Helper to seed a session with one track.
	seedSession := func(srv *Server) string {
		sessID := "sess_sec"
		trackPath := filepath.Join(tmp, "01_test.mp3")
		_ = os.WriteFile(trackPath, []byte("mp3"), 0o600)
		srv.store.addSession(&sessionState{
			id:     sessID,
			source: "upload",
			tracks: map[string]mixer.Track{
				"t1": {Path: trackPath, FileName: "01_test.mp3", DisplayTitle: "Test", Duration: 5.0},
			},
			trackMedia: map[string]sessionTrackMedia{
				"t1": {},
			},
			order: []string{"t1"},
		})
		return sessID
	}

	makeMultipart := func(t *testing.T, optsJSON string) (*bytes.Buffer, string) {
		t.Helper()
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		var pngBuf bytes.Buffer
		if err := png.Encode(&pngBuf, img); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("options", optsJSON)
		fw, err := mw.CreateFormFile("file", "cover.png")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(pngBuf.Bytes())
		_ = mw.Close()
		return &buf, mw.FormDataContentType()
	}

	// 1. LAN client attempting to invoke paid provider must get 403 Forbidden (ADR-0002).
	lanSrv, err := NewServer(Config{
		Host:         "0.0.0.0",
		WorkspaceDir: tmp,
		LoopCacheDir: filepath.Join(tmp, "cache1"),
		LookPath:     func(s string) (string, error) { return "/usr/bin/" + s, nil },
	})
	if err != nil {
		t.Fatalf("NewServer(lan): %v", err)
	}
	defer lanSrv.Close()
	lanSess := seedSession(lanSrv)

	body, ct := makeMultipart(t, `{"providerId":"gemini","durationSec":5,"confirmCostUsd":1.0}`)
	req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+lanSess+"/tracks/t1/loop/generate", body)
	req.RemoteAddr = "192.168.1.55:44321"
	req.Header.Set("Content-Type", ct)
	rr := httptest.NewRecorder()
	lanSrv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for LAN paid provider generate, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 2. Loopback client without confirmCostUsd on paid provider must get 400 Bad Request.
	localSrv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: tmp,
		LoopCacheDir: filepath.Join(tmp, "cache2"),
		LookPath:     func(s string) (string, error) { return "/usr/bin/" + s, nil },
		Executor: &render.FakeMediaExecutor{
			RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name == "ffmpeg" && len(args) > 0 {
					outPath := args[len(args)-1]
					if outPath != "-" && outPath != "NUL" {
						_ = os.WriteFile(outPath, []byte("fake-mp4-data"), 0o600)
					}
				}
				return nil, nil
			},
			PipeFramesFunc: func(_ context.Context, _ func(string), _ func(context.Context, io.Writer) error, _ string, args ...string) error {
				if len(args) > 0 {
					outPath := args[len(args)-1]
					if outPath != "-" && outPath != "NUL" {
						return os.WriteFile(outPath, []byte("fake-mp4-data"), 0o600)
					}
				}
				return nil
			},
		},
	})
	if err != nil {
		t.Fatalf("NewServer(local): %v", err)
	}
	defer localSrv.Close()
	localSess := seedSession(localSrv)

	body2, ct2 := makeMultipart(t, `{"providerId":"gemini","durationSec":5,"confirmCostUsd":0}`)
	req2 := httptest.NewRequest(http.MethodPost, "/api/sessions/"+localSess+"/tracks/t1/loop/generate", body2)
	req2.RemoteAddr = "127.0.0.1:44321"
	req2.Header.Set("Content-Type", ct2)
	rr2 := httptest.NewRecorder()
	localSrv.Handler().ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusBadRequest || !strings.Contains(rr2.Body.String(), "exceeds confirmed spend limit") {
		t.Fatalf("expected 400 spend confirmation error, got %d (%s)", rr2.Code, rr2.Body.String())
	}

	// 3. Local $0.00 async SSE backdrop loop generation + session registration.
	body3, ct3 := makeMultipart(t, `{"providerId":"local","durationSec":4}`)
	req3 := httptest.NewRequest(http.MethodPost, "/api/sessions/"+localSess+"/backdrop/loop/generate?async=1", body3)
	req3.RemoteAddr = "127.0.0.1:44321"
	req3.Header.Set("Content-Type", ct3)
	rr3 := httptest.NewRecorder()
	localSrv.Handler().ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for async backdrop loop generate, got %d (%s)", rr3.Code, rr3.Body.String())
	}
	var started loopJobStartResponse
	if err := json.Unmarshal(rr3.Body.Bytes(), &started); err != nil || started.EventsURL == "" {
		t.Fatalf("unexpected async start response: %s", rr3.Body.String())
	}

	evReq := httptest.NewRequest(http.MethodGet, started.EventsURL, nil)
	evReq.RemoteAddr = "127.0.0.1:44321"
	evRR := httptest.NewRecorder()
	localSrv.Handler().ServeHTTP(evRR, evReq)
	if evRR.Code != http.StatusOK || !strings.Contains(evRR.Body.String(), "event: complete") {
		t.Fatalf("expected SSE complete event, got %d (%s)", evRR.Code, evRR.Body.String())
	}

	if lp, _, err := localSrv.store.getSessionBackdropLoop(localSess); err != nil || lp == "" {
		t.Fatalf("expected session backdrop loop registered after generation, got path=%q err=%v", lp, err)
	}

	// 4. Local track loop with custom BPM, Warm Glow effectStyle, and Art Card framing.
	body4, ct4 := makeMultipart(t, `{"providerId":"local","effectStyle":"warm-glow","motionSubtlety":65,"followTrackBeat":true,"trackBpm":92,"layerMode":"card"}`)
	req4 := httptest.NewRequest(http.MethodPost, "/api/sessions/"+localSess+"/tracks/t1/loop/generate", body4)
	req4.RemoteAddr = "127.0.0.1:44321"
	req4.Header.Set("Content-Type", ct4)
	rr4 := httptest.NewRecorder()
	localSrv.Handler().ServeHTTP(rr4, req4)
	if rr4.Code != http.StatusOK {
		t.Fatalf("expected 200 for local track loop with custom BPM, got %d (%s)", rr4.Code, rr4.Body.String())
	}
	var trackResp loopGenerateResponseDTO
	if err := json.Unmarshal(rr4.Body.Bytes(), &trackResp); err != nil {
		t.Fatalf("decode track loop response: %v", err)
	}
	if trackResp.TrackBPM != 92 || trackResp.LayerMode != "card" || !trackResp.BeatReactive {
		t.Fatalf("unexpected track loop response: %+v", trackResp)
	}
}

type firstFrameWriter struct {
	limit  int
	buf    bytes.Buffer
	cancel context.CancelFunc
}

func (w *firstFrameWriter) Write(p []byte) (int, error) {
	if w.buf.Len() < w.limit {
		need := w.limit - w.buf.Len()
		if len(p) > need {
			w.buf.Write(p[:need])
		} else {
			w.buf.Write(p)
		}
	}
	if w.buf.Len() >= w.limit && w.cancel != nil {
		w.cancel()
	}
	return len(p), nil
}

func TestTrackLoopRegeneratePreservesOriginalStaticSource(t *testing.T) {
	tmp := t.TempDir()
	trackPath := filepath.Join(tmp, "01_test.mp3")
	if err := os.WriteFile(trackPath, []byte("mp3"), 0o600); err != nil {
		t.Fatal(err)
	}

	const frameBytes = 1080 * 1080 * 4
	var pipeCalls int
	var firstFrameBufs [][]byte
	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: tmp,
		LoopCacheDir: filepath.Join(tmp, "cache"),
		LookPath:     func(s string) (string, error) { return "/usr/bin/" + s, nil },
		Executor: &render.FakeMediaExecutor{
			RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name == "ffprobe" {
					t.Fatalf("unexpected ffprobe video-normalization fallback on static image regeneration: %v", args)
				}
				return nil, nil
			},
			PipeFramesFunc: func(ctx context.Context, _ func(string), writeFrames func(context.Context, io.Writer) error, _ string, args ...string) error {
				pipeCalls++
				writeCtx, cancelWrite := context.WithCancel(ctx)
				defer cancelWrite()
				fw := &firstFrameWriter{limit: frameBytes, cancel: cancelWrite}
				if err := writeFrames(writeCtx, fw); err != nil && fw.buf.Len() < frameBytes {
					return err
				}
				firstFrameBufs = append(firstFrameBufs, append([]byte(nil), fw.buf.Bytes()...))
				outPath := args[len(args)-1]
				// #nosec G304 -- test writes mock MP4 bytes to staged output path.
				return os.WriteFile(outPath, []byte("mock-mp4-"+strings.Join(args, ",")), 0o600)
			},
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	sessID := "sess_regen"
	srv.store.addSession(&sessionState{
		id:     sessID,
		source: "upload",
		tracks: map[string]mixer.Track{
			"t1": {Path: trackPath, FileName: "01_test.mp3", DisplayTitle: "Test", Duration: 5.0},
		},
		trackMedia: map[string]sessionTrackMedia{
			"t1": {},
		},
		order: []string{"t1"},
	})

	img := image.NewRGBA(image.Rect(0, 0, 120, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 120; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 35, G: 48, B: 72, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	// 1. First generation with uploaded static image & warm-glow Art Card mode.
	var body1 bytes.Buffer
	mw1 := multipart.NewWriter(&body1)
	_ = mw1.WriteField("options", `{"providerId":"local","effectStyle":"warm-glow","motionSubtlety":55,"durationSec":3,"followTrackBeat":true,"trackBpm":120,"layerMode":"card"}`)
	fw, err := mw1.CreateFormFile("file", "cover.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(pngBuf.Bytes())
	_ = mw1.Close()

	req1 := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sessID+"/tracks/t1/loop/generate", &body1)
	req1.RemoteAddr = "127.0.0.1:44321"
	req1.Header.Set("Content-Type", mw1.FormDataContentType())
	rr1 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("first generate failed: %d (%s)", rr1.Code, rr1.Body.String())
	}

	// 2. Regenerate WITHOUT re-uploading using rain-mist; must read preserved originalSourcePath, not loop_t1.mp4.
	var body2 bytes.Buffer
	mw2 := multipart.NewWriter(&body2)
	_ = mw2.WriteField("options", `{"providerId":"local","effectStyle":"rain-mist","motionSubtlety":55,"durationSec":3,"followTrackBeat":true,"trackBpm":120,"layerMode":"card"}`)
	_ = mw2.Close()

	req2 := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sessID+"/tracks/t1/loop/generate", &body2)
	req2.RemoteAddr = "127.0.0.1:44321"
	req2.Header.Set("Content-Type", mw2.FormDataContentType())
	rr2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("second generate failed: %d (%s)", rr2.Code, rr2.Body.String())
	}

	var resp2 loopGenerateResponseDTO
	if err := json.Unmarshal(rr2.Body.Bytes(), &resp2); err != nil {
		t.Fatal(err)
	}
	if resp2.EffectStyle != "rain-mist" {
		t.Fatalf("expected effectStyle rain-mist, got %q", resp2.EffectStyle)
	}
	if pipeCalls != 2 {
		t.Fatalf("expected FramePipeRunner to execute twice (including regeneration), got %d", pipeCalls)
	}
	if bytes.Equal(firstFrameBufs[0], firstFrameBufs[1]) {
		t.Fatal("expected distinct rendered RGBA pixels between warm-glow and rain-mist regenerations")
	}

	_, tm, _, _, err := srv.store.getSessionTrackMedia(sessID, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if tm.mediaWidth != 1080 || tm.mediaHeight != 1080 {
		t.Fatalf("expected square 1080x1080 Art Card dimensions, got %dx%d", tm.mediaWidth, tm.mediaHeight)
	}
	if tm.originalSourcePath == "" || tm.originalSourcePath == tm.filePath {
		t.Fatalf("expected preserved originalSourcePath distinct from loop filePath, got orig=%q file=%q", tm.originalSourcePath, tm.filePath)
	}
}

func TestTrackLoopRegeneratePreservesSidecarFallbackSource(t *testing.T) {
	tmp := t.TempDir()
	trackPath := filepath.Join(tmp, "01_sidecar.mp3")
	if err := os.WriteFile(trackPath, []byte("mp3"), 0o600); err != nil {
		t.Fatal(err)
	}

	sidecarPath := filepath.Join(tmp, "01_sidecar.png")
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 60, G: 45, B: 85, A: 255})
		}
	}
	sf, err := os.Create(sidecarPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(sf, img); err != nil {
		_ = sf.Close()
		t.Fatal(err)
	}
	_ = sf.Close()

	const frameBytes = 1080 * 1080 * 4
	var pipeCalls int
	var firstFrameBufs [][]byte
	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: tmp,
		LoopCacheDir: filepath.Join(tmp, "cache"),
		LookPath:     func(s string) (string, error) { return "/usr/bin/" + s, nil },
		Executor: &render.FakeMediaExecutor{
			RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name == "ffprobe" {
					t.Fatalf("unexpected ffprobe video-normalization fallback on sidecar image regeneration: %v", args)
				}
				return nil, nil
			},
			PipeFramesFunc: func(ctx context.Context, _ func(string), writeFrames func(context.Context, io.Writer) error, _ string, args ...string) error {
				pipeCalls++
				writeCtx, cancelWrite := context.WithCancel(ctx)
				defer cancelWrite()
				fw := &firstFrameWriter{limit: frameBytes, cancel: cancelWrite}
				if err := writeFrames(writeCtx, fw); err != nil && fw.buf.Len() < frameBytes {
					return err
				}
				firstFrameBufs = append(firstFrameBufs, append([]byte(nil), fw.buf.Bytes()...))
				outPath := args[len(args)-1]
				// #nosec G304 -- test writes mock MP4 bytes to staged output path.
				return os.WriteFile(outPath, []byte("mock-sidecar-mp4-"+strings.Join(args, ",")), 0o600)
			},
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	sessID := "sess_sidecar_regen"
	srv.store.addSession(&sessionState{
		id:     sessID,
		source: "local",
		tracks: map[string]mixer.Track{
			"t1": {Path: trackPath, FileName: "01_sidecar.mp3", DisplayTitle: "Sidecar Track", Duration: 5.0},
		},
		trackMedia: map[string]sessionTrackMedia{
			"t1": {
				source:             "sidecar",
				mediaName:          "01_sidecar.png",
				mediaKind:          render.BackgroundKindImage,
				layerMode:          render.LayerArtCard,
				sidecarPath:        sidecarPath,
				sidecarName:        "01_sidecar.png",
				sidecarKind:        render.BackgroundKindImage,
				defaultMediaSource: "sidecar",
				defaultLayerMode:   render.LayerArtCard,
			},
		},
		order: []string{"t1"},
	})

	postJSONLoop := func(optsJSON string) loopGenerateResponseDTO {
		req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sessID+"/tracks/t1/loop/generate", strings.NewReader(optsJSON))
		req.RemoteAddr = "127.0.0.1:44321"
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("loop generate failed: %d (%s)", rr.Code, rr.Body.String())
		}
		var dto loopGenerateResponseDTO
		if err := json.Unmarshal(rr.Body.Bytes(), &dto); err != nil {
			t.Fatal(err)
		}
		return dto
	}

	// 1. Generate warm-glow directly from sidecar (no file upload).
	resp1 := postJSONLoop(`{"providerId":"local","effectStyle":"warm-glow","motionSubtlety":55,"durationSec":3,"followTrackBeat":true,"trackBpm":120,"layerMode":"card"}`)
	if resp1.EffectStyle != "warm-glow" {
		t.Fatalf("expected warm-glow, got %q", resp1.EffectStyle)
	}

	// 2. Regenerate rain-mist without uploading; must still read preserved static image, not loop_t1.mp4.
	resp2 := postJSONLoop(`{"providerId":"local","effectStyle":"rain-mist","motionSubtlety":55,"durationSec":3,"followTrackBeat":true,"trackBpm":120,"layerMode":"card"}`)
	if resp2.EffectStyle != "rain-mist" {
		t.Fatalf("expected rain-mist, got %q", resp2.EffectStyle)
	}
	if pipeCalls != 2 {
		t.Fatalf("expected 2 FramePipeRunner calls, got %d", pipeCalls)
	}
	if bytes.Equal(firstFrameBufs[0], firstFrameBufs[1]) {
		t.Fatal("expected distinct rendered pixels between warm-glow and rain-mist sidecar regenerations")
	}

	_, tm, _, _, err := srv.store.getSessionTrackMedia(sessID, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if tm.sidecarPath != sidecarPath || tm.defaultMediaSource != "sidecar" {
		t.Fatalf("expected sidecar defaults preserved after loop generation, got %+v", tm)
	}

	// 3. Reverting to default must restore sidecar and clear isLoop/effectStyle.
	revReq := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sessID+"/tracks/t1/media", strings.NewReader(`{"revertToDefault":true}`))
	revReq.RemoteAddr = "127.0.0.1:44321"
	revReq.Header.Set("Content-Type", "application/json")
	revRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(revRR, revReq)
	if revRR.Code != http.StatusOK {
		t.Fatalf("revertToDefault failed: %d (%s)", revRR.Code, revRR.Body.String())
	}
	var revResp trackMediaResponse
	if err := json.Unmarshal(revRR.Body.Bytes(), &revResp); err != nil {
		t.Fatal(err)
	}
	if revResp.Source != "sidecar" || revResp.IsLoop || revResp.EffectStyle != "" {
		t.Fatalf("expected reverted sidecar response with isLoop=false, got %+v", revResp)
	}
}

func TestHandleLoopJobEventsMultiLineErrorAndLifecycle(t *testing.T) {
	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: t.TempDir(),
		LookPath:     okLookPath,
		Executor:     stubPipelineRunner(t, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	t.Run("rejects cross-origin request with 403", func(t *testing.T) {
		job := newLoopJob("loop_csrf", func() {})
		srv.store.addLoopJob(job)

		req := httptest.NewRequest(http.MethodGet, "/api/loop-jobs/"+job.id+"/events", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := newSSERecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.code != http.StatusForbidden {
			t.Fatalf("expected 403 for cross-site loop events request, got %d (%s)", rec.code, rec.String())
		}
	})

	t.Run("frames multi-line raw error payload safely and exits on terminal event", func(t *testing.T) {
		job := newLoopJob("loop_multiline", func() {})
		job.stream.Emit(sseEvent{name: "progress", data: "{\"message\":\"line1\nline2\r\nline3\rline4\"}"})
		job.stream.Finish(sseEvent{name: "error", data: "ffmpeg failed:\nline 2\r\nline 3\rline 4"})
		srv.store.addLoopJob(job)

		req := httptest.NewRequest(http.MethodGet, "/api/loop-jobs/"+job.id+"/events", nil)
		rec := newSSERecorder()
		srv.Handler().ServeHTTP(rec, req)

		raw := rec.String()
		if strings.Contains(raw, "\r") {
			t.Fatalf("expected CR normalized out of SSE output, got %q", raw)
		}
		wantErrFrame := "event: error\n" +
			"data: ffmpeg failed:\n" +
			"data: line 2\n" +
			"data: line 3\n" +
			"data: line 4\n\n"
		if !strings.Contains(raw, wantErrFrame) {
			t.Fatalf("expected multi-line-safe SSE error frame:\n%s\ngot:\n%s", wantErrFrame, raw)
		}
		for _, line := range strings.Split(raw, "\n") {
			if line != "" && !strings.HasPrefix(line, "event: ") && !strings.HasPrefix(line, "data: ") {
				t.Fatalf("invalid unprefixed SSE line %q in:\n%s", line, raw)
			}
		}
	})

	t.Run("stops replay immediately on pre-canceled context", func(t *testing.T) {
		job := newLoopJob("loop_ctx", func() {})
		for i := range 5 {
			job.stream.Emit(marshalSSEEvent("progress", map[string]int{"index": i}))
		}
		srv.store.addLoopJob(job)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		req := httptest.NewRequest(http.MethodGet, "/api/loop-jobs/"+job.id+"/events", nil).WithContext(ctx)
		rec := newSSERecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.String() != "" {
			t.Fatalf("expected 0 replay writes on pre-canceled context, got %q", rec.String())
		}
	})

	t.Run("exits immediately on live write error", func(t *testing.T) {
		job := newLoopJob("loop_live_err", func() {})
		srv.store.addLoopJob(job)

		fw := &failingSSEWriter{failAt: 1, writeErr: io.ErrClosedPipe}
		doneCh := make(chan struct{})
		go func() {
			defer close(doneCh)
			req := httptest.NewRequest(http.MethodGet, "/api/loop-jobs/"+job.id+"/events", nil)
			srv.Handler().ServeHTTP(fw, req)
		}()

		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
			if job.stream.SubscriberCount() > 0 {
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		job.stream.Finish(marshalSSEEvent("complete", map[string]string{"status": "ok"}))

		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatal("handleLoopJobEvents did not exit on live write error")
		}
	})

	t.Run("live stream frames multi-line error and exits cleanly", func(t *testing.T) {
		job := newLoopJob("loop_live_multiline", func() {})
		srv.store.addLoopJob(job)

		rec := newSSERecorder()
		doneCh := make(chan struct{})
		go func() {
			defer close(doneCh)
			req := httptest.NewRequest(http.MethodGet, "/api/loop-jobs/"+job.id+"/events", nil)
			srv.Handler().ServeHTTP(rec, req)
		}()

		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
			if job.stream.SubscriberCount() > 0 {
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		job.stream.Finish(sseEvent{name: "error", data: "live boom\r\nline 2"})

		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatal("handleLoopJobEvents did not exit on live terminal error event")
		}
		want := "event: error\ndata: live boom\ndata: line 2\n\n"
		if !strings.Contains(rec.String(), want) || strings.Contains(rec.String(), "\r") {
			t.Fatalf("unexpected live multi-line SSE output: %q", rec.String())
		}
	})
}

func TestLoopGenerateOversize413AndDefault6s(t *testing.T) {
	tmp := t.TempDir()
	trackPath := filepath.Join(tmp, "01_test.mp3")
	if err := os.WriteFile(trackPath, []byte("mp3"), 0o600); err != nil {
		t.Fatal(err)
	}

	var pipeArgs []string
	srv, err := NewServer(Config{
		Host:           "127.0.0.1",
		WorkspaceDir:   tmp,
		LoopCacheDir:   filepath.Join(tmp, "cache"),
		MaxUploadBytes: 64,
		LookPath:       func(s string) (string, error) { return "/usr/bin/" + s, nil },
		Executor: &render.FakeMediaExecutor{
			PipeFramesFunc: func(_ context.Context, _ func(string), _ func(context.Context, io.Writer) error, _ string, args ...string) error {
				pipeArgs = append([]string(nil), args...)
				return os.WriteFile(args[len(args)-1], []byte("mock-6s-loop"), 0o600)
			},
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	sessID := "sess_stream"
	srv.store.addSession(&sessionState{
		id:     sessID,
		source: "upload",
		tracks: map[string]mixer.Track{
			"t1": {Path: trackPath, FileName: "01_test.mp3", DisplayTitle: "Test", Duration: 5.0},
		},
		trackMedia: map[string]sessionTrackMedia{"t1": {}},
		order:      []string{"t1"},
	})
	tempDir, err := srv.store.ensureSessionTempDir(sessID)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Oversize multipart upload must return 413 and leave zero lsrc_* temp files.
	var bigBody bytes.Buffer
	bigMW := multipart.NewWriter(&bigBody)
	_ = bigMW.WriteField("options", `{"providerId":"local"}`)
	bigFW, err := bigMW.CreateFormFile("file", "big.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = bigFW.Write(bytes.Repeat([]byte("A"), 128))
	_ = bigMW.Close()

	bigReq := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sessID+"/backdrop/loop/generate", &bigBody)
	bigReq.RemoteAddr = "127.0.0.1:44321"
	bigReq.Header.Set("Content-Type", bigMW.FormDataContentType())
	bigRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(bigRR, bigReq)
	if bigRR.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversize upload, got %d (%s)", bigRR.Code, bigRR.Body.String())
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "lsrc_") {
			t.Fatalf("leaked temp upload file %q after 413 error", entry.Name())
		}
	}

	// 2. Omitted durationSec with no BPM snap must default to 6.0s (180 frames at 30fps).
	smallSidecar := filepath.Join(tmp, "small.png")
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(smallSidecar, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.setSessionTrackMedia(sessID, "t1", sessionTrackMedia{
		source:      "sidecar",
		sidecarPath: smallSidecar,
		sidecarName: "small.png",
		sidecarKind: render.BackgroundKindImage,
	}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sessID+"/tracks/t1/loop/generate", strings.NewReader(`{"providerId":"local"}`))
	req.RemoteAddr = "127.0.0.1:44321"
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for default 6s loop, got %d (%s)", rr.Code, rr.Body.String())
	}
	var resp loopGenerateResponseDTO
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.DurationSec != mixer.DefaultLoopDurationSec {
		t.Fatalf("DurationSec = %v, want %v", resp.DurationSec, mixer.DefaultLoopDurationSec)
	}
	if !strings.Contains(strings.Join(pipeArgs, " "), "-frames:v 180") {
		t.Fatalf("expected 180 frames (6.0s @ 30fps), got: %v", pipeArgs)
	}

	// 3. Non-multipart loop/generate must enforce application/json (415 Unsupported Media Type).
	badCTReq := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sessID+"/tracks/t1/loop/generate", strings.NewReader(`{"providerId":"local"}`))
	badCTReq.RemoteAddr = "127.0.0.1:44321"
	badCTReq.Header.Set("Content-Type", "text/plain")
	badCTRR := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badCTRR, badCTReq)
	if badCTRR.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain Content-Type on loop/generate, got %d (%s)", badCTRR.Code, badCTRR.Body.String())
	}
}
