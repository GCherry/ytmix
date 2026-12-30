package render

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultVisualizerPreset is the default Path D Auto Visualizer preset when --bg and --visualizer are omitted.
	DefaultVisualizerPreset = "bars"
	// DefaultVisualizerTheme is the default Path D Color Theme.
	DefaultVisualizerTheme = "studio-mint"
	// DefaultVisualizerResolution is the default Path D output resolution preset.
	DefaultVisualizerResolution = "1080p"
	// DefaultVisualizerPosition is the default Path D Auto Visualizer placement anchor.
	DefaultVisualizerPosition = "center"
	// DefaultVisualizerSize is the default Path D Auto Visualizer size preset.
	DefaultVisualizerSize = "full"
	// MinCustomVisualizerWidth is the minimum permitted custom --visualizer-size width in pixels.
	MinCustomVisualizerWidth = 160
	// MinCustomVisualizerHeight is the minimum permitted custom --visualizer-size height in pixels.
	MinCustomVisualizerHeight = 90
	// Resolution1080p targets 1920x1080 Full HD output.
	Resolution1080p = "1080p"
	// Resolution1440p targets 2560x1440 QHD output.
	Resolution1440p = "1440p"
	// Resolution4K targets 3840x2160 4K UHD output.
	Resolution4K = "4k"
	// DefaultVisualizerBrightness is the default 100% full luminance multiplier.
	DefaultVisualizerBrightness = 100
	// MinVisualizerBrightness is the minimum permitted global brightness percentage.
	MinVisualizerBrightness = 10
	// MaxVisualizerBrightness is the maximum permitted global brightness percentage.
	MaxVisualizerBrightness = 100
)

// ResolutionSpec describes one supported Path D Auto Visualizer output resolution.
type ResolutionSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Description string `json:"description"`
}

// VisualizerPositionSpec describes one supported Path D Auto Visualizer placement anchor.
type VisualizerPositionSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// VisualizerSizeSpec describes one built-in Path D Auto Visualizer size preset.
type VisualizerSizeSpec struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	WidthPct    float64 `json:"widthPct"`
	HeightPct   float64 `json:"heightPct"`
	Description string  `json:"description"`
}

// VisualizerRect represents the resolved even-aligned bounding box of a Path D Auto Visualizer
// within a full canvas of width × height.
type VisualizerRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// VisualizerSpec describes one built-in Path D Auto Visualizer preset.
type VisualizerSpec struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Filter         string   `json:"filter"`
	Required       []string `json:"-"`
	LegacyRequired []string `json:"-"`
	Category       string   `json:"category"`
	Description    string   `json:"description"`
	IsDark         bool     `json:"isDark"`
}

// ThemeSpec describes a color palette for Path D Auto Visualizer presets.
type ThemeSpec struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	BG            string `json:"bg"`
	Primary       string `json:"primary"`
	Secondary     string `json:"secondary"`
	Glow          string `json:"glow"`
	primaryHex    string
	secondaryHex  string
	spectrumColor string
	r             int
	g             int
	b             int
}

// VisualizerConfig configures Path D Auto Visualizer generation, placement/size, and Darkness & Sleep controls.
type VisualizerConfig struct {
	Preset         string
	Theme          string
	PrimaryColor   string
	SecondaryColor string
	BGColor        string
	Resolution     string
	Position       string
	Size           string
	Glow           bool
	Brightness     int
	FadeToBlack    time.Duration
	FontsDir       string
}

// DefaultVisualizerConfig returns the default Path D Auto Visualizer configuration (bars, studio-mint, 1080p, center, full, glow on, 100% brightness).
func DefaultVisualizerConfig() VisualizerConfig {
	return VisualizerConfig{
		Preset:     DefaultVisualizerPreset,
		Theme:      DefaultVisualizerTheme,
		Resolution: DefaultVisualizerResolution,
		Position:   DefaultVisualizerPosition,
		Size:       DefaultVisualizerSize,
		Glow:       true,
		Brightness: DefaultVisualizerBrightness,
	}
}

var visualizerCatalog = []VisualizerSpec{
	{
		ID:             "black",
		Name:           "Pure Blackout Screen",
		Filter:         "color=c=black",
		Required:       []string{"color"},
		LegacyRequired: []string{"color"},
		Category:       "dark",
		Description:    "True #000000 pitch-black screen (2 fps)",
		IsDark:         true,
	},
	{
		ID:             "ember",
		Name:           "Dim Ember Pulse",
		Filter:         "pure-go",
		LegacyRequired: []string{"showwaves", "gblur", "scale"},
		Category:       "dark",
		Description:    "Soft warm fireplace ember breath",
		IsDark:         true,
	},
	{
		ID:             "night-line",
		Name:           "Midnight Whisper Line",
		Filter:         "pure-go",
		LegacyRequired: []string{"showwaves", "pad"},
		Category:       "dark",
		Description:    "Ultra-dim thin hairline on OLED black",
		IsDark:         true,
	},
	{
		ID:             "night-fog",
		Name:           "Sub-Bass Night Fog",
		Filter:         "pure-go",
		LegacyRequired: []string{"showfreqs", "gblur", "scale"},
		Category:       "dark",
		Description:    "Blurred low ambient horizon glow",
		IsDark:         true,
	},
	{
		ID:             "lunar-halo",
		Name:           "Dim Lunar Halo",
		Filter:         "pure-go",
		LegacyRequired: []string{"avectorscope", "gblur", "pad"},
		Category:       "dark",
		Description:    "Faint slow-breathing halo in pitch black",
		IsDark:         true,
	},
	{
		ID:             "bars",
		Name:           "Spectrum Bars",
		Filter:         "pure-go",
		LegacyRequired: []string{"showfreqs"},
		Category:       "spectrum",
		Description:    "Classic vertical EQ bars (log freq)",
	},
	{
		ID:             "waves",
		Name:           "Smooth Waveform",
		Filter:         "pure-go",
		LegacyRequired: []string{"showwaves"},
		Category:       "wave",
		Description:    "Centered horizontal sound wave",
	},
	{
		ID:             "cqt",
		Name:           "Musical Piano Spectrum",
		Filter:         "pure-go",
		LegacyRequired: []string{"showcqt"},
		Category:       "spectrum",
		Description:    "Pitch-spaced bars + harmonic ribbon",
	},
	{
		ID:             "radial",
		Name:           "Radial / Stereo Burst",
		Filter:         "pure-go",
		LegacyRequired: []string{"avectorscope", "pad"},
		Category:       "wave",
		Description:    "Circular polar stereo bloom",
	},
	{
		ID:             "spectrogram",
		Name:           "Scrolling Spectrogram",
		Filter:         "pure-go",
		LegacyRequired: []string{"showspectrum"},
		Category:       "spectrum",
		Description:    "Flowing frequency heatmap waterfall",
	},
	{
		ID:             "3dscope",
		Name:           "3D Depth Ribbon",
		Filter:         "pure-go",
		LegacyRequired: []string{"a3dscope"},
		Category:       "wave",
		Description:    "Receding 3D waveform corridor",
	},
	{
		ID:             "histogram",
		Name:           "Audio Histogram",
		Filter:         "pure-go",
		LegacyRequired: []string{"ahistogram"},
		Category:       "meters",
		Description:    "Stereo amplitude density + waterfall",
	},
	{
		ID:             "phase",
		Name:           "Stereo Phase Meter",
		Filter:         "pure-go",
		LegacyRequired: []string{"aphasemeter", "anullsink"},
		Category:       "meters",
		Description:    "L/R correlation trace + median line",
	},
	{
		ID:             "vu",
		Name:           "Studio VU Meters",
		Filter:         "pure-go",
		LegacyRequired: []string{"showvolume", "pad"},
		Category:       "meters",
		Description:    "Dual-channel L/R console peak bars",
	},
}

