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
	"github.com/GCherry/ytmix/internal/render"
)

type loopRequestDTO struct {
	ProviderID        string  `json:"providerId"`
	ModelID           string  `json:"modelId"`
	Prompt            string  `json:"prompt"`
	MotionPreset      string  `json:"motionPreset"`
	MotionSubtlety    int     `json:"motionSubtlety"`
	DurationSec       float64 `json:"durationSec"`
	Resolution        string  `json:"resolution"`
	LockStartEndFrame *bool   `json:"lockStartEndFrame"`
	AutoSeamPolish    *bool   `json:"autoSeamPolish"`
	SeamOverlapSec    float64 `json:"seamOverlapSec"`
	FollowTrackBeat   bool    `json:"followTrackBeat"`
	TrackBPM          float64 `json:"trackBpm"`
	LayerMode         string  `json:"layerMode"`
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
	Target      string  `json:"target"` // "track" | "backdrop"
	TrackID     string  `json:"trackId,omitempty"`
	ProviderID  string  `json:"providerId"`
	ModelID     string  `json:"modelId"`
	DurationSec float64 `json:"durationSec"`
	CostUSD     float64 `json:"costUsd"`
	FromCache   bool    `json:"fromCache"`
	PreviewURL  string  `json:"previewUrl"`
	MediaName   string  `json:"mediaName"`
	MediaKind   string  `json:"mediaKind"`
	LayerMode   string  `json:"layerMode,omitempty"`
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
	est := estimateLoopCost(req)
	writeJSON(w, http.StatusOK, est)
}

func estimateLoopCost(req loopRequestDTO) loopgen.CostEstimate {
	dur := loopgen.ClampDurationSec(req.DurationSec)
	res := loopgen.NormalizeResolution(req.Resolution)
	providerID := strings.ToLower(strings.TrimSpace(req.ProviderID))
	if providerID == "" || providerID == "local" {
		return loopgen.CostEstimate{
			ProviderID:   "local",
			ModelID:      "ytmix-local-beat-motion",
			DurationSec:  dur,
			Resolution:   res,
			EstimatedUSD: 0,
			Currency:     "USD",
			Summary:      fmt.Sprintf("$0.00 (Local Beat-Motion %.1fs @ %s)", dur, res),
		}
	}
	genReq := loopgen.GenerateRequest{
		ProviderID:  providerID,
		ModelID:     req.ModelID,
		DurationSec: dur,
		Resolution:  res,
	}
	switch providerID {
	case loopgen.GeminiProviderID:
		return loopgen.NewGeminiOmniProvider().EstimateCost(genReq)
	case loopgen.FalProviderID:
		return loopgen.NewFalQueueProvider().EstimateCost(genReq)
	default:
		return loopgen.CostEstimate{
			ProviderID:   providerID,
			ModelID:      req.ModelID,
			DurationSec:  dur,
			Resolution:   res,
			EstimatedUSD: 0,
			Currency:     "USD",
			Summary:      "Unknown provider",
		}
	}
}

func parseLoopGeneratePayload(r *http.Request, maxUploadBytes int64) (loopRequestDTO, []byte, string, error) {
	ct := r.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(ct)
	if mediaType == "multipart/form-data" {
		mr, err := r.MultipartReader()
		if err != nil {
			return loopRequestDTO{}, nil, "", fmt.Errorf("read multipart loop request: %w", err)
		}
		var dto loopRequestDTO
		var fileData []byte
		var fileName string
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return loopRequestDTO{}, nil, "", fmt.Errorf("read multipart part: %w", err)
			}
			name := part.FormName()
			switch name {
			case "options":
				raw, readErr := io.ReadAll(io.LimitReader(part, 256<<10))
				_ = part.Close()
				if readErr != nil {
					return loopRequestDTO{}, nil, "", readErr
				}
				if len(strings.TrimSpace(string(raw))) > 0 {
					if err := json.Unmarshal(raw, &dto); err != nil {
						return loopRequestDTO{}, nil, "", fmt.Errorf("invalid options JSON: %w", err)
					}
				}
			case "file":
				data, readErr := io.ReadAll(io.LimitReader(part, maxUploadBytes+1))
				_ = part.Close()
				if readErr != nil {
					return loopRequestDTO{}, nil, "", readErr
				}
				if int64(len(data)) > maxUploadBytes {
					return loopRequestDTO{}, nil, "", fmt.Errorf("uploaded reference media exceeds %d bytes", maxUploadBytes)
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
				case "resolution":
					dto.Resolution = val
				case "layerMode":
					dto.LayerMode = val
				case "followTrackBeat":
					dto.FollowTrackBeat = strings.EqualFold(val, "true")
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
				}
			}
		}
		return dto, fileData, fileName, nil
	}

	var dto loopRequestDTO
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&dto); err != nil {
		return loopRequestDTO{}, nil, "", errors.New("invalid JSON loop request")
	}
	return dto, nil, "", nil
}

