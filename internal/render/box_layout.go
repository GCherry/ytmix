package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type boxParseErrKind int

const (
	boxErrNone boxParseErrKind = iota
	boxErrNotPair
	boxErrInvalidToken
	boxErrOutOfBounds
)

// evenPos aligns a canvas offset downward to an even pixel boundary while preserving 0.
func evenPos(v int) int {
	return (v / 2) * 2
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

// parseCustomBoxSize parses a custom WxH or W%xH% dimension pair (accepting ASCII 'x' or Unicode '×'),
// validates pixel bounds [minW, maxW] × [minH, maxH], and returns even-aligned dimensions along with
// a normalized token string (pixel tokens become even integers; percentage tokens stay percentages).
func parseCustomBoxSize(raw string, maxW, maxH, minW, minH int) (w, h int, normalized string, errKind boxParseErrKind) {
	clean := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "×", "x")
	parts := strings.Split(clean, "x")
	if len(parts) != 2 {
		return 0, 0, "", boxErrNotPair
	}
	rawW, isPctW, normW, errW := parsePixelOrPercentToken(parts[0], maxW, false)
	rawH, isPctH, normH, errH := parsePixelOrPercentToken(parts[1], maxH, false)
	if errW != nil || errH != nil {
		return 0, 0, "", boxErrInvalidToken
	}
	if rawW < minW || rawH < minH || rawW > maxW || rawH > maxH {
		return 0, 0, "", boxErrOutOfBounds
	}
	ew := min(max(evenDim(rawW), minW), evenDim(maxW))
	eh := min(max(evenDim(rawH), minH), evenDim(maxH))
	if !isPctW {
		normW = strconv.Itoa(ew)
	}
	if !isPctH {
		normH = strconv.Itoa(eh)
	}
	return ew, eh, normW + "x" + normH, boxErrNone
}

// parseCustomBoxCoords parses a custom X,Y or X%,Y% coordinate pair, validates bounds
// [0, maxW] × [0, maxH], and returns even-aligned offsets along with a normalized token string.
func parseCustomBoxCoords(raw string, maxW, maxH int) (x, y int, normalized string, errKind boxParseErrKind) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(raw)), ",")
	if len(parts) != 2 {
		return 0, 0, "", boxErrNotPair
	}
	rawX, isPctX, normX, errX := parsePixelOrPercentToken(parts[0], maxW, true)
	rawY, isPctY, normY, errY := parsePixelOrPercentToken(parts[1], maxH, true)
	if errX != nil || errY != nil {
		return 0, 0, "", boxErrInvalidToken
	}
	if rawX < 0 || rawY < 0 || rawX > maxW || rawY > maxH {
		return 0, 0, "", boxErrOutOfBounds
	}
	ex := evenPos(rawX)
	ey := evenPos(rawY)
	if !isPctX {
		normX = strconv.Itoa(ex)
	}
	if !isPctY {
		normY = strconv.Itoa(ey)
	}
	return ex, ey, normX + "," + normY, boxErrNone
}

// placeBoxOnCanvas anchors an outerW × outerH box within an even-aligned canvasW × canvasH frame
// using a 5% safe margin for edge/corner presets, clamps to canvas bounds, and even-aligns (x, y)
// for yuv420p compliance.
func placeBoxOnCanvas(canvasW, canvasH, outerW, outerH int, anchor string, customX, customY int, isCustomPos bool) (x, y int) {
	w := evenDim(canvasW)
	h := evenDim(canvasH)
	marginX := evenDim(int(math.Round(float64(w) * 0.05)))
	marginY := evenDim(int(math.Round(float64(h) * 0.05)))

	x = (w - outerW) / 2
	y = (h - outerH) / 2
	if isCustomPos {
		x = customX
		y = customY
	} else {
		switch strings.ToLower(strings.TrimSpace(anchor)) {
		case "top":
			y = marginY
		case "bottom":
			y = h - outerH - marginY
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

	maxX := max(0, w-outerW)
	maxY := max(0, h-outerH)
	if x < 0 {
		x = 0
	} else if x > maxX {
		x = maxX
	}
	if y < 0 {
		y = 0
	} else if y > maxY {
		y = maxY
	}
	return evenPos(x), evenPos(y)
}
