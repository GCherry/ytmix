package mixjob

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/render"
)

// DefaultMaxJobs is the default bounded ring capacity for retained Mix render jobs.
const DefaultMaxJobs = 5

// Sentinel errors returned by Manager operations.
var (
	ErrBusy     = errors.New("a Mix render is already in progress")
	ErrClosed   = errors.New("render job manager is shutting down")
	ErrNotFound = errors.New("unknown render job")
)

// Status identifies the lifecycle state of an async Mix render job.
type Status string

const (
	StatusRunning   Status = "running"
	StatusComplete  Status = "complete"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// EventKind identifies the type of replayable Mix job event emitted by EventStream.
type EventKind string

const (
	EventStep     EventKind = "step"
	EventProgress EventKind = "progress"
	EventLog      EventKind = "log"
	EventComplete EventKind = "complete"
	EventError    EventKind = "error"
)

// Event is a transport-neutral lifecycle or telemetry event delivered via Job.Subscribe.
type Event struct {
	Kind              EventKind
	Step              int
	TotalSteps        int
	Progress          int
	Message           string
	Detail            string
	Substage          string
	OutTimeSec        float64
	TotalDurationSec  float64
	Speed             string
	RemainingSec      float64
	EstimatedTotalSec float64
	Error             string
	Snapshot          Snapshot
}

// RunFunc executes the full Mix pipeline from plan.Config.AudioDir.
type RunFunc func(ctx context.Context, plan mixer.MixPlan, sink mixer.TelemetrySink, lookPath func(string) (string, error), ex mixer.MediaExecutor) error

// RunWithTracksFunc executes the full Mix pipeline using an explicit ordered Track slice.
type RunWithTracksFunc func(ctx context.Context, plan mixer.MixPlan, tracks []mixer.Track, sink mixer.TelemetrySink, lookPath func(string) (string, error), ex mixer.MediaExecutor) error

// NewOpaqueID generates a cryptographically random opaque identifier with the given prefix.
func NewOpaqueID(prefix string) (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return prefix + "_" + hex.EncodeToString(raw[:]), nil
}

// Snapshot is an immutable point-in-time view of a Mix render job and its reduced telemetry state.
type Snapshot struct {
	ID                string
	SessionID         string
	WorkspaceDir      string
	OutName           string
	TimestampsName    string
	Status            Status
	Step              int
	TotalSteps        int
	Progress          int
	Message           string
	Detail            string
	Substage          string
	OutTimeSec        float64
	TotalDurationSec  float64
	Speed             string
	RemainingSec      float64
	EstimatedTotalSec float64
	Estimate          *render.MixEstimate
	RenderingPath     string
	Segmented         bool
	OutPath           string
	TimestampsPath    string
	TrackCount        int
	CancelRequested   bool
	Error             string
	StartedAt         time.Time
	FinishedAt        *time.Time
}

// ProgressThrottle rate-limits incremental EventProgress emissions while always passing
// the first progress event, step transitions, 99% completion, >=5% jumps, >=250ms pct changes,
// and >=1s heartbeats.
type ProgressThrottle struct {
	mu             sync.Mutex
	now            func() time.Time
	lastStep       int
	lastPct        int
	lastProgressAt time.Time
}

// NewProgressThrottle creates a ProgressThrottle using now (or time.Now when nil).
func NewProgressThrottle(now func() time.Time) *ProgressThrottle {
	if now == nil {
		now = time.Now
	}
	return &ProgressThrottle{
		now:     now,
		lastPct: -1,
	}
}

// Allow reports whether a progress update for (step, progress) should be emitted.
func (t *ProgressThrottle) Allow(step, progress int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	shouldEmit := t.lastPct < 0 ||
		step != t.lastStep ||
		progress == 99 ||
		(progress != t.lastPct && (progress-t.lastPct >= 5 || now.Sub(t.lastProgressAt) >= 250*time.Millisecond)) ||
		now.Sub(t.lastProgressAt) >= time.Second
	if shouldEmit {
		t.lastStep = step
		t.lastPct = progress
		t.lastProgressAt = now
	}
	return shouldEmit
}

// Job tracks the live state, replayable event stream, optional workspace directory,
// cancellation handle, and completion signal of a single Mix render.
// Lock order: Job.mu -> EventStream.mu (strictly one-way; Manager.mu never nests Job.mu).
type Job struct {
	id             string
	sessionID      string
	workspaceDir   string
	outName        string
	timestampsName string
	renderingPath  string
	segmented      bool
	trackCount     int
	startedAt      time.Time
	cancel         context.CancelFunc
	done           chan struct{}
	stream         *EventStream[Event]
	cleanupOnce    sync.Once

	mu                sync.Mutex
	outPath           string
	timestampsPath    string
	status            Status
	step              int
	totalSteps        int
	progress          int
	message           string
	detail            string
	substage          string
	outTimeSec        float64
	totalDurationSec  float64
	speed             string
	remainingSec      float64
	estimatedTotalSec float64
	estimate          *render.MixEstimate
	cancelRequested   bool
	errMsg            string
	finishedAt        *time.Time
}

// ID returns the job's opaque identifier.
func (j *Job) ID() string {
	return j.id
}

// Done returns a channel that closes once the job finishes.
func (j *Job) Done() <-chan struct{} {
	return j.done
}

// Subscribe attaches a live subscriber to the job's replayable event stream.
func (j *Job) Subscribe() (history []Event, ch <-chan Event, done bool, unsubscribe func()) {
	return j.stream.Subscribe()
}

// SubscriberCount reports the number of currently attached live event subscribers.
func (j *Job) SubscriberCount() int {
	return j.stream.SubscriberCount()
}

// Cancel requests cancellation of the job's execution context.
func (j *Job) Cancel() {
	j.mu.Lock()
	if j.status == StatusRunning {
		j.cancelRequested = true
	}
	cancelFn := j.cancel
	j.mu.Unlock()
	if cancelFn != nil {
		cancelFn()
	}
}

// Snapshot returns a deep copy of the job's current state.
func (j *Job) Snapshot() Snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.snapshotLocked()
}

