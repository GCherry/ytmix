package mixjob

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/render"
)

func TestNewOpaqueID(t *testing.T) {
	id1, err := NewOpaqueID("job")
	if err != nil {
		t.Fatalf("NewOpaqueID: %v", err)
	}
	id2, err := NewOpaqueID("job")
	if err != nil {
		t.Fatalf("NewOpaqueID second call: %v", err)
	}
	if !strings.HasPrefix(id1, "job_") || len(id1) != len("job_")+24 {
		t.Fatalf("unexpected ID format: %q", id1)
	}
	if id1 == id2 {
		t.Fatalf("expected unique opaque IDs, got duplicate %q", id1)
	}
}

func TestManagerConcurrentStartConflictAndRelease(t *testing.T) {
	gate := make(chan struct{})
	started := make(chan struct{}, 1)

	mgr := NewManager(ManagerConfig{
		RunFn: func(ctx context.Context, _ mixer.MixPlan, _ mixer.TelemetrySink, _ func(string) (string, error), _ mixer.CommandRunner, _ mixer.StreamRunner) error {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-gate:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	defer mgr.Close()

	const callers = 8
	var (
		wg        sync.WaitGroup
		succeeded atomic.Int32
		busyCount atomic.Int32
		winnerMu  sync.Mutex
		winner    *Job
	)

	wg.Add(callers)
	for range callers {
		go func() {
			defer wg.Done()
			job, err := mgr.Start(StartSpec{
				Plan: mixer.MixPlan{Path: render.PathC, OutPath: "out.mp4", TimestampsPath: "timestamps.txt"},
			})
			if err == nil {
				succeeded.Add(1)
				winnerMu.Lock()
				winner = job
				winnerMu.Unlock()
				return
			}
			if errors.Is(err, ErrBusy) {
				busyCount.Add(1)
				return
			}
			t.Errorf("unexpected Start error: %v", err)
		}()
	}
	wg.Wait()

	if succeeded.Load() != 1 || busyCount.Load() != callers-1 {
		t.Fatalf("expected 1 winner and %d ErrBusy, got %d winners and %d busy", callers-1, succeeded.Load(), busyCount.Load())
	}
	if err := mgr.CheckCanAccept(); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected CheckCanAccept ErrBusy while running, got %v", err)
	}

	<-started
	close(gate)
	<-winner.Done()

	if err := mgr.CheckCanAccept(); err != nil {
		t.Fatalf("expected CheckCanAccept nil after completion, got %v", err)
	}
	snap := winner.Snapshot()
	if snap.Status != StatusComplete || snap.Progress != 100 || snap.FinishedAt == nil {
		t.Fatalf("unexpected terminal snapshot: %+v", snap)
	}
}

func TestManagerPrepareFailureRollsBackActiveSlot(t *testing.T) {
	var evicted []string
	mgr := NewManager(ManagerConfig{
		MaxJobs: 2,
		OnEvict: func(id string) { evicted = append(evicted, id) },
		RunFn: func(context.Context, mixer.MixPlan, mixer.TelemetrySink, func(string) (string, error), mixer.CommandRunner, mixer.StreamRunner) error {
			return nil
		},
	})
	defer mgr.Close()

	// Fill the ring to capacity first.
	for range 2 {
		j, err := mgr.Start(StartSpec{Plan: mixer.MixPlan{Path: render.PathA}})
		if err != nil {
			t.Fatalf("seed Start: %v", err)
		}
		<-j.Done()
	}

	prepErr := errors.New("snapshot failed")
	_, err := mgr.Start(StartSpec{
		ID:   "job_fail_prep",
		Plan: mixer.MixPlan{Path: render.PathA},
		Prepare: func(*Job) error {
			return prepErr
		},
	})
	if !errors.Is(err, prepErr) {
		t.Fatalf("expected prepErr, got %v", err)
	}
	if len(evicted) != 0 {
		t.Fatalf("expected no eviction when Prepare fails, got %v", evicted)
	}
	if mgr.ActiveJobID() != "" {
		t.Fatalf("expected active slot released on Prepare failure, got %q", mgr.ActiveJobID())
	}
	if _, ok := mgr.Get("job_fail_prep"); ok {
		t.Fatal("failed Prepare job should not be retained")
	}

	// Next job should succeed immediately.
	j3, err := mgr.Start(StartSpec{Plan: mixer.MixPlan{Path: render.PathA}})
	if err != nil {
		t.Fatalf("Start after failed Prepare: %v", err)
	}
	<-j3.Done()
}

func TestManagerCancelRunningAndAlreadyFinished(t *testing.T) {
	started := make(chan struct{})
	mgr := NewManager(ManagerConfig{
		RunFn: func(ctx context.Context, _ mixer.MixPlan, _ mixer.TelemetrySink, _ func(string) (string, error), _ mixer.CommandRunner, _ mixer.StreamRunner) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	defer mgr.Close()

	if _, _, err := mgr.Cancel(context.Background(), "missing", 50*time.Millisecond); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	job, err := mgr.Start(StartSpec{Plan: mixer.MixPlan{Path: render.PathD}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-started

	snap, alreadyFinished, err := mgr.Cancel(context.Background(), job.ID(), time.Second)
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if alreadyFinished {
		t.Fatal("expected alreadyFinished=false on running job")
	}
	if snap.Status != StatusCancelled || !snap.CancelRequested {
		t.Fatalf("expected cancelled snapshot, got %+v", snap)
	}

	// Second cancel reports alreadyFinished=true.
	snap2, alreadyFinished2, err := mgr.Cancel(context.Background(), job.ID(), time.Second)
	if err != nil {
		t.Fatalf("second Cancel: %v", err)
	}
	if !alreadyFinished2 || snap2.Status != StatusCancelled {
		t.Fatalf("expected alreadyFinished=true cancelled, got alreadyFinished=%v snap=%+v", alreadyFinished2, snap2)
	}
}

func TestManagerRingEvictionAndOnEvict(t *testing.T) {
	var (
		mu      sync.Mutex
		evicted []string
	)
	mgr := NewManager(ManagerConfig{
		MaxJobs: 2,
		OnEvict: func(id string) {
			mu.Lock()
			evicted = append(evicted, id)
			mu.Unlock()
		},
		RunFn: func(context.Context, mixer.MixPlan, mixer.TelemetrySink, func(string) (string, error), mixer.CommandRunner, mixer.StreamRunner) error {
			return nil
		},
	})
	defer mgr.Close()

	ids := make([]string, 0, 4)
	for range 4 {
		j, err := mgr.Start(StartSpec{Plan: mixer.MixPlan{Path: render.PathB}})
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		<-j.Done()
		ids = append(ids, j.ID())
	}

	mu.Lock()
	gotEvicted := append([]string(nil), evicted...)
	mu.Unlock()

	if len(gotEvicted) != 2 || gotEvicted[0] != ids[0] || gotEvicted[1] != ids[1] {
		t.Fatalf("expected evicted %v, got %v", ids[:2], gotEvicted)
	}
	if _, ok := mgr.Get(ids[0]); ok {
		t.Fatalf("expected %s to be evicted", ids[0])
	}
	if _, ok := mgr.Get(ids[2]); !ok {
		t.Fatalf("expected %s to remain retained", ids[2])
	}
	if _, ok := mgr.Get(ids[3]); !ok {
		t.Fatalf("expected %s to remain retained", ids[3])
	}
}

func TestManagerCloseDrainsAndRejectsNewJobs(t *testing.T) {
	started := make(chan struct{})
	var finished atomic.Bool

	mgr := NewManager(ManagerConfig{
		RunFn: func(ctx context.Context, _ mixer.MixPlan, _ mixer.TelemetrySink, _ func(string) (string, error), _ mixer.CommandRunner, _ mixer.StreamRunner) error {
			close(started)
			<-ctx.Done()
			time.Sleep(15 * time.Millisecond)
			finished.Store(true)
			return ctx.Err()
		},
	})

	job, err := mgr.Start(StartSpec{Plan: mixer.MixPlan{Path: render.PathA}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-started

	mgr.Close()
	if !finished.Load() {
		t.Fatal("expected Close() to wait for running goroutine to drain")
	}
	if snap := job.Snapshot(); snap.Status != StatusCancelled {
		t.Fatalf("expected StatusCancelled after Close(), got %q", snap.Status)
	}
	if err := mgr.CheckCanAccept(); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed after Close(), got %v", err)
	}
	if _, err := mgr.Start(StartSpec{Plan: mixer.MixPlan{Path: render.PathA}}); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected Start ErrClosed after Close(), got %v", err)
	}
}

func TestTelemetrySnapshotReductionAndThrottle(t *testing.T) {
	var mu sync.Mutex
	curTime := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return curTime
	}
	advance := func(d time.Duration) {
		mu.Lock()
		curTime = curTime.Add(d)
		mu.Unlock()
	}

	var emittedProgressPcts []int
	var finishedSnap Snapshot

	mgr := NewManager(ManagerConfig{
		Now: nowFn,
		RunWithTracksFn: func(_ context.Context, _ mixer.MixPlan, _ []mixer.Track, sink mixer.TelemetrySink, _ func(string) (string, error), _ mixer.CommandRunner, _ mixer.StreamRunner) error {
			est := &render.MixEstimate{MixDurationSec: 120, PointSec: 40}
			sink(mixer.TelemetryEvent{
				Kind:              mixer.EventStep,
				Step:              2,
				TotalSteps:        5,
				Progress:          10,
				Message:           "Merging audio",
				Detail:            "2 Tracks",
				EstimatedTotalSec: 40,
				RemainingSec:      36,
				Estimate:          est,
			})
			// First progress always emits.
			sink(mixer.TelemetryEvent{
				Kind:              mixer.EventProgress,
				Step:              5,
				TotalSteps:        5,
				Progress:          20,
				Substage:          "encode",
				OutTimeSec:        24,
				TotalDurationSec:  120,
				Speed:             "2.0x",
				EstimatedTotalSec: 40,
				RemainingSec:      30,
			})
			// +2% after 50ms should be throttled.
			advance(50 * time.Millisecond)
			sink(mixer.TelemetryEvent{
				Kind:     mixer.EventProgress,
				Step:     5,
				Progress: 22,
				Speed:    "2.1x",
			})
			// +5% jump from last emitted (20 -> 25) should emit.
			advance(50 * time.Millisecond)
			sink(mixer.TelemetryEvent{
				Kind:     mixer.EventProgress,
				Step:     5,
				Progress: 25,
				Speed:    "2.2x",
			})
			// 99% always emits immediately.
			sink(mixer.TelemetryEvent{
				Kind:     mixer.EventProgress,
				Step:     5,
				Progress: 99,
				Speed:    "2.5x",
			})
			sink(mixer.TelemetryEvent{
				Kind:       mixer.EventDone,
				Step:       5,
				TotalSteps: 5,
				Progress:   100,
				Message:    "Done! Custom completion.",
			})
			return nil
		},
	})
	defer mgr.Close()

	job, err := mgr.Start(StartSpec{
		Plan:              mixer.MixPlan{Path: render.PathB, OutPath: "mix.mp4", TimestampsPath: "timestamps.txt"},
		Tracks:            []mixer.Track{{Path: "a.mp3"}, {Path: "b.mp3"}},
		UseExplicitTracks: true,
		OnEvent: func(ev mixer.TelemetryEvent, _ Snapshot, emitProgress bool) {
			if ev.Kind == mixer.EventProgress && emitProgress {
				emittedProgressPcts = append(emittedProgressPcts, ev.Progress)
			}
		},
		OnFinish: func(snap Snapshot, _ error) {
			finishedSnap = snap
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-job.Done()

	wantPcts := []int{20, 25, 99}
	if len(emittedProgressPcts) != len(wantPcts) {
		t.Fatalf("expected throttled progress %v, got %v", wantPcts, emittedProgressPcts)
	}
	for i := range wantPcts {
		if emittedProgressPcts[i] != wantPcts[i] {
			t.Fatalf("expected throttled progress %v, got %v", wantPcts, emittedProgressPcts)
		}
	}

	if finishedSnap.Status != StatusComplete || finishedSnap.Progress != 100 || finishedSnap.TrackCount != 2 {
		t.Fatalf("unexpected finished snapshot: %+v", finishedSnap)
	}
	if finishedSnap.Message != "Done! Custom completion." {
		t.Fatalf("expected Done message preserved, got %q", finishedSnap.Message)
	}
	if finishedSnap.Estimate == nil || finishedSnap.Estimate.MixDurationSec != 120 {
		t.Fatalf("expected Estimate preserved, got %+v", finishedSnap.Estimate)
	}
}

func TestManagerFailedRenderTransitionsToFailed(t *testing.T) {
	boom := errors.New("ffmpeg exited 1")
	mgr := NewManager(ManagerConfig{
		RunFn: func(context.Context, mixer.MixPlan, mixer.TelemetrySink, func(string) (string, error), mixer.CommandRunner, mixer.StreamRunner) error {
			return boom
		},
	})
	defer mgr.Close()

	job, err := mgr.Start(StartSpec{Plan: mixer.MixPlan{Path: render.PathC}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-job.Done()

	snap := job.Snapshot()
	if snap.Status != StatusFailed || snap.Error != boom.Error() || !strings.Contains(snap.Message, boom.Error()) {
		t.Fatalf("unexpected failed snapshot: %+v", snap)
	}
}
