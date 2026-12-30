package render

import (
	"context"
	"errors"
	"math"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestVisualizerCatalogAndValidation(t *testing.T) {
	t.Run("ListVisualizers returns all 14 presets cleanly and prevents shared mutation", func(t *testing.T) {
		list := ListVisualizers()
		if len(list) != 14 {
			t.Fatalf("expected 14 visualizers, got %d", len(list))
		}
		darkCount := 0
		seen := make(map[string]bool, len(list))
		for _, v := range list {
			if seen[v.ID] {
				t.Fatalf("duplicate preset id %q", v.ID)
			}
			seen[v.ID] = true
			if v.IsDark {
				darkCount++
			}
			if _, ok := LookupVisualizer(strings.ToUpper(" " + v.ID + " ")); !ok {
				t.Fatalf("LookupVisualizer failed for %q", v.ID)
			}
		}
		if darkCount != 5 {
			t.Fatalf("expected 5 Dark/Sleep presets, got %d", darkCount)
		}

		list[0].Required[0] = "mutated"
		fresh, ok := LookupVisualizer(list[0].ID)
		if !ok || fresh.Required[0] == "mutated" {
			t.Fatalf("ListVisualizers exposed internal Required slice: %+v", fresh)
		}
	})

	t.Run("ListThemes returns all 12 themes cleanly", func(t *testing.T) {
		themes := ListThemes()
		if len(themes) != 12 {
			t.Fatalf("expected 12 themes, got %d", len(themes))
		}
		seen := make(map[string]bool, len(themes))
		for _, th := range themes {
			if seen[th.ID] {
				t.Fatalf("duplicate theme id %q", th.ID)
			}
			seen[th.ID] = true
			if _, ok := LookupTheme(strings.ToUpper(th.ID)); !ok {
				t.Fatalf("LookupTheme failed for %q", th.ID)
			}
		}
		for _, wantID := range []string{"gold-white", "summer-vibe", "fall-vibe", "winter-vibe", "spring-vibe"} {
			if !seen[wantID] {
				t.Fatalf("expected built-in theme %q in ListThemes()", wantID)
			}
		}
	})

	t.Run("ListResolutions returns 1080p, 1440p, 4k cleanly", func(t *testing.T) {
		resList := ListResolutions()
		if len(resList) != 3 {
			t.Fatalf("expected 3 resolutions, got %d", len(resList))
		}
		for _, tc := range []struct {
			in    string
			want  string
			wantW int
			wantH int
		}{
			{"1080p", "1080p", 1920, 1080},
			{" 1440P ", "1440p", 2560, 1440},
			{"4K", "4k", 3840, 2160},
		} {
			got, ok := LookupResolution(tc.in)
			if !ok || got.ID != tc.want || got.Width != tc.wantW || got.Height != tc.wantH {
				t.Fatalf("LookupResolution(%q) = (%+v, %v)", tc.in, got, ok)
			}
		}
		if _, ok := LookupResolution("720p"); ok {
			t.Fatal("expected unsupported resolution 720p to return false")
		}
	})

	t.Run("ValidateVisualizerConfig defaults, accepts all valid presets/themes/resolutions, and rejects invalid inputs", func(t *testing.T) {
		defNorm, err := ValidateVisualizerConfig(VisualizerConfig{})
		if err != nil {
			t.Fatalf("ValidateVisualizerConfig(empty) error: %v", err)
		}
		if defNorm.Preset != "bars" || defNorm.Theme != "studio-mint" || defNorm.Resolution != "1080p" || defNorm.Brightness != 100 {
			t.Fatalf("unexpected normalized defaults: %+v", defNorm)
		}

		for _, v := range ListVisualizers() {
			for _, th := range ListThemes() {
				norm, err := ValidateVisualizerConfig(VisualizerConfig{
					Preset:     v.ID,
					Theme:      th.ID,
					Resolution: "1440P",
					Glow:       true,
					Brightness: 75,
				})
				if err != nil {
					t.Fatalf("preset=%q theme=%q failed validation: %v", v.ID, th.ID, err)
				}
				if norm.Preset != v.ID || norm.Theme != th.ID || norm.Resolution != "1440p" || norm.Brightness != 75 {
					t.Fatalf("unexpected normalized config: %+v", norm)
				}
			}
		}

		for _, bad := range []struct {
			name string
			cfg  VisualizerConfig
			want string
		}{
			{"unknown preset", VisualizerConfig{Preset: "lasers"}, "--visualizer"},
			{"unknown theme", VisualizerConfig{Theme: "rainbow-neon"}, "--visualizer-theme"},
			{"unknown resolution", VisualizerConfig{Resolution: "720p"}, "--visualizer-resolution"},
			{"brightness 9 below min", VisualizerConfig{Brightness: 9}, "--visualizer-brightness"},
			{"brightness 101 above max", VisualizerConfig{Brightness: 101}, "--visualizer-brightness"},
			{"brightness negative", VisualizerConfig{Brightness: -5}, "--visualizer-brightness"},
			{"negative fade-to-black", VisualizerConfig{FadeToBlack: -1 * time.Second}, "--fade-to-black"},
			{"invalid primary short hex", VisualizerConfig{PrimaryColor: "#FFF"}, "--visualizer-primary"},
			{"invalid primary non-hex", VisualizerConfig{PrimaryColor: "#GGGGGG"}, "--visualizer-primary"},
			{"invalid secondary named", VisualizerConfig{SecondaryColor: "red"}, "--visualizer-secondary"},
			{"invalid bg length", VisualizerConfig{BGColor: "#12345"}, "--visualizer-bg"},
		} {
			t.Run(bad.name, func(t *testing.T) {
				_, err := ValidateVisualizerConfig(bad.cfg)
				if err == nil || !strings.Contains(err.Error(), bad.want) {
					t.Fatalf("expected error containing %q, got: %v", bad.want, err)
				}
			})
		}

		for _, validB := range []int{10, 45, 100} {
			norm, err := ValidateVisualizerConfig(VisualizerConfig{Brightness: validB})
			if err != nil || norm.Brightness != validB {
				t.Fatalf("Brightness=%d unexpected: norm=%+v err=%v", validB, norm, err)
			}
		}

		normCustom, err := ValidateVisualizerConfig(VisualizerConfig{
			Theme:          "gold-white",
			PrimaryColor:   " #000000 ",
			SecondaryColor: "ffffff",
			BGColor:        "#1a2b3c",
		})
		if err != nil {
			t.Fatalf("ValidateVisualizerConfig(custom hex) error: %v", err)
		}
		if normCustom.PrimaryColor != "#000000" || normCustom.SecondaryColor != "#FFFFFF" || normCustom.BGColor != "#1A2B3C" {
			t.Fatalf("unexpected normalized custom colors: %+v", normCustom)
		}
	})
}

func TestResolveThemeCustomColors(t *testing.T) {
	t.Run("no overrides preserves base preset", func(t *testing.T) {
		th := ResolveTheme(VisualizerConfig{Theme: "summer-vibe"})
		if th.ID != "summer-vibe" || th.Primary != "#FACC15" || th.Secondary != "#FF6B6B" || th.BG != "#081116" {
			t.Fatalf("unexpected base theme: %+v", th)
		}
	})

	t.Run("partial override inherits unset channels from base preset", func(t *testing.T) {
		th := ResolveTheme(VisualizerConfig{
			Theme:        "gold-white",
			PrimaryColor: "ff55aa",
		})
		if th.ID != "custom" || th.Name != "Custom" {
			t.Fatalf("expected custom identity, got ID=%q Name=%q", th.ID, th.Name)
		}
		if th.Primary != "#FF55AA" || th.primaryHex != "0xFF55AA" || th.r != 255 || th.g != 85 || th.b != 170 {
			t.Fatalf("unexpected primary fields: %+v", th)
		}
		if th.Glow != "rgba(255, 85, 170, 0.45)" {
			t.Fatalf("expected derived Glow, got %q", th.Glow)
		}
		if th.Secondary != "#EAB308" || th.BG != "#0C0B09" {
			t.Fatalf("expected inherited Secondary/BG from gold-white, got Secondary=%q BG=%q", th.Secondary, th.BG)
		}
		if th.spectrumColor != "intensity" {
			t.Fatalf("expected spectrumColor=intensity for custom theme, got %q", th.spectrumColor)
		}
	})

	t.Run("full override propagates to FFmpeg filtergraph and pure-Go renderer", func(t *testing.T) {
		cfg := VisualizerConfig{
			Preset:         "bars",
			Theme:          "studio-mint",
			PrimaryColor:   "#FF55AA",
			SecondaryColor: "#55FFAA",
			BGColor:        "#050510",
		}
		fc, err := BuildPathDFilterComplex("", false, 60, cfg)
		if err != nil {
			t.Fatalf("BuildPathDFilterComplex error: %v", err)
		}
		if !strings.Contains(fc, "colors=0xFF55AA|0x55FFAA") {
			t.Fatalf("expected custom colors in filter_complex, got: %s", fc)
		}

		r := newVisualizerRenderer(cfg, 64, 36)
		if r.priCol.R != 0xFF || r.priCol.G != 0x55 || r.priCol.B != 0xAA {
			t.Fatalf("unexpected renderer priCol: %+v", r.priCol)
		}
		if r.secCol.R != 0x55 || r.secCol.G != 0xFF || r.secCol.B != 0xAA {
			t.Fatalf("unexpected renderer secCol: %+v", r.secCol)
		}
		if r.bgCol.R != 0x05 || r.bgCol.G != 0x05 || r.bgCol.B != 0x10 {
			t.Fatalf("unexpected renderer bgCol: %+v", r.bgCol)
		}
	})
}

func TestDetectFiltersAndAvailability(t *testing.T) {
	sample := []byte(`Filters:
  T.. = Timeline support
  .S. = Slice threading
  ------
 .. anullsink         A->|       Do nothing
 TS blend             VV->V      Blend two video frames
 TS colorchannelmixer V->V       Adjust color channels
 .. color             |->V       Provide constant color
 TS fade              V->V       Fade in/out
 TS gblur             V->V       Gaussian blur
 .. pad               V->V       Pad input
 .. scale             V->V       Scale input
 .. a3dscope          A->V       3d scope
 .. ahistogram        A->V       Histogram
 .. aphasemeter       A->N       Phase meter
 .S avectorscope      A->V       Vectorscope
 .. showcqt           A->V       CQT spectrum
 .. showfreqs         A->V       Frequency bars
 .S showspectrum      A->V       Spectrum waterfall
 .. showvolume        A->V       Volume bars
 .. showwaves         A->V       Waveform
`)
	parsed := ParseFiltersOutput(sample)
	for _, want := range []string{"anullsink", "color", "showfreqs", "a3dscope", "aphasemeter", "showvolume", "fade", "colorchannelmixer"} {
		if !parsed[want] {
			t.Fatalf("expected parsed filter %q in %+v", want, parsed)
		}
	}
	if ok, missing := PresetAvailable("3dscope", parsed); !ok || missing != "" {
		t.Fatalf("expected 3dscope available, got (%v, %q)", ok, missing)
	}
	if ok, missing := LegacyPresetAvailable("3dscope", parsed); !ok || missing != "" {
		t.Fatalf("expected legacy 3dscope available, got (%v, %q)", ok, missing)
	}

	delete(parsed, "a3dscope")
	if ok, missing := PresetAvailable("3dscope", parsed); !ok || missing != "" {
		t.Fatalf("expected Pure-Go 3dscope available without a3dscope, got (%v, %q)", ok, missing)
	}
	if ok, missing := LegacyPresetAvailable("3dscope", parsed); ok || missing != "a3dscope" {
		t.Fatalf("expected legacy 3dscope unavailable due to missing a3dscope, got (%v, %q)", ok, missing)
	}
	if ok, missing := PresetAvailable("black", map[string]bool{}); ok || missing != "color" {
		t.Fatalf("expected black unavailable when color filter missing, got (%v, %q)", ok, missing)
	}
	if ok, missing := PresetAvailable("3dscope", nil); ok || missing != "" {
		t.Fatalf("expected 3dscope unavailable when filter map is nil, got (%v, %q)", ok, missing)
	}

	// Verify DetectFilters parses FFmpeg 5/6/7 3-char flags too and invokes exact binary args.
	execFake := &FakeMediaExecutor{
		RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name != "ffmpeg" {
				t.Fatalf("unexpected binary %q", name)
			}
			return []byte(" ... showfreqs A->V Desc\n T.C gblur V->V Blur\n"), nil
		},
	}
	filters, err := DetectFilters(context.Background(), execFake)
	if err != nil {
		t.Fatalf("DetectFilters error: %v", err)
	}
	calls := execFake.CallsFor("Run")
	if len(calls) != 1 || !reflect.DeepEqual(calls[0].Args, []string{"-hide_banner", "-filters"}) {
		t.Fatalf("DetectFilters calls = %+v", calls)
	}
	if !filters["showfreqs"] || !filters["gblur"] {
		t.Fatalf("expected 3-char filters parsed cleanly: %+v", filters)
	}

	failExec := &FakeMediaExecutor{
		RunFunc: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			return nil, errors.New("boom")
		},
	}
	if _, err := DetectFilters(context.Background(), failExec); err == nil {
		t.Fatal("expected error when executor fails")
	}
	if _, err := DetectFilters(context.Background(), nil); err == nil {
		t.Fatal("expected error when executor is nil")
	}
}

