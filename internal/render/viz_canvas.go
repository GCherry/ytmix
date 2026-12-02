package render

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"golang.org/x/image/vector"
)

// vizCanvas is a reusable anti-aliased RGBA drawing surface backed by image.RGBA
// and golang.org/x/image/vector for crisp sub-pixel vector rasterization.
type vizCanvas struct {
	img           *image.RGBA
	w, h          int
	rast          vector.Rasterizer
	bgCache       []byte
	bgCacheCol    color.RGBA
	transparentBG bool
}

func newVizCanvas(w, h int) *vizCanvas {
	c := &vizCanvas{
		img: image.NewRGBA(image.Rect(0, 0, w, h)),
		w:   w,
		h:   h,
	}
	c.rast.Reset(w, h)
	c.rast.DrawOp = 0 // draw.Over
	return c
}

// Clear fills the entire canvas with a solid opaque color.
func (c *vizCanvas) Clear(col color.RGBA) {
	pix := c.img.Pix
	if col.R == 0 && col.G == 0 && col.B == 0 && col.A == 255 {
		clear(pix)
		for i := 3; i < len(pix); i += 4 {
			pix[i] = 255
		}
		return
	}
	for i := 0; i < len(pix); i += 4 {
		pix[i] = col.R
		pix[i+1] = col.G
		pix[i+2] = col.B
		pix[i+3] = col.A
	}
}

// FadeTrail multiplies existing RGB values by keepFactor (0..1) for smooth persistence trails
// on stateful presets like radial and lunar-halo, preserving opaque alpha.
func (c *vizCanvas) FadeTrail(keepFactor float64) {
	if keepFactor <= 0 {
		c.Clear(color.RGBA{A: 255})
		return
	}
	if keepFactor >= 1 {
		return
	}
	scale := uint32(math.Round(keepFactor * 256.0))
	pix := c.img.Pix
	for i := 0; i < len(pix); i += 4 {
		pix[i] = uint8(((uint32(pix[i]) * scale) >> 8) & 0xFF)
		pix[i+1] = uint8(((uint32(pix[i+1]) * scale) >> 8) & 0xFF)
		pix[i+2] = uint8(((uint32(pix[i+2]) * scale) >> 8) & 0xFF)
		pix[i+3] = 255
	}
}

// ApplyBrightness scales linear RGB channels by brightness% (10..100), preserving #000000 black.
func (c *vizCanvas) ApplyBrightness(brightness int) {
	if brightness >= MaxVisualizerBrightness {
		return
	}
	if brightness < MinVisualizerBrightness {
		brightness = MinVisualizerBrightness
	}
	scale := uint32(math.Round((float64(brightness) / 100.0) * 256.0))
	pix := c.img.Pix
	for i := 0; i < len(pix); i += 4 {
		pix[i] = uint8(((uint32(pix[i]) * scale) >> 8) & 0xFF)
		pix[i+1] = uint8(((uint32(pix[i+1]) * scale) >> 8) & 0xFF)
		pix[i+2] = uint8(((uint32(pix[i+2]) * scale) >> 8) & 0xFF)
	}
}

// DrawStageBackground fills a cached subtle radial vignette over the theme background color.
// When transparentBG is set (sub-rect rendering), clears to #000000 so ScreenBlit composites
// seamlessly onto the outer stage canvas without a rectangular vignette seam.
func (c *vizCanvas) DrawStageBackground(bg color.RGBA) {
	if c.transparentBG {
		c.Clear(color.RGBA{A: 255})
		return
	}
	if len(c.bgCache) == len(c.img.Pix) && c.bgCacheCol == bg {
		copy(c.img.Pix, c.bgCache)
		return
	}
	c.Clear(bg)
	c.AddRadialGlow(float64(c.w)*0.5, float64(c.h)*0.48, float64(c.w)*0.55, color.RGBA{R: 255, G: 255, B: 255, A: 255}, 0.03)
	if len(c.bgCache) != len(c.img.Pix) {
		c.bgCache = make([]byte, len(c.img.Pix))
	}
	copy(c.bgCache, c.img.Pix)
	c.bgCacheCol = bg
}

