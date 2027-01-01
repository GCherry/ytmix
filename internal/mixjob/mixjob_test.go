package mixjob

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
		RunFn: func(ctx context.Context, _ mixer.MixPlan, _ mixer.TelemetrySink, _ func(string) (string, error), _ mixer.MediaExecutor) error {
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
				SessionID: "sess_1",
				Plan:      mixer.MixPlan{Path: render.PathC, OutPath: "out.mp4", TimestampsPath: "timestamps.txt"},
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
	if got := mgr.ActiveSessionID(); got != "sess_1" {
		t.Fatalf("ActiveSessionID() = %q, want sess_1", got)
	}

	<-started
	close(gate)
	<-winner.Done()

	if err := mgr.CheckCanAccept(); err != nil {
		t.Fatalf("expected CheckCanAccept nil after completion, got %v", err)
	}
	if got := mgr.ActiveSessionID(); got != "" {
		t.Fatalf("expected empty ActiveSessionID after completion, got %q", got)
	}
	snap := winner.Snapshot()
	if snap.Status != StatusComplete || snap.Progress != 100 || snap.FinishedAt == nil {
		t.Fatalf("unexpected terminal snapshot: %+v", snap)
	}
}

func TestManagerPreserveCollidingOutputsAndFailureRollback(t *testing.T) {
	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "output.mp4")
	tsPath := filepath.Join(outDir, "timestamps.txt")

	ws1 := t.TempDir()
	ws2 := t.TempDir()
	wsBadParent := t.TempDir()
	wsBadFile := filepath.Join(wsBadParent, "not-a-dir")
	if err := os.WriteFile(wsBadFile, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}

	var (
		mu      sync.Mutex
		mp4Body = "MP4_JOB_1"
		tsBody  = "00:00 Alpha\n"
		evicted []string
	)
	mgr := NewManager(ManagerConfig{
		MaxJobs: 2,
		OnEvict: func(id string) {
			mu.Lock()
			evicted = append(evicted, id)
			mu.Unlock()
		},
		RunFn: func(_ context.Context, plan mixer.MixPlan, _ mixer.TelemetrySink, _ func(string) (string, error), _ mixer.MediaExecutor) error {
			mu.Lock()
			m, ts := mp4Body, tsBody
			mu.Unlock()
			if err := os.WriteFile(plan.OutPath, []byte(m), 0o600); err != nil {
				return err
			}
			return os.WriteFile(plan.TimestampsPath, []byte(ts), 0o600)
		},
	})
	defer mgr.Close()

	j1, err := mgr.Start(StartSpec{
		ID:                       "job_1",
		SessionID:                "sess_1",
		WorkspaceDir:             ws1,
		OutName:                  "output.mp4",
		TimestampsName:           "timestamps.txt",
		PreserveCollidingOutputs: true,
		Plan:                     mixer.MixPlan{Path: render.PathA, OutPath: outPath, TimestampsPath: tsPath},
	})
	if err != nil {
		t.Fatalf("job_1 Start: %v", err)
	}
	<-j1.Done()

	mu.Lock()
	mp4Body = "MP4_JOB_2"
	tsBody = "00:00 Beta\n"
	mu.Unlock()

	j2, err := mgr.Start(StartSpec{
		ID:                       "job_2",
		SessionID:                "sess_2",
		WorkspaceDir:             ws2,
		OutName:                  "output.mp4",
		TimestampsName:           "timestamps.txt",
		PreserveCollidingOutputs: true,
		Plan:                     mixer.MixPlan{Path: render.PathA, OutPath: outPath, TimestampsPath: tsPath},
	})
	if err != nil {
		t.Fatalf("job_2 Start: %v", err)
	}
	<-j2.Done()

	// Job 1 snapshot must now point at independent copies inside ws1.
	snap1 := j1.Snapshot()
	if snap1.OutPath != filepath.Join(ws1, "mix.mp4") || snap1.TimestampsPath != filepath.Join(ws1, "timestamps.txt") {
		t.Fatalf("expected job_1 paths snapshotted into %s, got out=%q ts=%q", ws1, snap1.OutPath, snap1.TimestampsPath)
	}
	gotMP41, err := os.ReadFile(snap1.OutPath)
	if err != nil || string(gotMP41) != "MP4_JOB_1" {
		t.Fatalf("snapshotted job_1 mp4 = (%q, %v), want MP4_JOB_1", string(gotMP41), err)
	}
	gotTS1, err := os.ReadFile(snap1.TimestampsPath)
	if err != nil || string(gotTS1) != "00:00 Alpha\n" {
		t.Fatalf("snapshotted job_1 timestamps = (%q, %v), want 00:00 Alpha\\n", string(gotTS1), err)
	}

	// Disk target holds Job 2.
	diskMP4, err := os.ReadFile(outPath)
	if err != nil || string(diskMP4) != "MP4_JOB_2" {
		t.Fatalf("disk outPath = (%q, %v), want MP4_JOB_2", string(diskMP4), err)
	}

	// Seed a bad workspace colliding job (use a separate manager at capacity).
	mgrBad := NewManager(ManagerConfig{
		MaxJobs: 2,
		OnEvict: func(id string) {
			mu.Lock()
			evicted = append(evicted, id)
			mu.Unlock()
		},
		RunFn: func(context.Context, mixer.MixPlan, mixer.TelemetrySink, func(string) (string, error), mixer.MediaExecutor) error {
			return nil
		},
	})
	defer mgrBad.Close()

	badOut := filepath.Join(wsBadParent, "collide.mp4")
	badTS := filepath.Join(wsBadParent, "collide.txt")
	if err := os.WriteFile(badOut, []byte("OLD"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badTS, []byte("00:00 Old\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	seedBad, err := mgrBad.Start(StartSpec{
		ID:           "job_seed_bad",
		WorkspaceDir: wsBadFile,
		Plan:         mixer.MixPlan{Path: render.PathA, OutPath: badOut, TimestampsPath: badTS},
	})
	if err != nil {
		t.Fatalf("seedBad Start: %v", err)
	}
	<-seedBad.Done()

	seedOK, err := mgrBad.Start(StartSpec{
		ID:   "job_seed_ok",
		Plan: mixer.MixPlan{Path: render.PathA},
	})
	if err != nil {
		t.Fatalf("seedOK Start: %v", err)
	}
	<-seedOK.Done()

	mu.Lock()
	evicted = nil
	mu.Unlock()

	_, err = mgrBad.Start(StartSpec{
		ID:                       "job_fail_snap",
		SessionID:                "sess_fail",
		PreserveCollidingOutputs: true,
		Plan:                     mixer.MixPlan{Path: render.PathA, OutPath: badOut, TimestampsPath: badTS},
	})
	if err == nil {
		t.Fatal("expected Start to fail when prior colliding WorkspaceDir is not a directory")
	}
	if mgrBad.ActiveJobID() != "" || mgrBad.ActiveSessionID() != "" {
		t.Fatalf("expected active slot/session released on snapshot error, got job=%q session=%q", mgrBad.ActiveJobID(), mgrBad.ActiveSessionID())
	}
	mu.Lock()
	gotEvicted := append([]string(nil), evicted...)
	mu.Unlock()
	if len(gotEvicted) != 0 {
		t.Fatalf("expected no eviction when snapshot fails, got %v", gotEvicted)
	}
	if _, ok := mgrBad.Get("job_fail_snap"); ok {
		t.Fatal("failed Start job should not be retained")
	}

	// Next non-colliding Start succeeds immediately.
	jNext, err := mgrBad.Start(StartSpec{
		ID:   "job_next",
		Plan: mixer.MixPlan{Path: render.PathA, OutPath: filepath.Join(wsBadParent, "other.mp4")},
	})
	if err != nil {
		t.Fatalf("Start after failed snapshot: %v", err)
	}
	<-jNext.Done()
}

