package render

import (
	"image"
	"image/color"
	"math"
)

const (
	vizScopeHistoryMax = 16
	vizPhaseHistoryMax = 160
	vizSpecHistoryCols = 240
)

// visualizerRenderer renders all 13 audio-reactive Auto Visualizer presets into a reusable
// anti-aliased RGBA canvas at native target resolution (1080p, 1440p, or 4K), optionally
// positioned and sized inside a sub-rectangle via ResolveVisualizerRect.
type visualizerRenderer struct {
	cfg       VisualizerConfig
	theme     ThemeSpec
	bgCol     color.RGBA
	priCol    color.RGBA
	secCol    color.RGBA
	glowCol   color.RGBA
	canvas    *vizCanvas
	outCanvas *vizCanvas // non-nil when rendering into a positioned sub-rect
	trail     *vizCanvas // persistent trail buffer for radial & lunar-halo
	rect      VisualizerRect
	isSubRect bool
	isDark    bool
	w, h      int

	// Stateful preset history buffers.
	scopeHistory [][64]float64
	specHistory  [][vizFreqBands]float64
	phaseHistory []float64
	vuPeakL      float64
	vuPeakR      float64
}

func isStatefulPreset(preset string) bool {
	switch preset {
	case "lunar-halo", "radial", "spectrogram", "3dscope", "phase", "vu":
		return true
	default:
		return false
	}
}

func newVisualizerRenderer(cfg VisualizerConfig, width, height int) *visualizerRenderer {
	normCfg, err := ValidateVisualizerConfig(cfg)
	if err != nil {
		normCfg = DefaultVisualizerConfig()
	}
	theme, ok := LookupTheme(normCfg.Theme)
	if !ok {
		theme, _ = LookupTheme(DefaultVisualizerTheme)
	}
	spec, _ := LookupVisualizer(normCfg.Preset)
	rect := ResolveVisualizerRect(width, height, normCfg.Position, normCfg.Size)
	isSubRect := rect.X != 0 || rect.Y != 0 || rect.Width != width || rect.Height != height

	r := &visualizerRenderer{
		cfg:       normCfg,
		theme:     theme,
		bgCol:     parseHexColor(theme.BG),
		priCol:    parseHexColor(theme.Primary),
		secCol:    parseHexColor(theme.Secondary),
		glowCol:   parseHexColor(theme.Primary),
		rect:      rect,
		isSubRect: isSubRect,
		isDark:    spec.IsDark,
		w:         rect.Width,
		h:         rect.Height,
	}
	if isSubRect {
		r.outCanvas = newVizCanvas(width, height)
		r.canvas = newVizCanvas(rect.Width, rect.Height)
		r.canvas.transparentBG = true
	} else {
		r.canvas = newVizCanvas(width, height)
	}
	if normCfg.Preset == "radial" || normCfg.Preset == "lunar-halo" {
		r.trail = newVizCanvas(rect.Width, rect.Height)
		r.trail.Clear(color.RGBA{A: 255})
	}
	return r
}

// RenderFrame renders one frame of the configured Auto Visualizer preset into the internal
// RGBA buffer and returns it (valid until the next RenderFrame call).
func (r *visualizerRenderer) RenderFrame(af audioFrame) *image.RGBA {
	switch r.cfg.Preset {
	case "ember":
		r.renderEmber(af)
	case "night-line":
		r.renderNightLine(af)
	case "night-fog":
		r.renderNightFog(af)
	case "lunar-halo":
		r.renderLunarHalo(af)
	case "bars":
		r.renderBars(af)
	case "waves":
		r.renderWaves(af)
	case "cqt":
		r.renderCQT(af)
	case "radial":
		r.renderRadial(af)
	case "spectrogram":
		r.renderSpectrogram(af)
	case "3dscope":
		r.render3DScope(af)
	case "histogram":
		r.renderHistogram(af)
	case "phase":
		r.renderPhase(af)
	case "vu":
		r.renderVU(af)
	default:
		r.renderBars(af)
	}
	if r.isSubRect {
		if r.isDark {
			r.outCanvas.Clear(color.RGBA{A: 255})
		} else {
			r.outCanvas.DrawStageBackground(r.bgCol)
		}
		r.outCanvas.ScreenBlit(r.canvas, r.rect.X, r.rect.Y)
		r.outCanvas.ApplyBrightness(r.cfg.Brightness)
		return r.outCanvas.img
	}
	r.canvas.ApplyBrightness(r.cfg.Brightness)
	return r.canvas.img
}