func (j *Job) cleanup() {
	j.cleanupOnce.Do(func() {
		j.stream.Close()
		if j.workspaceDir != "" {
			os.RemoveAll(j.workspaceDir)
		}
	})
}

func (j *Job) snapshotLocked() Snapshot {
	var estCopy *render.MixEstimate
	if j.estimate != nil {
		cp := *j.estimate
		estCopy = &cp
	}
	var finCopy *time.Time
	if j.finishedAt != nil {
		t := *j.finishedAt
		finCopy = &t
	}
	return Snapshot{
		ID:                j.id,
		SessionID:         j.sessionID,
		WorkspaceDir:      j.workspaceDir,
		OutName:           j.outName,
		TimestampsName:    j.timestampsName,
		Status:            j.status,
		Step:              j.step,
		TotalSteps:        j.totalSteps,
		Progress:          j.progress,
		Message:           j.message,
		Detail:            j.detail,
		Substage:          j.substage,
		OutTimeSec:        j.outTimeSec,
		TotalDurationSec:  j.totalDurationSec,
		Speed:             j.speed,
		RemainingSec:      j.remainingSec,
		EstimatedTotalSec: j.estimatedTotalSec,
		Estimate:          estCopy,
		RenderingPath:     j.renderingPath,
		Segmented:         j.segmented,
		OutPath:           j.outPath,
		TimestampsPath:    j.timestampsPath,
		TrackCount:        j.trackCount,
		CancelRequested:   j.cancelRequested,
		Error:             j.errMsg,
		StartedAt:         j.startedAt,
		FinishedAt:        finCopy,
	}
}

