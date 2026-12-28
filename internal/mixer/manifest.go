package mixer

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GCherry/ytmix/internal/render"
)

// TrackMediaMode selects how per-Track visuals are discovered and enabled.
type TrackMediaMode string

const (
	// TrackMediaOff disables per-Track media and uses standard Paths A–D rendering.
	TrackMediaOff TrackMediaMode = "off"
	// TrackMediaAuto discovers sidecar media and embedded ID3 cover art per Track.
	TrackMediaAuto TrackMediaMode = "auto"
)

// TrackMediaLayout selects how discovered or overridden per-Track visuals are framed.
type TrackMediaLayout string

const (
	// TrackMediaLayoutAuto selects Art Card for ID3/near-square media and Fullscreen for widescreen media.
	TrackMediaLayoutAuto TrackMediaLayout = "auto"
	// TrackMediaLayoutFullscreen fills the 16:9 canvas with each Track's visual.
	TrackMediaLayoutFullscreen TrackMediaLayout = "fullscreen"
	// TrackMediaLayoutCard frames each Track's visual as a centered card over Layer 0.
	TrackMediaLayoutCard TrackMediaLayout = "card"
)

// TrackVisualizerOverride is the shared JSON schema for per-Track Auto Visualizer overrides
// across manifests, Studio UI, and MCP.
type TrackVisualizerOverride struct {
	Preset         string `json:"preset,omitempty"`
	Theme          string `json:"theme,omitempty"`
	PrimaryColor   string `json:"primaryColor,omitempty"`
	SecondaryColor string `json:"secondaryColor,omitempty"`
	BGColor        string `json:"bgColor,omitempty"`
	Position       string `json:"position,omitempty"`
	Size           string `json:"size,omitempty"`
	Glow           *bool  `json:"glow,omitempty"`
	Brightness     *int   `json:"brightness,omitempty"`
}

// ToVisualizerConfig converts and validates a TrackVisualizerOverride into a normalized render.VisualizerConfig.
func (v *TrackVisualizerOverride) ToVisualizerConfig(defaultResolution string) (*render.VisualizerConfig, error) {
	if v == nil {
		return nil, nil
	}
	glow := true
	if v.Glow != nil {
		glow = *v.Glow
	}
	brightness := render.DefaultVisualizerBrightness
	if v.Brightness != nil {
		brightness = *v.Brightness
		if brightness < render.MinVisualizerBrightness || brightness > render.MaxVisualizerBrightness {
			return nil, fmt.Errorf("visualizer brightness must be between %d and %d (got %d)",
				render.MinVisualizerBrightness, render.MaxVisualizerBrightness, brightness)
		}
	}
	theme := strings.TrimSpace(v.Theme)
	if strings.EqualFold(theme, "custom") {
		theme = ""
	}
	cfg := render.VisualizerConfig{
		Preset:         strings.TrimSpace(v.Preset),
		Theme:          theme,
		PrimaryColor:   strings.TrimSpace(v.PrimaryColor),
		SecondaryColor: strings.TrimSpace(v.SecondaryColor),
		BGColor:        strings.TrimSpace(v.BGColor),
		Resolution:     strings.TrimSpace(defaultResolution),
		Position:       strings.TrimSpace(v.Position),
		Size:           strings.TrimSpace(v.Size),
		Glow:           glow,
		Brightness:     brightness,
	}
	validated, err := render.ValidateVisualizerConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &validated, nil
}

// TrackVisualizerOverrideFromConfig converts a render.VisualizerConfig into its JSON override representation.
func TrackVisualizerOverrideFromConfig(cfg *render.VisualizerConfig) *TrackVisualizerOverride {
	if cfg == nil {
		return nil
	}
	glow := cfg.Glow
	out := &TrackVisualizerOverride{
		Preset:         strings.TrimSpace(cfg.Preset),
		Theme:          strings.TrimSpace(cfg.Theme),
		PrimaryColor:   strings.TrimSpace(cfg.PrimaryColor),
		SecondaryColor: strings.TrimSpace(cfg.SecondaryColor),
		BGColor:        strings.TrimSpace(cfg.BGColor),
		Position:       strings.TrimSpace(cfg.Position),
		Size:           strings.TrimSpace(cfg.Size),
		Glow:           &glow,
	}
	if cfg.Brightness > 0 {
		brightness := cfg.Brightness
		out.Brightness = &brightness
	}
	return out
}

// TrackMediaOverride configures a per-Track visual and overlay override for programmatic callers,
// manifests, ytmix ui, and ytmix mcp.
type TrackMediaOverride struct {
	TrackIndex      int
	TrackFile       string
	MediaPath       string
	MediaKind       render.BackgroundKind
	LayerMode       render.TrackLayerMode
	ArtCardPosition string
	ArtCardSize     string
	ExplicitEmpty   bool
	Visualizer      *render.VisualizerConfig
	OverlayTitles   *bool
	DimTitles       *bool
	FontName        string
	TitleDuration   *int
	Transition      render.TrackTransition
	BeatReactive    *bool
	TrackBPM        float64
	MotionSubtlety  int

	// Non-JSON caller hints seeded by HTTP intake / callers that already probed Track Visual metadata.
	UseEmbeddedArt bool    `json:"-"`
	MediaWidth     int     `json:"-"`
	MediaHeight    int     `json:"-"`
	MediaFPS       float64 `json:"-"`
}