func (r *visualizerRenderer) scale() float64 {
	return float64(r.h) / 1080.0
}

// --- Dark / Sleep Presets (true #000000 OLED black background) ---

func (r *visualizerRenderer) renderEmber(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.Clear(color.RGBA{A: 255})

	bass := (af.Freq[0] + af.Freq[1] + af.Freq[2] + af.Freq[3]) * 0.25
	breathe := 0.5 + 0.5*math.Sin(af.TimeSec*0.9)
	midY := h * 0.60

	if r.cfg.Glow {
		r.canvas.AddRadialGlow(w*0.5, midY, w*0.42, color.RGBA{R: 154, G: 52, B: 18, A: 255}, 0.16+bass*0.16+breathe*0.04)
	}

	padX := w * 0.08
	spanW := w - padX*2
	pts := make([][2]float64, 128)
	amp := (56.0 + bass*38.0) * sc
	for i := 0; i < 128; i++ {
		frac := float64(i) / 127.0
		x := padX + frac*spanW
		env := math.Sin(frac * math.Pi)
		y := midY + af.WaveL[i*2]*amp*env
		pts[i] = [2]float64{x, y}
	}

	if r.cfg.Glow {
		r.canvas.StrokePolyline(pts, 18.0*sc, color.RGBA{R: 124, G: 45, B: 18, A: 255}, 0.20, false, false, color.RGBA{})
		r.canvas.StrokePolyline(pts, 9.0*sc, color.RGBA{R: 154, G: 52, B: 18, A: 255}, 0.36, false, false, color.RGBA{})
	}
	r.canvas.StrokePolyline(pts, 3.2*sc, color.RGBA{R: 214, G: 102, B: 42, A: 255}, 0.72, false, false, color.RGBA{})
}

func (r *visualizerRenderer) renderNightLine(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.Clear(color.RGBA{A: 255})

	baseY := h * 0.72
	padX := w * 0.06
	spanW := w - padX*2

	// Subtle baseline guide.
	r.canvas.FillRect(padX, baseY, spanW, math.Max(1.0, sc), color.RGBA{R: 51, G: 65, B: 85, A: 255}, 0.22)

	lineCol := color.RGBA{R: 71, G: 96, B: 130, A: 255}
	glowCol := color.RGBA{R: 59, G: 79, B: 115, A: 255}
	if r.theme.ID == "oled-ember" {
		lineCol = color.RGBA{R: 154, G: 52, B: 18, A: 255}
		glowCol = color.RGBA{R: 154, G: 52, B: 18, A: 255}
	}

	pts := make([][2]float64, 180)
	for i := 0; i < 180; i++ {
		frac := float64(i) / 179.0
		idx := int(frac * float64(vizWavePoints-1))
		x := padX + frac*spanW
		env := math.Pow(math.Sin(frac*math.Pi), 0.6)
		y := baseY + af.WaveL[idx]*(h*0.09)*env
		pts[i] = [2]float64{x, y}
	}
	r.canvas.StrokePolyline(pts, 2.2*sc, lineCol, 0.72, false, r.cfg.Glow, glowCol)
}

