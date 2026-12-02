package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	// DefaultArtCardPosition is the default centered Art Card layout preset.
	DefaultArtCardPosition = "center"
	// DefaultArtCardSize is the default Art Card size preset ("auto": 64% square for center/halves, 30% square for corner PiP).
	DefaultArtCardSize = "auto"
	// MinArtCardDim is the minimum custom width or height (in pixels) for an Art Card.
	MinArtCardDim = 64
	// ArtCardBorderPx is the per-side border thickness added by buildArtCardFilter (pad=iw+4:ih+4:2:2).
	ArtCardBorderPx = 2
)

// ArtCardRect describes the even-aligned inner card dimensions and top-left overlay offset
// on a target canvas. The rendered card with its 2px border occupies Width+4 × Height+4 at (X, Y).
type ArtCardRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ArtCardPositionSpec describes a named Art Card layout position preset.
type ArtCardPositionSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ArtCardSizeSpec describes a named Art Card size preset.
type ArtCardSizeSpec struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	HeightPct   float64 `json:"heightPct"`
	Description string  `json:"description"`
}

var artCardPositionCatalog = []ArtCardPositionSpec{
	{
		ID:          "center",
		Name:        "Center",
		Description: "Centered on the 16:9 canvas (default)",
	},
	{
		ID:          "left-half",
		Name:        "Left Half",
		Description: "Centered within the left half of the 16:9 canvas",
	},
	{
		ID:          "right-half",
		Name:        "Right Half",
		Description: "Centered within the right half of the 16:9 canvas",
	},
	{
		ID:          "top-left",
		Name:        "Top-Left (PiP)",
		Description: "Compact corner card anchored top-left with safe margin",
	},
	{
		ID:          "top-right",
		Name:        "Top-Right (PiP)",
		Description: "Compact corner card anchored top-right with safe margin",
	},
	{
		ID:          "bottom-left",
		Name:        "Bottom-Left (PiP)",
		Description: "Compact corner card anchored bottom-left (relocates Title Overlay to top-left)",
	},
	{
		ID:          "bottom-right",
		Name:        "Bottom-Right (PiP)",
		Description: "Compact corner card anchored bottom-right with safe margin",
	},
}

var artCardSizeCatalog = []ArtCardSizeSpec{
	{
		ID:          "auto",
		Name:        "Auto (Preset Default)",
		HeightPct:   0.64,
		Description: "64% height square for center/halves; 30% height square for corner PiP",
	},
	{
		ID:          "large",
		Name:        "Large (64%)",
		HeightPct:   0.64,
		Description: "64% canvas height square card",
	},
	{
		ID:          "medium",
		Name:        "Medium (48%)",
		HeightPct:   0.48,
		Description: "48% canvas height square card",
	},
	{
		ID:          "small",
		Name:        "Small (30%)",
		HeightPct:   0.30,
		Description: "30% canvas height compact PiP square card",
	},
}

// ListArtCardPositions returns a fresh copy of all supported Art Card position presets.
func ListArtCardPositions() []ArtCardPositionSpec {
	out := make([]ArtCardPositionSpec, len(artCardPositionCatalog))
	copy(out, artCardPositionCatalog)
	return out
}

// LookupArtCardPosition looks up an Art Card position preset by ID (case-insensitive).
func LookupArtCardPosition(id string) (ArtCardPositionSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range artCardPositionCatalog {
		if spec.ID == key {
			return spec, true
		}
	}
	return ArtCardPositionSpec{}, false
}

// ListArtCardSizes returns a fresh copy of all built-in Art Card size presets.
func ListArtCardSizes() []ArtCardSizeSpec {
	out := make([]ArtCardSizeSpec, len(artCardSizeCatalog))
	copy(out, artCardSizeCatalog)
	return out
}

// LookupArtCardSize looks up a built-in Art Card size preset by ID (case-insensitive).
func LookupArtCardSize(id string) (ArtCardSizeSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range artCardSizeCatalog {
		if spec.ID == key {
			return spec, true
		}
	}
	return ArtCardSizeSpec{}, false
}

func validArtCardPositionIDs() string {
	ids := make([]string, len(artCardPositionCatalog))
	for i, spec := range artCardPositionCatalog {
		ids[i] = spec.ID
	}
	return strings.Join(ids, ", ")
}

func validArtCardSizeIDs() string {
	ids := make([]string, len(artCardSizeCatalog))
	for i, spec := range artCardSizeCatalog {
		ids[i] = spec.ID
	}
	return strings.Join(ids, ", ")
}

func isCornerArtCardPosition(pos string) bool {
	switch strings.ToLower(strings.TrimSpace(pos)) {
	case "top-left", "top-right", "bottom-left", "bottom-right":
		return true
	default:
		return false
	}
}

