package render

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func synthClickTrackPCM(bpm, durationSec float64, sampleRate int) []byte {
	totalSamples := int(math.Round(durationSec * float64(sampleRate)))
	buf := bytes.NewBuffer(make([]byte, 0, totalSamples*8))
	beatPeriod := 60.0 / bpm
	var tmp [8]byte

	for i := 0; i < totalSamples; i++ {
		t := float64(i) / float64(sampleRate)
		phase := math.Mod(t, beatPeriod)
		var sample float64
		// Percussive kick burst (~70ms decaying 85 Hz thump + brief click transient).
		if phase < 0.08 {
			env := math.Exp(-phase * 38.0)
			kick := math.Sin(2.0 * math.Pi * (85.0 + 90.0*math.Exp(-phase*60.0)) * phase)
			click := math.Sin(2.0*math.Pi*3200.0*phase) * math.Exp(-phase*140.0)
			sample = 0.75*env*kick + 0.25*click
		}
		bits := math.Float32bits(float32(sample))
		binary.LittleEndian.PutUint32(tmp[0:4], bits)
		binary.LittleEndian.PutUint32(tmp[4:8], bits)
		buf.Write(tmp[:])
	}
	return buf.Bytes()
}

func synthAmbientDronePCM(durationSec float64, sampleRate int) []byte {
	totalSamples := int(math.Round(durationSec * float64(sampleRate)))
	buf := bytes.NewBuffer(make([]byte, 0, totalSamples*8))
	var tmp [8]byte
	for i := 0; i < totalSamples; i++ {
		t := float64(i) / float64(sampleRate)
		// Smooth constant ambient drone with zero percussive beats.
		sample := 0.25*math.Sin(2.0*math.Pi*220.0*t) + 0.15*math.Sin(2.0*math.Pi*330.0*t)
		bits := math.Float32bits(float32(sample))
		binary.LittleEndian.PutUint32(tmp[0:4], bits)
		binary.LittleEndian.PutUint32(tmp[4:8], bits)
		buf.Write(tmp[:])
	}
	return buf.Bytes()
}

func TestDetectBPMFromPCM(t *testing.T) {
	t.Run("84 BPM percussive track", func(t *testing.T) {
		pcm := synthClickTrackPCM(84.0, 12.0, vizSampleRate)
		res, err := DetectBPMFromPCM(bytes.NewReader(pcm), vizSampleRate)
		if err != nil {
			t.Fatalf("DetectBPMFromPCM error: %v", err)
		}
		if math.Abs(res.BPM-84.0) > 1.5 {
			t.Fatalf("expected BPM ~84.0 (±1.5), got %.2f (confidence=%.3f)", res.BPM, res.Confidence)
		}
		if !res.HighConfidence {
			t.Fatalf("expected HighConfidence=true for steady 84 BPM track, got confidence=%.3f", res.Confidence)
		}
	})

	t.Run("120 BPM percussive track", func(t *testing.T) {
		pcm := synthClickTrackPCM(120.0, 10.0, vizSampleRate)
		res, err := DetectBPMFromPCM(bytes.NewReader(pcm), vizSampleRate)
		if err != nil {
			t.Fatalf("DetectBPMFromPCM error: %v", err)
		}
		if math.Abs(res.BPM-120.0) > 1.5 {
			t.Fatalf("expected BPM ~120.0 (±1.5), got %.2f (confidence=%.3f)", res.BPM, res.Confidence)
		}
		if !res.HighConfidence {
			t.Fatalf("expected HighConfidence=true for steady 120 BPM track, got confidence=%.3f", res.Confidence)
		}
	})

	t.Run("beatless ambient drone stays low confidence", func(t *testing.T) {
		pcm := synthAmbientDronePCM(8.0, vizSampleRate)
		res, err := DetectBPMFromPCM(bytes.NewReader(pcm), vizSampleRate)
		if err != nil {
			t.Fatalf("DetectBPMFromPCM error: %v", err)
		}
		if res.HighConfidence {
			t.Fatalf("expected HighConfidence=false for beatless drone, got BPM=%.2f confidence=%.3f", res.BPM, res.Confidence)
		}
	})
}

func TestSnapLoopDuration(t *testing.T) {
	cases := []struct {
		name      string
		bpm       float64
		minSec    float64
		maxSec    float64
		wantBeats int
		wantDur   float64
	}{
		{name: "84 BPM snaps to 8 beats (5.71s)", bpm: 84, minSec: 3, maxSec: 10, wantBeats: 8, wantDur: 5.71},
		{name: "120 BPM snaps to 8 or 16 beats", bpm: 120, minSec: 3, maxSec: 10, wantBeats: 8, wantDur: 4.0},
		{name: "60 BPM snaps to 4 or 8 beats", bpm: 60, minSec: 3, maxSec: 10, wantBeats: 8, wantDur: 8.0},
		{name: "160 BPM snaps to 16 beats (6.0s)", bpm: 160, minSec: 3, maxSec: 10, wantBeats: 16, wantDur: 6.0},
		{name: "zero BPM falls back safely", bpm: 0, minSec: 3, maxSec: 10, wantBeats: 0, wantDur: DefaultLoopDurationSec},
		{name: "tight bounds respected", bpm: 120, minSec: 3, maxSec: 4.5, wantBeats: 8, wantDur: 4.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			beats, dur := SnapLoopDuration(tc.bpm, tc.minSec, tc.maxSec)
			if beats != tc.wantBeats || math.Abs(dur-tc.wantDur) > 0.02 {
				t.Fatalf("SnapLoopDuration(%v, %v, %v) = (%d, %.2f), want (%d, %.2f)",
					tc.bpm, tc.minSec, tc.maxSec, beats, dur, tc.wantBeats, tc.wantDur)
			}
			if dur < tc.minSec || dur > tc.maxSec {
				t.Fatalf("duration %.2f out of bounds [%v, %v]", dur, tc.minSec, tc.maxSec)
			}
		})
	}
}
