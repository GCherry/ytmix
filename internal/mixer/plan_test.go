package mixer

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GCherry/ytmix/internal/render"
)

func TestBuildPlan(t *testing.T) {
	okLookPath := func(bin string) (string, error) {
		return "/usr/bin/" + bin, nil
	}

	t.Run("normalizes FadeToBlack from raw string and minutes float", func(t *testing.T) {
		planStr, err := BuildPlan(PlanInput{
			FadeToBlackRaw:        "15m",
			DefaultVisualizerGlow: true,
			SkipBinaryCheck:       true,
		})
		if err != nil {
			t.Fatalf("BuildPlan(FadeToBlackRaw) error: %v", err)
		}
		if planStr.Config.FadeToBlack != 15*time.Minute {
			t.Fatalf("FadeToBlack = %s, want 15m", planStr.Config.FadeToBlack)
		}
		if !planStr.Visualizer.Glow || planStr.Config.FontName != "Arial" {
			t.Fatalf("expected default glow=true and font=Arial, got glow=%v font=%q", planStr.Visualizer.Glow, planStr.Config.FontName)
		}
		if planStr.Path != render.PathD || planStr.RenderingPathDetail != DescribeRenderingPath(render.PathD) {
			t.Fatalf("unexpected path: %q (%q)", planStr.Path, planStr.RenderingPathDetail)
		}

		mins := 12.5
		planMin, err := BuildPlan(PlanInput{
			FadeToBlackMinutes: &mins,
			SkipBinaryCheck:    true,
		})
		if err != nil {
			t.Fatalf("BuildPlan(FadeToBlackMinutes) error: %v", err)
		}
		if planMin.Config.FadeToBlack != 750*time.Second {
			t.Fatalf("FadeToBlack = %s, want 12m30s", planMin.Config.FadeToBlack)
		}
	})

	t.Run("rejects invalid FadeToBlack values", func(t *testing.T) {
		for _, raw := range []string{"not-a-duration", "-5m"} {
			if _, err := BuildPlan(PlanInput{FadeToBlackRaw: raw, SkipBinaryCheck: true}); err == nil {
				t.Fatalf("expected error for FadeToBlackRaw %q", raw)
			}
		}
		for _, mins := range []float64{-1, math.NaN(), math.Inf(1)} {
			m := mins
			if _, err := BuildPlan(PlanInput{FadeToBlackMinutes: &m, SkipBinaryCheck: true}); err == nil {
				t.Fatalf("expected error for FadeToBlackMinutes %v", mins)
			}
		}
	})

	t.Run("reconciles BGMode and Layer0Mode conflicts", func(t *testing.T) {
		tmp := t.TempDir()
		bg := filepath.Join(tmp, "bg.png")
		if err := os.WriteFile(bg, []byte("png"), 0644); err != nil {
			t.Fatal(err)
		}

		blackPlan, err := BuildPlan(PlanInput{
			BGMode:          "black",
			Layer0Mode:      "black",
			SkipBinaryCheck: true,
		})
		if err != nil {
			t.Fatalf("black mode error: %v", err)
		}
		if blackPlan.Layer0.Mode != render.Layer0Black || blackPlan.Config.Visualizer != "black" {
			t.Fatalf("unexpected black Layer0: %+v", blackPlan.Layer0)
		}

		if _, err := BuildPlan(PlanInput{BGMode: "black", Layer0Mode: "visualizer", SkipBinaryCheck: true}); err == nil {
			t.Fatal("expected error for conflicting bgMode and layer0Mode")
		}
		if _, err := BuildPlan(PlanInput{BGMode: "black", Config: Config{BG: bg}, SkipBinaryCheck: true}); err == nil {
			t.Fatal("expected error for black mode with BG")
		}
		if _, err := BuildPlan(PlanInput{BGMode: "black", Config: Config{Visualizer: "waves"}, SkipBinaryCheck: true}); err == nil {
			t.Fatal("expected error for black mode with non-black visualizer")
		}
		if _, err := BuildPlan(PlanInput{BGMode: "local", Config: Config{BG: bg, Visualizer: "bars"}, SkipBinaryCheck: true}); err == nil {
			t.Fatal("expected error for local mode with visualizer")
		}
	})

	t.Run("reconciles TrackMedia and Manifest mutual exclusion and VisualizerBrightness bounds", func(t *testing.T) {
		if _, err := BuildPlan(PlanInput{
			Config:          Config{TrackMedia: "auto"},
			Manifest:        "m.json",
			SkipBinaryCheck: true,
		}); err == nil {
			t.Fatal("expected error when both TrackMedia and Manifest are provided")
		}
		if _, err := BuildPlan(PlanInput{
			Manifest:        "auto",
			SkipBinaryCheck: true,
		}); err == nil {
			t.Fatal("expected error when Manifest is 'auto'")
		}

		badBright := 5
		if _, err := BuildPlan(PlanInput{
			VisualizerBrightness: &badBright,
			SkipBinaryCheck:      true,
		}); err == nil || !strings.Contains(err.Error(), "visualizerBrightness") {
			t.Fatalf("expected visualizerBrightness range error, got %v", err)
		}

		goodBright := 75
		glow := false
		plan, err := BuildPlan(PlanInput{
			VisualizerBrightness: &goodBright,
			VisualizerGlow:       &glow,
			LookPath:             okLookPath,
		})
		if err != nil {
			t.Fatalf("unexpected BuildPlan error: %v", err)
		}
		if plan.Visualizer.Brightness != 75 || plan.Visualizer.Glow {
			t.Fatalf("unexpected visualizer config: %+v", plan.Visualizer)
		}
	})

	t.Run("DescribeRenderingPath covers all paths", func(t *testing.T) {
		for _, p := range []render.Path{render.PathA, render.PathB, render.PathC, render.PathD} {
			if got := DescribeRenderingPath(p); got == "" || got == string(p) {
				t.Fatalf("DescribeRenderingPath(%q) = %q", p, got)
			}
		}
	})
}
