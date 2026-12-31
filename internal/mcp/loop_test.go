package mcp

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/render"
)

func TestRegisterLoopToolsEstimate(t *testing.T) {
	RegisterLoopTools(nil, LoopDeps{})

	reg := NewRegistry(ServerInfo{Name: "ytmix", Version: "test"})
	RegisterLoopTools(reg, LoopDeps{LoopCacheDir: t.TempDir()})

	// 1. Canonical camelCase input & default 6.0s duration when omitted.
	resDef, rpcErrDef, _ := callToolRPC(t, reg, "estimate_track_loop", map[string]any{
		"providerId": "gemini",
		"resolution": "1080p",
	})
	if rpcErrDef != nil || resDef.IsError || len(resDef.Content) == 0 {
		t.Fatalf("estimate_track_loop(default 6s) failed: res=%+v err=%+v", resDef, rpcErrDef)
	}
	var parsedDef struct {
		Estimate struct {
			ProviderID   string  `json:"providerId"`
			DurationSec  float64 `json:"durationSec"`
			EstimatedUSD float64 `json:"estimatedUsd"`
		} `json:"estimate"`
		SnappedBeats int `json:"snappedBeats"`
	}
	if err := json.Unmarshal([]byte(resDef.Content[0].Text), &parsedDef); err != nil {
		t.Fatalf("parse default tool JSON: %v", err)
	}
	if parsedDef.Estimate.ProviderID != "gemini" || parsedDef.Estimate.DurationSec != mixer.DefaultLoopDurationSec || parsedDef.Estimate.EstimatedUSD != 0.62 {
		t.Fatalf("unexpected default 6s estimate: %+v", parsedDef.Estimate)
	}

	// 2. Legacy snake_case alias call remains accepted.
	res, rpcErr, _ := callToolRPC(t, reg, "estimate_track_loop", map[string]any{
		"provider_id":  "gemini",
		"duration_sec": 5,
		"resolution":   "1080p",
	})
	if rpcErr != nil || res.IsError || len(res.Content) == 0 {
		t.Fatalf("estimate_track_loop(snake_case) failed: res=%+v err=%+v", res, rpcErr)
	}
	var parsed struct {
		Estimate struct {
			ProviderID   string  `json:"providerId"`
			EstimatedUSD float64 `json:"estimatedUsd"`
		} `json:"estimate"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].Text), &parsed); err != nil {
		t.Fatalf("parse tool JSON: %v", err)
	}
	if parsed.Estimate.ProviderID != "gemini" || parsed.Estimate.EstimatedUSD != 0.52 {
		t.Fatalf("unexpected estimate: %+v", parsed.Estimate)
	}

	// 3. Local BPM snap returns canonical camelCase snappedBeats.
	resLocal, rpcErrLocal, _ := callToolRPC(t, reg, "estimate_track_loop", map[string]any{
		"providerId": "local",
		"trackBpm":   84,
	})
	if rpcErrLocal != nil {
		t.Fatalf("estimate_track_loop(local) rpcErr: %+v", rpcErrLocal)
	}
	var parsedLocal struct {
		Estimate struct {
			EstimatedUSD float64 `json:"estimatedUsd"`
			DurationSec  float64 `json:"durationSec"`
		} `json:"estimate"`
		SnappedBeats int `json:"snappedBeats"`
	}
	if err := json.Unmarshal([]byte(resLocal.Content[0].Text), &parsedLocal); err != nil {
		t.Fatalf("parse local tool JSON: %v", err)
	}
	if parsedLocal.Estimate.EstimatedUSD != 0 || parsedLocal.SnappedBeats != 8 || parsedLocal.Estimate.DurationSec != 5.71 {
		t.Fatalf("unexpected local estimate: %+v", parsedLocal)
	}

	// 4. Reject ambiguous duplicate canonical + legacy keys and unknown fields.
	if _, dupErr, _ := callToolRPC(t, reg, "estimate_track_loop", map[string]any{
		"durationSec":  5,
		"duration_sec": 6,
	}); dupErr == nil {
		t.Fatal("expected InvalidParams error when both durationSec and duration_sec are supplied")
	}
	if _, unkErr, _ := callToolRPC(t, reg, "estimate_track_loop", map[string]any{
		"bogusField": true,
	}); unkErr == nil {
		t.Fatal("expected InvalidParams error for unknown field")
	}
	if _, caseErr, _ := callToolRPC(t, reg, "estimate_track_loop", map[string]any{
		"providerId": "local",
		"providerid": "gemini",
	}); caseErr == nil {
		t.Fatal("expected InvalidParams error for wrong-case duplicate key")
	}
}

func TestLoopToolsSchemaCamelCaseAndGenerateParity(t *testing.T) {
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "cover.png")
	img := image.NewRGBA(image.Rect(0, 0, 80, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 80; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 40, G: 60, B: 90, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	var capturedArgs []string
	ex := &render.FakeMediaExecutor{
		PipeFramesFunc: func(_ context.Context, _ func(string), _ func(context.Context, io.Writer) error, _ string, args ...string) error {
			capturedArgs = append([]string(nil), args...)
			return os.WriteFile(args[len(args)-1], []byte("mock-mcp-loop-mp4"), 0o600)
		},
	}

	reg := NewRegistry(ServerInfo{Name: "ytmix", Version: "test"})
	RegisterLoopTools(reg, LoopDeps{
		Executor:     ex,
		GOOS:         "linux",
		LoopCacheDir: filepath.Join(tmp, "cache"),
	})

	// 1. Verify tools/list publishes strictly camelCase keys including effectStyle and layerMode.
	listResp := reg.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	var env struct {
		Result struct {
			Tools []Tool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listResp, &env); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	propsByTool := make(map[string]map[string]any, 2)
	for _, tool := range env.Result.Tools {
		if tool.Name == "estimate_track_loop" || tool.Name == "generate_track_loop" {
			schema, ok := tool.InputSchema.(map[string]any)
			if !ok {
				t.Fatalf("unexpected schema type for %s: %T", tool.Name, tool.InputSchema)
			}
			props, ok := schema["properties"].(map[string]any)
			if !ok {
				t.Fatalf("unexpected properties type for %s: %T", tool.Name, schema["properties"])
			}
			for key := range props {
				if strings.Contains(key, "_") {
					t.Fatalf("tool %s schema should publish camelCase keys only, found %q", tool.Name, key)
				}
			}
			propsByTool[tool.Name] = props
		}
	}
	genProps := propsByTool["generate_track_loop"]
	for _, reqKey := range []string{"sourcePath", "outputPath", "providerId", "durationSec", "effectStyle", "layerMode"} {
		if _, ok := genProps[reqKey]; !ok {
			t.Fatalf("generate_track_loop schema missing %q", reqKey)
		}
	}

	// 2. Canonical camelCase generate_track_loop with effectStyle + Art Card layerMode + omitted duration (6.0s default).
	out1 := filepath.Join(tmp, "out", "card_loop.mp4")
	res1, rpcErr1, _ := callToolRPC(t, reg, "generate_track_loop", map[string]any{
		"sourcePath":  imgPath,
		"outputPath":  out1,
		"providerId":  "local",
		"effectStyle": "rain-mist",
		"layerMode":   "card",
	})
	if rpcErr1 != nil || res1.IsError {
		t.Fatalf("generate_track_loop(camelCase) failed: res=%+v err=%+v", res1, rpcErr1)
	}
	var parsed1 generateTrackLoopResult
	if err := json.Unmarshal([]byte(res1.Content[0].Text), &parsed1); err != nil {
		t.Fatalf("parse generate result: %v", err)
	}
	if parsed1.OutputPath != out1 || parsed1.CachedPath == "" || parsed1.DurationSec != mixer.DefaultLoopDurationSec || parsed1.Width != 1080 || parsed1.Height != 1080 || parsed1.EffectStyle != "rain-mist" || parsed1.LayerMode != "card" || parsed1.FromCache {
		t.Fatalf("unexpected generate result: %+v", parsed1)
	}
	if !strings.Contains(strings.Join(capturedArgs, " "), "-frames:v 180") {
		t.Fatalf("expected 180 frames (6.0s @ 30fps), got: %v", capturedArgs)
	}
	copied, err := os.ReadFile(out1)
	if err != nil || string(copied) != "mock-mcp-loop-mp4" {
		t.Fatalf("expected streamed outputPath file, got %q err=%v", string(copied), err)
	}

	// 3. Legacy snake_case alias call hits the exact same cache entry and copies cleanly.
	out2 := filepath.Join(tmp, "out", "card_loop_alias.mp4")
	res2, rpcErr2, _ := callToolRPC(t, reg, "generate_track_loop", map[string]any{
		"source_path":  imgPath,
		"output_path":  out2,
		"provider_id":  "local",
		"effect_style": "rain-mist",
		"layer_mode":   "card",
	})
	if rpcErr2 != nil || res2.IsError {
		t.Fatalf("generate_track_loop(snake_case) failed: res=%+v err=%+v", res2, rpcErr2)
	}
	var parsed2 generateTrackLoopResult
	if err := json.Unmarshal([]byte(res2.Content[0].Text), &parsed2); err != nil {
		t.Fatalf("parse alias generate result: %v", err)
	}
	if !parsed2.FromCache || parsed2.CachedPath != parsed1.CachedPath || parsed2.OutputPath != out2 {
		t.Fatalf("expected alias call to hit same cache entry, got %+v (first=%+v)", parsed2, parsed1)
	}

	// 4. Reject invalid enums and duplicate canonical+legacy keys.
	if _, errStyle, _ := callToolRPC(t, reg, "generate_track_loop", map[string]any{
		"sourcePath":  imgPath,
		"effectStyle": "bogus",
	}); errStyle == nil {
		t.Fatal("expected InvalidParams error for invalid effectStyle")
	}
	if _, errMode, _ := callToolRPC(t, reg, "generate_track_loop", map[string]any{
		"sourcePath": imgPath,
		"layerMode":  "backdrop",
	}); errMode == nil {
		t.Fatal("expected InvalidParams error for layerMode=backdrop")
	}
	if _, errDup, _ := callToolRPC(t, reg, "generate_track_loop", map[string]any{
		"sourcePath":  imgPath,
		"source_path": imgPath,
	}); errDup == nil {
		t.Fatal("expected InvalidParams error for duplicate sourcePath/source_path")
	}
}