// ManifestLayer0 configures optional Mix Backdrop (Layer 0) settings inside a track-media JSON manifest.
type ManifestLayer0 struct {
	Mode                 string        `json:"mode,omitempty"`
	BGPath               string        `json:"bgPath,omitempty"`
	Visualizer           string        `json:"visualizer,omitempty"`
	VisualizerTheme      string        `json:"visualizerTheme,omitempty"`
	VisualizerPrimary    string        `json:"visualizerPrimary,omitempty"`
	VisualizerSecondary  string        `json:"visualizerSecondary,omitempty"`
	VisualizerBG         string        `json:"visualizerBg,omitempty"`
	VisualizerResolution string        `json:"visualizerResolution,omitempty"`
	VisualizerPosition   string        `json:"visualizerPosition,omitempty"`
	VisualizerSize       string        `json:"visualizerSize,omitempty"`
	VisualizerGlow       *bool         `json:"visualizerGlow,omitempty"`
	VisualizerBrightness *int          `json:"visualizerBrightness,omitempty"`
	ArtCardPosition      string        `json:"artCardPosition,omitempty"`
	ArtCardSize          string        `json:"artCardSize,omitempty"`
	FadeToBlack          time.Duration `json:"-"`
}

type manifestLayer0JSON struct {
	Mode                 string          `json:"mode,omitempty"`
	BGPath               string          `json:"bgPath,omitempty"`
	Visualizer           string          `json:"visualizer,omitempty"`
	VisualizerTheme      string          `json:"visualizerTheme,omitempty"`
	VisualizerPrimary    string          `json:"visualizerPrimary,omitempty"`
	VisualizerSecondary  string          `json:"visualizerSecondary,omitempty"`
	VisualizerBG         string          `json:"visualizerBg,omitempty"`
	VisualizerResolution string          `json:"visualizerResolution,omitempty"`
	VisualizerPosition   string          `json:"visualizerPosition,omitempty"`
	VisualizerSize       string          `json:"visualizerSize,omitempty"`
	VisualizerGlow       *bool           `json:"visualizerGlow,omitempty"`
	VisualizerBrightness *int            `json:"visualizerBrightness,omitempty"`
	ArtCardPosition      string          `json:"artCardPosition,omitempty"`
	ArtCardSize          string          `json:"artCardSize,omitempty"`
	FadeToBlack          json.RawMessage `json:"fadeToBlack,omitempty"`
}

// MarshalJSON encodes ManifestLayer0, serializing FadeToBlack as a duration string when positive.
func (m ManifestLayer0) MarshalJSON() ([]byte, error) {
	out := manifestLayer0JSON{
		Mode:                 m.Mode,
		BGPath:               m.BGPath,
		Visualizer:           m.Visualizer,
		VisualizerTheme:      m.VisualizerTheme,
		VisualizerPrimary:    m.VisualizerPrimary,
		VisualizerSecondary:  m.VisualizerSecondary,
		VisualizerBG:         m.VisualizerBG,
		VisualizerResolution: m.VisualizerResolution,
		VisualizerPosition:   m.VisualizerPosition,
		VisualizerSize:       m.VisualizerSize,
		VisualizerGlow:       m.VisualizerGlow,
		VisualizerBrightness: m.VisualizerBrightness,
		ArtCardPosition:      m.ArtCardPosition,
		ArtCardSize:          m.ArtCardSize,
	}
	if m.FadeToBlack > 0 {
		raw, err := json.Marshal(m.FadeToBlack.String())
		if err != nil {
			return nil, err
		}
		out.FadeToBlack = raw
	}
	return json.Marshal(out)
}

