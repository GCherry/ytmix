package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/GCherry/ytmix/internal/loopgen"
	"github.com/GCherry/ytmix/internal/mixer"
	"github.com/GCherry/ytmix/internal/mixjob"
	"github.com/GCherry/ytmix/internal/render"
)

type loopRequestDTO struct {
	ProviderID        string  `json:"providerId"`
	ModelID           string  `json:"modelId"`
	Prompt            string  `json:"prompt"`
	MotionPreset      string  `json:"motionPreset"`
	EffectStyle       string  `json:"effectStyle"`
	MotionSubtlety    int     `json:"motionSubtlety"`
	DurationSec       float64 `json:"durationSec"`
	Resolution        string  `json:"resolution"`
	LockStartEndFrame *bool   `json:"lockStartEndFrame"`
	AutoSeamPolish    *bool   `json:"autoSeamPolish"`
	SeamOverlapSec    float64 `json:"seamOverlapSec"`
	FollowTrackBeat   bool    `json:"followTrackBeat"`
	TrackBPM          float64 `json:"trackBpm"`
	LayerMode         string  `json:"layerMode"`
	IncludeAudioRef   bool    `json:"includeAudioRef"`
	ConfirmCostUSD    float64 `json:"confirmCostUsd"`
}

type bpmResponseDTO struct {
	TrackID            string  `json:"trackId"`
	BPM                float64 `json:"bpm"`
	DownbeatSec        float64 `json:"downbeatSec"`
	Confidence         float64 `json:"confidence"`
	HighConfidence     bool    `json:"highConfidence"`
	SnappedBeats       int     `json:"snappedBeats"`
	SnappedDurationSec float64 `json:"snappedDurationSec"`
}

type loopGenerateResponseDTO struct {
	Target         string  `json:"target"` // "track" | "backdrop"
	TrackID        string  `json:"trackId,omitempty"`
	ProviderID     string  `json:"providerId"`
	ModelID        string  `json:"modelId"`
	DurationSec    float64 `json:"durationSec"`
	CostUSD        float64 `json:"costUsd"`
	FromCache      bool    `json:"fromCache"`
	PreviewURL     string  `json:"previewUrl"`
	MediaName      string  `json:"mediaName"`
	MediaKind      string  `json:"mediaKind"`
	LayerMode      string  `json:"layerMode,omitempty"`
	BeatReactive   bool    `json:"beatReactive,omitempty"`
	TrackBPM       float64 `json:"trackBpm,omitempty"`
	MotionSubtlety int     `json:"motionSubtlety,omitempty"`
	EffectStyle    string  `json:"effectStyle,omitempty"`
}

type loopJobStartResponse struct {
	JobID     string `json:"jobId"`
	EventsURL string `json:"eventsUrl"`
}

type providerKeysUpdateRequest struct {
	GeminiAPIKey string `json:"geminiApiKey"`
	FalKey       string `json:"falKey"`
	ClearEmpty   bool   `json:"clearEmpty"`
}

func requireJSONContentType(r *http.Request) error {
	ct := strings.TrimSpace(r.Header.Get("Content-Type"))
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil || mt != "application/json" {
		return errors.New("Content-Type must be application/json")
	}
	return nil
}