func (j *Job) applyTelemetry(ev mixer.TelemetryEvent, emitProgress bool) Snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status != StatusRunning {
		return j.snapshotLocked()
	}
	if ev.TotalSteps > 0 {
		j.totalSteps = ev.TotalSteps
	}
	switch ev.Kind {
	case mixer.EventStep:
		j.step = ev.Step
		j.progress = ev.Progress
		j.message = ev.Message
		j.detail = ev.Detail
		j.substage = ev.Substage
		if ev.RemainingSec >= 0 {
			j.remainingSec = ev.RemainingSec
		}
		if ev.EstimatedTotalSec > 0 {
			j.estimatedTotalSec = ev.EstimatedTotalSec
		}
		if ev.Estimate != nil {
			cp := *ev.Estimate
			j.estimate = &cp
			if cp.MixDurationSec > 0 {
				j.totalDurationSec = cp.MixDurationSec
			}
		}
		j.stream.Emit(Event{
			Kind:              EventStep,
			Step:              ev.Step,
			TotalSteps:        ev.TotalSteps,
			Progress:          ev.Progress,
			Message:           ev.Message,
			Detail:            ev.Detail,
			Substage:          ev.Substage,
			RemainingSec:      ev.RemainingSec,
			EstimatedTotalSec: ev.EstimatedTotalSec,
		})
	case mixer.EventProgress:
		j.step = ev.Step
		j.progress = ev.Progress
		if ev.Message != "" {
			j.message = ev.Message
		}
		if ev.Detail != "" {
			j.detail = ev.Detail
		}
		j.substage = ev.Substage
		j.outTimeSec = ev.OutTimeSec
		if ev.TotalDurationSec > 0 {
			j.totalDurationSec = ev.TotalDurationSec
		}
		j.speed = ev.Speed
		if ev.RemainingSec >= 0 {
			j.remainingSec = ev.RemainingSec
		}
		if ev.EstimatedTotalSec > 0 {
			j.estimatedTotalSec = ev.EstimatedTotalSec
		}
		if emitProgress {
			j.stream.EmitProgress(Event{
				Kind:              EventProgress,
				Step:              ev.Step,
				TotalSteps:        ev.TotalSteps,
				Progress:          ev.Progress,
				Message:           ev.Message,
				Detail:            ev.Detail,
				Substage:          ev.Substage,
				OutTimeSec:        ev.OutTimeSec,
				TotalDurationSec:  ev.TotalDurationSec,
				Speed:             ev.Speed,
				RemainingSec:      ev.RemainingSec,
				EstimatedTotalSec: ev.EstimatedTotalSec,
			})
		}
	case mixer.EventDone:
		j.step = ev.Step
		j.progress = ev.Progress
		j.message = ev.Message
		j.detail = ev.Message
		j.substage = ""
		if ev.TotalDurationSec > 0 {
			j.totalDurationSec = ev.TotalDurationSec
		}
		j.remainingSec = 0
		if ev.EstimatedTotalSec > 0 {
			j.estimatedTotalSec = ev.EstimatedTotalSec
		}
		j.stream.Emit(Event{
			Kind:              EventLog,
			Step:              ev.Step,
			TotalSteps:        ev.TotalSteps,
			Progress:          ev.Progress,
			Message:           ev.Message,
			TotalDurationSec:  ev.TotalDurationSec,
			EstimatedTotalSec: ev.EstimatedTotalSec,
		})
	}
	return j.snapshotLocked()
}

func (j *Job) finish(err error, now time.Time) Snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err == nil {
		j.status = StatusComplete
		j.step = 5
		j.totalSteps = 5
		j.progress = 100
		j.remainingSec = 0
		j.substage = ""
		if strings.TrimSpace(j.message) == "" || !strings.HasPrefix(j.message, "Done!") {
			j.message = fmt.Sprintf("Done! Rendered %s via %s.", j.outPath, j.renderingPath)
		}
		j.detail = j.message
	} else if j.cancelRequested || errors.Is(err, context.Canceled) {
		j.status = StatusCancelled
		j.errMsg = err.Error()
		j.message = "Mix render cancelled."
		j.detail = j.message
		j.substage = ""
	} else {
		j.status = StatusFailed
		j.errMsg = err.Error()
		j.message = fmt.Sprintf("Mix render failed: %v", err)
		j.detail = j.message
		j.substage = ""
	}
	fin := now
	j.finishedAt = &fin
	snap := j.snapshotLocked()
	if err == nil {
		j.stream.Finish(Event{
			Kind:              EventComplete,
			Step:              j.step,
			TotalSteps:        j.totalSteps,
			Progress:          j.progress,
			Message:           j.message,
			Detail:            j.detail,
			TotalDurationSec:  j.totalDurationSec,
			EstimatedTotalSec: j.estimatedTotalSec,
			Snapshot:          snap,
		})
	} else {
		j.stream.Finish(Event{
			Kind:       EventError,
			Step:       j.step,
			TotalSteps: j.totalSteps,
			Progress:   j.progress,
			Message:    j.message,
			Detail:     j.detail,
			Error:      err.Error(),
			Snapshot:   snap,
		})
	}
	return snap
}

// ManagerConfig configures a shared Mix Job Manager.
type ManagerConfig struct {
	MaxJobs         int
	LookPath        func(string) (string, error)
	Executor        mixer.MediaExecutor
	RunFn           RunFunc
	RunWithTracksFn RunWithTracksFunc
	OnEvict         func(jobID string)
	Now             func() time.Time
}