// UnmarshalJSON decodes ManifestLayer0, accepting FadeToBlack as either a duration string (e.g. "15m") or nanoseconds.
func (m *ManifestLayer0) UnmarshalJSON(data []byte) error {
	var raw manifestLayer0JSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.Mode = raw.Mode
	m.BGPath = raw.BGPath
	m.Visualizer = raw.Visualizer
	m.VisualizerTheme = raw.VisualizerTheme
	m.VisualizerPrimary = raw.VisualizerPrimary
	m.VisualizerSecondary = raw.VisualizerSecondary
	m.VisualizerBG = raw.VisualizerBG
	m.VisualizerResolution = raw.VisualizerResolution
	m.VisualizerPosition = raw.VisualizerPosition
	m.VisualizerSize = raw.VisualizerSize
	m.VisualizerGlow = raw.VisualizerGlow
	m.VisualizerBrightness = raw.VisualizerBrightness
	m.ArtCardPosition = raw.ArtCardPosition
	m.ArtCardSize = raw.ArtCardSize
	m.FadeToBlack = 0
	if len(raw.FadeToBlack) > 0 && string(raw.FadeToBlack) != "null" {
		var durStr string
		if err := json.Unmarshal(raw.FadeToBlack, &durStr); err == nil {
			if strings.TrimSpace(durStr) != "" {
				d, err := time.ParseDuration(strings.TrimSpace(durStr))
				if err != nil {
					return fmt.Errorf("invalid layer0 fadeToBlack duration %q: %w", durStr, err)
				}
				m.FadeToBlack = d
			}
			return nil
		}
		var durNs int64
		if err := json.Unmarshal(raw.FadeToBlack, &durNs); err == nil {
			m.FadeToBlack = time.Duration(durNs)
			return nil
		}
		return fmt.Errorf("invalid layer0 fadeToBlack value %s", string(raw.FadeToBlack))
	}
	return nil
}

// ManifestTrackEntry configures a single Track's visual attachment in a track-media JSON manifest.
// Mode is retained as a legacy alias for LayerMode and is normalized to LayerMode on parse.
type ManifestTrackEntry struct {
	File            string                   `json:"file"`
	Media           string                   `json:"media,omitempty"`
	Mode            string                   `json:"mode,omitempty"`
	LayerMode       string                   `json:"layerMode,omitempty"`
	ArtCardPosition string                   `json:"artCardPosition,omitempty"`
	ArtCardSize     string                   `json:"artCardSize,omitempty"`
	ExplicitEmpty   bool                     `json:"explicitEmpty,omitempty"`
	Visualizer      *TrackVisualizerOverride `json:"visualizer,omitempty"`
	OverlayTitles   *bool                    `json:"overlayTitles,omitempty"`
	DimTitles       *bool                    `json:"dimTitles,omitempty"`
	FontName        string                   `json:"fontName,omitempty"`
	TitleDuration   *int                     `json:"titleDuration,omitempty"`
	Transition      string                   `json:"transition,omitempty"`
	BeatReactive    *bool                    `json:"beatReactive,omitempty"`
	TrackBPM        float64                  `json:"trackBpm,omitempty"`
	MotionSubtlety  int                      `json:"motionSubtlety,omitempty"`
}

// TrackMediaManifest is the JSON manifest schema loaded by `--track-media <manifest.json>`.
type TrackMediaManifest struct {
	Layer0     *ManifestLayer0      `json:"layer0,omitempty"`
	Auto       bool                 `json:"auto,omitempty"`
	Layout     string               `json:"layout,omitempty"`
	Transition string               `json:"transition,omitempty"`
	Tracks     []ManifestTrackEntry `json:"tracks,omitempty"`
}

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func resolveManifestPathRef(baseDir, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || filepath.IsAbs(trimmed) {
		return trimmed
	}
	return filepath.Clean(filepath.Join(baseDir, trimmed))
}

func resolveManifestEntryLayerMode(entry ManifestTrackEntry) (render.TrackLayerMode, error) {
	m1 := strings.TrimSpace(entry.LayerMode)
	m2 := strings.TrimSpace(entry.Mode)
	if m1 != "" && m2 != "" && !strings.EqualFold(m1, m2) {
		return "", fmt.Errorf("track %q specifies conflicting layerMode %q and mode %q", entry.File, m1, m2)
	}
	raw := m1
	if raw == "" {
		raw = m2
	}
	if raw == "" {
		return "", nil
	}
	return render.ValidateTrackLayerMode(render.TrackLayerMode(raw))
}