var themeCatalog = []ThemeSpec{
	{
		ID:            "studio-mint",
		Name:          "Studio Mint & Gold",
		BG:            "#0B0C0D",
		Primary:       "#3EE6B5",
		Secondary:     "#E8BE5A",
		Glow:          "rgba(62, 230, 181, 0.45)",
		primaryHex:    "0x3EE6B5",
		secondaryHex:  "0xE8BE5A",
		spectrumColor: "cool",
		r:             62,
		g:             230,
		b:             181,
	},
	{
		ID:            "midnight-cyan",
		Name:          "Midnight Cyan",
		BG:            "#070B14",
		Primary:       "#38BDF8",
		Secondary:     "#818CF8",
		Glow:          "rgba(56, 189, 248, 0.45)",
		primaryHex:    "0x38BDF8",
		secondaryHex:  "0x818CF8",
		spectrumColor: "viridis",
		r:             56,
		g:             189,
		b:             248,
	},
	{
		ID:            "sunset-amber",
		Name:          "Sunset Amber",
		BG:            "#120A09",
		Primary:       "#FB923C",
		Secondary:     "#F43F5E",
		Glow:          "rgba(251, 146, 60, 0.45)",
		primaryHex:    "0xFB923C",
		secondaryHex:  "0xF43F5E",
		spectrumColor: "fiery",
		r:             251,
		g:             146,
		b:             60,
	},
	{
		ID:            "neon-violet",
		Name:          "Neon Violet",
		BG:            "#0D0814",
		Primary:       "#C084FC",
		Secondary:     "#2DD4BF",
		Glow:          "rgba(192, 132, 252, 0.45)",
		primaryHex:    "0xC084FC",
		secondaryHex:  "0x2DD4BF",
		spectrumColor: "magma",
		r:             192,
		g:             132,
		b:             252,
	},
	{
		ID:            "monochrome",
		Name:          "Monochrome Paper",
		BG:            "#0A0A0A",
		Primary:       "#F3F2EC",
		Secondary:     "#949A95",
		Glow:          "rgba(243, 242, 236, 0.35)",
		primaryHex:    "0xF3F2EC",
		secondaryHex:  "0x949A95",
		spectrumColor: "intensity",
		r:             243,
		g:             242,
		b:             236,
	},
	{
		ID:            "oled-ember",
		Name:          "OLED Ember (Zero Blue)",
		BG:            "#000000",
		Primary:       "#9A3412",
		Secondary:     "#5C1E09",
		Glow:          "rgba(154, 52, 18, 0.35)",
		primaryHex:    "0x9A3412",
		secondaryHex:  "0x5C1E09",
		spectrumColor: "fire",
		r:             154,
		g:             52,
		b:             18,
	},
	{
		ID:            "night-indigo",
		Name:          "Deep Night Indigo",
		BG:            "#000000",
		Primary:       "#3B4F73",
		Secondary:     "#1E293B",
		Glow:          "rgba(59, 79, 115, 0.35)",
		primaryHex:    "0x3B4F73",
		secondaryHex:  "0x1E293B",
		spectrumColor: "cividis",
		r:             59,
		g:             79,
		b:             115,
	},
	{
		ID:            "gold-white",
		Name:          "Gold & White",
		BG:            "#0C0B09",
		Primary:       "#F8FAFC",
		Secondary:     "#EAB308",
		Glow:          "rgba(248, 250, 252, 0.42)",
		primaryHex:    "0xF8FAFC",
		secondaryHex:  "0xEAB308",
		spectrumColor: "intensity",
		r:             248,
		g:             250,
		b:             252,
	},
	{
		ID:            "summer-vibe",
		Name:          "Summer Vibe",
		BG:            "#081116",
		Primary:       "#FACC15",
		Secondary:     "#FF6B6B",
		Glow:          "rgba(250, 204, 21, 0.45)",
		primaryHex:    "0xFACC15",
		secondaryHex:  "0xFF6B6B",
		spectrumColor: "fiery",
		r:             250,
		g:             204,
		b:             21,
	},
	{
		ID:            "fall-vibe",
		Name:          "Fall Vibe",
		BG:            "#130B07",
		Primary:       "#D97706",
		Secondary:     "#B45309",
		Glow:          "rgba(217, 119, 6, 0.45)",
		primaryHex:    "0xD97706",
		secondaryHex:  "0xB45309",
		spectrumColor: "fire",
		r:             217,
		g:             119,
		b:             6,
	},
	{
		ID:            "winter-vibe",
		Name:          "Winter Vibe",
		BG:            "#070D14",
		Primary:       "#BAE6FD",
		Secondary:     "#94A3B8",
		Glow:          "rgba(186, 230, 253, 0.42)",
		primaryHex:    "0xBAE6FD",
		secondaryHex:  "0x94A3B8",
		spectrumColor: "cool",
		r:             186,
		g:             230,
		b:             253,
	},
	{
		ID:            "spring-vibe",
		Name:          "Spring Vibe",
		BG:            "#08120D",
		Primary:       "#4ADE80",
		Secondary:     "#F9A8D4",
		Glow:          "rgba(74, 222, 128, 0.45)",
		primaryHex:    "0x4ADE80",
		secondaryHex:  "0xF9A8D4",
		spectrumColor: "viridis",
		r:             74,
		g:             222,
		b:             128,
	},
}

var resolutionCatalog = []ResolutionSpec{
	{
		ID:          Resolution1080p,
		Name:        "1080p Full HD",
		Width:       1920,
		Height:      1080,
		Description: "1920x1080 · Fast export (~300 MB RAM, default)",
	},
	{
		ID:          Resolution1440p,
		Name:        "1440p QHD",
		Width:       2560,
		Height:      1440,
		Description: "2560x1440 · Sharper fullscreen & YouTube VP9 (~490 MB RAM)",
	},
	{
		ID:          Resolution4K,
		Name:        "4K UHD",
		Width:       3840,
		Height:      2160,
		Description: "3840x2160 · Max sharpness (~4x slower CPU filter load, large file)",
	},
}