func TestPathDFadeAndFilterBuilders(t *testing.T) {
	t.Run("BuildPathDFadeFilter clamps and omits cleanly", func(t *testing.T) {
		cases := []struct {
			name     string
			fade     time.Duration
			duration float64
			want     string
		}{
			{"zero disabled", 0, 3600, ""},
			{"15m on 1h mix", 15 * time.Minute, 3600, "fade=t=out:st=900:d=15:color=black"},
			{"15m on 905s mix clamps d=5", 15 * time.Minute, 905, "fade=t=out:st=900:d=5:color=black"},
			{"15m on 900.5s mix clamps min d=1", 15 * time.Minute, 900.5, "fade=t=out:st=900:d=1:color=black"},
			{"15m on 60s mix omitted", 15 * time.Minute, 60, ""},
			{"15m equals totalDuration omitted", 15 * time.Minute, 900, ""},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := BuildPathDFadeFilter(tc.fade, tc.duration); got != tc.want {
					t.Fatalf("got %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("Glow uses planar gbrp, Brightness, Fade-after-Subtitles, and Resolution/Preset Invariants", func(t *testing.T) {
		fcGlow, err := BuildPathDFilterComplex("", false, 3600, VisualizerConfig{
			Preset:     "bars",
			Theme:      "studio-mint",
			Glow:       true,
			Brightness: 100,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fcGlow, "format=gbrp") || strings.Contains(fcGlow, "format=rgb24") {
			t.Fatalf("expected planar format=gbrp (no rgb24) so blend stays in RGB, got:\n%s", fcGlow)
		}
		if !strings.Contains(fcGlow, "win_size=8192") || !strings.Contains(fcGlow, "ascale=log") {
			t.Fatalf("expected sharp bars win_size=8192 and ascale=log, got:\n%s", fcGlow)
		}
		if !strings.Contains(fcGlow, "gblur=sigma=12") || !strings.Contains(fcGlow, "blend=all_mode=screen") {
			t.Fatalf("expected glow stage on bars, got:\n%s", fcGlow)
		}
		if strings.Contains(fcGlow, "colorchannelmixer") {
			t.Fatalf("expected no colorchannelmixer at 100%% brightness:\n%s", fcGlow)
		}

		fcNoGlow, err := BuildPathDFilterComplex(`C:\tmp\O'Brien\titles.ass`, true, 3600, VisualizerConfig{
			Preset:      "bars",
			Theme:       "studio-mint",
			Resolution:  "1440p",
			Glow:        false,
			Brightness:  10,
			FadeToBlack: 15 * time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fcNoGlow, "s=2560x1440") {
			t.Fatalf("expected 1440p 2560x1440 canvas, got:\n%s", fcNoGlow)
		}
		if strings.Contains(fcNoGlow, "gblur") {
			t.Fatalf("expected no gblur when Glow=false, got:\n%s", fcNoGlow)
		}
		if !strings.Contains(fcNoGlow, "colorchannelmixer=rr=0.10:gg=0.10:bb=0.10") {
			t.Fatalf("expected 10%% brightness colorchannelmixer, got:\n%s", fcNoGlow)
		}
		subIdx := strings.Index(fcNoGlow, "subtitles='C\\:/tmp/O\\'Brien/titles.ass'")
		fadeIdx := strings.Index(fcNoGlow, "fade=t=out:st=900:d=15:color=black")
		if subIdx < 0 || fadeIdx < 0 || fadeIdx < subIdx {
			t.Fatalf("expected fade filter AFTER subtitles= filter (subIdx=%d, fadeIdx=%d):\n%s", subIdx, fadeIdx, fcNoGlow)
		}

		fcEmber1080, err := BuildPathDFilterComplex("", false, 600, VisualizerConfig{
			Preset:     "ember",
			Theme:      "oled-ember",
			Glow:       true,
			Brightness: 45,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fcEmber1080, "s=1920x1080") || strings.Contains(fcEmber1080, "s=960x540") || !strings.Contains(fcEmber1080, "format=gbrp") || !strings.Contains(fcEmber1080, "colorchannelmixer=rr=0.45:gg=0.45:bb=0.45") {
			t.Fatalf("expected native 1080p gbrp ember filtergraph, got:\n%s", fcEmber1080)
		}

		fcEmber4K, err := BuildPathDFilterComplex("", false, 600, VisualizerConfig{
			Preset:     "ember",
			Resolution: "4k",
			Glow:       true,
			Brightness: 100,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fcEmber4K, "s=1920x1080") || !strings.Contains(fcEmber4K, "scale=3840:2160:flags=bicubic") {
			t.Fatalf("expected 4K ember to cap pre-blur at 1080p and bicubic-upscale to 4K, got:\n%s", fcEmber4K)
		}

		fcWaves, err := BuildPathDFilterComplex("", false, 600, VisualizerConfig{Preset: "waves", Brightness: 100})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fcWaves, "scale=cbrt:draw=full") {
			t.Fatalf("expected crisp waves draw=full and scale=cbrt:\n%s", fcWaves)
		}

		fcPhase, err := BuildPathDFilterComplex("", false, 600, VisualizerConfig{Preset: "phase", Brightness: 100})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fcPhase, "[aout]anullsink") {
			t.Fatalf("expected [aout]anullsink in phase filtergraph:\n%s", fcPhase)
		}
		fcCQT, err := BuildPathDFilterComplex("", false, 600, VisualizerConfig{Preset: "cqt", Resolution: "1440p", Brightness: 100})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fcCQT, "s=2560x1440") || !strings.Contains(fcCQT, "axis=0:text=0") || !strings.Contains(fcCQT, "csp=bt709") {
			t.Fatalf("expected 1440p axis=0:text=0 csp=bt709 in cqt filtergraph:\n%s", fcCQT)
		}
		fcVU, err := BuildPathDFilterComplex("", false, 600, VisualizerConfig{Preset: "vu", Brightness: 100})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fcVU, "t=0:v=0") {
			t.Fatalf("expected t=0:v=0 in vu filtergraph:\n%s", fcVU)
		}
	})

	t.Run("Blackout BuildPathDBlackArgs uses target resolution, BT.709 tags, faststart, and 2/10 fps", func(t *testing.T) {
		noSub := BuildPathDBlackArgs("merged.m4a", "", "out.mp4", false, 600, VisualizerConfig{Preset: "black", Resolution: "1440p", Brightness: 100})
		joinedNoSub := strings.Join(noSub, " ")
		if !strings.Contains(joinedNoSub, "color=c=black:s=2560x1440:r=2") ||
			!strings.Contains(joinedNoSub, "-tune stillimage") ||
			!strings.Contains(joinedNoSub, "-colorspace bt709") ||
			!strings.Contains(joinedNoSub, "-movflags +faststart") ||
			!strings.Contains(joinedNoSub, "-map 0:v:0 -map 1:a:0") {
			t.Fatalf("unexpected black no-sub args: %s", joinedNoSub)
		}

		withSub := BuildPathDBlackArgs("merged.m4a", `C:\tmp\titles.ass`, "out.mp4", true, 3600, VisualizerConfig{
			Preset:      "black",
			Brightness:  100,
			FadeToBlack: 15 * time.Minute,
		})
		joinedSub := strings.Join(withSub, " ")
		if !strings.Contains(joinedSub, "color=c=black:s=1920x1080:r=10") || !strings.Contains(joinedSub, "subtitles='C\\:/tmp/titles.ass',fade=t=out:st=900:d=15:color=black") {
			t.Fatalf("unexpected black overlay args: %s", joinedSub)
		}
	})

	t.Run("BuildPathDArgs emits BT.709 color signaling and faststart", func(t *testing.T) {
		args, err := BuildPathDArgs("merged.m4a", "", "out.mp4", false, 60, VisualizerConfig{Preset: "bars"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(args, " ")
		for _, want := range []string{"-colorspace bt709", "-color_primaries bt709", "-color_trc bt709", "-color_range tv", "-movflags +faststart"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("BuildPathDArgs missing %q in %s", want, joined)
			}
		}
	})
}

func TestRenderPathDExecution(t *testing.T) {
	t.Run("RenderWithOptions dispatches black without hardware encoder probe and streams -progress", func(t *testing.T) {
		tempDir := t.TempDir()
		execFake := &FakeMediaExecutor{
			StreamFunc: func(_ context.Context, onLine func(string), _ string, _ ...string) error {
				onLine("out_time_us=5000000")
				onLine("speed=12.0x")
				onLine("progress=continue")
				onLine("out_time_us=10000000")
				onLine("progress=end")
				return nil
			},
		}
		var updates []ProgressUpdate
		pathKind, err := RenderWithOptions(context.Background(), RenderOptions{
			BGPath:          "",
			MergedAudioPath: filepath.Join(tempDir, "merged_audio.m4a"),
			TempDir:         tempDir,
			OutPath:         filepath.Join(tempDir, "out.mp4"),
			TotalDuration:   10.0,
			GOOS:            "linux",
			Visualizer:      VisualizerConfig{Preset: "black", Theme: "oled-ember", Brightness: 100},
			Executor:        execFake,
			OnProgress:      func(u ProgressUpdate) { updates = append(updates, u) },
		})
		if err != nil {
			t.Fatalf("RenderWithOptions(black) error: %v", err)
		}
		if pathKind != PathD {
			t.Fatalf("pathKind = %q, want Path D", pathKind)
		}
		if len(execFake.CallsFor("Run")) != 0 {
			t.Fatal("black preset should use libx264 -tune stillimage without probing GPU encoder")
		}
		if len(updates) != 2 || updates[0].Fraction != 0.5 || !updates[1].Done {
			t.Fatalf("unexpected updates: %+v", updates)
		}
		streamCalls := execFake.CallsFor("Stream")
		if len(streamCalls) != 1 || !strings.Contains(strings.Join(streamCalls[0].Args, " "), "-tune stillimage") {
			t.Fatalf("expected -tune stillimage in %+v", streamCalls)
		}
	})

	t.Run("RenderWithOptions dispatches audio-reactive preset via Pure-Go PipeFrames by default", func(t *testing.T) {
		tempDir := t.TempDir()
		execFake := &FakeMediaExecutor{
			RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if len(args) > 0 && args[0] == "-v" {
					return nil, errors.New("no nvenc")
				}
				return nil, nil
			},
		}
		pathKind, err := RenderWithOptions(context.Background(), RenderOptions{
			BGPath:          "",
			MergedAudioPath: filepath.Join(tempDir, "merged_audio.m4a"),
			TempDir:         tempDir,
			OutPath:         filepath.Join(tempDir, "out_bars.mp4"),
			TotalDuration:   0.06,
			GOOS:            "linux",
			Visualizer:      VisualizerConfig{Preset: "bars", Theme: "midnight-cyan", Glow: true, Brightness: 45},
			Executor:        execFake,
		})
		if err != nil {
			t.Fatalf("RenderWithOptions(bars) error: %v", err)
		}
		pipeCalls := execFake.CallsFor("PipeFrames")
		if pathKind != PathD || len(pipeCalls) != 1 || len(execFake.CallsFor("ExtractPCM")) != 1 {
			t.Fatalf("pathKind=%q pipe=%d pcm=%d, want Path D, 1, 1", pathKind, len(pipeCalls), len(execFake.CallsFor("ExtractPCM")))
		}
		joined := strings.Join(pipeCalls[0].Args, " ")
		if !strings.Contains(joined, "-f rawvideo") || !strings.Contains(joined, "pipe:0") {
			t.Fatalf("unexpected Pure-Go Path D render args: %s", joined)
		}
	})

	t.Run("RenderWithOptions dispatches legacy filtergraph only when LegacyFFmpegFallback is true", func(t *testing.T) {
		tempDir := t.TempDir()
		execFake := &FakeMediaExecutor{
			RunFunc: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if len(args) > 0 && args[0] == "-v" {
					return nil, errors.New("no nvenc")
				}
				return nil, nil
			},
		}
		pathKind, err := RenderWithOptions(context.Background(), RenderOptions{
			BGPath:               "",
			MergedAudioPath:      filepath.Join(tempDir, "merged_audio.m4a"),
			TempDir:              tempDir,
			OutPath:              filepath.Join(tempDir, "out_bars_legacy.mp4"),
			TotalDuration:        10.0,
			GOOS:                 "linux",
			Visualizer:           VisualizerConfig{Preset: "bars", Theme: "midnight-cyan", Glow: true, Brightness: 45},
			Executor:             execFake,
			LegacyFFmpegFallback: true,
		})
		if err != nil {
			t.Fatalf("RenderWithOptions(bars, legacy) error: %v", err)
		}
		streamCalls := execFake.CallsFor("Stream")
		if pathKind != PathD || len(streamCalls) != 1 || len(execFake.CallsFor("PipeFrames")) != 0 {
			t.Fatalf("pathKind=%q stream=%d pipe=%d, want Path D, 1, 0", pathKind, len(streamCalls), len(execFake.CallsFor("PipeFrames")))
		}
		joined := strings.Join(streamCalls[0].Args, " ")
		if !strings.Contains(joined, "-filter_complex") || !strings.Contains(joined, "colorchannelmixer=rr=0.45:gg=0.45:bb=0.45") {
			t.Fatalf("unexpected legacy bars render args: %s", joined)
		}
	})
}

func TestPathDAllPresetsFFmpegSmoke(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skipf("skipping real FFmpeg visualizer smoke test: %v", err)
	}

	tmp := t.TempDir()
	sampleAudio := filepath.Join(tmp, "sample.m4a")
	ctx := context.Background()
	prepCmd := exec.CommandContext(ctx, "ffmpeg",
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "anoisesrc=d=0.3:c=pink:r=48000:a=0.4",
		"-c:a", "aac", "-b:a", "192k", sampleAudio,
	)
	if out, err := prepCmd.CombinedOutput(); err != nil {
		t.Fatalf("prepare sample audio failed: %v\n%s", err, string(out))
	}

	filtersOut, err := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-filters").CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg -filters failed: %v", err)
	}
	avail := ParseFiltersOutput(filtersOut)

	for _, spec := range ListVisualizers() {
		t.Run(spec.ID, func(t *testing.T) {
			if ok, missing := LegacyPresetAvailable(spec.ID, avail); !ok {
				t.Skipf("ffmpeg build lacks required legacy filter %q", missing)
			}
			args, err := BuildPathDArgs(sampleAudio, "", filepath.Join(tmp, "unused.mp4"), false, 0.3, VisualizerConfig{
				Preset:     spec.ID,
				Theme:      "studio-mint",
				Glow:       true,
				Brightness: 45,
			}, []string{"-c:v", "libx264", "-preset", "ultrafast", "-crf", "28"})
			if err != nil {
				t.Fatal(err)
			}
			// Keep all flags (including -shortest on infinite color=c=black source) and direct output to -f null -.
			nullArgs := append([]string(nil), args[:len(args)-1]...)
			nullArgs = append(nullArgs, "-f", "null", "-")
			cmd := exec.CommandContext(ctx, "ffmpeg", nullArgs...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("ffmpeg failed for preset %q: %v\nargs: %v\noutput:\n%s", spec.ID, err, nullArgs, string(out))
			}
		})
	}
}

