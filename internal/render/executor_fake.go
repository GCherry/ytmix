package render

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"sync"
	"sync/atomic"
)

// defaultSyntheticPCMFrames caps default FakeMediaExecutor PCM output to 2 frames at 30 fps
// (3,200 stereo f32le samples = 25,600 bytes) so long mock Tracks execute Pure-Go frame piping
// quickly without allocating memory proportional to durationSec.
const defaultSyntheticPCMFrames = 2

// RecordedCall captures a single invocation observed by FakeMediaExecutor.
type RecordedCall struct {
	Method      string
	Name        string
	Args        []string
	AudioPath   string
	StartSec    float64
	DurationSec float64
	FrameBytes  int64
}

// FakeMediaExecutor is a concurrency-safe recording MediaExecutor adapter for unit tests.
// It exercises the same Pure-Go frame-pipe and BPM detection code paths as OSMediaExecutor.
type FakeMediaExecutor struct {
	mu    sync.Mutex
	calls []RecordedCall

	RunFunc        func(ctx context.Context, name string, args ...string) ([]byte, error)
	StreamFunc     func(ctx context.Context, onStdoutLine func(string), name string, args ...string) error
	PipeFramesFunc func(ctx context.Context, onStdoutLine func(string), writeFrames func(ctx context.Context, w io.Writer) error, name string, args ...string) error
	ExtractPCMFunc func(ctx context.Context, audioPath string, startSec, durationSec float64) (io.ReadCloser, func() error, error)
}

func cloneArgs(args []string) []string {
	if args == nil {
		return nil
	}
	return append([]string(nil), args...)
}

func (f *FakeMediaExecutor) record(call RecordedCall) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
}

// Calls returns a snapshot copy of all recorded invocations.
func (f *FakeMediaExecutor) Calls() []RecordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]RecordedCall, len(f.calls))
	for i, c := range f.calls {
		c.Args = cloneArgs(c.Args)
		out[i] = c
	}
	return out
}

// CallsFor returns a snapshot copy of all recorded invocations matching method
// ("Run", "Stream", "PipeFrames", or "ExtractPCM").
func (f *FakeMediaExecutor) CallsFor(method string) []RecordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []RecordedCall
	for _, c := range f.calls {
		if c.Method == method {
			c.Args = cloneArgs(c.Args)
			out = append(out, c)
		}
	}
	return out
}

// Run records the invocation and delegates to RunFunc when configured.
func (f *FakeMediaExecutor) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.record(RecordedCall{
		Method: "Run",
		Name:   name,
		Args:   cloneArgs(args),
	})
	if f.RunFunc != nil {
		return f.RunFunc(ctx, name, args...)
	}
	return nil, nil
}

// Stream records the invocation and delegates to StreamFunc (or RunFunc when StreamFunc is nil).
func (f *FakeMediaExecutor) Stream(ctx context.Context, onStdoutLine func(string), name string, args ...string) error {
	f.record(RecordedCall{
		Method: "Stream",
		Name:   name,
		Args:   cloneArgs(args),
	})
	if f.StreamFunc != nil {
		return f.StreamFunc(ctx, onStdoutLine, name, args...)
	}
	if f.RunFunc != nil {
		_, err := f.RunFunc(ctx, name, args...)
		return err
	}
	return nil
}

type countingWriter struct {
	dst io.Writer
	n   atomic.Int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if c.dst == nil {
		c.n.Add(int64(len(p)))
		return len(p), nil
	}
	n, err := c.dst.Write(p)
	c.n.Add(int64(n))
	return n, err
}

// PipeFrames records the invocation (including streamed FrameBytes) and delegates to PipeFramesFunc
// when set, or drains writeFrames into a counting sink.
func (f *FakeMediaExecutor) PipeFrames(
	ctx context.Context,
	onStdoutLine func(string),
	writeFrames func(ctx context.Context, w io.Writer) error,
	name string,
	args ...string,
) error {
	var totalBytes atomic.Int64
	wrappedWrite := func(wctx context.Context, w io.Writer) error {
		if writeFrames == nil {
			return nil
		}
		cw := &countingWriter{dst: w}
		err := writeFrames(wctx, cw)
		totalBytes.Add(cw.n.Load())
		return err
	}

	var err error
	if f.PipeFramesFunc != nil {
		err = f.PipeFramesFunc(ctx, onStdoutLine, wrappedWrite, name, args...)
	} else {
		err = wrappedWrite(ctx, io.Discard)
	}
	f.record(RecordedCall{
		Method:     "PipeFrames",
		Name:       name,
		Args:       cloneArgs(args),
		FrameBytes: totalBytes.Load(),
	})
	return err
}

// ExtractPCM records the invocation and delegates to ExtractPCMFunc when configured,
// otherwise returning a bounded 2-frame synthetic stereo 48 kHz f32le PCM buffer.
func (f *FakeMediaExecutor) ExtractPCM(ctx context.Context, audioPath string, startSec, durationSec float64) (io.ReadCloser, func() error, error) {
	f.record(RecordedCall{
		Method:      "ExtractPCM",
		AudioPath:   audioPath,
		StartSec:    startSec,
		DurationSec: durationSec,
	})
	if f.ExtractPCMFunc != nil {
		return f.ExtractPCMFunc(ctx, audioPath, startSec, durationSec)
	}
	return io.NopCloser(bytes.NewReader(defaultSyntheticPCM())), func() error { return nil }, nil
}

func defaultSyntheticPCM() []byte {
	samples := defaultSyntheticPCMFrames * (vizSampleRate / 30)
	buf := make([]byte, samples*8)
	for i := range samples {
		t := float64(i) / float64(vizSampleRate)
		s := float32(0.25 * math.Sin(2.0*math.Pi*220.0*t))
		bits := math.Float32bits(s)
		binary.LittleEndian.PutUint32(buf[i*8:i*8+4], bits)
		binary.LittleEndian.PutUint32(buf[i*8+4:i*8+8], bits)
	}
	return buf
}

// SynthesizeBeatPCM generates stereo 48 kHz f32le PCM containing steady percussive kick+click
// impulses at bpm for durationSec seconds, suitable for BPM detection unit tests.
func SynthesizeBeatPCM(bpm, durationSec float64) []byte {
	if bpm <= 0 || durationSec <= 0 || math.IsNaN(bpm) || math.IsInf(bpm, 0) || math.IsNaN(durationSec) || math.IsInf(durationSec, 0) {
		return nil
	}
	totalSamples := int(math.Round(durationSec * float64(vizSampleRate)))
	buf := make([]byte, totalSamples*8)
	beatPeriod := 60.0 / bpm
	for i := range totalSamples {
		t := float64(i) / float64(vizSampleRate)
		phase := math.Mod(t, beatPeriod)
		var sample float64
		if phase < 0.08 {
			env := math.Exp(-phase * 38.0)
			kick := math.Sin(2.0 * math.Pi * (85.0 + 90.0*math.Exp(-phase*60.0)) * phase)
			click := math.Sin(2.0*math.Pi*3200.0*phase) * math.Exp(-phase*140.0)
			sample = 0.75*env*kick + 0.25*click
		}
		bits := math.Float32bits(float32(sample))
		binary.LittleEndian.PutUint32(buf[i*8:i*8+4], bits)
		binary.LittleEndian.PutUint32(buf[i*8+4:i*8+8], bits)
	}
	return buf
}
