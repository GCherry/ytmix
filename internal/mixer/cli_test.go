package mixer

import (
	"strings"
	"testing"
	"time"

	"github.com/GCherry/ytmix/internal/render"
)

func TestNormalizeOutputFilename(t *testing.T) {
	cases := []struct {
		raw, ext, fallback, want string
	}{
		{"", ".mp4", "output.mp4", "output.mp4"},
		{"   ", ".mp4", "output.mp4", "output.mp4"},
		{"dir/", ".mp4", "output.mp4", "output.mp4"},
		{`dir\`, ".mp4", "output.mp4", "output.mp4"},
		{".", ".txt", "timestamps.txt", "timestamps.txt"},
		{"..", ".txt", "timestamps.txt", "timestamps.txt"},
		{"my_mix", ".mp4", "output.mp4", "my_mix.mp4"},
		{"my_mix.mp4", ".mp4", "output.mp4", "my_mix.mp4"},
		{"sub/my_mix", ".mp4", "output.mp4", "sub/my_mix.mp4"},
		{"chapters", ".txt", "timestamps.txt", "chapters.txt"},
	}
	for _, tc := range cases {
		if got := NormalizeOutputFilename(tc.raw, tc.ext, tc.fallback); got != tc.want {
			t.Errorf("NormalizeOutputFilename(%q, %q, %q) = %q, want %q", tc.raw, tc.ext, tc.fallback, got, tc.want)
		}
	}
}

func TestNeedsTrackMediaManifest(t *testing.T) {
	if NeedsTrackMediaManifest(Config{TrackMedia: "auto"}) {
		t.Fatal("expected plain auto config not to require manifest")
	}
	if !NeedsTrackMediaManifest(Config{TrackMedia: "custom.json"}) {
		t.Fatal("expected manifest path config to require manifest")
	}

	bTrue := true
	dur := 8
	cases := []struct {
		name string
		ov   TrackMediaOverride
	}{
		{"visualizer", TrackMediaOverride{Visualizer: &render.VisualizerConfig{Preset: "bars"}}},
		{"media path", TrackMediaOverride{MediaPath: "cover.png"}},
		{"explicit empty", TrackMediaOverride{ExplicitEmpty: true}},
		{"layer mode", TrackMediaOverride{LayerMode: render.LayerArtCard}},
		{"art card pos", TrackMediaOverride{ArtCardPosition: "top-left"}},
		{"art card size", TrackMediaOverride{ArtCardSize: "small"}},
		{"overlay titles", TrackMediaOverride{OverlayTitles: &bTrue}},
		{"dim titles", TrackMediaOverride{DimTitles: &bTrue}},
		{"font name", TrackMediaOverride{FontName: "Inter"}},
		{"title duration", TrackMediaOverride{TitleDuration: &dur}},
		{"transition", TrackMediaOverride{Transition: render.TransitionDip}},
		{"beat reactive", TrackMediaOverride{BeatReactive: &bTrue}},
		{"track bpm", TrackMediaOverride{TrackBPM: 120}},
		{"motion subtlety", TrackMediaOverride{MotionSubtlety: 55}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !NeedsTrackMediaManifest(Config{TrackOverrides: []TrackMediaOverride{tc.ov}}) {
				t.Fatalf("expected override %q to require manifest", tc.name)
			}
		})
	}
}

func TestBuildCLIArgsAndFormatCLICommand(t *testing.T) {
	t.Run("custom visualizer 4k 5%x5%, loop flags, sound, and shell-safe hex quoting", func(t *testing.T) {
		cfg := Config{
			AudioDir:             "./my tracks",
			Visualizer:           "bars",
			VisualizerResolution: "4k",
			VisualizerPrimary:    "#3EE6B5",
			VisualizerSecondary:  "#E8BE5A",
			VisualizerBG:         "#0B0C0D",
			VisualizerPosition:   "bottom-right",
			VisualizerSize:       "5%x5%",
			VisualizerGlow:       false,
			VisualizerBrightness: 45,
			FadeToBlack:          15 * time.Minute,
			OverlayTitles:        true,
			DimTitles:            true,
			TitleDuration:        12,
			FontName:             "Playfair Display",
			Normalize:            true,
			Crossfade:            3.5,
			Shuffle:              true,
			OutDir:               "./renders",
			Out:                  "night_mix",
			Timestamps:           "chapters",
			AnimateLoops:         true,
			BeatReactive:         true,
			MotionSubtlety:       65,
			LoopProvider:         "gemini",
			LoopModel:            "gemini-omni-1.2-flash",
			LoopDuration:         6,
			LoopPrompt:           "slow rain glow",
			LoopMaxCostUSD:       0.5,
			TrackMediaLayout:     "card",
			ArtCardPosition:      "bottom-left",
			ArtCardSize:          "35%x50%",
			TrackTransition:      "dip",
			TrackOverrides: []TrackMediaOverride{
				{Visualizer: &render.VisualizerConfig{Preset: "waves"}},
			},
		}
		args := BuildCLIArgs(cfg, CLISynthesisOptions{
			BGMode:          "visualizer",
			PerTrackEnabled: true,
			Sound:           "chime",
		})
		cmd := FormatCLICommand(args)
		for _, want := range []string{
			`--audio-dir "./my tracks"`,
			`--visualizer bars`,
			`--visualizer-resolution 4k`,
			`--visualizer-primary "#3EE6B5"`,
			`--visualizer-secondary "#E8BE5A"`,
			`--visualizer-bg "#0B0C0D"`,
			`--visualizer-position bottom-right`,
			`--visualizer-size 5%x5%`,
			`--visualizer-glow=false`,
			`--visualizer-brightness 45`,
			`--fade-to-black 15m`,
			`--track-media track_media_manifest.json`,
			`--track-media-layout card`,
			`--art-card-position bottom-left`,
			`--art-card-size 35%x50%`,
			`--track-transition dip`,
			`--out-dir ./renders`,
			`--out night_mix.mp4`,
			`--timestamps chapters.txt`,
			`--crossfade 3.5`,
			`--normalize`,
			`--overlay-titles`,
			`--dim-titles`,
			`--title-duration 12`,
			`--font-name "Playfair Display"`,
			`--shuffle`,
			`--animate-loops`,
			`--beat-reactive`,
			`--motion-subtlety 65`,
			`--loop-provider gemini`,
			`--loop-model gemini-omni-1.2-flash`,
			`--loop-max-cost 0.50`,
			`--loop-duration 6`,
			`--loop-prompt "slow rain glow"`,
			`--sound chime`,
		} {
			if !strings.Contains(cmd, want) {
				t.Errorf("CLI command missing %s\ngot: %s", want, cmd)
			}
		}
	})

	t.Run("placeholder background quoted, sound none omitted, omitOutDir honored", func(t *testing.T) {
		hasCustom := false
		args := BuildCLIArgs(Config{
			OutDir:           "/secret/server/path",
			Out:              "output.mp4",
			Timestamps:       "timestamps.txt",
			VisualizerGlow:   true,
			MotionSubtlety:   40,
			LoopProvider:     "local",
			TrackMediaLayout: "auto",
		}, CLISynthesisOptions{
			BGMode:                  "upload",
			PerTrackEnabled:         true,
			HasCustomTrackOverrides: &hasCustom,
			Sound:                   "none",
			OmitOutDir:              true,
		})
		cmd := FormatCLICommand(args)
		if !strings.Contains(cmd, `--bg "<background-visual>"`) {
			t.Errorf("expected quoted placeholder bg, got: %s", cmd)
		}
		if !strings.Contains(cmd, `--track-media auto`) {
			t.Errorf("expected --track-media auto when HasCustomTrackOverrides=false, got: %s", cmd)
		}
		for _, forbidden := range []string{"--out-dir", "/secret/server/path", "--sound", "--motion-subtlety", "--loop-provider"} {
			if strings.Contains(cmd, forbidden) {
				t.Errorf("unexpected %q in CLI command: %s", forbidden, cmd)
			}
		}
	})
}
