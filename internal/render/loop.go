package render

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strings"
)

func defaultCommandRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	// #nosec G204 -- ADR-0001: intentional ffmpeg subprocess wrapper with discrete arg slices.
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

const (
	// DefaultLoopFPS is the uniform frame rate for normalized animated loops (ADR-0004).
	DefaultLoopFPS = 30
	// DefaultLoopOverlapSec is the default head-tail xfade seam-repair duration.
	DefaultLoopOverlapSec = 0.40
	// MaxLoopOverlapSec caps head-tail xfade overlap to avoid excessive ghosting.
	MaxLoopOverlapSec = 0.50
	// MinLoopDurationSec is the lower bound for seamless loops (3s).
	MinLoopDurationSec = 3.0
	// MaxLoopDurationSec is the upper bound for seamless loops (10s).
	MaxLoopDurationSec = 10.0
)

// LoopNormalizeOptions configures deterministic FFmpeg loop normalization, optional duplicate
// terminal-frame dropping, head-tail xfade seam repair, and gentle BPM-locked retiming.
type LoopNormalizeOptions struct {
	InputPath         string
	OutputPath        string
	Width             int
	Height            int
	FPS               int
	ClipDurationSec   float64
	FrameCount        int
	DropTerminalFrame bool
	OverlapSec        float64
	TargetDurationSec float64
	EncoderArgs       []string
	GOOS              string
	Encoder           *EncoderInfo
	Runner            func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// LocalAnimateLoopOptions configures zero-cost ($0.00) local subtle static-to-animated loop generation.
type LocalAnimateLoopOptions struct {
	InputPath       string
	OutputPath      string
	Width           int
	Height          int
	FPS             int
	DurationSec     float64
	EffectStyle     LocalLoopStyle // warm-glow (default), rain-mist, ambient-drift, micro-parallax
	MotionSubtlety  int            // 0..100 (clamped; default 40)
	PreserveAspect  bool           // preserve source image aspect ratio (Art Card framing)
	FollowTrackBeat bool           // snaps breathing & glow cycle to musical beats when TrackBPM > 0
	TrackBPM        float64        // detected or user-overridden BPM of matched Track
	EncoderArgs     []string
	GOOS            string
	Encoder         *EncoderInfo
	Runner          func(ctx context.Context, name string, args ...string) ([]byte, error)
	FramePipeRunner FramePipeRunner
}

// BuildLoopNormalizeArgs builds pure FFmpeg CLI arguments that normalize an AI-generated or
// user-uploaded video clip into a video-only (-an), 1920x1080, 30 fps, yuv420p, BT.709,
// timescale-90000 H.264 seamless loop ready for Path A, Path B, and ADR-0004 segmented concat.
func BuildLoopNormalizeArgs(opts LoopNormalizeOptions) ([]string, error) {
	if strings.TrimSpace(opts.InputPath) == "" {
		return nil, errors.New("loop input path is required")
	}
	if strings.TrimSpace(opts.OutputPath) == "" {
		return nil, errors.New("loop output path is required")
	}

	width := opts.Width
	height := opts.Height
	if width <= 0 {
		width = 1920
	}
	if height <= 0 {
		height = 1080
	}
	width = evenDim(width)
	height = evenDim(height)

	fps := opts.FPS
	if fps <= 0 {
		fps = DefaultLoopFPS
	}

	overlap := opts.OverlapSec
	if math.IsNaN(overlap) || math.IsInf(overlap, 0) || overlap < 0 {
		overlap = 0
	}
	if overlap > MaxLoopOverlapSec {
		overlap = MaxLoopOverlapSec
	}

	clipDur := opts.ClipDurationSec
	if math.IsNaN(clipDur) || math.IsInf(clipDur, 0) || clipDur < 0 {
		clipDur = 0
	}
	// Ensure overlap never exceeds one third of the clip so xfade offset stays strictly positive.
	if overlap > 0 {
		if clipDur <= 0 {
			overlap = 0
		} else if maxAllowed := clipDur / 3.0; overlap > maxAllowed {
			overlap = math.Floor(maxAllowed*100) / 100
		}
		if overlap < 0.05 {
			overlap = 0
		}
	}

	encoderArgs := opts.EncoderArgs
	if len(encoderArgs) == 0 {
		encoderArgs = []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "20"}
	}

	scaleCrop := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d", width, height, width, height)
	cfrNorm := fmt.Sprintf("fps=%d,setsar=1,format=yuv420p", fps)

	effectiveDur := clipDur
	var prefixFilters []string
	if opts.DropTerminalFrame && opts.FrameCount > 2 {
		prefixFilters = append(prefixFilters, fmt.Sprintf("trim=end_frame=%d,setpts=PTS-STARTPTS", opts.FrameCount-1))
		if effectiveDur > 0 {
			effectiveDur = effectiveDur * float64(opts.FrameCount-1) / float64(opts.FrameCount)
		}
	}

	var retimeFilter string
	if opts.TargetDurationSec > 0 && !math.IsNaN(opts.TargetDurationSec) && !math.IsInf(opts.TargetDurationSec, 0) {
		target := clampFloat(opts.TargetDurationSec, MinLoopDurationSec, MaxLoopDurationSec)
		postOverlapDur := effectiveDur - overlap
		if postOverlapDur > 0.2 {
			factor := clampFloat(target/postOverlapDur, 0.80, 1.25)
			if math.Abs(factor-1.0) > 0.005 {
				retimeFilter = fmt.Sprintf("setpts=%.4f*PTS", factor)
			}
		}
	}

	// Apply spatial scale/crop and optional setpts retiming BEFORE fps=%d so the output is guaranteed CFR.
	tailParts := []string{scaleCrop}
	if retimeFilter != "" {
		tailParts = append(tailParts, retimeFilter)
	}
	tailParts = append(tailParts, cfrNorm)

	args := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", opts.InputPath}
	if overlap > 0 {
		offset := effectiveDur - 2.0*overlap
		if offset < 0.05 {
			offset = 0.05
		}
		srcLabel := "[0:v]"
		var fcParts []string
		if len(prefixFilters) > 0 {
			fcParts = append(fcParts, fmt.Sprintf("[0:v]%s[pre]", strings.Join(prefixFilters, ",")))
			srcLabel = "[pre]"
		}
		fcParts = append(fcParts,
			fmt.Sprintf("%ssplit[main][tail]", srcLabel),
			fmt.Sprintf("[main]trim=start=%s:end=%s,setpts=PTS-STARTPTS[body]", formatFFmpegSeconds(overlap), formatFFmpegSeconds(effectiveDur)),
			fmt.Sprintf("[tail]trim=start=0:end=%s,setpts=PTS-STARTPTS[head]", formatFFmpegSeconds(overlap)),
			fmt.Sprintf("[body][head]xfade=transition=fade:duration=%s:offset=%s,%s[vout]",
				formatFFmpegSeconds(overlap), formatFFmpegSeconds(offset), strings.Join(tailParts, ",")),
		)
		args = append(args, "-filter_complex", strings.Join(fcParts, ";"), "-map", "[vout]")
	} else {
		var vfParts []string
		vfParts = append(vfParts, prefixFilters...)
		vfParts = append(vfParts, tailParts...)
		args = append(args, "-vf", strings.Join(vfParts, ","), "-map", "0:v:0")
	}

	args = append(args, encoderArgs...)
	args = append(args, "-pix_fmt", "yuv420p")
	args = append(args, bt709ColorArgs...)
	args = append(args, "-video_track_timescale", "90000", "-movflags", "+faststart", "-an", opts.OutputPath)
	return args, nil
}

