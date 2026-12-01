package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
)

// LocalLoopStyle selects the deterministic pure-Go beat-synced visual effect rendered
// onto a static image during $0.00 local loop generation.
type LocalLoopStyle string

const (
	// LoopStyleWarmGlow renders a pulsing golden-amber outer glow around the artwork
	// plus floating warm glow dots inside the image that pulse with the beat.
	LoopStyleWarmGlow LocalLoopStyle = "warm-glow"
	// LoopStyleRainMist renders soft diagonal rain trails and cool twilight mist shimmer.
	LoopStyleRainMist LocalLoopStyle = "rain-mist"
	// LoopStyleAmbientDrift renders soft mint/emerald floating dust motes and a subtle outer halo.
	LoopStyleAmbientDrift LocalLoopStyle = "ambient-drift"
	// LoopStyleMicroParallax renders minimal particle-free micro-parallax sway and subtle optical breathe.
	LoopStyleMicroParallax LocalLoopStyle = "micro-parallax"
)

// NormalizeLocalLoopStyle maps user-supplied effect style strings to a canonical LocalLoopStyle.
func NormalizeLocalLoopStyle(raw string) LocalLoopStyle {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "warm-glow", "warm_glow", "warm", "glow", "flicker", "":
		return LoopStyleWarmGlow
	case "rain-mist", "rain_mist", "rain", "mist":
		return LoopStyleRainMist
	case "ambient-drift", "ambient_drift", "ambient", "drift":
		return LoopStyleAmbientDrift
	case "micro-parallax", "micro_parallax", "parallax", "minimal":
		return LoopStyleMicroParallax
	default:
		return LoopStyleWarmGlow
	}
}

// loopParticle holds deterministic normalized coordinates and orbital parameters for a seamless particle.
type loopParticle struct {
	x      float64
	y      float64
	radius float64
	speed  float64
	phase  float64
	warmth float64
}

func deterministicLoopParticles(count int) []loopParticle {
	out := make([]loopParticle, count)
	for i := 0; i < count; i++ {
		fi := float64(i + 1)
		// Golden-ratio quasirandom low-discrepancy distribution across [0,1]^2.
		x := math.Mod(fi*0.61803398875, 1.0)
		y := math.Mod(fi*0.38196601125+0.17*math.Sin(fi*1.7), 1.0)
		if y < 0 {
			y += 1.0
		}
		out[i] = loopParticle{
			x:      x,
			y:      y,
			radius: 0.65 + 0.85*math.Mod(fi*0.754877666, 1.0),
			speed:  1.0 + math.Floor(math.Mod(fi*0.56984029, 1.0)*2.0),
			phase:  math.Mod(fi*2.39996323, 2.0*math.Pi),
			warmth: math.Mod(fi*0.4321, 1.0),
		}
	}
	return out
}

// resolveLocalLoopDimensions computes even output dimensions for local loop generation.
// When preserveAspect is true (Art Card mode), it returns a fixed centered square
// (default 1080x1080) so square and non-square artwork use consistent Cover framing.
func resolveLocalLoopDimensions(srcW, srcH, reqW, reqH int, preserveAspect bool) (int, int) {
	maxW := reqW
	maxH := reqH
	if maxW <= 0 {
		maxW = 1920
	}
	if maxH <= 0 {
		maxH = 1080
	}
	if !preserveAspect {
		return evenDim(maxW), evenDim(maxH)
	}
	side := maxW
	if maxH < side {
		side = maxH
	}
	side = evenDim(side)
	if side < 64 {
		side = 64
	}
	return side, side
}