func TestBuildPathDPreviewArgs(t *testing.T) {
	cases := []struct {
		name        string
		opts        PreviewOptions
		wantSubstrs []string
		omitSubstrs []string
		wantErr     bool
	}{
		{
			name: "black preset defaults without subtitles or offset",
			opts: PreviewOptions{
				OutPNGPath: "preview.png",
				Config:     VisualizerConfig{Preset: "black", Resolution: "1440p", Brightness: 100},
			},
			wantSubstrs: []string{"-f lavfi -i color=c=black:s=2560x1440:r=10", "-vf format=yuv420p", "-frames:v 1 preview.png"},
			omitSubstrs: []string{"-ss", "-filter_complex", "subtitles="},
		},
		{
			name: "black preset with title overlay, fade, and offset",
			opts: PreviewOptions{
				ASSPath:       `C:\tmp\titles.ass`,
				OutPNGPath:    "black_sub.png",
				OverlayTitles: true,
				OffsetSec:     5.0,
				TotalDuration: 120.0,
				Config:        VisualizerConfig{Preset: "black", FadeToBlack: 60 * time.Second},
			},
			wantSubstrs: []string{"-f lavfi -i color=c=black:s=1920x1080:r=10", "subtitles='C\\:/tmp/titles.ass',fade=t=out:st=60:d=15:color=black,format=yuv420p", "-ss 5 -frames:v 1 black_sub.png"},
		},
		{
			name: "audio-reactive preset with lavfi source and output offset",
			opts: PreviewOptions{
				AudioInput:    "aevalsrc=0:c=stereo:s=48000:d=5.5",
				IsLavfi:       true,
				ASSPath:       "/tmp/titles.ass",
				OutPNGPath:    "/tmp/out.png",
				OverlayTitles: true,
				OffsetSec:     0.25,
				TotalDuration: 60.0,
				Config:        VisualizerConfig{Preset: "ember", Theme: "oled-ember", Resolution: "1080p", Glow: true, Brightness: 45},
			},
			wantSubstrs: []string{"-f lavfi -i aevalsrc=0:c=stereo:s=48000:d=5.5", "-filter_complex", "colorchannelmixer=rr=0.45:gg=0.45:bb=0.45", "subtitles='/tmp/titles.ass'", "-map [vout] -ss 0.25 -frames:v 1 /tmp/out.png"},
		},
		{
			name: "audio-reactive preset with lavfi source and zero offset omits -ss",
			opts: PreviewOptions{
				AudioInput: "aevalsrc=0:c=stereo:s=48000:d=1.0",
				IsLavfi:    true,
				OutPNGPath: "/tmp/out_zero.png",
				OffsetSec:  0,
				Config:     VisualizerConfig{Preset: "bars"},
			},
			wantSubstrs: []string{"-f lavfi -i aevalsrc=0:c=stereo:s=48000:d=1.0", "-map [vout] -frames:v 1 /tmp/out_zero.png"},
			omitSubstrs: []string{"-ss"},
		},
		{
			name: "audio-reactive preset with mp3 file at 5s uses 3s pre-input seek and 2s output seek with overlay and fade",
			opts: PreviewOptions{
				AudioInput:    "/music/track.mp3",
				IsLavfi:       false,
				ASSPath:       "/tmp/titles.ass",
				OutPNGPath:    "/tmp/mp3_5s.png",
				OverlayTitles: true,
				OffsetSec:     5.0,
				TotalDuration: 120.0,
				Config:        VisualizerConfig{Preset: "bars", FadeToBlack: 4 * time.Second},
			},
			wantSubstrs: []string{"-ss 3 -i /music/track.mp3", "subtitles='/tmp/titles.ass'", "fade=t=out:st=1:d=15:color=black", "-map [vout] -ss 2 -frames:v 1 /tmp/mp3_5s.png"},
			omitSubstrs: []string{"-f lavfi"},
		},
		{
			name: "audio-reactive preset with mp3 file and fade earlier than preSeek clamps fade to 10ms",
			opts: PreviewOptions{
				AudioInput:    "/music/track.mp3",
				IsLavfi:       false,
				OutPNGPath:    "/tmp/mp3_fade_clamped.png",
				OffsetSec:     12.5,
				TotalDuration: 18.0,
				Config:        VisualizerConfig{Preset: "waves", Theme: "midnight-cyan", Resolution: "4k", Glow: false, Brightness: 80, FadeToBlack: 3 * time.Second},
			},
			wantSubstrs: []string{"-ss 10.5 -i /music/track.mp3", "s=3840x2160", "fade=t=out:st=0.01:d=7.49:color=black", "-map [vout] -ss 2 -frames:v 1 /tmp/mp3_fade_clamped.png"},
			omitSubstrs: []string{"-f lavfi"},
		},
		{
			name: "audio-reactive preset with mp3 file at 1.5s uses output seek only",
			opts: PreviewOptions{
				AudioInput: "/music/track.mp3",
				IsLavfi:    false,
				OutPNGPath: "/tmp/mp3_1_5s.png",
				OffsetSec:  1.5,
				Config:     VisualizerConfig{Preset: "bars"},
			},
			wantSubstrs: []string{"-y -hide_banner -loglevel error -i /music/track.mp3", "-map [vout] -ss 1.5 -frames:v 1 /tmp/mp3_1_5s.png"},
		},
		{
			name: "audio-reactive preset with mp3 file and zero offset omits -ss",
			opts: PreviewOptions{
				AudioInput: "/music/track.mp3",
				IsLavfi:    false,
				OutPNGPath: "/tmp/mp3_zero.png",
				OffsetSec:  0,
				Config:     VisualizerConfig{Preset: "bars"},
			},
			omitSubstrs: []string{"-ss"},
		},
		{
			name: "overlayTitles enabled without assPath returns error",
			opts: PreviewOptions{
				AudioInput:    "song.mp3",
				OutPNGPath:    "out.png",
				OverlayTitles: true,
				Config:        VisualizerConfig{Preset: "bars"},
			},
			wantErr: true,
		},
		{
			name: "invalid preset returns error",
			opts: PreviewOptions{
				AudioInput: "song.mp3",
				OutPNGPath: "out.png",
				Config:     VisualizerConfig{Preset: "bogus"},
			},
			wantErr: true,
		},
		{
			name: "missing output PNG path returns error",
			opts: PreviewOptions{
				AudioInput: "song.mp3",
				OutPNGPath: "   ",
				Config:     VisualizerConfig{Preset: "bars"},
			},
			wantErr: true,
		},
		{
			name: "missing audio input for non-black preset returns error",
			opts: PreviewOptions{
				AudioInput: "",
				OutPNGPath: "out.png",
				Config:     VisualizerConfig{Preset: "bars"},
			},
			wantErr: true,
		},
		{
			name: "negative offsetSec returns error",
			opts: PreviewOptions{
				AudioInput: "song.mp3",
				OutPNGPath: "out.png",
				OffsetSec:  -1,
				Config:     VisualizerConfig{Preset: "bars"},
			},
			wantErr: true,
		},
		{
			name: "NaN offsetSec returns error",
			opts: PreviewOptions{
				AudioInput: "song.mp3",
				OutPNGPath: "out.png",
				OffsetSec:  math.NaN(),
				Config:     VisualizerConfig{Preset: "bars"},
			},
			wantErr: true,
		},
		{
			name: "negative totalDuration returns error",
			opts: PreviewOptions{
				AudioInput:    "song.mp3",
				OutPNGPath:    "out.png",
				TotalDuration: -1,
				Config:        VisualizerConfig{Preset: "bars"},
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args, err := BuildPathDPreviewArgs(tc.opts)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got args=%v", args)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			joined := strings.Join(args, " ")
			for _, want := range tc.wantSubstrs {
				if !strings.Contains(joined, want) {
					t.Fatalf("expected %q in args:\n%s", want, joined)
				}
			}
			for _, omit := range tc.omitSubstrs {
				if strings.Contains(joined, omit) {
					t.Fatalf("did not expect %q in args:\n%s", omit, joined)
				}
			}
		})
	}
}

