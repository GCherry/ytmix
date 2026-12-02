package render

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

// FramePipeRunner executes an external FFmpeg command that consumes raw RGBA frames on stdin
// (written by writeFrames) while streaming stdout progress lines to onStdoutLine.
type FramePipeRunner func(
	ctx context.Context,
	onStdoutLine func(string),
	writeFrames func(ctx context.Context, w io.Writer) error,
	name string,
	args ...string,
) error

// PCMExtractor opens a streaming 48 kHz stereo f32le PCM reader for audioPath (optionally sliced
// at startSec/durationSec) and returns a cleanup function that reaps any underlying subprocess.
type PCMExtractor func(ctx context.Context, audioPath string, startSec, durationSec float64) (io.ReadCloser, func() error, error)

// ExecFramePipeRunner invokes FFmpeg via os/exec, piping raw RGBA frames from writeFrames to stdin
// and streaming stdout lines (-progress pipe:1) to onStdoutLine with leak-free ctx teardown.
func ExecFramePipeRunner(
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

// ExecPCMExtractor decodes stereo 48 kHz f32le PCM from audioPath via ffmpeg to stdout.
func ExecPCMExtractor(ctx context.Context, audioPath string, startSec, durationSec float64) (io.ReadCloser, func() error, error) {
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

// BuildPathDRawVideoArgs constructs FFmpeg CLI arguments that accept raw RGBA frames on stdin
// (pipe:0) and mux them with mergedAudioPath, applying Title Overlays, --fade-to-black (after
// subtitles=), yuv420p conversion, BT.709 color tags, and -movflags +faststart.
func BuildPathDRawVideoArgs(mergedAudioPath, assPath, outPath string, overlayTitles bool, totalDuration float64, cfg VisualizerConfig, encoderArgs []string) ([]string, error) {
	normCfg, err := ValidateVisualizerConfig(cfg)
	if err != nil {
		return nil, err
	}
	if normCfg.Preset == "black" {
		return BuildPathDBlackArgs(mergedAudioPath, assPath, outPath, overlayTitles, totalDuration, normCfg), nil
	}
	res := resolveResolutionOrDefault(normCfg.Resolution)
	if len(encoderArgs) == 0 {
		encoderArgs = []string{"-c:v", "libx264", "-preset", "fast", "-crf", "18", "-profile:v", "high"}
	}

	var vfParts []string
	vfParts = append(vfParts, "setsar=1")
	if overlayTitles {
		vfParts = append(vfParts, BuildSubtitlesFilter(assPath, normCfg.FontsDir))
	}
	if fade := BuildPathDFadeFilter(normCfg.FadeToBlack, totalDuration); fade != "" {
		vfParts = append(vfParts, fade)
	}
	vfParts = append(vfParts, "format=yuv420p")

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", res.Width, res.Height),
		"-r", "30",
		"-i", "pipe:0",
		"-i", mergedAudioPath,
		"-vf", strings.Join(vfParts, ","),
		"-map", "0:v:0",
		"-map", "1:a:0",
	}
	args = append(args, encoderArgs...)
	args = append(args, bt709ColorArgs...)
	args = append(args, "-movflags", "+faststart", "-c:a", "copy", "-shortest", outPath)
	return args, nil
}

// BuildSegmentRawVideoArgs builds FFmpeg CLI arguments for a segmented Track slot whose Layer 0
// audio-reactive Auto Visualizer is piped on stdin (pipe:0) as raw RGBA frames.
func BuildSegmentRawVideoArgs(
	seg TrackSegmentSpec,
	layer0 Layer0Spec,
	segOutPath string,
	transition TrackTransition,
	fps int,
	width, height int,
	totalMixDuration float64,
	encoderArgs []string,
) ([]string, error) {
	if math.IsNaN(seg.SlotDuration) || math.IsInf(seg.SlotDuration, 0) || seg.SlotDuration <= 0 {
		return nil, fmt.Errorf("segment %d slotDuration must be finite and > 0 (got %v)", seg.Index, seg.SlotDuration)
	}
	normTransition, err := ValidateTrackTransition(transition)
	if err != nil {
		return nil, err
	}
	layerMode, err := ValidateTrackLayerMode(seg.LayerMode)
	if err != nil {
		return nil, err
	}
	if layerMode == LayerFullscreen {
		return nil, errors.New("LayerFullscreen does not use Layer 0 rawvideo pipe")
	}
	if len(encoderArgs) == 0 {
		encoderArgs = []string{"-c:v", "libx264", "-preset", "fast", "-crf", "18", "-profile:v", "high"}
	}

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", width, height),
		"-r", fmt.Sprintf("%d", fps),
		"-i", "pipe:0",
	}
	fadeToBlack := layer0.Visualizer.FadeToBlack

	switch layerMode {
	case LayerBackdrop:
		vfParts := append([]string{"setsar=1"}, buildSegmentPostFilters(seg, layer0, normTransition, fadeToBlack, totalMixDuration, false)...)
		args = append(args, "-vf", strings.Join(vfParts, ","), "-map", "0:v:0")

	case LayerArtCard:
		if strings.TrimSpace(seg.MediaPath) == "" {
			return nil, fmt.Errorf("segment %d requires mediaPath for %q mode", seg.Index, layerMode)
		}
		segKind, _, err := ClassifyBackground(seg.MediaPath)
		if err != nil {
			return nil, fmt.Errorf("segment %d media: %w", seg.Index, err)
		}
		args = append(args, buildMediaInputArgs(seg.MediaPath, segKind, fps)...)
		cardRect := ResolveArtCardRect(width, height, seg.ArtCardPosition, seg.ArtCardSize)
		post := buildSegmentPostFilters(seg, layer0, normTransition, fadeToBlack, totalMixDuration, true)
		fcParts := []string{
			"[0:v]setsar=1,format=gbrp[l0]",
			buildArtCardFilter(cardRect.Width, cardRect.Height, fps, seg.BeatReactive),
			fmt.Sprintf("[l0][card]overlay=%d:%d:shortest=1:format=gbrp,%s[vout]", cardRect.X, cardRect.Y, strings.Join(post, ",")),
		}
		args = append(args, "-filter_complex", strings.Join(fcParts, ";"), "-map", "[vout]")
	}

	return appendSegmentOutputFlags(args, encoderArgs, seg.SlotDuration, segOutPath), nil
}

