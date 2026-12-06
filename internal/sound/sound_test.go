package sound

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseSpec(t *testing.T) {
	tmpDir := t.TempDir()
	validWAV := filepath.Join(tmpDir, "custom.wav")
	if err := os.WriteFile(validWAV, []byte("RIFF"), 0o600); err != nil {
		t.Fatalf("write temp wav: %v", err)
	}
	nonWAV := filepath.Join(tmpDir, "clip.mp3")
	if err := os.WriteFile(nonWAV, []byte("ID3"), 0o600); err != nil {
		t.Fatalf("write temp mp3: %v", err)
	}
	dirWithWAVExt := filepath.Join(tmpDir, "folder.wav")
	if err := os.Mkdir(dirWithWAVExt, 0o750); err != nil {
		t.Fatalf("mkdir dir.wav: %v", err)
	}

	tests := []struct {
		name        string
		raw         string
		wantPreset  string
		wantCustom  string
		wantEnabled bool
		wantErr     bool
	}{
		{name: "empty disables", raw: "", wantPreset: PresetNone, wantEnabled: false},
		{name: "none disables", raw: "none", wantPreset: PresetNone, wantEnabled: false},
		{name: "case insensitive preset", raw: " CHIME ", wantPreset: PresetChime, wantEnabled: true},
		{name: "tape preset", raw: "tape", wantPreset: PresetTape, wantEnabled: true},
		{name: "ding preset", raw: "ding", wantPreset: PresetDing, wantEnabled: true},
		{name: "ambient preset", raw: "ambient", wantPreset: PresetAmbient, wantEnabled: true},
		{name: "bell preset", raw: "bell", wantPreset: PresetBell, wantEnabled: true},
		{name: "valid custom wav", raw: validWAV, wantCustom: validWAV, wantEnabled: true},
		{name: "unknown preset", raw: "laser", wantErr: true},
		{name: "non wav file", raw: nonWAV, wantErr: true},
		{name: "missing wav file", raw: filepath.Join(tmpDir, "missing.wav"), wantErr: true},
		{name: "directory with wav suffix", raw: dirWithWAVExt, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := ParseSpec(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseSpec(%q) expected error, got %+v", tc.raw, spec)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSpec(%q) unexpected error: %v", tc.raw, err)
			}
			if spec.Preset != tc.wantPreset {
				t.Errorf("Preset = %q, want %q", spec.Preset, tc.wantPreset)
			}
			if spec.CustomPath != tc.wantCustom {
				t.Errorf("CustomPath = %q, want %q", spec.CustomPath, tc.wantCustom)
			}
			if spec.Enabled() != tc.wantEnabled {
				t.Errorf("Enabled() = %v, want %v", spec.Enabled(), tc.wantEnabled)
			}
		})
	}
}

