package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/mixjob"
	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
)

type trackDTO struct {
	ID                 string  `json:"id"`
	FileName           string  `json:"fileName"`
	DisplayTitle       string  `json:"displayTitle"`
	Duration           float64 `json:"duration"`
	HasEmbeddedArt     bool    `json:"hasEmbeddedArt"`
	EmbeddedArtWidth   int     `json:"embeddedArtWidth"`
	EmbeddedArtHeight  int     `json:"embeddedArtHeight"`
	SidecarName        string  `json:"sidecarName"`
	SidecarKind        string  `json:"sidecarKind"`
	DefaultMediaSource string  `json:"defaultMediaSource"`
	DefaultLayerMode   string  `json:"defaultLayerMode"`
	PreviewURL         string  `json:"previewUrl"`
}

type trackOverrideDTO struct {
	TrackID         string                         `json:"trackId"`
	LayerMode       string                         `json:"layerMode"`
	ArtCardPosition string                         `json:"artCardPosition,omitempty"`
	ArtCardSize     string                         `json:"artCardSize,omitempty"`
	Source          string                         `json:"source"`
	Visualizer      *mixer.TrackVisualizerOverride `json:"visualizer,omitempty"`
	OverlayTitles   *bool                          `json:"overlayTitles,omitempty"`
	DimTitles       *bool                          `json:"dimTitles,omitempty"`
	FontName        string                         `json:"fontName,omitempty"`
	TitleDuration   *int                           `json:"titleDuration,omitempty"`
	Transition      string                         `json:"transition,omitempty"`
	BeatReactive    *bool                          `json:"beatReactive,omitempty"`
	TrackBPM        float64                        `json:"trackBpm,omitempty"`
	MotionSubtlety  int                            `json:"motionSubtlety,omitempty"`
	IsLoop          bool                           `json:"isLoop,omitempty"`
	LoopProvider    string                         `json:"loopProvider,omitempty"`
	LoopModel       string                         `json:"loopModel,omitempty"`
	MediaName       string                         `json:"mediaName,omitempty"`
}

type trackMediaUpdateRequest struct {
	LocalPath       string `json:"localPath"`
	LayerMode       string `json:"layerMode"`
	RevertToDefault bool   `json:"revertToDefault"`
}

type trackMediaResponse struct {
	TrackID       string `json:"trackId"`
	Source        string `json:"source"`
	MediaName     string `json:"mediaName"`
	MediaKind     string `json:"mediaKind"`
	LayerMode     string `json:"layerMode"`
	ExplicitEmpty bool   `json:"explicitEmpty"`
	IsLoop        bool   `json:"isLoop"`
	EffectStyle   string `json:"effectStyle,omitempty"`
	PreviewURL    string `json:"previewUrl"`
}

type probeResponse struct {
	SessionID string     `json:"sessionId"`
	Source    string     `json:"source"`
	Tracks    []trackDTO `json:"tracks"`
}

type localProbeRequest struct {
	AudioDir string `json:"audioDir"`
	Shuffle  bool   `json:"shuffle"`
}