func TestParseVisualizerSizeAndValidation(t *testing.T) {
	if len(ListVisualizerPositions()) != 5 {
		t.Fatalf("expected 5 visualizer positions, got %d", len(ListVisualizerPositions()))
	}
	if len(ListVisualizerSizes()) != 5 {
		t.Fatalf("expected 5 visualizer sizes, got %d", len(ListVisualizerSizes()))
	}

	cases := []struct {
		name       string
		size       string
		maxW, maxH int
		wantW      int
		wantH      int
		wantCustom bool
		wantNorm   string
		wantErr    bool
	}{
		{"empty defaults to full", "", 1920, 1080, 1920, 1080, false, "full", false},
		{"full 1080p", "full", 1920, 1080, 1920, 1080, false, "full", false},
		{"large 1080p", "large", 1920, 1080, 1440, 810, false, "large", false},
		{"medium 1080p", "medium", 1920, 1080, 1056, 594, false, "medium", false},
		{"small 1080p", "small", 1920, 1080, 672, 378, false, "small", false},
		{"compact-bar 1080p", "compact-bar", 1920, 1080, 1152, 238, false, "compact-bar", false},
		{"compact-bar 4k", "compact-bar", 3840, 2160, 2304, 474, false, "compact-bar", false},
		{"custom exact even", "1200x260", 1920, 1080, 1200, 260, true, "1200x260", false},
		{"custom unicode times and odd rounding", "1201×261", 1920, 1080, 1200, 260, true, "1200x260", false},
		{"custom min boundary", "160x90", 1920, 1080, 160, 90, true, "160x90", false},
		{"custom max boundary", "1920x1080", 1920, 1080, 1920, 1080, true, "1920x1080", false},
		{"custom below min rejected", "158x90", 1920, 1080, 0, 0, false, "", true},
		{"custom above max rejected", "2000x300", 1920, 1080, 0, 0, false, "", true},
		{"custom valid at 4k", "2400x400", 3840, 2160, 2400, 400, true, "2400x400", false},
		{"percent 50%x30% 1080p", "50%x30%", 1920, 1080, 960, 324, true, "50%x30%", false},
		{"percent unicode times 4k", "50%×25%", 3840, 2160, 1920, 540, true, "50%x25%", false},
		{"percent mixed px", "50%x260", 1920, 1080, 960, 260, true, "50%x260", false},
		{"percent 100%x100%", "100%x100%", 1920, 1080, 1920, 1080, true, "100%x100%", false},
		{"percent zero rejected", "0%x50%", 1920, 1080, 0, 0, false, "", true},
		{"percent over 100 rejected", "105%x50%", 1920, 1080, 0, 0, false, "", true},
		{"percent below min px rejected", "5%x5%", 1920, 1080, 0, 0, false, "", true},
		{"unknown preset rejected", "tiny", 1920, 1080, 0, 0, false, "", true},
		{"malformed custom rejected", "1200xabc", 1920, 1080, 0, 0, false, "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, isCustom, norm, err := ParseVisualizerSize(tc.size, tc.maxW, tc.maxH)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %dx%d (%s)", tc.size, w, h, norm)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if w != tc.wantW || h != tc.wantH || isCustom != tc.wantCustom || norm != tc.wantNorm {
				t.Fatalf("got (%d,%d,%v,%q), want (%d,%d,%v,%q)", w, h, isCustom, norm, tc.wantW, tc.wantH, tc.wantCustom, tc.wantNorm)
			}
		})
	}
}