// ScreenBlit screen-composites src onto c at offset (dstX, dstY), clipping safely to bounds.
func (c *vizCanvas) ScreenBlit(src *vizCanvas, dstX, dstY int) {
	if src == nil || src.w <= 0 || src.h <= 0 {
		return
	}
	srcStartX, srcStartY := 0, 0
	if dstX < 0 {
		srcStartX = -dstX
		dstX = 0
	}
	if dstY < 0 {
		srcStartY = -dstY
		dstY = 0
	}
	copyW := min(src.w-srcStartX, c.w-dstX)
	copyH := min(src.h-srcStartY, c.h-dstY)
	if copyW <= 0 || copyH <= 0 {
		return
	}
	dstPix := c.img.Pix
	srcPix := src.img.Pix
	dstStride := c.img.Stride
	srcStride := src.img.Stride
	for row := 0; row < copyH; row++ {
		dOff := (dstY+row)*dstStride + dstX*4
		sOff := (srcStartY+row)*srcStride + srcStartX*4
		for col := 0; col < copyW; col++ {
			sr, sg, sb := srcPix[sOff], srcPix[sOff+1], srcPix[sOff+2]
			if sr != 0 || sg != 0 || sb != 0 {
				dstPix[dOff] = screenByte(dstPix[dOff], sr)
				dstPix[dOff+1] = screenByte(dstPix[dOff+1], sg)
				dstPix[dOff+2] = screenByte(dstPix[dOff+2], sb)
			}
			dstPix[dOff+3] = 255
			dOff += 4
			sOff += 4
		}
	}
}