// NormalizeLoop executes FFmpeg to normalize and optionally seam-repair a video loop into opts.OutputPath.
func NormalizeLoop(ctx context.Context, opts LoopNormalizeOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runner := opts.Runner
	if runner == nil {
		runner = defaultCommandRunner
	}
	if len(opts.EncoderArgs) == 0 {
		enc := opts.Encoder
		if enc == nil {
			detected := DetectEncoder(ctx, opts.GOOS, runner)
			enc = &detected
		}
		opts.EncoderArgs = enc.Args
	}
	args, err := BuildLoopNormalizeArgs(opts)
	if err != nil {
		return err
	}
	if out, err := runner(ctx, "ffmpeg", args...); err != nil {
		detail := strings.TrimSpace(string(out))
		if detail != "" {
			return fmt.Errorf("normalize loop failed: %w: %s", err, detail)
		}
		return fmt.Errorf("normalize loop failed: %w", err)
	}
	return nil
}

// BuildAudioExcerptArgs builds pure FFmpeg CLI arguments that slice a short MP3 audio excerpt
// (3–10s) for Tier 3 audio-conditioned AI video providers.
func BuildAudioExcerptArgs(audioPath, outPath string, startSec, durSec float64) ([]string, error) {
	if strings.TrimSpace(audioPath) == "" {
		return nil, errors.New("audio input path is required")
	}
	if strings.TrimSpace(outPath) == "" {
		return nil, errors.New("audio excerpt output path is required")
	}
	if math.IsNaN(startSec) || math.IsInf(startSec, 0) || startSec < 0 {
		startSec = 0
	}
	if math.IsNaN(durSec) || math.IsInf(durSec, 0) || durSec <= 0 {
		durSec = 8.0
	}
	durSec = clampFloat(durSec, MinLoopDurationSec, MaxLoopDurationSec)
	return []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-ss", formatFFmpegSeconds(startSec),
		"-t", formatFFmpegSeconds(durSec),
		"-i", audioPath,
		"-vn",
		"-c:a", "libmp3lame",
		"-b:a", "192k",
		outPath,
	}, nil
}