func TestManagerCancelRunningAndAlreadyFinished(t *testing.T) {
	started := make(chan struct{})
	mgr := NewManager(ManagerConfig{
		RunFn: func(ctx context.Context, _ mixer.MixPlan, _ mixer.TelemetrySink, _ func(string) (string, error), _ mixer.MediaExecutor) error {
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
		RunFn: func(context.Context, mixer.MixPlan, mixer.TelemetrySink, func(string) (string, error), mixer.MediaExecutor) error {
			return nil
		},
	})
	defer mgr.Close()

	ids := make([]string, 0, 4)
	wsDirs := make([]string, 0, 4)
	for range 4 {
		ws := t.TempDir()
		wsDirs = append(wsDirs, ws)
		j, err := mgr.Start(StartSpec{
			WorkspaceDir: ws,
			Plan:         mixer.MixPlan{Path: render.PathB},
		})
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
	if _, err := os.Stat(wsDirs[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected evicted WorkspaceDir %s removed, got err=%v", wsDirs[0], err)
	}
	if _, err := os.Stat(wsDirs[1]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected evicted WorkspaceDir %s removed, got err=%v", wsDirs[1], err)
	}
	if _, ok := mgr.Get(ids[2]); !ok {
		t.Fatalf("expected %s to remain retained", ids[2])
	}
	if _, ok := mgr.Get(ids[3]); !ok {
		t.Fatalf("expected %s to remain retained", ids[3])
	}
	if _, err := os.Stat(wsDirs[2]); err != nil {
		t.Fatalf("expected retained WorkspaceDir %s present, got err=%v", wsDirs[2], err)
	}
}

func TestManagerCloseDrainsAndRejectsNewJobs(t *testing.T) {
	started := make(chan struct{})
	var finished atomic.Bool
	ws := t.TempDir()

	mgr := NewManager(ManagerConfig{
		RunFn: func(ctx context.Context, _ mixer.MixPlan, _ mixer.TelemetrySink, _ func(string) (string, error), _ mixer.MediaExecutor) error {
			close(started)
			<-ctx.Done()
			time.Sleep(15 * time.Millisecond)
			finished.Store(true)
			return ctx.Err()
		},
	})

	job, err := mgr.Start(StartSpec{
		WorkspaceDir: ws,
		Plan:         mixer.MixPlan{Path: render.PathA},
	})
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
	if _, err := os.Stat(ws); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected WorkspaceDir %s removed on Close(), got err=%v", ws, err)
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

	ready := make(chan struct{})
	mgr := NewManager(ManagerConfig{
		Now: nowFn,
		RunWithTracksFn: func(_ context.Context, _ mixer.MixPlan, _ []mixer.Track, sink mixer.TelemetrySink, _ func(string) (string, error), _ mixer.MediaExecutor) error {
			<-ready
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
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	_, ch, done, unsub := job.Subscribe()
	defer unsub()
	if done {
		t.Fatal("expected running job not done before release")
	}
	close(ready)

	var (
		emittedProgressPcts []int
		finishedEvent       *Event
	)
	for ev := range ch {
		if ev.Kind == EventProgress {
			emittedProgressPcts = append(emittedProgressPcts, ev.Progress)
		}
		if ev.Kind == EventComplete {
			cp := ev
			finishedEvent = &cp
		}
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

	if finishedEvent == nil {
		t.Fatal("expected terminal EventComplete")
	}
	finishedSnap := finishedEvent.Snapshot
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

func TestJobSubscribeReplayBackpressureAndUnsubscribeRace(t *testing.T) {
	t.Run("latest progress overwrites history and clears on finish", func(t *testing.T) {
		s := NewEventStream[Event]()
		s.Emit(Event{Kind: EventStep, Step: 1, Message: "step 1"})
		for i := range 50 {
			s.EmitProgress(Event{Kind: EventProgress, Step: 5, Progress: i})
		}

		hist, ch, done, unsub := s.Subscribe()
		if done || ch == nil {
			t.Fatal("expected active stream subscription")
		}
		if s.SubscriberCount() != 1 {
			t.Fatalf("SubscriberCount = %d, want 1", s.SubscriberCount())
		}
		if len(hist) != 2 || hist[0].Kind != EventStep || hist[1].Kind != EventProgress || hist[1].Progress != 49 {
			t.Fatalf("expected [step 1, latest progress 49], got %+v", hist)
		}
		unsub()
		unsub() // idempotent double unsubscribe
		if s.SubscriberCount() != 0 {
			t.Fatalf("SubscriberCount after unsub = %d, want 0", s.SubscriberCount())
		}

		s.Finish(Event{Kind: EventComplete, Progress: 100})
		lateHist, lateCh, lateDone, lateUnsub := s.Subscribe()
		defer lateUnsub()
		if !lateDone || lateCh != nil {
			t.Fatal("expected finished stream to return done=true, ch=nil")
		}
		if len(lateHist) != 2 || lateHist[0].Kind != EventStep || lateHist[1].Kind != EventComplete {
			t.Fatalf("expected [step 1, complete] with no stale progress, got %+v", lateHist)
		}
	})

	t.Run("slow subscriber never blocks and still receives terminal event", func(t *testing.T) {
		s := NewEventStream[Event]()
		_, slowCh, _, slowUnsub := s.Subscribe()
		defer slowUnsub()
		_, fastCh, _, fastUnsub := s.Subscribe()
		defer fastUnsub()

		var fastGot []Event
		fastDone := make(chan struct{})
		go func() {
			defer close(fastDone)
			for ev := range fastCh {
				fastGot = append(fastGot, ev)
			}
		}()

		for i := range subscriberBufferSize + 20 {
			s.EmitProgress(Event{Kind: EventProgress, Step: 5, Progress: i})
		}
		s.Finish(Event{Kind: EventError, Error: "ffmpeg boom"})

		select {
		case <-fastDone:
		case <-time.After(2 * time.Second):
			t.Fatal("fast subscriber timed out")
		}
		if len(fastGot) == 0 || fastGot[len(fastGot)-1].Kind != EventError {
			t.Fatalf("expected fast subscriber to end with EventError, got tail=%+v", fastGot)
		}

		var slowGot []Event
		for ev := range slowCh {
			slowGot = append(slowGot, ev)
		}
		if len(slowGot) == 0 || slowGot[len(slowGot)-1].Kind != EventError || slowGot[len(slowGot)-1].Error != "ffmpeg boom" {
			t.Fatalf("expected slow subscriber to receive terminal EventError, got %+v", slowGot)
		}
	})

	t.Run("concurrent subscribe unsubscribe finish and close", func(t *testing.T) {
		for range 25 {
			s := NewEventStream[Event]()
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					_, ch, done, unsub := s.Subscribe()
					if !done && ch != nil {
						<-time.After(time.Millisecond)
					}
					unsub()
					unsub()
				})
			}
			wg.Go(func() {
				for i := range 20 {
					s.EmitProgress(Event{Kind: EventProgress, Progress: i})
				}
				s.Finish(Event{Kind: EventComplete, Progress: 100})
				s.Close()
			})
			wg.Wait()
		}
	})
}

func TestManagerFailedRenderTransitionsToFailed(t *testing.T) {
	boom := errors.New("ffmpeg exited 1")
	mgr := NewManager(ManagerConfig{
		RunFn: func(context.Context, mixer.MixPlan, mixer.TelemetrySink, func(string) (string, error), mixer.MediaExecutor) error {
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

	hist, ch, done, unsub := job.Subscribe()
	defer unsub()
	if !done || ch != nil || len(hist) != 1 || hist[0].Kind != EventError || hist[0].Error != boom.Error() {
		t.Fatalf("expected late subscriber on failed job to receive EventError, got done=%v ch=%v hist=%+v", done, ch, hist)
	}
}
