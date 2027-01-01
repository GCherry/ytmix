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
	res, err := render.DetectTrackBPM(r.Context(), tr.Path, s.cfg.Executor)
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
	var spec mixer.LoopSpec
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&spec); err != nil {
		writeError(w, http.StatusBadRequest, "invalid loop estimate request JSON")
		return
	}
	est, _ := mixer.EstimateLoop(mixer.LoopRequest{LoopSpec: spec})
	writeJSON(w, http.StatusOK, est)
}

func parseLoopGeneratePayload(
	w http.ResponseWriter,
	r *http.Request,
	tempDir string,
	maxUploadBytes int64,
) (spec mixer.LoopSpec, uploadedTempPath string, fileName string, status int, retErr error) {
	defer func() {
		if retErr != nil && uploadedTempPath != "" {
			removeTempFileInDir(tempDir, filepath.Base(uploadedTempPath))
			uploadedTempPath = ""
		}
	}()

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
			return mixer.LoopSpec{}, "", "", http.StatusBadRequest, fmt.Errorf("read multipart loop request: %w", err)
		}
		const maxParts = 32
		for partCount := 0; ; partCount++ {
			if partCount >= maxParts {
				return spec, uploadedTempPath, "", http.StatusBadRequest, errors.New("too many multipart form fields")
			}
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				code := http.StatusBadRequest
				if isPayloadTooLarge(err) {
					code = http.StatusRequestEntityTooLarge
				}
				return spec, uploadedTempPath, "", code, fmt.Errorf("read multipart part: %w", err)
			}
			name := part.FormName()
			switch name {
			case "options":
				raw, readErr := io.ReadAll(io.LimitReader(part, 256<<10))
				_ = part.Close()
				if readErr != nil {
					return spec, uploadedTempPath, "", http.StatusBadRequest, readErr
				}
				if len(strings.TrimSpace(string(raw))) > 0 {
					if err := json.Unmarshal(raw, &spec); err != nil {
						return spec, uploadedTempPath, "", http.StatusBadRequest, fmt.Errorf("invalid options JSON: %w", err)
					}
				}
			case "file":
				if uploadedTempPath != "" {
					removeTempFileInDir(tempDir, filepath.Base(uploadedTempPath))
					uploadedTempPath = ""
					fileName = ""
				}
				origName := sanitizeBaseName(part.FileName(), "ref.png")
				ext, ok := render.CanonicalBackgroundExt(filepath.Ext(origName))
				if !ok {
					ext = ".png"
				}
				tmpID, idErr := mixjob.NewOpaqueID("lsrc")
				if idErr != nil {
					_ = part.Close()
					return spec, "", "", http.StatusInternalServerError, idErr
				}
				tmpName := tmpID + ext
				written, saveErr := saveUploadedPartInDir(tempDir, tmpName, part, maxUploadBytes)
				_ = part.Close()
				if written > maxUploadBytes || (saveErr != nil && isPayloadTooLarge(saveErr)) {
					removeTempFileInDir(tempDir, tmpName)
					return spec, "", "", http.StatusRequestEntityTooLarge, fmt.Errorf("uploaded reference media exceeds %d bytes", maxUploadBytes)
				}
				if saveErr != nil {
					removeTempFileInDir(tempDir, tmpName)
					return spec, "", "", http.StatusBadRequest, saveErr
				}
				if written == 0 {
					removeTempFileInDir(tempDir, tmpName)
					continue
				}
				uploadedTempPath = filepath.Join(tempDir, tmpName)
				fileName = origName
			default:
				valBytes, _ := io.ReadAll(io.LimitReader(part, 16<<10))
				_ = part.Close()
				val := strings.TrimSpace(string(valBytes))
				switch name {
				case "providerId":
					spec.ProviderID = val
				case "modelId":
					spec.ModelID = val
				case "prompt":
					spec.Prompt = val
				case "motionPreset":
					spec.MotionPreset = val
				case "effectStyle":
					spec.EffectStyle = val
				case "resolution":
					spec.Resolution = val
				case "layerMode":
					spec.LayerMode = val
				case "followTrackBeat":
					b := strings.EqualFold(val, "true")
					spec.FollowTrackBeat = &b
				case "lockStartEndFrame":
					b := strings.EqualFold(val, "true")
					spec.LockStartEndFrame = &b
				case "autoSeamPolish":
					b := strings.EqualFold(val, "true")
					spec.AutoSeamPolish = &b
				case "includeAudioRef":
					spec.IncludeAudioRef = strings.EqualFold(val, "true")
				case "motionSubtlety":
					if v, convErr := strconv.Atoi(val); convErr == nil {
						spec.MotionSubtlety = v
					}
				case "durationSec":
					if v, convErr := strconv.ParseFloat(val, 64); convErr == nil {
						spec.DurationSec = v
					}
				case "seamOverlapSec":
					if v, convErr := strconv.ParseFloat(val, 64); convErr == nil {
						spec.SeamOverlapSec = v
					}
				case "trackBpm":
					if v, convErr := strconv.ParseFloat(val, 64); convErr == nil {
						spec.TrackBPM = v
					}
				case "confirmCostUsd":
					if v, convErr := strconv.ParseFloat(val, 64); convErr == nil {
						spec.ConfirmCostUSD = v
					}
				}
			}
		}
		return spec, uploadedTempPath, fileName, http.StatusOK, nil
	}

	if err := requireJSONContentType(r); err != nil {
		return mixer.LoopSpec{}, "", "", http.StatusUnsupportedMediaType, err
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&spec); err != nil {
		return mixer.LoopSpec{}, "", "", http.StatusBadRequest, errors.New("invalid JSON loop request")
	}
	return spec, "", "", http.StatusOK, nil
}