// StreamVisualizerFrames analyzes stereo f32le PCM from pcmReader and writes width*height*4-byte
// RGBA frames to w at fps. Stateless presets parallelize frame rasterization across bounded workers
// while preserving strict frame ordering; stateful presets render sequentially with zero allocations.
func StreamVisualizerFrames(
	ctx context.Context,
	w io.Writer,
	cfg VisualizerConfig,
	width, height, fps int,
	maxFrames int,
	pcmReader io.Reader,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if fps <= 0 {
		fps = 30
	}
	normCfg, err := ValidateVisualizerConfig(cfg)
	if err != nil {
		return err
	}
	samplesPerFrame := vizSampleRate / fps
	if samplesPerFrame < 1 {
		samplesPerFrame = 1600
	}

	analyzer := newAudioAnalyzer()
	rawBuf := make([]byte, samplesPerFrame*8)
	samplesL := make([]float32, samplesPerFrame)
	samplesR := make([]float32, samplesPerFrame)

	if isStatefulPreset(normCfg.Preset) || maxFrames == 1 {
		renderer := newVisualizerRenderer(normCfg, width, height)
		for frameIdx := 0; maxFrames <= 0 || frameIdx < maxFrames; frameIdx++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, rerr := readStereoF32Frame(pcmReader, rawBuf, samplesL, samplesR, samplesPerFrame)
			if n == 0 && rerr == io.EOF {
				break
			}
			if rerr != nil && rerr != io.EOF {
				return rerr
			}
			af := analyzer.Analyze(samplesL[:n], samplesR[:n], frameIdx, fps)
			img := renderer.RenderFrame(af)
			if _, werr := w.Write(img.Pix); werr != nil {
				return werr
			}
			if rerr == io.EOF {
				break
			}
		}
		return nil
	}

	// Parallel worker pool for stateless presets, preserving strict FIFO frame write order.
	workers := min(max(runtime.GOMAXPROCS(0), 1), 4)
	type job struct {
		af   audioFrame
		done chan *[]byte
	}
	jobCh := make(chan job, workers*2)
	orderCh := make(chan chan *[]byte, workers*2)

	poolCtx, cancelPool := context.WithCancel(ctx)
	defer cancelPool()

	frameBytes := width * height * 4
	bufPool := sync.Pool{
		New: func() any {
			b := make([]byte, frameBytes)
			return &b
		},
	}

	var workersWG sync.WaitGroup
	for i := 0; i < workers; i++ {
		workersWG.Add(1)
		go func() {
			defer workersWG.Done()
			renderer := newVisualizerRenderer(normCfg, width, height)
			for j := range jobCh {
				if poolCtx.Err() != nil {
					close(j.done)
					continue
				}
				img := renderer.RenderFrame(j.af)
				bp, ok := bufPool.Get().(*[]byte)
				if !ok || bp == nil || len(*bp) != frameBytes {
					b := make([]byte, frameBytes)
					bp = &b
				}
				copy(*bp, img.Pix)
				j.done <- bp
				close(j.done)
			}
		}()
	}

	var writeErr error
	var writerWG sync.WaitGroup
	writerWG.Add(1)
	go func() {
		defer writerWG.Done()
		for doneCh := range orderCh {
			bp, ok := <-doneCh
			if !ok || bp == nil {
				continue
			}
			if writeErr == nil {
				if _, err := w.Write(*bp); err != nil {
					writeErr = err
					cancelPool()
				}
			}
			bufPool.Put(bp)
		}
	}()

	var readErr error