func TestVisualizerUsesTopTitleOverlay(t *testing.T) {
	cases := []struct {
		pos, size string
		want      bool
	}{
		{"center", "full", false},
		{"bottom", "full", false},
		{"bottom", "", false},
		{"bottom", "compact-bar", true},
		{"bottom-left", "small", true},
		{"bottom-right", "1200x260", true},
		{"bottom", "50%x25%", true},
		{"top", "small", false},
		{"center", "medium", false},
	}
	for _, tc := range cases {
		if got := VisualizerUsesTopTitleOverlay(tc.pos, tc.size); got != tc.want {
			t.Errorf("VisualizerUsesTopTitleOverlay(%q, %q) = %v, want %v", tc.pos, tc.size, got, tc.want)
		}
	}
}

func TestResolveVisualizerRect(t *testing.T) {
	cases := []struct {
		name string
		w, h int
		pos  string
		size string
		want VisualizerRect
	}{
		{"full ignores position", 1920, 1080, "bottom", "full", VisualizerRect{0, 0, 1920, 1080}},
		{"bottom compact-bar 1080p", 1920, 1080, "bottom", "compact-bar", VisualizerRect{384, 788, 1152, 238}},
		{"top small 1080p", 1920, 1080, "top", "small", VisualizerRect{624, 54, 672, 378}},
		{"bottom-left small 1080p", 1920, 1080, "bottom-left", "small", VisualizerRect{96, 648, 672, 378}},
		{"bottom-right custom 1080p", 1920, 1080, "bottom-right", "600x200", VisualizerRect{1224, 826, 600, 200}},
		{"bottom percent 50%x25% 1080p", 1920, 1080, "bottom", "50%x25%", VisualizerRect{480, 756, 960, 270}},
		{"oversized custom clamps inside canvas", 1920, 1080, "bottom-right", "1900x200", VisualizerRect{0, 826, 1900, 200}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveVisualizerRect(tc.w, tc.h, tc.pos, tc.size)
			if got != tc.want {
				t.Fatalf("ResolveVisualizerRect(%d,%d,%q,%q) = %+v, want %+v", tc.w, tc.h, tc.pos, tc.size, got, tc.want)
			}
			if got.X%2 != 0 || got.Y%2 != 0 || got.Width%2 != 0 || got.Height%2 != 0 {
				t.Fatalf("expected even alignment, got %+v", got)
			}
		})
	}
}