func (r *visualizerRenderer) renderNightFog(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.Clear(color.RGBA{A: 255})

	pools := []struct {
		x   float64
		bin int
		rad float64
		col color.RGBA
	}{
		{0.20, 1, 270, color.RGBA{R: 124, G: 45, B: 18, A: 255}},
		{0.36, 4, 310, color.RGBA{R: 154, G: 52, B: 18, A: 255}},
		{0.52, 7, 330, color.RGBA{R: 59, G: 46, B: 118, A: 255}},
		{0.68, 10, 290, color.RGBA{R: 49, G: 46, B: 129, A: 255}},
		{0.82, 14, 250, color.RGBA{R: 124, G: 45, B: 18, A: 255}},
	}
	for idx, p := range pools {
		energy := af.Freq[p.bin]
		driftX := w*p.x + math.Sin(af.TimeSec*0.45+float64(idx)*1.4)*32.0*sc
		centerY := h * (0.88 - energy*0.14)
		radius := (p.rad + energy*130.0) * sc
		alpha := math.Min(0.42, 0.12+energy*0.28)
		if !r.cfg.Glow {
			radius *= 0.62
			alpha *= 0.78
		}
		r.canvas.AddRadialGlow(driftX, centerY, radius, p.col, alpha)
	}
}

func (r *visualizerRenderer) renderLunarHalo(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.trail.FadeTrail(0.88)

	bass := (af.Freq[0] + af.Freq[1] + af.Freq[2]) / 3.0
	cx, cy := w*0.5, h*0.48
	baseR := (190.0 + bass*72.0 + math.Sin(af.TimeSec*0.8)*10.0) * sc

	haloCol := color.RGBA{R: 154, G: 118, B: 72, A: 255}
	rimCol := color.RGBA{R: 210, G: 184, B: 146, A: 255}
	if r.theme.ID == "night-indigo" {
		haloCol = color.RGBA{R: 65, G: 88, B: 132, A: 255}
		rimCol = color.RGBA{R: 148, G: 163, B: 184, A: 255}
	}

	pts := make([][2]float64, 96)
	for i := 0; i < 96; i++ {
		ang := (float64(i) / 96.0) * math.Pi * 2.0
		mod := af.WaveL[(i*2)%vizWavePoints] * 24.0 * sc
		rad := baseR + mod
		pts[i] = [2]float64{cx + math.Cos(ang)*rad, cy + math.Sin(ang)*rad}
	}
	if r.cfg.Glow {
		r.trail.StrokePolyline(pts, 14.0*sc, haloCol, 0.20, true, false, color.RGBA{})
	}
	r.trail.StrokePolyline(pts, 2.6*sc, rimCol, 0.58, true, false, color.RGBA{})
	copy(r.canvas.img.Pix, r.trail.img.Pix)
}

// --- Spectrum Presets ---

func (r *visualizerRenderer) renderBars(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.DrawStageBackground(r.bgCol)

	const count = 48
	padX := w * 0.075
	usableW := w - padX*2
	step := usableW / float64(count)
	barW := step * 0.68
	baseY := h * 0.78
	maxH := h * 0.56

	for i := 0; i < count; i++ {
		bin := int(float64(i) / float64(count) * float64(vizFreqBands-1))
		val := af.Freq[bin]
		bh := math.Max(6.0*sc, val*maxH)
		x := padX + float64(i)*step
		r.canvas.FillGradientRect(x, baseY-bh, barW, bh, r.secCol, r.priCol, 0.96, r.cfg.Glow, r.glowCol)
		// Crisp floor reflection.
		refH := math.Max(3.0*sc, val*maxH*0.18)
		r.canvas.FillRect(x, baseY+6.0*sc, barW, refH, r.priCol, 0.22)
	}
}