// ExtractAudioExcerpt slices a short MP3 excerpt from audioPath into outPath for audio-conditioned models.
func ExtractAudioExcerpt(
	ctx context.Context,
	audioPath, outPath string,
	startSec, durSec float64,
	runner func(ctx context.Context, name string, args ...string) ([]byte, error),
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if runner == nil {
		runner = defaultCommandRunner
	}
	args, err := BuildAudioExcerptArgs(audioPath, outPath, startSec, durSec)
	if err != nil {
		return err
	}
	if out, err := runner(ctx, "ffmpeg", args...); err != nil {
		detail := strings.TrimSpace(string(out))
		if detail != "" {
			return fmt.Errorf("extract audio excerpt failed: %w: %s", err, detail)
		}
		return fmt.Errorf("extract audio excerpt failed: %w", err)
	}
	return nil
}

// BuildLocalAnimateLoopArgs constructs FFmpeg CLI arguments that convert a static image into a
// mathematically 100% seamless subtle looping .mp4 using periodic sinusoidal optical breath & micro-drift.
func BuildLocalAnimateLoopArgs(opts LocalAnimateLoopOptions) ([]string, error) {
	if strings.TrimSpace(opts.InputPath) == "" {
		return nil, errors.New("static image input path is required")
	}
	if strings.TrimSpace(opts.OutputPath) == "" {
		return nil, errors.New("animated loop output path is required")
	}

	width := opts.Width
	height := opts.Height
	if width <= 0 {
		width = 1920
	}
	if height <= 0 {
		height = 1080
	}
	width = evenDim(width)
	height = evenDim(height)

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

	subtlety := opts.MotionSubtlety
	if subtlety < 0 {
		subtlety = 0
	}
	if subtlety > 100 {
		subtlety = 100
	}
	if subtlety == 0 {
		subtlety = 40
	}
	normSub := float64(subtlety) / 100.0

	totalFrames := int(math.Round(dur * float64(fps)))
	if totalFrames < fps {
		totalFrames = fps
	}

	// Optical zoom amplitude (0.004 .. 0.018) and micro-pan drift (2 .. 10 px) — strictly periodic over totalFrames.
	zoomAmp := 0.004 + 0.014*normSub
	driftX := 2.0 + 8.0*normSub
	driftY := 1.5 + 6.0*normSub

	// If FollowTrackBeat is active with a valid BPM, add a subtle secondary harmonic aligned to musical beats.
	cycles := 1.0
	if opts.FollowTrackBeat && opts.TrackBPM > 0 {
		beatsInLoop := math.Round(dur * opts.TrackBPM / 60.0)
		if beatsInLoop >= 2 && beatsInLoop <= 32 {
			// Half-bar breathing pulse (every 2 beats) stays calm and hypnotic rather than frantic.
			cycles = math.Max(1.0, math.Round(beatsInLoop/2.0))
		}
	}

	// Slight 2% overscan (not 10%) so zoompan never introduces border artifacts or crops the subject.
	workW := evenDim(int(math.Round(float64(width) * 1.02)))
	workH := evenDim(int(math.Round(float64(height) * 1.02)))

	zoomExpr := fmt.Sprintf("1+%.4f*(0.5-0.5*cos(2*PI*%.0f*on/%d))", zoomAmp, cycles, totalFrames)
	xExpr := fmt.Sprintf("iw/2-(iw/zoom/2)+%.2f*sin(2*PI*on/%d)", driftX, totalFrames)
	yExpr := fmt.Sprintf("ih/2-(ih/zoom/2)+%.2f*cos(2*PI*on/%d)", driftY, totalFrames)

	scaleFilter := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d", workW, workH, workW, workH)
	if opts.PreserveAspect {
		scaleFilter = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=0x0b0c0e", workW, workH, workW, workH)
	}

	vf := strings.Join([]string{
		scaleFilter,
		fmt.Sprintf("zoompan=z='%s':x='%s':y='%s':d=%d:s=%dx%d:fps=%d", zoomExpr, xExpr, yExpr, totalFrames, width, height, fps),
		"setsar=1",
		"format=yuv420p",
	}, ",")

	encoderArgs := opts.EncoderArgs
	if len(encoderArgs) == 0 {
		encoderArgs = []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "20"}
	}

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", opts.InputPath,
		"-vf", vf,
		"-frames:v", fmt.Sprintf("%d", totalFrames),
		"-map", "0:v:0",
	}
	args = append(args, encoderArgs...)
	args = append(args, "-pix_fmt", "yuv420p")
	args = append(args, bt709ColorArgs...)
	args = append(args, "-video_track_timescale", "90000", "-movflags", "+faststart", "-an", opts.OutputPath)
	return args, nil
}