// parsePixelOrPercentToken parses a single pixel integer (e.g. "600") or percentage token
// (e.g. "35%" or "33.5%") against canvasDim. When allowZero is false, percentages must be in (0, 100];
// when allowZero is true, percentages must be in [0, 100].
func parsePixelOrPercentToken(raw string, canvasDim int, allowZero bool) (px int, isPct bool, normTok string, err error) {
	tok := strings.TrimSpace(raw)
	if tok == "" {
		return 0, false, "", fmt.Errorf("empty value")
	}
	if strings.HasSuffix(tok, "%") {
		numStr := strings.TrimSpace(strings.TrimSuffix(tok, "%"))
		pct, err := strconv.ParseFloat(numStr, 64)
		if err != nil || math.IsNaN(pct) || math.IsInf(pct, 0) {
			return 0, true, "", fmt.Errorf("invalid percentage %q", raw)
		}
		if allowZero {
			if pct < 0 || pct > 100 {
				return 0, true, "", fmt.Errorf("percentage %q out of bounds (must be 0%%..100%%)", raw)
			}
		} else {
			if pct <= 0 || pct > 100 {
				return 0, true, "", fmt.Errorf("percentage %q out of bounds (must be >0%%..100%%)", raw)
			}
		}
		pxVal := int(math.Round(float64(canvasDim) * pct / 100.0))
		return pxVal, true, strconv.FormatFloat(pct, 'f', -1, 64) + "%", nil
	}
	v, err := strconv.Atoi(tok)
	if err != nil {
		return 0, false, "", fmt.Errorf("invalid pixel integer %q", raw)
	}
	return v, false, strconv.Itoa(v), nil
}

// ParseArtCardPosition parses a named Art Card layout preset (center, left-half, right-half,
// top-left, top-right, bottom-left, bottom-right) or custom X,Y coordinates in pixels ("120,80")
// or percentages ("10%,15%") against a canvas of maxW × maxH.
func ParseArtCardPosition(pos string, maxW, maxH int) (x, y int, isCustom bool, normalized string, err error) {
	if maxW < MinArtCardDim || maxH < MinArtCardDim {
		maxW, maxH = 1920, 1080
	}
	key := strings.ToLower(strings.TrimSpace(pos))
	if key == "" {
		key = DefaultArtCardPosition
	}
	if spec, ok := LookupArtCardPosition(key); ok {
		return 0, 0, false, spec.ID, nil
	}

	parts := strings.Split(key, ",")
	if len(parts) != 2 {
		return 0, 0, false, "", fmt.Errorf(
			"unknown --art-card-position %q (supported presets: %s; or custom X,Y in pixels or percentages e.g. 120,80 or 10%%,15%%)",
			pos, validArtCardPositionIDs(),
		)
	}
	rawX, isPctX, normX, errX := parsePixelOrPercentToken(parts[0], maxW, true)
	rawY, isPctY, normY, errY := parsePixelOrPercentToken(parts[1], maxH, true)
	if errX != nil || errY != nil {
		return 0, 0, false, "", fmt.Errorf(
			"invalid custom --art-card-position %q (expected X,Y integers in 0..%d,0..%d or 0%%..100%%)",
			pos, maxW, maxH,
		)
	}
	if rawX < 0 || rawY < 0 || rawX > maxW || rawY > maxH {
		return 0, 0, false, "", fmt.Errorf(
			"--art-card-position %q out of bounds (must be within 0..%d, 0..%d)",
			pos, maxW, maxH,
		)
	}
	ex := (rawX / 2) * 2
	ey := (rawY / 2) * 2
	if !isPctX {
		normX = strconv.Itoa(ex)
	}
	if !isPctY {
		normY = strconv.Itoa(ey)
	}
	return ex, ey, true, normX + "," + normY, nil
}

