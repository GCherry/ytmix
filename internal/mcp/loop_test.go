package mcp

import (
	"encoding/json"
	"testing"
)

func TestRegisterLoopToolsEstimate(t *testing.T) {
	RegisterLoopTools(nil, LoopDeps{})

	reg := NewRegistry(ServerInfo{Name: "ytmix", Version: "test"})
	RegisterLoopTools(reg, LoopDeps{LoopCacheDir: t.TempDir()})

	res, rpcErr, _ := callToolRPC(t, reg, "estimate_track_loop", map[string]any{
		"provider_id":  "gemini",
		"duration_sec": 5,
		"resolution":   "1080p",
	})
	if rpcErr != nil {
		t.Fatalf("estimate_track_loop rpcErr: %+v", rpcErr)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("expected non-error tool result, got %+v", res)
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

	resLocal, rpcErrLocal, _ := callToolRPC(t, reg, "estimate_track_loop", map[string]any{
		"provider_id": "local",
		"track_bpm":   84,
	})
	if rpcErrLocal != nil {
		t.Fatalf("estimate_track_loop(local) rpcErr: %+v", rpcErrLocal)
	}
	var parsedLocal struct {
		Estimate struct {
			EstimatedUSD float64 `json:"estimatedUsd"`
			DurationSec  float64 `json:"durationSec"`
		} `json:"estimate"`
		SnappedBeats int `json:"snapped_beats"`
	}
	if err := json.Unmarshal([]byte(resLocal.Content[0].Text), &parsedLocal); err != nil {
		t.Fatalf("parse local tool JSON: %v", err)
	}
	if parsedLocal.Estimate.EstimatedUSD != 0 || parsedLocal.SnappedBeats != 8 {
		t.Fatalf("unexpected local estimate: %+v", parsedLocal)
	}
}