var visualizerPositionCatalog = []VisualizerPositionSpec{
	{
		ID:          "center",
		Name:        "Center",
		Description: "Centered horizontally and vertically (default)",
	},
	{
		ID:          "bottom",
		Name:        "Bottom Center",
		Description: "Centered along bottom edge (relocates Title Overlays to top-left)",
	},
	{
		ID:          "top",
		Name:        "Top Center",
		Description: "Centered along top edge",
	},
	{
		ID:          "bottom-left",
		Name:        "Bottom Left",
		Description: "Anchored to bottom-left corner (relocates Title Overlays to top-left)",
	},
	{
		ID:          "bottom-right",
		Name:        "Bottom Right",
		Description: "Anchored to bottom-right corner (relocates Title Overlays to top-left)",
	},
}

var visualizerSizeCatalog = []VisualizerSizeSpec{
	{
		ID:          "full",
		Name:        "Full Frame (100%)",
		WidthPct:    1.00,
		HeightPct:   1.00,
		Description: "100% × 100% full canvas (default)",
	},
	{
		ID:          "large",
		Name:        "Large (75%)",
		WidthPct:    0.75,
		HeightPct:   0.75,
		Description: "75% × 75% framed centerpiece",
	},
	{
		ID:          "medium",
		Name:        "Medium (55%)",
		WidthPct:    0.55,
		HeightPct:   0.55,
		Description: "55% × 55% balanced focal visualizer",
	},
	{
		ID:          "small",
		Name:        "Small (35%)",
		WidthPct:    0.35,
		HeightPct:   0.35,
		Description: "35% × 35% compact corner or edge accent",
	},
	{
		ID:          "compact-bar",
		Name:        "Compact Bar (60% × 22%)",
		WidthPct:    0.60,
		HeightPct:   0.22,
		Description: "60% × 22% low-profile horizontal ribbon",
	},
}

// ListVisualizerPositions returns a fresh copy of all supported Path D Auto Visualizer positions.
func ListVisualizerPositions() []VisualizerPositionSpec {
	out := make([]VisualizerPositionSpec, len(visualizerPositionCatalog))
	copy(out, visualizerPositionCatalog)
	return out
}

// LookupVisualizerPosition looks up a Path D Auto Visualizer position preset by ID (case-insensitive).
func LookupVisualizerPosition(id string) (VisualizerPositionSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range visualizerPositionCatalog {
		if spec.ID == key {
			return spec, true
		}
	}
	return VisualizerPositionSpec{}, false
}

// ListVisualizerSizes returns a fresh copy of all built-in Path D Auto Visualizer size presets.
func ListVisualizerSizes() []VisualizerSizeSpec {
	out := make([]VisualizerSizeSpec, len(visualizerSizeCatalog))
	copy(out, visualizerSizeCatalog)
	return out
}

// LookupVisualizerSize looks up a built-in Path D Auto Visualizer size preset by ID (case-insensitive).
func LookupVisualizerSize(id string) (VisualizerSizeSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range visualizerSizeCatalog {
		if spec.ID == key {
			return spec, true
		}
	}
	return VisualizerSizeSpec{}, false
}

func validPositionIDs() string {
	ids := make([]string, len(visualizerPositionCatalog))
	for i, spec := range visualizerPositionCatalog {
		ids[i] = spec.ID
	}
	return strings.Join(ids, ", ")
}

func validSizeIDs() string {
	ids := make([]string, len(visualizerSizeCatalog))
	for i, spec := range visualizerSizeCatalog {
		ids[i] = spec.ID
	}
	return strings.Join(ids, ", ")
}

// ParseVisualizerSize parses a named size preset (full, large, medium, small, compact-bar)
// or a custom WxH pixel/percentage size (e.g. "1200x260" or "50%x30%") against a target canvas of maxW × maxH.
// Returned dimensions are even-aligned for yuv420p compatibility.
func ParseVisualizerSize(size string, maxW, maxH int) (w, h int, isCustom bool, normalized string, err error) {
	if maxW < MinCustomVisualizerWidth || maxH < MinCustomVisualizerHeight {
		maxW, maxH = 1920, 1080
	}
	key := strings.ToLower(strings.TrimSpace(size))
	if key == "" {
		key = DefaultVisualizerSize
	}
	if spec, ok := LookupVisualizerSize(key); ok {
		if spec.ID == DefaultVisualizerSize {
			return evenDim(maxW), evenDim(maxH), false, spec.ID, nil
		}
		bw := evenDim(int(math.Round(float64(maxW) * spec.WidthPct)))
		bh := evenDim(int(math.Round(float64(maxH) * spec.HeightPct)))
		bw = min(bw, evenDim(maxW))
		bh = min(bh, evenDim(maxH))
		return bw, bh, false, spec.ID, nil
	}

	// Accept custom WxH or W%xH% (ASCII 'x' or Unicode '×').
	clean := strings.ReplaceAll(key, "×", "x")
	parts := strings.Split(clean, "x")
	if len(parts) != 2 {
		return 0, 0, false, "", fmt.Errorf(
			"unknown --visualizer-size %q (supported presets: %s; or custom WxH / W%%xH%% in %dx%d..%dx%d)",
			size, validSizeIDs(), MinCustomVisualizerWidth, MinCustomVisualizerHeight, maxW, maxH,
		)
	}
	rawW, isPctW, normW, errW := parsePixelOrPercentToken(parts[0], maxW, false)
	rawH, isPctH, normH, errH := parsePixelOrPercentToken(parts[1], maxH, false)
	if errW != nil || errH != nil {
		return 0, 0, false, "", fmt.Errorf(
			"invalid custom --visualizer-size %q (expected WxH integers or W%%xH%% percentages in %dx%d..%dx%d)",
			size, MinCustomVisualizerWidth, MinCustomVisualizerHeight, maxW, maxH,
		)
	}
	if rawW < MinCustomVisualizerWidth || rawH < MinCustomVisualizerHeight || rawW > maxW || rawH > maxH {
		return 0, 0, false, "", fmt.Errorf(
			"--visualizer-size %q out of bounds (must be between %dx%d and %dx%d)",
			size, MinCustomVisualizerWidth, MinCustomVisualizerHeight, maxW, maxH,
		)
	}
	ew := evenDim(rawW)
	eh := evenDim(rawH)
	if ew < MinCustomVisualizerWidth {
		ew = MinCustomVisualizerWidth
	}
	if eh < MinCustomVisualizerHeight {
		eh = MinCustomVisualizerHeight
	}
	if ew > evenDim(maxW) {
		ew = evenDim(maxW)
	}
	if eh > evenDim(maxH) {
		eh = evenDim(maxH)
	}
	if !isPctW {
		normW = strconv.Itoa(ew)
	}
	if !isPctH {
		normH = strconv.Itoa(eh)
	}
	return ew, eh, true, normW + "x" + normH, nil
}

// VisualizerUsesTopTitleOverlay reports whether burned-in .ass Title Overlays should relocate
// from bottom-left (Alignment=1) to top-left (Alignment=7) to stay clear of a bottom-anchored
// non-full Auto Visualizer.
func VisualizerUsesTopTitleOverlay(position, size string) bool {
	sz := strings.ToLower(strings.TrimSpace(size))
	if sz == "" || sz == DefaultVisualizerSize {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(position)) {
	case "bottom", "bottom-left", "bottom-right":
		return true
	default:
		return false
	}
}