frameLoop:
	for frameIdx := 0; maxFrames <= 0 || frameIdx < maxFrames; frameIdx++ {
		if poolCtx.Err() != nil {
			break
		}
		n, rerr := readStereoF32Frame(pcmReader, rawBuf, samplesL, samplesR, samplesPerFrame)
		if n == 0 && rerr == io.EOF {
			break
		}
		if rerr != nil && rerr != io.EOF {
			readErr = rerr
			cancelPool()
			break
		}
		af := analyzer.Analyze(samplesL[:n], samplesR[:n], frameIdx, fps)
		doneCh := make(chan *[]byte, 1)
		select {
		case orderCh <- doneCh:
		case <-poolCtx.Done():
			break frameLoop
		}
		select {
		case jobCh <- job{af: af, done: doneCh}:
		case <-poolCtx.Done():
			close(doneCh)
			break frameLoop
		}
		if rerr == io.EOF {
			break
		}
	}

	close(jobCh)
	workersWG.Wait()
	close(orderCh)
	writerWG.Wait()

	if readErr != nil {
		return readErr
	}
	if writeErr != nil {
		return writeErr
	}
	return ctx.Err()
}

func runFFmpegFramePipe(
	ctx context.Context,
	substage string,
	args []string,
	targetDuration float64,
	minFrac float64,
	maxFrac float64,
	pipeRunner FramePipeRunner,
	onProgress ProgressFunc,
	writeFrames func(ctx context.Context, w io.Writer) error,
) error {
	if pipeRunner == nil {
		return errors.New("frame pipe runner is nil")
	}
	progressArgs := make([]string, 0, len(args)+2)
	progressArgs = append(progressArgs, "-progress", "pipe:1")
	progressArgs = append(progressArgs, args...)

	var sample ProgressSample
	span := maxFrac - minFrac
	return pipeRunner(ctx, func(line string) {
		if !ParseProgressLine(line, &sample) || onProgress == nil {
			return
		}
		var subFrac float64
		switch {
		case sample.Done:
			subFrac = 1.0
		case targetDuration > 0:
			subFrac = clamp01(sample.OutTimeSec / targetDuration)
		default:
			subFrac = 0.33
		}
		onProgress(ProgressUpdate{
			Substage:   substage,
			Fraction:   minFrac + span*subFrac,
			OutTimeSec: sample.OutTimeSec,
			Speed:      sample.Speed,
			Done:       sample.Done,
		})
	}, writeFrames, "ffmpeg", progressArgs...)
}

