package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/mixjob"
	"github.com/GCherry/ytmix/internal/render"
)

const (
	defaultMaxSessions = 10
)

type sessionTrackMedia struct {
	source             string
	filePath           string
	originalSourcePath string
	originalSourceName string
	mediaKind          render.BackgroundKind
	mediaName          string
	mediaFPS           float64
	mediaWidth         int
	mediaHeight        int
	layerMode          render.TrackLayerMode
	layerPinned        bool
	explicitEmpty      bool
	extractedArtPath   string
	beatReactive       bool
	trackBPM           float64
	motionSubtlety     int
	effectStyle        string
	isLoop             bool
	loopProvider       string
	loopModel          string

	sidecarPath        string
	sidecarName        string
	sidecarKind        render.BackgroundKind
	sidecarFPS         float64
	sidecarWidth       int
	sidecarHeight      int
	defaultMediaSource string
	defaultLayerMode   render.TrackLayerMode
}

type sessionState struct {
	id                   string
	source               string
	tempDir              string
	backdropLoopPath     string
	backdropLoopProvider string
	backdropLoopModel    string
	backdropLoopOrigName string
	tracks               map[string]mixer.Track
	trackMedia           map[string]sessionTrackMedia
	order                []string
	nextTrackSeq         int
	nextFileSeq          int
	uploadedBytes        int64
}

type sseEvent struct {
	name string
	data string
}

type loopJob struct {
	id     string
	cancel context.CancelFunc
	stream *mixjob.EventStream[sseEvent]
}

func newLoopJob(id string, cancel context.CancelFunc) *loopJob {
	return &loopJob{
		id:     id,
		cancel: cancel,
		stream: mixjob.NewEventStream[sseEvent](),
	}
}

func (j *loopJob) closeAll() {
	if j.cancel != nil {
		j.cancel()
	}
	j.stream.Close()
}

type jobStore struct {
	mu              sync.Mutex
	maxSessions     int
	sessions        map[string]*sessionState
	sessionRing     []string
	loopJobs        map[string]*loopJob
	loopJobRing     []string
	activeSessionFn func() string
	mediaSeq        atomic.Int64
}

func newJobStore() *jobStore {
	return &jobStore{
		maxSessions: defaultMaxSessions,
		sessions:    make(map[string]*sessionState),
		loopJobs:    make(map[string]*loopJob),
	}
}

func (st *jobStore) addSession(sess *sessionState) {
	st.mu.Lock()
	defer st.mu.Unlock()
	// Lock order: jobStore.mu -> Manager.mu (acyclic; Manager.mu never nests jobStore.mu, Job.mu, or EventStream.mu).
	var activeSessionID string
	if st.activeSessionFn != nil {
		activeSessionID = st.activeSessionFn()
	}
	st.sessions[sess.id] = sess
	st.sessionRing = append(st.sessionRing, sess.id)
	for len(st.sessionRing) > st.maxSessions {
		oldID := st.sessionRing[0]
		if activeSessionID != "" && oldID == activeSessionID {
			break
		}
		st.sessionRing = st.sessionRing[1:]
		if old, ok := st.sessions[oldID]; ok {
			delete(st.sessions, oldID)
			if old.tempDir != "" {
				os.RemoveAll(old.tempDir)
			}
		}
	}
}

func (st *jobStore) resolveTrackWithDir(sessionID, trackID string) (mixer.Track, string, string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return mixer.Track{}, "", "", errors.New("unknown or expired sessionId; re-probe Tracks first")
	}
	tr, exists := sess.tracks[trackID]
	if !exists {
		return mixer.Track{}, "", "", fmt.Errorf("unknown trackId %q in session", trackID)
	}
	return tr, sess.source, sess.tempDir, nil
}

func (st *jobStore) prepareUploadAppend(sessionID string, maxUploadBytes int64) (tempDir string, remainingBytes int64, status int, err error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return "", 0, 404, errors.New("unknown or expired sessionId; re-probe Tracks first")
	}
	if sess.source != "upload" {
		return "", 0, 400, errors.New("cannot append uploaded Tracks to a local folder session")
	}
	if sess.tempDir == "" {
		return "", 0, 500, errors.New("upload session workspace unavailable")
	}
	remaining := maxUploadBytes - sess.uploadedBytes
	if remaining <= 0 {
		return "", 0, 413, fmt.Errorf("session upload limit (%d bytes) exceeded", maxUploadBytes)
	}
	return sess.tempDir, remaining, 200, nil
}