// ResolveVisualizerRect computes the even-aligned bounding box for a Path D Auto Visualizer
// within a canvasW × canvasH frame. Full-frame configurations return {0, 0, canvasW, canvasH}.
func ResolveVisualizerRect(canvasW, canvasH int, position, size string) VisualizerRect {
	w := evenDim(canvasW)
	h := evenDim(canvasH)
	sz := strings.ToLower(strings.TrimSpace(size))
	if sz == "" || sz == DefaultVisualizerSize {
		return VisualizerRect{X: 0, Y: 0, Width: w, Height: h}
	}
	boxW, boxH, _, _, err := ParseVisualizerSize(sz, w, h)
	if err != nil {
		return VisualizerRect{X: 0, Y: 0, Width: w, Height: h}
	}
	if boxW >= w && boxH >= h {
		return VisualizerRect{X: 0, Y: 0, Width: w, Height: h}
	}

	marginX := evenDim(int(math.Round(float64(w) * 0.05)))
	marginY := evenDim(int(math.Round(float64(h) * 0.05)))

	x := (w - boxW) / 2
	y := (h - boxH) / 2
	switch strings.ToLower(strings.TrimSpace(position)) {
	case "top":
		y = marginY
	case "bottom":
		y = h - boxH - marginY
	case "bottom-left":
		x = marginX
		y = h - boxH - marginY
	case "bottom-right":
		x = w - boxW - marginX
		y = h - boxH - marginY
	}

	if x < 0 {
		x = 0
	}
	if x > w-boxW {
		x = w - boxW
	}
	if y < 0 {
		y = 0
	}
	if y > h-boxH {
		y = h - boxH
	}
	// Align offsets to even pixels (preserving 0).
	x = (x / 2) * 2
	y = (y / 2) * 2
	return VisualizerRect{X: x, Y: y, Width: boxW, Height: boxH}
}

// ListResolutions returns a fresh copy of all supported Path D output resolutions.
func ListResolutions() []ResolutionSpec {
	out := make([]ResolutionSpec, len(resolutionCatalog))
	copy(out, resolutionCatalog)
	return out
}

// LookupResolution looks up a Path D output resolution preset by ID (case-insensitive).
func LookupResolution(id string) (ResolutionSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range resolutionCatalog {
		if spec.ID == key {
			return spec, true
		}
	}
	return ResolutionSpec{}, false
}

// ListVisualizers returns a fresh copy of all 14 built-in Path D Auto Visualizer presets.
func ListVisualizers() []VisualizerSpec {
	out := make([]VisualizerSpec, len(visualizerCatalog))
	for i, spec := range visualizerCatalog {
		spec.Required = append([]string(nil), spec.Required...)
		out[i] = spec
	}
	return out
}

// LookupVisualizer looks up a visualizer preset by ID (case-insensitive).
func LookupVisualizer(id string) (VisualizerSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range visualizerCatalog {
		if spec.ID == key {
			spec.Required = append([]string(nil), spec.Required...)
			return spec, true
		}
	}
	return VisualizerSpec{}, false
}

// ListThemes returns a fresh copy of all 12 built-in Path D Color Themes.
func ListThemes() []ThemeSpec {
	out := make([]ThemeSpec, len(themeCatalog))
	copy(out, themeCatalog)
	return out
}

// LookupTheme looks up a Path D Color Theme by ID (case-insensitive).
func LookupTheme(id string) (ThemeSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, th := range themeCatalog {
		if th.ID == key {
			return th, true
		}
	}
	return ThemeSpec{}, false
}

// normalizeHexColor validates an optional 6-digit RGB hex color ("#RRGGBB" or "RRGGBB")
// and returns canonical uppercase "#RRGGBB" plus parsed 8-bit RGB channels.
// An empty or whitespace-only input returns ("", 0, 0, 0, nil).
func normalizeHexColor(raw string) (string, int, int, int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, 0, 0, nil
	}
	hexPart := strings.TrimPrefix(trimmed, "#")
	if len(hexPart) != 6 {
		return "", 0, 0, 0, fmt.Errorf("must be a 6-digit hex color like #3EE6B5 (got %q)", raw)
	}
	rv, err := strconv.ParseUint(hexPart[0:2], 16, 8)
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("must be a 6-digit hex color like #3EE6B5 (got %q)", raw)
	}
	gv, err := strconv.ParseUint(hexPart[2:4], 16, 8)
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("must be a 6-digit hex color like #3EE6B5 (got %q)", raw)
	}
	bv, err := strconv.ParseUint(hexPart[4:6], 16, 8)
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("must be a 6-digit hex color like #3EE6B5 (got %q)", raw)
	}
	canonical := fmt.Sprintf("#%02X%02X%02X", rv, gv, bv)
	return canonical, int(rv), int(gv), int(bv), nil
}

// ResolveTheme resolves the effective ThemeSpec for a VisualizerConfig by starting from
// the base Theme preset (or DefaultVisualizerTheme) and applying any valid custom hex
// color overrides (PrimaryColor, SecondaryColor, BGColor).
func ResolveTheme(cfg VisualizerConfig) ThemeSpec {
	theme, ok := LookupTheme(cfg.Theme)
	if !ok {
		theme, _ = LookupTheme(DefaultVisualizerTheme)
	}
	customized := false
	if pri, r, g, b, err := normalizeHexColor(cfg.PrimaryColor); err == nil && pri != "" {
		theme.Primary = pri
		theme.primaryHex = "0x" + pri[1:]
		theme.r = r
		theme.g = g
		theme.b = b
		theme.Glow = fmt.Sprintf("rgba(%d, %d, %d, 0.45)", r, g, b)
		customized = true
	}
	if sec, _, _, _, err := normalizeHexColor(cfg.SecondaryColor); err == nil && sec != "" {
		theme.Secondary = sec
		theme.secondaryHex = "0x" + sec[1:]
		customized = true
	}
	if bg, _, _, _, err := normalizeHexColor(cfg.BGColor); err == nil && bg != "" {
		theme.BG = bg
		customized = true
	}
	if customized {
		theme.ID = "custom"
		theme.Name = "Custom"
		theme.spectrumColor = "intensity"
	}
	return theme
}

func validVisualizerIDs() string {
	ids := make([]string, len(visualizerCatalog))
	for i, spec := range visualizerCatalog {
		ids[i] = spec.ID
	}
	return strings.Join(ids, ", ")
}

func validThemeIDs() string {
	ids := make([]string, len(themeCatalog))
	for i, th := range themeCatalog {
		ids[i] = th.ID
	}
	return strings.Join(ids, ", ")
}

func validResolutionIDs() string {
	ids := make([]string, len(resolutionCatalog))
	for i, res := range resolutionCatalog {
		ids[i] = res.ID
	}
	return strings.Join(ids, ", ")
}