// ValidateTrackMediaOverride normalizes and validates a canonical TrackMediaOverride against
// the target canvas dimensions and default Art Card position.
func ValidateTrackMediaOverride(ov TrackMediaOverride, canvasW, canvasH int, defaultArtPos string) (TrackMediaOverride, error) {
	ov.TrackFile = strings.TrimSpace(ov.TrackFile)
	ov.MediaPath = strings.TrimSpace(ov.MediaPath)
	ov.ArtCardPosition = strings.TrimSpace(ov.ArtCardPosition)
	ov.ArtCardSize = strings.TrimSpace(ov.ArtCardSize)
	ov.FontName = strings.TrimSpace(ov.FontName)

	if strings.ContainsRune(ov.TrackFile, '\x00') {
		return TrackMediaOverride{}, errors.New("track file must not contain null bytes")
	}
	if strings.ContainsRune(ov.MediaPath, '\x00') {
		return TrackMediaOverride{}, errors.New("media path must not contain null bytes")
	}
	if ov.ExplicitEmpty && ov.MediaPath != "" {
		return TrackMediaOverride{}, errors.New("cannot set explicitEmpty=true when mediaPath is provided")
	}
	if ov.ExplicitEmpty && ov.Visualizer != nil {
		return TrackMediaOverride{}, errors.New("cannot set explicitEmpty=true when visualizer is provided")
	}
	if ov.LayerMode != "" {
		normMode, err := render.ValidateTrackLayerMode(ov.LayerMode)
		if err != nil {
			return TrackMediaOverride{}, err
		}
		ov.LayerMode = normMode
	}
	if canvasW <= 0 || canvasH <= 0 {
		canvasW, canvasH = 1920, 1080
	}
	ovArtPos := defaultArtPos
	if strings.TrimSpace(ovArtPos) == "" {
		ovArtPos = render.DefaultArtCardPosition
	}
	if ov.ArtCardPosition != "" {
		_, _, _, parsedPos, err := render.ParseArtCardPosition(ov.ArtCardPosition, canvasW, canvasH)
		if err != nil {
			return TrackMediaOverride{}, err
		}
		ov.ArtCardPosition = parsedPos
		ovArtPos = parsedPos
	}
	if ov.ArtCardSize != "" {
		if _, _, _, _, err := render.ParseArtCardSize(ov.ArtCardSize, ovArtPos, canvasW, canvasH); err != nil {
			return TrackMediaOverride{}, err
		}
	}
	if ov.MediaPath != "" {
		if _, _, err := render.ClassifyBackground(ov.MediaPath); err != nil {
			return TrackMediaOverride{}, fmt.Errorf("media: %w", err)
		}
	}
	if ov.MediaKind != "" && ov.MediaKind != render.BackgroundKindImage && ov.MediaKind != render.BackgroundKindVideo {
		return TrackMediaOverride{}, fmt.Errorf("invalid media kind %q", ov.MediaKind)
	}
	if ov.Visualizer != nil {
		validated, err := render.ValidateVisualizerConfig(*ov.Visualizer)
		if err != nil {
			return TrackMediaOverride{}, fmt.Errorf("visualizer: %w", err)
		}
		ov.Visualizer = &validated
	}
	if strings.TrimSpace(string(ov.Transition)) != "" {
		normTr, err := render.ValidateTrackTransition(ov.Transition)
		if err != nil {
			return TrackMediaOverride{}, fmt.Errorf("transition: %w", err)
		}
		ov.Transition = normTr
	}
	if ov.TitleDuration != nil && *ov.TitleDuration < 0 {
		return TrackMediaOverride{}, fmt.Errorf("titleDuration must be >= 0 (got %d)", *ov.TitleDuration)
	}
	if math.IsNaN(ov.TrackBPM) || math.IsInf(ov.TrackBPM, 0) || ov.TrackBPM < 0 {
		return TrackMediaOverride{}, fmt.Errorf("trackBpm must be finite and >= 0 (got %v)", ov.TrackBPM)
	}
	if ov.MotionSubtlety < 0 || ov.MotionSubtlety > 100 {
		return TrackMediaOverride{}, fmt.Errorf("motionSubtlety must be between 0 and 100 (got %d)", ov.MotionSubtlety)
	}
	return ov, nil
}

// ToOverride converts a ManifestTrackEntry into a canonical TrackMediaOverride.
func (e ManifestTrackEntry) ToOverride(trackIndex int, defaultResolution string) (TrackMediaOverride, error) {
	mode, err := resolveManifestEntryLayerMode(e)
	if err != nil {
		return TrackMediaOverride{}, err
	}
	mediaRef := strings.TrimSpace(e.Media)
	if strings.ContainsRune(mediaRef, '\x00') {
		return TrackMediaOverride{}, errors.New("media path must not contain null bytes")
	}
	if e.ExplicitEmpty && mediaRef != "" {
		return TrackMediaOverride{}, errors.New("cannot set explicitEmpty=true when media is provided")
	}
	if e.ExplicitEmpty && e.Visualizer != nil {
		return TrackMediaOverride{}, errors.New("cannot set explicitEmpty=true when visualizer is provided")
	}
	var mediaKind render.BackgroundKind
	if mediaRef != "" {
		k, _, err := render.ClassifyBackground(mediaRef)
		if err != nil {
			return TrackMediaOverride{}, fmt.Errorf("media: %w", err)
		}
		mediaKind = k
	}
	var vizCfg *render.VisualizerConfig
	if e.Visualizer != nil {
		vizCfg, err = e.Visualizer.ToVisualizerConfig(defaultResolution)
		if err != nil {
			return TrackMediaOverride{}, fmt.Errorf("visualizer: %w", err)
		}
	}
	explicitEmpty := e.ExplicitEmpty || (mediaRef == "" && mode == render.LayerBackdrop && vizCfg == nil)
	return TrackMediaOverride{
		TrackIndex:      trackIndex,
		TrackFile:       strings.TrimSpace(e.File),
		MediaPath:       mediaRef,
		MediaKind:       mediaKind,
		LayerMode:       mode,
		ArtCardPosition: strings.TrimSpace(e.ArtCardPosition),
		ArtCardSize:     strings.TrimSpace(e.ArtCardSize),
		ExplicitEmpty:   explicitEmpty,
		Visualizer:      vizCfg,
		OverlayTitles:   cloneBoolPtr(e.OverlayTitles),
		DimTitles:       cloneBoolPtr(e.DimTitles),
		FontName:        strings.TrimSpace(e.FontName),
		TitleDuration:   cloneIntPtr(e.TitleDuration),
		Transition:      render.TrackTransition(strings.TrimSpace(e.Transition)),
		BeatReactive:    cloneBoolPtr(e.BeatReactive),
		TrackBPM:        e.TrackBPM,
		MotionSubtlety:  e.MotionSubtlety,
	}, nil
}