func (st *jobStore) nextUploadFileName(sessionID string) (string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return "", errors.New("unknown or expired sessionId; re-probe Tracks first")
	}
	sess.nextFileSeq++
	return fmt.Sprintf("track_%04d.mp3", sess.nextFileSeq), nil
}

func (st *jobStore) appendUploadTracks(sessionID string, tracks []mixer.Track, addedBytes int64, maxUploadBytes int64, buildMedia func(mixer.Track) sessionTrackMedia) ([]string, int, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return nil, 404, errors.New("unknown or expired sessionId; re-probe Tracks first")
	}
	if sess.source != "upload" {
		return nil, 400, errors.New("cannot append uploaded Tracks to a local folder session")
	}
	if maxUploadBytes > 0 && sess.uploadedBytes+addedBytes > maxUploadBytes {
		return nil, 413, fmt.Errorf("session upload limit (%d bytes) exceeded", maxUploadBytes)
	}
	if sess.tracks == nil {
		sess.tracks = make(map[string]mixer.Track, len(tracks))
	}
	if sess.trackMedia == nil {
		sess.trackMedia = make(map[string]sessionTrackMedia, len(tracks))
	}
	addedIDs := make([]string, 0, len(tracks))
	for _, tr := range tracks {
		sess.nextTrackSeq++
		tid := fmt.Sprintf("trk_%d", sess.nextTrackSeq)
		sess.tracks[tid] = tr
		sess.order = append(sess.order, tid)
		sess.trackMedia[tid] = buildMedia(tr)
		addedIDs = append(addedIDs, tid)
	}
	sess.uploadedBytes += addedBytes
	return addedIDs, 200, nil
}

func (st *jobStore) ensureSessionTempDir(sessionID string) (string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return "", errors.New("unknown or expired sessionId; re-probe Tracks first")
	}
	if sess.tempDir != "" {
		return sess.tempDir, nil
	}
	dir, err := os.MkdirTemp("", "ytmix-ui-session-*")
	if err != nil {
		return "", fmt.Errorf("create session temp directory: %w", err)
	}
	sess.tempDir = dir
	return dir, nil
}

func (st *jobStore) getSessionTrackMedia(sessionID, trackID string) (mixer.Track, sessionTrackMedia, string, string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return mixer.Track{}, sessionTrackMedia{}, "", "", errors.New("unknown or expired sessionId; re-probe Tracks first")
	}
	tr, exists := sess.tracks[trackID]
	if !exists {
		return mixer.Track{}, sessionTrackMedia{}, "", "", fmt.Errorf("unknown trackId %q in session", trackID)
	}
	var tm sessionTrackMedia
	if sess.trackMedia != nil {
		tm = sess.trackMedia[trackID]
	}
	return tr, tm, sess.source, sess.tempDir, nil
}

func (st *jobStore) setSessionTrackMedia(sessionID, trackID string, tm sessionTrackMedia) (string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return "", errors.New("unknown or expired sessionId; re-probe Tracks first")
	}
	if _, exists := sess.tracks[trackID]; !exists {
		return "", fmt.Errorf("unknown trackId %q in session", trackID)
	}
	if sess.trackMedia == nil {
		sess.trackMedia = make(map[string]sessionTrackMedia, len(sess.tracks))
	}
	prev := sess.trackMedia[trackID]
	var staleUpload string
	if prev.source == "upload" && prev.filePath != "" && prev.filePath != tm.filePath && prev.filePath != tm.originalSourcePath && sess.tempDir != "" && isPathWithinRoot(sess.tempDir, prev.filePath) {
		staleUpload = prev.filePath
	}
	if tm.extractedArtPath == "" {
		tm.extractedArtPath = prev.extractedArtPath
	}
	sess.trackMedia[trackID] = tm
	return staleUpload, nil
}

func (st *jobStore) setSessionExtractedArtPath(sessionID, trackID, artPath string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return
	}
	if sess.trackMedia == nil {
		sess.trackMedia = make(map[string]sessionTrackMedia, len(sess.tracks))
	}
	tm := sess.trackMedia[trackID]
	tm.extractedArtPath = artPath
	sess.trackMedia[trackID] = tm
}

