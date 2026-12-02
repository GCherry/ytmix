package mixer

import (
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/GCherry/ytmix/internal/render"
)

// EventKind classifies structured pipeline telemetry emitted by mixer.Run and mixer.RunWithTracks.
type EventKind string

const (
	EventStep     EventKind = "step"
	EventProgress EventKind = "progress"
	EventDone     EventKind = "done"
)

// TelemetryEvent describes a structured pipeline milestone, live render progress sample, or completion event.
type TelemetryEvent struct {
	Kind              EventKind
	Step              int
	TotalSteps        int
	Progress          int
	Message           string
	Detail            string
	Substage          string
	OutTimeSec        float64
	TotalDurationSec  float64
	Speed             string
	RemainingSec      float64
	EstimatedTotalSec float64
	Estimate          *render.MixEstimate
}

// TelemetrySink receives structured telemetry events during a Mix build.
type TelemetrySink func(TelemetryEvent)

func formatCompactDuration(sec float64) string {
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec <= 0 {
		return "0s"
	}
	total := int(math.Round(sec))
	if total <= 0 {
		return "0s"
	}
	if total < 60 {
		return fmt.Sprintf("%ds", total)
	}
	if total < 3600 {
		return fmt.Sprintf("%dm %02ds", total/60, total%60)
	}
	return fmt.Sprintf("%dh %02dm %02ds", total/3600, (total%3600)/60, total%60)
}

// FormatDurationRange formats an estimated [lowSec, highSec] confidence band into a compact range string.
func FormatDurationRange(lowSec, highSec float64) string {
	if math.IsNaN(lowSec) || math.IsInf(lowSec, 0) || lowSec < 0 {
		lowSec = 0
	}
	if math.IsNaN(highSec) || math.IsInf(highSec, 0) || highSec < lowSec {
		highSec = lowSec
	}
	lowStr := formatCompactDuration(lowSec)
	highStr := formatCompactDuration(highSec)
	if lowStr == highStr {
		return "~" + lowStr
	}
	return fmt.Sprintf("~%s – %s", lowStr, highStr)
}

// FormatEstimateSummary formats a concise single-line pre-render Mix duration summary.
func FormatEstimateSummary(est render.MixEstimate) string {
	enc := strings.TrimSpace(est.EncoderName)
	if enc == "" {
		enc = "libx264"
	}
	return fmt.Sprintf("Estimated Mix render time: %s (%s · %s · Audio ~%s, Video ~%s)",
		FormatDurationRange(est.LowSec, est.HighSec),
		est.Path,
		enc,
		formatCompactDuration(est.AudioSec),
		formatCompactDuration(est.VideoSec),
	)
}

// DescribeRenderingPath returns a human-readable label for a Rendering Path.
func DescribeRenderingPath(pathKind render.Path) string {
	switch pathKind {
	case render.PathA:
		return "Path A (Stream Copy Loop)"
	case render.PathB:
		return "Path B (Hardware-Accelerated Overlay Loop)"
	case render.PathC:
		return "Path C (Low-FPS Still Image)"
	case render.PathD:
		return "Path D (Auto Visualizer)"
	default:
		return string(pathKind)
	}
}