// ValidateVisualizerConfig normalizes defaults and validates a VisualizerConfig.
func ValidateVisualizerConfig(cfg VisualizerConfig) (VisualizerConfig, error) {
	preset := strings.ToLower(strings.TrimSpace(cfg.Preset))
	if preset == "" {
		preset = DefaultVisualizerPreset
	}
	if _, ok := LookupVisualizer(preset); !ok {
		return VisualizerConfig{}, fmt.Errorf("unknown --visualizer %q (supported: %s)", cfg.Preset, validVisualizerIDs())
	}

	theme := strings.ToLower(strings.TrimSpace(cfg.Theme))
	if theme == "" {
		theme = DefaultVisualizerTheme
	}
	if _, ok := LookupTheme(theme); !ok {
		return VisualizerConfig{}, fmt.Errorf("unknown --visualizer-theme %q (supported: %s)", cfg.Theme, validThemeIDs())
	}

	primaryColor, _, _, _, err := normalizeHexColor(cfg.PrimaryColor)
	if err != nil {
		return VisualizerConfig{}, fmt.Errorf("invalid --visualizer-primary: %w", err)
	}
	secondaryColor, _, _, _, err := normalizeHexColor(cfg.SecondaryColor)
	if err != nil {
		return VisualizerConfig{}, fmt.Errorf("invalid --visualizer-secondary: %w", err)
	}
	bgColor, _, _, _, err := normalizeHexColor(cfg.BGColor)
	if err != nil {
		return VisualizerConfig{}, fmt.Errorf("invalid --visualizer-bg: %w", err)
	}

	resolution := strings.ToLower(strings.TrimSpace(cfg.Resolution))
	if resolution == "" {
		resolution = DefaultVisualizerResolution
	}
	resSpec, ok := LookupResolution(resolution)
	if !ok {
		return VisualizerConfig{}, fmt.Errorf("unknown --visualizer-resolution %q (supported: %s)", cfg.Resolution, validResolutionIDs())
	}

	position := strings.ToLower(strings.TrimSpace(cfg.Position))
	if position == "" {
		position = DefaultVisualizerPosition
	}
	if _, ok := LookupVisualizerPosition(position); !ok {
		return VisualizerConfig{}, fmt.Errorf("unknown --visualizer-position %q (supported: %s)", cfg.Position, validPositionIDs())
	}

	_, _, _, normSize, err := ParseVisualizerSize(cfg.Size, resSpec.Width, resSpec.Height)
	if err != nil {
		return VisualizerConfig{}, err
	}

	brightness := cfg.Brightness
	if brightness == 0 {
		brightness = DefaultVisualizerBrightness
	}
	if brightness < MinVisualizerBrightness || brightness > MaxVisualizerBrightness {
		return VisualizerConfig{}, fmt.Errorf("--visualizer-brightness must be between %d and %d (got %d)", MinVisualizerBrightness, MaxVisualizerBrightness, cfg.Brightness)
	}

	if cfg.FadeToBlack < 0 {
		return VisualizerConfig{}, fmt.Errorf("--fade-to-black must be >= 0 (got %s)", cfg.FadeToBlack)
	}

	return VisualizerConfig{
		Preset:         preset,
		Theme:          theme,
		PrimaryColor:   primaryColor,
		SecondaryColor: secondaryColor,
		BGColor:        bgColor,
		Resolution:     resolution,
		Position:       position,
		Size:           normSize,
		Glow:           cfg.Glow,
		Brightness:     brightness,
		FadeToBlack:    cfg.FadeToBlack,
		FontsDir:       strings.TrimSpace(cfg.FontsDir),
	}, nil
}

// ParseFiltersOutput parses `ffmpeg -hide_banner -filters` output into a set of available filter names.
func ParseFiltersOutput(out []byte) map[string]bool {
	filters := make(map[string]bool)
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "Filters:") || strings.HasPrefix(line, "T") && strings.Contains(line, "=") || strings.HasPrefix(line, "--") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 || !strings.Contains(fields[2], "->") {
			continue
		}
		if !isFilterFlagsField(fields[0]) {
			continue
		}
		filters[fields[1]] = true
	}
	return filters
}

func isFilterFlagsField(s string) bool {
	if len(s) < 2 || len(s) > 4 {
		return false
	}
	for _, r := range s {
		switch r {
		case '.', 'T', 'S', 'C':
		default:
			return false
		}
	}
	return true
}

// DetectFilters executes `ffmpeg -hide_banner -filters` once and returns available filter names.
func DetectFilters(ctx context.Context, ex MediaExecutor) (map[string]bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ex == nil {
		return nil, errors.New("filter detection executor is nil")
	}
	out, err := ex.Run(ctx, "ffmpeg", "-hide_banner", "-filters")
	if err != nil {
		return nil, fmt.Errorf("detect ffmpeg filters: %w", err)
	}
	return ParseFiltersOutput(out), nil
}

// PresetAvailable reports whether presetID is available for the default Pure-Go Path D pipeline
// (requiring "color" for "black", and any non-nil FFmpeg filter probe map for the 13 Pure-Go presets).
func PresetAvailable(presetID string, available map[string]bool) (bool, string) {
	spec, ok := LookupVisualizer(presetID)
	if !ok {
		return false, ""
	}
	for _, req := range spec.Required {
		if !available[req] {
			return false, req
		}
	}
	if available == nil {
		return false, ""
	}
	return true, ""
}

// LegacyPresetAvailable reports whether all legacy FFmpeg filtergraph filters required by presetID exist in available.
func LegacyPresetAvailable(presetID string, available map[string]bool) (bool, string) {
	spec, ok := LookupVisualizer(presetID)
	if !ok {
		return false, ""
	}
	for _, req := range spec.LegacyRequired {
		if !available[req] {
			return false, req
		}
	}
	if available == nil {
		return false, ""
	}
	return true, ""
}