// resolveTrackFallbackSource resolves an existing Track visual file path without buffering its bytes
// (session tempDir files for all clients, or local/sidecar files only when loopback local paths are
// allowed per ADR-0002).
func (s *Server) resolveTrackFallbackSource(sessionID, trackID, tempDir string, localAllowed bool) (string, string, int, error) {
	tr, media, _, _, err := s.store.getSessionTrackMedia(sessionID, trackID)
	if err != nil {
		return "", "", http.StatusOK, nil
	}

	// 0. Preserved original static/reference source (survives loop_<trackId>.mp4 overwrites across style changes).
	if media.originalSourcePath != "" {
		origName := media.originalSourceName
		if origName == "" {
			origName = filepath.Base(media.originalSourcePath)
		}
		if tempDir != "" && isPathWithinRoot(tempDir, media.originalSourcePath) {
			if isNonEmptyFileInDir(tempDir, media.originalSourcePath) {
				return media.originalSourcePath, origName, http.StatusOK, nil
			}
		} else {
			if !localAllowed {
				return "", "", http.StatusForbidden, errors.New("local Track media paths are disabled on non-loopback or --host 0.0.0.0 sessions; upload a reference image or video")
			}
			safePath, resolveErr := s.resolveAllowedPath(media.originalSourcePath, true)
			if resolveErr != nil {
				return "", "", http.StatusForbidden, resolveErr
			}
			if isNonEmptyLocalFile(safePath) {
				return safePath, origName, http.StatusOK, nil
			}
		}
	}

	// 1. Session-confined uploaded visual or extracted ID3 art inside tempDir (safe for loopback and LAN).
	if media.source == "upload" && media.filePath != "" && tempDir != "" {
		if isNonEmptyFileInDir(tempDir, media.filePath) {
			return media.filePath, filepath.Base(media.filePath), http.StatusOK, nil
		}
	}
	if media.extractedArtPath != "" && tempDir != "" {
		if isNonEmptyFileInDir(tempDir, media.extractedArtPath) {
			return media.extractedArtPath, filepath.Base(media.extractedArtPath), http.StatusOK, nil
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
			return "", "", http.StatusForbidden, errors.New("local Track media paths are disabled on non-loopback or --host 0.0.0.0 sessions; upload a reference image or video")
		}
		safePath, resolveErr := s.resolveAllowedPath(localCandidate, true)
		if resolveErr != nil {
			return "", "", http.StatusForbidden, resolveErr
		}
		if isNonEmptyLocalFile(safePath) {
			return safePath, filepath.Base(safePath), http.StatusOK, nil
		}
	}

	// 3. Extract embedded ID3 art on demand into session tempDir (safe for loopback and LAN).
	if tr.HasEmbeddedArt {
		if _, artPath, exErr := s.ensureSessionTrackExtractedArt(context.Background(), sessionID, trackID, tr, media); exErr == nil && artPath != "" && tempDir != "" {
			if isNonEmptyFileInDir(tempDir, artPath) {
				return artPath, filepath.Base(artPath), http.StatusOK, nil
			}
		}
	}
	return "", "", http.StatusOK, nil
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
	spec, uploadedTempPath, uploadName, status, err := parseLoopGeneratePayload(w, r, tempDir, s.cfg.MaxUploadBytes)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	cleanupUpload := uploadedTempPath != ""
	defer func() {
		if cleanupUpload && uploadedTempPath != "" {
			removeTempFileInDir(tempDir, filepath.Base(uploadedTempPath))
		}
	}()
	if loopgen.IsPaidProvider(spec.ProviderID) && !localAllowed {
		writeError(w, http.StatusForbidden, "paid cloud AI loop providers (gemini/fal) are restricted to loopback sessions (ADR-0002); use local ($0.00) on LAN")
		return
	}

	hasFreshUpload := uploadedTempPath != ""
	sourcePath := uploadedTempPath
	if !hasFreshUpload {
		fbPath, fbName, fbStatus, fbErr := s.resolveTrackFallbackSource(sessionID, trackID, tempDir, localAllowed)
		if fbErr != nil {
			writeError(w, fbStatus, fbErr.Error())
			return
		}
		sourcePath = fbPath
		uploadName = fbName
	}
	if sourcePath == "" {
		writeError(w, http.StatusBadRequest, "upload a reference image or video (or attach cover art) to animate a loop")
		return
	}

	_, prevMedia, _, _, _ := s.store.getSessionTrackMedia(sessionID, trackID)
	origPath, origName := prevMedia.originalSourcePath, prevMedia.originalSourceName
	resolvedKind, _, _ := render.ClassifyBackground(uploadName)
	if hasFreshUpload {
		ext, ok := render.CanonicalBackgroundExt(filepath.Ext(uploadName))
		if !ok {
			ext = ".png"
		}
		savedOrigName := fmt.Sprintf("orig_%s%s", sanitizeBaseName(trackID, "track"), ext)
		// #nosec G304 G703 -- tempDir is the server-owned session workspace and both filenames are single segments.
		if root, openErr := os.OpenRoot(tempDir); openErr == nil {
			if renErr := root.Rename(filepath.Base(uploadedTempPath), savedOrigName); renErr == nil {
				cleanupUpload = false
				origPath = filepath.Join(tempDir, savedOrigName)
				origName = uploadName
				sourcePath = origPath
			}
			_ = root.Close()
		}
	} else if origPath == "" && resolvedKind != render.BackgroundKindVideo {
		ext, ok := render.CanonicalBackgroundExt(filepath.Ext(uploadName))
		if !ok {
			ext = ".png"
		}
		savedOrigName := fmt.Sprintf("orig_%s%s", sanitizeBaseName(trackID, "track"), ext)
		if savedPath, saveErr := mixer.CopyFileToDirConfined(tempDir, savedOrigName, sourcePath); saveErr == nil {
			origPath = savedPath
			origName = uploadName
			sourcePath = origPath
		}
	}
	normStyle := string(render.NormalizeLocalLoopStyle(spec.EffectStyle))
	beatReactive := spec.FollowTrackBeat != nil && *spec.FollowTrackBeat

	runWork := func(ctx context.Context, onProgress loopgen.ProgressFunc) (loopGenerateResponseDTO, int, error) {
		destName := fmt.Sprintf("loop_%s.mp4", sanitizeBaseName(trackID, "track"))
		res, genErr := s.runMixerLoopGenerate(ctx, spec, sourcePath, uploadName, tr.Path, tempDir, destName, onProgress)
		if genErr != nil {
			code := http.StatusBadGateway
			if strings.Contains(genErr.Error(), "exceeds confirmed spend limit") || strings.Contains(genErr.Error(), "unsupported loop provider") {
				code = http.StatusBadRequest
			}
			return loopGenerateResponseDTO{}, code, genErr
		}
		destPath := res.OutputPath
		if destPath == "" {
			return loopGenerateResponseDTO{}, http.StatusInternalServerError, errors.New("attach loop to track: empty output path")
		}

		layerMode, lmErr := render.ValidateTrackLayerMode(render.TrackLayerMode(spec.LayerMode))
		if lmErr != nil || layerMode == render.LayerBackdrop {
			layerMode = render.LayerFullscreen
		}
		effBPM := spec.TrackBPM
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
		nextMedia.beatReactive = beatReactive
		nextMedia.trackBPM = effBPM
		nextMedia.motionSubtlety = spec.MotionSubtlety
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
			BeatReactive:   beatReactive,
			TrackBPM:       effBPM,
			MotionSubtlety: spec.MotionSubtlety,
			EffectStyle:    normStyle,
		}, http.StatusOK, nil
	}

	if r.URL.Query().Get("async") == "1" {
		if cleanupUpload && uploadedTempPath == sourcePath {
			origRunWork := runWork
			tmpBase := filepath.Base(uploadedTempPath)
			runWork = func(ctx context.Context, onProgress loopgen.ProgressFunc) (loopGenerateResponseDTO, int, error) {
				defer removeTempFileInDir(tempDir, tmpBase)
				return origRunWork(ctx, onProgress)
			}
			if s.launchAsyncLoopJob(w, runWork) {
				cleanupUpload = false
			}
			return
		}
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
	spec, uploadedTempPath, uploadName, status, err := parseLoopGeneratePayload(w, r, tempDir, s.cfg.MaxUploadBytes)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	asyncStarted := false
	defer func() {
		if !asyncStarted && uploadedTempPath != "" {
			removeTempFileInDir(tempDir, filepath.Base(uploadedTempPath))
		}
	}()
	if loopgen.IsPaidProvider(spec.ProviderID) && !localAllowed {
		writeError(w, http.StatusForbidden, "paid cloud AI loop providers (gemini/fal) are restricted to loopback sessions (ADR-0002); use local ($0.00) on LAN")
		return
	}
	if uploadedTempPath == "" {
		writeError(w, http.StatusBadRequest, "upload a reference image or video to animate Layer 0 Mix Backdrop")
		return
	}

	normStyle := string(render.NormalizeLocalLoopStyle(spec.EffectStyle))
	beatReactive := spec.FollowTrackBeat != nil && *spec.FollowTrackBeat
	tmpBase := filepath.Base(uploadedTempPath)

	runWork := func(ctx context.Context, onProgress loopgen.ProgressFunc) (loopGenerateResponseDTO, int, error) {
		defer removeTempFileInDir(tempDir, tmpBase)
		destName := "backdrop_loop.mp4"
		res, genErr := s.runMixerLoopGenerate(ctx, spec, uploadedTempPath, uploadName, "", tempDir, destName, onProgress)
		if genErr != nil {
			code := http.StatusBadGateway
			if strings.Contains(genErr.Error(), "exceeds confirmed spend limit") || strings.Contains(genErr.Error(), "unsupported loop provider") {
				code = http.StatusBadRequest
			}
			return loopGenerateResponseDTO{}, code, genErr
		}
		destPath := res.OutputPath
		if destPath == "" {
			return loopGenerateResponseDTO{}, http.StatusInternalServerError, errors.New("stage backdrop loop: empty output path")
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
			BeatReactive:   beatReactive,
			TrackBPM:       spec.TrackBPM,
			MotionSubtlety: spec.MotionSubtlety,
			EffectStyle:    normStyle,
		}, http.StatusOK, nil
	}

	if r.URL.Query().Get("async") == "1" {
		asyncStarted = s.launchAsyncLoopJob(w, runWork)
		return
	}
	respDTO, code, err := runWork(r.Context(), nil)
	if err != nil {
		writeError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, respDTO)
}