// FillRect draws an alpha-blended, anti-aliased rectangle (supporting sub-pixel edges).
func (c *vizCanvas) FillRect(x, y, w, h float64, col color.RGBA, alpha float64) {
	if w <= 0 || h <= 0 || alpha <= 0 {
		return
	}
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	x1 := int(math.Ceil(x + w))
	y1 := int(math.Ceil(y + h))
	if x1 <= 0 || y1 <= 0 || x0 >= c.w || y0 >= c.h {
		return
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > c.w {
		x1 = c.w
	}
	if y1 > c.h {
		y1 = c.h
	}
	xEnd := x + w
	yEnd := y + h
	rU, gU, bU := uint32(col.R), uint32(col.G), uint32(col.B)
	aFull := uint32(math.Round(clamp01(alpha) * 256.0))
	invFull := 256 - aFull
	pix := c.img.Pix
	stride := c.img.Stride
	for py := y0; py < y1; py++ {
		cy := math.Min(float64(py+1), yEnd) - math.Max(float64(py), y)
		if cy <= 0 {
			continue
		}
		rowOff := py * stride
		fullRow := cy >= 0.999
		for px := x0; px < x1; px++ {
			if fullRow && float64(px) >= x && float64(px+1) <= xEnd {
				off := rowOff + px*4
				if aFull >= 256 {
					pix[off] = col.R
					pix[off+1] = col.G
					pix[off+2] = col.B
					pix[off+3] = 255
				} else {
					pix[off] = uint8(((rU*aFull + uint32(pix[off])*invFull) >> 8) & 0xFF)
					pix[off+1] = uint8(((gU*aFull + uint32(pix[off+1])*invFull) >> 8) & 0xFF)
					pix[off+2] = uint8(((bU*aFull + uint32(pix[off+2])*invFull) >> 8) & 0xFF)
					pix[off+3] = 255
				}
				continue
			}
			cx := math.Min(float64(px+1), xEnd) - math.Max(float64(px), x)
			if cx <= 0 {
				continue
			}
			a := uint32(math.Round(clamp01(alpha*cx*cy) * 256.0))
			inv := 256 - a
			off := rowOff + px*4
			pix[off] = uint8(((rU*a + uint32(pix[off])*inv) >> 8) & 0xFF)
			pix[off+1] = uint8(((gU*a + uint32(pix[off+1])*inv) >> 8) & 0xFF)
			pix[off+2] = uint8(((bU*a + uint32(pix[off+2])*inv) >> 8) & 0xFF)
			pix[off+3] = 255
		}
	}
}

// FillGradientRect draws an anti-aliased vertical linear-gradient rectangle (topCol -> botCol)
// with optional subtle crisp bloom around the perimeter.
func (c *vizCanvas) FillGradientRect(x, y, w, h float64, topCol, botCol color.RGBA, alpha float64, glow bool, glowCol color.RGBA) {
	if w <= 0 || h <= 0 || alpha <= 0 {
		return
	}
	if glow {
		pad := math.Max(3.0, w*0.28)
		c.FillRect(x-pad, y-pad*0.7, w+pad*2, h+pad*1.4, glowCol, 0.11*alpha)
		c.FillRect(x-pad*0.45, y-pad*0.35, w+pad*0.9, h+pad*0.7, glowCol, 0.18*alpha)
	}
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	x1 := int(math.Ceil(x + w))
	y1 := int(math.Ceil(y + h))
	if x1 <= 0 || y1 <= 0 || x0 >= c.w || y0 >= c.h {
		return
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > c.w {
		x1 = c.w
	}
	if y1 > c.h {
		y1 = c.h
	}
	xEnd := x + w
	yEnd := y + h
	invH := 1.0 / math.Max(h, 1.0)
	aFull := uint32(math.Round(clamp01(alpha) * 256.0))
	invFull := 256 - aFull
	pix := c.img.Pix
	stride := c.img.Stride
	for py := y0; py < y1; py++ {
		cy := math.Min(float64(py+1), yEnd) - math.Max(float64(py), y)
		if cy <= 0 {
			continue
		}
		t := clamp01((float64(py) + 0.5 - y) * invH)
		rU := uint32(clampByte(float64(topCol.R)*(1-t) + float64(botCol.R)*t))
		gU := uint32(clampByte(float64(topCol.G)*(1-t) + float64(botCol.G)*t))
		bU := uint32(clampByte(float64(topCol.B)*(1-t) + float64(botCol.B)*t))
		rowOff := py * stride
		fullRow := cy >= 0.999
		for px := x0; px < x1; px++ {
			if fullRow && float64(px) >= x && float64(px+1) <= xEnd {
				off := rowOff + px*4
				pix[off] = uint8(((rU*aFull + uint32(pix[off])*invFull) >> 8) & 0xFF)
				pix[off+1] = uint8(((gU*aFull + uint32(pix[off+1])*invFull) >> 8) & 0xFF)
				pix[off+2] = uint8(((bU*aFull + uint32(pix[off+2])*invFull) >> 8) & 0xFF)
				pix[off+3] = 255
				continue
			}
			cx := math.Min(float64(px+1), xEnd) - math.Max(float64(px), x)
			if cx <= 0 {
				continue
			}
			a := uint32(math.Round(clamp01(alpha*cx*cy) * 256.0))
			inv := 256 - a
			off := rowOff + px*4
			pix[off] = uint8(((rU*a + uint32(pix[off])*inv) >> 8) & 0xFF)
			pix[off+1] = uint8(((gU*a + uint32(pix[off+1])*inv) >> 8) & 0xFF)
			pix[off+2] = uint8(((bU*a + uint32(pix[off+2])*inv) >> 8) & 0xFF)
			pix[off+3] = 255
		}
	}
}

// AddRadialGlow adds a smooth radial light pool with quadratic falloff (zero harsh banding).
func (c *vizCanvas) AddRadialGlow(cx, cy, radius float64, col color.RGBA, peakAlpha float64) {
	if radius <= 0 || peakAlpha <= 0 {
		return
	}
	x0 := max(0, int(math.Floor(cx-radius)))
	y0 := max(0, int(math.Floor(cy-radius)))
	x1 := min(c.w, int(math.Ceil(cx+radius)))
	y1 := min(c.h, int(math.Ceil(cy+radius)))
	r2 := radius * radius
	invR := 1.0 / radius
	cr, cg, cb := float64(col.R), float64(col.G), float64(col.B)
	for py := y0; py < y1; py++ {
		dy := float64(py) + 0.5 - cy
		dy2 := dy * dy
		rowOff := py * c.img.Stride
		for px := x0; px < x1; px++ {
			dx := float64(px) + 0.5 - cx
			d2 := dx*dx + dy2
			if d2 >= r2 {
				continue
			}
			t := 1.0 - math.Sqrt(d2)*invR
			a := peakAlpha * t * t
			addPixel(c.img.Pix, rowOff+px*4, cr, cg, cb, a)
		}
	}
}

// StrokePolyline renders a crisp anti-aliased stroked polyline using golang.org/x/image/vector.
// When glow is true, two soft-alpha wider bloom strokes are drawn underneath the sharp core stroke.
func (c *vizCanvas) StrokePolyline(pts [][2]float64, width float64, col color.RGBA, alpha float64, closed bool, glow bool, glowCol color.RGBA) {
	if len(pts) < 2 || width <= 0 || alpha <= 0 {
		return
	}
	if glow {
		c.rasterizeStroke(pts, width*3.4, glowCol, 0.12*alpha, closed)
		c.rasterizeStroke(pts, width*1.9, glowCol, 0.24*alpha, closed)
	}
	c.rasterizeStroke(pts, width, col, alpha, closed)
}

func (c *vizCanvas) rasterizeStroke(pts [][2]float64, width float64, col color.RGBA, alpha float64, closed bool) {
	halfW := float32(width * 0.5)
	c.rast.Reset(c.w, c.h)
	segCount := len(pts) - 1
	if closed {
		segCount = len(pts)
	}
	for i := 0; i < segCount; i++ {
		p0 := pts[i]
		p1 := pts[(i+1)%len(pts)]
		dx := p1[0] - p0[0]
		dy := p1[1] - p0[1]
		segLen := math.Hypot(dx, dy)
		if segLen < 1e-6 {
			continue
		}
		nx := float32(-dy/segLen) * halfW
		ny := float32(dx/segLen) * halfW
		x0, y0 := float32(p0[0]), float32(p0[1])
		x1, y1 := float32(p1[0]), float32(p1[1])
		c.rast.MoveTo(x0+nx, y0+ny)
		c.rast.LineTo(x1+nx, y1+ny)
		c.rast.LineTo(x1-nx, y1-ny)
		c.rast.LineTo(x0-nx, y0-ny)
		c.rast.ClosePath()
	}
	a8 := uint8(math.Round(clamp01(alpha) * 255.0))
	if a8 == 0 {
		return
	}
	// Premultiplied NRGBA -> RGBA source uniform for vector.Rasterizer.Draw.
	r := uint8(((uint32(col.R) * uint32(a8)) / 255) & 0xFF)
	g := uint8(((uint32(col.G) * uint32(a8)) / 255) & 0xFF)
	b := uint8(((uint32(col.B) * uint32(a8)) / 255) & 0xFF)
	src := image.NewUniform(color.RGBA{R: r, G: g, B: b, A: a8})
	c.rast.Draw(c.img, c.img.Bounds(), src, image.Point{})
}

func addPixel(pix []byte, off int, r, g, b, a float64) {
	if a <= 0 {
		return
	}
	pix[off] = clampByte(float64(pix[off]) + r*a)
	pix[off+1] = clampByte(float64(pix[off+1]) + g*a)
	pix[off+2] = clampByte(float64(pix[off+2]) + b*a)
	pix[off+3] = 255
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func parseHexColor(raw string) color.RGBA {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "#")
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "0X")
	if len(s) != 6 {
		return color.RGBA{R: 62, G: 230, B: 181, A: 255}
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.RGBA{R: 62, G: 230, B: 181, A: 255}
	}
	return color.RGBA{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
		A: 255,
	}
}