func (s *Server) handleProvidersGet(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if !s.localPathsAllowed(r) {
		writeError(w, http.StatusForbidden, "provider credential configuration is disabled on non-loopback or --host 0.0.0.0 sessions")
		return
	}
	_, status := loopgen.ResolveProviderKeys(s.cfg.ProvidersConfigPath)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleProvidersPut(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if !s.localPathsAllowed(r) {
		writeError(w, http.StatusForbidden, "provider credential configuration is disabled on non-loopback or --host 0.0.0.0 sessions")
		return
	}
	if err := requireJSONContentType(r); err != nil {
		writeError(w, http.StatusUnsupportedMediaType, err.Error())
		return
	}
	var req providerKeysUpdateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := loopgen.SaveProviderKeys(s.cfg.ProvidersConfigPath, loopgen.ProviderKeys{
		GeminiAPIKey: req.GeminiAPIKey,
		FalKey:       req.FalKey,
	}, req.ClearEmpty); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("save provider credentials: %v", err))
		return
	}
	_, status := loopgen.ResolveProviderKeys(s.cfg.ProvidersConfigPath)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleSessionTrackBPM(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	sessionID := r.PathValue("sessionId")
	trackID := r.PathValue("trackId")
	tr, _, _, err := s.store.resolveTrackWithDir(sessionID, trackID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	res, err := render.DetectTrackBPM(r.Context(), tr.Path, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("BPM detection failed: %v", err))
		return
	}
	beats, snappedDur := render.SnapLoopDuration(res.BPM, render.MinLoopDurationSec, render.MaxLoopDurationSec)
	writeJSON(w, http.StatusOK, bpmResponseDTO{
		TrackID:            trackID,
		BPM:                res.BPM,
		DownbeatSec:        res.DownbeatSec,
		Confidence:         res.Confidence,
		HighConfidence:     res.HighConfidence,
		SnappedBeats:       beats,
		SnappedDurationSec: snappedDur,
	})
}

func (s *Server) handleTrackLoopEstimate(w http.ResponseWriter, r *http.Request) {
	s.handleLoopEstimate(w, r)
}

func (s *Server) handleBackdropLoopEstimate(w http.ResponseWriter, r *http.Request) {
	s.handleLoopEstimate(w, r)
}

func (s *Server) handleLoopEstimate(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if err := requireJSONContentType(r); err != nil {
		writeError(w, http.StatusUnsupportedMediaType, err.Error())
		return
	}
	var req loopRequestDTO
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid loop estimate request JSON")
		return
	}
	est, _ := mixer.EstimateLoop(mixer.LoopRequest{
		ProviderID:  req.ProviderID,
		ModelID:     req.ModelID,
		DurationSec: req.DurationSec,
		Resolution:  req.Resolution,
		TrackBPM:    req.TrackBPM,
	})
	writeJSON(w, http.StatusOK, est)
}