// StartSpec describes a single async Mix render job submitted to Manager.Start.
type StartSpec struct {
	ID                       string
	SessionID                string
	WorkspaceDir             string
	OutName                  string
	TimestampsName           string
	PreserveCollidingOutputs bool
	Plan                     mixer.MixPlan
	Tracks                   []mixer.Track
	UseExplicitTracks        bool
	TrackCount               int
	Estimate                 *render.MixEstimate
	InitialMessage           string
}

// Manager coordinates single-active-Mix locking, bounded ring retention, telemetry snapshot
// reduction, replayable event streaming, colliding-output snapshotting, cancellation, and
// graceful shutdown draining for async Mix render jobs.
type Manager struct {
	maxJobs         int
	lookPath        func(string) (string, error)
	executor        mixer.MediaExecutor
	runFn           RunFunc
	runWithTracksFn RunWithTracksFunc
	onEvict         func(jobID string)
	now             func() time.Time

	baseCtx    context.Context
	baseCancel context.CancelFunc
	wg         sync.WaitGroup

	mu              sync.Mutex
	closed          bool
	jobs            map[string]*Job
	jobRing         []string
	activeJobID     string
	activeSessionID string
}

// NewManager constructs a Manager with safe defaults.
func NewManager(cfg ManagerConfig) *Manager {
	maxJobs := cfg.MaxJobs
	if maxJobs <= 0 {
		maxJobs = DefaultMaxJobs
	}
	runFn := cfg.RunFn
	if runFn == nil {
		runFn = mixer.Run
	}
	runWithTracksFn := cfg.RunWithTracksFn
	if runWithTracksFn == nil {
		runWithTracksFn = mixer.RunWithTracks
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	lookPath := cfg.LookPath
	if lookPath == nil {
		lookPath = func(bin string) (string, error) {
			return "", fmt.Errorf("required binary %q lookup is unavailable", bin)
		}
	}
	baseCtx, baseCancel := context.WithCancel(context.Background())

	return &Manager{
		maxJobs:         maxJobs,
		lookPath:        lookPath,
		executor:        cfg.Executor,
		runFn:           runFn,
		runWithTracksFn: runWithTracksFn,
		onEvict:         cfg.OnEvict,
		now:             nowFn,
		baseCtx:         baseCtx,
		baseCancel:      baseCancel,
		jobs:            make(map[string]*Job),
	}
}

// CheckCanAccept verifies that the manager is open and no Mix render is currently active.
func (m *Manager) CheckCanAccept() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if m.activeJobID != "" {
		return ErrBusy
	}
	return nil
}

// ActiveJobID returns the ID of the currently running Mix render job, or "".
func (m *Manager) ActiveJobID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeJobID
}

// ActiveSessionID returns the SessionID associated with the currently running Mix render job, or "".
func (m *Manager) ActiveSessionID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeSessionID
}

// Get returns a retained Job by ID.
func (m *Manager) Get(jobID string) (*Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobID]
	return j, ok
}

// Snapshot returns the current Snapshot for a retained job ID.
func (m *Manager) Snapshot(jobID string) (Snapshot, bool) {
	j, ok := m.Get(jobID)
	if !ok {
		return Snapshot{}, false
	}
	return j.Snapshot(), true
}