func formatFFmpegSeconds(sec float64) string {
	rounded := math.Round(sec*100) / 100
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

// BuildPathDFadeFilter constructs the sleep fade-to-black video filter string, or "" when disabled or out of range.
func BuildPathDFadeFilter(fadeToBlack time.Duration, totalDuration float64) string {
	if fadeToBlack <= 0 {
		return ""
	}
	st := fadeToBlack.Seconds()
	if totalDuration > 0 && st >= totalDuration {
		return ""
	}
	d := 15.0
	if totalDuration > 0 {
		if rem := totalDuration - st; rem < d {
			d = rem
		}
	}
	if d < 1.0 {
		d = 1.0
	}
	return fmt.Sprintf("fade=t=out:st=%s:d=%s:color=black", formatFFmpegSeconds(st), formatFFmpegSeconds(d))
}

func evenDim(v int) int {
	if v < 2 {
		return 2
	}
	return (v / 2) * 2
}

func scaleSigma(base int, height int) int {
	s := int(math.Round(float64(base) * float64(height) / 1080.0))
	if s < 1 {
		return 1
	}
	return s
}

func resolveResolutionOrDefault(id string) ResolutionSpec {
	if spec, ok := LookupResolution(id); ok {
		return spec
	}
	spec, _ := LookupResolution(DefaultVisualizerResolution)
	return spec
}

var bt709ColorArgs = []string{
	"-colorspace", "bt709",
	"-color_primaries", "bt709",
	"-color_trc", "bt709",
	"-color_range", "tv",
}

// BuildPathDBlackArgs constructs the FFmpeg arguments for Path D's pure #000000 blackout screen preset.
func BuildPathDBlackArgs(mergedAudioPath, assPath, outPath string, overlayTitles bool, totalDuration float64, cfg VisualizerConfig) []string {
	res := resolveResolutionOrDefault(cfg.Resolution)
	fps := "2"
	if overlayTitles {
		fps = "10"
	}
	var vfParts []string
	if overlayTitles {
		vfParts = append(vfParts, BuildSubtitlesFilter(assPath, cfg.FontsDir))
		if fade := BuildPathDFadeFilter(cfg.FadeToBlack, totalDuration); fade != "" {
			vfParts = append(vfParts, fade)
		}
	}
	vfParts = append(vfParts, "format=yuv420p")

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi",
		"-i", fmt.Sprintf("color=c=black:s=%dx%d:r=%s", res.Width, res.Height, fps),
		"-i", mergedAudioPath,
		"-vf", strings.Join(vfParts, ","),
		"-map", "0:v:0",
		"-map", "1:a:0",
		"-c:v", "libx264", "-tune", "stillimage", "-preset", "veryfast", "-crf", "18",
	}
	args = append(args, bt709ColorArgs...)
	args = append(args, "-movflags", "+faststart", "-c:a", "copy", "-shortest")
	if totalDuration > 0 {
		args = append(args, "-t", formatFFmpegSeconds(totalDuration))
	}
	args = append(args, outPath)
	return args
}

func buildPrimaryPresetChain(spec VisualizerSpec, theme ThemeSpec, res ResolutionSpec, rect VisualizerRect, glow bool) (chain string, hasBuiltInBlur bool) {
	w, h := res.Width, res.Height
	isSubRect := rect.X != 0 || rect.Y != 0 || rect.Width != w || rect.Height != h
	bw, bh := w, h
	if isSubRect && rect.Width > 0 && rect.Height > 0 {
		bw, bh = rect.Width, rect.Height
	}
	subPad := ""
	if isSubRect {
		subPad = fmt.Sprintf(",pad=%d:%d:%d:%d:black", w, h, rect.X, rect.Y)
	}

	switch spec.ID {
	case "ember":
		if isSubRect {
			blurPart := ""
			if glow {
				blurPart = fmt.Sprintf(",gblur=sigma=%d", scaleSigma(18, bh))
			}
			return fmt.Sprintf("[0:a]showwaves=s=%dx%d:r=30:mode=cline:colors=0x9A3412|0x5C1E09:scale=cbrt:draw=full,setsar=1,format=gbrp%s%s[vbase]", bw, bh, subPad, blurPart), true
		}
		baseW, baseH := w, h
		if baseW > 1920 || baseH > 1080 {
			baseW, baseH = 1920, 1080
		}
		blurPart := ""
		if glow {
			blurPart = fmt.Sprintf(",gblur=sigma=%d", scaleSigma(18, baseH))
		}
		scalePart := ""
		if baseW != w || baseH != h {
			scalePart = fmt.Sprintf(",scale=%d:%d:flags=bicubic,setsar=1", w, h)
		}
		return fmt.Sprintf("[0:a]showwaves=s=%dx%d:r=30:mode=cline:colors=0x9A3412|0x5C1E09:scale=cbrt:draw=full,setsar=1,format=gbrp%s%s[vbase]", baseW, baseH, blurPart, scalePart), true
	case "night-line":
		lineColor := "0x476082"
		if theme.ID == "oled-ember" {
			lineColor = "0x9A3412"
		}
		lineH := evenDim(bh * 35 / 100)
		if isSubRect {
			padY := rect.Y + ((bh - lineH) / 2)
			padY = (padY / 2) * 2
			return fmt.Sprintf("[0:a]showwaves=s=%dx%d:r=30:mode=line:colors=%s:scale=cbrt:draw=full,pad=%d:%d:%d:%d:black,setsar=1,format=gbrp[vbase]", bw, lineH, lineColor, w, h, rect.X, padY), false
		}
		return fmt.Sprintf("[0:a]showwaves=s=%dx%d:r=30:mode=line:colors=%s:scale=cbrt:draw=full,pad=%d:%d:0:(oh-ih)/2:black,setsar=1,format=gbrp[vbase]", w, lineH, lineColor, w, h), false
	case "night-fog":
		if isSubRect {
			blurPart := ""
			if glow {
				blurPart = fmt.Sprintf(",gblur=sigma=%d", scaleSigma(28, bh))
			}
			return fmt.Sprintf("[0:a]showfreqs=s=%dx%d:r=30:mode=bar:fscale=log:ascale=cbrt:win_size=8192:averaging=2:colors=0x7C2D12|0x312E81,setsar=1,format=gbrp%s%s[vbase]", bw, bh, subPad, blurPart), true
		}
		baseW, baseH := w, h
		if baseW > 1920 || baseH > 1080 {
			baseW, baseH = 1920, 1080
		}
		blurPart := ""
		if glow {
			blurPart = fmt.Sprintf(",gblur=sigma=%d", scaleSigma(28, baseH))
		}
		scalePart := ""
		if baseW != w || baseH != h {
			scalePart = fmt.Sprintf(",scale=%d:%d:flags=bicubic,setsar=1", w, h)
		}
		return fmt.Sprintf("[0:a]showfreqs=s=%dx%d:r=30:mode=bar:fscale=log:ascale=cbrt:win_size=8192:averaging=2:colors=0x7C2D12|0x312E81,setsar=1,format=gbrp%s%s[vbase]", baseW, baseH, blurPart, scalePart), true
	case "lunar-halo":
		rc, gc, bc := 120, 90, 55
		if theme.ID == "night-indigo" {
			rc, gc, bc = 65, 85, 125
		}
		if isSubRect {
			targetSize := evenDim(min(bw, bh) * 72 / 100)
			px := ((rect.X + (bw-targetSize)/2) / 2) * 2
			py := ((rect.Y + (bh-targetSize)/2) / 2) * 2
			blurPart := ""
			if glow {
				blurPart = fmt.Sprintf(",gblur=sigma=%d", scaleSigma(10, targetSize*1080/778))
			}
			return fmt.Sprintf("[0:a]avectorscope=s=%dx%d:r=30:mode=polar:draw=line:scale=cbrt:rc=%d:gc=%d:bc=%d:rf=10:gf=10:bf=10,format=gbrp,pad=%d:%d:%d:%d:black%s,setsar=1[vbase]", targetSize, targetSize, rc, gc, bc, w, h, px, py, blurPart), true
		}
		targetSize := evenDim(h * 72 / 100)
		baseSize := targetSize
		if h > 1440 {
			baseSize = evenDim(1440 * 72 / 100)
		}
		blurPart := ""
		if glow {
			blurPart = fmt.Sprintf(",gblur=sigma=%d", scaleSigma(10, baseSize*1080/778))
		}
		scalePart := ""
		if baseSize != targetSize {
			scalePart = fmt.Sprintf(",scale=%d:%d:flags=bicubic", targetSize, targetSize)
		}
		return fmt.Sprintf("[0:a]avectorscope=s=%dx%d:r=30:mode=polar:draw=line:scale=cbrt:rc=%d:gc=%d:bc=%d:rf=10:gf=10:bf=10,format=gbrp%s%s,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black,setsar=1[vbase]", baseSize, baseSize, rc, gc, bc, blurPart, scalePart, w, h), true
	case "bars":
		return fmt.Sprintf("[0:a]showfreqs=s=%dx%d:r=30:mode=bar:fscale=log:ascale=log:win_size=8192:averaging=2:colors=%s|%s%s,setsar=1,format=gbrp[vbase]", bw, bh, theme.primaryHex, theme.secondaryHex, subPad), false
	case "waves":
		return fmt.Sprintf("[0:a]showwaves=s=%dx%d:r=30:mode=cline:scale=cbrt:draw=full:colors=%s|%s%s,setsar=1,format=gbrp[vbase]", bw, bh, theme.primaryHex, theme.secondaryHex, subPad), false
	case "cqt":
		return fmt.Sprintf("[0:a]showcqt=s=%dx%d:r=30:axis=0:text=0:bar_g=2:sono_g=4:bar_v=9:sono_v=17:csp=bt709%s,setsar=1,format=gbrp[vbase]", bw, bh, subPad), false
	case "radial":
		if isSubRect {
			sq := evenDim(min(bw, bh))
			px := ((rect.X + (bw-sq)/2) / 2) * 2
			py := ((rect.Y + (bh-sq)/2) / 2) * 2
			return fmt.Sprintf("[0:a]avectorscope=s=%dx%d:r=30:mode=polar:draw=line:scale=cbrt:rc=%d:gc=%d:bc=%d:rf=10:gf=10:bf=10,pad=%d:%d:%d:%d:black,setsar=1,format=gbrp[vbase]", sq, sq, theme.r, theme.g, theme.b, w, h, px, py), false
		}
		return fmt.Sprintf("[0:a]avectorscope=s=%dx%d:r=30:mode=polar:draw=line:scale=cbrt:rc=%d:gc=%d:bc=%d:rf=10:gf=10:bf=10,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black,setsar=1,format=gbrp[vbase]", h, h, theme.r, theme.g, theme.b, w, h), false
	case "spectrogram":
		return fmt.Sprintf("[0:a]showspectrum=s=%dx%d:mode=combined:color=%s:scale=log:slide=scroll:fps=30%s,setsar=1,format=gbrp[vbase]", bw, bh, theme.spectrumColor, subPad), false
	case "3dscope":
		return fmt.Sprintf("[0:a]a3dscope=s=%dx%d:r=30%s,setsar=1,format=gbrp[vbase]", bw, bh, subPad), false
	case "histogram":
		return fmt.Sprintf("[0:a]ahistogram=s=%dx%d:r=30:dmode=separate:scale=log%s,setsar=1,format=gbrp[vbase]", bw, bh, subPad), false
	case "phase":
		return fmt.Sprintf("[0:a]aphasemeter=s=%dx%d:r=30:video=1:mpc=%s[aout][vraw];[aout]anullsink;[vraw]%ssetsar=1,format=gbrp[vbase]", bw, bh, theme.secondaryHex, strings.TrimPrefix(subPad, ",")+func() string {
			if subPad != "" {
				return ","
			}
			return ""
		}()), false
	case "vu":
		vuW := max(evenDim(bw*85/100), 80)
		vuH := max(evenDim(bh*16/100), 2)
		if isSubRect {
			border := min(5, max(bh/240, 2))
			return fmt.Sprintf("[0:a]showvolume=w=%d:h=%d:r=30:t=0:v=0:b=%d:dm=1.5:dmc=%s,pad=%d:%d:%d+(%d-iw)/2:%d+(%d-ih)/2:black,setsar=1,format=gbrp[vbase]", vuW, vuH, border, theme.secondaryHex, w, h, rect.X, bw, rect.Y, bh), false
		}
		border := min(5, max(h/240, 4))
		return fmt.Sprintf("[0:a]showvolume=w=%d:h=%d:r=30:t=0:v=0:b=%d:dm=1.5:dmc=%s,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black,setsar=1,format=gbrp[vbase]", vuW, vuH, border, theme.secondaryHex, w, h), false
	default:
		return "", false
	}
}