// ManifestTrackEntryFromOverride builds a canonical ManifestTrackEntry from a TrackMediaOverride
// (omitting the legacy Mode alias).
func ManifestTrackEntryFromOverride(file string, ov TrackMediaOverride) ManifestTrackEntry {
	return ManifestTrackEntry{
		File:            strings.TrimSpace(file),
		Media:           strings.TrimSpace(ov.MediaPath),
		LayerMode:       string(ov.LayerMode),
		ArtCardPosition: strings.TrimSpace(ov.ArtCardPosition),
		ArtCardSize:     strings.TrimSpace(ov.ArtCardSize),
		ExplicitEmpty:   ov.ExplicitEmpty,
		Visualizer:      TrackVisualizerOverrideFromConfig(ov.Visualizer),
		OverlayTitles:   cloneBoolPtr(ov.OverlayTitles),
		DimTitles:       cloneBoolPtr(ov.DimTitles),
		FontName:        strings.TrimSpace(ov.FontName),
		TitleDuration:   cloneIntPtr(ov.TitleDuration),
		Transition:      strings.TrimSpace(string(ov.Transition)),
		BeatReactive:    cloneBoolPtr(ov.BeatReactive),
		TrackBPM:        ov.TrackBPM,
		MotionSubtlety:  ov.MotionSubtlety,
	}
}

// BuildTrackMediaManifest constructs a canonical, round-trip-safe TrackMediaManifest from cfg and tracks.
func BuildTrackMediaManifest(cfg Config, tracks []Track) TrackMediaManifest {
	l0 := &ManifestLayer0{}
	if bg := strings.TrimSpace(cfg.BG); bg != "" {
		l0.Mode = string(render.Layer0Media)
		l0.BGPath = bg
	} else if strings.EqualFold(strings.TrimSpace(cfg.Visualizer), "black") {
		l0.Mode = string(render.Layer0Black)
	} else {
		l0.Mode = string(render.Layer0Visualizer)
		l0.Visualizer = strings.TrimSpace(cfg.Visualizer)
		l0.VisualizerTheme = strings.TrimSpace(cfg.VisualizerTheme)
		l0.VisualizerPrimary = strings.TrimSpace(cfg.VisualizerPrimary)
		l0.VisualizerSecondary = strings.TrimSpace(cfg.VisualizerSecondary)
		l0.VisualizerBG = strings.TrimSpace(cfg.VisualizerBG)
		l0.VisualizerResolution = strings.TrimSpace(cfg.VisualizerResolution)
		l0.VisualizerPosition = strings.TrimSpace(cfg.VisualizerPosition)
		l0.VisualizerSize = strings.TrimSpace(cfg.VisualizerSize)
		glow := cfg.VisualizerGlow
		l0.VisualizerGlow = &glow
		if cfg.VisualizerBrightness > 0 {
			brightness := cfg.VisualizerBrightness
			l0.VisualizerBrightness = &brightness
		}
		if cfg.FadeToBlack > 0 {
			l0.FadeToBlack = cfg.FadeToBlack
		}
	}
	if pos := strings.TrimSpace(cfg.ArtCardPosition); pos != "" && pos != render.DefaultArtCardPosition {
		l0.ArtCardPosition = pos
	}
	if size := strings.TrimSpace(cfg.ArtCardSize); size != "" && size != render.DefaultArtCardSize {
		l0.ArtCardSize = size
	}

	out := TrackMediaManifest{
		Layer0:     l0,
		Auto:       strings.EqualFold(strings.TrimSpace(cfg.TrackMedia), string(TrackMediaAuto)),
		Layout:     strings.TrimSpace(cfg.TrackMediaLayout),
		Transition: strings.TrimSpace(cfg.TrackTransition),
	}
	if len(cfg.TrackOverrides) > 0 {
		out.Tracks = make([]ManifestTrackEntry, 0, len(cfg.TrackOverrides))
		for _, ov := range cfg.TrackOverrides {
			fileRef := strings.TrimSpace(ov.TrackFile)
			if fileRef == "" && ov.TrackIndex >= 0 && ov.TrackIndex < len(tracks) {
				fileRef = strings.TrimSpace(tracks[ov.TrackIndex].FileName)
				if fileRef == "" {
					fileRef = filepath.Base(tracks[ov.TrackIndex].Path)
				}
			}
			out.Tracks = append(out.Tracks, ManifestTrackEntryFromOverride(fileRef, ov))
		}
	}
	return out
}

