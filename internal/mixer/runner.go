package mixer

import "github.com/GCherry/ytmix/internal/render"

// MediaExecutor abstracts external ffmpeg/ffprobe subprocess execution across
// buffered commands, streaming stdout progress, raw RGBA stdin frame piping,
// and stereo 48 kHz f32le PCM extraction.
type MediaExecutor = render.MediaExecutor

// DefaultMediaExecutor is the production MediaExecutor backed by os/exec.
var DefaultMediaExecutor MediaExecutor = render.DefaultMediaExecutor
