package render

import (
	"encoding/binary"
	"io"
	"math"
)

const (
	vizSampleRate = 48000
	vizFFTSize    = 2048
	vizFreqBands  = 64
	vizWavePoints = 256
)

// audioFrame holds the per-video-frame spectral, waveform, level, and stereo correlation data
// extracted from decoded 48 kHz stereo PCM audio.
type audioFrame struct {
	Freq    [vizFreqBands]float64
	WaveL   [vizWavePoints]float64
	WaveR   [vizWavePoints]float64
	RMSL    float64
	RMSR    float64
	PeakL   float64
	PeakR   float64
	Phase   float64
	TimeSec float64
}

// audioAnalyzer performs Hann-windowed radix-2 FFT and temporal smoothing on streaming stereo PCM.
type audioAnalyzer struct {
	window     [vizFFTSize]float64
	ringL      [vizFFTSize]float64
	ringR      [vizFFTSize]float64
	ringPos    int
	re         [vizFFTSize]float64
	im         [vizFFTSize]float64
	bitRev     [vizFFTSize]int
	bandEdges  [vizFreqBands + 1]int
	smoothFreq [vizFreqBands]float64
	smoothRMSL float64
	smoothRMSR float64
	smoothPh   float64
}

func newAudioAnalyzer() *audioAnalyzer {
	a := &audioAnalyzer{}
	for i := 0; i < vizFFTSize; i++ {
		a.window[i] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(vizFFTSize-1)))
	}
	// Precompute bit-reversal table for radix-2 Cooley-Tukey FFT.
	bits := 0
	for n := vizFFTSize; n > 1; n >>= 1 {
		bits++
	}
	for i := 0; i < vizFFTSize; i++ {
		rev := 0
		v := i
		for b := 0; b < bits; b++ {
			rev = (rev << 1) | (v & 1)
			v >>= 1
		}
		a.bitRev[i] = rev
	}
	// Logarithmically spaced frequency band edges from 30 Hz to 16 kHz.
	const (
		minHz = 30.0
		maxHz = 16000.0
	)
	hzPerBin := float64(vizSampleRate) / float64(vizFFTSize)
	ratio := maxHz / minHz
	maxBin := vizFFTSize/2 - 1
	for i := 0; i <= vizFreqBands; i++ {
		hz := minHz * math.Pow(ratio, float64(i)/float64(vizFreqBands))
		bin := int(math.Round(hz / hzPerBin))
		if bin < 1 {
			bin = 1
		}
		if bin > maxBin {
			bin = maxBin
		}
		if i > 0 && bin < a.bandEdges[i-1] {
			bin = a.bandEdges[i-1]
		}
		a.bandEdges[i] = bin
	}
	return a
}

// Analyze ingests one video frame's worth of stereo samples (L, R in [-1, 1]) and returns the
// analyzed audioFrame for frameIdx at fps.
func (a *audioAnalyzer) Analyze(samplesL, samplesR []float32, frameIdx, fps int) audioFrame {
	if fps <= 0 {
		fps = 30
	}
	n := len(samplesL)
	if len(samplesR) < n {
		n = len(samplesR)
	}

	var sumSqL, sumSqR, sumLR float64
	var peakL, peakR float64
	for i := 0; i < n; i++ {
		l := float64(samplesL[i])
		r := float64(samplesR[i])
		a.ringL[a.ringPos] = l
		a.ringR[a.ringPos] = r
		a.ringPos = (a.ringPos + 1) & (vizFFTSize - 1)

		sumSqL += l * l
		sumSqR += r * r
		sumLR += l * r
		if al := math.Abs(l); al > peakL {
			peakL = al
		}
		if ar := math.Abs(r); ar > peakR {
			peakR = ar
		}
	}

	var out audioFrame
	out.TimeSec = float64(frameIdx) / float64(fps)
	out.PeakL = clamp01(peakL)
	out.PeakR = clamp01(peakR)

	if n > 0 {
		rmsL := math.Sqrt(sumSqL / float64(n))
		rmsR := math.Sqrt(sumSqR / float64(n))
		// Normalize RMS roughly onto [0, 1] with perceptual boost.
		normL := clamp01(math.Pow(rmsL*2.2, 0.72))
		normR := clamp01(math.Pow(rmsR*2.2, 0.72))
		a.smoothRMSL = smoothEnvelope(a.smoothRMSL, normL, 0.55, 0.18)
		a.smoothRMSR = smoothEnvelope(a.smoothRMSR, normR, 0.55, 0.18)
		out.RMSL = a.smoothRMSL
		out.RMSR = a.smoothRMSR

		denom := math.Sqrt(sumSqL * sumSqR)
		corr := 0.0
		if denom > 1e-9 {
			corr = sumLR / denom
			if corr < -1 {
				corr = -1
			} else if corr > 1 {
				corr = 1
			}
		}
		if frameIdx == 0 {
			a.smoothPh = corr
		} else {
			a.smoothPh = a.smoothPh*0.65 + corr*0.35
		}
		out.Phase = a.smoothPh

		// Downsample waveform into vizWavePoints samples.
		for i := 0; i < vizWavePoints; i++ {
			idx := (i * n) / vizWavePoints
			if idx >= n {
				idx = n - 1
			}
			out.WaveL[i] = float64(samplesL[idx])
			out.WaveR[i] = float64(samplesR[idx])
		}
	}

	// Copy mono-mixed Hann-windowed ring buffer into bit-reversed FFT buffer.
	for i := 0; i < vizFFTSize; i++ {
		idx := (a.ringPos + i) & (vizFFTSize - 1)
		mono := 0.5 * (a.ringL[idx] + a.ringR[idx])
		rev := a.bitRev[i]
		a.re[rev] = mono * a.window[i]
		a.im[rev] = 0
	}
	a.runFFT()

	// Aggregate FFT magnitudes into 64 perceptual log-frequency bands with dB scaling.
	const (
		minDB = -62.0
		maxDB = -4.0
		invN  = 2.0 / float64(vizFFTSize)
	)
	for b := 0; b < vizFreqBands; b++ {
		lo := a.bandEdges[b]
		hi := a.bandEdges[b+1]
		if hi <= lo {
			hi = lo + 1
		}
		var maxMag float64
		for k := lo; k < hi && k < vizFFTSize/2; k++ {
			mag := math.Hypot(a.re[k], a.im[k]) * invN
			if mag > maxMag {
				maxMag = mag
			}
		}
		db := 20.0 * math.Log10(maxMag+1e-9)
		val := clamp01((db - minDB) / (maxDB - minDB))
		// Gentle high-frequency tilt compensation so highs remain lively.
		tilt := 0.88 + 0.24*(float64(b)/float64(vizFreqBands-1))
		val = clamp01(val * tilt)
		a.smoothFreq[b] = smoothEnvelope(a.smoothFreq[b], val, 0.62, 0.24)
		out.Freq[b] = a.smoothFreq[b]
	}

	return out
}

