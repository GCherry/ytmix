package render

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// MediaExecutor abstracts external ffmpeg/ffprobe subprocess execution across
// buffered commands, streaming stdout progress, raw RGBA stdin frame piping,
// and stereo 48 kHz f32le PCM extraction.
type MediaExecutor interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	Stream(ctx context.Context, onStdoutLine func(string), name string, args ...string) error
	PipeFrames(
		ctx context.Context,
		onStdoutLine func(string),
		writeFrames func(ctx context.Context, w io.Writer) error,
		name string,
		args ...string,
	) error
	ExtractPCM(ctx context.Context, audioPath string, startSec, durationSec float64) (io.ReadCloser, func() error, error)
}

// OSMediaExecutor executes real external binaries via os/exec.
type OSMediaExecutor struct{}

// DefaultMediaExecutor is the production MediaExecutor backed by os/exec.
var DefaultMediaExecutor MediaExecutor = OSMediaExecutor{}

func execOrDefault(ex MediaExecutor) MediaExecutor {
	if ex == nil {
		return DefaultMediaExecutor
	}
	return ex
}

// CommandFunc returns a nil-safe Run callback bridging MediaExecutor into leaf packages
// (internal/probe, internal/audio) that accept plain function signatures.
func CommandFunc(ex MediaExecutor) func(ctx context.Context, name string, args ...string) ([]byte, error) {
	if ex == nil {
		return nil
	}
	return ex.Run
}

// StreamFunc returns a nil-safe Stream callback bridging MediaExecutor into leaf packages
// (internal/audio) that accept plain function signatures.
func StreamFunc(ex MediaExecutor) func(ctx context.Context, onStdoutLine func(string), name string, args ...string) error {
	if ex == nil {
		return nil
	}
	return ex.Stream
}

// Run invokes an external binary via os/exec and includes stderr in returned errors.
func (OSMediaExecutor) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// #nosec G204 -- ADR-0001: intentional ffmpeg/ffprobe subprocess wrapper with discrete arg slices.
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("%s failed: %w\nstderr:\n%s", name, err, errMsg)
		}
		return nil, fmt.Errorf("%s failed: %w", name, err)
	}
	return stdout.Bytes(), nil
}

// Stream invokes an external binary via os/exec, streaming stdout lines to onStdoutLine
// while capturing stderr for failure reporting.
func (OSMediaExecutor) Stream(ctx context.Context, onStdoutLine func(string), name string, args ...string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// #nosec G204 -- ADR-0001: intentional ffmpeg/ffprobe subprocess wrapper with discrete arg slices.
	cmd := exec.CommandContext(ctx, name, args...)
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("%s stdout pipe: %w", name, err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s start failed: %w", name, err)
	}

	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	for scanner.Scan() {
		if onStdoutLine != nil {
			onStdoutLine(scanner.Text())
		}
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	if waitErr != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return fmt.Errorf("%s failed: %w\nstderr:\n%s", name, waitErr, errMsg)
		}
		return fmt.Errorf("%s failed: %w", name, waitErr)
	}
	if scanErr != nil {
		return fmt.Errorf("%s read stdout: %w", name, scanErr)
	}
	return nil
}

// PipeFrames invokes FFmpeg via os/exec, piping raw RGBA frames from writeFrames to stdin
// and streaming stdout lines (-progress pipe:1) to onStdoutLine with leak-free ctx teardown.
func (OSMediaExecutor) PipeFrames(
	ctx context.Context,
	onStdoutLine func(string),
	writeFrames func(ctx context.Context, w io.Writer) error,
	name string,
	args ...string,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// #nosec G204 -- ADR-0001/ADR-0003: intentional ffmpeg subprocess wrapper with discrete arg slices.
	cmd := exec.CommandContext(runCtx, name, args...)
	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("%s stdin pipe: %w", name, err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinPipe.Close()
		return fmt.Errorf("%s stdout pipe: %w", name, err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		_ = stdinPipe.Close()
		return fmt.Errorf("%s start failed: %w", name, err)
	}

	var writeErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() { _ = stdinPipe.Close() }()
		if writeFrames != nil {
			writeErr = writeFrames(runCtx, stdinPipe)
		}
	}()

	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	for scanner.Scan() {
		if onStdoutLine != nil {
			onStdoutLine(scanner.Text())
		}
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	cancel()
	wg.Wait()

	if waitErr != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return fmt.Errorf("%s failed: %w\nstderr:\n%s", name, waitErr, errMsg)
		}
		return fmt.Errorf("%s failed: %w", name, waitErr)
	}
	if writeErr != nil && !errors.Is(writeErr, context.Canceled) {
		return fmt.Errorf("%s frame pipe write: %w", name, writeErr)
	}
	if scanErr != nil {
		return fmt.Errorf("%s read stdout: %w", name, scanErr)
	}
	return nil
}

// ExtractPCM decodes stereo 48 kHz f32le PCM from audioPath via ffmpeg to stdout.
func (OSMediaExecutor) ExtractPCM(ctx context.Context, audioPath string, startSec, durationSec float64) (io.ReadCloser, func() error, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	args := []string{"-v", "error"}
	if startSec > 0 {
		args = append(args, "-ss", formatFFmpegSeconds(startSec))
	}
	if durationSec > 0 {
		args = append(args, "-t", formatFFmpegSeconds(durationSec))
	}
	args = append(args,
		"-i", audioPath,
		"-f", "f32le",
		"-ac", "2",
		"-ar", fmt.Sprintf("%d", vizSampleRate),
		"pipe:1",
	)
	// #nosec G204 -- ADR-0001/ADR-0003: intentional ffmpeg PCM decoder subprocess.
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("ffmpeg pcm stdout pipe: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("ffmpeg pcm start: %w", err)
	}
	waitFn := func() error {
		if err := cmd.Wait(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			errMsg := strings.TrimSpace(stderr.String())
			if errMsg != "" {
				return fmt.Errorf("ffmpeg pcm decode failed: %w\nstderr:\n%s", err, errMsg)
			}
			return fmt.Errorf("ffmpeg pcm decode failed: %w", err)
		}
		return nil
	}
	return stdout, waitFn, nil
}