func streamAudioToVisualizerPipe(
	ctx context.Context,
	w io.Writer,
	audioPath string,
	startSec, durationSec float64,
	cfg VisualizerConfig,
	width, height, fps int,
	extractor PCMExtractor,
) error {
	if extractor == nil {
		extractor = ExecPCMExtractor
	}
	pcmCtx, cancelPCM := context.WithCancel(ctx)
	defer cancelPCM()

	pcmReader, waitPCM, err := extractor(pcmCtx, audioPath, startSec, durationSec)
	if err != nil {
		return err
	}
	defer func() { _ = pcmReader.Close() }()

	maxFrames := 0
	if durationSec > 0 && fps > 0 {
		maxFrames = max(1, int(math.Ceil(durationSec*float64(fps))))
	}
	streamErr := StreamVisualizerFrames(ctx, w, cfg, width, height, fps, maxFrames, pcmReader)
	if streamErr == nil {
		// Cancel the PCM decoder before closing the pipe so any trailing AAC padding frames
		// don't cause a spurious SIGPIPE exit error from ffmpeg.
		cancelPCM()
	}
	_ = pcmReader.Close()
	waitErr := waitPCM()
	if streamErr != nil {
		return streamErr
	}
	if waitErr != nil && errors.Is(waitErr, context.Canceled) && ctx.Err() == nil {
		return nil
	}
	return waitErr
}