func (s *Server) launchAsyncLoopJob(w http.ResponseWriter, fn func(context.Context, loopgen.ProgressFunc) (loopGenerateResponseDTO, int, error)) bool {
	jobID, err := mixjob.NewOpaqueID("loop")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return false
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
	return true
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
	spec mixer.LoopSpec,
	srcPath, srcName, audioPath, workDir, destName string,
	onProgress loopgen.ProgressFunc,
) (mixer.LoopResult, error) {
	if spec.FollowTrackBeat == nil {
		fb := false
		spec.FollowTrackBeat = &fb
	}
	return mixer.GenerateLoop(ctx, mixer.LoopRequest{
		LoopSpec:   spec,
		AudioPath:  audioPath,
		SourcePath: srcPath,
		SourceName: srcName,
		OutputDir:  workDir,
		OutputPath: destName,
	}, mixer.LoopOptions{
		WorkDir:             workDir,
		CacheDir:            s.cfg.LoopCacheDir,
		ProvidersConfigPath: s.cfg.ProvidersConfigPath,
		GOOS:                s.cfg.GOOS,
		Executor:            s.cfg.Executor,
	}, onProgress)
}

func isNonEmptyFileInDir(dir, targetPath string) bool {
	f, err := openFileInDir(dir, targetPath)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	return err == nil && !info.IsDir() && info.Size() > 0
}

func isNonEmptyLocalFile(safePath string) bool {
	// #nosec G304 G703 -- safePath is pre-validated via s.resolveAllowedPath and confined via os.OpenRoot.
	root, err := os.OpenRoot(filepath.Dir(safePath))
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(filepath.Base(safePath))
	return err == nil && !info.IsDir() && info.Size() > 0
}

func removeTempFileInDir(dir, baseName string) {
	if strings.TrimSpace(dir) == "" || !isValidSingleFolderName(baseName) {
		return
	}
	// #nosec G304 G703 -- dir is the server-owned session temp workspace and baseName is a single validated segment.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	_ = root.Remove(baseName)
}