func parseLoopGeneratePayload(w http.ResponseWriter, r *http.Request, maxUploadBytes int64) (loopRequestDTO, []byte, string, int, error) {
	ct := r.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(ct)
	if mediaType == "multipart/form-data" {
		if maxUploadBytes <= 0 {
			maxUploadBytes = defaultMaxUploadBytes
		}
		// Enforce a hard total request-body cap so unbounded small multipart parts cannot exhaust server resources.
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(2<<20))
		mr, err := r.MultipartReader()
		if err != nil {
			return loopRequestDTO{}, nil, "", http.StatusBadRequest, fmt.Errorf("read multipart loop request: %w", err)
		}
		var dto loopRequestDTO
		var fileData []byte
		var fileName string
		const maxParts = 32
		for partCount := 0; ; partCount++ {
			if partCount >= maxParts {
				return loopRequestDTO{}, nil, "", http.StatusBadRequest, errors.New("too many multipart form fields")
			}
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				status := http.StatusBadRequest
				if isPayloadTooLarge(err) {
					status = http.StatusRequestEntityTooLarge
				}
				return loopRequestDTO{}, nil, "", status, fmt.Errorf("read multipart part: %w", err)
			}
			name := part.FormName()
			switch name {
			case "options":
				raw, readErr := io.ReadAll(io.LimitReader(part, 256<<10))
				_ = part.Close()
				if readErr != nil {
					return loopRequestDTO{}, nil, "", http.StatusBadRequest, readErr
				}
				if len(strings.TrimSpace(string(raw))) > 0 {
					if err := json.Unmarshal(raw, &dto); err != nil {
						return loopRequestDTO{}, nil, "", http.StatusBadRequest, fmt.Errorf("invalid options JSON: %w", err)
					}
				}
			case "file":
				data, readErr := io.ReadAll(io.LimitReader(part, maxUploadBytes+1))
				_ = part.Close()
				if readErr != nil {
					status := http.StatusBadRequest
					if isPayloadTooLarge(readErr) {
						status = http.StatusRequestEntityTooLarge
					}
					return loopRequestDTO{}, nil, "", status, readErr
				}
				if int64(len(data)) > maxUploadBytes {
					return loopRequestDTO{}, nil, "", http.StatusRequestEntityTooLarge, fmt.Errorf("uploaded reference media exceeds %d bytes", maxUploadBytes)
				}
				fileData = data
				fileName = sanitizeBaseName(part.FileName(), "ref.png")
			default:
				valBytes, _ := io.ReadAll(io.LimitReader(part, 16<<10))
				_ = part.Close()
				val := strings.TrimSpace(string(valBytes))
				switch name {
				case "providerId":
					dto.ProviderID = val
				case "modelId":
					dto.ModelID = val
				case "prompt":
					dto.Prompt = val
				case "motionPreset":
					dto.MotionPreset = val
				case "effectStyle":
					dto.EffectStyle = val
				case "resolution":
					dto.Resolution = val
				case "layerMode":
					dto.LayerMode = val
				case "followTrackBeat":
					dto.FollowTrackBeat = strings.EqualFold(val, "true")
				case "includeAudioRef":
					dto.IncludeAudioRef = strings.EqualFold(val, "true")
				case "motionSubtlety":
					if v, convErr := strconv.Atoi(val); convErr == nil {
						dto.MotionSubtlety = v
					}
				case "durationSec":
					if v, convErr := strconv.ParseFloat(val, 64); convErr == nil {
						dto.DurationSec = v
					}
				case "trackBpm":
					if v, convErr := strconv.ParseFloat(val, 64); convErr == nil {
						dto.TrackBPM = v
					}
				case "confirmCostUsd":
					if v, convErr := strconv.ParseFloat(val, 64); convErr == nil {
						dto.ConfirmCostUSD = v
					}
				}
			}
		}
		return dto, fileData, fileName, http.StatusOK, nil
	}

	var dto loopRequestDTO
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&dto); err != nil {
		return loopRequestDTO{}, nil, "", http.StatusBadRequest, errors.New("invalid JSON loop request")
	}
	return dto, nil, "", http.StatusOK, nil
}

