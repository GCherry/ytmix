package render

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	// MinCalibratedSpeed is the lowest observed realtime speed multiplier retained in calibration.
	// Set to 0.02x so heavy 1440p/4K segmented renders (e.g. 0.05x–0.3x realtime) are recorded.
	MinCalibratedSpeed = 0.02
	// MaxCalibratedSpeed is the highest observed realtime speed multiplier retained in calibration.
	MaxCalibratedSpeed = 5000.0
)

// CalibrationEntry stores an exponentially smoothed observed FFmpeg speed multiplier
// for a single pipeline stage or Rendering Path bucket.
type CalibrationEntry struct {
	Speed     float64   `json:"speed"`
	Samples   int       `json:"samples"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func normalizeResolution(res string) string {
	if spec, ok := LookupResolution(res); ok {
		return spec.ID
	}
	return Resolution1080p
}

// CalibrationKey builds a canonical lookup key for Step 5 video render calibration.
// For PathD, bucket is normalized as a resolution preset (1080p/1440p/4k);
// for PathC, bucket preserves distinct fps tiers ("2fps" / "10fps").
func CalibrationKey(pathKind Path, encoderName, bucket string) string {
	enc := strings.TrimSpace(encoderName)
	if enc == "" {
		enc = "libx264"
	}
	b := strings.TrimSpace(bucket)
	switch pathKind {
	case PathD:
		b = normalizeResolution(b)
	case PathC:
		if b == "" {
			b = "2fps"
		}
	default:
		b = Resolution1080p
	}
	return fmt.Sprintf("%s|%s|%s", pathKind, enc, b)
}

// PathDCalibrationKey builds a preset- and glow-isolated calibration key for Path D Auto Visualizer
// so distinct Pure-Go presets do not poison each other's throughput EMA.
func PathDCalibrationKey(encoderName, preset string, glow bool, resolution string) string {
	enc := strings.TrimSpace(encoderName)
	if enc == "" {
		enc = "libx264"
	}
	res := normalizeResolution(resolution)
	p := strings.ToLower(strings.TrimSpace(preset))
	if p == "" {
		p = DefaultVisualizerPreset
	}
	if p == "black" || strings.HasPrefix(enc, "black-") {
		return CalibrationKey(PathD, enc, res)
	}
	glowTag := "glow=off"
	if glow {
		glowTag = "glow=on"
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s", PathD, enc, res, p, glowTag)
}

// SegmentedCalibrationKey builds a canonical calibration key for Engine Option A segmented renders.
func SegmentedCalibrationKey(encoderName, bucket string) string {
	enc := strings.TrimSpace(encoderName)
	if enc == "" {
		enc = "libx264"
	}
	b := strings.TrimSpace(bucket)
	if b == "" {
		b = Resolution1080p
	}
	return fmt.Sprintf("Segmented|%s|%s", enc, b)
}

// SegmentedCalibrationBucket returns the canonical calibration bucket string for a segmented Mix
// without Art Card compositing isolation.
func SegmentedCalibrationBucket(layer0 Layer0Spec, uniformFPS int) string {
	return SegmentedCalibrationBucketForSegments(layer0, uniformFPS, false)
}

// SegmentedCalibrationBucketForSegments returns the canonical calibration bucket string for a
// segmented Mix, isolating Art Card (format=gbrp full-frame overlay) runs on 30fps pipelines so
// backdrop-only runs do not poison Art Card calibration.
func SegmentedCalibrationBucketForSegments(layer0 Layer0Spec, uniformFPS int, hasArtCard bool) string {
	l0Mode := normalizeLayer0Mode(layer0.Mode)
	res := Resolution1080p
	if l0Mode == Layer0Visualizer || l0Mode == Layer0Black {
		res = normalizeResolution(layer0.Visualizer.Resolution)
	}
	cardSuffix := ""
	if hasArtCard && uniformFPS > 10 {
		cardSuffix = "-card"
	}
	switch {
	case uniformFPS <= 2:
		return "still-2fps"
	case uniformFPS <= 10:
		return "still-10fps"
	case l0Mode == Layer0Visualizer && !strings.EqualFold(strings.TrimSpace(layer0.Visualizer.Preset), "black"):
		p := strings.ToLower(strings.TrimSpace(layer0.Visualizer.Preset))
		if p == "" {
			p = DefaultVisualizerPreset
		}
		glowTag := "glow=off"
		if layer0.Visualizer.Glow {
			glowTag = "glow=on"
		}
		return fmt.Sprintf("viz-%s-%s-%s%s", res, p, glowTag, cardSuffix)
	default:
		return "video-" + res + cardSuffix
	}
}

// AudioCalibrationKey returns the canonical lookup key for Step 2 audio substages.
func AudioCalibrationKey(substage string) string {
	return "audio|" + strings.TrimSpace(substage)
}

// BackgroundEstimateInput carries probed Background Visual metrics needed for estimation.
type BackgroundEstimateInput struct {
	DurationSec float64
	FPS         float64
	Width       int
	Height      int
	CodecName   string
	PixFmt      string
}

// SegmentEstimateInput describes one Track segment's visual mode and duration for segmented Mix estimation.
type SegmentEstimateInput struct {
	SlotDurationSec float64
	LayerMode       TrackLayerMode
	MediaKind       BackgroundKind
	OverlayTitles   bool
	MediaFPS        float64
	MediaWidth      int
	MediaHeight     int
	BeatReactive    bool
	HasReactiveViz  bool
	Visualizer      *VisualizerConfig
}

// EstimateInput describes the full Mix configuration for pre-render duration estimation.
type EstimateInput struct {
	Path           Path
	EncoderName    string
	MixDurationSec float64
	TotalAudioSec  float64
	TrackCount     int
	Normalize      bool
	Crossfade      float64
	OverlayTitles  bool
	Visualizer     VisualizerConfig
	CPUCores       int
	BG             BackgroundEstimateInput
	Segmented      bool
	Layer0         Layer0Spec
	Segments       []SegmentEstimateInput
}

// StageWeights captures the normalized share of overall pipeline wall time across Steps 2 and 5.
type StageWeights struct {
	Audio        float64 `json:"audio"`
	Video        float64 `json:"video"`
	PathANormSub float64 `json:"pathANormSub,omitempty"`
}

// MixEstimate summarizes predicted wall-clock seconds, confidence bounds, stage weights, and loop context.
type MixEstimate struct {
	Path             Path         `json:"renderingPath"`
	Segmented        bool         `json:"segmented,omitempty"`
	EncoderName      string       `json:"encoder"`
	MixDurationSec   float64      `json:"mixDurationSec"`
	TotalAudioSec    float64      `json:"-"`
	AudioSec         float64      `json:"audioSec"`
	NormalizeSec     float64      `json:"normalizeSec"`
	MergeSec         float64      `json:"mergeSec"`
	VideoSec         float64      `json:"videoSec"`
	VideoWorkSec     float64      `json:"-"`
	PathANormSec     float64      `json:"pathANormSec,omitempty"`
	PathANormWorkSec float64      `json:"-"`
	PathAMuxSec      float64      `json:"pathAMuxSec,omitempty"`
	PointSec         float64      `json:"pointSec"`
	LowSec           float64      `json:"lowSec"`
	HighSec          float64      `json:"highSec"`
	LoopDurationSec  float64      `json:"loopDurationSec,omitempty"`
	LoopFPS          float64      `json:"loopFPS,omitempty"`
	LoopCycles       int          `json:"loopCycles,omitempty"`
	Calibrated       bool         `json:"calibrated"`
	Weights          StageWeights `json:"weights"`
}

func cpuScaleFactor(cores int) float64 {
	if cores <= 0 {
		cores = 4
	}
	if cores > 32 {
		cores = 32
	}
	return math.Pow(float64(cores)/8.0, 0.65)
}

func blendSingleSampleSpeed(observed, prior float64) float64 {
	if prior <= 0 {
		return observed
	}
	// Log-space (geometric) blend weighted 80% toward the observed speed so sub-1.0x renders
	// converge rapidly instead of being dragged toward a fast hardware prior by linear averaging.
	return math.Pow(observed, 0.80) * math.Pow(prior, 0.20)
}

func lookupCalibratedSpeed(cal map[string]CalibrationEntry, key string, fallback float64) (speed float64, calibrated bool) {
	if cal != nil {
		if entry, ok := cal[key]; ok && entry.Speed >= MinCalibratedSpeed && entry.Speed <= MaxCalibratedSpeed && entry.Samples > 0 {
			if entry.Samples >= 2 {
				return entry.Speed, true
			}
			return blendSingleSampleSpeed(entry.Speed, fallback), false
		}
	}
	return fallback, false
}

func lookupFirstCalibratedSpeed(cal map[string]CalibrationEntry, keys []string, fallback float64) (speed float64, calibrated bool) {
	for _, k := range keys {
		if cal == nil || strings.TrimSpace(k) == "" {
			continue
		}
		if entry, ok := cal[k]; ok && entry.Speed >= MinCalibratedSpeed && entry.Speed <= MaxCalibratedSpeed && entry.Samples > 0 {
			if entry.Samples >= 2 {
				return entry.Speed, true
			}
			return blendSingleSampleSpeed(entry.Speed, fallback), false
		}
	}
	return fallback, false
}

func clampSpeed(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func resolutionMultiplier(res string) float64 {
	switch normalizeResolution(res) {
	case Resolution4K:
		return 3.6
	case Resolution1440p:
		return 1.85
	default:
		return 1.0
	}
}

func isHeavyVisualizerPreset(preset string) bool {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "3dscope", "spectrogram", "cqt":
		return true
	default:
		return false
	}
}

func visualizerComplexity(cfg VisualizerConfig) float64 {
	preset := strings.ToLower(strings.TrimSpace(cfg.Preset))
	if preset == "" {
		preset = DefaultVisualizerPreset
	}
	mult := 1.0
	switch preset {
	case "night-line", "histogram":
		mult = 0.88
	case "phase", "vu":
		mult = 0.95
	case "ember", "night-fog", "lunar-halo", "radial":
		mult = 1.25
	case "cqt":
		mult = 1.35
	case "3dscope", "spectrogram":
		mult = 2.40
	}
	if cfg.Glow && preset != "black" {
		mult *= 1.12
	}
	return mult
}

func pathBPriorSpeed(enc string, fCPU float64) float64 {
	if enc == "h264_nvenc" || enc == "h264_videotoolbox" {
		// Decode + libass subtitles= remain CPU-bound even with hardware encode.
		return clampSpeed(15.0*fCPU, 5.0, 32.0)
	}
	return clampSpeed(12.0*fCPU, 3.0, 32.0)
}

func pathDPriorSpeed(enc string, fCPU float64) float64 {
	if enc == "h264_nvenc" || enc == "h264_videotoolbox" {
		// Pure-Go frame generation + rgba->yuv420p swscale + subtitles= scale with CPU cores.
		return clampSpeed(13.5*fCPU, 4.5, 28.0)
	}
	return clampSpeed(11.0*fCPU, 3.0, 30.0)
}

func segmentedVizPriorSpeed(enc string, fCPU float64) float64 {
	if enc == "h264_nvenc" || enc == "h264_videotoolbox" {
		// Segmented Auto Visualizer pipes raw RGBA (or runs FFmpeg filtergraphs) per segment
		// with per-segment post filters and multi-worker contention.
		return clampSpeed(4.5*fCPU, 1.5, 10.0)
	}
	return clampSpeed(3.2*fCPU, 1.0, 8.0)
}

func artCardCompositeMultiplier(segUsesReactiveViz, segUsesVideo bool, res string) float64 {
	if segUsesReactiveViz {
		switch normalizeResolution(res) {
		case Resolution4K:
			return 3.50
		case Resolution1440p:
			return 2.80
		default:
			return 2.20
		}
	}
	if segUsesVideo {
		return 1.65
	}
	return 1.25
}

func segmentSpecsFromEstimateInput(in EstimateInput) []TrackSegmentSpec {
	if len(in.Segments) == 0 {
		return []TrackSegmentSpec{{
			SlotDuration:  in.MixDurationSec,
			LayerMode:     LayerBackdrop,
			OverlayTitles: in.OverlayTitles,
		}}
	}
	specs := make([]TrackSegmentSpec, len(in.Segments))
	for i, seg := range in.Segments {
		viz := seg.Visualizer
		if viz == nil && seg.HasReactiveViz {
			defaultViz := VisualizerConfig{Preset: DefaultVisualizerPreset}
			viz = &defaultViz
		}
		specs[i] = TrackSegmentSpec{
			SlotDuration:  seg.SlotDurationSec,
			LayerMode:     seg.LayerMode,
			MediaKind:     seg.MediaKind,
			OverlayTitles: seg.OverlayTitles,
			BeatReactive:  seg.BeatReactive,
			Visualizer:    viz,
		}
	}
	return specs
}

// ResolveSegmentedEstimateFPS computes the uniform segmented render FPS for an EstimateInput
// using the single ResolveSegmentedFPS implementation shared with RenderSegmented.
func ResolveSegmentedEstimateFPS(in EstimateInput) int {
	return ResolveSegmentedFPS(SegmentedRenderOptions{
		Layer0:   in.Layer0,
		Segments: segmentSpecsFromEstimateInput(in),
	})
}

// EstimateUsesReactiveVisualizer reports whether Layer 0 or any segment in an EstimateInput
// renders an audio-reactive Auto Visualizer preset.
func EstimateUsesReactiveVisualizer(in EstimateInput) bool {
	return SegmentedUsesReactiveVisualizer(in.Layer0, segmentSpecsFromEstimateInput(in))
}

func estimateWorkerCount(cpuCores int) int {
	if cpuCores <= 0 {
		cpuCores = 4
	}
	return min(max(cpuCores/2, 1), 4)
}

func estimateSegmentedVideo(in EstimateInput, enc string, fCPU, mixDur float64, cal map[string]CalibrationEntry) (videoSec, videoWorkSec float64, calibrated bool) {
	segments := in.Segments
	if len(segments) == 0 {
		segments = []SegmentEstimateInput{{
			SlotDurationSec: mixDur,
			LayerMode:       LayerBackdrop,
			OverlayTitles:   in.OverlayTitles,
		}}
	}

	uniformFPS := ResolveSegmentedEstimateFPS(in)
	l0Mode := normalizeLayer0Mode(in.Layer0.Mode)
	res := Resolution1080p
	if l0Mode == Layer0Visualizer || l0Mode == Layer0Black {
		res = normalizeResolution(in.Layer0.Visualizer.Resolution)
	}
	vizCfg := in.Layer0.Visualizer
	if strings.TrimSpace(vizCfg.Preset) == "" {
		vizCfg.Preset = DefaultVisualizerPreset
	}
	l0VizPreset := strings.ToLower(strings.TrimSpace(vizCfg.Preset))
	l0BGKind := resolveMediaKind(in.Layer0.BGPath, in.Layer0.BGKind)
	l0IsVideo := (l0Mode == Layer0Media && l0BGKind == BackgroundKindVideo) || in.Layer0.BeatReactive
	l0IsReactiveViz := l0Mode == Layer0Visualizer && isReactiveVisualizerConfig(&in.Layer0.Visualizer)

	hasArtCard := false
	hasReactiveVizSeg := false
	for _, seg := range segments {
		if seg.SlotDurationSec <= 0 {
			continue
		}
		mode, err := ValidateTrackLayerMode(seg.LayerMode)
		if err != nil {
			mode = LayerBackdrop
		}
		if mode == LayerArtCard {
			hasArtCard = true
		}
		segHasReactiveViz := seg.HasReactiveViz || isReactiveVisualizerConfig(seg.Visualizer)
		if segHasReactiveViz || ((mode == LayerArtCard || mode == LayerBackdrop) && l0IsReactiveViz) {
			hasReactiveVizSeg = true
		}
	}

	segCalKey := SegmentedCalibrationKey(enc, SegmentedCalibrationBucketForSegments(in.Layer0, uniformFPS, hasArtCard))

	type segJob struct {
		estSec float64
		work   float64
	}
	jobs := make([]segJob, 0, len(segments))
	var totalSegDur float64
	allCalibrated := true

	for _, seg := range segments {
		dur := math.Max(0, seg.SlotDurationSec)
		if dur == 0 {
			continue
		}
		totalSegDur += dur

		mode, err := ValidateTrackLayerMode(seg.LayerMode)
		if err != nil {
			mode = LayerBackdrop
		}
		usesLayer0 := mode == LayerArtCard || mode == LayerBackdrop
		segHasReactiveViz := seg.HasReactiveViz || isReactiveVisualizerConfig(seg.Visualizer)
		segUsesReactiveViz := segHasReactiveViz || (usesLayer0 && l0IsReactiveViz)
		segUsesVideo := ((mode == LayerFullscreen || mode == LayerArtCard) && seg.MediaKind == BackgroundKindVideo) || (usesLayer0 && l0IsVideo)
		cardCompositeMult := 1.0
		if mode == LayerArtCard {
			cardCompositeMult = artCardCompositeMultiplier(segUsesReactiveViz, segUsesVideo, res)
		}

		var segWork, segSpeed float64
		var segCal bool

		switch {
		case segUsesReactiveViz:
			segVizCfg := vizCfg
			if seg.Visualizer != nil {
				segVizCfg = *seg.Visualizer
			}
			priorSegViz := segmentedVizPriorSpeed(enc, fCPU)
			segWork = dur * resolutionMultiplier(res) * visualizerComplexity(segVizCfg) * cardCompositeMult
			// Never fall back to single-pass PathDCalibrationKey: segmented renders pay per-segment
			// piping/filtergraph, Art Card gbrp overlay, and multi-worker contention overhead.
			segSpeed, segCal = lookupCalibratedSpeed(cal, segCalKey, priorSegViz)

		case segUsesVideo:
			priorB := pathBPriorSpeed(enc, fCPU)
			srcFPS := seg.MediaFPS
			srcPixels := seg.MediaWidth * seg.MediaHeight
			if usesLayer0 && l0IsVideo {
				if in.BG.FPS > srcFPS {
					srcFPS = in.BG.FPS
				}
				if bgPixels := in.BG.Width * in.BG.Height; bgPixels > srcPixels {
					srcPixels = bgPixels
				}
			}
			fpsScale := float64(uniformFPS) / 30.0
			if srcFPS > 30.0 {
				fpsScale = srcFPS / 30.0
			}
			resMult := 1.0
			if srcPixels >= 3840*2160 {
				resMult = 1.35
			} else if srcPixels >= 2560*1440 {
				resMult = 1.18
			}
			segWork = dur * fpsScale * resMult * cardCompositeMult
			segSpeed, segCal = lookupFirstCalibratedSpeed(cal, []string{
				segCalKey,
				CalibrationKey(PathB, enc, res),
			}, priorB)

		case uniformFPS == 30:
			// Static image or black encoded at uniform 30fps because another segment uses video/visualizer.
			prior30 := clampSpeed(30.0*fCPU, 8.0, 80.0)
			if enc == "h264_nvenc" || enc == "h264_videotoolbox" {
				prior30 = clampSpeed(34.0*fCPU, 10.0, 80.0)
			}
			segWork = dur * resolutionMultiplier(res) * cardCompositeMult
			segSpeed, segCal = lookupFirstCalibratedSpeed(cal, []string{
				segCalKey,
				CalibrationKey(PathB, enc, res),
			}, prior30)

		case uniformFPS == 10:
			priorC := clampSpeed(36.0*fCPU, 10.0, 90.0)
			segWork = dur * math.Sqrt(resolutionMultiplier(res)) * cardCompositeMult
			segSpeed, segCal = lookupFirstCalibratedSpeed(cal, []string{
				segCalKey,
				CalibrationKey(PathC, "libx264", "10fps"),
			}, priorC)

		default:
			priorC := clampSpeed(95.0*fCPU, 25.0, 220.0)
			segWork = dur * math.Sqrt(resolutionMultiplier(res)) * cardCompositeMult
			segSpeed, segCal = lookupFirstCalibratedSpeed(cal, []string{
				segCalKey,
				CalibrationKey(PathC, "libx264", "2fps"),
			}, priorC)
		}

		jobs = append(jobs, segJob{
			estSec: 0.08 + segWork/segSpeed,
			work:   segWork,
		})
		if !segCal {
			allCalibrated = false
		}
	}

	if totalSegDur <= 0 || len(jobs) == 0 {
		allCalibrated = false
	} else {
		// Greedy Longest-Processing-Time (LPT) scheduling across active parallel FFmpeg workers
		// plus workload-aware contention for shared CPU, memory bandwidth, and encoder saturation.
		workers := min(estimateWorkerCount(in.CPUCores), len(jobs))
		sort.Slice(jobs, func(i, j int) bool {
			return jobs[i].estSec > jobs[j].estSec
		})
		workerTimes := make([]float64, workers)
		workerWorks := make([]float64, workers)
		for _, j := range jobs {
			minIdx := 0
			for w := 1; w < workers; w++ {
				if workerTimes[w] < workerTimes[minIdx] {
					minIdx = w
				}
			}
			workerTimes[minIdx] += j.estSec
			workerWorks[minIdx] += j.work
		}
		maxIdx := 0
		for w := 1; w < workers; w++ {
			if workerTimes[w] > workerTimes[maxIdx] {
				maxIdx = w
			}
		}
		contentionStep := 0.12
		if uniformFPS > 10 {
			switch {
			case hasReactiveVizSeg && (hasArtCard || res != Resolution1080p || isHeavyVisualizerPreset(l0VizPreset)):
				contentionStep = 0.45
			case hasReactiveVizSeg:
				contentionStep = 0.22
			default:
				contentionStep = 0.25
			}
		}
		contention := 1.0 + contentionStep*float64(workers-1)
		videoSec = workerTimes[maxIdx] * contention
		videoWorkSec = workerWorks[maxIdx] * contention
	}

	// Stream-copy concat mux with merged_audio.m4a.
	concatSpeed, _ := lookupCalibratedSpeed(cal, CalibrationKey(PathA, "mux", Resolution1080p), 500.0)
	videoSec += 0.15 + max(mixDur, totalSegDur)/concatSpeed
	return videoSec, videoWorkSec, allCalibrated
}

// EstimateMix computes a pre-render wall-time breakdown and confidence range across Step 2 and Step 5.
func EstimateMix(in EstimateInput, cal map[string]CalibrationEntry) MixEstimate {
	mixDur := math.Max(0, in.MixDurationSec)
	rawAudio := math.Max(mixDur, in.TotalAudioSec)
	trackCount := max(1, in.TrackCount)
	fCPU := cpuScaleFactor(in.CPUCores)

	enc := strings.TrimSpace(in.EncoderName)
	if enc == "" {
		enc = "libx264"
	}

	var normSec float64
	if in.Normalize {
		priorNorm := clampSpeed(45.0*fCPU, 15.0, 120.0)
		normSpeed, _ := lookupCalibratedSpeed(cal, AudioCalibrationKey("loudnorm"), priorNorm)
		normSec = float64(trackCount)*0.12 + rawAudio/normSpeed
	}

	mergeKey := "concat"
	priorMerge := clampSpeed(28.0*fCPU, 10.0, 80.0)
	if in.Crossfade > 0 && trackCount > 1 {
		mergeKey = "acrossfade"
		priorMerge = clampSpeed(24.0*fCPU, 8.0, 75.0)
		if trackCount > 12 {
			priorMerge *= math.Max(0.65, 1.0-float64(trackCount-12)*0.01)
		}
	}
	mergeSpeed, _ := lookupCalibratedSpeed(cal, AudioCalibrationKey(mergeKey), priorMerge)
	mergeSec := 0.25 + mixDur/mergeSpeed
	audioSec := normSec + mergeSec

	var loopFPS, loopDur float64
	var loopCycles int
	if !in.Segmented {
		loopFPS = in.BG.FPS
		if (in.Path == PathA || in.Path == PathB) && loopFPS <= 0 {
			loopFPS = 30.0
		}
		loopDur = in.BG.DurationSec
		if (in.Path == PathA || in.Path == PathB) && loopDur > 0 && mixDur > 0 {
			loopCycles = int(math.Ceil(mixDur / loopDur))
		}
	}

	var videoSec, videoWorkSec, pathANormSec, pathANormWorkSec, pathAMuxSec float64
	var videoCalibrated bool

	if in.Segmented {
		videoSec, videoWorkSec, videoCalibrated = estimateSegmentedVideo(in, enc, fCPU, mixDur, cal)
	} else {
		switch in.Path {
		case PathA:
			effectiveLoop := loopDur
			unknownLoopDur := effectiveLoop <= 0
			if unknownLoopDur {
				effectiveLoop = 10.0
			}
			decodePenalty := 1.0
			if in.BG.Width*in.BG.Height >= 3840*2160 {
				decodePenalty = 1.45
			}
			normWork := effectiveLoop * math.Pow(loopFPS/30.0, 0.5) * decodePenalty
			if !unknownLoopDur {
				pathANormWorkSec = normWork
			}
			priorNormLoop := clampSpeed(7.5*fCPU, 2.5, 20.0)
			normLoopSpeed, calNorm := lookupCalibratedSpeed(cal, CalibrationKey(PathA, "norm_loop", Resolution1080p), priorNormLoop)
			pathANormSec = 0.20 + normWork/normLoopSpeed

			priorMux := 500.0
			muxSpeed, calMux := lookupCalibratedSpeed(cal, CalibrationKey(PathA, "mux", Resolution1080p), priorMux)
			pathAMuxSec = 0.15 + mixDur/muxSpeed
			videoSec = pathANormSec + pathAMuxSec
			videoWorkSec = mixDur
			videoCalibrated = calNorm && calMux && !unknownLoopDur
		case PathB:
			priorB := pathBPriorSpeed(enc, fCPU)
			videoWorkSec = mixDur * (loopFPS / 30.0)
			speedB, calB := lookupCalibratedSpeed(cal, CalibrationKey(PathB, enc, Resolution1080p), priorB)
			videoSec = 0.30 + videoWorkSec/speedB
			videoCalibrated = calB
		case PathC:
			priorC := clampSpeed(95.0*fCPU, 25.0, 220.0)
			resTag := "2fps"
			if in.OverlayTitles {
				priorC = clampSpeed(36.0*fCPU, 10.0, 90.0)
				resTag = "10fps"
			}
			videoWorkSec = mixDur
			speedC, calC := lookupCalibratedSpeed(cal, CalibrationKey(PathC, "libx264", resTag), priorC)
			videoSec = 0.25 + videoWorkSec/speedC
			videoCalibrated = calC
		case PathD:
			preset := strings.ToLower(strings.TrimSpace(in.Visualizer.Preset))
			if preset == "" {
				preset = DefaultVisualizerPreset
			}
			res := normalizeResolution(in.Visualizer.Resolution)
			if preset == "black" {
				priorBlack := clampSpeed(140.0*fCPU, 40.0, 300.0)
				blackEncKey := "black-2fps"
				if in.OverlayTitles {
					priorBlack = clampSpeed(45.0*fCPU, 15.0, 120.0)
					blackEncKey = "black-10fps"
				}
				videoWorkSec = mixDur * math.Sqrt(resolutionMultiplier(res))
				speedBlack, calBlack := lookupCalibratedSpeed(cal, CalibrationKey(PathD, blackEncKey, res), priorBlack)
				videoSec = 0.25 + videoWorkSec/speedBlack
				videoCalibrated = calBlack
			} else {
				priorD := pathDPriorSpeed(enc, fCPU)
				videoWorkSec = mixDur * resolutionMultiplier(res) * visualizerComplexity(in.Visualizer)
				speedD, calD := lookupCalibratedSpeed(cal, PathDCalibrationKey(enc, preset, in.Visualizer.Glow, res), priorD)
				videoSec = 0.35 + videoWorkSec/speedD
				videoCalibrated = calD
			}
		}
	}

	overheadSec := 0.20 + float64(trackCount)*0.02
	pointSec := audioSec + videoSec + overheadSec

	lowMult, highMult := 0.70, 1.45
	if videoCalibrated {
		lowMult, highMult = 0.85, 1.20
	}
	lowSec := math.Max(0.5, pointSec*lowMult)
	highSec := math.Max(lowSec+1.0, pointSec*highMult)

	denom := audioSec + videoSec
	weights := StageWeights{Audio: 0.20, Video: 0.80}
	if denom > 0 {
		weights.Audio = audioSec / denom
		weights.Video = videoSec / denom
	}
	if !in.Segmented && in.Path == PathA && videoSec > 0 {
		weights.PathANormSub = clampSpeed(pathANormSec/videoSec, 0.06, 0.94)
	}

	return MixEstimate{
		Path:             in.Path,
		Segmented:        in.Segmented,
		EncoderName:      enc,
		MixDurationSec:   mixDur,
		TotalAudioSec:    rawAudio,
		AudioSec:         audioSec,
		NormalizeSec:     normSec,
		MergeSec:         mergeSec,
		VideoSec:         videoSec,
		VideoWorkSec:     videoWorkSec,
		PathANormSec:     pathANormSec,
		PathANormWorkSec: pathANormWorkSec,
		PathAMuxSec:      pathAMuxSec,
		PointSec:         pointSec,
		LowSec:           lowSec,
		HighSec:          highSec,
		LoopDurationSec:  loopDur,
		LoopFPS:          loopFPS,
		LoopCycles:       loopCycles,
		Calibrated:       videoCalibrated,
		Weights:          weights,
	}
}