type bgMetaDTO struct {
	DurationSec float64 `json:"durationSec"`
	FPS         float64 `json:"fps"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	CodecName   string  `json:"codecName"`
	PixFmt      string  `json:"pixFmt"`
}

type estimateRequest struct {
	PreviewOnly          bool               `json:"previewOnly"`
	SessionID            string             `json:"sessionId"`
	TrackIDs             []string           `json:"trackIds"`
	TrackDurations       []float64          `json:"trackDurations"`
	AudioDir             string             `json:"audioDir"`
	OutDir               string             `json:"outDir"`
	Out                  string             `json:"out"`
	Timestamps           string             `json:"timestamps"`
	BGMode               string             `json:"bgMode"`
	Layer0Mode           string             `json:"layer0Mode"`
	BGPath               string             `json:"bgPath"`
	BGName               string             `json:"bgName"`
	BGMeta               *bgMetaDTO         `json:"bgMeta"`
	Crossfade            float64            `json:"crossfade"`
	Normalize            bool               `json:"normalize"`
	OverlayTitles        bool               `json:"overlayTitles"`
	TitleDuration        int                `json:"titleDuration"`
	FontName             string             `json:"fontName"`
	Shuffle              bool               `json:"shuffle"`
	Visualizer           string             `json:"visualizer"`
	VisualizerTheme      string             `json:"visualizerTheme"`
	VisualizerPrimary    string             `json:"visualizerPrimary"`
	VisualizerSecondary  string             `json:"visualizerSecondary"`
	VisualizerBG         string             `json:"visualizerBg"`
	VisualizerResolution string             `json:"visualizerResolution"`
	VisualizerPosition   string             `json:"visualizerPosition"`
	VisualizerSize       string             `json:"visualizerSize"`
	VisualizerGlow       *bool              `json:"visualizerGlow"`
	VisualizerBrightness *int               `json:"visualizerBrightness"`
	FadeToBlackMinutes   float64            `json:"fadeToBlackMinutes"`
	DimTitles            bool               `json:"dimTitles"`
	Segmented            *bool              `json:"segmented"`
	TrackTransition      string             `json:"trackTransition"`
	TrackMediaLayout     string             `json:"trackMediaLayout"`
	ArtCardPosition      string             `json:"artCardPosition"`
	ArtCardSize          string             `json:"artCardSize"`
	TrackOverrides       []trackOverrideDTO `json:"trackOverrides"`
	UseBackdropLoop      bool               `json:"useBackdropLoop"`
	AnimateLoops         bool               `json:"animateLoops"`
	BeatReactive         bool               `json:"beatReactive"`
	MotionSubtlety       int                `json:"motionSubtlety"`
	LoopProvider         string             `json:"loopProvider"`
	LoopModel            string             `json:"loopModel"`
	LoopDuration         float64            `json:"loopDuration"`
	LoopPrompt           string             `json:"loopPrompt"`
	LoopMaxCost          float64            `json:"loopMaxCost"`
	Sound                string             `json:"sound"`
}

type estimateResponse struct {
	render.MixEstimate
	CLICommand string                    `json:"cliCommand"`
	CLIArgs    []string                  `json:"cliArgs"`
	Manifest   *mixer.TrackMediaManifest `json:"manifest,omitempty"`
	Stage      mixer.StagePreview        `json:"stage"`
}

func (s *Server) handleSessionTrackAudio(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	tr, sessSource, tempDir, err := s.store.resolveTrackWithDir(r.PathValue("sessionId"), r.PathValue("trackId"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if !strings.EqualFold(filepath.Ext(tr.Path), ".mp3") {
		writeError(w, http.StatusBadRequest, "unsupported Track extension")
		return
	}

	var f *os.File
	if sessSource == "upload" && tempDir != "" {
		f, err = openFileInDir(tempDir, tr.Path)
	} else {
		f, _, _, err = s.openAllowedFile(tr.Path)
	}
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("cannot open Track audio: %v", err))
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "track audio unavailable")
		return
	}

	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, sanitizeBaseName(tr.FileName, "track.mp3"), info.ModTime(), f)
}

func (s *Server) handlePreviewBG(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if !s.localPathsAllowed(r) {
		writeError(w, http.StatusForbidden, "local Background Visual preview is disabled on non-loopback or --host 0.0.0.0 sessions")
		return
	}
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if rawPath == "" {
		writeError(w, http.StatusBadRequest, "path query parameter is required")
		return
	}
	if _, ok := render.CanonicalBackgroundExt(filepath.Ext(rawPath)); !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported Background Visual extension %q", filepath.Ext(rawPath)))
		return
	}
	f, bgPath, status, err := s.openAllowedFile(rawPath)
	if err != nil {
		if status == http.StatusNotFound {
			writeError(w, http.StatusNotFound, fmt.Sprintf("cannot open Background Visual: %v", err))
			return
		}
		writeError(w, status, err.Error())
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusBadRequest, "background visual path must reference a file")
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filepath.Base(bgPath), info.ModTime(), f)
}

func (s *Server) handleProbe(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		s.handleProbeMultipart(w, r)
		return
	}
	if !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be multipart/form-data or application/json")
		return
	}
	s.handleProbeLocal(w, r)
}

func (s *Server) handleProbeMultipart(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid multipart upload: %v", err))
		return
	}

	sessionDir, err := os.MkdirTemp("", "ytmix-ui-session-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("create upload workspace: %v", err))
		return
	}
	keepDir := false
	defer func() {
		if !keepDir {
			os.RemoveAll(sessionDir)
		}
	}()

	var uploaded []mixer.NamedTrackFile
	var totalWritten int64
	idx := 0

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			status := http.StatusBadRequest
			if isPayloadTooLarge(err) {
				status = http.StatusRequestEntityTooLarge
			}
			writeError(w, status, fmt.Sprintf("read upload stream: %v", err))
			return
		}

		formName := part.FormName()
		rawName := part.FileName()
		if rawName == "" || (formName != "tracks" && formName != "files") {
			_ = part.Close()
			continue
		}

		safeName := sanitizeBaseName(rawName, "upload.bin")
		if !strings.EqualFold(filepath.Ext(safeName), ".mp3") {
			_ = part.Close()
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported Track extension %q for %q (expected .mp3)", filepath.Ext(safeName), safeName))
			return
		}

		idx++
		dstName := fmt.Sprintf("track_%04d.mp3", idx)
		dstPath := filepath.Join(sessionDir, dstName)
		written, err := saveUploadedPartInDir(sessionDir, dstName, part, s.cfg.MaxUploadBytes-totalWritten)
		_ = part.Close()
		if err != nil {
			status := http.StatusBadRequest
			if isPayloadTooLarge(err) {
				status = http.StatusRequestEntityTooLarge
			}
			writeError(w, status, fmt.Sprintf("save uploaded Track %q: %v", safeName, err))
			return
		}
		totalWritten += written
		uploaded = append(uploaded, mixer.NamedTrackFile{
			Path:     dstPath,
			FileName: safeName,
		})
	}

	if len(uploaded) == 0 {
		writeError(w, http.StatusBadRequest, "no .mp3 Track files uploaded")
		return
	}

	tracks, err := probe.ProbeNamedTrackFilesWithArt(r.Context(), uploaded, render.CommandFunc(s.cfg.Executor))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	sessID, err := s.saveSession("upload", sessionDir, tracks, totalWritten)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	keepDir = true

	writeJSON(w, http.StatusOK, s.buildProbeResponse(sessID, "upload"))
}

func (s *Server) handleSessionTracksAppend(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "multipart/form-data") {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be multipart/form-data")
		return
	}

	sessionID := r.PathValue("sessionId")
	sessionDir, remainingBudget, status, err := s.store.prepareUploadAppend(sessionID, s.cfg.MaxUploadBytes)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, remainingBudget)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid multipart upload: %v", err))
		return
	}

	var uploaded []mixer.NamedTrackFile
	var writtenPaths []string
	var totalWritten int64
	committed := false
	defer func() {
		if !committed {
			for _, p := range writtenPaths {
				_ = os.Remove(p)
			}
		}
	}()

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			errStatus := http.StatusBadRequest
			if isPayloadTooLarge(err) {
				errStatus = http.StatusRequestEntityTooLarge
			}
			writeError(w, errStatus, fmt.Sprintf("read upload stream: %v", err))
			return
		}

		formName := part.FormName()
		rawName := part.FileName()
		if rawName == "" || (formName != "tracks" && formName != "files") {
			_ = part.Close()
			continue
		}

		safeName := sanitizeBaseName(rawName, "upload.bin")
		if !strings.EqualFold(filepath.Ext(safeName), ".mp3") {
			_ = part.Close()
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported Track extension %q for %q (expected .mp3)", filepath.Ext(safeName), safeName))
			return
		}

		dstName, err := s.store.nextUploadFileName(sessionID)
		if err != nil {
			_ = part.Close()
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		dstPath := filepath.Join(sessionDir, dstName)
		writtenPaths = append(writtenPaths, dstPath)

		written, err := saveUploadedPartInDir(sessionDir, dstName, part, remainingBudget-totalWritten)
		_ = part.Close()
		if err != nil {
			errStatus := http.StatusBadRequest
			if isPayloadTooLarge(err) {
				errStatus = http.StatusRequestEntityTooLarge
			}
			writeError(w, errStatus, fmt.Sprintf("save uploaded Track %q: %v", safeName, err))
			return
		}
		totalWritten += written
		uploaded = append(uploaded, mixer.NamedTrackFile{
			Path:     dstPath,
			FileName: safeName,
		})
	}

	if len(uploaded) == 0 {
		writeError(w, http.StatusBadRequest, "no .mp3 Track files uploaded")
		return
	}

	tracks, err := probe.ProbeNamedTrackFilesWithArt(r.Context(), uploaded, render.CommandFunc(s.cfg.Executor))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	addedIDs, status, err := s.store.appendUploadTracks(sessionID, tracks, totalWritten, s.cfg.MaxUploadBytes, func(tr mixer.Track) sessionTrackMedia {
		return s.defaultSessionTrackMedia("upload", tr)
	})
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	committed = true

	writeJSON(w, http.StatusOK, s.buildProbeResponseForIDs(sessionID, "upload", addedIDs))
}

func (s *Server) handleProbeLocal(w http.ResponseWriter, r *http.Request) {
	if !s.localPathsAllowed(r) {
		writeError(w, http.StatusForbidden, "local filesystem paths are disabled on non-loopback or --host 0.0.0.0 sessions; upload MP3 files instead")
		return
	}

	var req localProbeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}
	req.AudioDir = strings.TrimSpace(req.AudioDir)
	if req.AudioDir == "" {
		writeError(w, http.StatusBadRequest, "audioDir is required")
		return
	}
	safeDir, err := s.resolveAllowedPath(req.AudioDir, true)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}

	tracks, err := probe.ProbeTracksWithArt(r.Context(), safeDir, req.Shuffle, nil, render.CommandFunc(s.cfg.Executor))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	sessID, err := s.saveSession("local", "", tracks, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, s.buildProbeResponse(sessID, "local"))
}

func (s *Server) handleSessionTrackMediaUpload(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	sessionID := r.PathValue("sessionId")
	trackID := r.PathValue("trackId")

	tr, tm, _, _, err := s.store.getSessionTrackMedia(sessionID, trackID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		s.handleSessionTrackMediaMultipart(w, r, sessionID, trackID, tm)
		return
	}
	if !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be multipart/form-data or application/json")
		return
	}

	var req trackMediaUpdateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}

	var parsedMode render.TrackLayerMode
	if strings.TrimSpace(req.LayerMode) != "" {
		m, err := render.ValidateTrackLayerMode(render.TrackLayerMode(req.LayerMode))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		parsedMode = m
	}

	if req.RevertToDefault {
		next := resetTrackMediaToDefault(tm, parsedMode)
		stale, err := s.store.setSessionTrackMedia(sessionID, trackID, next)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if stale != "" {
			_ = os.Remove(stale)
		}
		writeJSON(w, http.StatusOK, buildTrackMediaResponse(sessionID, trackID, next))
		return
	}

	localPath := strings.TrimSpace(req.LocalPath)
	if localPath != "" {
		if !s.localPathsAllowed(r) {
			writeError(w, http.StatusForbidden, "local media paths are disabled on non-loopback or --host 0.0.0.0 sessions")
			return
		}
		if _, ok := render.CanonicalBackgroundExt(filepath.Ext(localPath)); !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported Track media extension %q", filepath.Ext(localPath)))
			return
		}
		safePath, err := s.resolveAllowedPath(localPath, true)
		if err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if err := mixer.ValidateBackgroundFile(safePath); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		kind, _, err := render.ClassifyBackground(safePath)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		layerMode := parsedMode
		if layerMode == "" {
			layerMode = s.resolveAutoLayerModeAllowed(safePath, kind)
		}
		next := tm
		next.source = "local"
		next.filePath = safePath
		if kind == render.BackgroundKindImage {
			next.originalSourcePath = safePath
			next.originalSourceName = filepath.Base(safePath)
		} else {
			next.originalSourcePath = ""
			next.originalSourceName = ""
		}
		next.mediaKind = kind
		next.mediaName = filepath.Base(safePath)
		next.mediaFPS = 0
		next.mediaWidth = 0
		next.mediaHeight = 0
		next.isLoop = false
		next.effectStyle = ""
		next.loopProvider = ""
		next.loopModel = ""
		if kind == render.BackgroundKindVideo && s.cfg.Executor != nil {
			if meta, err := probe.ProbeBackgroundVisual(r.Context(), safePath, render.CommandFunc(s.cfg.Executor)); err == nil {
				next.mediaFPS = meta.FPS
				next.mediaWidth = meta.Width
				next.mediaHeight = meta.Height
			}
		}
		next.layerMode = layerMode
		next.layerPinned = parsedMode != ""
		next.explicitEmpty = layerMode == render.LayerBackdrop
		stale, err := s.store.setSessionTrackMedia(sessionID, trackID, next)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if stale != "" {
			_ = os.Remove(stale)
		}
		writeJSON(w, http.StatusOK, buildTrackMediaResponse(sessionID, trackID, next))
		return
	}

	if parsedMode == "" {
		writeError(w, http.StatusBadRequest, "file, localPath, layerMode, or revertToDefault is required")
		return
	}

	next := tm
	if parsedMode == render.LayerBackdrop {
		next.layerMode = render.LayerBackdrop
		next.layerPinned = true
		next.explicitEmpty = true
	} else {
		hasActiveFile := (tm.source == "upload" || tm.source == "local") && tm.filePath != ""
		hasDefault := tm.defaultMediaSource == "sidecar" || (tm.defaultMediaSource == "id3" && tr.HasEmbeddedArt)
		if !hasActiveFile && !hasDefault {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("track %q has no visual media for %q mode", tr.DisplayTitle, parsedMode))
			return
		}
		next.explicitEmpty = false
		next.layerMode = parsedMode
		next.layerPinned = true
		if !hasActiveFile {
			next = resetTrackMediaToDefault(next, parsedMode)
		}
	}
	stale, err := s.store.setSessionTrackMedia(sessionID, trackID, next)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if stale != "" {
		_ = os.Remove(stale)
	}
	writeJSON(w, http.StatusOK, buildTrackMediaResponse(sessionID, trackID, next))
}

func (s *Server) handleSessionTrackMediaMultipart(w http.ResponseWriter, r *http.Request, sessionID, trackID string, prev sessionTrackMedia) {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid multipart upload: %v", err))
		return
	}

	tempDir, err := s.store.ensureSessionTempDir(sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	var (
		uploadedPath string
		uploadedFile string
		uploadedName string
		uploadedKind render.BackgroundKind
		rawLayerMode string
	)
	removeInTemp := func(relName string) {
		if relName == "" {
			return
		}
		if root, rootErr := os.OpenRoot(tempDir); rootErr == nil {
			_ = root.Remove(relName)
			_ = root.Close()
		}
	}
	cleanupUpload := func() {
		removeInTemp(uploadedFile)
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cleanupUpload()
			status := http.StatusBadRequest
			if isPayloadTooLarge(err) {
				status = http.StatusRequestEntityTooLarge
			}
			writeError(w, status, fmt.Sprintf("read upload stream: %v", err))
			return
		}

		switch part.FormName() {
		case "layerMode":
			raw, readErr := io.ReadAll(io.LimitReader(part, 1024))
			_ = part.Close()
			if readErr != nil {
				cleanupUpload()
				writeError(w, http.StatusBadRequest, fmt.Sprintf("read layerMode: %v", readErr))
				return
			}
			rawLayerMode = strings.TrimSpace(string(raw))
		case "file":
			safeName := sanitizeBaseName(part.FileName(), "upload.bin")
			literalExt, ok := render.CanonicalBackgroundExt(filepath.Ext(safeName))
			if !ok {
				_ = part.Close()
				cleanupUpload()
				writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported Track media extension %q (supported: .jpg, .jpeg, .png, .webp, .mp4, .mov, .gif)", filepath.Ext(safeName)))
				return
			}
			kind, _, err := render.ClassifyBackground("media" + literalExt)
			if err != nil {
				_ = part.Close()
				cleanupUpload()
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			seq := s.store.mediaSeq.Add(1)
			dstName := fmt.Sprintf("media_%d%s", seq, literalExt)
			dstPath := filepath.Join(tempDir, dstName)
			if _, err := saveUploadedPartInDir(tempDir, dstName, part, s.cfg.MaxUploadBytes); err != nil {
				_ = part.Close()
				removeInTemp(dstName)
				cleanupUpload()
				status := http.StatusBadRequest
				if isPayloadTooLarge(err) {
					status = http.StatusRequestEntityTooLarge
				}
				writeError(w, status, fmt.Sprintf("save uploaded Track media %q: %v", safeName, err))
				return
			}
			_ = part.Close()
			cleanupUpload()
			uploadedPath = dstPath
			uploadedFile = dstName
			uploadedName = safeName
			uploadedKind = kind
		default:
			_ = part.Close()
		}
	}

	if uploadedPath == "" {
		writeError(w, http.StatusBadRequest, "file field is required in multipart upload")
		return
	}

	var layerMode render.TrackLayerMode
	if rawLayerMode != "" {
		m, err := render.ValidateTrackLayerMode(render.TrackLayerMode(rawLayerMode))
		if err != nil {
			cleanupUpload()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		layerMode = m
	} else {
		layerMode = resolveAutoLayerModeInDir(tempDir, uploadedPath, uploadedKind)
	}

	next := prev
	next.source = "upload"
	next.filePath = uploadedPath
	if uploadedKind == render.BackgroundKindImage {
		next.originalSourcePath = uploadedPath
		next.originalSourceName = uploadedName
	} else {
		next.originalSourcePath = ""
		next.originalSourceName = ""
	}
	next.mediaKind = uploadedKind
	next.mediaName = uploadedName
	next.mediaFPS = 0
	next.mediaWidth = 0
	next.mediaHeight = 0
	next.isLoop = false
	next.effectStyle = ""
	next.loopProvider = ""
	next.loopModel = ""
	if uploadedKind == render.BackgroundKindVideo && s.cfg.Executor != nil {
		if meta, probeErr := probe.ProbeBackgroundVisual(r.Context(), uploadedPath, render.CommandFunc(s.cfg.Executor)); probeErr == nil {
			next.mediaFPS = meta.FPS
			next.mediaWidth = meta.Width
			next.mediaHeight = meta.Height
		}
	}
	next.layerMode = layerMode
	next.layerPinned = rawLayerMode != ""
	next.explicitEmpty = layerMode == render.LayerBackdrop

	stale, err := s.store.setSessionTrackMedia(sessionID, trackID, next)
	if err != nil {
		cleanupUpload()
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if stale != "" {
		_ = os.Remove(stale)
	}

	writeJSON(w, http.StatusOK, buildTrackMediaResponse(sessionID, trackID, next))
}

func (s *Server) handleSessionTrackMediaGet(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	sessionID := r.PathValue("sessionId")
	trackID := r.PathValue("trackId")

	tr, tm, _, tempDir, err := s.store.getSessionTrackMedia(sessionID, trackID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	wantDefault := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("source")), "default")
	if !wantDefault && tm.explicitEmpty {
		writeError(w, http.StatusNotFound, "track visual media is set to L0 Only")
		return
	}

	effectiveSource := tm.source
	if wantDefault {
		effectiveSource = tm.defaultMediaSource
	} else if effectiveSource == "" || effectiveSource == "inherit" {
		effectiveSource = tm.defaultMediaSource
	}

	var (
		f         *os.File
		serveName string
	)
	switch effectiveSource {
	case "upload":
		if tm.filePath == "" || tempDir == "" {
			writeError(w, http.StatusNotFound, "uploaded Track media unavailable")
			return
		}
		f, err = openFileInDir(tempDir, tm.filePath)
		if err != nil {
			writeError(w, http.StatusNotFound, "uploaded Track media unavailable")
			return
		}
		serveName = sanitizeBaseName(tm.mediaName, filepath.Base(tm.filePath))
	case "local":
		if !s.localPathsAllowed(r) {
			writeError(w, http.StatusForbidden, "local Track media is disabled on non-loopback or --host 0.0.0.0 sessions")
			return
		}
		if tm.filePath == "" {
			writeError(w, http.StatusNotFound, "local Track media unavailable")
			return
		}
		var status int
		f, _, status, err = s.openAllowedFile(tm.filePath)
		if err != nil {
			writeError(w, status, "local Track media unavailable")
			return
		}
		serveName = sanitizeBaseName(tm.mediaName, filepath.Base(tm.filePath))
	case "sidecar":
		if !s.localPathsAllowed(r) {
			writeError(w, http.StatusForbidden, "local sidecar media is disabled on non-loopback or --host 0.0.0.0 sessions")
			return
		}
		if tm.sidecarPath == "" {
			writeError(w, http.StatusNotFound, "sidecar media unavailable")
			return
		}
		var status int
		f, _, status, err = s.openAllowedFile(tm.sidecarPath)
		if err != nil {
			writeError(w, status, "sidecar media unavailable")
			return
		}
		serveName = sanitizeBaseName(tm.sidecarName, filepath.Base(tm.sidecarPath))
	case "id3":
		if !tr.HasEmbeddedArt {
			writeError(w, http.StatusNotFound, "track has no embedded ID3 art")
			return
		}
		artDir, artPath, extractErr := s.ensureSessionTrackExtractedArt(r.Context(), sessionID, trackID, tr, tm)
		if extractErr != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("extract embedded ID3 art: %v", extractErr))
			return
		}
		f, err = openFileInDir(artDir, artPath)
		if err != nil {
			writeError(w, http.StatusNotFound, "extracted ID3 art unavailable")
			return
		}
		serveName = filepath.Base(artPath)
	default:
		writeError(w, http.StatusNotFound, "track has no visual media")
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "track media unavailable")
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, serveName, info.ModTime(), f)
}

func (s *Server) handleSessionTrackMediaDelete(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	sessionID := r.PathValue("sessionId")
	trackID := r.PathValue("trackId")

	_, tm, _, _, err := s.store.getSessionTrackMedia(sessionID, trackID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	var next sessionTrackMedia
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("mode")), "backdrop") {
		next = tm
		next.source = "inherit"
		next.filePath = ""
		next.mediaKind = ""
		next.mediaName = ""
		next.layerMode = render.LayerBackdrop
		next.layerPinned = true
		next.explicitEmpty = true
	} else {
		next = resetTrackMediaToDefault(tm, "")
	}

	stale, err := s.store.setSessionTrackMedia(sessionID, trackID, next)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if stale != "" {
		_ = os.Remove(stale)
	}

	writeJSON(w, http.StatusOK, buildTrackMediaResponse(sessionID, trackID, next))
}

func resetTrackMediaToDefault(tm sessionTrackMedia, overrideLayerMode render.TrackLayerMode) sessionTrackMedia {
	next := tm
	next.filePath = ""
	next.originalSourcePath = ""
	next.originalSourceName = ""
	next.isLoop = false
	next.effectStyle = ""
	next.loopProvider = ""
	next.loopModel = ""
	next.explicitEmpty = false
	next.source = tm.defaultMediaSource
	if next.source == "" {
		next.source = "inherit"
	}
	switch next.source {
	case "sidecar":
		next.mediaName = tm.sidecarName
		next.mediaKind = tm.sidecarKind
	case "id3":
		next.mediaName = "Embedded Cover (ID3)"
		next.mediaKind = render.BackgroundKindImage
	default:
		next.mediaName = ""
		next.mediaKind = ""
	}
	if overrideLayerMode != "" {
		next.layerMode = overrideLayerMode
		next.layerPinned = true
	} else {
		next.layerMode = tm.defaultLayerMode
		next.layerPinned = false
	}
	return next
}

func buildTrackMediaResponse(sessionID, trackID string, tm sessionTrackMedia) trackMediaResponse {
	previewURL := ""
	if !tm.explicitEmpty && (tm.source == "upload" || tm.source == "local" || tm.source == "sidecar" || tm.source == "id3") {
		previewURL = fmt.Sprintf("/api/sessions/%s/tracks/%s/media", sessionID, trackID)
	}
	return trackMediaResponse{
		TrackID:       trackID,
		Source:        tm.source,
		MediaName:     tm.mediaName,
		MediaKind:     string(tm.mediaKind),
		LayerMode:     string(tm.layerMode),
		ExplicitEmpty: tm.explicitEmpty,
		IsLoop:        tm.isLoop,
		EffectStyle:   tm.effectStyle,
		PreviewURL:    previewURL,
	}
}

func (s *Server) ensureSessionTrackExtractedArt(ctx context.Context, sessionID, trackID string, tr mixer.Track, tm sessionTrackMedia) (string, string, error) {
	tempDir, err := s.store.ensureSessionTempDir(sessionID)
	if err != nil {
		return "", "", err
	}
	if tm.extractedArtPath != "" {
		if f, openErr := openFileInDir(tempDir, tm.extractedArtPath); openErr == nil {
			_ = f.Close()
			return tempDir, tm.extractedArtPath, nil
		}
	}

	ext := ".jpg"
	if strings.EqualFold(tr.EmbeddedArtCodec, "png") {
		ext = ".png"
	}
	seq := s.store.mediaSeq.Add(1)
	artPath := filepath.Join(tempDir, fmt.Sprintf("id3_art_%d%s", seq, ext))
	tmpFile, err := os.CreateTemp(tempDir, fmt.Sprintf("id3_tmp_%d_*%s", seq, ext))
	if err != nil {
		return "", "", fmt.Errorf("create temp file for ID3 artwork: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	keepTmp := false
	defer func() {
		if !keepTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := probe.ExtractEmbeddedArt(ctx, tr.Path, tmpPath, render.CommandFunc(s.cfg.Executor)); err != nil {
		return "", "", err
	}
	if err := os.Rename(tmpPath, artPath); err != nil {
		return "", "", fmt.Errorf("finalize ID3 artwork %q: %w", artPath, err)
	}
	keepTmp = true
	s.store.setSessionExtractedArtPath(sessionID, trackID, artPath)
	return tempDir, artPath, nil
}

func resolveAutoLayerModeInDir(dir, path string, kind render.BackgroundKind) render.TrackLayerMode {
	if kind != render.BackgroundKindImage || dir == "" || path == "" {
		return render.LayerFullscreen
	}
	f, err := openFileInDir(dir, path)
	if err != nil {
		return render.LayerFullscreen
	}
	defer func() { _ = f.Close() }()
	return mixer.ResolveAutoTrackLayerModeFromReader(f, kind)
}

func (s *Server) resolveAutoLayerModeAllowed(path string, kind render.BackgroundKind) render.TrackLayerMode {
	if kind != render.BackgroundKindImage || path == "" {
		return render.LayerFullscreen
	}
	f, _, _, err := s.openAllowedFile(path)
	if err != nil {
		return render.LayerFullscreen
	}
	defer func() { _ = f.Close() }()
	return mixer.ResolveAutoTrackLayerModeFromReader(f, kind)
}

func (s *Server) handleEstimate(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}

	var req estimateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}
	if math.IsNaN(req.Crossfade) || math.IsInf(req.Crossfade, 0) || req.Crossfade < 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("--crossfade must be >= 0 (got %v)", req.Crossfade))
		return
	}

	bgMode, err := mixer.ResolveEffectiveBGMode(req.BGMode, req.Layer0Mode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	localAllowed := s.localPathsAllowed(r)
	if req.PreviewOnly {
		s.handleEstimatePreviewOnly(w, req, bgMode, localAllowed)
		return
	}

	tracks, sessMedia, tempDir, err := s.resolveEstimateTracks(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	isSegmented := resolveIsSegmented(req.Segmented, req.TrackOverrides, sessMedia)

	rawBGPath := strings.TrimSpace(req.BGPath)
	rawBGName := strings.TrimSpace(req.BGName)
	rawViz := strings.TrimSpace(req.Visualizer)
	isVisualizerMode := bgMode == "visualizer" || (bgMode == "" && !req.UseBackdropLoop && rawBGPath == "" && rawBGName == "" && rawViz != "")

	var (
		effectiveBG        string
		backdropLoopPath   string
		backdropLoopActive bool
		backdropMeta       backdropLoopMeta
		useClientBGMeta    bool
	)
	skipFileCheck := bgMode == "black" || isVisualizerMode
	switch {
	case bgMode == "black":
		if rawBGPath != "" || rawBGName != "" {
			writeError(w, http.StatusBadRequest, "--bg cannot be used with black backdrop mode")
			return
		}
	case isVisualizerMode:
		if rawBGPath != "" || rawBGName != "" {
			writeError(w, http.StatusBadRequest, "--bg and --visualizer cannot be used together")
			return
		}
	case req.UseBackdropLoop:
		if rawViz != "" {
			writeError(w, http.StatusBadRequest, "--bg and --visualizer cannot be used together")
			return
		}
		if strings.TrimSpace(req.SessionID) != "" {
			var lpErr error
			backdropMeta, lpErr = s.store.getSessionBackdropLoopMeta(req.SessionID)
			if lpErr != nil {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("backdrop loop unavailable: %v", lpErr))
				return
			}
			f, openErr := openFileInDir(backdropMeta.tempDir, backdropMeta.path)
			if openErr != nil {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("backdrop loop unavailable: %v", openErr))
				return
			}
			_ = f.Close()
			backdropLoopPath = backdropMeta.path
			backdropLoopActive = true
			effectiveBG = backdropMeta.path
			skipFileCheck = false
		} else if bgMode == "upload" {
			backdropLoopActive = true
			skipFileCheck = true
			useClientBGMeta = true
			if rawBGName != "" {
				effectiveBG = filepath.Base(rawBGName)
			} else {
				effectiveBG = "backdrop_loop.mp4"
			}
		} else {
			writeError(w, http.StatusBadRequest, "sessionId is required when useBackdropLoop is enabled")
			return
		}
	case bgMode == "upload":
		if rawBGName == "" {
			writeError(w, http.StatusBadRequest, "bgName is required in upload mode")
			return
		}
		effectiveBG = filepath.Base(rawBGName)
		skipFileCheck = true
		useClientBGMeta = true
	default:
		if !localAllowed {
			writeError(w, http.StatusForbidden, "local Background Visual paths are disabled on non-loopback or --host 0.0.0.0 sessions")
			return
		}
		if rawBGPath == "" {
			writeError(w, http.StatusBadRequest, "bgPath is required in local mode")
			return
		}
		if _, ok := render.CanonicalBackgroundExt(filepath.Ext(rawBGPath)); !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported Background Visual extension %q", filepath.Ext(rawBGPath)))
			return
		}
		safeBG, err := s.resolveAllowedPath(rawBGPath, true)
		if err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		effectiveBG = safeBG
	}

	var trackOverrides []mixer.TrackMediaOverride
	if isSegmented && len(tracks) > 0 {
		var ovStatus int
		trackOverrides, ovStatus, err = s.buildUITrackOverrides(
			r.Context(),
			req.SessionID,
			req.TrackIDs,
			tracks,
			sessMedia,
			tempDir,
			req.TrackOverrides,
			localAllowed,
			false,
		)
		if err != nil {
			writeError(w, ovStatus, err.Error())
			return
		}
	}

	audioDir := ""
	outDir := ""
	if localAllowed {
		audioDir = strings.TrimSpace(req.AudioDir)
		outDir = strings.TrimSpace(req.OutDir)
	}
	fadeMin := req.FadeToBlackMinutes
	if bgMode == "black" || strings.EqualFold(rawViz, "black") {
		fadeMin = 0
	}

	plan, err := mixer.BuildPlan(mixer.PlanInput{
		Config: mixer.Config{
			AudioDir:             audioDir,
			BG:                   effectiveBG,
			OutDir:               outDir,
			Out:                  req.Out,
			Timestamps:           req.Timestamps,
			Crossfade:            req.Crossfade,
			Normalize:            req.Normalize,
			OverlayTitles:        req.OverlayTitles,
			TitleDuration:        req.TitleDuration,
			FontName:             req.FontName,
			Shuffle:              req.Shuffle,
			Visualizer:           rawViz,
			VisualizerTheme:      req.VisualizerTheme,
			VisualizerPrimary:    req.VisualizerPrimary,
			VisualizerSecondary:  req.VisualizerSecondary,
			VisualizerBG:         req.VisualizerBG,
			VisualizerResolution: req.VisualizerResolution,
			VisualizerPosition:   req.VisualizerPosition,
			VisualizerSize:       req.VisualizerSize,
			DimTitles:            req.DimTitles,
			TrackMediaLayout:     req.TrackMediaLayout,
			ArtCardPosition:      strings.TrimSpace(req.ArtCardPosition),
			ArtCardSize:          strings.TrimSpace(req.ArtCardSize),
			TrackTransition:      req.TrackTransition,
			TrackOverrides:       trackOverrides,
			Segmented:            isSegmented,
			AnimateLoops:         req.AnimateLoops,
			BeatReactive:         req.BeatReactive,
			MotionSubtlety:       req.MotionSubtlety,
			LoopProvider:         req.LoopProvider,
			LoopModel:            req.LoopModel,
			LoopDuration:         req.LoopDuration,
			LoopPrompt:           req.LoopPrompt,
			LoopMaxCostUSD:       req.LoopMaxCost,
		},
		BGMode:                bgMode,
		Layer0Mode:            req.Layer0Mode,
		VisualizerGlow:        req.VisualizerGlow,
		DefaultVisualizerGlow: true,
		VisualizerBrightness:  req.VisualizerBrightness,
		FadeToBlackMinutes:    &fadeMin,
		Segmented:             &isSegmented,
		SkipBinaryCheck:       true,
		SkipFileCheck:         skipFileCheck,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var bgMetaPtr *probe.BackgroundMeta
	if useClientBGMeta {
		metaPath := plan.Path
		if backdropLoopActive {
			if req.OverlayTitles {
				metaPath = render.PathB
			} else {
				metaPath = render.PathA
			}
		}
		meta := sanitizeBGMeta(req.BGMeta, metaPath)
		bgMetaPtr = &meta
	}

	est, estErr := plan.Estimate(r.Context(), tracks, mixer.EstimateOptions{
		BGMeta:               bgMetaPtr,
		BackdropLoopPath:     backdropLoopPath,
		BackdropLoopActive:   backdropLoopActive,
		EncoderCache:         s.encoderCache,
		ArtProbed:            true,
		SkipFileCheck:        skipFileCheck,
		SkipFilterValidation: true,
		DisableAutoDiscovery: true,
		Executor:             s.cfg.Executor,
	})
	if estErr != nil {
		writeError(w, http.StatusBadRequest, estErr.Error())
		return
	}

	cliCmd, cliArgs, manifest, stage := s.buildEstimatePreviewArtifacts(
		req,
		bgMode,
		localAllowed,
		isSegmented,
		tracks,
		sessMedia,
		backdropMeta,
		plan.Config,
		est.Path,
	)
	writeJSON(w, http.StatusOK, estimateResponse{
		MixEstimate: est,
		CLICommand:  cliCmd,
		CLIArgs:     cliArgs,
		Manifest:    manifest,
		Stage:       stage,
	})
}

func (s *Server) handleEstimatePreviewOnly(w http.ResponseWriter, req estimateRequest, bgMode string, localAllowed bool) {
	var (
		tracks       []mixer.Track
		sessMedia    []sessionTrackMedia
		backdropMeta backdropLoopMeta
	)
	if strings.TrimSpace(req.SessionID) != "" && len(req.TrackIDs) > 0 {
		var err error
		tracks, sessMedia, _, _, err = s.store.resolveTracksWithMedia(req.SessionID, req.TrackIDs)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.UseBackdropLoop {
			if meta, mErr := s.store.getSessionBackdropLoopMeta(req.SessionID); mErr == nil {
				backdropMeta = meta
			}
		}
	} else if len(req.TrackDurations) > 0 {
		tracks = make([]mixer.Track, len(req.TrackDurations))
		for i, dur := range req.TrackDurations {
			if !math.IsNaN(dur) && !math.IsInf(dur, 0) && dur > 0 {
				tracks[i] = mixer.Track{
					Duration:     dur,
					DisplayTitle: fmt.Sprintf("Track %d", i+1),
				}
			}
		}
	}

	rawViz := strings.TrimSpace(req.Visualizer)
	if bgMode == "black" {
		rawViz = "black"
	}
	glow := true
	if req.VisualizerGlow != nil {
		glow = *req.VisualizerGlow
	}
	brightness := render.DefaultVisualizerBrightness
	if req.VisualizerBrightness != nil && *req.VisualizerBrightness > 0 {
		brightness = *req.VisualizerBrightness
	}
	var fadeDur time.Duration
	if bgMode != "black" && !strings.EqualFold(rawViz, "black") && req.FadeToBlackMinutes > 0 &&
		!math.IsNaN(req.FadeToBlackMinutes) && !math.IsInf(req.FadeToBlackMinutes, 0) {
		if d, err := mixer.ParseFadeToBlackMinutes(req.FadeToBlackMinutes); err == nil {
			fadeDur = d
		}
	}
	audioDir := ""
	outDir := ""
	if localAllowed {
		audioDir = strings.TrimSpace(req.AudioDir)
		outDir = strings.TrimSpace(req.OutDir)
	}
	perTrack := resolveIsSegmented(req.Segmented, req.TrackOverrides, sessMedia)

	cfg := mixer.Config{
		AudioDir:             audioDir,
		OutDir:               outDir,
		Out:                  req.Out,
		Timestamps:           req.Timestamps,
		Crossfade:            req.Crossfade,
		Normalize:            req.Normalize,
		OverlayTitles:        req.OverlayTitles,
		TitleDuration:        req.TitleDuration,
		FontName:             req.FontName,
		Shuffle:              req.Shuffle,
		Visualizer:           rawViz,
		VisualizerTheme:      req.VisualizerTheme,
		VisualizerPrimary:    req.VisualizerPrimary,
		VisualizerSecondary:  req.VisualizerSecondary,
		VisualizerBG:         req.VisualizerBG,
		VisualizerResolution: req.VisualizerResolution,
		VisualizerPosition:   req.VisualizerPosition,
		VisualizerSize:       req.VisualizerSize,
		VisualizerGlow:       glow,
		VisualizerBrightness: brightness,
		FadeToBlack:          fadeDur,
		DimTitles:            req.DimTitles,
		TrackMediaLayout:     req.TrackMediaLayout,
		ArtCardPosition:      strings.TrimSpace(req.ArtCardPosition),
		ArtCardSize:          strings.TrimSpace(req.ArtCardSize),
		TrackTransition:      req.TrackTransition,
		Segmented:            perTrack,
		AnimateLoops:         req.AnimateLoops,
		BeatReactive:         req.BeatReactive,
		MotionSubtlety:       req.MotionSubtlety,
		LoopProvider:         req.LoopProvider,
		LoopModel:            req.LoopModel,
		LoopDuration:         req.LoopDuration,
		LoopPrompt:           req.LoopPrompt,
		LoopMaxCostUSD:       req.LoopMaxCost,
	}

	cliCmd, cliArgs, manifest, stage := s.buildEstimatePreviewArtifacts(
		req,
		bgMode,
		localAllowed,
		perTrack,
		tracks,
		sessMedia,
		backdropMeta,
		cfg,
		"",
	)
	writeJSON(w, http.StatusOK, estimateResponse{
		CLICommand: cliCmd,
		CLIArgs:    cliArgs,
		Manifest:   manifest,
		Stage:      stage,
	})
}

func computeHasCustomTrackOverrides(sessMedia []sessionTrackMedia, overrides []trackOverrideDTO) bool {
	for _, tm := range sessMedia {
		if tm.source == "upload" || tm.source == "local" || tm.isLoop || tm.explicitEmpty || tm.layerPinned {
			return true
		}
	}
	for _, ov := range overrides {
		src := strings.ToLower(strings.TrimSpace(ov.Source))
		if src == "visualizer" || src == "backdrop" || src == "upload" || src == "local" ||
			strings.TrimSpace(ov.LayerMode) != "" ||
			strings.TrimSpace(ov.ArtCardPosition) != "" ||
			strings.TrimSpace(ov.ArtCardSize) != "" ||
			ov.Visualizer != nil ||
			ov.OverlayTitles != nil ||
			ov.DimTitles != nil ||
			strings.TrimSpace(ov.FontName) != "" ||
			ov.TitleDuration != nil ||
			strings.TrimSpace(ov.Transition) != "" ||
			(ov.BeatReactive != nil && *ov.BeatReactive) ||
			ov.TrackBPM > 0 ||
			ov.MotionSubtlety > 0 ||
			ov.IsLoop ||
			strings.TrimSpace(ov.LoopProvider) != "" {
			return true
		}
	}
	return false
}

func sanitizeBGDisplayPath(bgMode, rawBGPath, rawBGName string, localAllowed, useBackdropLoop bool, backdropOrigName string) string {
	switch bgMode {
	case "black", "visualizer":
		return ""
	case "upload":
		if rawBGName != "" {
			return sanitizeBaseName(rawBGName, "<background-visual>")
		}
		if useBackdropLoop && backdropOrigName != "" {
			return sanitizeBaseName(backdropOrigName, "<background-visual>")
		}
		return "<background-visual>"
	default:
		if localAllowed && rawBGPath != "" {
			return rawBGPath
		}
		return "<background-visual>"
	}
}

func (s *Server) buildEstimatePreviewArtifacts(
	req estimateRequest,
	bgMode string,
	localAllowed bool,
	perTrackEnabled bool,
	tracks []mixer.Track,
	sessMedia []sessionTrackMedia,
	backdropMeta backdropLoopMeta,
	baseCfg mixer.Config,
	estPath render.Path,
) (cliCmd string, cliArgs []string, manifest *mixer.TrackMediaManifest, stage mixer.StagePreview) {
	effBGMode := bgMode
	if effBGMode == "" {
		if strings.TrimSpace(req.BGName) != "" {
			effBGMode = "upload"
		} else if strings.TrimSpace(req.BGPath) != "" {
			effBGMode = "local"
		} else if strings.TrimSpace(req.Visualizer) != "" {
			effBGMode = "visualizer"
		} else {
			effBGMode = "upload"
		}
	}

	bgDisplay := sanitizeBGDisplayPath(
		effBGMode,
		strings.TrimSpace(req.BGPath),
		strings.TrimSpace(req.BGName),
		localAllowed,
		req.UseBackdropLoop,
		backdropMeta.origName,
	)

	// Index track overrides without rejecting partial preview drafts.
	ovByID := make(map[string]trackOverrideDTO, len(req.TrackOverrides))
	for _, ov := range req.TrackOverrides {
		if tid := strings.TrimSpace(ov.TrackID); tid != "" {
			ovByID[tid] = ov
		}
	}

	hasCustom := computeHasCustomTrackOverrides(sessMedia, req.TrackOverrides)
	animateLoops := req.AnimateLoops || (req.UseBackdropLoop && backdropMeta.path != "")
	beatReactive := req.BeatReactive
	motionSubtlety := req.MotionSubtlety
	loopProvider := strings.ToLower(strings.TrimSpace(req.LoopProvider))
	loopModel := strings.TrimSpace(req.LoopModel)

	if req.UseBackdropLoop && backdropMeta.provider != "" && (loopProvider == "" || loopProvider == "local") {
		loopProvider = strings.ToLower(strings.TrimSpace(backdropMeta.provider))
		if loopModel == "" {
			loopModel = strings.TrimSpace(backdropMeta.model)
		}
	}

	// Build portable TrackMediaOverride slice containing only safe display names (no server temp paths).
	portableOverrides := make([]mixer.TrackMediaOverride, 0, len(tracks))
	for i, tr := range tracks {
		var tid string
		if i < len(req.TrackIDs) {
			tid = req.TrackIDs[i]
		}
		var tm sessionTrackMedia
		if i < len(sessMedia) {
			tm = sessMedia[i]
		}
		ov, hasOv := ovByID[tid]
		effSource := tm.source
		if effSource == "" {
			effSource = "inherit"
		}
		if hasOv && strings.TrimSpace(ov.Source) != "" {
			effSource = strings.ToLower(strings.TrimSpace(ov.Source))
		}
		var effLayer render.TrackLayerMode
		if tm.layerPinned {
			effLayer = tm.layerMode
		}
		if hasOv && strings.TrimSpace(ov.LayerMode) != "" {
			effLayer = render.TrackLayerMode(strings.ToLower(strings.TrimSpace(ov.LayerMode)))
		}
		isTrackLoop := tm.isLoop || (hasOv && ov.IsLoop)
		if isTrackLoop {
			animateLoops = true
		}
		if tm.beatReactive || (hasOv && ov.BeatReactive != nil && *ov.BeatReactive) {
			beatReactive = true
		}
		if motionSubtlety <= 0 {
			if hasOv && ov.MotionSubtlety > 0 {
				motionSubtlety = ov.MotionSubtlety
			} else if tm.motionSubtlety > 0 {
				motionSubtlety = tm.motionSubtlety
			}
		}
		if loopProvider == "" || loopProvider == "local" {
			candProv := ""
			candModel := ""
			if hasOv && strings.TrimSpace(ov.LoopProvider) != "" {
				candProv = ov.LoopProvider
				candModel = ov.LoopModel
			} else if tm.loopProvider != "" {
				candProv = tm.loopProvider
				candModel = tm.loopModel
			}
			if candProv != "" && !strings.EqualFold(strings.TrimSpace(candProv), "local") {
				loopProvider = strings.ToLower(strings.TrimSpace(candProv))
				if loopModel == "" {
					loopModel = strings.TrimSpace(candModel)
				}
			}
		}

		isExplicitEmpty := effSource != "visualizer" && (effLayer == render.LayerBackdrop ||
			effSource == "backdrop" ||
			(tm.explicitEmpty && (!hasOv || (strings.TrimSpace(ov.Source) == "" && strings.TrimSpace(ov.LayerMode) == ""))))

		pOv := mixer.TrackMediaOverride{
			TrackIndex:      i,
			TrackFile:       tr.FileName,
			LayerMode:       effLayer,
			ArtCardPosition: strings.TrimSpace(ov.ArtCardPosition),
			ArtCardSize:     strings.TrimSpace(ov.ArtCardSize),
			ExplicitEmpty:   isExplicitEmpty,
			OverlayTitles:   ov.OverlayTitles,
			DimTitles:       ov.DimTitles,
			FontName:        strings.TrimSpace(ov.FontName),
			TitleDuration:   ov.TitleDuration,
			Transition:      render.TrackTransition(strings.TrimSpace(ov.Transition)),
			BeatReactive:    ov.BeatReactive,
			TrackBPM:        ov.TrackBPM,
			MotionSubtlety:  ov.MotionSubtlety,
		}
		if pOv.TrackFile == "" && tr.Path != "" {
			pOv.TrackFile = filepath.Base(tr.Path)
		}
		if pOv.BeatReactive == nil && tm.beatReactive {
			b := true
			pOv.BeatReactive = &b
		}
		if pOv.TrackBPM == 0 && tm.trackBPM > 0 {
			pOv.TrackBPM = tm.trackBPM
		}
		if pOv.MotionSubtlety == 0 && tm.motionSubtlety > 0 {
			pOv.MotionSubtlety = tm.motionSubtlety
		}
		if effSource == "visualizer" && hasOv && ov.Visualizer != nil {
			if vizCfg, err := ov.Visualizer.ToVisualizerConfig(baseCfg.VisualizerResolution); err == nil {
				pOv.Visualizer = vizCfg
			} else {
				rawViz := render.VisualizerConfig{
					Preset:         strings.TrimSpace(ov.Visualizer.Preset),
					Theme:          strings.TrimSpace(ov.Visualizer.Theme),
					PrimaryColor:   strings.TrimSpace(ov.Visualizer.PrimaryColor),
					SecondaryColor: strings.TrimSpace(ov.Visualizer.SecondaryColor),
					BGColor:        strings.TrimSpace(ov.Visualizer.BGColor),
					Resolution:     baseCfg.VisualizerResolution,
					Position:       strings.TrimSpace(ov.Visualizer.Position),
					Size:           strings.TrimSpace(ov.Visualizer.Size),
					Glow:           ov.Visualizer.Glow == nil || *ov.Visualizer.Glow,
					Brightness:     render.DefaultVisualizerBrightness,
				}
				if ov.Visualizer.Brightness != nil && *ov.Visualizer.Brightness > 0 {
					rawViz.Brightness = *ov.Visualizer.Brightness
				}
				pOv.Visualizer = &rawViz
			}
			pOv.LayerMode = render.LayerBackdrop
			pOv.ExplicitEmpty = false
		} else if isExplicitEmpty {
			pOv.LayerMode = render.LayerBackdrop
		} else {
			if pOv.LayerMode == "" {
				if baseCfg.TrackMediaLayout == string(mixer.TrackMediaLayoutFullscreen) || baseCfg.TrackMediaLayout == string(mixer.TrackMediaLayoutCard) {
					pOv.LayerMode = render.TrackLayerMode(baseCfg.TrackMediaLayout)
				} else if tm.layerMode != "" {
					pOv.LayerMode = tm.layerMode
				} else if tm.defaultLayerMode != "" {
					pOv.LayerMode = tm.defaultLayerMode
				}
			}
			if pOv.LayerMode != render.LayerBackdrop {
				if animateLoops && tm.originalSourceName != "" && (effSource == "upload" || effSource == "local") {
					pOv.MediaPath = tm.originalSourceName
				} else if (effSource == "upload" || effSource == "local") && tm.mediaName != "" {
					pOv.MediaPath = tm.mediaName
				} else if effSource == "sidecar" && tm.sidecarName != "" {
					pOv.MediaPath = tm.sidecarName
				} else if (effSource == "inherit" || effSource == "") && tm.defaultMediaSource == "sidecar" && tm.sidecarName != "" {
					pOv.MediaPath = tm.sidecarName
				} else if (effSource == "upload" || effSource == "local" || effSource == "sidecar") && hasOv && strings.TrimSpace(ov.MediaName) != "" {
					pOv.MediaPath = sanitizeBaseName(ov.MediaName, "")
				}
			}
		}
		portableOverrides = append(portableOverrides, pOv)
	}

	previewCfg := baseCfg
	previewCfg.BG = bgDisplay
	if localAllowed {
		previewCfg.AudioDir = strings.TrimSpace(req.AudioDir)
	} else {
		previewCfg.AudioDir = ""
		previewCfg.OutDir = ""
	}
	previewCfg.TrackOverrides = portableOverrides
	previewCfg.AnimateLoops = animateLoops
	previewCfg.BeatReactive = beatReactive
	previewCfg.MotionSubtlety = motionSubtlety
	previewCfg.LoopProvider = loopProvider
	previewCfg.LoopModel = loopModel
	if strings.TrimSpace(previewCfg.TrackMediaLayout) == "" {
		previewCfg.TrackMediaLayout = string(mixer.TrackMediaLayoutAuto)
	}
	if strings.TrimSpace(previewCfg.TrackTransition) == "" {
		previewCfg.TrackTransition = string(render.TransitionCut)
	}

	switch effBGMode {
	case "black":
		previewCfg.BG = ""
		previewCfg.Visualizer = "black"
	case "visualizer":
		previewCfg.BG = ""
		if strings.TrimSpace(previewCfg.Visualizer) == "" {
			previewCfg.Visualizer = render.DefaultVisualizerPreset
		}
	default:
		previewCfg.Visualizer = ""
	}

	// Synthesize canonical equivalent CLI invocation.
	cliArgs = mixer.BuildCLIArgs(previewCfg, mixer.CLISynthesisOptions{
		BGMode:                  effBGMode,
		BGDisplayPath:           bgDisplay,
		PerTrackEnabled:         perTrackEnabled,
		HasCustomTrackOverrides: &hasCustom,
		Sound:                   req.Sound,
		OmitOutDir:              !localAllowed,
	})
	cliCmd = mixer.FormatCLICommand(cliArgs)

	// Build portable TrackMediaManifest with auto: true (matching Studio export behavior).
	manifestCfg := previewCfg
	manifestCfg.TrackMedia = string(mixer.TrackMediaAuto)
	builtManifest := mixer.BuildTrackMediaManifest(manifestCfg, tracks)
	manifest = &builtManifest

	stage = mixer.BuildStagePreview(previewCfg, effBGMode, len(tracks))
	if estPath != "" {
		stage.RenderingPath = estPath
	}
	return cliCmd, cliArgs, manifest, stage
}

func (s *Server) resolveEstimateTracks(req estimateRequest) ([]mixer.Track, []sessionTrackMedia, string, error) {
	if strings.TrimSpace(req.SessionID) != "" {
		tracks, media, _, tempDir, err := s.store.resolveTracksWithMedia(req.SessionID, req.TrackIDs)
		return tracks, media, tempDir, err
	}
	if len(req.TrackDurations) == 0 {
		return nil, nil, "", errors.New("sessionId and trackIds (or trackDurations) are required")
	}
	tracks := make([]mixer.Track, len(req.TrackDurations))
	for i, dur := range req.TrackDurations {
		if math.IsNaN(dur) || math.IsInf(dur, 0) || dur <= 0 {
			return nil, nil, "", fmt.Errorf("trackDurations[%d] must be positive and finite", i)
		}
		tracks[i] = mixer.Track{
			Duration:     dur,
			DisplayTitle: fmt.Sprintf("Track %d", i+1),
		}
	}
	return tracks, nil, "", nil
}

func sanitizeBGMeta(dto *bgMetaDTO, pathKind render.Path) probe.BackgroundMeta {
	if dto == nil {
		return probe.BackgroundMeta{}
	}
	var out probe.BackgroundMeta
	if dto.Width > 0 {
		out.Width = dto.Width
	}
	if dto.Height > 0 {
		out.Height = dto.Height
	}
	out.CodecName = strings.TrimSpace(dto.CodecName)
	out.PixFmt = strings.TrimSpace(dto.PixFmt)
	if pathKind == render.PathA || pathKind == render.PathB {
		if !math.IsNaN(dto.DurationSec) && !math.IsInf(dto.DurationSec, 0) && dto.DurationSec > 0 {
			out.DurationSec = dto.DurationSec
		}
		if !math.IsNaN(dto.FPS) && !math.IsInf(dto.FPS, 0) && dto.FPS > 0 && dto.FPS <= 240 {
			out.FPS = dto.FPS
		}
	}
	return out
}

func (s *Server) defaultSessionTrackMedia(source string, tr mixer.Track) sessionTrackMedia {
	tm := sessionTrackMedia{
		source:             "inherit",
		defaultMediaSource: "inherit",
		defaultLayerMode:   render.LayerBackdrop,
	}
	if source == "local" {
		if sidecarPath, sidecarKind, ok := probe.DiscoverSidecarMedia(tr.Path); ok {
			if safeSidecar, err := s.resolveAllowedPath(sidecarPath, true); err == nil {
				kind := render.BackgroundKind(sidecarKind)
				tm.sidecarPath = safeSidecar
				tm.sidecarName = filepath.Base(safeSidecar)
				tm.sidecarKind = kind
				tm.defaultMediaSource = "sidecar"
				tm.defaultLayerMode = s.resolveAutoLayerModeAllowed(safeSidecar, kind)
			}
		}
	}
	if tm.sidecarPath == "" && tr.HasEmbeddedArt {
		tm.defaultMediaSource = "id3"
		tm.defaultLayerMode = render.LayerArtCard
	}
	return tm
}

func (s *Server) saveSession(source, tempDir string, tracks []mixer.Track, uploadedBytes int64) (string, error) {
	sessID, err := mixjob.NewOpaqueID("sess")
	if err != nil {
		return "", err
	}
	trackMap := make(map[string]mixer.Track, len(tracks))
	mediaMap := make(map[string]sessionTrackMedia, len(tracks))
	order := make([]string, 0, len(tracks))
	for i, tr := range tracks {
		tid := fmt.Sprintf("trk_%d", i+1)
		trackMap[tid] = tr
		order = append(order, tid)
		mediaMap[tid] = s.defaultSessionTrackMedia(source, tr)
	}
	s.store.addSession(&sessionState{
		id:            sessID,
		source:        source,
		tempDir:       tempDir,
		tracks:        trackMap,
		trackMedia:    mediaMap,
		order:         order,
		nextTrackSeq:  len(tracks),
		nextFileSeq:   len(tracks),
		uploadedBytes: uploadedBytes,
	})
	return sessID, nil
}

func (s *Server) buildProbeResponse(sessID, source string) probeResponse {
	return s.buildProbeResponseForIDs(sessID, source, nil)
}

func (s *Server) buildProbeResponseForIDs(sessID, source string, trackIDs []string) probeResponse {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	sess, ok := s.store.sessions[sessID]
	if !ok {
		return probeResponse{SessionID: sessID, Source: source}
	}
	targetIDs := trackIDs
	if targetIDs == nil {
		targetIDs = sess.order
	}
	dtos := make([]trackDTO, 0, len(targetIDs))
	for _, tid := range targetIDs {
		tr, exists := sess.tracks[tid]
		if !exists {
			continue
		}
		var tm sessionTrackMedia
		if sess.trackMedia != nil {
			tm = sess.trackMedia[tid]
		}
		previewURL := ""
		if tm.defaultMediaSource == "sidecar" || tm.defaultMediaSource == "id3" {
			previewURL = fmt.Sprintf("/api/sessions/%s/tracks/%s/media", sessID, tid)
		}
		dtos = append(dtos, trackDTO{
			ID:                 tid,
			FileName:           tr.FileName,
			DisplayTitle:       tr.DisplayTitle,
			Duration:           tr.Duration,
			HasEmbeddedArt:     tr.HasEmbeddedArt,
			EmbeddedArtWidth:   tr.EmbeddedArtWidth,
			EmbeddedArtHeight:  tr.EmbeddedArtHeight,
			SidecarName:        tm.sidecarName,
			SidecarKind:        string(tm.sidecarKind),
			DefaultMediaSource: tm.defaultMediaSource,
			DefaultLayerMode:   string(tm.defaultLayerMode),
			PreviewURL:         previewURL,
		})
	}
	return probeResponse{
		SessionID: sessID,
		Source:    source,
		Tracks:    dtos,
	}
}

func isPayloadTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr) || strings.Contains(err.Error(), "exceeds maximum allowed size")
}
