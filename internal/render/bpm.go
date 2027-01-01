package render

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
)

const (
	bpmAnalysisFPS        = 60
	bpmMinTempo           = 60.0
	bpmMaxTempo           = 160.0
	bpmHighConfidenceMin  = 0.35
	bpmMaxAnalyzeSeconds  = 45.0
	bpmDefaultMinLoopSec  = MinLoopDurationSec
	bpmDefaultMaxLoopSec  = MaxLoopDurationSec
	bpmDefaultFallbackSec = DefaultLoopDurationSec
)

// BPMResult holds the pure-Go tempo, downbeat phase, and confidence estimate for a Track.
type BPMResult struct {
	BPM            float64 `json:"bpm"`
	DownbeatSec    float64 `json:"downbeatSec"`
	Confidence     float64 `json:"confidence"`
	HighConfidence bool    `json:"highConfidence"`
}

// DetectTrackBPM decodes up to 45 seconds of audioPath via ex (defaulting to DefaultMediaExecutor)
// and estimates its tempo, downbeat phase, and confidence in pure Go.
func DetectTrackBPM(ctx context.Context, audioPath string, ex MediaExecutor) (BPMResult, error) {
	if strings.TrimSpace(audioPath) == "" {
		return BPMResult{}, errors.New("audio path is required for BPM detection")
	}
	ex = execOrDefault(ex)
	r, waitFn, err := ex.ExtractPCM(ctx, audioPath, 0, bpmMaxAnalyzeSeconds)
	if err != nil {
		return BPMResult{}, fmt.Errorf("extract PCM for BPM detection: %w", err)
	}
	res, detectErr := DetectBPMFromPCM(r, vizSampleRate)
	_ = r.Close()
	var waitErr error
	if waitFn != nil {
		waitErr = waitFn()
	}
	if detectErr != nil {
		return BPMResult{}, detectErr
	}
	if waitErr != nil && !errors.Is(waitErr, context.Canceled) {
		return BPMResult{}, waitErr
	}
	return res, nil
}

// DetectBPMFromPCM analyzes a stream of stereo f32le PCM samples at sampleRate (typically 48000 Hz)
// using spectral-flux onset detection over bass and transient bands plus autocorrelation in [60, 160] BPM.
func DetectBPMFromPCM(r io.Reader, sampleRate int) (BPMResult, error) {
	if r == nil {
		return BPMResult{}, errors.New("PCM reader is nil")
	}
	if sampleRate <= 0 {
		sampleRate = vizSampleRate
	}
	hop := sampleRate / bpmAnalysisFPS
	if hop < 64 {
		hop = 64
	}
	actualFPS := float64(sampleRate) / float64(hop)

	analyzer := newAudioAnalyzer()
	rawBuf := make([]byte, hop*8)
	bufL := make([]float32, hop)
	bufR := make([]float32, hop)

	var prevFreq [vizFreqBands]float64
	var rawFlux []float64
	maxFrames := int(math.Ceil(bpmMaxAnalyzeSeconds * actualFPS))

	for frameIdx := 0; frameIdx < maxFrames; frameIdx++ {
		n, err := readStereoF32Frame(r, rawBuf, bufL, bufR, hop)
		if n > 0 {
			af := analyzer.Analyze(bufL[:n], bufR[:n], frameIdx, int(math.Round(actualFPS)))
			if frameIdx > 0 {
				var bassFlux, hiFlux float64
				// Bass/kick bands (0..18: ~30-250 Hz) + snare/hat transient bands (36..52: ~2-6 kHz).
				for b := 0; b <= 18 && b < vizFreqBands; b++ {
					if d := af.Freq[b] - prevFreq[b]; d > 0 {
						bassFlux += d
					}
				}
				for b := 36; b <= 52 && b < vizFreqBands; b++ {
					if d := af.Freq[b] - prevFreq[b]; d > 0 {
						hiFlux += d
					}
				}
				rawFlux = append(rawFlux, 0.70*(bassFlux/19.0)+0.30*(hiFlux/17.0))
			}
			prevFreq = af.Freq
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return BPMResult{}, fmt.Errorf("read PCM for BPM detection: %w", err)
		}
	}

	return estimateBPMFromOnsets(rawFlux, actualFPS), nil
}

