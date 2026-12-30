package render

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"testing"
)

func TestFakeMediaExecutorDefaultsAndRecording(t *testing.T) {
	ex := &FakeMediaExecutor{}

	if _, err := ex.Run(context.Background(), "ffmpeg", "-hide_banner", "-filters"); err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if err := ex.Stream(context.Background(), nil, "ffmpeg", "-i", "in.mp4"); err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	if err := ex.PipeFrames(context.Background(), nil, func(_ context.Context, w io.Writer) error {
		_, err := w.Write(make([]byte, 128))
		return err
	}, "ffmpeg", "-f", "rawvideo"); err != nil {
		t.Fatalf("PipeFrames error: %v", err)
	}

	pcmReader, waitFn, err := ex.ExtractPCM(context.Background(), "long_track.mp3", 10, 600)
	if err != nil {
		t.Fatalf("ExtractPCM error: %v", err)
	}
	data, err := io.ReadAll(pcmReader)
	_ = pcmReader.Close()
	if err != nil {
		t.Fatalf("read default PCM: %v", err)
	}
	if err := waitFn(); err != nil {
		t.Fatalf("waitFn error: %v", err)
	}
	wantBytes := defaultSyntheticPCMFrames * (vizSampleRate / 30) * 8
	if len(data) != wantBytes {
		t.Fatalf("default PCM len = %d, want %d (bounded independent of durationSec)", len(data), wantBytes)
	}

	if got := len(ex.Calls()); got != 4 {
		t.Fatalf("len(Calls()) = %d, want 4", got)
	}
	pipeCalls := ex.CallsFor("PipeFrames")
	if len(pipeCalls) != 1 || pipeCalls[0].FrameBytes != 128 {
		t.Fatalf("PipeFrames calls = %+v", pipeCalls)
	}
	pcmCalls := ex.CallsFor("ExtractPCM")
	if len(pcmCalls) != 1 || pcmCalls[0].AudioPath != "long_track.mp3" || pcmCalls[0].DurationSec != 600 {
		t.Fatalf("ExtractPCM calls = %+v", pcmCalls)
	}
}

func TestFakeMediaExecutorSynthesizeBeatPCMAndBPM(t *testing.T) {
	pcm := SynthesizeBeatPCM(120, 10)
	if len(pcm) == 0 {
		t.Fatal("expected non-empty beat PCM")
	}
	ex := &FakeMediaExecutor{
		ExtractPCMFunc: func(_ context.Context, _ string, _, _ float64) (io.ReadCloser, func() error, error) {
			return io.NopCloser(bytes.NewReader(pcm)), func() error { return nil }, nil
		},
	}
	res, err := DetectTrackBPM(context.Background(), "beat.mp3", ex)
	if err != nil {
		t.Fatalf("DetectTrackBPM error: %v", err)
	}
	if !res.HighConfidence || math.Abs(res.BPM-120.0) > 1.5 {
		t.Fatalf("expected ~120 BPM HighConfidence=true, got %+v", res)
	}
	if len(ex.CallsFor("ExtractPCM")) != 1 {
		t.Fatalf("expected 1 ExtractPCM call, got %d", len(ex.CallsFor("ExtractPCM")))
	}
}

func TestCommandAndStreamFuncNilSafety(t *testing.T) {
	if CommandFunc(nil) != nil {
		t.Fatal("expected nil CommandFunc for nil executor")
	}
	if StreamFunc(nil) != nil {
		t.Fatal("expected nil StreamFunc for nil executor")
	}
	wantErr := errors.New("boom")
	ex := &FakeMediaExecutor{
		RunFunc: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			return nil, wantErr
		},
	}
	if _, err := CommandFunc(ex)(context.Background(), "ffprobe"); !errors.Is(err, wantErr) {
		t.Fatalf("CommandFunc error = %v, want %v", err, wantErr)
	}
	if err := StreamFunc(ex)(context.Background(), nil, "ffmpeg"); !errors.Is(err, wantErr) {
		t.Fatalf("StreamFunc error = %v, want %v", err, wantErr)
	}
}

func TestVisualizerCatalogPureGoFilterMetadata(t *testing.T) {
	for _, spec := range ListVisualizers() {
		if spec.ID == "black" {
			if spec.Filter != "color=c=black" {
				t.Fatalf("black Filter = %q, want color=c=black", spec.Filter)
			}
			if ok, missing := PresetAvailable("black", map[string]bool{}); ok || missing != "color" {
				t.Fatalf("black should require color, got (%v, %q)", ok, missing)
			}
			continue
		}
		if spec.Filter != "pure-go" {
			t.Fatalf("%s Filter = %q, want pure-go", spec.ID, spec.Filter)
		}
		if len(spec.Required) != 0 {
			t.Fatalf("%s Required = %v, want empty", spec.ID, spec.Required)
		}
		if len(spec.LegacyRequired) == 0 {
			t.Fatalf("%s LegacyRequired is empty", spec.ID)
		}
		if ok, missing := PresetAvailable(spec.ID, map[string]bool{}); !ok || missing != "" {
			t.Fatalf("%s should be available on empty non-nil filter map, got (%v, %q)", spec.ID, ok, missing)
		}
		if ok, missing := LegacyPresetAvailable(spec.ID, map[string]bool{}); ok || missing == "" {
			t.Fatalf("%s legacy should require %v, got (%v, %q)", spec.ID, spec.LegacyRequired, ok, missing)
		}
	}
}