func (r *visualizerRenderer) renderCQT(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.DrawStageBackground(r.bgCol)

	const keys = 60
	padX := w * 0.055
	usableW := w - padX*2
	step := usableW / float64(keys)
	splitY := h * 0.64

	for i := 0; i < keys; i++ {
		bin := min(vizFreqBands-1, int(float64(i)*float64(vizFreqBands)/float64(keys)))
		val := af.Freq[bin]
		bh := math.Max(5.0*sc, val*h*0.46)
		barCol := r.priCol
		if i%12 == 0 {
			barCol = r.secCol
		}
		x := padX + float64(i)*step
		r.canvas.FillGradientRect(x, splitY-bh, step*0.72, bh, r.secCol, barCol, 0.95, r.cfg.Glow, barCol)
	}

	// Pitch octave guide rail.
	r.canvas.FillRect(padX, splitY+5.0*sc, usableW, 6.0*sc, color.RGBA{R: 255, G: 255, B: 255, A: 255}, 0.14)
	for i := 0; i < keys; i += 12 {
		r.canvas.FillRect(padX+float64(i)*step, splitY+3.0*sc, math.Max(3.0, 4.0*sc), 10.0*sc, r.secCol, 0.90)
	}

	// Harmonic ribbon below rail.
	for i := 0; i < keys; i++ {
		bin := min(vizFreqBands-1, int(float64(i)*float64(vizFreqBands)/float64(keys)))
		val := af.Freq[bin]
		x := padX + float64(i)*step
		r.canvas.FillRect(x, splitY+20.0*sc, step*0.84, h*0.14, r.priCol, 0.12+val*0.68)
	}
}

func (r *visualizerRenderer) renderSpectrogram(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.DrawStageBackground(r.bgCol)

	r.specHistory = append(r.specHistory, af.Freq)
	if len(r.specHistory) > vizSpecHistoryCols {
		r.specHistory = r.specHistory[len(r.specHistory)-vizSpecHistoryCols:]
	}

	padX := w * 0.05
	padTop := h * 0.06
	boxW := w - padX*2
	boxH := h - padTop*2 - h*0.05
	colW := boxW / float64(vizSpecHistoryCols)
	rowH := boxH / float64(vizFreqBands)

	startCol := vizSpecHistoryCols - len(r.specHistory)
	for cIdx, col := range r.specHistory {
		x := padX + float64(startCol+cIdx)*colW
		for b := 0; b < vizFreqBands; b++ {
			v := col[b]
			if v < 0.07 {
				continue
			}
			y := padTop + float64(vizFreqBands-1-b)*rowH
			cellCol := r.priCol
			if v > 0.60 {
				cellCol = r.secCol
			}
			r.canvas.FillRect(x, y, colW+0.6, rowH+0.6, cellCol, clamp01(v*1.15))
		}
	}

	// Crisp frame border.
	border := math.Max(1.5, 2.0*sc)
	frameCol := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	r.canvas.FillRect(padX, padTop, boxW, border, frameCol, 0.14)
	r.canvas.FillRect(padX, padTop+boxH-border, boxW, border, frameCol, 0.14)
	r.canvas.FillRect(padX, padTop, border, boxH, frameCol, 0.14)
	r.canvas.FillRect(padX+boxW-border, padTop, border, boxH, frameCol, 0.14)
}

// --- Wave & 3D Presets ---

func (r *visualizerRenderer) renderWaves(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.DrawStageBackground(r.bgCol)

	midY := h * 0.50
	amp := h * 0.30
	padX := w * 0.05
	usableW := w - padX*2

	// Centered vertical amplitude bars (left channel envelope).
	const stemCount = 140
	stemStep := usableW / float64(stemCount)
	stemW := math.Max(2.0*sc, stemStep*0.42)
	for i := 0; i < stemCount; i++ {
		idx := (i * vizWavePoints) / stemCount
		v := math.Abs(af.WaveL[idx])
		sh := math.Max(3.0*sc, v*amp)
		x := padX + float64(i)*stemStep
		r.canvas.FillRect(x, midY-sh, stemW, sh*2, r.priCol, 0.65)
	}

	// Smooth continuous right-channel ribbon.
	pts := make([][2]float64, vizWavePoints)
	for i := 0; i < vizWavePoints; i++ {
		x := padX + (float64(i)/float64(vizWavePoints-1))*usableW
		y := midY + af.WaveR[i]*amp*0.88
		pts[i] = [2]float64{x, y}
	}
	r.canvas.StrokePolyline(pts, 3.6*sc, r.secCol, 0.96, false, r.cfg.Glow, r.secCol)
}