func estimateBPMFromOnsets(rawFlux []float64, fps float64) BPMResult {
	minFrames := int(math.Ceil(2.5 * fps))
	if len(rawFlux) < minFrames || fps <= 0 {
		return BPMResult{}
	}

	// Adaptive local mean subtraction + half-wave rectification to isolate crisp percussive onsets.
	n := len(rawFlux)
	onset := make([]float64, n)
	const halfWin = 7
	var sumOnset, maxOnset float64
	for i := 0; i < n; i++ {
		lo := max(0, i-halfWin)
		hi := min(n-1, i+halfWin)
		var localSum float64
		for j := lo; j <= hi; j++ {
			localSum += rawFlux[j]
		}
		localMean := localSum / float64(hi-lo+1)
		v := rawFlux[i] - localMean*1.05
		if v < 0 {
			v = 0
		}
		onset[i] = v
		sumOnset += v
		if v > maxOnset {
			maxOnset = v
		}
	}

	// Flat/silent/ambient audio has negligible onset transients.
	if maxOnset < 0.008 || sumOnset <= 1e-6 {
		return BPMResult{}
	}
	meanOnset := sumOnset / float64(n)
	var energy float64
	for _, v := range onset {
		energy += v * v
	}
	if energy <= 1e-9 {
		return BPMResult{}
	}

	lagMin := int(math.Floor(60.0 * fps / bpmMaxTempo))
	lagMax := int(math.Ceil(60.0 * fps / bpmMinTempo))
	if lagMin < 4 {
		lagMin = 4
	}
	if lagMax >= n-2 {
		lagMax = n - 3
	}
	if lagMax <= lagMin {
		return BPMResult{}
	}

	numLags := lagMax - lagMin + 1
	ac := make([]float64, numLags)
	weighted := make([]float64, numLags)
	sortedAC := make([]float64, numLags)

	bestIdx := 0
	bestWeighted := -1.0
	for i := 0; i < numLags; i++ {
		lag := lagMin + i
		var dot float64
		limit := n - lag
		for j := 0; j < limit; j++ {
			dot += onset[j] * onset[j+lag]
		}
		// Normalize by overlapping energy so longer lags aren't unfairly penalized.
		norm := dot / (energy * (float64(limit) / float64(n)))
		ac[i] = norm
		sortedAC[i] = norm

		// Mild log-Gaussian tempo prior centered around 105 BPM to discourage octave aliasing.
		candBPM := 60.0 * fps / float64(lag)
		logDist := math.Log2(candBPM / 105.0)
		prior := 0.85 + 0.15*math.Exp(-(logDist*logDist)/(2.0*0.65*0.65))
		w := norm * prior
		weighted[i] = w
		if w > bestWeighted {
			bestWeighted = w
			bestIdx = i
		}
	}

	// Parabolic interpolation around bestIdx for sub-frame BPM precision.
	refinedLag := float64(lagMin + bestIdx)
	if bestIdx > 0 && bestIdx < numLags-1 {
		y0, y1, y2 := ac[bestIdx-1], ac[bestIdx], ac[bestIdx+1]
		if denom := y0 - 2*y1 + y2; math.Abs(denom) > 1e-9 {
			delta := 0.5 * (y0 - y2) / denom
			if delta > -0.5 && delta < 0.5 {
				refinedLag += delta
			}
		}
	}

	bpm := 60.0 * fps / refinedLag
	bpm = math.Round(bpm*10) / 10

	// Confidence combines raw normalized autocorrelation peak with peak-over-median prominence
	// and onset spikiness (crest factor), rejecting flat tones and unpitched ambient noise.
	sort.Float64s(sortedAC)
	medianAC := sortedAC[numLags/2]
	peakAC := ac[bestIdx]
	prominence := 0.0
	if peakAC > medianAC {
		prominence = clamp01((peakAC - medianAC) / (peakAC + 0.05))
	}
	crest := clamp01((maxOnset/(meanOnset+1e-6) - 2.0) / 8.0)
	confidence := clamp01(peakAC*1.6*prominence*0.75 + crest*peakAC*0.45)
	confidence = math.Round(confidence*1000) / 1000

	// Estimate beat-phase offset in [0, beatPeriodSec) by folding onset energy modulo single-beat period.
	// Note: this captures sub-beat phase rather than bar-level (1-of-4) downbeat position.
	period := int(math.Round(refinedLag))
	downbeatSec := 0.0
	if period > 0 {
		phaseSum := make([]float64, period)
		for i, v := range onset {
			phaseSum[i%period] += v
		}
		bestPhase := 0
		bestPhaseVal := -1.0
		for p, v := range phaseSum {
			if v > bestPhaseVal {
				bestPhaseVal = v
				bestPhase = p
			}
		}
		downbeatSec = math.Round((float64(bestPhase)/fps)*1000) / 1000
	}

	return BPMResult{
		BPM:            bpm,
		DownbeatSec:    downbeatSec,
		Confidence:     confidence,
		HighConfidence: confidence >= bpmHighConfidenceMin,
	}
}

// SnapLoopDuration chooses a power-of-2 musical beat count (4, 8, 16, or 32 beats) whose duration
// falls cleanly inside [minSec, maxSec] (defaulting to [3.0, 10.0]s), returning the beat count
// and rounded duration in seconds.
func SnapLoopDuration(bpm, minSec, maxSec float64) (int, float64) {
	if math.IsNaN(minSec) || math.IsInf(minSec, 0) || minSec <= 0 {
		minSec = bpmDefaultMinLoopSec
	}
	if math.IsNaN(maxSec) || math.IsInf(maxSec, 0) || maxSec < minSec {
		maxSec = max(bpmDefaultMaxLoopSec, minSec)
	}
	if math.IsNaN(bpm) || math.IsInf(bpm, 0) || bpm <= 0 {
		fallback := clampFloat(bpmDefaultFallbackSec, minSec, maxSec)
		return 0, math.Round(fallback*100) / 100
	}

	beatSec := 60.0 / bpm
	targetMid := clampFloat(DefaultLoopDurationSec, minSec, maxSec)
	candidates := []int{8, 4, 16, 32}

	bestBeats := 0
	bestDur := 0.0
	bestDist := math.MaxFloat64
	for _, b := range candidates {
		dur := float64(b) * beatSec
		if dur >= minSec-1e-6 && dur <= maxSec+1e-6 {
			dist := math.Abs(dur - targetMid)
			// Prefer 8-beat (2-bar) loops slightly over non-power-of-two counts when close.
			if b == 8 {
				dist *= 0.85
			}
			if dist < bestDist {
				bestDist = dist
				bestBeats = b
				bestDur = dur
			}
		}
	}
	if bestBeats > 0 {
		return bestBeats, math.Round(bestDur*100) / 100
	}

	// Fallback if tempo is extreme: pick nearest power-of-2 beat count and clamp.
	bestBeats = 8
	bestDist = math.MaxFloat64
	for _, b := range []int{4, 8, 16, 32} {
		dur := float64(b) * beatSec
		dist := math.Abs(dur - targetMid)
		if dist < bestDist {
			bestDist = dist
			bestBeats = b
			bestDur = clampFloat(dur, minSec, maxSec)
		}
	}
	return bestBeats, math.Round(bestDur*100) / 100
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
