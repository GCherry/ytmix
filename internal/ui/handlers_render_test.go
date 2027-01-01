package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/mixjob"
	"github.com/GCherry/ytmix/internal/render"
)

type failingSSEWriter struct {
	mu       sync.Mutex
	header   http.Header
	writes   int
	failAt   int
	flushes  int
	buf      bytes.Buffer
	writeErr error
}

func (f *failingSSEWriter) Header() http.Header {
	if f.header == nil {
		f.header = make(http.Header)
	}
	return f.header
}

func (f *failingSSEWriter) WriteHeader(int) {}

func (f *failingSSEWriter) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	if f.failAt > 0 && f.writes >= f.failAt {
		return 0, f.writeErr
	}
	return f.buf.Write(p)
}

func (f *failingSSEWriter) Flush() {
	f.mu.Lock()
	f.flushes++
	f.mu.Unlock()
}

func TestConsecutiveLocalRendersPreservePriorJobArtifacts(t *testing.T) {
	ws := t.TempDir()
	audioDir1 := filepath.Join(ws, "set1")
	audioDir2 := filepath.Join(ws, "set2")
	for _, dir := range []string{audioDir1, audioDir2} {
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(audioDir1, "01_Alpha.mp3"), []byte("a1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(audioDir2, "01_Beta.mp3"), []byte("b1"), 0644); err != nil {
		t.Fatal(err)
	}
	bgPath := filepath.Join(ws, "cover.png")
	if err := os.WriteFile(bgPath, []byte("PNG"), 0644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	payloadLabel := "MP4_JOB_1"
	baseExec := stubPipelineRunner(t, map[string]string{"01_Alpha": "10.0", "01_Beta": "12.0"})
	exec := &render.FakeMediaExecutor{
		RunFunc: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name == "ffmpeg" && len(args) > 0 && strings.HasSuffix(strings.ToLower(args[len(args)-1]), ".mp4") {
				mu.Lock()
				data := payloadLabel
				mu.Unlock()
				if err := os.WriteFile(args[len(args)-1], []byte(data), 0600); err != nil {
					return nil, err
				}
				return nil, nil
			}
			return baseExec.Run(ctx, name, args...)
		},
	}

	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: ws,
		LookPath:     okLookPath,
		Executor:     exec,
		GOOS:         "linux",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	runLocalRender := func(dir string) renderStartResponse {
		t.Helper()
		probeBody, _ := json.Marshal(map[string]any{"audioDir": dir})
		probeReq := httptest.NewRequest(http.MethodPost, "/api/probe", bytes.NewReader(probeBody))
		probeReq.Header.Set("Content-Type", "application/json")
		probeReq.RemoteAddr = "127.0.0.1:50000"
		probeRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(probeRec, probeReq)
		if probeRec.Code != http.StatusOK {
			t.Fatalf("probe %s failed: %d %s", dir, probeRec.Code, probeRec.Body.String())
		}
		var probed probeResponse
		if err := json.Unmarshal(probeRec.Body.Bytes(), &probed); err != nil {
			t.Fatal(err)
		}

		renderBody, _ := json.Marshal(renderConfigRequest{
			SessionID:  probed.SessionID,
			TrackIDs:   []string{probed.Tracks[0].ID},
			BGPath:     bgPath,
			Out:        "output.mp4",
			Timestamps: "timestamps.txt",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/render", bytes.NewReader(renderBody))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("render %s failed: %d %s", dir, rec.Code, rec.Body.String())
		}
		var started renderStartResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
			t.Fatal(err)
		}

		sseReq := httptest.NewRequest(http.MethodGet, started.EventsURL, nil)
		sseRec := newSSERecorder()
		srv.Handler().ServeHTTP(sseRec, sseReq)
		if !strings.Contains(sseRec.String(), "event: complete") {
			t.Fatalf("expected complete SSE for %s, got:\n%s", dir, sseRec.String())
		}
		return started
	}

	job1 := runLocalRender(audioDir1)

	mu.Lock()
	payloadLabel = "MP4_JOB_2"
	mu.Unlock()

	job2 := runLocalRender(audioDir2)

	// Disk target holds the latest render (Job 2).
	diskMP4, err := os.ReadFile(filepath.Join(ws, "output.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if string(diskMP4) != "MP4_JOB_2" {
		t.Fatalf("disk output.mp4 = %q, want MP4_JOB_2", string(diskMP4))
	}

	// Job 1 download endpoints must still serve Job 1's exact artifacts!
	out1Req := httptest.NewRequest(http.MethodGet, "/api/render/"+job1.JobID+"/output", nil)
	out1Rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(out1Rec, out1Req)
	if out1Rec.Code != http.StatusOK || out1Rec.Body.String() != "MP4_JOB_1" {
		t.Fatalf("job1 output = (%d, %q), want (200, MP4_JOB_1)", out1Rec.Code, out1Rec.Body.String())
	}

	ts1Req := httptest.NewRequest(http.MethodGet, "/api/render/"+job1.JobID+"/timestamps", nil)
	ts1Rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ts1Rec, ts1Req)
	if ts1Rec.Code != http.StatusOK || ts1Rec.Body.String() != "00:00 Alpha\n" {
		t.Fatalf("job1 timestamps = (%d, %q), want (200, \"00:00 Alpha\\n\")", ts1Rec.Code, ts1Rec.Body.String())
	}

	// Job 2 download endpoints must serve Job 2's exact artifacts.
	out2Req := httptest.NewRequest(http.MethodGet, "/api/render/"+job2.JobID+"/output", nil)
	out2Rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(out2Rec, out2Req)
	if out2Rec.Code != http.StatusOK || out2Rec.Body.String() != "MP4_JOB_2" {
		t.Fatalf("job2 output = (%d, %q), want (200, MP4_JOB_2)", out2Rec.Code, out2Rec.Body.String())
	}

	// Late SSE subscriber on Job 1 must still replay Job 1's snapshotted timestampsText (not Job 2's overwritten file).
	lateReq := httptest.NewRequest(http.MethodGet, "/api/render/"+job1.JobID+"/events", nil)
	lateRec := newSSERecorder()
	srv.Handler().ServeHTTP(lateRec, lateReq)
	lateRaw := lateRec.String()
	if !strings.Contains(lateRaw, "event: complete") || !strings.Contains(lateRaw, `"timestampsText":"00:00 Alpha\n"`) {
		t.Fatalf("expected late SSE replay for job1 to preserve \"00:00 Alpha\\n\", got:\n%s", lateRaw)
	}
}

func TestHandleRenderEventsStopsOnDisconnectAndWriteErrors(t *testing.T) {
	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: t.TempDir(),
		LookPath:     okLookPath,
		Executor:     stubPipelineRunner(t, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// Replace renderJobs with a channel-controlled manager so tests can drive exact telemetry and completion timing.
	srv.renderJobs.Close()
	release := make(chan struct{})
	defer close(release)
	var emitLogCount int
	var completeImmediately bool
	var mu sync.Mutex
	srv.renderJobs = mixjob.NewManager(mixjob.ManagerConfig{
		MaxJobs:  5,
		LookPath: okLookPath,
		RunFn: func(ctx context.Context, _ mixer.MixPlan, sink mixer.TelemetrySink, _ func(string) (string, error), _ mixer.MediaExecutor) error {
			mu.Lock()
			n := emitLogCount
			doneNow := completeImmediately
			mu.Unlock()
			for i := range n {
				sink(mixer.TelemetryEvent{Kind: mixer.EventDone, Step: 5, TotalSteps: 5, Progress: 100, Message: "log-" + string(rune('0'+i))})
			}
			if doneNow {
				return nil
			}
			select {
			case <-release:
				sink(mixer.TelemetryEvent{Kind: mixer.EventStep, Step: 1, TotalSteps: 5, Message: "live"})
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})

	t.Run("rejects cross-origin request with 403", func(t *testing.T) {
		mu.Lock()
		emitLogCount = 1
		completeImmediately = true
		mu.Unlock()
		job, err := srv.renderJobs.Start(mixjob.StartSpec{ID: "job_csrf", WorkspaceDir: t.TempDir(), Plan: mixer.MixPlan{Path: render.PathC}})
		if err != nil {
			t.Fatal(err)
		}
		<-job.Done()

		req := httptest.NewRequest(http.MethodGet, "/api/render/"+job.ID()+"/events", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := newSSERecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.code != http.StatusForbidden {
			t.Fatalf("expected 403 for cross-site render events request, got %d (%s)", rec.code, rec.String())
		}
	})

	t.Run("stops replay immediately on write error", func(t *testing.T) {
		mu.Lock()
		emitLogCount = 10
		completeImmediately = true
		mu.Unlock()
		job, err := srv.renderJobs.Start(mixjob.StartSpec{ID: "job_err", WorkspaceDir: t.TempDir(), Plan: mixer.MixPlan{Path: render.PathC}})
		if err != nil {
			t.Fatal(err)
		}
		<-job.Done()

		fw := &failingSSEWriter{failAt: 2, writeErr: errors.New("broken pipe")}
		req := httptest.NewRequest(http.MethodGet, "/api/render/"+job.ID()+"/events", nil)
		srv.Handler().ServeHTTP(fw, req)

		if fw.writes > 2 {
			t.Fatalf("expected SSE replay to stop immediately on write error, got %d writes", fw.writes)
		}
		if fw.flushes != 0 {
			t.Fatalf("expected no flush after failed replay write, got %d flushes", fw.flushes)
		}
	})

	t.Run("stops history replay immediately when request context is already canceled", func(t *testing.T) {
		mu.Lock()
		emitLogCount = 5
		completeImmediately = false
		mu.Unlock()
		job, err := srv.renderJobs.Start(mixjob.StartSpec{ID: "job_ctx", WorkspaceDir: t.TempDir(), Plan: mixer.MixPlan{Path: render.PathC}})
		if err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		rec := newSSERecorder()
		doneCh := make(chan struct{})
		go func() {
			defer close(doneCh)
			req := httptest.NewRequest(http.MethodGet, "/api/render/"+job.ID()+"/events", nil).WithContext(ctx)
			srv.Handler().ServeHTTP(rec, req)
		}()

		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatal("handleRenderEvents did not exit promptly on canceled context")
		}

		if rec.String() != "" {
			t.Fatalf("expected 0 replay writes for pre-canceled context, got:\n%s", rec.String())
		}
		job.Cancel()
		<-job.Done()
	})

	t.Run("stops live stream immediately on write error", func(t *testing.T) {
		mu.Lock()
		emitLogCount = 0
		completeImmediately = false
		mu.Unlock()
		liveRelease := make(chan struct{})
		var liveJob *mixjob.Job
		srv.renderJobs.Close()
		srv.renderJobs = mixjob.NewManager(mixjob.ManagerConfig{
			MaxJobs:  5,
			LookPath: okLookPath,
			RunFn: func(ctx context.Context, _ mixer.MixPlan, sink mixer.TelemetrySink, _ func(string) (string, error), _ mixer.MediaExecutor) error {
				<-liveRelease
				sink(mixer.TelemetryEvent{Kind: mixer.EventStep, Step: 1, TotalSteps: 5, Message: "step1"})
				return nil
			},
		})
		liveJob, err = srv.renderJobs.Start(mixjob.StartSpec{ID: "job_live_err", WorkspaceDir: t.TempDir(), Plan: mixer.MixPlan{Path: render.PathC}})
		if err != nil {
			t.Fatal(err)
		}

		fw := &failingSSEWriter{failAt: 1, writeErr: errors.New("client disconnected")}
		doneCh := make(chan struct{})
		go func() {
			defer close(doneCh)
			req := httptest.NewRequest(http.MethodGet, "/api/render/"+liveJob.ID()+"/events", nil)
			srv.Handler().ServeHTTP(fw, req)
		}()

		// Give handler time to subscribe before emitting live event.
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if liveJob.SubscriberCount() > 0 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		close(liveRelease)

		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatal("handleRenderEvents did not exit on live stream write error")
		}
		<-liveJob.Done()
		if fw.flushes != 1 {
			t.Fatalf("expected only initial replay flush before live write error, got %d flushes", fw.flushes)
		}
	})
}

func TestWriteSSEEventMultiLineFraming(t *testing.T) {
	var buf bytes.Buffer
	err := writeSSEEvent(&buf, sseEvent{
		name: "error\r\ninjected",
		data: "line1\nline2\r\nline3\rline4",
	})
	if err != nil {
		t.Fatalf("writeSSEEvent: %v", err)
	}
	want := "event: errorinjected\n" +
		"data: line1\n" +
		"data: line2\n" +
		"data: line3\n" +
		"data: line4\n\n"
	if buf.String() != want {
		t.Fatalf("writeSSEEvent output = %q, want %q", buf.String(), want)
	}
}

func TestAddSessionProtectsActiveRenderSessionFromEviction(t *testing.T) {
	st := newJobStore()
	st.maxSessions = 2
	activeID := "sess_1"
	st.activeSessionFn = func() string { return activeID }

	dir1 := t.TempDir()
	dir2 := t.TempDir()
	dir3 := t.TempDir()
	st.addSession(&sessionState{id: "sess_1", tempDir: dir1})
	st.addSession(&sessionState{id: "sess_2", tempDir: dir2})
	st.addSession(&sessionState{id: "sess_3", tempDir: dir3})

	st.mu.Lock()
	_, has1 := st.sessions["sess_1"]
	_, has2 := st.sessions["sess_2"]
	_, has3 := st.sessions["sess_3"]
	st.mu.Unlock()
	if !has1 || !has2 || !has3 {
		t.Fatalf("expected active oldest session sess_1 to halt ring eviction, got has1=%v has2=%v has3=%v", has1, has2, has3)
	}
	if _, err := os.Stat(dir1); err != nil {
		t.Fatalf("expected active session tempDir preserved, got err=%v", err)
	}

	// Once the active render clears, adding another session evicts oldest sessions normally.
	activeID = ""
	st.addSession(&sessionState{id: "sess_4", tempDir: t.TempDir()})
	st.mu.Lock()
	_, has1After := st.sessions["sess_1"]
	_, has2After := st.sessions["sess_2"]
	st.mu.Unlock()
	if has1After || has2After {
		t.Fatalf("expected sess_1 and sess_2 evicted after active render cleared, got has1=%v has2=%v", has1After, has2After)
	}
}

func TestServeJobArtifactRejectsCancelledJobWithConflict(t *testing.T) {
	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: t.TempDir(),
		LookPath:     okLookPath,
		Executor:     stubPipelineRunner(t, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	srv.renderJobs.Close()
	started := make(chan struct{})
	srv.renderJobs = mixjob.NewManager(mixjob.ManagerConfig{
		MaxJobs:  5,
		LookPath: okLookPath,
		RunFn: func(ctx context.Context, _ mixer.MixPlan, _ mixer.TelemetrySink, _ func(string) (string, error), _ mixer.MediaExecutor) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	job, err := srv.renderJobs.Start(mixjob.StartSpec{ID: "job_cancel", WorkspaceDir: t.TempDir(), Plan: mixer.MixPlan{Path: render.PathC}})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	job.Cancel()
	<-job.Done()

	req := httptest.NewRequest(http.MethodGet, "/api/render/"+job.ID()+"/output", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for cancelled job artifact, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestCopyFileToDirViaOSRoot(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	srcPath := filepath.Join(srcDir, "output.mp4")
	if err := os.WriteFile(srcPath, []byte("COPY_FALLBACK_BYTES"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := copyFileToDir(srcPath, dstDir, "mix.mp4"); err != nil {
		t.Fatalf("copyFileToDir failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dstDir, "mix.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "COPY_FALLBACK_BYTES" {
		t.Fatalf("copied content = %q, want COPY_FALLBACK_BYTES", string(got))
	}
}

func TestAppJSIncludesHoursInTrackTableWhenMixAtLeastOneHour(t *testing.T) {
	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: t.TempDir(),
		LookPath:     okLookPath,
		Executor:     stubPipelineRunner(t, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	req := httptest.NewRequest(http.MethodGet, "/stage_tracks.js", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /stage_tracks.js status = %d", rec.Code)
	}
	if !strings.Contains(strings.ToLower(rec.Header().Get("Content-Type")), "text/javascript") {
		t.Fatalf("GET /stage_tracks.js Content-Type = %q, want text/javascript", rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	if !strings.Contains(body, "const includeHours = sched.totalDuration >= 3600;") ||
		!strings.Contains(body, "formatTime(sched.starts[idx] || 0, includeHours)") {
		t.Fatalf("expected renderTracksTable in stage_tracks.js to format Track Start times with includeHours")
	}
}

func TestEstimateAndRenderSegmentedAndBlackModes(t *testing.T) {
	ws := t.TempDir()
	squarePNG := makeTestPNGBytes(t, 32, 32)

	var (
		mu         sync.Mutex
		ffmpegArgs [][]string
	)
	baseExec := stubPipelineRunner(t, map[string]string{"track_0001": "10.0", "track_0002": "12.0"})
	segExec := &render.FakeMediaExecutor{
		RunFunc: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name == "ffmpeg" {
				mu.Lock()
				ffmpegArgs = append(ffmpegArgs, append([]string(nil), args...))
				mu.Unlock()
			}
			return baseExec.Run(ctx, name, args...)
		},
		StreamFunc: func(ctx context.Context, onLine func(string), name string, args ...string) error {
			if name == "ffmpeg" {
				mu.Lock()
				ffmpegArgs = append(ffmpegArgs, append([]string(nil), args...))
				mu.Unlock()
			}
			if _, err := baseExec.Run(ctx, name, args...); err != nil {
				return err
			}
			if onLine != nil {
				onLine("out_time_us=10000000")
				onLine("speed=10.0x")
				onLine("progress=end")
			}
			return nil
		},
		PipeFramesFunc: baseExec.PipeFramesFunc,
	}

	srv, err := NewServer(Config{
		Host:           "127.0.0.1",
		WorkspaceDir:   ws,
		LookPath:       okLookPath,
		Executor:       segExec,
		GOOS:           "linux",
		MaxUploadBytes: 5 * 1024 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// 1. Probe two uploaded tracks.
	probeReq, _ := newMultipartProbeRequest(
		t,
		map[string][]byte{"01_First.mp3": []byte("a"), "02_Second.mp3": []byte("b")},
		[]string{"01_First.mp3", "02_Second.mp3"},
	)
	probeRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("probe failed: %d %s", probeRec.Code, probeRec.Body.String())
	}
	var probed probeResponse
	if err := json.Unmarshal(probeRec.Body.Bytes(), &probed); err != nil {
		t.Fatal(err)
	}
	t1ID, t2ID := probed.Tracks[0].ID, probed.Tracks[1].ID

	// 2. Upload PNG for Track 1.
	var upBuf bytes.Buffer
	upMW := multipart.NewWriter(&upBuf)
	part, _ := upMW.CreateFormFile("file", "art1.png")
	_, _ = part.Write(squarePNG)
	_ = upMW.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/sessions/"+probed.SessionID+"/tracks/"+t1ID+"/media", &upBuf)
	upReq.Header.Set("Content-Type", upMW.FormDataContentType())
	upReq.RemoteAddr = "127.0.0.1:50000"
	upRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("track media upload failed: %d %s", upRec.Code, upRec.Body.String())
	}

	// 3. Table-driven /api/estimate tests across black, visualizer, upload, and invalid inputs.
	for _, tc := range []struct {
		name     string
		payload  map[string]any
		wantCode int
		wantPath render.Path
	}{
		{
			name: "non-segmented bgMode black",
			payload: map[string]any{
				"sessionId":     probed.SessionID,
				"trackIds":      []string{t1ID, t2ID},
				"bgMode":        "black",
				"overlayTitles": true,
			},
			wantCode: http.StatusOK,
			wantPath: render.PathD,
		},
		{
			name: "segmented layer0Mode black with trackOverrides and dip",
			payload: map[string]any{
				"sessionId":       probed.SessionID,
				"trackIds":        []string{t1ID, t2ID},
				"layer0Mode":      "black",
				"segmented":       true,
				"trackTransition": "dip",
				"trackOverrides": []map[string]any{
					{"trackId": t1ID, "layerMode": "card", "source": "upload"},
					{"trackId": t2ID, "layerMode": "backdrop", "source": "backdrop"},
				},
			},
			wantCode: http.StatusOK,
			wantPath: render.PathD,
		},
		{
			name: "segmented layer0Mode visualizer with trackOverrides",
			payload: map[string]any{
				"sessionId":  probed.SessionID,
				"trackIds":   []string{t1ID, t2ID},
				"layer0Mode": "visualizer",
				"visualizer": "bars",
				"segmented":  true,
				"trackOverrides": []map[string]any{
					{"trackId": t1ID, "layerMode": "card", "source": "upload"},
					{"trackId": t2ID, "layerMode": "backdrop", "source": "backdrop"},
				},
			},
			wantCode: http.StatusOK,
			wantPath: render.PathD,
		},
		{
			name: "segmented layer0Mode upload with loop.mp4",
			payload: map[string]any{
				"sessionId":  probed.SessionID,
				"trackIds":   []string{t1ID, t2ID},
				"layer0Mode": "upload",
				"bgName":     "loop.mp4",
				"segmented":  true,
				"trackOverrides": []map[string]any{
					{"trackId": t1ID, "layerMode": "fullscreen", "source": "upload"},
					{"trackId": t2ID, "layerMode": "backdrop", "source": "backdrop"},
				},
			},
			wantCode: http.StatusOK,
			wantPath: render.PathA,
		},
		{
			name: "invalid layer0Mode returns 400",
			payload: map[string]any{
				"sessionId":  probed.SessionID,
				"trackIds":   []string{t1ID, t2ID},
				"layer0Mode": "neon",
			},
			wantCode: http.StatusBadRequest,
		},
		{
			name: "unknown trackId in trackOverrides returns 400",
			payload: map[string]any{
				"sessionId":  probed.SessionID,
				"trackIds":   []string{t1ID, t2ID},
				"layer0Mode": "black",
				"segmented":  true,
				"trackOverrides": []map[string]any{
					{"trackId": "trk_999", "layerMode": "backdrop", "source": "backdrop"},
				},
			},
			wantCode: http.StatusBadRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.payload)
			req := httptest.NewRequest(http.MethodPost, "/api/estimate", bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = "127.0.0.1:50000"
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantCode == http.StatusOK {
				var est render.MixEstimate
				if err := json.Unmarshal(rec.Body.Bytes(), &est); err != nil {
					t.Fatal(err)
				}
				if est.Path != tc.wantPath || est.PointSec <= 0 {
					t.Fatalf("unexpected estimate: %+v", est)
				}
			}
		})
	}

	// 4. Segmented POST /api/render with layer0Mode=black + trackOverrides + dip transition.
	renderBody, _ := json.Marshal(map[string]any{
		"sessionId":        probed.SessionID,
		"trackIds":         []string{t1ID, t2ID},
		"layer0Mode":       "black",
		"segmented":        true,
		"trackTransition":  "dip",
		"trackMediaLayout": "auto",
		"overlayTitles":    true,
		"out":              "seg_black.mp4",
		"timestamps":       "seg_black.txt",
		"trackOverrides": []map[string]any{
			{"trackId": t1ID, "layerMode": "card", "source": "upload"},
			{"trackId": t2ID, "layerMode": "backdrop", "source": "backdrop"},
		},
	})
	renderReq := httptest.NewRequest(http.MethodPost, "/api/render", bytes.NewReader(renderBody))
	renderReq.Header.Set("Content-Type", "application/json")
	renderReq.RemoteAddr = "127.0.0.1:50000"
	renderRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(renderRec, renderReq)
	if renderRec.Code != http.StatusAccepted {
		t.Fatalf("segmented render failed: %d %s", renderRec.Code, renderRec.Body.String())
	}
	var started renderStartResponse
	if err := json.Unmarshal(renderRec.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	if !started.Segmented || started.RenderingPath != "Path D" {
		t.Fatalf("unexpected render start response: %+v", started)
	}

	sseReq := httptest.NewRequest(http.MethodGet, started.EventsURL, nil)
	sseRec := newSSERecorder()
	srv.Handler().ServeHTTP(sseRec, sseReq)
	if !strings.Contains(sseRec.String(), "event: complete") {
		t.Fatalf("expected complete SSE event for segmented render, got:\n%s", sseRec.String())
	}

	mu.Lock()
	var sawConcat bool
	for _, args := range ffmpegArgs {
		if strings.Contains(strings.Join(args, " "), "-f concat") {
			sawConcat = true
			break
		}
	}
	mu.Unlock()
	if !sawConcat {
		t.Fatalf("expected Option A segment concat ffmpeg command, got %v", ffmpegArgs)
	}

	// 5. Segmented multipart upload BG + trackOverrides.
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	mpCfg, _ := json.Marshal(map[string]any{
		"sessionId":  probed.SessionID,
		"trackIds":   []string{t1ID, t2ID},
		"layer0Mode": "upload",
		"segmented":  true,
		"out":        "seg_upload.mp4",
		"timestamps": "seg_upload.txt",
		"trackOverrides": []map[string]any{
			{"trackId": t1ID, "layerMode": "card", "source": "upload"},
			{"trackId": t2ID, "layerMode": "backdrop", "source": "backdrop"},
		},
	})
	_ = mw.WriteField("config", string(mpCfg))
	bgPart, _ := mw.CreateFormFile("bg", "l0.png")
	_, _ = bgPart.Write(squarePNG)
	_ = mw.Close()

	mpReq := httptest.NewRequest(http.MethodPost, "/api/render", &mpBuf)
	mpReq.Header.Set("Content-Type", mw.FormDataContentType())
	mpReq.RemoteAddr = "127.0.0.1:50000"
	mpRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(mpRec, mpReq)
	if mpRec.Code != http.StatusAccepted {
		t.Fatalf("multipart segmented render failed: %d %s", mpRec.Code, mpRec.Body.String())
	}
	var mpStarted renderStartResponse
	_ = json.Unmarshal(mpRec.Body.Bytes(), &mpStarted)
	mpSSE := newSSERecorder()
	srv.Handler().ServeHTTP(mpSSE, httptest.NewRequest(http.MethodGet, mpStarted.EventsURL, nil))
	if !strings.Contains(mpSSE.String(), "event: complete") {
		t.Fatalf("expected complete SSE for multipart segmented render, got:\n%s", mpSSE.String())
	}

	// 6. Non-loopback 0.0.0.0 rejects trackOverrides with source=local -> 403 Forbidden.
	lanSrv, err := NewServer(Config{
		Host:         "0.0.0.0",
		WorkspaceDir: ws,
		LookPath:     okLookPath,
		Executor:     segExec,
		GOOS:         "linux",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer lanSrv.Close()

	lanProbeReq, _ := newMultipartProbeRequest(t, map[string][]byte{"01.mp3": []byte("a")}, []string{"01.mp3"})
	lanProbeReq.RemoteAddr = "192.168.1.50:51000"
	lanProbeRec := httptest.NewRecorder()
	lanSrv.Handler().ServeHTTP(lanProbeRec, lanProbeReq)
	var lanProbed probeResponse
	_ = json.Unmarshal(lanProbeRec.Body.Bytes(), &lanProbed)

	lanRenderBody, _ := json.Marshal(map[string]any{
		"sessionId":  lanProbed.SessionID,
		"trackIds":   []string{lanProbed.Tracks[0].ID},
		"layer0Mode": "black",
		"segmented":  true,
		"trackOverrides": []map[string]any{
			{"trackId": lanProbed.Tracks[0].ID, "layerMode": "card", "source": "local"},
		},
	})
	lanRenderReq := httptest.NewRequest(http.MethodPost, "/api/render", bytes.NewReader(lanRenderBody))
	lanRenderReq.Header.Set("Content-Type", "application/json")
	lanRenderReq.RemoteAddr = "192.168.1.50:51000"
	lanRenderRec := httptest.NewRecorder()
	lanSrv.Handler().ServeHTTP(lanRenderRec, lanRenderReq)
	if lanRenderRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for LAN render with source=local override, got %d: %s", lanRenderRec.Code, lanRenderRec.Body.String())
	}

	// 7. Regression: explicit segmented=false after uploading Track media keeps non-segmented Path D.
	var upMediaBuf bytes.Buffer
	upMediaMW := multipart.NewWriter(&upMediaBuf)
	mediaPart, err := upMediaMW.CreateFormFile("file", "square.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = mediaPart.Write([]byte("fake-png"))
	_ = upMediaMW.Close()
	upMediaReq := httptest.NewRequest(http.MethodPost, "/api/sessions/"+probed.SessionID+"/tracks/"+probed.Tracks[0].ID+"/media", &upMediaBuf)
	upMediaReq.Header.Set("Content-Type", upMediaMW.FormDataContentType())
	upMediaReq.RemoteAddr = "127.0.0.1:50000"
	upMediaRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(upMediaRec, upMediaReq)
	if upMediaRec.Code != http.StatusOK {
		t.Fatalf("upload track media failed: %d %s", upMediaRec.Code, upMediaRec.Body.String())
	}

	// 7a. Unpinned upload with trackMediaLayout=fullscreen applies fullscreen rather than staying pinned to card.
	unpinnedEstBody, _ := json.Marshal(map[string]any{
		"sessionId":        probed.SessionID,
		"trackIds":         []string{probed.Tracks[0].ID, probed.Tracks[1].ID},
		"layer0Mode":       "black",
		"segmented":        true,
		"trackMediaLayout": "fullscreen",
		"trackOverrides": []map[string]any{
			{"trackId": probed.Tracks[0].ID, "layerMode": "", "source": "upload"},
			{"trackId": probed.Tracks[1].ID, "layerMode": "backdrop", "source": "backdrop"},
		},
	})
	unpinnedEstReq := httptest.NewRequest(http.MethodPost, "/api/estimate", bytes.NewReader(unpinnedEstBody))
	unpinnedEstReq.Header.Set("Content-Type", "application/json")
	unpinnedEstReq.RemoteAddr = "127.0.0.1:50000"
	unpinnedEstRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unpinnedEstRec, unpinnedEstReq)
	if unpinnedEstRec.Code != http.StatusOK {
		t.Fatalf("unpinned layout estimate failed: %d %s", unpinnedEstRec.Code, unpinnedEstRec.Body.String())
	}

	// 7b. Explicit segmented=false overrides prior upload in session and runs standard Path D.
	offBody, _ := json.Marshal(map[string]any{
		"sessionId":            probed.SessionID,
		"trackIds":             []string{probed.Tracks[0].ID, probed.Tracks[1].ID},
		"bgMode":               "visualizer",
		"visualizer":           "bars",
		"visualizerTheme":      "studio-mint",
		"visualizerResolution": "1080p",
		"segmented":            false,
	})
	offReq := httptest.NewRequest(http.MethodPost, "/api/render", bytes.NewReader(offBody))
	offReq.Header.Set("Content-Type", "application/json")
	offReq.RemoteAddr = "127.0.0.1:50000"
	offRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(offRec, offReq)
	if offRec.Code != http.StatusAccepted {
		t.Fatalf("non-segmented render after upload failed: %d %s", offRec.Code, offRec.Body.String())
	}
	var offStarted renderStartResponse
	_ = json.Unmarshal(offRec.Body.Bytes(), &offStarted)
	if offStarted.Segmented {
		t.Fatalf("expected segmented=false when explicitly disabled, got segmented=true")
	}
	offSSE := newSSERecorder()
	srv.Handler().ServeHTTP(offSSE, httptest.NewRequest(http.MethodGet, offStarted.EventsURL, nil))
	if !strings.Contains(offSSE.String(), "event: complete") {
		t.Fatalf("expected complete SSE for non-segmented render, got:\n%s", offSSE.String())
	}
}

func TestHandleEstimateForwardsSegmentVideoMetadataAndMultipartReset(t *testing.T) {
	ws := t.TempDir()
	probeMeta := `{"streams":[{"codec_type":"video","width":3840,"height":2160,"r_frame_rate":"60/1"}]}`
	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: ws,
		LookPath:     okLookPath,
		Executor: &render.FakeMediaExecutor{
			RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name == "ffprobe" && len(args) > 0 && strings.HasSuffix(args[len(args)-1], ".mp4") {
					return []byte(probeMeta), nil
				}
				return []byte(`{"format":{"duration":"180.0","tags":{}},"streams":[]}`), nil
			},
		},
		GOOS:           "linux",
		MaxUploadBytes: 5 * 1024 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	probeReq, _ := newMultipartProbeRequest(
		t,
		map[string][]byte{"01_First.mp3": []byte("a"), "02_Second.mp3": []byte("b")},
		[]string{"01_First.mp3", "02_Second.mp3"},
	)
	probeRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("probe failed: %d %s", probeRec.Code, probeRec.Body.String())
	}
	var probed probeResponse
	if err := json.Unmarshal(probeRec.Body.Bytes(), &probed); err != nil {
		t.Fatal(err)
	}
	t1ID, t2ID := probed.Tracks[0].ID, probed.Tracks[1].ID

	uploadMedia := func(filename, layerMode string, content []byte) {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		if layerMode != "" {
			if err := mw.WriteField("layerMode", layerMode); err != nil {
				t.Fatal(err)
			}
		}
		part, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+probed.SessionID+"/tracks/"+t1ID+"/media", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload %s failed: %d %s", filename, rec.Code, rec.Body.String())
		}
	}

	// 1. Multipart upload of 4K 60fps video populates mediaFPS/mediaWidth/mediaHeight and informs /api/estimate.
	uploadMedia("hero_4k60.mp4", "fullscreen", []byte("fake-mp4-video"))
	_, vidMedia, _, _, err := srv.store.getSessionTrackMedia(probed.SessionID, t1ID)
	if err != nil {
		t.Fatal(err)
	}
	if vidMedia.mediaFPS != 60 || vidMedia.mediaWidth != 3840 || vidMedia.mediaHeight != 2160 {
		t.Fatalf("expected probed 4K 60fps metadata on uploaded video, got %+v", vidMedia)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"sessionId":  probed.SessionID,
		"trackIds":   []string{t1ID, t2ID},
		"layer0Mode": "black",
		"segmented":  true,
	})
	est4KReq := httptest.NewRequest(http.MethodPost, "/api/estimate", bytes.NewReader(reqBody))
	est4KReq.Header.Set("Content-Type", "application/json")
	est4KReq.RemoteAddr = "127.0.0.1:50000"
	est4KRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(est4KRec, est4KReq)
	if est4KRec.Code != http.StatusOK {
		t.Fatalf("/api/estimate (4K60) failed: %d %s", est4KRec.Code, est4KRec.Body.String())
	}
	var estWith4K60 render.MixEstimate
	if err := json.Unmarshal(est4KRec.Body.Bytes(), &estWith4K60); err != nil {
		t.Fatal(err)
	}

	// 2. Overwriting Track 1 with a multipart image clears stale video FPS/dimensions and drops the estimate.
	uploadMedia("cover.png", "card", makeTestPNGBytes(t, 32, 32))
	_, imgMedia, _, _, err := srv.store.getSessionTrackMedia(probed.SessionID, t1ID)
	if err != nil {
		t.Fatal(err)
	}
	if imgMedia.mediaFPS != 0 || imgMedia.mediaWidth != 0 || imgMedia.mediaHeight != 0 {
		t.Fatalf("expected multipart image upload to reset stale video metrics, got %+v", imgMedia)
	}

	estImgReq := httptest.NewRequest(http.MethodPost, "/api/estimate", bytes.NewReader(reqBody))
	estImgReq.Header.Set("Content-Type", "application/json")
	estImgReq.RemoteAddr = "127.0.0.1:50000"
	estImgRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(estImgRec, estImgReq)
	if estImgRec.Code != http.StatusOK {
		t.Fatalf("/api/estimate (image) failed: %d %s", estImgRec.Code, estImgRec.Body.String())
	}
	var estAfterReset render.MixEstimate
	if err := json.Unmarshal(estImgRec.Body.Bytes(), &estAfterReset); err != nil {
		t.Fatal(err)
	}
	if estWith4K60.PointSec <= estAfterReset.PointSec {
		t.Fatalf("expected 4K 60fps segment estimate (%.2f) > reset image estimate (%.2f)", estWith4K60.PointSec, estAfterReset.PointSec)
	}
}

func TestHealthAndRenderVisualizerPositionSize(t *testing.T) {
	ws := t.TempDir()
	audioDir := filepath.Join(ws, "mix")
	if err := os.Mkdir(audioDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(audioDir, "01_Track.mp3"), []byte("a1"), 0644); err != nil {
		t.Fatal(err)
	}

	srv, err := NewServer(Config{
		Host:         "127.0.0.1",
		WorkspaceDir: ws,
		LookPath:     okLookPath,
		Executor:     stubPipelineRunner(t, map[string]string{"01_Track": "10.0"}),
		GOOS:         "linux",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// 1. /api/health exposes 5 positions and 5 sizes.
	hReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	hReq.RemoteAddr = "127.0.0.1:50000"
	hRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(hRec, hReq)
	if hRec.Code != http.StatusOK {
		t.Fatalf("/api/health status = %d: %s", hRec.Code, hRec.Body.String())
	}
	var health healthResponse
	if err := json.Unmarshal(hRec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if len(health.VisualizerPositions) != 5 || len(health.VisualizerSizes) != 5 {
		t.Fatalf("expected 5 positions and 5 sizes, got %d and %d", len(health.VisualizerPositions), len(health.VisualizerSizes))
	}
	if len(health.ArtCardPositions) != 7 || len(health.ArtCardSizes) != 4 {
		t.Fatalf("expected 7 artCardPositions and 4 artCardSizes, got %d and %d", len(health.ArtCardPositions), len(health.ArtCardSizes))
	}

	// 2. /api/render rejects invalid visualizerPosition, out-of-bounds custom visualizerSize,
	//    and invalid artCardPosition / artCardSize.
	for _, tc := range []struct {
		name     string
		pos      string
		size     string
		cardPos  string
		cardSize string
	}{
		{"invalid position", "middle", "small", "", ""},
		{"invalid size", "bottom", "9999x100", "", ""},
		{"invalid percent size", "bottom", "120%x30%", "", ""},
		{"invalid art card position", "center", "full", "nowhere", ""},
		{"invalid art card size", "center", "full", "center", "20x20"},
	} {
		body, _ := json.Marshal(renderConfigRequest{
			AudioDir:           audioDir,
			BGMode:             "visualizer",
			Visualizer:         "cqt",
			VisualizerPosition: tc.pos,
			VisualizerSize:     tc.size,
			ArtCardPosition:    tc.cardPos,
			ArtCardSize:        tc.cardSize,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/render", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}
}

func TestPerTrackVisualizerAndOverlayOverridesUI(t *testing.T) {
	srv, err := NewServer(Config{
		Host:     "127.0.0.1",
		LookPath: func(string) (string, error) { return "/usr/bin/ffmpeg", nil },
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}

	// 1. index.html contains Layout A multi-open collapsible dock controls & Reset to Mix Default.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / failed: %d", rec.Code)
	}
	html := rec.Body.String()
	for _, needle := range []string{
		`id="dock-sec-source"`,
		`id="dock-sec-viz"`,
		`id="dock-sec-loop"`,
		`id="dock-sec-overlay"`,
		`id="track-reset-defaults-btn"`,
		`id="track-override-status-badge"`,
		`id="track-viz-position"`,
		`id="track-viz-size"`,
		`id="track-viz-primary"`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("expected index.html to contain %s", needle)
		}
	}

	// 2. mixer.TrackVisualizerOverride.ToVisualizerConfig handles custom 3-channel colors + PR #76 position/size.
	glow := true
	bright := 80
	cfg, err := (&mixer.TrackVisualizerOverride{
		Preset:         "bars",
		Theme:          "custom",
		PrimaryColor:   "#3EE6B5",
		SecondaryColor: "#E8BE5A",
		BGColor:        "#0B0C0D",
		Position:       "bottom",
		Size:           "compact-bar",
		Glow:           &glow,
		Brightness:     &bright,
	}).ToVisualizerConfig(render.Resolution1080p)
	if err != nil {
		t.Fatalf("ToVisualizerConfig failed: %v", err)
	}
	if cfg.Preset != "bars" || cfg.Position != "bottom" || cfg.Size != "compact-bar" || cfg.Brightness != 80 {
		t.Fatalf("unexpected parsed visualizer config: %+v", cfg)
	}

	// 3. indexTrackOverrides rejects invalid per-Track visualizer preset, transition, negative titleDuration, trackBpm, and motionSubtlety.
	negDur := -5
	for _, tc := range []struct {
		name string
		ov   trackOverrideDTO
	}{
		{"invalid viz preset", trackOverrideDTO{TrackID: "t1", Source: "visualizer", Visualizer: &mixer.TrackVisualizerOverride{Preset: "bogus"}}},
		{"invalid transition", trackOverrideDTO{TrackID: "t1", Transition: "wipe"}},
		{"negative titleDuration", trackOverrideDTO{TrackID: "t1", TitleDuration: &negDur}},
		{"negative trackBpm", trackOverrideDTO{TrackID: "t1", TrackBPM: -1}},
		{"motionSubtlety > 100", trackOverrideDTO{TrackID: "t1", MotionSubtlety: 101}},
	} {
		if _, err := indexTrackOverrides([]string{"t1"}, []trackOverrideDTO{tc.ov}); err == nil {
			t.Fatalf("%s: expected validation error, got nil", tc.name)
		}
	}

	// 4. buildUITrackOverrides preserves UseEmbeddedArt on explicit source=id3 and blocks local/sidecar on LAN sessions.
	tracks := []mixer.Track{
		{Path: filepath.Join(t.TempDir(), "01.mp3"), FileName: "01.mp3", DisplayTitle: "One", Duration: 15, HasEmbeddedArt: true, EmbeddedArtWidth: 1600, EmbeddedArtHeight: 900},
	}
	sessMedia := []sessionTrackMedia{
		{source: "inherit", sidecarPath: "/host/sidecar.png", sidecarKind: render.BackgroundKindImage, defaultMediaSource: "sidecar"},
	}
	id3Ov, status, err := srv.buildUITrackOverrides(context.Background(), "s1", []string{"t1"}, tracks, sessMedia, "", []trackOverrideDTO{
		{TrackID: "t1", Source: "id3"},
	}, false, false)
	if err != nil || status != http.StatusOK {
		t.Fatalf("expected source=id3 override to succeed on LAN, got status=%d err=%v", status, err)
	}
	if !id3Ov[0].UseEmbeddedArt || id3Ov[0].MediaWidth != 1600 || id3Ov[0].MediaHeight != 900 {
		t.Fatalf("expected UseEmbeddedArt and embedded dimensions, got %+v", id3Ov[0])
	}
	// Inherit with sidecar on non-loopback must not attach host sidecar path.
	lanInherit, status, err := srv.buildUITrackOverrides(context.Background(), "s1", []string{"t1"}, tracks, sessMedia, "", nil, false, false)
	if err != nil || status != http.StatusOK {
		t.Fatalf("expected inherit override to succeed on LAN, got status=%d err=%v", status, err)
	}
	if !lanInherit[0].ExplicitEmpty || lanInherit[0].MediaPath != "" {
		t.Fatalf("expected non-loopback inherit to hide host sidecar, got %+v", lanInherit[0])
	}
	// Explicit sidecar source on non-loopback must return 403.
	if _, status, err := srv.buildUITrackOverrides(context.Background(), "s1", []string{"t1"}, tracks, sessMedia, "", []trackOverrideDTO{
		{TrackID: "t1", Source: "sidecar"},
	}, false, false); err == nil || status != http.StatusForbidden {
		t.Fatalf("expected 403 on non-loopback sidecar override, got status=%d err=%v", status, err)
	}

	// 5. /api/estimate delegates per-Track Auto Visualizer override through MixPlan.ResolveSegments (30 fps bump).
	probeReq, _ := newMultipartProbeRequest(t, map[string][]byte{"01.mp3": []byte("a")}, []string{"01.mp3"})
	probeReq.RemoteAddr = "127.0.0.1:50000"
	probeRec := httptest.NewRecorder()
	srv2, err := NewServer(Config{
		Host:           "127.0.0.1",
		LookPath:       okLookPath,
		Executor:       stubPipelineRunner(t, map[string]string{"track_0001": "20.0"}),
		MaxUploadBytes: 5 * 1024 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv2.Close()
	srv2.Handler().ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("probe failed: %d %s", probeRec.Code, probeRec.Body.String())
	}
	var probed probeResponse
	if err := json.Unmarshal(probeRec.Body.Bytes(), &probed); err != nil {
		t.Fatal(err)
	}
	estBody, _ := json.Marshal(map[string]any{
		"sessionId":  probed.SessionID,
		"trackIds":   []string{probed.Tracks[0].ID},
		"layer0Mode": "black",
		"segmented":  true,
		"trackOverrides": []map[string]any{
			{
				"trackId":       probed.Tracks[0].ID,
				"source":        "visualizer",
				"layerMode":     "backdrop",
				"overlayTitles": true,
				"visualizer":    map[string]any{"preset": "bars"},
			},
		},
	})
	estReq := httptest.NewRequest(http.MethodPost, "/api/estimate", bytes.NewReader(estBody))
	estReq.Header.Set("Content-Type", "application/json")
	estReq.RemoteAddr = "127.0.0.1:50000"
	estRec := httptest.NewRecorder()
	srv2.Handler().ServeHTTP(estRec, estReq)
	if estRec.Code != http.StatusOK {
		t.Fatalf("/api/estimate with per-Track visualizer failed: %d %s", estRec.Code, estRec.Body.String())
	}
	var est render.MixEstimate
	if err := json.Unmarshal(estRec.Body.Bytes(), &est); err != nil {
		t.Fatal(err)
	}
	blackBody, _ := json.Marshal(map[string]any{
		"sessionId":  probed.SessionID,
		"trackIds":   []string{probed.Tracks[0].ID},
		"layer0Mode": "black",
		"segmented":  true,
		"trackOverrides": []map[string]any{
			{"trackId": probed.Tracks[0].ID, "source": "backdrop", "layerMode": "backdrop"},
		},
	})
	blackReq := httptest.NewRequest(http.MethodPost, "/api/estimate", bytes.NewReader(blackBody))
	blackReq.Header.Set("Content-Type", "application/json")
	blackReq.RemoteAddr = "127.0.0.1:50000"
	blackRec := httptest.NewRecorder()
	srv2.Handler().ServeHTTP(blackRec, blackReq)
	if blackRec.Code != http.StatusOK {
		t.Fatalf("/api/estimate black backdrop failed: %d %s", blackRec.Code, blackRec.Body.String())
	}
	var estBlack render.MixEstimate
	if err := json.Unmarshal(blackRec.Body.Bytes(), &estBlack); err != nil {
		t.Fatal(err)
	}
	if est.PointSec <= estBlack.PointSec {
		t.Fatalf("expected per-Track bars visualizer estimate (%.2fs) > black backdrop estimate (%.2fs) due to 30 fps bump", est.PointSec, estBlack.PointSec)
	}
}

func TestServerDetectPathDEncoderResolutionKeyed(t *testing.T) {
	var probes atomic.Int32
	runner := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		probes.Add(1)
		if strings.Contains(strings.Join(args, " "), "-q:v 80") {
			return nil, errors.New("intel mac: -q:v unsupported")
		}
		return nil, nil
	}
	srv, err := NewServer(Config{
		Host:     "127.0.0.1",
		GOOS:     "darwin",
		LookPath: okLookPath,
		Executor: &render.FakeMediaExecutor{RunFunc: runner},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	want := []struct {
		res     string
		bitrate string
	}{
		{render.Resolution1080p, "16000k"},
		{render.Resolution1440p, "24000k"},
		{render.Resolution4K, "36000k"},
	}

	var wg sync.WaitGroup
	for range 6 {
		for _, tc := range want {
			wg.Add(1)
			go func(res, bitrate string) {
				defer wg.Done()
				info := srv.detectPathDEncoder(context.Background(), res)
				if info.Name != "h264_videotoolbox" {
					t.Errorf("res=%s: got encoder %q, want h264_videotoolbox", res, info.Name)
				}
				if !slices.Contains(info.Args, bitrate) {
					t.Errorf("res=%s: args=%v missing resolution-scaled bitrate %s", res, info.Args, bitrate)
				}
			}(tc.res, tc.bitrate)
		}
	}
	wg.Wait()

	// Switching 1080p -> 1440p -> 4k probes each resolution exactly once (2 calls per resolution for Intel fallback).
	if got := probes.Load(); got != 6 {
		t.Fatalf("expected 6 ffmpeg probe calls across 3 resolutions, got %d", got)
	}
}

func TestHandleEstimateBackdropLoopBeatReactiveAndGeometry(t *testing.T) {
	var bgProbes atomic.Int32
	srv, err := NewServer(Config{
		Host:     "0.0.0.0",
		LookPath: okLookPath,
		Executor: &render.FakeMediaExecutor{
			RunFunc: func(_ context.Context, name string, args ...string) ([]byte, error) {
				joined := strings.Join(args, " ")
				if name == "ffprobe" {
					if strings.Contains(joined, "backdrop_loop.mp4") {
						bgProbes.Add(1)
						return []byte(`{"format":{"duration":"6.0"},"streams":[{"codec_type":"video","codec_name":"h264","width":1920,"height":1080,"avg_frame_rate":"30/1"}]}`), nil
					}
					if strings.Contains(joined, "format_tags=title") {
						return []byte(`{"format":{"duration":"120.0","tags":{"title":"Track One"}}}`), nil
					}
					return []byte(`{"streams":[]}`), nil
				}
				return nil, errors.New("no hwaccel")
			},
		},
		MaxUploadBytes: 5 * 1024 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	probeReq, _ := newMultipartProbeRequest(t, map[string][]byte{"01.mp3": []byte("a")}, []string{"01.mp3"})
	probeReq.RemoteAddr = "127.0.0.1:50000"
	probeRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("probe failed: %d %s", probeRec.Code, probeRec.Body.String())
	}
	var probed probeResponse
	if err := json.Unmarshal(probeRec.Body.Bytes(), &probed); err != nil {
		t.Fatal(err)
	}
	tid := probed.Tracks[0].ID

	postEst := func(remoteAddr string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/estimate", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = remoteAddr
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	// Missing backdrop loop returns 400.
	if rec := postEst("127.0.0.1:50000", map[string]any{
		"sessionId":       probed.SessionID,
		"trackIds":        []string{tid},
		"bgMode":          "upload",
		"bgName":          "cover.png",
		"useBackdropLoop": true,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when backdrop loop missing, got %d: %s", rec.Code, rec.Body.String())
	}

	// Stage a session-confined backdrop_loop.mp4.
	tempDir, err := srv.store.ensureSessionTempDir(probed.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	loopPath := filepath.Join(tempDir, "backdrop_loop.mp4")
	if err := os.WriteFile(loopPath, []byte("mp4"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.setSessionBackdropLoop(probed.SessionID, loopPath); err != nil {
		t.Fatal(err)
	}

	// LAN useBackdropLoop succeeds without 403 and upgrades static cover.png from Path C to Path A (or Path B with titles).
	recLoopA := postEst("192.168.1.25:50000", map[string]any{
		"sessionId":       probed.SessionID,
		"trackIds":        []string{tid},
		"bgMode":          "upload",
		"bgName":          "cover.png",
		"useBackdropLoop": true,
	})
	if recLoopA.Code != http.StatusOK {
		t.Fatalf("expected 200 for LAN useBackdropLoop estimate, got %d: %s", recLoopA.Code, recLoopA.Body.String())
	}
	var estA render.MixEstimate
	if err := json.Unmarshal(recLoopA.Body.Bytes(), &estA); err != nil {
		t.Fatal(err)
	}
	if estA.Path != render.PathA || estA.LoopDurationSec != 6.0 || estA.LoopFPS != 30 || bgProbes.Load() < 1 {
		t.Fatalf("unexpected backdrop loop Path A estimate: %+v (bgProbes=%d)", estA, bgProbes.Load())
	}

	// Segmented + useBackdropLoop + overlayTitles upgrades to Path B video estimate > static Path C.
	recStatic := postEst("127.0.0.1:50000", map[string]any{
		"sessionId":     probed.SessionID,
		"trackIds":      []string{tid},
		"bgMode":        "upload",
		"bgName":        "cover.png",
		"segmented":     true,
		"overlayTitles": true,
	})
	recLoopSeg := postEst("127.0.0.1:50000", map[string]any{
		"sessionId":       probed.SessionID,
		"trackIds":        []string{tid},
		"bgMode":          "upload",
		"bgName":          "cover.png",
		"segmented":       true,
		"overlayTitles":   true,
		"useBackdropLoop": true,
	})
	if recStatic.Code != http.StatusOK || recLoopSeg.Code != http.StatusOK {
		t.Fatalf("segmented estimates failed: static=%d loop=%d", recStatic.Code, recLoopSeg.Code)
	}
	var estStatic, estLoopSeg render.MixEstimate
	_ = json.Unmarshal(recStatic.Body.Bytes(), &estStatic)
	_ = json.Unmarshal(recLoopSeg.Body.Bytes(), &estLoopSeg)
	if estLoopSeg.Path != render.PathB || estLoopSeg.VideoSec <= estStatic.VideoSec {
		t.Fatalf("expected segmented backdrop loop Path B (%+v) > static (%+v)", estLoopSeg, estStatic)
	}

	// beatReactive promotes static upload cover.png estimate above static 2fps.
	recBeat := postEst("127.0.0.1:50000", map[string]any{
		"sessionId":    probed.SessionID,
		"trackIds":     []string{tid},
		"bgMode":       "upload",
		"bgName":       "cover.png",
		"beatReactive": true,
	})
	if recBeat.Code != http.StatusOK {
		t.Fatalf("beatReactive estimate failed: %d %s", recBeat.Code, recBeat.Body.String())
	}
	var estBeat render.MixEstimate
	_ = json.Unmarshal(recBeat.Body.Bytes(), &estBeat)
	if !estBeat.Segmented || estBeat.VideoSec <= estStatic.VideoSec {
		t.Fatalf("expected beatReactive segmented estimate (%+v) > static (%+v)", estBeat, estStatic)
	}

	// Valid Stage geometry succeeds; invalid visualizerPosition / visualizerSize / artCardPosition / artCardSize return 400.
	if rec := postEst("127.0.0.1:50000", map[string]any{
		"sessionId":          probed.SessionID,
		"trackIds":           []string{tid},
		"bgMode":             "visualizer",
		"visualizer":         "bars",
		"visualizerPosition": "bottom",
		"visualizerSize":     "compact-bar",
		"artCardPosition":    "top-right",
		"artCardSize":        "small",
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid Stage geometry, got %d: %s", rec.Code, rec.Body.String())
	}
	for _, bad := range []map[string]any{
		{"bgMode": "visualizer", "visualizer": "bars", "visualizerPosition": "nowhere"},
		{"bgMode": "visualizer", "visualizer": "bars", "visualizerSize": "huge"},
		{"bgMode": "visualizer", "visualizer": "bars", "artCardPosition": "corner-99"},
		{"bgMode": "visualizer", "visualizer": "bars", "artCardSize": "0x0"},
	} {
		bad["sessionId"] = probed.SessionID
		bad["trackIds"] = []string{tid}
		if rec := postEst("127.0.0.1:50000", bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid geometry %+v, got %d: %s", bad, rec.Code, rec.Body.String())
		}
	}
}