// Start reserves the active render slot, optionally preserves colliding outputs of prior
// completed jobs into their WorkspaceDir, commits the job to the bounded ring (evicting
// oldest completed jobs), and starts the Mix render asynchronously.
// On error, caller retains ownership of spec.WorkspaceDir.
func (m *Manager) Start(spec StartSpec) (*Job, error) {
	jobID := strings.TrimSpace(spec.ID)
	if jobID == "" {
		var err error
		jobID, err = NewOpaqueID("job")
		if err != nil {
			return nil, err
		}
	}

	trackCount := spec.TrackCount
	if trackCount <= 0 {
		trackCount = len(spec.Tracks)
	}
	initialMsg := spec.InitialMessage
	if initialMsg == "" {
		initialMsg = "Queued Mix render..."
	}

	var estCopy *render.MixEstimate
	var totalDur, remSec, estTotalSec float64
	if spec.Estimate != nil {
		cp := *spec.Estimate
		estCopy = &cp
		totalDur = cp.MixDurationSec
		remSec = cp.PointSec
		estTotalSec = cp.PointSec
	}

	outPath := spec.Plan.OutPath
	if outPath == "" {
		outPath = spec.Plan.Config.Out
	}
	tsPath := spec.Plan.TimestampsPath
	if tsPath == "" {
		tsPath = spec.Plan.Config.Timestamps
	}
	sessionID := strings.TrimSpace(spec.SessionID)

	// Reserve the active slot (and snapshot candidate jobs) before running I/O outside Manager.mu.
	var candidates []*Job
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrClosed
	}
	if m.activeJobID != "" {
		m.mu.Unlock()
		return nil, ErrBusy
	}
	m.activeJobID = jobID
	m.activeSessionID = sessionID
	if spec.PreserveCollidingOutputs {
		candidates = make([]*Job, 0, len(m.jobs))
		for _, j := range m.jobs {
			candidates = append(candidates, j)
		}
	}
	m.mu.Unlock()

	if spec.PreserveCollidingOutputs {
		if err := preserveCollidingOutputs(candidates, outPath, tsPath); err != nil {
			m.mu.Lock()
			wasClosed := m.closed
			if m.activeJobID == jobID {
				m.activeJobID = ""
				m.activeSessionID = ""
			}
			m.mu.Unlock()
			if wasClosed {
				return nil, ErrClosed
			}
			return nil, err
		}
	}

	jobCtx, jobCancel := context.WithCancel(m.baseCtx)
	job := &Job{
		id:                jobID,
		sessionID:         sessionID,
		workspaceDir:      spec.WorkspaceDir,
		outName:           spec.OutName,
		timestampsName:    spec.TimestampsName,
		renderingPath:     string(spec.Plan.Path),
		segmented:         spec.Plan.Segmented || spec.Plan.Config.Segmented,
		trackCount:        trackCount,
		startedAt:         m.now(),
		cancel:            jobCancel,
		done:              make(chan struct{}),
		stream:            NewEventStream[Event](),
		outPath:           outPath,
		timestampsPath:    tsPath,
		status:            StatusRunning,
		totalSteps:        5,
		message:           initialMsg,
		detail:            initialMsg,
		totalDurationSec:  totalDur,
		remainingSec:      remSec,
		estimatedTotalSec: estTotalSec,
		estimate:          estCopy,
	}

	var evicted []*Job
	m.mu.Lock()
	if m.closed {
		if m.activeJobID == jobID {
			m.activeJobID = ""
			m.activeSessionID = ""
		}
		m.mu.Unlock()
		jobCancel()
		return nil, ErrClosed
	}
	m.jobs[job.id] = job
	m.jobRing = append(m.jobRing, job.id)
	m.wg.Add(1)

	for len(m.jobRing) > m.maxJobs {
		oldID := m.jobRing[0]
		if oldID == m.activeJobID {
			break
		}
		m.jobRing = m.jobRing[1:]
		if old, ok := m.jobs[oldID]; ok {
			delete(m.jobs, oldID)
			evicted = append(evicted, old)
		}
	}
	m.mu.Unlock()

	for _, old := range evicted {
		old.cleanup()
		if m.onEvict != nil {
			m.onEvict(old.id)
		}
	}

	go func() {
		defer m.wg.Done()
		m.runJob(jobCtx, job, spec)
	}()

	return job, nil
}

func (m *Manager) runJob(ctx context.Context, job *Job, spec StartSpec) {
	defer m.releaseActive(job.id)
	defer job.cancel()

	throttle := NewProgressThrottle(m.now)
	sink := func(ev mixer.TelemetryEvent) {
		emitProgress := true
		if ev.Kind == mixer.EventProgress {
			emitProgress = throttle.Allow(ev.Step, ev.Progress)
		}
		job.applyTelemetry(ev, emitProgress)
	}

	var err error
	if spec.UseExplicitTracks {
		err = m.runWithTracksFn(ctx, spec.Plan, spec.Tracks, sink, m.lookPath, m.executor)
	} else {
		err = m.runFn(ctx, spec.Plan, sink, m.lookPath, m.executor)
	}

	// Finalize status before releasing the active slot so a subsequent Start with PreserveCollidingOutputs
	// observes StatusComplete; release active slot before closing Done so waiters can start immediately.
	job.finish(err, m.now())
	m.releaseActive(job.id)
	close(job.done)
}

func (m *Manager) releaseActive(jobID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeJobID == jobID {
		m.activeJobID = ""
		m.activeSessionID = ""
	}
}

