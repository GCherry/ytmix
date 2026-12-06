// Package sound synthesizes pure-Go PCM WAV completion/error cues and plays
// them via OS-native audio players with bounded, non-fatal execution.
package sound

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	PresetNone    = "none"
	PresetChime   = "chime"
	PresetTape    = "tape"
	PresetDing    = "ding"
	PresetAmbient = "ambient"
	PresetBell    = "bell"
)

const (
	sampleRate     = 44100
	bitsPerSample  = 16
	numChannels    = 1
	defaultTimeout = 5 * time.Second
)

// Kind identifies whether the notification represents a successful Mix
// completion or a render failure.
type Kind int

const (
	KindComplete Kind = iota
	KindError
)

// Spec describes a validated CLI sound selection: either a built-in preset or a
// custom local .wav file path.
type Spec struct {
	Preset     string
	CustomPath string
}

// Enabled reports whether this Spec should produce a sound notification.
func (s Spec) Enabled() bool {
	if s.CustomPath != "" {
		return true
	}
	return s.Preset != "" && s.Preset != PresetNone
}

// PresetNames returns the canonical built-in sound preset names in display order.
func PresetNames() []string {
	return []string{PresetChime, PresetTape, PresetDing, PresetAmbient, PresetBell, PresetNone}
}

// ParseSpec parses and validates a --sound flag value. Empty or "none" disables
// sound; built-in preset names are matched case-insensitively; any other value
// is validated as an existing, readable local .wav file.
func ParseSpec(raw string) (Spec, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Spec{Preset: PresetNone}, nil
	}

	lower := strings.ToLower(trimmed)
	switch lower {
	case PresetNone, PresetChime, PresetTape, PresetDing, PresetAmbient, PresetBell:
		return Spec{Preset: lower}, nil
	}

	if !strings.EqualFold(filepath.Ext(trimmed), ".wav") {
		return Spec{}, fmt.Errorf(
			"invalid --sound value %q: expected one of (%s) or a path to a .wav file",
			trimmed,
			strings.Join(PresetNames(), ", "),
		)
	}

	cleaned, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return Spec{}, fmt.Errorf("invalid --sound file %q: %w", trimmed, err)
	}
	// #nosec G703 -- explicit user CLI --sound path checked as a readable regular .wav file.
	info, err := os.Stat(cleaned)
	if err != nil {
		return Spec{}, fmt.Errorf("invalid --sound file %q: %w", trimmed, err)
	}
	if !info.Mode().IsRegular() {
		return Spec{}, fmt.Errorf("invalid --sound file %q: path must be a regular file", trimmed)
	}
	// #nosec G304 G703 -- explicit user CLI --sound .wav path validated for readability.
	f, err := os.Open(cleaned)
	if err != nil {
		return Spec{}, fmt.Errorf("invalid --sound file %q: %w", trimmed, err)
	}
	_ = f.Close()

	return Spec{CustomPath: cleaned}, nil
}

// SynthesizeWAV generates a 44.1 kHz 16-bit mono PCM WAV buffer for the given
// preset and notification Kind.
func SynthesizeWAV(preset string, kind Kind) ([]byte, error) {
	var samples []float64
	if kind == KindError {
		samples = synthErrorCue()
	} else {
		switch strings.ToLower(strings.TrimSpace(preset)) {
		case "", PresetChime:
			samples = synthChime()
		case PresetTape:
			samples = synthTape()
		case PresetDing:
			samples = synthDing()
		case PresetAmbient:
			samples = synthAmbient()
		default:
			return nil, fmt.Errorf("unsupported synthesized preset %q", preset)
		}
	}
	return encodeWAV(samples), nil
}

// Options configures OS playback and provides seams for deterministic testing.
type Options struct {
	GOOS     string
	IsTTY    bool
	Stderr   io.Writer
	Getenv   func(string) string
	LookPath func(string) (string, error)
	RunCmd   func(ctx context.Context, name string, args []string, extraEnv []string) error
	Timeout  time.Duration
}

