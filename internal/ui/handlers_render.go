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

type renderConfigRequest struct {
	SessionID            string             `json:"sessionId"`
	TrackIDs             []string           `json:"trackIds"`
	AudioDir             string             `json:"audioDir"`
	BGMode               string             `json:"bgMode"`
	Layer0Mode           string             `json:"layer0Mode"`
	BGPath               string             `json:"bgPath"`
	OutDir               string             `json:"outDir"`
	Out                  string             `json:"out"`
	Timestamps           string             `json:"timestamps"`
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
	BeatReactive         bool               `json:"beatReactive"`
	MotionSubtlety       int                `json:"motionSubtlety"`
}

type renderStartResponse struct {
	JobID         string `json:"jobId"`
	RenderingPath string `json:"renderingPath"`
	EventsURL     string `json:"eventsUrl"`
	Segmented     bool   `json:"segmented,omitempty"`
}

func (s *Server) handleRender(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	jobDir, err := os.MkdirTemp("", "ytmix-ui-job-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("create job workspace: %v", err))
		return
	}
	keepJobDir := false
	defer func() {
		if !keepJobDir {
			os.RemoveAll(jobDir)
		}
	}()

	req, uploadedBGPath, statusCode, err := s.parseRenderRequest(w, r, jobDir)
	if err != nil {
		writeError(w, statusCode, err.Error())
		return
	}

	localAllowed := s.localPathsAllowed(r)
	bgMode, err := mixer.ResolveEffectiveBGMode(req.BGMode, req.Layer0Mode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	isBlackMode := bgMode == "black"
	isVisualizerMode := bgMode == "visualizer" || (bgMode == "" && uploadedBGPath == "" && !req.UseBackdropLoop && strings.TrimSpace(req.BGPath) == "" && strings.TrimSpace(req.Visualizer) != "")

	bgPath := uploadedBGPath
	effectiveVisualizer := req.Visualizer
	switch {
	case isBlackMode:
		if bgPath != "" || strings.TrimSpace(req.BGPath) != "" {
			writeError(w, http.StatusBadRequest, "--bg cannot be used with black backdrop mode")
			return
		}
		if strings.TrimSpace(effectiveVisualizer) != "" && !strings.EqualFold(strings.TrimSpace(effectiveVisualizer), "black") {
			writeError(w, http.StatusBadRequest, "black backdrop mode conflicts with non-black visualizer preset")
			return
		}
		bgPath = ""
		effectiveVisualizer = "black"
	case isVisualizerMode:
		if bgPath != "" || strings.TrimSpace(req.BGPath) != "" {
			writeError(w, http.StatusBadRequest, "--bg and --visualizer cannot be used together")
			return
		}
		bgPath = ""
	default:
		if strings.TrimSpace(req.Visualizer) != "" {
			writeError(w, http.StatusBadRequest, "--bg and --visualizer cannot be used together")
			return
		}
		// Wire Layer 0 Mix Backdrop generated seamless loop (session tempDir confined; works on loopback & LAN).
		if req.UseBackdropLoop && strings.TrimSpace(req.SessionID) != "" {
			loopPath, sessTempDir, lpErr := s.store.getSessionBackdropLoop(req.SessionID)
			if lpErr != nil {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("backdrop loop unavailable: %v", lpErr))
				return
			}
			f, openErr := openFileInDir(sessTempDir, loopPath)
			if openErr != nil {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("backdrop loop unavailable: %v", openErr))
				return
			}
			_ = f.Close()
			if err := copyFileToDir(loopPath, jobDir, "backdrop_loop.mp4"); err != nil {
				writeError(w, http.StatusInternalServerError, fmt.Sprintf("stage backdrop loop for render: %v", err))
				return
			}
			bgPath = filepath.Join(jobDir, "backdrop_loop.mp4")
		}
		if bgPath == "" {
			if bgMode == "upload" {
				writeError(w, http.StatusBadRequest, "upload a Background Visual file or switch to Auto Visualizer")
				return
			}
			if !localAllowed {
				writeError(w, http.StatusForbidden, "local Background Visual paths are disabled on non-loopback or --host 0.0.0.0 sessions; upload a Background Visual file or use Auto Visualizer")
				return
			}
			rawBG := strings.TrimSpace(req.BGPath)
			if rawBG == "" {
				writeError(w, http.StatusBadRequest, "Background Visual path (--bg) is required in Local Path mode")
				return
			}
			if _, ok := render.CanonicalBackgroundExt(filepath.Ext(rawBG)); !ok {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported Background Visual extension %q", filepath.Ext(rawBG)))
				return
			}
			safeBG, err := s.resolveAllowedPath(rawBG, true)
			if err != nil {
				writeError(w, http.StatusForbidden, err.Error())
				return
			}
			bgPath = safeBG
		}
	}

	var safeAudioDir string
	if localAllowed && strings.TrimSpace(req.AudioDir) != "" {
		safeAudioDir, err = s.resolveAllowedPath(req.AudioDir, true)
		if err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
	}

	var (
		tracks    []mixer.Track
		sessMedia []sessionTrackMedia
		tempDir   string
	)
	if strings.TrimSpace(req.SessionID) != "" {
		tracks, sessMedia, _, tempDir, err = s.store.resolveTracksWithMedia(req.SessionID, req.TrackIDs)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else if localAllowed && safeAudioDir != "" {
		if resolveIsSegmented(req.Segmented, req.TrackOverrides, nil) {
			tracks, err = probe.ProbeTracksWithArt(r.Context(), safeAudioDir, req.Shuffle, nil, render.CommandFunc(s.cfg.Executor))
		} else {
			tracks, err = probe.ProbeTracks(r.Context(), safeAudioDir, req.Shuffle, nil, render.CommandFunc(s.cfg.Executor))
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		writeError(w, http.StatusBadRequest, "sessionId and trackIds are required (probe Tracks first)")
		return
	}

	isSegmented := resolveIsSegmented(req.Segmented, req.TrackOverrides, sessMedia)
	var (
		trackMediaMode string
		trackOverrides []mixer.TrackMediaOverride
	)
	if isSegmented {
		if strings.TrimSpace(req.SessionID) == "" && len(req.TrackOverrides) > 0 {
			writeError(w, http.StatusBadRequest, "sessionId is required when trackOverrides are specified")
			return
		}
		if strings.TrimSpace(req.SessionID) != "" {
			trackMediaMode = string(mixer.TrackMediaOff)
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
				true,
			)
			if err != nil {
				writeError(w, ovStatus, err.Error())
				return
			}
		} else {
			trackMediaMode = string(mixer.TrackMediaAuto)
		}
	}

	outName := sanitizeBaseName(req.Out, s.cfg.Out)
	tsName := sanitizeBaseName(req.Timestamps, s.cfg.Timestamps)
	outPath := filepath.Join(jobDir, "mix.mp4")
	tsPath := filepath.Join(jobDir, "timestamps.txt")
	if localAllowed {
		var safeOutDir string
		if trimmedOutDir := strings.TrimSpace(req.OutDir); trimmedOutDir != "" {
			resolvedDir, err := s.resolveAllowedPath(trimmedOutDir, false)
			if err != nil {
				writeError(w, http.StatusForbidden, err.Error())
				return
			}
			safeOutDir = resolvedDir
		}

		safeOut, status, err := s.resolveRenderOutputTarget(safeOutDir, req.Out, s.cfg.Out)
		if err != nil {
			writeError(w, status, err.Error())
			return
		}
		safeTS, status, err := s.resolveRenderOutputTarget(safeOutDir, req.Timestamps, s.cfg.Timestamps)
		if err != nil {
			writeError(w, status, err.Error())
			return
		}
		outPath = safeOut
		tsPath = safeTS
		outName = sanitizeBaseName(outPath, s.cfg.Out)
		tsName = sanitizeBaseName(tsPath, s.cfg.Timestamps)
	}

	plan, err := mixer.BuildPlan(mixer.PlanInput{
		Config: mixer.Config{
			AudioDir:             safeAudioDir,
			BG:                   bgPath,
			Out:                  outPath,
			Timestamps:           tsPath,
			Crossfade:            req.Crossfade,
			Normalize:            req.Normalize,
			OverlayTitles:        req.OverlayTitles,
			TitleDuration:        req.TitleDuration,
			FontName:             req.FontName,
			Shuffle:              req.Shuffle,
			Visualizer:           effectiveVisualizer,
			VisualizerTheme:      req.VisualizerTheme,
			VisualizerPrimary:    req.VisualizerPrimary,
			VisualizerSecondary:  req.VisualizerSecondary,
			VisualizerBG:         req.VisualizerBG,
			VisualizerResolution: req.VisualizerResolution,
			VisualizerPosition:   req.VisualizerPosition,
			VisualizerSize:       req.VisualizerSize,
			DimTitles:            req.DimTitles,
			TrackMedia:           trackMediaMode,
			TrackMediaLayout:     req.TrackMediaLayout,
			ArtCardPosition:      strings.TrimSpace(req.ArtCardPosition),
			ArtCardSize:          strings.TrimSpace(req.ArtCardSize),
			TrackTransition:      req.TrackTransition,
			TrackOverrides:       trackOverrides,
			Segmented:            isSegmented,
			BeatReactive:         req.BeatReactive,
			MotionSubtlety:       req.MotionSubtlety,
		},
		BGMode:                bgMode,
		Layer0Mode:            req.Layer0Mode,
		VisualizerGlow:        req.VisualizerGlow,
		DefaultVisualizerGlow: true,
		VisualizerBrightness:  req.VisualizerBrightness,
		FadeToBlackMinutes:    &req.FadeToBlackMinutes,
		Segmented:             &isSegmented,
		LookPath:              s.cfg.LookPath,
		PrepareOutputs:        false,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pathKind := plan.Path
	if pathKind == render.PathD {
		if err := plan.ValidateVisualizerFilters(r.Context(), s.cfg.Executor, s.detectFilters(r.Context())); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if localAllowed {
		preparedCfg, err := mixer.PrepareOutputTargets(plan.Config)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		plan.Config = preparedCfg
		plan.OutPath = preparedCfg.Out
		plan.TimestampsPath = preparedCfg.Timestamps
		plan.OutputsPrepared = true
	}

	jobID, err := mixjob.NewOpaqueID("job")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_, err = s.renderJobs.Start(mixjob.StartSpec{
		ID:                       jobID,
		SessionID:                req.SessionID,
		WorkspaceDir:             jobDir,
		OutName:                  outName,
		TimestampsName:           tsName,
		PreserveCollidingOutputs: true,
		Plan:                     plan,
		Tracks:                   tracks,
		UseExplicitTracks:        true,
		TrackCount:               len(tracks),
	})
	if err != nil {
		switch {
		case errors.Is(err, mixjob.ErrBusy):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, mixjob.ErrClosed):
			writeError(w, http.StatusServiceUnavailable, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("start render job: %v", err))
		}
		return
	}
	keepJobDir = true

	writeJSON(w, http.StatusAccepted, renderStartResponse{
		JobID:         jobID,
		RenderingPath: string(pathKind),
		EventsURL:     fmt.Sprintf("/api/render/%s/events", jobID),
		Segmented:     plan.Segmented,
	})
}

func hasSessionMediaOverrides(media []sessionTrackMedia) bool {
	for _, tm := range media {
		if tm.source == "upload" || tm.source == "local" || tm.explicitEmpty || tm.layerPinned {
			return true
		}
	}
	return false
}

func resolveIsSegmented(segmented *bool, overrides []trackOverrideDTO, sessMedia []sessionTrackMedia) bool {
	if segmented != nil {
		if !*segmented && len(overrides) == 0 {
			return false
		}
		return *segmented || len(overrides) > 0
	}
	return len(overrides) > 0 || hasSessionMediaOverrides(sessMedia)
}

func validateOverrideSource(raw string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch norm {
	case "", "upload", "local", "sidecar", "id3", "inherit", "backdrop", "auto", "visualizer":
		return norm, nil
	default:
		return "", fmt.Errorf("unsupported track override source %q", raw)
	}
}

func indexTrackOverrides(trackIDs []string, overrides []trackOverrideDTO) (map[string]trackOverrideDTO, error) {
	if len(overrides) == 0 {
		return nil, nil
	}
	validIDs := make(map[string]struct{}, len(trackIDs))
	for _, id := range trackIDs {
		validIDs[id] = struct{}{}
	}
	byID := make(map[string]trackOverrideDTO, len(overrides))
	for _, ov := range overrides {
		tid := strings.TrimSpace(ov.TrackID)
		if tid == "" {
			return nil, errors.New("trackOverrides[].trackId is required")
		}
		if len(trackIDs) > 0 {
			if _, ok := validIDs[tid]; !ok {
				return nil, fmt.Errorf("unknown trackId %q in trackOverrides", tid)
			}
		}
		if _, err := validateOverrideSource(ov.Source); err != nil {
			return nil, err
		}
		if strings.TrimSpace(ov.LayerMode) != "" {
			if _, err := render.ValidateTrackLayerMode(render.TrackLayerMode(ov.LayerMode)); err != nil {
				return nil, err
			}
		}
		if ov.Visualizer != nil {
			if _, err := ov.Visualizer.ToVisualizerConfig(""); err != nil {
				return nil, fmt.Errorf("track %q visualizer: %w", tid, err)
			}
		}
		if strings.TrimSpace(ov.Transition) != "" {
			if _, err := render.ValidateTrackTransition(render.TrackTransition(ov.Transition)); err != nil {
				return nil, fmt.Errorf("track %q transition: %w", tid, err)
			}
		}
		if ov.TitleDuration != nil && *ov.TitleDuration < 0 {
			return nil, fmt.Errorf("track %q titleDuration must be >= 0 (got %d)", tid, *ov.TitleDuration)
		}
		if math.IsNaN(ov.TrackBPM) || math.IsInf(ov.TrackBPM, 0) || ov.TrackBPM < 0 {
			return nil, fmt.Errorf("track %q trackBpm must be finite and >= 0 (got %v)", tid, ov.TrackBPM)
		}
		if ov.MotionSubtlety < 0 || ov.MotionSubtlety > 100 {
			return nil, fmt.Errorf("track %q motionSubtlety must be between 0 and 100 (got %d)", tid, ov.MotionSubtlety)
		}
		byID[tid] = ov
	}
	return byID, nil
}

func resolveTrackSourceAndLayer(
	tm sessionTrackMedia,
	ov trackOverrideDTO,
	hasOv bool,
) (effSource string, effLayer render.TrackLayerMode, err error) {
	if tm.layerPinned {
		effLayer = tm.layerMode
	}
	if hasOv && strings.TrimSpace(ov.LayerMode) != "" {
		effLayer, err = render.ValidateTrackLayerMode(render.TrackLayerMode(ov.LayerMode))
		if err != nil {
			return "", "", err
		}
	}
	effSource = tm.source
	if effSource == "" {
		effSource = "inherit"
	}
	if hasOv && strings.TrimSpace(ov.Source) != "" {
		effSource, err = validateOverrideSource(ov.Source)
		if err != nil {
			return "", "", err
		}
	}
	return effSource, effLayer, nil
}

// buildUITrackOverrides enforces ADR-0002 HTTP-intake confinement (allowedRoots, session tempDir,
// and non-loopback 403 checks) and converts UI session media + DTO overrides into canonical
// mixer.TrackMediaOverride values consumed by MixPlan.ResolveSegments.
func (s *Server) buildUITrackOverrides(
	ctx context.Context,
	sessionID string,
	trackIDs []string,
	tracks []mixer.Track,
	sessMedia []sessionTrackMedia,
	tempDir string,
	overrides []trackOverrideDTO,
	localAllowed bool,
	forRender bool,
) ([]mixer.TrackMediaOverride, int, error) {
	byID, err := indexTrackOverrides(trackIDs, overrides)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}

	out := make([]mixer.TrackMediaOverride, len(tracks))
	for i, tr := range tracks {
		var tid string
		if i < len(trackIDs) {
			tid = trackIDs[i]
		}
		var tm sessionTrackMedia
		if i < len(sessMedia) {
			tm = sessMedia[i]
		}
		ov, hasOv := byID[tid]
		effSource, effLayer, err := resolveTrackSourceAndLayer(tm, ov, hasOv)
		if err != nil {
			return nil, http.StatusBadRequest, err
		}

		isExplicitEmpty := effSource != "visualizer" && (effLayer == render.LayerBackdrop ||
			effSource == "backdrop" ||
			(tm.explicitEmpty && (!hasOv || (strings.TrimSpace(ov.Source) == "" && strings.TrimSpace(ov.LayerMode) == ""))))

		var segTransition render.TrackTransition
		if hasOv && strings.TrimSpace(ov.Transition) != "" {
			segTransition, err = render.ValidateTrackTransition(render.TrackTransition(ov.Transition))
			if err != nil {
				return nil, http.StatusBadRequest, err
			}
		}

		var beatReactive *bool
		if hasOv && ov.BeatReactive != nil {
			v := *ov.BeatReactive
			beatReactive = &v
		} else if tm.beatReactive {
			v := true
			beatReactive = &v
		}
		trackBPM := tm.trackBPM
		if hasOv && ov.TrackBPM > 0 {
			trackBPM = ov.TrackBPM
		}
		motionSubtlety := tm.motionSubtlety
		if hasOv && ov.MotionSubtlety > 0 {
			motionSubtlety = ov.MotionSubtlety
		}

		res := mixer.TrackMediaOverride{
			TrackIndex:      i,
			LayerMode:       effLayer,
			ArtCardPosition: strings.TrimSpace(ov.ArtCardPosition),
			ArtCardSize:     strings.TrimSpace(ov.ArtCardSize),
			OverlayTitles:   ov.OverlayTitles,
			DimTitles:       ov.DimTitles,
			FontName:        strings.TrimSpace(ov.FontName),
			TitleDuration:   ov.TitleDuration,
			Transition:      segTransition,
			BeatReactive:    beatReactive,
			TrackBPM:        trackBPM,
			MotionSubtlety:  motionSubtlety,
		}

		switch {
		case effSource == "visualizer":
			if !hasOv || ov.Visualizer == nil {
				return nil, http.StatusBadRequest, fmt.Errorf("track %q visualizer config is required when source is visualizer", tr.DisplayTitle)
			}
			segViz, vizErr := ov.Visualizer.ToVisualizerConfig("")
			if vizErr != nil {
				return nil, http.StatusBadRequest, vizErr
			}
			res.Visualizer = segViz
			res.LayerMode = render.LayerBackdrop
		case isExplicitEmpty:
			res.LayerMode = render.LayerBackdrop
			res.ExplicitEmpty = true
		case effSource == "upload":
			if tm.source != "upload" || tm.filePath == "" || (forRender && tempDir == "") {
				return nil, http.StatusBadRequest, fmt.Errorf("track %q has no uploaded visual media", tr.DisplayTitle)
			}
			if forRender {
				f, openErr := openFileInDir(tempDir, tm.filePath)
				if openErr != nil {
					return nil, http.StatusBadRequest, fmt.Errorf("track %q uploaded visual unavailable: %w", tr.DisplayTitle, openErr)
				}
				_ = f.Close()
			}
			res.MediaKind = tm.mediaKind
			res.MediaPath = tm.filePath
			res.MediaWidth = tm.mediaWidth
			res.MediaHeight = tm.mediaHeight
			res.MediaFPS = tm.mediaFPS
		case effSource == "local":
			if !localAllowed {
				return nil, http.StatusForbidden, errors.New("local Track media is disabled on non-loopback or --host 0.0.0.0 sessions")
			}
			if tm.source != "local" || tm.filePath == "" {
				return nil, http.StatusBadRequest, fmt.Errorf("track %q has no local visual media", tr.DisplayTitle)
			}
			res.MediaKind = tm.mediaKind
			res.MediaPath = tm.filePath
			res.MediaWidth = tm.mediaWidth
			res.MediaHeight = tm.mediaHeight
			res.MediaFPS = tm.mediaFPS
		case effSource == "sidecar":
			if !localAllowed {
				return nil, http.StatusForbidden, errors.New("local sidecar media is disabled on non-loopback or --host 0.0.0.0 sessions")
			}
			if tm.sidecarPath == "" {
				return nil, http.StatusBadRequest, fmt.Errorf("track %q has no sidecar media", tr.DisplayTitle)
			}
			res.MediaKind = tm.sidecarKind
			res.MediaPath = tm.sidecarPath
			res.MediaWidth = tm.sidecarWidth
			res.MediaHeight = tm.sidecarHeight
			res.MediaFPS = tm.sidecarFPS
		case effSource == "id3":
			if !tr.HasEmbeddedArt {
				return nil, http.StatusBadRequest, fmt.Errorf("track %q has no embedded ID3 art", tr.DisplayTitle)
			}
			res.UseEmbeddedArt = true
			res.MediaKind = render.BackgroundKindImage
			res.MediaWidth = tr.EmbeddedArtWidth
			res.MediaHeight = tr.EmbeddedArtHeight
			if forRender {
				_, artPath, extractErr := s.ensureSessionTrackExtractedArt(ctx, sessionID, tid, tr, tm)
				if extractErr != nil {
					return nil, http.StatusInternalServerError, fmt.Errorf("extract embedded ID3 art for %q: %w", tr.DisplayTitle, extractErr)
				}
				res.MediaPath = artPath
			}
		default:
			if tm.defaultMediaSource == "sidecar" && tm.sidecarPath != "" && localAllowed {
				res.MediaKind = tm.sidecarKind
				res.MediaPath = tm.sidecarPath
				res.MediaWidth = tm.sidecarWidth
				res.MediaHeight = tm.sidecarHeight
				res.MediaFPS = tm.sidecarFPS
			} else if tm.defaultMediaSource == "id3" && tr.HasEmbeddedArt {
				res.UseEmbeddedArt = true
				res.MediaKind = render.BackgroundKindImage
				res.MediaWidth = tr.EmbeddedArtWidth
				res.MediaHeight = tr.EmbeddedArtHeight
			} else {
				if effLayer == render.LayerFullscreen || effLayer == render.LayerArtCard {
					return nil, http.StatusBadRequest, fmt.Errorf("track %q requires visual media for layer mode %q", tr.DisplayTitle, effLayer)
				}
				res.LayerMode = render.LayerBackdrop
				res.ExplicitEmpty = true
			}
		}

		out[i] = res
	}
	return out, http.StatusOK, nil
}

func (s *Server) parseRenderRequest(w http.ResponseWriter, r *http.Request, jobDir string) (renderConfigRequest, string, int, error) {
	var req renderConfigRequest
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "multipart/form-data") {
		if !strings.HasPrefix(ct, "application/json") {
			return req, "", http.StatusUnsupportedMediaType, errors.New("Content-Type must be multipart/form-data or application/json")
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			return req, "", http.StatusBadRequest, fmt.Errorf("invalid JSON body: %w", err)
		}
		return req, "", http.StatusOK, nil
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		return req, "", http.StatusBadRequest, fmt.Errorf("invalid multipart request: %w", err)
	}

	var bgPath string
	var hasConfig bool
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
			return req, "", status, fmt.Errorf("read render multipart stream: %w", err)
		}

		switch part.FormName() {
		case "config":
			raw, err := io.ReadAll(io.LimitReader(part, 1<<20))
			_ = part.Close()
			if err != nil {
				return req, "", http.StatusBadRequest, fmt.Errorf("read config field: %w", err)
			}
			if err := json.Unmarshal(raw, &req); err != nil {
				return req, "", http.StatusBadRequest, fmt.Errorf("invalid config JSON: %w", err)
			}
			hasConfig = true
		case "bg":
			safeName := sanitizeBaseName(part.FileName(), "upload.bin")
			literalExt, ok := render.CanonicalBackgroundExt(filepath.Ext(safeName))
			if !ok {
				_ = part.Close()
				return req, "", http.StatusBadRequest, fmt.Errorf("unsupported Background Visual extension %q (supported: .jpg, .jpeg, .png, .webp, .mp4, .mov, .gif)", filepath.Ext(safeName))
			}
			dstName := "bg_upload" + literalExt
			dstPath := filepath.Join(jobDir, dstName)
			_, err := saveUploadedPartInDir(jobDir, dstName, part, s.cfg.MaxUploadBytes)
			_ = part.Close()
			if err != nil {
				status := http.StatusBadRequest
				if isPayloadTooLarge(err) {
					status = http.StatusRequestEntityTooLarge
				}
				return req, "", status, fmt.Errorf("save uploaded Background Visual: %w", err)
			}
			bgPath = dstPath
		default:
			_ = part.Close()
		}
	}

	if !hasConfig {
		return req, "", http.StatusBadRequest, errors.New("missing multipart config JSON field")
	}
	return req, bgPath, http.StatusOK, nil
}