func TestBuildPathDFilterComplexPositionAndSize(t *testing.T) {
	t.Run("cqt bottom compact-bar pads before glow", func(t *testing.T) {
		cfg := VisualizerConfig{
			Preset:     "cqt",
			Theme:      "studio-mint",
			Resolution: Resolution1080p,
			Position:   "bottom",
			Size:       "compact-bar",
			Glow:       true,
			Brightness: 100,
		}
		fc, err := BuildPathDFilterComplex("", false, 60, cfg)
		if err != nil {
			t.Fatalf("BuildPathDFilterComplex failed: %v", err)
		}
		wantBox := "showcqt=s=1152x238:"
		wantPad := "pad=1920:1080:384:788:black"
		if !strings.Contains(fc, wantBox) || !strings.Contains(fc, wantPad) {
			t.Fatalf("expected %q and %q in:\n%s", wantBox, wantPad, fc)
		}
		if strings.Index(fc, wantPad) > strings.Index(fc, "gblur=") {
			t.Fatalf("expected pad before gblur so glow does not clip:\n%s", fc)
		}
	})

	t.Run("ember custom size pads before built-in gblur", func(t *testing.T) {
		cfg := VisualizerConfig{
			Preset:     "ember",
			Theme:      "oled-ember",
			Resolution: Resolution1080p,
			Position:   "bottom-left",
			Size:       "800x240",
			Glow:       true,
			Brightness: 100,
		}
		fc, err := BuildPathDFilterComplex("", false, 60, cfg)
		if err != nil {
			t.Fatalf("BuildPathDFilterComplex failed: %v", err)
		}
		wantPad := "pad=1920:1080:96:786:black"
		if !strings.Contains(fc, "showwaves=s=800x240:") || !strings.Contains(fc, wantPad) {
			t.Fatalf("unexpected ember filtergraph:\n%s", fc)
		}
		if strings.Index(fc, wantPad) > strings.Index(fc, "gblur=") {
			t.Fatalf("expected pad before gblur in ember:\n%s", fc)
		}
	})
}

