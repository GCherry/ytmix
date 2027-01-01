package render

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildLoopNormalizeArgs(t *testing.T) {
	t.Run("basic normalization without xfade", func(t *testing.T) {
		args, err := BuildLoopNormalizeArgs(LoopNormalizeOptions{
			InputPath:  "in.mp4",
			OutputPath: "out.mp4",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "-vf ") {
			t.Fatalf("expected -vf when overlap=0, got: %s", joined)
		}
		for _, want := range []string{"scale=1920:1080", "fps=30", "format=yuv420p", "-video_track_timescale 90000", "-an"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("expected %q in args: %s", want, joined)
			}
		}
	})

	t.Run("xfade seam repair + duplicate terminal frame drop + BPM retime", func(t *testing.T) {
		args, err := BuildLoopNormalizeArgs(LoopNormalizeOptions{
			InputPath:         "in.mp4",
			OutputPath:        "out.mp4",
			ClipDurationSec:   6.0,
			FrameCount:        180,
			DropTerminalFrame: true,
			OverlapSec:        0.4,
			TargetDurationSec: 5.71,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		joined := strings.Join(args, " ")
		for _, want := range []string{
			"-filter_complex",
			"trim=end_frame=179,setpts=PTS-STARTPTS",
			"xfade=transition=fade:duration=0.4:offset=",
			"setpts=",
			"-map [vout]",
			"-an",
		} {
			if !strings.Contains(joined, want) {
				t.Fatalf("expected %q in args: %s", want, joined)
			}
		}
		setptsIdx := strings.LastIndex(joined, "setpts=")
		fpsIdx := strings.Index(joined, "fps=30")
		if setptsIdx < 0 || fpsIdx < 0 || setptsIdx > fpsIdx {
			t.Fatalf("expected retime setpts before fps=30 for CFR output, got: %s", joined)
		}
	})

	t.Run("overlap clamped against short clips", func(t *testing.T) {
		args, err := BuildLoopNormalizeArgs(LoopNormalizeOptions{
			InputPath:       "short.mp4",
			OutputPath:      "out.mp4",
			ClipDurationSec: 1.0,
			OverlapSec:      0.5,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "xfade=transition=fade:duration=0.33:") {
			t.Fatalf("expected clamped overlap 0.33s for 1s clip, got: %s", joined)
		}
	})
}

func TestBuildAudioExcerptArgs(t *testing.T) {
	args, err := BuildAudioExcerptArgs("track.mp3", "excerpt.mp3", 12.5, 8.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-ss 12.5", "-t 8", "-i track.mp3", "-vn", "-c:a libmp3lame", "excerpt.mp3"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in args: %s", want, joined)
		}
	}
	if _, err := BuildAudioExcerptArgs("", "out.mp3", 0, 5); err == nil {
		t.Fatal("expected error for empty audio path")
	}
}

func TestBuildSegmentArgsLayer0BeatReactive(t *testing.T) {
	args, err := BuildSegmentArgs(
		TrackSegmentSpec{Index: 0, StartSec: 0, SlotDuration: 4, LayerMode: LayerBackdrop},
		Layer0Spec{Mode: Layer0Media, BGPath: "bg.png", BGKind: BackgroundKindImage, BeatReactive: true, TrackBPM: 96, MotionSubtlety: 50},
		"",
		"seg0.mp4",
		TransitionCut,
		30, 1920, 1080, 4, nil,
	)
	if err != nil {
		t.Fatalf("BuildSegmentArgs: %v", err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "eq=brightness=") {
		t.Fatalf("expected Layer0 BeatReactive pulse filter in LayerBackdrop segment, got: %s", joined)
	}
}

func TestBuildLocalAnimateLoopArgs(t *testing.T) {
	args, err := BuildLocalAnimateLoopArgs(LocalAnimateLoopOptions{
		InputPath:       "cover.png",
		OutputPath:      "loop.mp4",
		DurationSec:     5.71,
		MotionSubtlety:  50,
		FollowTrackBeat: true,
		TrackBPM:        84,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"zoompan=z=",
		"cos(2*PI*4*on/171)",
		"s=1920x1080:fps=30",
		"-frames:v 171",
		"-video_track_timescale 90000",
		"-an",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in args: %s", want, joined)
		}
	}

	defaultArgs, err := BuildLocalAnimateLoopArgs(LocalAnimateLoopOptions{
		InputPath:  "cover.png",
		OutputPath: "loop.mp4",
	})
	if err != nil {
		t.Fatalf("unexpected default args error: %v", err)
	}
	if got := strings.Join(defaultArgs, " "); !strings.Contains(got, "-frames:v 180") {
		t.Fatalf("expected default 6.0s loop (180 frames at 30 fps), got: %s", got)
	}
}

func TestBuildBeatPulseFilter(t *testing.T) {
	if got := BuildBeatPulseFilter(0, 40); got != "" {
		t.Fatalf("expected empty filter for bpm=0, got %q", got)
	}
	got := BuildBeatPulseFilter(120, 100)
	if !strings.Contains(got, "eq=brightness='0.0550*") || !strings.Contains(got, "2.0000*t") {
		t.Fatalf("unexpected beat pulse filter: %q", got)
	}
}

func TestLocalAnimateAndNormalizeLoopFFmpegIntegration(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available on PATH")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not available on PATH")
	}

	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "cover.png")
	rawLoop := filepath.Join(tmp, "local_loop.mp4")
	normLoop := filepath.Join(tmp, "norm_loop.mp4")

	// Generate synthetic 1280x720 PNG fixture.
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:duration=1:rate=1",
		"-frames:v", "1", imgPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create synthetic png failed: %v (%s)", err, string(out))
	}

	ctx := context.Background()
	if err := GenerateLocalAnimatedLoop(ctx, LocalAnimateLoopOptions{
		InputPath:       imgPath,
		OutputPath:      rawLoop,
		Width:           640,
		Height:          360,
		FPS:             30,
		DurationSec:     3.0,
		MotionSubtlety:  40,
		FollowTrackBeat: true,
		TrackBPM:        120,
		EncoderArgs:     []string{"-c:v", "libx264", "-preset", "ultrafast", "-crf", "28"},
	}); err != nil {
		t.Fatalf("GenerateLocalAnimatedLoop failed: %v", err)
	}

	if err := NormalizeLoop(ctx, LoopNormalizeOptions{
		InputPath:       rawLoop,
		OutputPath:      normLoop,
		Width:           640,
		Height:          360,
		FPS:             30,
		ClipDurationSec: 3.0,
		OverlapSec:      0.4,
		EncoderArgs:     []string{"-c:v", "libx264", "-preset", "ultrafast", "-crf", "28"},
	}); err != nil {
		t.Fatalf("NormalizeLoop with xfade failed: %v", err)
	}

	// Verify video-only, 640x360, 30fps, yuv420p via ffprobe.
	out, err := exec.Command("ffprobe", "-v", "error",
		"-show_entries", "stream=codec_type,width,height,pix_fmt",
		"-of", "csv=p=0", normLoop).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe failed: %v (%s)", err, string(out))
	}
	probeStr := strings.TrimSpace(string(out))
	if strings.Contains(probeStr, "audio") {
		t.Fatalf("expected video-only normalized loop (-an), got streams: %s", probeStr)
	}
	if !strings.Contains(probeStr, "video,640,360,yuv420p") {
		t.Fatalf("unexpected stream properties: %s", probeStr)
	}
}