// decodeStaticImageRGBA loads a static image from disk into *image.RGBA using Go stdlib decoders
// (PNG, JPEG, GIF) with an FFmpeg PNG-pipe fallback for WebP or other FFmpeg-supported formats.
func decodeStaticImageRGBA(ctx context.Context, path string) (*image.RGBA, error) {
	// #nosec G304 -- caller validates/confines input path before invoking render.
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read static image: %w", err)
	}
	img, _, decErr := image.Decode(bytes.NewReader(raw))
	if decErr != nil {
		// Fallback via ffmpeg for WebP or exotic image formats without adding CGo/extra decoders.
		// #nosec G204 -- ADR-0001: intentional ffmpeg subprocess wrapper with discrete arg slices.
		cmd := exec.CommandContext(ctx, "ffmpeg",
			"-y", "-hide_banner", "-loglevel", "error",
			"-i", path,
			"-frames:v", "1",
			"-f", "image2pipe", "-vcodec", "png", "pipe:1",
		)
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		if runErr := cmd.Run(); runErr != nil {
			return nil, fmt.Errorf("decode static image (%v); ffmpeg fallback failed: %w: %s", decErr, runErr, strings.TrimSpace(errBuf.String()))
		}
		img, err = png.Decode(&outBuf)
		if err != nil {
			return nil, fmt.Errorf("decode ffmpeg png fallback: %w", err)
		}
	}
	return imageToRGBA(img), nil
}

func imageToRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

type resampleTap struct {
	start   int
	weights []float64
}

func lanczos3Kernel(x float64) float64 {
	ax := math.Abs(x)
	if ax == 0 {
		return 1.0
	}
	const a = 3.0
	if ax >= a {
		return 0.0
	}
	pix := math.Pi * ax
	return (a * math.Sin(pix) * math.Sin(pix/a)) / (pix * pix)
}

func buildLanczosTaps(srcLen, dstLen int, off, invScale float64) []resampleTap {
	filterScale := 1.0
	if invScale > 1.0 {
		// Anti-aliased downsampling widens the kernel support proportionally.
		filterScale = 1.0 / invScale
	}
	support := 3.0 / filterScale
	taps := make([]resampleTap, dstLen)
	for i := 0; i < dstLen; i++ {
		center := off + (float64(i)+0.5)*invScale - 0.5
		left := int(math.Floor(center - support))
		right := int(math.Ceil(center + support))
		if left < 0 {
			left = 0
		}
		if right >= srcLen {
			right = srcLen - 1
		}
		weights := make([]float64, right-left+1)
		var sum float64
		for j := left; j <= right; j++ {
			w := lanczos3Kernel((float64(j) - center) * filterScale)
			weights[j-left] = w
			sum += w
		}
		if sum != 0 {
			invSum := 1.0 / sum
			for k := range weights {
				weights[k] *= invSum
			}
		} else {
			weights[0] = 1.0
		}
		taps[i] = resampleTap{start: left, weights: weights}
	}
	return taps
}

// scaleCoverRGBA scales src into dstW x dstH using separable 2-pass Lanczos3 interpolation
// with Cover framing (center-crops only when aspect ratios differ; zero bars).
func scaleCoverRGBA(src *image.RGBA, dstW, dstH int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	srcW := src.Bounds().Dx()
	srcH := src.Bounds().Dy()
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return dst
	}
	scale := math.Max(float64(dstW)/float64(srcW), float64(dstH)/float64(srcH))
	invScale := 1.0 / scale
	offX := (float64(srcW) - float64(dstW)*invScale) * 0.5
	offY := (float64(srcH) - float64(dstH)*invScale) * 0.5

	xTaps := buildLanczosTaps(srcW, dstW, offX, invScale)
	yTaps := buildLanczosTaps(srcH, dstH, offY, invScale)

	// Horizontal pass into float32 RGB buffer (dstW * srcH * 3) to avoid intermediate rounding loss.
	tmp := make([]float32, dstW*srcH*3)
	srcPix := src.Pix
	srcStride := src.Stride
	for y := 0; y < srcH; y++ {
		sRow := y * srcStride
		tRow := y * dstW * 3
		for x := 0; x < dstW; x++ {
			tap := xTaps[x]
			var r, g, b float64
			for k, w := range tap.weights {
				off := sRow + (tap.start+k)*4
				r += float64(srcPix[off]) * w
				g += float64(srcPix[off+1]) * w
				b += float64(srcPix[off+2]) * w
			}
			tOff := tRow + x*3
			tmp[tOff] = float32(r)
			tmp[tOff+1] = float32(g)
			tmp[tOff+2] = float32(b)
		}
	}

	// Vertical pass from tmp into dst RGBA.
	dstPix := dst.Pix
	dstStride := dst.Stride
	tmpStride := dstW * 3
	for y := 0; y < dstH; y++ {
		tap := yTaps[y]
		dRow := y * dstStride
		for x := 0; x < dstW; x++ {
			var r, g, b float64
			xOff := x * 3
			for k, w := range tap.weights {
				tOff := (tap.start+k)*tmpStride + xOff
				r += float64(tmp[tOff]) * w
				g += float64(tmp[tOff+1]) * w
				b += float64(tmp[tOff+2]) * w
			}
			dOff := dRow + x*4
			dstPix[dOff] = clampByte(r)
			dstPix[dOff+1] = clampByte(g)
			dstPix[dOff+2] = clampByte(b)
			dstPix[dOff+3] = 255
		}
	}
	return dst
}