// ParseTrackMediaManifest reads, normalizes, and validates a per-Track media JSON manifest file.
func ParseTrackMediaManifest(path string) (TrackMediaManifest, error) {
	trimmedPath := strings.TrimSpace(path)
	if trimmedPath == "" {
		return TrackMediaManifest{}, errors.New("track media manifest path is empty")
	}
	if strings.ContainsRune(trimmedPath, '\x00') {
		return TrackMediaManifest{}, errors.New("track media manifest path must not contain null bytes")
	}
	// #nosec G703 -- manifest path comes from explicit CLI/config input and is checked as a regular file before read.
	info, err := os.Stat(trimmedPath)
	if err != nil {
		return TrackMediaManifest{}, fmt.Errorf("cannot access track media manifest %q: %w", trimmedPath, err)
	}
	if info.IsDir() {
		return TrackMediaManifest{}, fmt.Errorf("track media manifest path %q is a directory, expected a .json file", trimmedPath)
	}
	// #nosec G304 -- user-specified track media manifest file.
	data, err := os.ReadFile(trimmedPath)
	if err != nil {
		return TrackMediaManifest{}, fmt.Errorf("read track media manifest %q: %w", trimmedPath, err)
	}

	var manifest TrackMediaManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return TrackMediaManifest{}, fmt.Errorf("parse track media manifest %q: %w", trimmedPath, err)
	}

	baseDir := filepath.Dir(trimmedPath)
	if strings.TrimSpace(manifest.Layout) != "" {
		layout, err := ValidateTrackMediaLayout(manifest.Layout)
		if err != nil {
			return TrackMediaManifest{}, fmt.Errorf("manifest layout: %w", err)
		}
		manifest.Layout = string(layout)
	}
	if strings.TrimSpace(manifest.Transition) != "" {
		tr, err := render.ValidateTrackTransition(render.TrackTransition(manifest.Transition))
		if err != nil {
			return TrackMediaManifest{}, fmt.Errorf("manifest transition: %w", err)
		}
		manifest.Transition = string(tr)
	}

	if manifest.Layer0 != nil {
		l0 := *manifest.Layer0
		l0.Mode = strings.ToLower(strings.TrimSpace(l0.Mode))
		l0.BGPath = strings.TrimSpace(l0.BGPath)
		l0.Visualizer = strings.TrimSpace(l0.Visualizer)
		if strings.ContainsRune(l0.BGPath, '\x00') {
			return TrackMediaManifest{}, errors.New("manifest layer0 bgPath must not contain null bytes")
		}
		if l0.BGPath != "" {
			l0.BGPath = resolveManifestPathRef(baseDir, l0.BGPath)
			if _, _, err := render.ClassifyBackground(l0.BGPath); err != nil {
				return TrackMediaManifest{}, fmt.Errorf("manifest layer0 bgPath: %w", err)
			}
		}
		if l0.BGPath != "" && l0.Visualizer != "" {
			return TrackMediaManifest{}, errors.New("manifest layer0 cannot specify both bgPath and visualizer")
		}
		switch l0.Mode {
		case "":
		case string(render.Layer0Black):
			if l0.BGPath != "" || (l0.Visualizer != "" && !strings.EqualFold(l0.Visualizer, "black")) {
				return TrackMediaManifest{}, errors.New("manifest layer0 mode \"black\" cannot be used with bgPath or visualizer")
			}
		case string(render.Layer0Media):
			if l0.Visualizer != "" {
				return TrackMediaManifest{}, errors.New("manifest layer0 mode \"media\" cannot be used with visualizer")
			}
			if l0.BGPath == "" {
				return TrackMediaManifest{}, errors.New("manifest layer0 mode \"media\" requires bgPath")
			}
		case string(render.Layer0Visualizer):
			if l0.BGPath != "" {
				return TrackMediaManifest{}, errors.New("manifest layer0 mode \"visualizer\" cannot be used with bgPath")
			}
		default:
			return TrackMediaManifest{}, fmt.Errorf("unknown manifest layer0 mode %q (supported: black, media, visualizer)", manifest.Layer0.Mode)
		}
		if l0.FadeToBlack < 0 {
			return TrackMediaManifest{}, fmt.Errorf("manifest layer0 fadeToBlack must be >= 0 (got %s)", l0.FadeToBlack)
		}
		if l0.Mode == "" && l0.BGPath != "" {
			// Media Layer 0 does not need visualizer validation beyond FadeToBlack.
		} else if l0.Mode != string(render.Layer0Media) {
			brightness := render.DefaultVisualizerBrightness
			if l0.VisualizerBrightness != nil {
				brightness = *l0.VisualizerBrightness
				if brightness < render.MinVisualizerBrightness || brightness > render.MaxVisualizerBrightness {
					return TrackMediaManifest{}, fmt.Errorf("manifest layer0 visualizerBrightness must be between %d and %d (got %d)",
						render.MinVisualizerBrightness, render.MaxVisualizerBrightness, brightness)
				}
			}
			glow := true
			if l0.VisualizerGlow != nil {
				glow = *l0.VisualizerGlow
			}
			preset := l0.Visualizer
			if l0.Mode == string(render.Layer0Black) && preset == "" {
				preset = "black"
			}
			if _, err := render.ValidateVisualizerConfig(render.VisualizerConfig{
				Preset:         preset,
				Theme:          l0.VisualizerTheme,
				PrimaryColor:   l0.VisualizerPrimary,
				SecondaryColor: l0.VisualizerSecondary,
				BGColor:        l0.VisualizerBG,
				Resolution:     l0.VisualizerResolution,
				Position:       l0.VisualizerPosition,
				Size:           l0.VisualizerSize,
				Glow:           glow,
				Brightness:     brightness,
				FadeToBlack:    l0.FadeToBlack,
			}); err != nil {
				return TrackMediaManifest{}, fmt.Errorf("manifest layer0: %w", err)
			}
		}
		canvasW, canvasH := 1920, 1080
		if resSpec, ok := render.LookupResolution(l0.VisualizerResolution); ok {
			canvasW, canvasH = resSpec.Width, resSpec.Height
		}
		if _, _, _, normPos, err := render.ParseArtCardPosition(l0.ArtCardPosition, canvasW, canvasH); err != nil {
			return TrackMediaManifest{}, fmt.Errorf("manifest layer0: %w", err)
		} else if _, _, _, _, err := render.ParseArtCardSize(l0.ArtCardSize, normPos, canvasW, canvasH); err != nil {
			return TrackMediaManifest{}, fmt.Errorf("manifest layer0: %w", err)
		}
		manifest.Layer0 = &l0
	}

	manifestCanvasW, manifestCanvasH := 1920, 1080
	defaultArtPos := render.DefaultArtCardPosition
	manifestRes := ""
	if manifest.Layer0 != nil {
		manifestRes = manifest.Layer0.VisualizerResolution
		if resSpec, ok := render.LookupResolution(manifest.Layer0.VisualizerResolution); ok {
			manifestCanvasW, manifestCanvasH = resSpec.Width, resSpec.Height
		}
		if strings.TrimSpace(manifest.Layer0.ArtCardPosition) != "" {
			defaultArtPos = manifest.Layer0.ArtCardPosition
		}
	}

	seenFiles := make(map[string]struct{}, len(manifest.Tracks))
	for i, entry := range manifest.Tracks {
		fileRef := strings.TrimSpace(entry.File)
		if fileRef == "" {
			return TrackMediaManifest{}, fmt.Errorf("manifest tracks[%d].file must not be empty", i)
		}
		if strings.ContainsRune(fileRef, '\x00') || strings.ContainsRune(entry.Media, '\x00') {
			return TrackMediaManifest{}, fmt.Errorf("manifest tracks[%d] must not contain null bytes", i)
		}
		normKey := strings.ToLower(filepath.Clean(fileRef))
		if _, dup := seenFiles[normKey]; dup {
			return TrackMediaManifest{}, fmt.Errorf("duplicate track %q in track media manifest", entry.File)
		}
		seenFiles[normKey] = struct{}{}

		entry.File = fileRef
		if strings.TrimSpace(entry.Media) != "" {
			entry.Media = resolveManifestPathRef(baseDir, entry.Media)
		}
		ov, err := entry.ToOverride(i, manifestRes)
		if err != nil {
			return TrackMediaManifest{}, fmt.Errorf("manifest tracks[%d] (%s): %w", i, fileRef, err)
		}
		ov, err = ValidateTrackMediaOverride(ov, manifestCanvasW, manifestCanvasH, defaultArtPos)
		if err != nil {
			return TrackMediaManifest{}, fmt.Errorf("manifest tracks[%d] (%s): %w", i, fileRef, err)
		}
		manifest.Tracks[i] = ManifestTrackEntryFromOverride(fileRef, ov)
	}

	return manifest, nil
}

