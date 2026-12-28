package mixer

import (
	"context"
	"runtime"
	"sync"

	"github.com/GCherry/ytmix/internal/render"
)

type encoderProbeCall struct {
	done chan struct{}
	info render.EncoderInfo
}

// EncoderCache caches probed H.264 encoder capabilities keyed by mode and canonical resolution
// ("default", "pathd:1080p", "pathd:1440p", "pathd:4k"), coalescing concurrent probes without
// holding its mutex across external FFmpeg calls.
type EncoderCache struct {
	baseCtx  context.Context
	goos     string
	mu       sync.Mutex
	cached   map[string]render.EncoderInfo
	inFlight map[string]*encoderProbeCall
}

// NewEncoderCache creates a thread-safe resolution-keyed hardware encoder cache.
// When goos is empty, runtime.GOOS is used.
func NewEncoderCache(baseCtx context.Context, goos string) *EncoderCache {
	if goos == "" {
		goos = runtime.GOOS
	}
	return &EncoderCache{
		baseCtx:  baseCtx,
		goos:     goos,
		cached:   make(map[string]render.EncoderInfo, 4),
		inFlight: make(map[string]*encoderProbeCall, 4),
	}
}

func cloneEncoderInfo(info render.EncoderInfo) render.EncoderInfo {
	return render.EncoderInfo{
		Name: info.Name,
		Args: append([]string(nil), info.Args...),
	}
}

func normalizePathDEncoderKey(resolution string) (key, normRes string) {
	if spec, ok := render.LookupResolution(resolution); ok {
		return "pathd:" + spec.ID, spec.ID
	}
	return "pathd:" + render.Resolution1080p, render.Resolution1080p
}

// DetectEncoder returns the cached general hardware encoder probe result (Path B / video segments),
// or probes directly when c is nil.
func (c *EncoderCache) DetectEncoder(ctx context.Context, runner CommandRunner) render.EncoderInfo {
	if c == nil {
		return render.DetectEncoder(ctx, runtime.GOOS, runner)
	}
	return c.getOrProbe("default", ctx, runner, func(probeCtx context.Context) render.EncoderInfo {
		return render.DetectEncoder(probeCtx, c.goos, runner)
	})
}

// DetectPathDEncoder returns the cached Path D Auto Visualizer encoder probe result keyed by
// canonical resolution ("1080p", "1440p", "4k"), or probes directly when c is nil.
func (c *EncoderCache) DetectPathDEncoder(ctx context.Context, resolution string, runner CommandRunner) render.EncoderInfo {
	key, normRes := normalizePathDEncoderKey(resolution)
	if c == nil {
		return render.DetectPathDEncoder(ctx, runtime.GOOS, normRes, runner)
	}
	return c.getOrProbe(key, ctx, runner, func(probeCtx context.Context) render.EncoderInfo {
		return render.DetectPathDEncoder(probeCtx, c.goos, normRes, runner)
	})
}

func (c *EncoderCache) getOrProbe(key string, ctx context.Context, runner CommandRunner, probeFn func(context.Context) render.EncoderInfo) render.EncoderInfo {
	probeCtx := c.baseCtx
	if probeCtx == nil {
		probeCtx = ctx
	}
	if probeCtx == nil {
		probeCtx = context.Background()
	}

	c.mu.Lock()
	if info, ok := c.cached[key]; ok {
		c.mu.Unlock()
		return cloneEncoderInfo(info)
	}
	if runner == nil || probeCtx.Err() != nil {
		c.mu.Unlock()
		return cloneEncoderInfo(probeFn(probeCtx))
	}
	if call, ok := c.inFlight[key]; ok {
		c.mu.Unlock()
		if ctx != nil {
			select {
			case <-call.done:
				return cloneEncoderInfo(call.info)
			case <-ctx.Done():
				return cloneEncoderInfo(probeFn(ctx))
			}
		}
		<-call.done
		return cloneEncoderInfo(call.info)
	}
	call := &encoderProbeCall{done: make(chan struct{})}
	c.inFlight[key] = call
	c.mu.Unlock()

	completed := false
	defer func() {
		c.mu.Lock()
		if completed && probeCtx.Err() == nil {
			c.cached[key] = cloneEncoderInfo(call.info)
		}
		delete(c.inFlight, key)
		close(call.done)
		c.mu.Unlock()
	}()

	info := probeFn(probeCtx)
	call.info = info
	completed = true

	return cloneEncoderInfo(info)
}