// GenerateLocalAnimatedLoop executes FFmpeg to render a zero-cost seamless animated loop from a static image.
// In production (when no mock command Runner is injected), it uses the pure-Go beat-synced RGBA renderer
// (GenerateLocalBeatMotionLoop) for aspect-preserving framing and real pulsing outer/inner glow effects.
func GenerateLocalAnimatedLoop(ctx context.Context, opts LocalAnimateLoopOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Runner == nil || opts.FramePipeRunner != nil {
		_, _, err := GenerateLocalBeatMotionLoop(ctx, opts)
		return err
	}
	if len(opts.EncoderArgs) == 0 {
		enc := opts.Encoder
		if enc == nil {
			detected := DetectEncoder(ctx, opts.GOOS, opts.Runner)
			enc = &detected
		}
		opts.EncoderArgs = enc.Args
	}
	args, err := BuildLocalAnimateLoopArgs(opts)
	if err != nil {
		return err
	}
	if out, err := opts.Runner(ctx, "ffmpeg", args...); err != nil {
		detail := strings.TrimSpace(string(out))
		if detail != "" {
			return fmt.Errorf("generate local animated loop failed: %w: %s", err, detail)
		}
		return fmt.Errorf("generate local animated loop failed: %w", err)
	}
	return nil
}

// BuildBeatPulseFilter builds a lightweight, clamped FFmpeg expression filter that applies
// subtle beat-synced warm luminance shimmer synced to bpm and motion subtlety (0..100).
// Returns empty string when bpm <= 0.
func BuildBeatPulseFilter(bpm float64, subtlety int) string {
	if math.IsNaN(bpm) || math.IsInf(bpm, 0) || bpm <= 0 {
		return ""
	}
	if subtlety <= 0 {
		subtlety = 40
	}
	if subtlety > 100 {
		subtlety = 100
	}
	// Clamped +0.015 .. +0.055 subtle warm pulse on downbeats (half-wave shaped cosine).
	amp := 0.015 + 0.040*(float64(subtlety)/100.0)
	freqHz := bpm / 60.0
	return fmt.Sprintf("eq=brightness='%.4f*pow(0.5+0.5*cos(2*PI*%.4f*t),3)':eval=frame", amp, freqHz)
}