// ParseArtCardSize parses a named Art Card size preset (auto, large, medium, small) or custom
// WxH dimensions in pixels ("600x400") or percentages ("35%x50%") against a canvas of maxW × maxH.
// Returned dimensions are even-aligned for yuv420p compatibility.
func ParseArtCardSize(size, position string, maxW, maxH int) (w, h int, isCustom bool, normalized string, err error) {
	if maxW < MinArtCardDim || maxH < MinArtCardDim {
		maxW, maxH = 1920, 1080
	}
	key := strings.ToLower(strings.TrimSpace(size))
	if key == "" {
		key = DefaultArtCardSize
	}
	if spec, ok := LookupArtCardSize(key); ok {
		pct := spec.HeightPct
		if spec.ID == DefaultArtCardSize && isCornerArtCardPosition(position) {
			pct = 0.30
		}
		var side int
		if pct == 0.64 {
			// Exact integer formula matching legacy evenDim(height * 64 / 100) for backward compatibility.
			side = evenDim(maxH * 64 / 100)
		} else {
			side = evenDim(int(math.Round(float64(maxH) * pct)))
		}
		maxSide := min(evenDim(maxW), evenDim(maxH))
		side = min(side, maxSide)
		if side < MinArtCardDim {
			side = MinArtCardDim
		}
		return side, side, false, spec.ID, nil
	}

	// Accept custom WxH or W%xH% (ASCII 'x' or Unicode '×').
	clean := strings.ReplaceAll(key, "×", "x")
	parts := strings.Split(clean, "x")
	if len(parts) != 2 {
		return 0, 0, false, "", fmt.Errorf(
			"unknown --art-card-size %q (supported presets: %s; or custom WxH / W%%xH%% in %dx%d..%dx%d)",
			size, validArtCardSizeIDs(), MinArtCardDim, MinArtCardDim, maxW, maxH,
		)
	}
	rawW, isPctW, normW, errW := parsePixelOrPercentToken(parts[0], maxW, false)
	rawH, isPctH, normH, errH := parsePixelOrPercentToken(parts[1], maxH, false)
	if errW != nil || errH != nil {
		return 0, 0, false, "", fmt.Errorf(
			"invalid custom --art-card-size %q (expected WxH integers or W%%xH%% percentages in %dx%d..%dx%d)",
			size, MinArtCardDim, MinArtCardDim, maxW, maxH,
		)
	}
	if rawW < MinArtCardDim || rawH < MinArtCardDim || rawW > maxW || rawH > maxH {
		return 0, 0, false, "", fmt.Errorf(
			"--art-card-size %q out of bounds (must be between %dx%d and %dx%d)",
			size, MinArtCardDim, MinArtCardDim, maxW, maxH,
		)
	}
	ew := evenDim(rawW)
	eh := evenDim(rawH)
	if ew < MinArtCardDim {
		ew = MinArtCardDim
	}
	if eh < MinArtCardDim {
		eh = MinArtCardDim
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

// ArtCardUsesTopTitleOverlay reports whether burned-in .ass Title Overlays should relocate
// from bottom-left (Alignment=1) to top-left (Alignment=7) to stay clear of a bottom-left
// Art Card preset. Explicit custom X,Y coordinates stay manual and return false.
func ArtCardUsesTopTitleOverlay(position string) bool {
	return strings.EqualFold(strings.TrimSpace(position), "bottom-left")
}

// ResolveArtCardRect computes the even-aligned inner dimensions and top-left overlay offset
// for an Art Card within a canvasW × canvasH frame. Accounts for the 2px border added on each
// side by buildArtCardFilter so the bordered card stays strictly inside the canvas.
func ResolveArtCardRect(canvasW, canvasH int, position, size string) ArtCardRect {
	w := evenDim(canvasW)
	h := evenDim(canvasH)
	if w < MinArtCardDim || h < MinArtCardDim {
		w, h = 1920, 1080
	}

	posX, posY, isCustomPos, normPos, posErr := ParseArtCardPosition(position, w, h)
	if posErr != nil {
		normPos = DefaultArtCardPosition
		isCustomPos = false
	}

	boxW, boxH, _, _, sizeErr := ParseArtCardSize(size, normPos, w, h)
	if sizeErr != nil {
		boxW, boxH, _, _, _ = ParseArtCardSize(DefaultArtCardSize, normPos, w, h)
	}

	borderTotal := ArtCardBorderPx * 2
	maxInnerW := evenDim(w - borderTotal)
	maxInnerH := evenDim(h - borderTotal)
	if boxW > maxInnerW {
		boxW = maxInnerW
	}
	if boxH > maxInnerH {
		boxH = maxInnerH
	}
	if boxW < MinArtCardDim {
		boxW = MinArtCardDim
	}
	if boxH < MinArtCardDim {
		boxH = MinArtCardDim
	}

	outerW := boxW + borderTotal
	outerH := boxH + borderTotal

	marginX := evenDim(int(math.Round(float64(w) * 0.05)))
	marginY := evenDim(int(math.Round(float64(h) * 0.05)))

	x := (w - outerW) / 2
	y := (h - outerH) / 2
	if isCustomPos {
		x = posX
		y = posY
	} else {
		switch normPos {
		case "left-half":
			x = (w/2 - outerW) / 2
		case "right-half":
			x = w/2 + (w/2-outerW)/2
		case "top-left":
			x = marginX
			y = marginY
		case "top-right":
			x = w - outerW - marginX
			y = marginY
		case "bottom-left":
			x = marginX
			y = h - outerH - marginY
		case "bottom-right":
			x = w - outerW - marginX
			y = h - outerH - marginY
		}
	}

	if x < 0 {
		x = 0
	}
	if x > w-outerW {
		x = w - outerW
	}
	if y < 0 {
		y = 0
	}
	if y > h-outerH {
		y = h - outerH
	}
	x = (x / 2) * 2
	y = (y / 2) * 2

	return ArtCardRect{
		X:      x,
		Y:      y,
		Width:  boxW,
		Height: boxH,
	}
}