func (a *audioAnalyzer) runFFT() {
	for size := 2; size <= vizFFTSize; size <<= 1 {
		half := size >> 1
		angleStep := -2.0 * math.Pi / float64(size)
		wStepRe := math.Cos(angleStep)
		wStepIm := math.Sin(angleStep)
		for start := 0; start < vizFFTSize; start += size {
			wRe, wIm := 1.0, 0.0
			for j := 0; j < half; j++ {
				u := start + j
				v := u + half
				tRe := wRe*a.re[v] - wIm*a.im[v]
				tIm := wRe*a.im[v] + wIm*a.re[v]
				a.re[v] = a.re[u] - tRe
				a.im[v] = a.im[u] - tIm
				a.re[u] += tRe
				a.im[u] += tIm
				nextRe := wRe*wStepRe - wIm*wStepIm
				wIm = wRe*wStepIm + wIm*wStepRe
				wRe = nextRe
			}
		}
	}
}

func smoothEnvelope(prev, next, attack, release float64) float64 {
	if next >= prev {
		return prev + attack*(next-prev)
	}
	return prev + release*(next-prev)
}

// readStereoF32Frame reads up to sampleCount stereo f32le samples from r into dstL and dstR.
// It returns the number of stereo frames read and io.EOF when the stream ends.
func readStereoF32Frame(r io.Reader, rawBuf []byte, dstL, dstR []float32, sampleCount int) (int, error) {
	needBytes := sampleCount * 8
	if len(rawBuf) < needBytes {
		rawBuf = make([]byte, needBytes)
	}
	n, err := io.ReadFull(r, rawBuf[:needBytes])
	frames := n / 8
	for i := 0; i < frames; i++ {
		off := i * 8
		dstL[i] = math.Float32frombits(binary.LittleEndian.Uint32(rawBuf[off : off+4]))
		dstR[i] = math.Float32frombits(binary.LittleEndian.Uint32(rawBuf[off+4 : off+8]))
	}
	if err == io.ErrUnexpectedEOF {
		return frames, io.EOF
	}
	return frames, err
}

// syntheticAudioFrame generates a deterministic, lively audioFrame at t seconds
// (matching app.js's Studio preview synthesis) for synthetic previews and tests.
func syntheticAudioFrame(t float64) audioFrame {
	var f audioFrame
	f.TimeSec = t
	beat := 0.5 + 0.5*math.Sin(t*2.8)
	for i := 0; i < vizFreqBands; i++ {
		norm := float64(i) / float64(vizFreqBands)
		bass := math.Exp(-norm*4.2) * (0.55 + 0.45*beat)
		midD := (norm - 0.38) * 4.5
		mid := math.Exp(-(midD * midD)) * (0.42 + 0.35*math.Sin(t*4.3+float64(i)*0.22))
		highD := (norm - 0.78) * 6.0
		high := math.Exp(-(highD * highD)) * (0.28 + 0.25*math.Cos(t*7.1+float64(i)*0.45))
		f.Freq[i] = clamp01(bass*0.78 + mid*0.58 + high*0.42 + 0.05)
	}
	var sumL, sumR, sumLR float64
	for i := 0; i < vizWavePoints; i++ {
		ph := (float64(i) / float64(vizWavePoints)) * math.Pi * 2.0
		env := math.Sin((float64(i) / float64(vizWavePoints)) * math.Pi)
		l := env * (0.55*math.Sin(ph*2+t*5.5) + 0.25*math.Sin(ph*5-t*8.2) + 0.12*math.Cos(ph*11+t*14))
		r := env * (0.55*math.Sin(ph*2+t*5.5+0.35) + 0.25*math.Sin(ph*5-t*8.2-0.4) + 0.12*math.Cos(ph*11+t*14+0.6))
		f.WaveL[i] = l
		f.WaveR[i] = r
		sumL += l * l
		sumR += r * r
		sumLR += l * r
		if al := math.Abs(l); al > f.PeakL {
			f.PeakL = al
		}
		if ar := math.Abs(r); ar > f.PeakR {
			f.PeakR = ar
		}
	}
	f.RMSL = clamp01(math.Sqrt(sumL/float64(vizWavePoints)) * 1.8)
	f.RMSR = clamp01(math.Sqrt(sumR/float64(vizWavePoints)) * 1.8)
	if denom := math.Sqrt(sumL * sumR); denom > 1e-9 {
		f.Phase = sumLR / denom
	}
	return f
}