// buildVisualizerChain builds the shared FFmpeg audio-reactive visualizer filtergraph prefix
// (primary preset chain, optional glow, CFR fps enforcement, and optional brightness dimming)
// and returns the semicolon-joined chain along with its output pad label.
func buildVisualizerChain(cfg VisualizerConfig, width, height, fps int) (string, string) {
	spec, _ := LookupVisualizer(cfg.Preset)
	theme := ResolveTheme(cfg)
	res := ResolutionSpec{Width: width, Height: height}
	rect := ResolveVisualizerRect(width, height, cfg.Position, cfg.Size)

	primary, hasBuiltInBlur := buildPrimaryPresetChain(spec, theme, res, rect, cfg.Glow)
	parts := []string{primary}
	curLabel := "[vbase]"

	if cfg.Glow && !hasBuiltInBlur {
		glowSigma := scaleSigma(12, height)
		parts = append(parts, fmt.Sprintf("%ssplit[vmain][vglow];[vglow]gblur=sigma=%d[vblur];[vmain][vblur]blend=all_mode=screen:all_opacity=0.45[vpost]", curLabel, glowSigma))
		curLabel = "[vpost]"
	}

	// Always emit fps=%d even when fps == 30: filters like showfreqs ignore r=30
	// as CFR and produce VFR streams that drift in duration after concat -c:v copy.
	post := []string{fmt.Sprintf("fps=%d", fps)}
	if cfg.Brightness < MaxVisualizerBrightness {
		factor := float64(cfg.Brightness) / 100.0
		post = append(post, fmt.Sprintf("colorchannelmixer=rr=%.2f:gg=%.2f:bb=%.2f", factor, factor, factor))
	}
	parts = append(parts, fmt.Sprintf("%s%s[vl0]", curLabel, strings.Join(post, ",")))
	return strings.Join(parts, ";"), "[vl0]"
}

// BuildPathDFilterComplex builds the FFmpeg -filter_complex graph for an audio-reactive Path D preset.
func BuildPathDFilterComplex(assPath string, overlayTitles bool, totalDuration float64, cfg VisualizerConfig) (string, error) {
	normCfg, err := ValidateVisualizerConfig(cfg)
	if err != nil {
		return "", err
	}
	if normCfg.Preset == "black" {
		return "", errors.New("preset \"black\" uses BuildPathDBlackArgs instead of -filter_complex")
	}
	res := resolveResolutionOrDefault(normCfg.Resolution)
	vizChain, curLabel := buildVisualizerChain(normCfg, res.Width, res.Height, 30)

	var postFilters []string
	if overlayTitles {
		postFilters = append(postFilters, BuildSubtitlesFilter(assPath, normCfg.FontsDir))
	}
	if fade := BuildPathDFadeFilter(normCfg.FadeToBlack, totalDuration); fade != "" {
		postFilters = append(postFilters, fade)
	}
	postFilters = append(postFilters, "format=yuv420p")

	return fmt.Sprintf("%s;%s%s[vout]", vizChain, curLabel, strings.Join(postFilters, ",")), nil
}