func marshalSSEEvent(name string, payload any) sseEvent {
	raw, err := json.Marshal(payload)
	if err != nil {
		raw = []byte(`{}`)
	}
	return sseEvent{name: name, data: string(raw)}
}

func (s *Server) formatRenderSSEEvent(job *mixjob.Job, ev mixjob.Event) sseEvent {
	switch ev.Kind {
	case mixjob.EventStep:
		stepPayload := map[string]any{
			"step":     ev.Step,
			"total":    ev.TotalSteps,
			"message":  ev.Message,
			"detail":   ev.Detail,
			"progress": ev.Progress,
		}
		if ev.EstimatedTotalSec > 0 {
			stepPayload["estimatedTotalSec"] = ev.EstimatedTotalSec
			if ev.RemainingSec >= 0 {
				stepPayload["remainingSec"] = math.Round(ev.RemainingSec)
			}
		}
		return marshalSSEEvent("step", stepPayload)
	case mixjob.EventProgress:
		remSec := -1.0
		if ev.EstimatedTotalSec > 0 && ev.RemainingSec >= 0 {
			remSec = math.Round(ev.RemainingSec)
		}
		return marshalSSEEvent("progress", map[string]any{
			"step":              ev.Step,
			"total":             ev.TotalSteps,
			"progress":          ev.Progress,
			"substage":          ev.Substage,
			"outTimeSec":        ev.OutTimeSec,
			"totalDurationSec":  ev.TotalDurationSec,
			"speed":             ev.Speed,
			"remainingSec":      remSec,
			"estimatedTotalSec": ev.EstimatedTotalSec,
		})
	case mixjob.EventLog:
		return marshalSSEEvent("log", map[string]any{"message": ev.Message})
	case mixjob.EventError:
		return marshalSSEEvent("error", map[string]any{
			"jobId":   job.ID(),
			"message": ev.Error,
		})
	case mixjob.EventComplete:
		// Read live post-collision-snapshot paths so late reconnects still see preserved timestampsText.
		curSnap := job.Snapshot()
		var tsText string
		if tsFile, openErr := s.openJobArtifact(curSnap.WorkspaceDir, curSnap.TimestampsPath); openErr == nil {
			if tsBytes, readErr := io.ReadAll(tsFile); readErr == nil {
				tsText = string(tsBytes)
			}
			_ = tsFile.Close()
		}

		var actualSec float64
		if ev.Snapshot.FinishedAt != nil && !ev.Snapshot.StartedAt.IsZero() {
			actualSec = max(0, ev.Snapshot.FinishedAt.Sub(ev.Snapshot.StartedAt).Seconds())
		} else if !ev.Snapshot.StartedAt.IsZero() {
			actualSec = max(0, time.Since(ev.Snapshot.StartedAt).Seconds())
		}

		return marshalSSEEvent("complete", map[string]any{
			"jobId":          curSnap.ID,
			"renderingPath":  curSnap.RenderingPath,
			"timestampsText": tsText,
			"outputUrl":      fmt.Sprintf("/api/render/%s/output", curSnap.ID),
			"timestampsUrl":  fmt.Sprintf("/api/render/%s/timestamps", curSnap.ID),
			"outputName":     curSnap.OutName,
			"timestampsName": curSnap.TimestampsName,
			"estimatedSec":   curSnap.EstimatedTotalSec,
			"actualSec":      actualSec,
		})
	default:
		return sseEvent{name: string(ev.Kind), data: `{}`}
	}
}