// RenderVisualizerPreviewPNG renders a single pixel-exact PNG preview frame using the Pure-Go
// Auto Visualizer renderer (or pure #000000 black for preset "black"). When OverlayTitles is true,
// it burns titles.ass onto the rendered PNG using runner ("ffmpeg").
func RenderVisualizerPreviewPNG(
	ctx context.Context,
	opts PreviewOptions,
	runner func(ctx context.Context, name string, args ...string) ([]byte, error),
	extractor PCMExtractor,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if math.IsNaN(opts.OffsetSec) || math.IsInf(opts.OffsetSec, 0) || opts.OffsetSec < 0 {
		return fmt.Errorf("preview offsetSec must be finite and >= 0 (got %v)", opts.OffsetSec)
	}
	if math.IsNaN(opts.TotalDuration) || math.IsInf(opts.TotalDuration, 0) || opts.TotalDuration < 0 {
		return fmt.Errorf("preview totalDuration must be finite and >= 0 (got %v)", opts.TotalDuration)
	}
	if strings.TrimSpace(opts.OutPNGPath) == "" {
		return errors.New("output PNG path is required")
	}
	if opts.OverlayTitles && strings.TrimSpace(opts.ASSPath) == "" {
		return errors.New("titles.ass path is required when --overlay-titles is enabled")
	}
	normCfg, err := ValidateVisualizerConfig(opts.Config)
	if err != nil {
		return err
	}

	res := resolveResolutionOrDefault(normCfg.Resolution)
	var img *image.RGBA
	if normCfg.Preset == "black" {
		c := newVizCanvas(res.Width, res.Height)
		c.Clear(color.RGBA{A: 255})
		img = c.img
	} else {
		renderer := newVisualizerRenderer(normCfg, res.Width, res.Height)
		var af audioFrame
		if opts.IsLavfi || strings.TrimSpace(opts.AudioInput) == "" {
			// Warm up 12 frames for stateful presets (trails/spectrogram/3dscope) so previews look rich.
			const warmFrames = 12
			for i := warmFrames - 1; i >= 0; i-- {
				t := math.Max(0, opts.OffsetSec-float64(i)/30.0)
				af = syntheticAudioFrame(t)
				img = renderer.RenderFrame(af)
			}
		} else {
			if extractor == nil {
				extractor = ExecPCMExtractor
			}
			preSeek := math.Max(0, opts.OffsetSec-0.6)
			sliceDur := opts.OffsetSec - preSeek + 0.1
			pcmReader, waitPCM, err := extractor(ctx, opts.AudioInput, preSeek, sliceDur)
			if err != nil {
				return err
			}
			analyzer := newAudioAnalyzer()
			const samplesPerFrame = vizSampleRate / 30
			rawBuf := make([]byte, samplesPerFrame*8)
			samplesL := make([]float32, samplesPerFrame)
			samplesR := make([]float32, samplesPerFrame)
			frames := 0
			for {
				n, rerr := readStereoF32Frame(pcmReader, rawBuf, samplesL, samplesR, samplesPerFrame)
				if n == 0 && rerr == io.EOF {
					break
				}
				if rerr != nil && rerr != io.EOF {
					_ = pcmReader.Close()
					_ = waitPCM()
					return rerr
				}
				af = analyzer.Analyze(samplesL[:n], samplesR[:n], frames, 30)
				img = renderer.RenderFrame(af)
				frames++
				if rerr == io.EOF {
					break
				}
			}
			_ = pcmReader.Close()
			if err := waitPCM(); err != nil {
				return err
			}
			if img == nil {
				img = renderer.RenderFrame(syntheticAudioFrame(opts.OffsetSec))
			}
		}
	}

	if !opts.OverlayTitles {
		// Apply --fade-to-black attenuation directly when no Title Overlays are burned.
		if normCfg.FadeToBlack > 0 && (opts.TotalDuration == 0 || normCfg.FadeToBlack.Seconds() < opts.TotalDuration) {
			fadeStart := normCfg.FadeToBlack.Seconds()
			fadeDur := 15.0
			if opts.TotalDuration > 0 && fadeStart+fadeDur > opts.TotalDuration {
				fadeDur = math.Max(1.0, opts.TotalDuration-fadeStart)
			}
			if opts.OffsetSec >= fadeStart {
				progress := clamp01((opts.OffsetSec - fadeStart) / fadeDur)
				keep := 1.0 - progress
				pix := img.Pix
				for i := 0; i < len(pix); i += 4 {
					pix[i] = clampByte(float64(pix[i]) * keep)
					pix[i+1] = clampByte(float64(pix[i+1]) * keep)
					pix[i+2] = clampByte(float64(pix[i+2]) * keep)
				}
			}
		}
		return writePNGFile(opts.OutPNGPath, img)
	}

	// When Title Overlays are requested on the preview frame, write the base PNG to a sibling temp file
	// and burn titles.ass (followed by --fade-to-black so both visuals and titles fade identically to export).
	if runner == nil {
		return errors.New("ffmpeg command runner is required to burn Title Overlays onto preview PNG")
	}
	basePath := opts.OutPNGPath + ".base.png"
	if err := writePNGFile(basePath, img); err != nil {
		return err
	}
	defer func() { _ = os.Remove(basePath) }()

	fontsDir := strings.TrimSpace(opts.FontsDir)
	if fontsDir == "" {
		fontsDir = normCfg.FontsDir
	}
	vfParts := []string{BuildSubtitlesFilter(opts.ASSPath, fontsDir)}
	if fade := BuildPathDFadeFilter(normCfg.FadeToBlack, opts.TotalDuration); fade != "" {
		vfParts = append(vfParts, fade)
	}
	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-loop", "1", "-framerate", "30",
		"-i", basePath,
		"-vf", strings.Join(vfParts, ","),
		"-ss", formatFFmpegSeconds(opts.OffsetSec),
		"-frames:v", "1",
		opts.OutPNGPath,
	}
	if _, err := runner(ctx, "ffmpeg", args...); err != nil {
		return fmt.Errorf("burn preview title overlay: %w", err)
	}
	return nil
}

func writePNGFile(path string, img image.Image) error {
	f, err := os.Create(path) // #nosec G304 G703 -- caller controls validated temp/output preview path.
	if err != nil {
		return fmt.Errorf("create preview PNG %q: %w", path, err)
	}
	encErr := png.Encode(f, img)
	closeErr := f.Close()
	if encErr != nil {
		return fmt.Errorf("encode preview PNG %q: %w", path, encErr)
	}
	return closeErr
}