func applyManifestLayer0(cfg Config, l0 *ManifestLayer0) Config {
	if l0 == nil {
		return cfg
	}
	if l0.FadeToBlack > 0 && cfg.FadeToBlack == 0 {
		cfg.FadeToBlack = l0.FadeToBlack
	}
	if strings.TrimSpace(l0.ArtCardPosition) != "" && (strings.TrimSpace(cfg.ArtCardPosition) == "" || cfg.ArtCardPosition == render.DefaultArtCardPosition) {
		cfg.ArtCardPosition = l0.ArtCardPosition
	}
	if strings.TrimSpace(l0.ArtCardSize) != "" && (strings.TrimSpace(cfg.ArtCardSize) == "" || cfg.ArtCardSize == render.DefaultArtCardSize) {
		cfg.ArtCardSize = l0.ArtCardSize
	}
	if strings.TrimSpace(cfg.BG) != "" || strings.TrimSpace(cfg.Visualizer) != "" {
		return cfg
	}
	mode := strings.ToLower(strings.TrimSpace(l0.Mode))
	switch mode {
	case string(render.Layer0Black):
		cfg.Visualizer = "black"
	case string(render.Layer0Media):
		cfg.BG = l0.BGPath
	default:
		if strings.TrimSpace(l0.BGPath) != "" && strings.TrimSpace(l0.Visualizer) == "" {
			cfg.BG = l0.BGPath
			return cfg
		}
		if strings.TrimSpace(l0.Visualizer) != "" {
			cfg.Visualizer = l0.Visualizer
		}
		if strings.TrimSpace(l0.VisualizerTheme) != "" && (strings.TrimSpace(cfg.VisualizerTheme) == "" || cfg.VisualizerTheme == render.DefaultVisualizerTheme) {
			cfg.VisualizerTheme = l0.VisualizerTheme
		}
		if strings.TrimSpace(l0.VisualizerPrimary) != "" && strings.TrimSpace(cfg.VisualizerPrimary) == "" {
			cfg.VisualizerPrimary = l0.VisualizerPrimary
		}
		if strings.TrimSpace(l0.VisualizerSecondary) != "" && strings.TrimSpace(cfg.VisualizerSecondary) == "" {
			cfg.VisualizerSecondary = l0.VisualizerSecondary
		}
		if strings.TrimSpace(l0.VisualizerBG) != "" && strings.TrimSpace(cfg.VisualizerBG) == "" {
			cfg.VisualizerBG = l0.VisualizerBG
		}
		if strings.TrimSpace(l0.VisualizerResolution) != "" && (strings.TrimSpace(cfg.VisualizerResolution) == "" || cfg.VisualizerResolution == render.DefaultVisualizerResolution) {
			cfg.VisualizerResolution = l0.VisualizerResolution
		}
		if strings.TrimSpace(l0.VisualizerPosition) != "" && (strings.TrimSpace(cfg.VisualizerPosition) == "" || cfg.VisualizerPosition == render.DefaultVisualizerPosition) {
			cfg.VisualizerPosition = l0.VisualizerPosition
		}
		if strings.TrimSpace(l0.VisualizerSize) != "" && (strings.TrimSpace(cfg.VisualizerSize) == "" || cfg.VisualizerSize == render.DefaultVisualizerSize) {
			cfg.VisualizerSize = l0.VisualizerSize
		}
		if l0.VisualizerGlow != nil {
			cfg.VisualizerGlow = *l0.VisualizerGlow
		}
		if l0.VisualizerBrightness != nil {
			cfg.VisualizerBrightness = *l0.VisualizerBrightness
		}
	}
	return cfg
}