// readTrackFallbackSource safely reads an existing Track visual (uploaded/extracted in session tempDir
// for all clients, or local/sidecar file only when loopback local paths are allowed per ADR-0002).
func (s *Server) readTrackFallbackSource(sessionID, trackID, tempDir string, localAllowed bool) ([]byte, string, int, error) {
	tr, media, _, _, err := s.store.getSessionTrackMedia(sessionID, trackID)
	if err != nil {
		return nil, "", http.StatusOK, nil
	}

	// 0. Preserved original static/reference source (survives loop_<trackId>.mp4 overwrites across style changes).
	if media.originalSourcePath != "" {
		origName := media.originalSourceName
		if origName == "" {
			origName = filepath.Base(media.originalSourcePath)
		}
		if tempDir != "" && isPathWithinRoot(tempDir, media.originalSourcePath) {
			if data, readErr := readFileInDir(tempDir, media.originalSourcePath); readErr == nil && len(data) > 0 {
				return data, origName, http.StatusOK, nil
			}
		} else {
			if !localAllowed {
				return nil, "", http.StatusForbidden, errors.New("local Track media paths are disabled on non-loopback or --host 0.0.0.0 sessions; upload a reference image or video")
			}
			safePath, resolveErr := s.resolveAllowedPath(media.originalSourcePath, true)
			if resolveErr != nil {
				return nil, "", http.StatusForbidden, resolveErr
			}
			if data, readErr := readFileSafe(safePath); readErr == nil && len(data) > 0 {
				return data, origName, http.StatusOK, nil
			}
		}
	}

	// 1. Session-confined uploaded visual or extracted ID3 art inside tempDir (safe for loopback and LAN).
	if media.source == "upload" && media.filePath != "" && tempDir != "" {
		if data, readErr := readFileInDir(tempDir, media.filePath); readErr == nil && len(data) > 0 {
			return data, filepath.Base(media.filePath), http.StatusOK, nil
		}
	}
	if media.extractedArtPath != "" && tempDir != "" {
		if data, readErr := readFileInDir(tempDir, media.extractedArtPath); readErr == nil && len(data) > 0 {
			return data, filepath.Base(media.extractedArtPath), http.StatusOK, nil
		}
	}

	// 2. Local filesystem override or sidecar: strictly loopback-only and allowed-root confined (ADR-0002).
	localCandidate := ""
	if media.source == "local" && media.filePath != "" {
		localCandidate = media.filePath
	} else if media.sidecarPath != "" {
		localCandidate = media.sidecarPath
	}
	if localCandidate != "" {
		if !localAllowed {
			return nil, "", http.StatusForbidden, errors.New("local Track media paths are disabled on non-loopback or --host 0.0.0.0 sessions; upload a reference image or video")
		}
		safePath, resolveErr := s.resolveAllowedPath(localCandidate, true)
		if resolveErr != nil {
			return nil, "", http.StatusForbidden, resolveErr
		}
		data, readErr := readFileSafe(safePath)
		if readErr == nil && len(data) > 0 {
			return data, filepath.Base(safePath), http.StatusOK, nil
		}
	}

	// 3. Extract embedded ID3 art on demand into session tempDir (safe for loopback and LAN).
	if tr.HasEmbeddedArt {
		if _, artPath, exErr := s.ensureSessionTrackExtractedArt(context.Background(), sessionID, trackID, tr, media); exErr == nil && artPath != "" && tempDir != "" {
			if data, readErr := readFileInDir(tempDir, artPath); readErr == nil && len(data) > 0 {
				return data, filepath.Base(artPath), http.StatusOK, nil
			}
		}
	}
	return nil, "", http.StatusOK, nil
}