func (o Options) withDefaults() Options {
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	if o.Getenv == nil {
		o.Getenv = os.Getenv
	}
	if o.LookPath == nil {
		o.LookPath = exec.LookPath
	}
	if o.RunCmd == nil {
		o.RunCmd = execRunCmd
	}
	if o.Timeout <= 0 {
		o.Timeout = defaultTimeout
	}
	return o
}

// Play emits the completion or error notification described by spec.
// It is bounded by opts.Timeout (default 5s) and suppresses playback in CI
// environments. Callers should treat returned errors as non-fatal.
func Play(ctx context.Context, spec Spec, kind Kind, opts Options) error {
	if !spec.Enabled() {
		return nil
	}
	opts = opts.withDefaults()
	if isCI(opts.Getenv) {
		return nil
	}

	if spec.Preset == PresetBell {
		if opts.IsTTY && opts.Stderr != nil {
			_, err := io.WriteString(opts.Stderr, "\a")
			return err
		}
		return nil
	}

	wavPath := ""
	var cleanup func()
	if kind == KindComplete && spec.CustomPath != "" {
		wavPath = spec.CustomPath
	} else {
		wavBytes, err := SynthesizeWAV(spec.Preset, kind)
		if err != nil {
			return err
		}
		tmpFile, err := os.CreateTemp("", "ytmix-sound-*.wav")
		if err != nil {
			return fmt.Errorf("create temp sound file: %w", err)
		}
		tmpPath := tmpFile.Name()
		cleanup = func() {
			_ = os.Remove(tmpPath)
		}
		if _, err := tmpFile.Write(wavBytes); err != nil {
			_ = tmpFile.Close()
			cleanup()
			return fmt.Errorf("write temp sound file: %w", err)
		}
		if err := tmpFile.Close(); err != nil {
			cleanup()
			return fmt.Errorf("close temp sound file: %w", err)
		}
		wavPath = tmpPath
	}
	if cleanup != nil {
		defer cleanup()
	}

	name, args, extraEnv, ok := resolvePlayerCommand(opts.GOOS, wavPath, opts.LookPath)
	if !ok {
		return nil
	}

	if ctx == nil {
		ctx = context.Background()
	}
	playCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	return opts.RunCmd(playCtx, name, args, extraEnv)
}

func isCI(getenv func(string) string) bool {
	if getenv == nil {
		return false
	}
	val := strings.TrimSpace(strings.ToLower(getenv("CI")))
	return val == "true" || val == "1"
}

func resolvePlayerCommand(goos, wavPath string, lookPath func(string) (string, error)) (string, []string, []string, bool) {
	switch goos {
	case "darwin":
		if _, err := lookPath("afplay"); err != nil {
			return "", nil, nil, false
		}
		return "afplay", []string{wavPath}, nil, true
	case "windows":
		if _, err := lookPath("powershell"); err != nil {
			return "", nil, nil, false
		}
		return "powershell",
			[]string{
				"-NoProfile",
				"-NonInteractive",
				"-Command",
				"(New-Object Media.SoundPlayer $env:YTMIX_SOUND_FILE).PlaySync()",
			},
			[]string{"YTMIX_SOUND_FILE=" + wavPath},
			true
	case "linux":
		candidates := []struct {
			bin  string
			args []string
		}{
			{bin: "paplay", args: []string{wavPath}},
			{bin: "pw-play", args: []string{wavPath}},
			{bin: "aplay", args: []string{"-q", wavPath}},
			{bin: "ffplay", args: []string{"-nodisp", "-autoexit", "-loglevel", "quiet", wavPath}},
		}
		for _, c := range candidates {
			if _, err := lookPath(c.bin); err == nil {
				return c.bin, c.args, nil, true
			}
		}
		return "", nil, nil, false
	default:
		return "", nil, nil, false
	}
}