// BuildPathDArgs constructs the complete FFmpeg CLI arguments for Rendering Path D.
func BuildPathDArgs(mergedAudioPath, assPath, outPath string, overlayTitles bool, totalDuration float64, cfg VisualizerConfig, encoderArgs []string) ([]string, error) {
	normCfg, err := ValidateVisualizerConfig(cfg)
	if err != nil {
		return nil, err
	}
	if normCfg.Preset == "black" {
		return BuildPathDBlackArgs(mergedAudioPath, assPath, outPath, overlayTitles, totalDuration, normCfg), nil
	}
	fc, err := BuildPathDFilterComplex(assPath, overlayTitles, totalDuration, normCfg)
	if err != nil {
		return nil, err
	}
	if len(encoderArgs) == 0 {
		encoderArgs = []string{"-c:v", "libx264", "-preset", "fast", "-crf", "18", "-profile:v", "high"}
	}

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", mergedAudioPath,
		"-filter_complex", fc,
		"-map", "[vout]",
		"-map", "0:a:0",
	}
	args = append(args, encoderArgs...)
	args = append(args, bt709ColorArgs...)
	args = append(args, "-movflags", "+faststart", "-c:a", "copy", "-shortest", outPath)
	return args, nil
}

// PreviewOptions configures single-frame PNG preview generation for Path D Auto Visualizer presets.
type PreviewOptions struct {
	AudioInput           string
	IsLavfi              bool
	ASSPath              string
	FontsDir             string
	OutPNGPath           string
	OverlayTitles        bool
	OffsetSec            float64
	TotalDuration        float64
	Config               VisualizerConfig
	LegacyFFmpegFallback bool
}

// BuildPathDPreviewArgs constructs the FFmpeg CLI arguments to render a single PNG preview frame
// for a Path D Auto Visualizer preset from either a real audio file or a lavfi synthetic audio source.
func BuildPathDPreviewArgs(opts PreviewOptions) ([]string, error) {
	if math.IsNaN(opts.OffsetSec) || math.IsInf(opts.OffsetSec, 0) || opts.OffsetSec < 0 {
		return nil, fmt.Errorf("preview offsetSec must be finite and >= 0 (got %v)", opts.OffsetSec)
	}
	if math.IsNaN(opts.TotalDuration) || math.IsInf(opts.TotalDuration, 0) || opts.TotalDuration < 0 {
		return nil, fmt.Errorf("preview totalDuration must be finite and >= 0 (got %v)", opts.TotalDuration)
	}
	if strings.TrimSpace(opts.OutPNGPath) == "" {
		return nil, errors.New("output PNG path is required")
	}
	if opts.OverlayTitles && strings.TrimSpace(opts.ASSPath) == "" {
		return nil, errors.New("titles.ass path is required when --overlay-titles is enabled")
	}
	normCfg, err := ValidateVisualizerConfig(opts.Config)
	if err != nil {
		return nil, err
	}
	if fd := strings.TrimSpace(opts.FontsDir); fd != "" {
		normCfg.FontsDir = fd
	}

	if normCfg.Preset == "black" {
		res := resolveResolutionOrDefault(normCfg.Resolution)
		var vfParts []string
		if opts.OverlayTitles {
			vfParts = append(vfParts, BuildSubtitlesFilter(opts.ASSPath, normCfg.FontsDir))
		}
		if fade := BuildPathDFadeFilter(normCfg.FadeToBlack, opts.TotalDuration); fade != "" {
			vfParts = append(vfParts, fade)
		}
		vfParts = append(vfParts, "format=yuv420p")

		args := []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi",
			"-i", fmt.Sprintf("color=c=black:s=%dx%d:r=10", res.Width, res.Height),
			"-vf", strings.Join(vfParts, ","),
		}
		if opts.OffsetSec > 0 {
			args = append(args, "-ss", formatFFmpegSeconds(opts.OffsetSec))
		}
		args = append(args, "-frames:v", "1", opts.OutPNGPath)
		return args, nil
	}

	if strings.TrimSpace(opts.AudioInput) == "" {
		return nil, errors.New("audio input is required")
	}

	if opts.IsLavfi {
		fc, err := BuildPathDFilterComplex(opts.ASSPath, opts.OverlayTitles, opts.TotalDuration, normCfg)
		if err != nil {
			return nil, err
		}
		args := []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi",
			"-i", opts.AudioInput,
			"-filter_complex", fc,
			"-map", "[vout]",
		}
		if opts.OffsetSec > 0 {
			args = append(args, "-ss", formatFFmpegSeconds(opts.OffsetSec))
		}
		args = append(args, "-frames:v", "1", opts.OutPNGPath)
		return args, nil
	}

	// For real audio files, cap pre-input seek to keep a 2s filtergraph window so audio-reactive
	// trails, {\fad(500,500)} Title Overlays, and FadeToBlack evaluate accurately at OffsetSec.
	preSeek := math.Max(0, opts.OffsetSec-2.0)
	outSeek := opts.OffsetSec - preSeek
	adjTotal := opts.TotalDuration
	if preSeek > 0 {
		fadeOriginallyEnabled := normCfg.FadeToBlack > 0 && (opts.TotalDuration == 0 || normCfg.FadeToBlack.Seconds() < opts.TotalDuration)
		if adjTotal > 0 {
			adjTotal -= preSeek
		}
		preDur := time.Duration(math.Round(preSeek * float64(time.Second)))
		if fadeOriginallyEnabled {
			if normCfg.FadeToBlack > preDur {
				normCfg.FadeToBlack -= preDur
			} else {
				normCfg.FadeToBlack = 10 * time.Millisecond
				if adjTotal < outSeek+1.0 {
					adjTotal = outSeek + 1.0
				}
			}
		} else if normCfg.FadeToBlack > preDur {
			normCfg.FadeToBlack -= preDur
		}
	}

	fc, err := BuildPathDFilterComplex(opts.ASSPath, opts.OverlayTitles, adjTotal, normCfg)
	if err != nil {
		return nil, err
	}

	args := []string{"-y", "-hide_banner", "-loglevel", "error"}
	if preSeek > 0 {
		args = append(args, "-ss", formatFFmpegSeconds(preSeek))
	}
	args = append(args, "-i", opts.AudioInput, "-filter_complex", fc, "-map", "[vout]")
	if outSeek > 0 {
		args = append(args, "-ss", formatFFmpegSeconds(outSeek))
	}
	args = append(args, "-frames:v", "1", opts.OutPNGPath)
	return args, nil
}
