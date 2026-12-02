package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GCherry/ytmix/internal/subtitle"
)

func TestFontsAPIAndBundledFontServing(t *testing.T) {
	var calls atomic.Int32
	srv, err := NewServer(Config{
		WorkspaceDir: t.TempDir(),
		LookPath:     func(string) (string, error) { return "/usr/bin/ffmpeg", nil },
		GOOS:         "linux",
		FontLister: func(goos string) subtitle.FontCatalog {
			calls.Add(1)
			return subtitle.FontCatalog{
				DefaultFont: subtitle.DefaultFontName,
				Bundled:     subtitle.BundledFonts(),
				System:      []string{"DejaVu Sans", "Liberation Serif"},
			}
		},
	})
	if err != nil {
		t.Fatalf("NewServer error: %v", err)
	}
	defer srv.Close()

	// Call GET /api/fonts twice to verify sync.Once caching.
	for i := range 2 {
		req := httptest.NewRequest(http.MethodGet, "/api/fonts", nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("call %d: GET /api/fonts status = %d, want 200", i+1, rec.Code)
		}
		var resp fontsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("call %d: decode JSON: %v", i+1, err)
		}
		if resp.DefaultFont != "Arial" {
			t.Fatalf("defaultFont = %q, want Arial", resp.DefaultFont)
		}
		if len(resp.Bundled) != 6 {
			t.Fatalf("bundled len = %d, want 6", len(resp.Bundled))
		}
		if resp.Bundled[0].URL != "/api/fonts/bundled/"+resp.Bundled[0].File {
			t.Fatalf("unexpected bundled URL %q", resp.Bundled[0].URL)
		}
		if len(resp.System) != 2 || resp.System[0] != "DejaVu Sans" {
			t.Fatalf("unexpected system fonts %v", resp.System)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected FontLister called once via sync.Once, got %d", got)
	}

	// Valid bundled font serves 200 with font/ttf and cache headers.
	req := httptest.NewRequest(http.MethodGet, "/api/fonts/bundled/Inter.ttf", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET Inter.ttf status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "font/ttf" {
		t.Fatalf("Content-Type = %q, want font/ttf", ct)
	}
	if nosniff := rec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", nosniff)
	}
	if rec.Body.Len() < 1000 {
		t.Fatalf("expected non-empty TTF body, got %d bytes", rec.Body.Len())
	}

	// Unknown and traversal names return 404.
	for _, bad := range []string{"/api/fonts/bundled/OFL.txt", "/api/fonts/bundled/Unknown.ttf", "/api/fonts/bundled/..%2Fsubtitles.go"} {
		badReq := httptest.NewRequest(http.MethodGet, bad, nil)
		badRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", bad, badRec.Code)
		}
	}

	// Index HTML includes both global and per-Track font comboboxes.
	idxReq := httptest.NewRequest(http.MethodGet, "/", nil)
	idxRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(idxRec, idxReq)
	body := idxRec.Body.String()
	if !strings.Contains(body, `data-font-picker="global"`) || !strings.Contains(body, `data-font-picker="track"`) {
		t.Fatal("expected index.html to include both global and track font-combobox pickers")
	}
}