// Cancel cancels a running job and waits up to waitGrace for it to finish.
// It returns (snapshot, alreadyFinished, err).
func (m *Manager) Cancel(ctx context.Context, jobID string, waitGrace time.Duration) (Snapshot, bool, error) {
	job, ok := m.Get(jobID)
	if !ok {
		return Snapshot{}, false, ErrNotFound
	}

	job.mu.Lock()
	alreadyFinished := job.status != StatusRunning
	if !alreadyFinished {
		job.cancelRequested = true
	}
	cancelFn := job.cancel
	job.mu.Unlock()

	if alreadyFinished {
		return job.Snapshot(), true, nil
	}

	if cancelFn != nil {
		cancelFn()
	}

	if waitGrace > 0 {
		timer := time.NewTimer(waitGrace)
		defer timer.Stop()
		if ctx != nil {
			select {
			case <-job.done:
			case <-timer.C:
			case <-ctx.Done():
				return Snapshot{}, false, ctx.Err()
			}
		} else {
			select {
			case <-job.done:
			case <-timer.C:
			}
		}
	}

	return job.Snapshot(), false, nil
}

// Close cancels any running Mix render job, waits for all background render goroutines to exit,
// closes all retained event streams, and removes retained job WorkspaceDir directories.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	alreadyClosed := m.closed
	m.closed = true
	m.mu.Unlock()
	if !alreadyClosed && m.baseCancel != nil {
		m.baseCancel()
	}
	m.wg.Wait()

	m.mu.Lock()
	jobs := make([]*Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, j)
	}
	m.jobs = make(map[string]*Job)
	m.jobRing = nil
	m.activeJobID = ""
	m.activeSessionID = ""
	m.mu.Unlock()

	for _, j := range jobs {
		j.cleanup()
	}
}

func preserveCollidingOutputs(candidates []*Job, outPath, tsPath string) error {
	for _, job := range candidates {
		job.mu.Lock()
		status := job.status
		jobDir := job.workspaceDir
		jobOut := job.outPath
		jobTS := job.timestampsPath
		job.mu.Unlock()

		if status != StatusComplete || jobDir == "" {
			continue
		}

		var snapOut, snapTS string
		if sameCleanPath(jobOut, outPath) {
			snap, err := snapshotArtifactToDir(jobOut, jobDir, "mix.mp4")
			if err != nil {
				return err
			}
			snapOut = snap
		}
		if sameCleanPath(jobTS, tsPath) {
			snap, err := snapshotArtifactToDir(jobTS, jobDir, "timestamps.txt")
			if err != nil {
				return err
			}
			snapTS = snap
		}

		if snapOut != "" || snapTS != "" {
			job.mu.Lock()
			if snapOut != "" && sameCleanPath(job.outPath, outPath) {
				job.outPath = snapOut
			}
			if snapTS != "" && sameCleanPath(job.timestampsPath, tsPath) {
				job.timestampsPath = snapTS
			}
			job.mu.Unlock()
		}
	}
	return nil
}

func sameCleanPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func snapshotArtifactToDir(srcPath, dstDir, dstName string) (string, error) {
	dstPath := filepath.Join(dstDir, dstName)
	if sameCleanPath(srcPath, dstPath) {
		return dstPath, nil
	}
	// Copy to an independent file inside jobDir rather than hardlinking, because
	// ffmpeg -y and os.WriteFile truncate the target path in-place (O_TRUNC),
	// which would overwrite a shared inode.
	if err := copyFileToDir(srcPath, dstDir, dstName); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return dstPath, nil
}

func copyFileToDir(srcPath, dstDir, dstName string) error {
	srcDir := filepath.Dir(srcPath)
	srcBase := filepath.Base(srcPath)
	// #nosec G304 G703 -- srcDir/srcBase come from a validated prior Job artifact; confined via os.OpenRoot.
	srcRoot, err := os.OpenRoot(srcDir)
	if err != nil {
		return err
	}
	defer func() { _ = srcRoot.Close() }()

	srcFile, err := srcRoot.Open(srcBase)
	if err != nil {
		return err
	}
	defer func() { _ = srcFile.Close() }()

	// #nosec G304 G703 -- dstDir is a server-owned temp WorkspaceDir and dstName is a fixed literal filename; confined via os.OpenRoot.
	dstRoot, err := os.OpenRoot(dstDir)
	if err != nil {
		return err
	}
	defer func() { _ = dstRoot.Close() }()

	dstFile, err := dstRoot.OpenFile(dstName, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dstFile, srcFile)
	closeErr := dstFile.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