// FormatEstimateReport formats a multi-line dry-run breakdown for `ytmix --estimate`.
func FormatEstimateReport(plan MixPlan, trackCount int, est render.MixEstimate) string {
	cfg := plan.Config
	var b strings.Builder
	normStatus := "off"
	if cfg.Normalize {
		normStatus = "on"
	}

	b.WriteString("Mix Estimate (--estimate dry-run)\n")
	fmt.Fprintf(&b, "  Tracks:            %d, Mix duration %s (Loudness Normalization %s, Crossfade %.3gs)\n",
		trackCount, formatCompactDuration(est.MixDurationSec), normStatus, cfg.Crossfade)

	switch {
	case cfg.Segmented && strings.TrimSpace(cfg.BG) == "" && strings.EqualFold(strings.TrimSpace(cfg.Visualizer), "black"):
		b.WriteString("  Background Visual: Black (#000000) Mix Backdrop\n")
	case est.Path == render.PathA || est.Path == render.PathB:
		bgName := filepath.Base(strings.TrimSpace(cfg.BG))
		var metaParts []string
		if est.LoopDurationSec > 0 {
			metaParts = append(metaParts, fmt.Sprintf("%.1fs loop", est.LoopDurationSec))
		} else {
			metaParts = append(metaParts, "looping video/GIF")
		}
		if est.LoopFPS > 0 {
			metaParts = append(metaParts, fmt.Sprintf("%.4g fps", est.LoopFPS))
		}
		if est.LoopCycles > 0 {
			metaParts = append(metaParts, fmt.Sprintf("%d cycles", est.LoopCycles))
		}
		fmt.Fprintf(&b, "  Background Visual: %s (%s)\n", bgName, strings.Join(metaParts, " · "))
	case est.Path == render.PathC:
		bgName := filepath.Base(strings.TrimSpace(cfg.BG))
		fps := 2
		if cfg.OverlayTitles {
			fps = 10
		}
		fmt.Fprintf(&b, "  Background Visual: %s (static image · %d fps)\n", bgName, fps)
	case est.Path == render.PathD:
		preset := strings.TrimSpace(cfg.Visualizer)
		if preset == "" {
			preset = render.DefaultVisualizerPreset
		}
		theme := render.ResolveTheme(cfg.VisualizerConfig()).ID
		if theme == "" {
			theme = render.DefaultVisualizerTheme
		}
		res := strings.TrimSpace(cfg.VisualizerResolution)
		if res == "" {
			res = render.DefaultVisualizerResolution
		}
		fmt.Fprintf(&b, "  Background Visual: Auto Visualizer (%s · %s · %s)\n", preset, theme, res)
	}

	enc := strings.TrimSpace(est.EncoderName)
	if enc == "" {
		enc = "libx264"
	}
	encLabel := enc
	if !cfg.Segmented && est.Path == render.PathA {
		encLabel = fmt.Sprintf("%s (norm_loop) + stream copy (mux)", enc)
	}
	pathLabel := DescribeRenderingPath(est.Path)
	if cfg.Segmented {
		pathLabel = "Segmented Per-Track (Option A)"
	}
	fmt.Fprintf(&b, "  Rendering Path:    %s\n", pathLabel)
	fmt.Fprintf(&b, "  Encoder:           %s\n", encLabel)

	audioPct := int(math.Round(est.Weights.Audio * 100))
	videoPct := 100 - audioPct
	if cfg.Normalize {
		fmt.Fprintf(&b, "  Audio Stage:       ~%s (normalize ~%s, merge ~%s · %d%%)\n",
			formatCompactDuration(est.AudioSec),
			formatCompactDuration(est.NormalizeSec),
			formatCompactDuration(est.MergeSec),
			audioPct)
	} else {
		fmt.Fprintf(&b, "  Audio Stage:       ~%s (merge ~%s · %d%%)\n",
			formatCompactDuration(est.AudioSec),
			formatCompactDuration(est.MergeSec),
			audioPct)
	}

	if !cfg.Segmented && est.Path == render.PathA {
		fmt.Fprintf(&b, "  Video Stage:       ~%s (norm_loop ~%s, mux ~%s · %d%%)\n",
			formatCompactDuration(est.VideoSec),
			formatCompactDuration(est.PathANormSec),
			formatCompactDuration(est.PathAMuxSec),
			videoPct)
	} else {
		fmt.Fprintf(&b, "  Video Stage:       ~%s (%d%%)\n",
			formatCompactDuration(est.VideoSec),
			videoPct)
	}

	fmt.Fprintf(&b, "  Estimated Time:    %s (point ~%s)\n",
		FormatDurationRange(est.LowSec, est.HighSec),
		formatCompactDuration(est.PointSec))

	calStatus := "uncalibrated (hardware prior)"
	if est.Calibrated {
		calStatus = "calibrated (local EMA cache)"
	}
	fmt.Fprintf(&b, "  Calibration:       %s", calStatus)
	return b.String()
}