func (st *jobStore) resolveTracksWithMedia(sessionID string, trackIDs []string) ([]mixer.Track, []sessionTrackMedia, string, string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return nil, nil, "", "", errors.New("unknown or expired sessionId; re-probe Tracks first")
	}
	if len(trackIDs) == 0 {
		return nil, nil, "", "", errors.New("at least one Track must be selected")
	}
	tracks := make([]mixer.Track, 0, len(trackIDs))
	media := make([]sessionTrackMedia, 0, len(trackIDs))
	for _, id := range trackIDs {
		tr, exists := sess.tracks[id]
		if !exists {
			return nil, nil, "", "", fmt.Errorf("unknown trackId %q in session", id)
		}
		tracks = append(tracks, tr)
		var tm sessionTrackMedia
		if sess.trackMedia != nil {
			tm = sess.trackMedia[id]
		}
		media = append(media, tm)
	}
	return tracks, media, sess.source, sess.tempDir, nil
}

func copyFileToDir(srcPath, dstDir, dstName string) error {
	srcDir := filepath.Dir(srcPath)
	srcBase := filepath.Base(srcPath)
	// #nosec G304 G703 -- srcDir/srcBase come from a server-owned session backdrop loop artifact; confined via os.OpenRoot.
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

	// #nosec G304 G703 -- dstDir is a server-owned temp jobDir and dstName is a fixed literal filename; confined via os.OpenRoot.
	dstRoot, err := os.OpenRoot(dstDir)
	if err != nil {
		return err
	}
	defer func() { _ = dstRoot.Close() }()

	dstFile, err := dstRoot.OpenFile(dstName, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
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

type backdropLoopMeta struct {
	path     string
	tempDir  string
	provider string
	model    string
	origName string
}

func (st *jobStore) setSessionBackdropLoop(sessionID, loopPath string) error {
	return st.setSessionBackdropLoopWithMeta(sessionID, loopPath, "", "", "")
}

func (st *jobStore) setSessionBackdropLoopWithMeta(sessionID, loopPath, provider, model, origName string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return fmt.Errorf("session %q not found", sessionID)
	}
	sess.backdropLoopPath = loopPath
	sess.backdropLoopProvider = provider
	sess.backdropLoopModel = model
	sess.backdropLoopOrigName = origName
	return nil
}

func (st *jobStore) getSessionBackdropLoop(sessionID string) (string, string, error) {
	meta, err := st.getSessionBackdropLoopMeta(sessionID)
	if err != nil {
		return "", meta.tempDir, err
	}
	return meta.path, meta.tempDir, nil
}

func (st *jobStore) getSessionBackdropLoopMeta(sessionID string) (backdropLoopMeta, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return backdropLoopMeta{}, fmt.Errorf("session %q not found", sessionID)
	}
	meta := backdropLoopMeta{
		path:     sess.backdropLoopPath,
		tempDir:  sess.tempDir,
		provider: sess.backdropLoopProvider,
		model:    sess.backdropLoopModel,
		origName: sess.backdropLoopOrigName,
	}
	if sess.backdropLoopPath == "" {
		return meta, errors.New("backdrop loop not generated for session")
	}
	return meta, nil
}

func (st *jobStore) addLoopJob(job *loopJob) {
	var evicted []*loopJob
	st.mu.Lock()
	if st.loopJobs == nil {
		st.loopJobs = make(map[string]*loopJob)
	}
	st.loopJobs[job.id] = job
	st.loopJobRing = append(st.loopJobRing, job.id)
	const maxLoopJobs = 16
	for len(st.loopJobRing) > maxLoopJobs {
		oldID := st.loopJobRing[0]
		st.loopJobRing = st.loopJobRing[1:]
		if old, ok := st.loopJobs[oldID]; ok {
			delete(st.loopJobs, oldID)
			evicted = append(evicted, old)
		}
	}
	st.mu.Unlock()

	for _, old := range evicted {
		old.closeAll()
	}
}

func (st *jobStore) getLoopJob(id string) (*loopJob, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	j, ok := st.loopJobs[id]
	return j, ok
}

func (st *jobStore) closeAll() {
	st.mu.Lock()
	jobs := make([]*loopJob, 0, len(st.loopJobs))
	for _, j := range st.loopJobs {
		jobs = append(jobs, j)
	}
	sessions := make([]*sessionState, 0, len(st.sessions))
	for _, s := range st.sessions {
		sessions = append(sessions, s)
	}
	st.loopJobs = make(map[string]*loopJob)
	st.sessions = make(map[string]*sessionState)
	st.loopJobRing = nil
	st.sessionRing = nil
	st.mu.Unlock()

	for _, j := range jobs {
		j.closeAll()
	}
	for _, s := range sessions {
		if s.tempDir != "" {
			os.RemoveAll(s.tempDir)
		}
	}
}