func (r *visualizerRenderer) renderRadial(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.trail.FadeTrail(0.78)

	cx, cy := w*0.5, h*0.49
	baseR := (185.0 + af.Freq[2]*85.0) * sc

	pts := make([][2]float64, 128)
	for i := 0; i < 128; i++ {
		ang := (float64(i) / 128.0) * math.Pi * 2.0
		rad := baseR + af.WaveL[i*2]*140.0*sc + af.WaveR[i*2]*65.0*sc
		pts[i] = [2]float64{cx + math.Cos(ang)*rad, cy + math.Sin(ang)*rad}
	}
	r.trail.StrokePolyline(pts, 3.4*sc, r.priCol, 0.92, true, r.cfg.Glow, r.glowCol)

	// Inner stereo Lissajous vector trace.
	inner := make([][2]float64, 64)
	for i := 0; i < 64; i++ {
		l := af.WaveL[i*4] * 175.0 * sc
		rv := af.WaveR[i*4] * 175.0 * sc
		inner[i] = [2]float64{cx + (l-rv)*0.72, cy - (l+rv)*0.72}
	}
	r.trail.StrokePolyline(inner, 2.4*sc, r.secCol, 0.86, false, false, color.RGBA{})

	r.canvas.DrawStageBackground(r.bgCol)
	// Screen-composite trail over stage background so background stays rich.
	dst := r.canvas.img.Pix
	src := r.trail.img.Pix
	for i := 0; i < len(dst); i += 4 {
		dst[i] = screenByte(dst[i], src[i])
		dst[i+1] = screenByte(dst[i+1], src[i+1])
		dst[i+2] = screenByte(dst[i+2], src[i+2])
		dst[i+3] = 255
	}
}

func (r *visualizerRenderer) render3DScope(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.DrawStageBackground(r.bgCol)

	var slice [64]float64
	for i := 0; i < 64; i++ {
		slice[i] = af.WaveL[i*4]
	}
	r.scopeHistory = append([][64]float64{slice}, r.scopeHistory...)
	if len(r.scopeHistory) > vizScopeHistoryMax {
		r.scopeHistory = r.scopeHistory[:vizScopeHistoryMax]
	}

	pts := make([][2]float64, 64)
	for d := len(r.scopeHistory) - 1; d >= 0; d-- {
		depth := float64(d) / float64(vizScopeHistoryMax)
		persp := 1.0 - depth*0.62
		yBase := h * (0.78 - depth*0.52)
		alpha := (1.0 - depth) * 0.92
		span := (w - w*0.14) * persp
		startX := (w - span) * 0.5
		row := r.scopeHistory[d]
		for i := 0; i < 64; i++ {
			pts[i] = [2]float64{
				startX + (float64(i)/63.0)*span,
				yBase + row[i]*135.0*sc*persp,
			}
		}
		col := r.priCol
		lw := 2.4 * sc
		if d == 0 {
			col = r.secCol
			lw = 4.5 * sc
		}
		r.canvas.StrokePolyline(pts, lw, col, alpha, false, r.cfg.Glow && d < 3, col)
	}
}

// --- Meter Presets ---

func (r *visualizerRenderer) renderHistogram(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.DrawStageBackground(r.bgCol)

	const bins = 48
	var countsL, countsR [bins]float64
	for i := 0; i < vizWavePoints; i++ {
		idxL := clampInt(int((af.WaveL[i]*0.5+0.5)*float64(bins-1)), 0, bins-1)
		idxR := clampInt(int((af.WaveR[i]*0.5+0.5)*float64(bins-1)), 0, bins-1)
		countsL[idxL]++
		countsR[idxR]++
	}
	padX := w * 0.08
	usableW := w - padX*2
	step := usableW / float64(bins)
	barW := step * 0.70
	midY := h * 0.50
	maxH := h * 0.36

	for i := 0; i < bins; i++ {
		valL := clamp01(countsL[i] / 24.0)
		valR := clamp01(countsR[i] / 24.0)
		x := padX + float64(i)*step
		hL := math.Max(4.0*sc, valL*maxH)
		hR := math.Max(4.0*sc, valR*maxH)
		r.canvas.FillGradientRect(x, midY-hL-3.0*sc, barW, hL, r.secCol, r.priCol, 0.92, r.cfg.Glow, r.priCol)
		r.canvas.FillGradientRect(x, midY+3.0*sc, barW, hR, r.priCol, r.secCol, 0.85, false, r.secCol)
	}
	r.canvas.FillRect(padX, midY-sc, usableW, 2.0*sc, color.RGBA{R: 255, G: 255, B: 255, A: 255}, 0.16)
}