func (s *Server) handleTrackLoopGenerate(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	sessionID := r.PathValue("sessionId")
	trackID := r.PathValue("trackId")
	tempDir, err := s.store.ensureSessionTempDir(sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	dto, uploadBytes, uploadName, err := parseLoopGeneratePayload(r, s.cfg.MaxUploadBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// If no reference file was uploaded in this request, fall back to the Track's existing visual/art.
	if len(uploadBytes) == 0 {
		if _, media, _, _, mediaErr := s.store.getSessionTrackMedia(sessionID, trackID); mediaErr == nil {
			srcPath := firstNonEmptyString(media.filePath, media.sidecarPath, media.extractedArtPath)
			if srcPath != "" {
				if data, readErr := readFileSafe(srcPath); readErr == nil && len(data) > 0 {
					uploadBytes = data
					uploadName = filepath.Base(srcPath)
				}
			}
		}
	}
	if len(uploadBytes) == 0 {
		writeError(w, http.StatusBadRequest, "upload a reference image or video (or attach cover art) to animate a loop")
		return
	}

	loopPath, res, err := s.executeLoopGeneration(r.Context(), dto, uploadBytes, uploadName, tempDir)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	// Copy generated loop into session tempDir and attach as Track Visual.
	destName := fmt.Sprintf("loop_%s.mp4", sanitizeBaseName(trackID, "track"))
	destPath, err := copyIntoDirConfined(tempDir, destName, loopPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("attach loop to track: %v", err))
		return
	}
	layerMode, err := render.ValidateTrackLayerMode(render.TrackLayerMode(dto.LayerMode))
	if err != nil || layerMode == render.LayerBackdrop {
		layerMode = render.LayerFullscreen
	}
	if _, err := s.store.setSessionTrackMedia(sessionID, trackID, sessionTrackMedia{
		source:      "upload",
		filePath:    destPath,
		mediaKind:   render.BackgroundKindVideo,
		mediaName:   destName,
		mediaFPS:    render.DefaultLoopFPS,
		mediaWidth:  1920,
		mediaHeight: 1080,
		layerMode:   layerMode,
		layerPinned: true,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("save track loop override: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, loopGenerateResponseDTO{
		Target:      "track",
		TrackID:     trackID,
		ProviderID:  res.ProviderID,
		ModelID:     res.ModelID,
		DurationSec: res.DurationSec,
		CostUSD:     res.CostUSD,
		FromCache:   res.FromCache,
		PreviewURL:  fmt.Sprintf("/api/sessions/%s/tracks/%s/media", sessionID, trackID),
		MediaName:   destName,
		MediaKind:   string(render.BackgroundKindVideo),
		LayerMode:   string(layerMode),
	})
}

func (s *Server) handleBackdropLoopGenerate(w http.ResponseWriter, r *http.Request) {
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
	dto, uploadBytes, uploadName, err := parseLoopGeneratePayload(r, s.cfg.MaxUploadBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(uploadBytes) == 0 {
		writeError(w, http.StatusBadRequest, "upload a reference image or video to animate Layer 0 Mix Backdrop")
		return
	}

	loopPath, res, err := s.executeLoopGeneration(r.Context(), dto, uploadBytes, uploadName, tempDir)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	destName := "backdrop_loop.mp4"
	if _, err := copyIntoDirConfined(tempDir, destName, loopPath); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("stage backdrop loop: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, loopGenerateResponseDTO{
		Target:      "backdrop",
		ProviderID:  res.ProviderID,
		ModelID:     res.ModelID,
		DurationSec: res.DurationSec,
		CostUSD:     res.CostUSD,
		FromCache:   res.FromCache,
		PreviewURL:  fmt.Sprintf("/api/sessions/%s/backdrop/loop", sessionID),
		MediaName:   destName,
		MediaKind:   string(render.BackgroundKindVideo),
	})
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

func (s *Server) executeLoopGeneration(ctx context.Context, dto loopRequestDTO, srcBytes []byte, srcName, workDir string) (string, loopgen.GenerateResult, error) {
	providerID := strings.ToLower(strings.TrimSpace(dto.ProviderID))
	if providerID == "" {
		providerID = "local"
	}
	dur := loopgen.ClampDurationSec(dto.DurationSec)
	if dto.FollowTrackBeat && dto.TrackBPM > 0 && dto.DurationSec <= 0 {
		_, dur = render.SnapLoopDuration(dto.TrackBPM, render.MinLoopDurationSec, render.MaxLoopDurationSec)
	}
	lockStartEnd := true
	if dto.LockStartEndFrame != nil {
		lockStartEnd = *dto.LockStartEndFrame
	}
	autoSeam := true
	if dto.AutoSeamPolish != nil {
		autoSeam = *dto.AutoSeamPolish
	}
	overlapSec := dto.SeamOverlapSec
	if autoSeam && overlapSec <= 0 {
		overlapSec = render.DefaultLoopOverlapSec
	}
	if !autoSeam {
		overlapSec = 0
	}

	kind, _, _ := render.ClassifyBackground(srcName)
	var imgBytes, refVidBytes []byte
	if kind == render.BackgroundKindVideo {
		refVidBytes = srcBytes
	} else {
		imgBytes = srcBytes
	}

	genReq := loopgen.GenerateRequest{
		ProviderID:        providerID,
		ModelID:           dto.ModelID,
		Prompt:            dto.Prompt,
		MotionPreset:      loopgen.NormalizeMotionPreset(loopgen.MotionPreset(dto.MotionPreset), dto.MotionSubtlety),
		MotionSubtlety:    dto.MotionSubtlety,
		DurationSec:       dur,
		Resolution:        loopgen.NormalizeResolution(dto.Resolution),
		LockStartEndFrame: lockStartEnd,
		AutoSeamPolish:    autoSeam,
		SeamOverlapSec:    overlapSec,
		FollowTrackBeat:   dto.FollowTrackBeat,
		TrackBPM:          dto.TrackBPM,
		SourceImageBytes:  imgBytes,
		RefVideoBytes:     refVidBytes,
	}

	cache, err := loopgen.NewCache(s.cfg.LoopCacheDir)
	if err != nil {
		return "", loopgen.GenerateResult{}, err
	}
	cacheKey := loopgen.ComputeCacheKey(genReq, imgBytes, refVidBytes)
	if cachedPath, meta, ok := cache.Lookup(cacheKey); ok {
		return cachedPath, loopgen.GenerateResult{
			ProviderID:  meta.ProviderID,
			ModelID:     meta.ModelID,
			DurationSec: meta.DurationSec,
			CostUSD:     0,
			CacheKey:    cacheKey,
			FromCache:   true,
		}, nil
	}

	// Stage source file inside a fresh temp directory for FFmpeg processing.
	stageDir, err := os.MkdirTemp(workDir, "loopgen-*")
	if err != nil {
		return "", loopgen.GenerateResult{}, fmt.Errorf("create loop staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	ext, ok := render.CanonicalBackgroundExt(filepath.Ext(srcName))
	if !ok {
		ext = ".png"
	}
	stageRoot, err := os.OpenRoot(stageDir)
	if err != nil {
		return "", loopgen.GenerateResult{}, fmt.Errorf("open loop staging dir: %w", err)
	}
	defer func() { _ = stageRoot.Close() }()

	stagedName := "source" + ext
	if err := stageRoot.WriteFile(stagedName, srcBytes, 0o600); err != nil {
		return "", loopgen.GenerateResult{}, fmt.Errorf("stage loop source: %w", err)
	}
	stagedSrc := filepath.Join(stageDir, stagedName)
	stagedOut := filepath.Join(stageDir, "normalized_loop.mp4")

	var res loopgen.GenerateResult
	switch providerID {
	case "local":
		if kind == render.BackgroundKindVideo {
			if err := render.NormalizeLoop(ctx, render.LoopNormalizeOptions{
				InputPath:         stagedSrc,
				OutputPath:        stagedOut,
				ClipDurationSec:   dur,
				OverlapSec:        overlapSec,
				TargetDurationSec: dur,
				GOOS:              s.cfg.GOOS,
				Runner:            s.cfg.Runner,
			}); err != nil {
				return "", loopgen.GenerateResult{}, err
			}
		} else {
			if err := render.GenerateLocalAnimatedLoop(ctx, render.LocalAnimateLoopOptions{
				InputPath:       stagedSrc,
				OutputPath:      stagedOut,
				DurationSec:     dur,
				MotionSubtlety:  dto.MotionSubtlety,
				FollowTrackBeat: dto.FollowTrackBeat,
				TrackBPM:        dto.TrackBPM,
				GOOS:            s.cfg.GOOS,
				Runner:          s.cfg.Runner,
			}); err != nil {
				return "", loopgen.GenerateResult{}, err
			}
		}
		res = loopgen.GenerateResult{
			ProviderID:  "local",
			ModelID:     "ytmix-local-beat-motion",
			DurationSec: dur,
			CostUSD:     0,
			CacheKey:    cacheKey,
		}

	case loopgen.GeminiProviderID, loopgen.FalProviderID:
		keys, _ := loopgen.ResolveProviderKeys(s.cfg.ProvidersConfigPath)
		var prov loopgen.Provider
		if providerID == loopgen.GeminiProviderID {
			genReq.APIKey = keys.GeminiAPIKey
			prov = loopgen.NewGeminiOmniProvider()
		} else {
			genReq.APIKey = keys.FalKey
			prov = loopgen.NewFalQueueProvider()
		}
		genRes, err := prov.Generate(ctx, genReq, nil)
		if err != nil {
			return "", loopgen.GenerateResult{}, err
		}
		rawOut := filepath.Join(stageDir, "provider_raw.mp4")
		if err := os.WriteFile(rawOut, genRes.VideoBytes, 0o600); err != nil {
			return "", loopgen.GenerateResult{}, fmt.Errorf("write raw provider loop: %w", err)
		}
		if err := render.NormalizeLoop(ctx, render.LoopNormalizeOptions{
			InputPath:         rawOut,
			OutputPath:        stagedOut,
			ClipDurationSec:   dur,
			DropTerminalFrame: lockStartEnd,
			OverlapSec:        overlapSec,
			TargetDurationSec: dur,
			GOOS:              s.cfg.GOOS,
			Runner:            s.cfg.Runner,
		}); err != nil {
			return "", loopgen.GenerateResult{}, err
		}
		res = genRes
		res.CacheKey = cacheKey

	default:
		return "", loopgen.GenerateResult{}, fmt.Errorf("unsupported loop provider %q", providerID)
	}

	mp4Bytes, err := readFileSafe(stagedOut)
	if err != nil {
		return "", loopgen.GenerateResult{}, fmt.Errorf("read normalized loop: %w", err)
	}
	cachedPath, err := cache.Store(cacheKey, mp4Bytes, loopgen.CacheMetadata{
		CacheKey:    cacheKey,
		ProviderID:  res.ProviderID,
		ModelID:     res.ModelID,
		Prompt:      dto.Prompt,
		DurationSec: res.DurationSec,
		Resolution:  genReq.Resolution,
		CostUSD:     res.CostUSD,
	})
	if err != nil {
		return "", loopgen.GenerateResult{}, err
	}
	return cachedPath, res, nil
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

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