func TestSynthesizeWAV(t *testing.T) {
	cases := []struct {
		name   string
		preset string
		kind   Kind
	}{
		{name: "chime", preset: PresetChime, kind: KindComplete},
		{name: "tape", preset: PresetTape, kind: KindComplete},
		{name: "ding", preset: PresetDing, kind: KindComplete},
		{name: "ambient", preset: PresetAmbient, kind: KindComplete},
		{name: "error cue", preset: PresetChime, kind: KindError},
		{name: "error cue with empty preset", preset: "", kind: KindError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := SynthesizeWAV(tc.preset, tc.kind)
			if err != nil {
				t.Fatalf("SynthesizeWAV(%q, %v) error: %v", tc.preset, tc.kind, err)
			}
			if len(data) <= 44 {
				t.Fatalf("WAV too short: %d bytes", len(data))
			}
			if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
				t.Fatalf("invalid RIFF/WAVE header: %q / %q", data[0:4], data[8:12])
			}
			if string(data[12:16]) != "fmt " || string(data[36:40]) != "data" {
				t.Fatalf("invalid subchunk headers")
			}
			gotRate := binary.LittleEndian.Uint32(data[24:28])
			if gotRate != sampleRate {
				t.Errorf("sample rate = %d, want %d", gotRate, sampleRate)
			}
			gotBits := binary.LittleEndian.Uint16(data[34:36])
			if gotBits != bitsPerSample {
				t.Errorf("bitsPerSample = %d, want %d", gotBits, bitsPerSample)
			}
			dataSize := binary.LittleEndian.Uint32(data[40:44])
			if int(dataSize) != len(data)-44 {
				t.Errorf("dataSize = %d, want %d", dataSize, len(data)-44)
			}
			durSec := float64(dataSize) / float64(sampleRate*numChannels*(bitsPerSample/8))
			if durSec <= 0.1 || durSec > 2.0 {
				t.Errorf("duration = %.3fs, want within (0.1s, 2.0s]", durSec)
			}

			// Verify non-zero audio energy in PCM payload.
			nonZero := 0
			for i := 44; i+1 < len(data); i += 2 {
				sample := int16(binary.LittleEndian.Uint16(data[i : i+2]))
				if sample != 0 {
					nonZero++
				}
			}
			if nonZero == 0 {
				t.Errorf("synthesized WAV has zero audio energy")
			}
		})
	}

	if _, err := SynthesizeWAV("unknown", KindComplete); err == nil {
		t.Fatalf("expected error for unknown preset")
	}
}