func TestBuildPathDFilterComplexCFRAndSegmentedParity(t *testing.T) {
	cfg := VisualizerConfig{
		Preset:      "bars",
		Theme:       "studio-mint",
		Resolution:  Resolution1080p,
		Glow:        true,
		Brightness:  65,
		FadeToBlack: 5 * time.Minute,
	}
	fc, err := BuildPathDFilterComplex("/tmp/titles.ass", true, 600, cfg)
	if err != nil {
		t.Fatalf("BuildPathDFilterComplex failed: %v", err)
	}

	fpsIdx := strings.Index(fc, "fps=30")
	brightIdx := strings.Index(fc, "colorchannelmixer=rr=0.65:gg=0.65:bb=0.65")
	subIdx := strings.Index(fc, "subtitles='/tmp/titles.ass'")
	fadeIdx := strings.Index(fc, "fade=t=out:")
	yuvIdx := strings.Index(fc, "format=yuv420p[vout]")
	if fpsIdx < 0 {
		t.Fatalf("expected CFR fps=30 guard in BuildPathDFilterComplex:\n%s", fc)
	}
	if fpsIdx >= brightIdx || brightIdx >= subIdx || subIdx >= fadeIdx || fadeIdx >= yuvIdx {
		t.Fatalf("expected order fps -> brightness -> subtitles -> fade -> yuv420p, got indices (%d, %d, %d, %d, %d):\n%s",
			fpsIdx, brightIdx, subIdx, fadeIdx, yuvIdx, fc)
	}

	segArgs, err := BuildSegmentArgs(
		TrackSegmentSpec{
			Index:        0,
			SlotDuration: 10,
			LayerMode:    LayerBackdrop,
		},
		Layer0Spec{
			Mode:       Layer0Visualizer,
			Visualizer: cfg,
		},
		"/tmp/merged.m4a",
		"/tmp/seg_0000.mp4",
		TransitionCut,
		30,
		1920,
		1080,
		600,
		nil,
	)
	if err != nil {
		t.Fatalf("BuildSegmentArgs failed: %v", err)
	}
	var segFC string
	for i := 0; i < len(segArgs)-1; i++ {
		if segArgs[i] == "-filter_complex" {
			segFC = segArgs[i+1]
			break
		}
	}
	wantPrefix := strings.Split(fc, "[vl0];")[0] + "[vl0];"
	if !strings.HasPrefix(segFC, wantPrefix) {
		t.Fatalf("expected segmented Layer 0 filtergraph to share exact visualizer chain prefix:\nwant prefix:\n%s\ngot:\n%s", wantPrefix, segFC)
	}
}