func streamSSEEvents[T any](
	w http.ResponseWriter,
	r *http.Request,
	source interface {
		Subscribe() ([]T, <-chan T, bool, func())
	},
	toSSE func(T) sseEvent,
) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	history, ch, done, unsubscribe := source.Subscribe()
	defer unsubscribe()

	for _, item := range history {
		if r.Context().Err() != nil {
			return
		}
		if err := writeSSEEvent(w, toSSE(item)); err != nil {
			return
		}
	}
	if r.Context().Err() != nil {
		return
	}
	flusher.Flush()
	if done {
		return
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case item, open := <-ch:
			if !open {
				return
			}
			ev := toSSE(item)
			if err := writeSSEEvent(w, ev); err != nil {
				return
			}
			flusher.Flush()
			if evName := sanitizeSSEEventName(ev.name); evName == "complete" || evName == "error" {
				return
			}
		}
	}
}

func (s *Server) handleRenderEvents(w http.ResponseWriter, r *http.Request) {
	if err := requireSameOrigin(r); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	jobID := r.PathValue("id")
	job, ok := s.renderJobs.Get(jobID)
	if !ok {
		writeError(w, http.StatusNotFound, "render job not found")
		return
	}

	streamSSEEvents(w, r, job, func(ev mixjob.Event) sseEvent {
		return s.formatRenderSSEEvent(job, ev)
	})
}