func (r *visualizerRenderer) renderPhase(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.DrawStageBackground(r.bgCol)

	r.phaseHistory = append(r.phaseHistory, af.Phase)
	if len(r.phaseHistory) > vizPhaseHistoryMax {
		r.phaseHistory = r.phaseHistory[len(r.phaseHistory)-vizPhaseHistoryMax:]
	}

	padX := w * 0.08
	usableW := w - padX*2
	midY := h * 0.50
	halfH := h * 0.32

	// Correlation reference guides (+1, 0, -1).
	guideCol := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	r.canvas.FillRect(padX, midY, usableW, 2.0*sc, guideCol, 0.18)
	r.canvas.FillRect(padX, midY-halfH, usableW, math.Max(1.0, sc), guideCol, 0.10)
	r.canvas.FillRect(padX, midY+halfH, usableW, math.Max(1.0, sc), guideCol, 0.10)

	if len(r.phaseHistory) >= 2 {
		pts := make([][2]float64, len(r.phaseHistory))
		for i, ph := range r.phaseHistory {
			x := padX + (float64(i)/float64(vizPhaseHistoryMax-1))*usableW
			y := midY - ph*halfH
			pts[i] = [2]float64{x, y}
		}
		r.canvas.StrokePolyline(pts, 4.0*sc, r.secCol, 0.95, false, r.cfg.Glow, r.secCol)
	}

	// Current phase indicator bar on right edge.
	curY := midY - af.Phase*halfH
	r.canvas.FillRect(padX+usableW-14.0*sc, curY-14.0*sc, 14.0*sc, 28.0*sc, r.priCol, 0.95)
}

func (r *visualizerRenderer) renderVU(af audioFrame) {
	w, h, sc := float64(r.w), float64(r.h), r.scale()
	r.canvas.DrawStageBackground(r.bgCol)

	if af.RMSL > r.vuPeakL {
		r.vuPeakL = af.RMSL
	} else {
		r.vuPeakL = math.Max(af.RMSL, r.vuPeakL-0.012)
	}
	if af.RMSR > r.vuPeakR {
		r.vuPeakR = af.RMSR
	} else {
		r.vuPeakR = math.Max(af.RMSR, r.vuPeakR-0.012)
	}

	padX := w * 0.08
	usableW := w - padX*2
	barH := h * 0.11
	gap := h * 0.06
	topY := h*0.50 - barH - gap*0.5
	botY := h*0.50 + gap*0.5

	drawMeter := func(y, level, peak float64) {
		// Recessed console track.
		r.canvas.FillRect(padX, y, usableW, barH, color.RGBA{R: 255, G: 255, B: 255, A: 255}, 0.08)
		const segments = 40
		segStep := usableW / float64(segments)
		segW := segStep * 0.76
		lit := int(math.Round(clamp01(level) * float64(segments)))
		for i := 0; i < lit; i++ {
			col := r.priCol
			if i >= int(float64(segments)*0.75) {
				col = r.secCol
			}
			r.canvas.FillRect(padX+float64(i)*segStep, y+4.0*sc, segW, barH-8.0*sc, col, 0.95)
		}
		// Crisp peak-hold marker.
		peakX := padX + clamp01(peak)*usableW
		r.canvas.FillRect(math.Max(padX, peakX-4.0*sc), y, 6.0*sc, barH, r.secCol, 0.98)
	}

	drawMeter(topY, af.RMSL, r.vuPeakL)
	drawMeter(botY, af.RMSR, r.vuPeakR)
}

func screenByte(a, b uint8) uint8 {
	ia, ib := uint32(a), uint32(b)
	return uint8((255 - ((255-ia)*(255-ib))/255) & 0xFF)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