func buildLayer0SpecFromConfig(cfg Config) (render.Layer0Spec, error) {
	bg := strings.TrimSpace(cfg.BG)
	viz := strings.TrimSpace(cfg.Visualizer)
	if bg != "" && viz != "" {
		return render.Layer0Spec{}, errors.New("--bg and --visualizer cannot be used together (omit --bg for Path D Auto Visualizer, or omit --visualizer to use a Background Visual file)")
	}
	if bg != "" {
		kind, _, err := render.ClassifyBackground(bg)
		if err != nil {
			return render.Layer0Spec{}, err
		}
		return render.ValidateLayer0Spec(render.Layer0Spec{
			Mode:   render.Layer0Media,
			BGPath: bg,
			BGKind: kind,
			Visualizer: render.VisualizerConfig{
				FadeToBlack: cfg.FadeToBlack,
			},
			BeatReactive:   cfg.BeatReactive,
			MotionSubtlety: cfg.MotionSubtlety,
		})
	}
	if strings.EqualFold(viz, "black") {
		return render.ValidateLayer0Spec(render.Layer0Spec{
			Mode:           render.Layer0Black,
			Visualizer:     cfg.VisualizerConfig(),
			BeatReactive:   cfg.BeatReactive,
			MotionSubtlety: cfg.MotionSubtlety,
		})
	}
	vizCfg, err := render.ValidateVisualizerConfig(cfg.VisualizerConfig())
	if err != nil {
		return render.Layer0Spec{}, err
	}
	return render.ValidateLayer0Spec(render.Layer0Spec{
		Mode:           render.Layer0Visualizer,
		Visualizer:     vizCfg,
		BeatReactive:   cfg.BeatReactive,
		MotionSubtlety: cfg.MotionSubtlety,
	})
}