func execRunCmd(ctx context.Context, name string, args []string, extraEnv []string) error {
	// #nosec G204 -- hardcoded OS audio player binary names with discrete arg slices; Windows path passed via env var.
	cmd := exec.CommandContext(ctx, name, args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	return cmd.Run()
}

// --- Pure-Go PCM Synthesis ---

func synthChime() []float64 {
	// Warm Studio Chime: gentle rising major-7th arpeggio (F4 -> A4 -> C5 -> E5).
	const totalSec = 0.78
	buf := make([]float64, int(totalSec*sampleRate))
	notes := []struct {
		freq  float64
		start float64
		dur   float64
		amp   float64
	}{
		{349.23, 0.00, 0.55, 0.30},  // F4
		{440.00, 0.075, 0.52, 0.28}, // A4
		{523.25, 0.150, 0.50, 0.28}, // C5
		{659.25, 0.225, 0.54, 0.30}, // E5
	}
	for _, n := range notes {
		mixNote(buf, n.start, n.dur, n.amp, 0.015, func(t float64) float64 {
			s := math.Sin(2 * math.Pi * n.freq * t)
			tri := triangleWave(n.freq * t)
			return 0.72*s + 0.28*tri
		})
	}
	return softLimit(buf, 0.80)
}

func synthTape() []float64 {
	// Analog Bell / Tape Cue: short warm low-mid thump + detuned A5 bell pair.
	const totalSec = 0.48
	buf := make([]float64, int(totalSec*sampleRate))

	// Short warm thump (115 Hz -> 58 Hz pitch drop over 55ms).
	thumpSamples := int(math.Round(0.055 * sampleRate))
	phase := 0.0
	for i := 0; i < thumpSamples && i < len(buf); i++ {
		t := float64(i) / sampleRate
		frac := t / 0.055
		freq := 115.0 - 57.0*frac
		phase += 2 * math.Pi * freq / sampleRate
		env := math.Exp(-t * 48.0)
		if t < 0.006 {
			env *= math.Sin(0.5 * math.Pi * (t / 0.006))
		}
		buf[i] += 0.36 * env * math.Sin(phase)
	}

	// Detuned harmonic bell (A5 880 Hz + 883 Hz + gentle E6 overtone).
	mixNote(buf, 0.025, 0.43, 0.32, 0.008, func(t float64) float64 {
		b1 := math.Sin(2 * math.Pi * 880.0 * t)
		b2 := math.Sin(2 * math.Pi * 883.0 * t)
		overtone := 0.18 * math.Exp(-t*14.0) * math.Sin(2*math.Pi*1318.51*t)
		return 0.45*b1 + 0.45*b2 + overtone
	})
	return softLimit(buf, 0.80)
}

func synthDing() []float64 {
	// Minimal Two-Tone Ding: crisp perfect fifth (G4 -> D5).
	const totalSec = 0.40
	buf := make([]float64, int(totalSec*sampleRate))
	mixNote(buf, 0.00, 0.24, 0.36, 0.008, func(t float64) float64 {
		return math.Sin(2 * math.Pi * 392.00 * t) // G4
	})
	mixNote(buf, 0.095, 0.29, 0.38, 0.008, func(t float64) float64 {
		return math.Sin(2 * math.Pi * 587.33 * t) // D5
	})
	return softLimit(buf, 0.80)
}

func synthAmbient() []float64 {
	// Ambient Chord Swell: slow zero-startle pad chord (C4 + E4 + G4 + B4).
	const totalSec = 1.15
	buf := make([]float64, int(totalSec*sampleRate))
	chord := []struct {
		freq float64
		amp  float64
	}{
		{261.63, 0.24}, // C4
		{329.63, 0.20}, // E4
		{392.00, 0.20}, // G4
		{493.88, 0.16}, // B4
	}
	const attackSec = 0.25
	for i := range buf {
		t := float64(i) / sampleRate
		var env float64
		if t < attackSec {
			x := t / attackSec
			env = 0.5 * (1 - math.Cos(math.Pi*x))
		} else {
			rem := (t - attackSec) / (totalSec - attackSec)
			if rem > 1 {
				rem = 1
			}
			env = math.Pow(1-rem, 1.8)
		}
		sum := 0.0
		for _, n := range chord {
			sum += n.amp * (0.85*math.Sin(2*math.Pi*n.freq*t) + 0.15*math.Sin(2*math.Pi*n.freq*2*t))
		}
		buf[i] = env * sum
	}
	return softLimit(buf, 0.78)
}

func synthErrorCue() []float64 {
	// Muted descending two-tone (E4 -> C4, soft triangle wave).
	const totalSec = 0.46
	buf := make([]float64, int(totalSec*sampleRate))
	mixNote(buf, 0.00, 0.22, 0.26, 0.014, func(t float64) float64 {
		return 0.65*triangleWave(329.63*t) + 0.35*math.Sin(2*math.Pi*329.63*t) // E4
	})
	mixNote(buf, 0.15, 0.29, 0.24, 0.014, func(t float64) float64 {
		return 0.65*triangleWave(261.63*t) + 0.35*math.Sin(2*math.Pi*261.63*t) // C4
	})
	return softLimit(buf, 0.70)
}

func mixNote(buf []float64, startSec, durSec, amp, attackSec float64, wave func(t float64) float64) {
	startIdx := int(startSec * sampleRate)
	numSamples := int(durSec * sampleRate)
	for i := 0; i < numSamples; i++ {
		idx := startIdx + i
		if idx < 0 || idx >= len(buf) {
			continue
		}
		t := float64(i) / sampleRate
		var env float64
		if t < attackSec && attackSec > 0 {
			env = t / attackSec
		} else {
			decayFrac := (t - attackSec) / math.Max(0.001, durSec-attackSec)
			env = math.Exp(-4.5 * decayFrac)
		}
		// Smooth tail fade in the final 15ms to prevent clicks.
		if rem := durSec - t; rem < 0.015 {
			env *= math.Max(0, rem/0.015)
		}
		buf[idx] += amp * env * wave(t)
	}
}

func triangleWave(cycles float64) float64 {
	frac := cycles - math.Floor(cycles)
	if frac < 0.25 {
		return 4 * frac
	}
	if frac < 0.75 {
		return 2 - 4*frac
	}
	return 4*frac - 4
}

func softLimit(samples []float64, ceiling float64) []float64 {
	peak := 0.0
	for _, s := range samples {
		if a := math.Abs(s); a > peak {
			peak = a
		}
	}
	if peak > ceiling && peak > 0 {
		scale := ceiling / peak
		for i := range samples {
			samples[i] *= scale
		}
	}
	return samples
}

func encodeWAV(samples []float64) []byte {
	dataSize := len(samples) * (bitsPerSample / 8) * numChannels
	var buf bytes.Buffer
	buf.Grow(44 + dataSize)

	writeU32 := func(v uint32) {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], v)
		_, _ = buf.Write(b[:])
	}
	writeU16 := func(v uint16) {
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], v)
		_, _ = buf.Write(b[:])
	}

	// RIFF header
	_, _ = buf.WriteString("RIFF")
	// #nosec G115 -- synthesized cues are <2s (~100KB), well within uint32 bounds.
	writeU32(uint32(36 + dataSize))
	_, _ = buf.WriteString("WAVE")

	// fmt subchunk
	_, _ = buf.WriteString("fmt ")
	writeU32(16) // PCM subchunk size
	writeU16(1)  // PCM format
	writeU16(numChannels)
	writeU32(sampleRate)
	writeU32(sampleRate * numChannels * (bitsPerSample / 8))
	writeU16(numChannels * (bitsPerSample / 8))
	writeU16(bitsPerSample)

	// data subchunk
	_, _ = buf.WriteString("data")
	// #nosec G115 -- synthesized cues are <2s (~100KB), well within uint32 bounds.
	writeU32(uint32(dataSize))

	var sampleBytes [2]byte
	for _, s := range samples {
		clamped := math.Max(-1.0, math.Min(1.0, s))
		pcm := int16(math.Round(clamped * 32767.0))
		// #nosec G115 -- intentional two's complement bit cast for little-endian signed 16-bit PCM.
		binary.LittleEndian.PutUint16(sampleBytes[:], uint16(pcm))
		_, _ = buf.Write(sampleBytes[:])
	}
	return buf.Bytes()
}