func (s *Server) handleRenderOutput(w http.ResponseWriter, r *http.Request) {
	s.serveJobArtifact(w, r, true)
}

func (s *Server) handleRenderTimestamps(w http.ResponseWriter, r *http.Request) {
	s.serveJobArtifact(w, r, false)
}

func (s *Server) serveJobArtifact(w http.ResponseWriter, r *http.Request, isOutput bool) {
	snap, ok := s.renderJobs.Snapshot(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "render job not found")
		return
	}

	if snap.Status == mixjob.StatusRunning {
		writeError(w, http.StatusConflict, "render job is still in progress")
		return
	}
	if snap.Status == mixjob.StatusFailed || snap.Status == mixjob.StatusCancelled {
		writeError(w, http.StatusConflict, fmt.Sprintf("render job failed: %s", snap.Error))
		return
	}

	filePath := snap.TimestampsPath
	fileName := snap.TimestampsName
	contentType := "text/plain; charset=utf-8"
	if isOutput {
		filePath = snap.OutPath
		fileName = snap.OutName
		contentType = "video/mp4"
	}

	f, err := s.openJobArtifact(snap.WorkspaceDir, filePath)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("artifact not available: %v", err))
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("stat artifact: %v", err))
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitizeHeaderFilename(fileName)))
	http.ServeContent(w, r, fileName, info.ModTime(), f)
}

func (s *Server) openJobArtifact(workspaceDir, filePath string) (*os.File, error) {
	if workspaceDir != "" && isPathWithinRoot(workspaceDir, filePath) {
		return openFileInDir(workspaceDir, filePath)
	}
	f, _, _, err := s.openAllowedFile(filePath)
	return f, err
}

func sanitizeSSEEventName(name string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(name)
}

func writeSSEEvent(w io.Writer, ev sseEvent) error {
	if _, err := fmt.Fprintf(w, "event: %s\n", sanitizeSSEEventName(ev.name)); err != nil {
		return err
	}
	data := strings.ReplaceAll(ev.data, "\r\n", "\n")
	data = strings.ReplaceAll(data, "\r", "\n")
	for line := range strings.SplitSeq(data, "\n") {
		if _, err := fmt.Fprintf(w, "data: %s\n", line); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}