// localLoopRenderer renders deterministic, mathematically seamless beat-synced RGBA frames
// from a pre-scaled static source image.
type localLoopRenderer struct {
	canvas         *vizCanvas
	scaledArt      *image.RGBA
	artX, artY     int
	artW, artH     int
	cardPad        int
	style          LocalLoopStyle
	subtlety       float64 // 0.10 .. 1.00
	followBeat     bool
	beatsInLoop    float64
	particles      []loopParticle
	preserveAspect bool
}

func newLocalLoopRenderer(src *image.RGBA, outW, outH int, style LocalLoopStyle, subtlety int, followBeat bool, beatsInLoop float64, preserveAspect bool) *localLoopRenderer {
	if subtlety <= 0 {
		subtlety = 40
	}
	if subtlety > 100 {
		subtlety = 100
	}
	normSub := float64(subtlety) / 100.0
	normStyle := NormalizeLocalLoopStyle(string(style))

	// When PreserveAspect (Art Card) is active with a glowing style, leave a clean ~5.5% dark outer
	// margin around the artwork so the pulsing outer halo radiates visibly outside the image border
	// while keeping 100% of the source artwork uncropped.
	cardPad := 0
	if preserveAspect {
		minSide := outW
		if outH < minSide {
			minSide = outH
		}
		cardPad = int(math.Round(float64(minSide) * 0.055))
		if cardPad < 12 {
			cardPad = 12
		}
	}
	artW := outW - 2*cardPad
	artH := outH - 2*cardPad
	if artW < 32 || artH < 32 {
		cardPad = 0
		artW = outW
		artH = outH
	}

	scaled := scaleCoverRGBA(src, artW, artH)
	return &localLoopRenderer{
		canvas:         newVizCanvas(outW, outH),
		scaledArt:      scaled,
		artX:           cardPad,
		artY:           cardPad,
		artW:           artW,
		artH:           artH,
		cardPad:        cardPad,
		style:          normStyle,
		subtlety:       normSub,
		followBeat:     followBeat,
		beatsInLoop:    beatsInLoop,
		particles:      deterministicLoopParticles(34),
		preserveAspect: preserveAspect,
	}
}

// computeBeatEnvelope returns a fast-attack, smooth-decay pulse in [0,1] aligned to loopPhase.
func computeBeatEnvelope(loopPhase float64, followBeat bool, beatsInLoop float64) float64 {
	if !followBeat || beatsInLoop <= 0 {
		return 0.35 + 0.35*math.Sin(2.0*math.Pi*loopPhase)
	}
	beatFloat := loopPhase * beatsInLoop
	beatIdx := int(math.Floor(beatFloat))
	beatFrac := beatFloat - math.Floor(beatFloat)
	weight := 0.52
	if beatIdx%4 == 0 {
		weight = 1.0
	} else if beatIdx%2 == 0 {
		weight = 0.74
	}
	return math.Exp(-beatFrac*4.8) * weight
}