func (s *Server) handleTrackLoopGenerate(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	localAllowed := s.localPathsAllowed(r)
	sessionID := r.PathValue("sessionId")
	trackID := r.PathValue("trackId")
	tr, _, _, err := s.store.resolveTrackWithDir(sessionID, trackID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	tempDir, err := s.store.ensureSessionTempDir(sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	dto, uploadBytes, uploadName, status, err := parseLoopGeneratePayload(w, r, s.cfg.MaxUploadBytes)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	if loopgen.IsPaidProvider(dto.ProviderID) && !localAllowed {
		writeError(w, http.StatusForbidden, "paid cloud AI loop providers (gemini/fal) are restricted to loopback sessions (ADR-0002); use local ($0.00) on LAN")
		return
	}

	hasFreshUpload := len(uploadBytes) > 0
	if !hasFreshUpload {
		fbBytes, fbName, fbStatus, fbErr := s.readTrackFallbackSource(sessionID, trackID, tempDir, localAllowed)
		if fbErr != nil {
			writeError(w, fbStatus, fbErr.Error())
			return
		}
		uploadBytes = fbBytes
		uploadName = fbName
	}
	if len(uploadBytes) == 0 {
		writeError(w, http.StatusBadRequest, "upload a reference image or video (or attach cover art) to animate a loop")
		return
	}

	_, prevMedia, _, _, _ := s.store.getSessionTrackMedia(sessionID, trackID)
	origPath, origName := prevMedia.originalSourcePath, prevMedia.originalSourceName
	resolvedKind, _, _ := render.ClassifyBackground(uploadName)
	if hasFreshUpload || (origPath == "" && resolvedKind != render.BackgroundKindVideo) {
		ext, ok := render.CanonicalBackgroundExt(filepath.Ext(uploadName))
		if !ok {
			ext = ".png"
		}
		savedOrigName := fmt.Sprintf("orig_%s%s", sanitizeBaseName(trackID, "track"), ext)
		if savedPath, saveErr := writeBytesIntoDirConfined(tempDir, savedOrigName, uploadBytes); saveErr == nil {
			origPath = savedPath
			origName = uploadName
		}
	}
	normStyle := string(render.NormalizeLocalLoopStyle(dto.EffectStyle))

	runWork := func(ctx context.Context, onProgress loopgen.ProgressFunc) (loopGenerateResponseDTO, int, error) {
		res, genErr := s.runMixerLoopGenerate(ctx, dto, uploadBytes, uploadName, tr.Path, tempDir, onProgress)
		if genErr != nil {
			code := http.StatusBadGateway
			if strings.Contains(genErr.Error(), "exceeds confirmed spend limit") || strings.Contains(genErr.Error(), "unsupported loop provider") {
				code = http.StatusBadRequest
			}
			return loopGenerateResponseDTO{}, code, genErr
		}

		destName := fmt.Sprintf("loop_%s.mp4", sanitizeBaseName(trackID, "track"))
		destPath, cpErr := copyIntoDirConfined(tempDir, destName, res.CachedPath)
		if cpErr != nil {
			return loopGenerateResponseDTO{}, http.StatusInternalServerError, fmt.Errorf("attach loop to track: %w", cpErr)
		}
		layerMode, lmErr := render.ValidateTrackLayerMode(render.TrackLayerMode(dto.LayerMode))
		if lmErr != nil || layerMode == render.LayerBackdrop {
			layerMode = render.LayerFullscreen
		}
		effBPM := dto.TrackBPM
		if effBPM <= 0 {
			effBPM = res.DetectedBPM
		}
		mediaW := res.Width
		mediaH := res.Height
		if mediaW <= 0 || mediaH <= 0 {
			mediaW, mediaH = 1920, 1080
		}
		nextMedia := prevMedia
		nextMedia.source = "upload"
		nextMedia.filePath = destPath
		nextMedia.originalSourcePath = origPath
		nextMedia.originalSourceName = origName
		nextMedia.mediaKind = render.BackgroundKindVideo
		nextMedia.mediaName = destName
		nextMedia.mediaFPS = render.DefaultLoopFPS
		nextMedia.mediaWidth = mediaW
		nextMedia.mediaHeight = mediaH
		nextMedia.layerMode = layerMode
		nextMedia.layerPinned = true
		nextMedia.explicitEmpty = false
		nextMedia.beatReactive = dto.FollowTrackBeat
		nextMedia.trackBPM = effBPM
		nextMedia.motionSubtlety = dto.MotionSubtlety
		nextMedia.effectStyle = normStyle
		nextMedia.isLoop = true
		nextMedia.loopProvider = res.ProviderID
		nextMedia.loopModel = res.ModelID
		if _, saveErr := s.store.setSessionTrackMedia(sessionID, trackID, nextMedia); saveErr != nil {
			return loopGenerateResponseDTO{}, http.StatusInternalServerError, fmt.Errorf("save track loop override: %w", saveErr)
		}

		return loopGenerateResponseDTO{
			Target:         "track",
			TrackID:        trackID,
			ProviderID:     res.ProviderID,
			ModelID:        res.ModelID,
			DurationSec:    res.DurationSec,
			CostUSD:        res.CostUSD,
			FromCache:      res.FromCache,
			PreviewURL:     fmt.Sprintf("/api/sessions/%s/tracks/%s/media", sessionID, trackID),
			MediaName:      destName,
			MediaKind:      string(render.BackgroundKindVideo),
			LayerMode:      string(layerMode),
			BeatReactive:   dto.FollowTrackBeat,
			TrackBPM:       effBPM,
			MotionSubtlety: dto.MotionSubtlety,
			EffectStyle:    normStyle,
		}, http.StatusOK, nil
	}

	if r.URL.Query().Get("async") == "1" {
		s.launchAsyncLoopJob(w, runWork)
		return
	}
	respDTO, code, err := runWork(r.Context(), nil)
	if err != nil {
		writeError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, respDTO)
}

func (s *Server) handleBackdropLoopGenerate(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	localAllowed := s.localPathsAllowed(r)
	sessionID := r.PathValue("sessionId")
	tempDir, err := s.store.ensureSessionTempDir(sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	dto, uploadBytes, uploadName, status, err := parseLoopGeneratePayload(w, r, s.cfg.MaxUploadBytes)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	if loopgen.IsPaidProvider(dto.ProviderID) && !localAllowed {
		writeError(w, http.StatusForbidden, "paid cloud AI loop providers (gemini/fal) are restricted to loopback sessions (ADR-0002); use local ($0.00) on LAN")
		return
	}
	if len(uploadBytes) == 0 {
		writeError(w, http.StatusBadRequest, "upload a reference image or video to animate Layer 0 Mix Backdrop")
		return
	}

	runWork := func(ctx context.Context, onProgress loopgen.ProgressFunc) (loopGenerateResponseDTO, int, error) {
		res, genErr := s.runMixerLoopGenerate(ctx, dto, uploadBytes, uploadName, "", tempDir, onProgress)
		if genErr != nil {
			code := http.StatusBadGateway
			if strings.Contains(genErr.Error(), "exceeds confirmed spend limit") || strings.Contains(genErr.Error(), "unsupported loop provider") {
				code = http.StatusBadRequest
			}
			return loopGenerateResponseDTO{}, code, genErr
		}

		destName := "backdrop_loop.mp4"
		destPath, cpErr := copyIntoDirConfined(tempDir, destName, res.CachedPath)
		if cpErr != nil {
			return loopGenerateResponseDTO{}, http.StatusInternalServerError, fmt.Errorf("stage backdrop loop: %w", cpErr)
		}
		if setErr := s.store.setSessionBackdropLoopWithMeta(sessionID, destPath, res.ProviderID, res.ModelID, sanitizeBaseName(uploadName, "")); setErr != nil {
			return loopGenerateResponseDTO{}, http.StatusInternalServerError, fmt.Errorf("register backdrop loop: %w", setErr)
		}

		return loopGenerateResponseDTO{
			Target:         "backdrop",
			ProviderID:     res.ProviderID,
			ModelID:        res.ModelID,
			DurationSec:    res.DurationSec,
			CostUSD:        res.CostUSD,
			FromCache:      res.FromCache,
			PreviewURL:     fmt.Sprintf("/api/sessions/%s/backdrop/loop", sessionID),
			MediaName:      destName,
			MediaKind:      string(render.BackgroundKindVideo),
			BeatReactive:   dto.FollowTrackBeat,
			TrackBPM:       dto.TrackBPM,
			MotionSubtlety: dto.MotionSubtlety,
		}, http.StatusOK, nil
	}

	if r.URL.Query().Get("async") == "1" {
		s.launchAsyncLoopJob(w, runWork)
		return
	}
	respDTO, code, err := runWork(r.Context(), nil)
	if err != nil {
		writeError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, respDTO)
}

func (s *Server) launchAsyncLoopJob(w http.ResponseWriter, fn func(context.Context, loopgen.ProgressFunc) (loopGenerateResponseDTO, int, error)) {
	jobID, err := mixjob.NewOpaqueID("loop")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jobCtx, jobCancel := context.WithCancel(s.baseCtx)
	job := newRenderJob(jobID, "", "", "", "", "", "loop", jobCancel)
	s.store.addLoopJob(job)

	s.wg.Go(func() {
		defer jobCancel()
		respDTO, _, runErr := fn(jobCtx, func(ev loopgen.ProgressEvent) {
			job.emitProgress(ev)
		})
		if runErr != nil {
			job.finish(jobFailed, runErr.Error(), "error", map[string]string{"error": runErr.Error()})
			return
		}
		job.finish(jobComplete, "", "complete", respDTO)
	})

	writeJSON(w, http.StatusAccepted, loopJobStartResponse{
		JobID:     jobID,
		EventsURL: fmt.Sprintf("/api/loop-jobs/%s/events", jobID),
	})
}

func (s *Server) handleLoopJobEvents(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	jobID := r.PathValue("id")
	job, ok := s.store.getLoopJob(jobID)
	if !ok {
		writeError(w, http.StatusNotFound, "loop job not found")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	history, ch, done := job.subscribe()
	defer job.unsubscribe(ch)

	for _, ev := range history {
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.name, ev.data); err != nil {
			return
		}
	}
	flusher.Flush()
	if done {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.name, ev.data); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleBackdropLoopGet(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	sessionID := r.PathValue("sessionId")
	tempDir, err := s.store.ensureSessionTempDir(sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	f, err := openFileInDir(tempDir, filepath.Join(tempDir, "backdrop_loop.mp4"))
	if err != nil {
		writeError(w, http.StatusNotFound, "backdrop loop not generated")
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "backdrop loop unavailable")
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "backdrop_loop.mp4", info.ModTime(), f)
}

func (s *Server) runMixerLoopGenerate(
	ctx context.Context,
	dto loopRequestDTO,
	srcBytes []byte,
	srcName, audioPath, workDir string,
	onProgress loopgen.ProgressFunc,
) (mixer.LoopResult, error) {
	followBeat := dto.FollowTrackBeat
	return mixer.GenerateLoop(ctx, mixer.LoopRequest{
		ProviderID:        dto.ProviderID,
		ModelID:           dto.ModelID,
		Prompt:            dto.Prompt,
		MotionPreset:      dto.MotionPreset,
		EffectStyle:       dto.EffectStyle,
		LayerMode:         dto.LayerMode,
		MotionSubtlety:    dto.MotionSubtlety,
		DurationSec:       dto.DurationSec,
		Resolution:        dto.Resolution,
		LockStartEndFrame: dto.LockStartEndFrame,
		AutoSeamPolish:    dto.AutoSeamPolish,
		SeamOverlapSec:    dto.SeamOverlapSec,
		FollowTrackBeat:   &followBeat,
		TrackBPM:          dto.TrackBPM,
		AudioPath:         audioPath,
		IncludeAudioRef:   dto.IncludeAudioRef,
		SourceBytes:       srcBytes,
		SourceName:        srcName,
		ConfirmCostUSD:    dto.ConfirmCostUSD,
	}, mixer.LoopOptions{
		WorkDir:             workDir,
		CacheDir:            s.cfg.LoopCacheDir,
		ProvidersConfigPath: s.cfg.ProvidersConfigPath,
		GOOS:                s.cfg.GOOS,
		Runner:              s.cfg.Runner,
		FramePipeRunner:     s.cfg.FramePipeRunner,
	}, onProgress)
}

func readFileInDir(dir, targetPath string) ([]byte, error) {
	f, err := openFileInDir(dir, targetPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, defaultMaxUploadBytes+1))
}

func readFileSafe(path string) ([]byte, error) {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(base)
}

func copyIntoDirConfined(destDir, destName, srcPath string) (string, error) {
	data, err := readFileSafe(srcPath)
	if err != nil {
		return "", err
	}
	return writeBytesIntoDirConfined(destDir, destName, data)
}

func writeBytesIntoDirConfined(destDir, destName string, data []byte) (string, error) {
	root, err := os.OpenRoot(destDir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(destName, data, 0o600); err != nil {
		return "", err
	}
	return filepath.Join(destDir, destName), nil
}