func TestPlayBellAndCISuppression(t *testing.T) {
	var stderr bytes.Buffer
	err := Play(context.Background(), Spec{Preset: PresetBell}, KindComplete, Options{
		IsTTY:  true,
		Stderr: &stderr,
		Getenv: func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("Play bell error: %v", err)
	}
	if stderr.String() != "\a" {
		t.Fatalf("stderr = %q, want \\a", stderr.String())
	}

	// Non-TTY skips bell so piped output stays clean.
	stderr.Reset()
	err = Play(context.Background(), Spec{Preset: PresetBell}, KindComplete, Options{
		IsTTY:  false,
		Stderr: &stderr,
		Getenv: func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("Play bell non-TTY error: %v", err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected empty stderr on non-TTY, got %q", stderr.String())
	}

	// CI=true suppresses all playback.
	called := false
	err = Play(context.Background(), Spec{Preset: PresetChime}, KindComplete, Options{
		GOOS: "darwin",
		Getenv: func(k string) string {
			if k == "CI" {
				return "true"
			}
			return ""
		},
		LookPath: func(bin string) (string, error) {
			return "/usr/bin/" + bin, nil
		},
		RunCmd: func(context.Context, string, []string, []string) error {
			called = true
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Play in CI error: %v", err)
	}
	if called {
		t.Fatalf("expected CI=true to suppress audio playback")
	}
}

func TestPlayOSCommandSelection(t *testing.T) {
	tests := []struct {
		name      string
		goos      string
		avail     map[string]bool
		wantBin   string
		wantEnv   bool
		wantNoRun bool
	}{
		{
			name:    "darwin uses afplay",
			goos:    "darwin",
			avail:   map[string]bool{"afplay": true},
			wantBin: "afplay",
		},
		{
			name:    "windows uses powershell with env var",
			goos:    "windows",
			avail:   map[string]bool{"powershell": true},
			wantBin: "powershell",
			wantEnv: true,
		},
		{
			name:    "linux prefers paplay",
			goos:    "linux",
			avail:   map[string]bool{"paplay": true, "pw-play": true, "aplay": true, "ffplay": true},
			wantBin: "paplay",
		},
		{
			name:    "linux falls back to pw-play",
			goos:    "linux",
			avail:   map[string]bool{"pw-play": true, "aplay": true},
			wantBin: "pw-play",
		},
		{
			name:    "linux falls back to aplay",
			goos:    "linux",
			avail:   map[string]bool{"aplay": true, "ffplay": true},
			wantBin: "aplay",
		},
		{
			name:    "linux falls back to ffplay",
			goos:    "linux",
			avail:   map[string]bool{"ffplay": true},
			wantBin: "ffplay",
		},
		{
			name:      "linux with no player is non-fatal no-op",
			goos:      "linux",
			avail:     map[string]bool{},
			wantNoRun: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotBin string
			var gotEnv []string
			var gotWAVExists bool
			var gotWAVPath string
			ran := false

			err := Play(context.Background(), Spec{Preset: PresetChime}, KindComplete, Options{
				GOOS:    tc.goos,
				Getenv:  func(string) string { return "" },
				Timeout: 2 * time.Second,
				LookPath: func(bin string) (string, error) {
					if tc.avail[bin] {
						return "/usr/bin/" + bin, nil
					}
					return "", errors.New("not found")
				},
				RunCmd: func(ctx context.Context, name string, args []string, extraEnv []string) error {
					ran = true
					gotBin = name
					gotEnv = extraEnv
					if _, hasDeadline := ctx.Deadline(); !hasDeadline {
						t.Errorf("expected bounded timeout deadline on playback context")
					}
					if tc.wantEnv {
						for _, kv := range extraEnv {
							if strings.HasPrefix(kv, "YTMIX_SOUND_FILE=") {
								gotWAVPath = strings.TrimPrefix(kv, "YTMIX_SOUND_FILE=")
							}
						}
					} else if len(args) > 0 {
						gotWAVPath = args[len(args)-1]
					}
					if gotWAVPath != "" {
						if _, statErr := os.Stat(gotWAVPath); statErr == nil {
							gotWAVExists = true
						}
					}
					return nil
				},
			})
			if err != nil {
				t.Fatalf("Play error: %v", err)
			}
			if tc.wantNoRun {
				if ran {
					t.Fatalf("expected no command to run, got %q", gotBin)
				}
				return
			}
			if !ran {
				t.Fatalf("expected command %q to run", tc.wantBin)
			}
			if gotBin != tc.wantBin {
				t.Errorf("bin = %q, want %q", gotBin, tc.wantBin)
			}
			if tc.wantEnv && len(gotEnv) == 0 {
				t.Errorf("expected YTMIX_SOUND_FILE env var on windows")
			}
			if !gotWAVExists {
				t.Errorf("expected temp WAV file %q to exist during playback", gotWAVPath)
			}
			if gotWAVPath != "" {
				if _, statErr := os.Stat(gotWAVPath); !os.IsNotExist(statErr) {
					t.Errorf("expected temp WAV file %q to be cleaned up after playback", gotWAVPath)
				}
			}
		})
	}
}

func TestPlayCustomWAVCompleteVsErrorCue(t *testing.T) {
	tmpDir := t.TempDir()
	customWAV := filepath.Join(tmpDir, "my-chime.wav")
	if err := os.WriteFile(customWAV, []byte("RIFFcustom"), 0o600); err != nil {
		t.Fatalf("write custom wav: %v", err)
	}
	spec := Spec{CustomPath: customWAV}

	// Complete plays custom file directly (and does not delete it).
	var gotCompletePath string
	err := Play(context.Background(), spec, KindComplete, Options{
		GOOS:     "darwin",
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "/usr/bin/afplay", nil },
		RunCmd: func(_ context.Context, _ string, args []string, _ []string) error {
			gotCompletePath = args[0]
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Play custom complete error: %v", err)
	}
	if gotCompletePath != customWAV {
		t.Errorf("complete path = %q, want %q", gotCompletePath, customWAV)
	}
	if _, err := os.Stat(customWAV); err != nil {
		t.Fatalf("custom WAV file should not be deleted: %v", err)
	}

	// Error plays synthesized error cue temp file instead of custom success file.
	var gotErrorPath string
	err = Play(context.Background(), spec, KindError, Options{
		GOOS:     "darwin",
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "/usr/bin/afplay", nil },
		RunCmd: func(_ context.Context, _ string, args []string, _ []string) error {
			gotErrorPath = args[0]
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Play custom error cue error: %v", err)
	}
	if gotErrorPath == customWAV || gotErrorPath == "" {
		t.Errorf("expected synthesized temp WAV for error cue, got %q", gotErrorPath)
	}
}