// RenderFrame renders frameIdx of totalFrames into r.canvas.img.Pix and returns the raw RGBA slice.
func (r *localLoopRenderer) RenderFrame(frameIdx, totalFrames int) []byte {
	loopPhase := float64(frameIdx) / float64(totalFrames)
	rad := loopPhase * 2.0 * math.Pi
	beatEnv := computeBeatEnvelope(loopPhase, r.followBeat, r.beatsInLoop)
	pulse := beatEnv * (0.35 + 0.65*r.subtlety)

	// 1. Dark studio canvas background (visible in cardPad halo area for Art Cards).
	r.canvas.Clear(color.RGBA{R: 11, G: 12, B: 14, A: 255})

	// 2. Outer pulsing halo around the artwork border (behind Art Card padding).
	if r.cardPad > 0 {
		r.drawOuterCardGlow(pulse)
	}

	// 3. Blit artwork with prototype-matched beat-synced downbeat pop (+2.4%) + subtle optical sway.
	scale := 1.01 + pulse*0.024 + math.Sin(rad)*0.008*r.subtlety
	if scale < 1.0 {
		scale = 1.0
	}
	panAmp := 1.0 + 4.5*r.subtlety
	if r.style == LoopStyleMicroParallax {
		panAmp = 3.0 + 10.0*r.subtlety
	}
	panX := math.Sin(rad) * panAmp
	panY := math.Cos(rad) * (panAmp * 0.65)
	r.blitArtwork(scale, panX, panY)

	// 4. Style-specific inner beat-synced atmospheric effects & perimeter shimmer.
	switch r.style {
	case LoopStyleWarmGlow:
		r.drawWarmGlowEffects(rad, pulse)
	case LoopStyleRainMist:
		r.drawRainMistEffects(loopPhase, pulse)
	case LoopStyleAmbientDrift:
		r.drawAmbientDriftEffects(rad, pulse)
	case LoopStyleMicroParallax:
		r.drawMicroParallaxEffects(pulse)
	}

	// 5. Crisp hairline border around Art Card artwork when padded.
	if r.cardPad > 0 {
		r.drawCardBorder(pulse)
	}

	return r.canvas.img.Pix
}

func (r *localLoopRenderer) styleGlowColor() color.RGBA {
	switch r.style {
	case LoopStyleRainMist:
		return color.RGBA{R: 120, G: 195, B: 255, A: 255}
	case LoopStyleAmbientDrift:
		return color.RGBA{R: 62, G: 230, B: 181, A: 255}
	case LoopStyleMicroParallax:
		return color.RGBA{R: 220, G: 228, B: 240, A: 255}
	default: // LoopStyleWarmGlow
		return color.RGBA{R: 232, G: 190, B: 90, A: 255}
	}
}

func (r *localLoopRenderer) drawOuterCardGlow(pulse float64) {
	col := r.styleGlowColor()
	baseAlpha := 0.20 + 0.42*pulse
	if r.style == LoopStyleMicroParallax {
		baseAlpha *= 0.55
	}
	x0 := r.artX
	y0 := r.artY
	x1 := r.artX + r.artW
	y1 := r.artY + r.artH
	maxDist := float64(r.cardPad) * (0.78 + 0.32*pulse)
	if maxDist < 4 {
		maxDist = 4
	}
	invMax := 1.0 / maxDist
	cr, cg, cb := float64(col.R), float64(col.G), float64(col.B)
	pix := r.canvas.img.Pix
	stride := r.canvas.img.Stride

	for py := 0; py < r.canvas.h; py++ {
		dy := 0.0
		if py < y0 {
			dy = float64(y0 - py)
		} else if py >= y1 {
			dy = float64(py - y1 + 1)
		}
		if dy >= maxDist {
			continue
		}
		rowOff := py * stride
		for px := 0; px < r.canvas.w; px++ {
			if px >= x0 && px < x1 && py >= y0 && py < y1 {
				continue
			}
			dx := 0.0
			if px < x0 {
				dx = float64(x0 - px)
			} else if px >= x1 {
				dx = float64(px - x1 + 1)
			}
			dist := math.Hypot(dx, dy)
			if dist >= maxDist {
				continue
			}
			t := 1.0 - dist*invMax
			a := baseAlpha * t * t
			addPixel(pix, rowOff+px*4, cr, cg, cb, a)
		}
	}
}