// NewCLITelemetry returns a TelemetrySink that formats clean [1/5]–[5/5] milestones for w,
// overwriting a single live status line with optional speed and remaining ETA when isTTY is true.
func NewCLITelemetry(w io.Writer, isTTY bool) TelemetrySink {
	if w == nil {
		return nil
	}
	var dirtyTTY bool
	var lastLineLen int
	var lastStep int
	lastPct := -1
	var lastEmit time.Time
	return func(ev TelemetryEvent) {
		switch ev.Kind {
		case EventStep:
			if dirtyTTY {
				fmt.Fprintln(w)
				dirtyTTY = false
				lastLineLen = 0
			}
			if ev.Estimate != nil {
				fmt.Fprintln(w, FormatEstimateSummary(*ev.Estimate))
			}
			fmt.Fprintln(w, ev.Message)
		case EventProgress:
			if !isTTY {
				return
			}
			now := time.Now()
			if ev.Step == lastStep && ev.Progress == lastPct && now.Sub(lastEmit) < 250*time.Millisecond {
				return
			}
			lastStep = ev.Step
			lastPct = ev.Progress
			lastEmit = now

			label := "[5/5] Rendering Mix..."
			if ev.Step == 2 && ev.Substage == "normalize" {
				label = "[2/5] Normalizing Tracks..."
			}

			var parts []string
			if ev.Speed != "" {
				parts = append(parts, ev.Speed)
			}
			if ev.RemainingSec > 0 && !math.IsNaN(ev.RemainingSec) && !math.IsInf(ev.RemainingSec, 0) {
				rem := ev.RemainingSec
				if rem < 1 {
					rem = 1
				}
				parts = append(parts, fmt.Sprintf("~%s left", formatCompactDuration(rem)))
			}
			suffix := ""
			if len(parts) > 0 {
				suffix = fmt.Sprintf(" (%s)", strings.Join(parts, " · "))
			}

			line := fmt.Sprintf("%s %d%%%s", label, ev.Progress, suffix)
			pad := ""
			if len(line) < lastLineLen {
				pad = strings.Repeat(" ", lastLineLen-len(line))
			}
			lastLineLen = len(line)
			fmt.Fprintf(w, "\r%s%s", line, pad)
			dirtyTTY = true
		case EventDone:
			if dirtyTTY {
				fmt.Fprintln(w)
				dirtyTTY = false
				lastLineLen = 0
			}
			fmt.Fprintln(w, ev.Message)
		}
	}
}

func emitTelemetry(sink TelemetrySink, ev TelemetryEvent) {
	if sink != nil {
		sink(ev)
	}
}

func emitStep(sink TelemetrySink, step, total, progress int, remainingSec, estTotalSec float64, detail string) {
	emitTelemetry(sink, TelemetryEvent{
		Kind:              EventStep,
		Step:              step,
		TotalSteps:        total,
		Progress:          progress,
		Message:           fmt.Sprintf("[%d/%d] %s", step, total, detail),
		Detail:            detail,
		RemainingSec:      remainingSec,
		EstimatedTotalSec: estTotalSec,
	})
}

type stageBounds struct {
	step2Start int
	audioSpan  int
	step3Start int
	step4Start int
	step5Start int
	step5Span  int
}

func computeStageBounds(weights render.StageWeights) stageBounds {
	audioSpan := max(int(math.Round(93.0*weights.Audio)), 4)
	if audioSpan > 89 {
		audioSpan = 89
	}
	step2Start := 4
	step3Start := step2Start + audioSpan
	step4Start := step3Start + 1
	step5Start := step4Start + 1
	return stageBounds{
		step2Start: step2Start,
		audioSpan:  audioSpan,
		step3Start: step3Start,
		step4Start: step4Start,
		step5Start: step5Start,
		step5Span:  99 - step5Start,
	}
}