func (r *localLoopRenderer) drawFullscreenRimGlow(col color.RGBA, pulse float64, strength float64) {
	w := r.canvas.w
	h := r.canvas.h
	rim := float64(min(w, h)) * (0.045 + 0.035*pulse)
	if rim < 10 {
		rim = 10
	}
	invRim := 1.0 / rim
	peak := strength * (0.10 + 0.24*pulse)
	cr, cg, cb := float64(col.R), float64(col.G), float64(col.B)
	pix := r.canvas.img.Pix
	stride := r.canvas.img.Stride
	rimInt := int(math.Ceil(rim))

	for py := 0; py < h; py++ {
		dTop := float64(py)
		dBot := float64(h - 1 - py)
		edgeY := math.Min(dTop, dBot)
		rowOff := py * stride
		for px := 0; px < w; px++ {
			if edgeY >= rim && px >= rimInt && px < w-rimInt {
				px = w - rimInt - 1
				continue
			}
			edgeX := math.Min(float64(px), float64(w-1-px))
			d := math.Min(edgeX, edgeY)
			if d >= rim {
				continue
			}
			t := 1.0 - d*invRim
			addPixel(pix, rowOff+px*4, cr, cg, cb, peak*t*t)
		}
	}
}

func (r *localLoopRenderer) blitArtwork(scale, panX, panY float64) {
	invScale := 1.0 / scale
	halfW := float64(r.artW) * 0.5
	halfH := float64(r.artH) * 0.5
	srcPix := r.scaledArt.Pix
	srcStride := r.scaledArt.Stride
	dstPix := r.canvas.img.Pix
	dstStride := r.canvas.img.Stride
	maxSX := r.artW - 1
	maxSY := r.artH - 1

	for y := 0; y < r.artH; y++ {
		sy := (float64(y)-halfH+panY)*invScale + halfH
		if sy < 0 {
			sy = 0
		} else if sy > float64(maxSY) {
			sy = float64(maxSY)
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 > maxSY {
			y1 = maxSY
		}
		fy := sy - float64(y0)
		oneMinusFy := 1.0 - fy
		row0 := y0 * srcStride
		row1 := y1 * srcStride
		dRow := (r.artY + y) * dstStride

		for x := 0; x < r.artW; x++ {
			sx := (float64(x)-halfW+panX)*invScale + halfW
			if sx < 0 {
				sx = 0
			} else if sx > float64(maxSX) {
				sx = float64(maxSX)
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 > maxSX {
				x1 = maxSX
			}
			fx := sx - float64(x0)
			oneMinusFx := 1.0 - fx

			w00 := oneMinusFx * oneMinusFy
			w10 := fx * oneMinusFy
			w01 := oneMinusFx * fy
			w11 := fx * fy

			o00 := row0 + x0*4
			o10 := row0 + x1*4
			o01 := row1 + x0*4
			o11 := row1 + x1*4
			dOff := dRow + (r.artX+x)*4

			dstPix[dOff] = clampByte(float64(srcPix[o00])*w00 + float64(srcPix[o10])*w10 + float64(srcPix[o01])*w01 + float64(srcPix[o11])*w11)
			dstPix[dOff+1] = clampByte(float64(srcPix[o00+1])*w00 + float64(srcPix[o10+1])*w10 + float64(srcPix[o01+1])*w01 + float64(srcPix[o11+1])*w11)
			dstPix[dOff+2] = clampByte(float64(srcPix[o00+2])*w00 + float64(srcPix[o10+2])*w10 + float64(srcPix[o01+2])*w01 + float64(srcPix[o11+2])*w11)
			dstPix[dOff+3] = 255
		}
	}
}

func (r *localLoopRenderer) drawWarmGlowEffects(rad, pulse float64) {
	warmGold := color.RGBA{R: 255, G: 210, B: 120, A: 255}
	amber := color.RGBA{R: 255, G: 175, B: 85, A: 255}

	// Subtle pulsing warm outer rim inside Fullscreen (Art Cards already get drawOuterCardGlow).
	if r.cardPad == 0 {
		r.drawFullscreenRimGlow(warmGold, pulse, 1.0)
	}
	// Soft warm center beat bloom.
	cx := float64(r.artX) + float64(r.artW)*0.5
	cy := float64(r.artY) + float64(r.artH)*0.5
	r.canvas.AddRadialGlow(cx, cy, float64(min(r.artW, r.artH))*0.52, warmGold, 0.04+0.11*pulse)

	// Inner pulsing glow dots floating seamlessly inside the artwork bounds.
	scaleFactor := float64(min(r.artW, r.artH)) / 720.0
	if scaleFactor < 0.5 {
		scaleFactor = 0.5
	}
	dotCount := 14 + int(math.Round(20.0*r.subtlety))
	if dotCount > len(r.particles) {
		dotCount = len(r.particles)
	}
	for i := 0; i < dotCount; i++ {
		p := r.particles[i]
		px := float64(r.artX) + (p.x+math.Sin(rad+p.phase)*0.022*r.subtlety)*float64(r.artW)
		py := float64(r.artY) + (p.y+math.Cos(rad+p.phase*1.3)*0.020*r.subtlety)*float64(r.artH)
		// Keep dots inside the artwork rectangle.
		if px < float64(r.artX)+4 || px > float64(r.artX+r.artW)-4 || py < float64(r.artY)+4 || py > float64(r.artY+r.artH)-4 {
			continue
		}
		twinkle := 0.55 + 0.45*math.Sin(rad*2.0+p.phase)
		coreR := (3.5 + 5.5*p.radius) * scaleFactor * (1.0 + 0.35*pulse)
		haloR := coreR * 2.8
		col := warmGold
		if p.warmth > 0.55 {
			col = amber
		}
		alpha := (0.14 + 0.28*r.subtlety) * twinkle * (0.75 + 0.85*pulse)
		r.canvas.AddRadialGlow(px, py, haloR, col, alpha*0.42)
		r.canvas.AddRadialGlow(px, py, coreR, color.RGBA{R: 255, G: 242, B: 205, A: 255}, alpha*0.95)
	}
}

func (r *localLoopRenderer) drawRainMistEffects(loopPhase, pulse float64) {
	coolMist := color.RGBA{R: 135, G: 205, B: 255, A: 255}
	if r.cardPad == 0 {
		r.drawFullscreenRimGlow(coolMist, pulse, 0.85)
	}
	// Soft twilight mist shimmer near lower third.
	r.canvas.AddRadialGlow(
		float64(r.artX)+float64(r.artW)*0.5,
		float64(r.artY)+float64(r.artH)*0.78,
		float64(r.artW)*0.55,
		coolMist,
		0.03+0.07*pulse,
	)
	// Seamless diagonal rain streaks (integer cycles per loop -> 100% seamless).
	dropCount := 18 + int(math.Round(16.0*r.subtlety))
	if dropCount > len(r.particles) {
		dropCount = len(r.particles)
	}
	streakAlpha := (0.16 + 0.24*r.subtlety) * (0.85 + 0.40*pulse)
	streakCol := color.RGBA{R: 210, G: 234, B: 255, A: 255}
	scaleFactor := float64(min(r.artW, r.artH)) / 720.0
	if scaleFactor < 0.5 {
		scaleFactor = 0.5
	}
	for i := 0; i < dropCount; i++ {
		p := r.particles[i]
		cycles := 2.0 + p.speed
		ny := math.Mod(p.y+loopPhase*cycles, 1.0)
		nx := math.Mod(p.x-loopPhase*0.25+1.0, 1.0)
		x0 := float64(r.artX) + nx*float64(r.artW)
		y0 := float64(r.artY) + ny*float64(r.artH)
		length := (14.0 + 18.0*p.radius) * scaleFactor
		x1 := x0 - length*0.18
		y1 := y0 + length
		if y1 > float64(r.artY+r.artH)-2 {
			y1 = float64(r.artY+r.artH) - 2
		}
		if x1 < float64(r.artX)+2 {
			x1 = float64(r.artX) + 2
		}
		r.canvas.StrokePolyline([][2]float64{{x0, y0}, {x1, y1}}, 1.5*scaleFactor, streakCol, streakAlpha, false, false, streakCol)
	}
}

func (r *localLoopRenderer) drawAmbientDriftEffects(rad, pulse float64) {
	mint := color.RGBA{R: 62, G: 230, B: 181, A: 255}
	if r.cardPad == 0 {
		r.drawFullscreenRimGlow(mint, pulse, 0.90)
	}
	cx := float64(r.artX) + float64(r.artW)*0.5
	cy := float64(r.artY) + float64(r.artH)*0.5
	r.canvas.AddRadialGlow(cx, cy, float64(min(r.artW, r.artH))*0.48, mint, 0.03+0.08*pulse)

	scaleFactor := float64(min(r.artW, r.artH)) / 720.0
	if scaleFactor < 0.5 {
		scaleFactor = 0.5
	}
	moteCount := 12 + int(math.Round(18.0*r.subtlety))
	if moteCount > len(r.particles) {
		moteCount = len(r.particles)
	}
	for i := 0; i < moteCount; i++ {
		p := r.particles[i]
		px := float64(r.artX) + (p.x+math.Sin(rad+p.phase)*0.03*r.subtlety)*float64(r.artW)
		py := float64(r.artY) + (p.y+math.Cos(rad+p.phase*1.2)*0.025*r.subtlety)*float64(r.artH)
		if px < float64(r.artX)+4 || px > float64(r.artX+r.artW)-4 || py < float64(r.artY)+4 || py > float64(r.artY+r.artH)-4 {
			continue
		}
		twinkle := 0.5 + 0.5*math.Sin(rad*2.0+p.phase)
		radPx := (3.0 + 4.5*p.radius) * scaleFactor * (1.0 + 0.25*pulse)
		alpha := (0.12 + 0.24*r.subtlety) * twinkle * (0.75 + 0.75*pulse)
		r.canvas.AddRadialGlow(px, py, radPx*2.4, mint, alpha*0.45)
		r.canvas.AddRadialGlow(px, py, radPx, color.RGBA{R: 215, G: 255, B: 242, A: 255}, alpha*0.85)
	}
}

func (r *localLoopRenderer) drawMicroParallaxEffects(pulse float64) {
	softWhite := color.RGBA{R: 230, G: 238, B: 248, A: 255}
	if r.cardPad == 0 {
		r.drawFullscreenRimGlow(softWhite, pulse, 0.35)
	}
}

func (r *localLoopRenderer) drawCardBorder(pulse float64) {
	col := r.styleGlowColor()
	borderAlpha := 0.28 + 0.44*pulse
	if r.style == LoopStyleMicroParallax {
		borderAlpha *= 0.65
	}
	x := float64(r.artX)
	y := float64(r.artY)
	w := float64(r.artW)
	h := float64(r.artH)
	r.canvas.FillRect(x, y, w, 2, col, borderAlpha)
	r.canvas.FillRect(x, y+h-2, w, 2, col, borderAlpha)
	r.canvas.FillRect(x, y, 2, h, col, borderAlpha)
	r.canvas.FillRect(x+w-2, y, 2, h, col, borderAlpha)
}

// GenerateLocalBeatMotionLoop renders a zero-cost ($0.00), mathematically seamless beat-synced
// MP4 loop from a static image using the pure-Go RGBA renderer piped into FFmpeg.
// Returns the actual output (width, height) so callers preserve Art Card aspect ratios cleanly.
func GenerateLocalBeatMotionLoop(ctx context.Context, opts LocalAnimateLoopOptions) (int, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(opts.InputPath) == "" {
		return 0, 0, errors.New("static image input path is required")
	}
	if strings.TrimSpace(opts.OutputPath) == "" {
		return 0, 0, errors.New("animated loop output path is required")
	}

	srcImg, err := decodeStaticImageRGBA(ctx, opts.InputPath)
	if err != nil {
		return 0, 0, err
	}
	outW, outH := resolveLocalLoopDimensions(srcImg.Bounds().Dx(), srcImg.Bounds().Dy(), opts.Width, opts.Height, opts.PreserveAspect)

	fps := opts.FPS
	if fps <= 0 {
		fps = DefaultLoopFPS
	}
	dur := opts.DurationSec
	if math.IsNaN(dur) || math.IsInf(dur, 0) || dur <= 0 {
		if opts.FollowTrackBeat && opts.TrackBPM > 0 {
			_, dur = SnapLoopDuration(opts.TrackBPM, MinLoopDurationSec, MaxLoopDurationSec)
		} else {
			dur = 6.0
		}
	}
	dur = clampFloat(dur, MinLoopDurationSec, MaxLoopDurationSec)
	totalFrames := int(math.Round(dur * float64(fps)))
	if totalFrames < fps {
		totalFrames = fps
	}

	beatsInLoop := 4.0
	if opts.FollowTrackBeat && opts.TrackBPM > 0 {
		beats := math.Round(dur * opts.TrackBPM / 60.0)
		if beats >= 2 && beats <= 32 {
			beatsInLoop = beats
		}
	}

	encoderArgs := opts.EncoderArgs
	if len(encoderArgs) == 0 {
		enc := opts.Encoder
		if enc == nil {
			detected := DetectEncoder(ctx, opts.GOOS, opts.Runner)
			enc = &detected
		}
		encoderArgs = enc.Args
	}

	renderer := newLocalLoopRenderer(srcImg, outW, outH, opts.EffectStyle, opts.MotionSubtlety, opts.FollowTrackBeat, beatsInLoop, opts.PreserveAspect)

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", outW, outH),
		"-r", fmt.Sprintf("%d", fps),
		"-i", "pipe:0",
		"-frames:v", fmt.Sprintf("%d", totalFrames),
	}
	args = append(args, encoderArgs...)
	args = append(args, "-pix_fmt", "yuv420p")
	args = append(args, bt709ColorArgs...)
	args = append(args, "-video_track_timescale", "90000", "-movflags", "+faststart", "-an", opts.OutputPath)

	pipeRunner := opts.FramePipeRunner
	if pipeRunner == nil {
		pipeRunner = ExecFramePipeRunner
	}
	writeFrames := func(runCtx context.Context, w io.Writer) error {
		for f := 0; f < totalFrames; f++ {
			if err := runCtx.Err(); err != nil {
				return err
			}
			frameBytes := renderer.RenderFrame(f, totalFrames)
			if _, err := w.Write(frameBytes); err != nil {
				return err
			}
		}
		return nil
	}

	if err := pipeRunner(ctx, nil, writeFrames, "ffmpeg", args...); err != nil {
		return 0, 0, fmt.Errorf("generate local beat-motion loop failed: %w", err)
	}
	return outW, outH, nil
}
