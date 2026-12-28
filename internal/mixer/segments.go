package mixer

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/GCherry/ytmix/internal/probe"
	"github.com/GCherry/ytmix/internal/render"
	"github.com/GCherry/ytmix/internal/subtitle"
)

func matchTrackIndex(fileRef string, tracks []Track) (int, error) {
	trimmed := strings.TrimSpace(fileRef)
	if trimmed == "" {
		return -1, errors.New("track file reference is empty")
	}
	cleaned := filepath.Clean(trimmed)

	for i, tr := range tracks {
		if filepath.Clean(tr.Path) == cleaned {
			return i, nil
		}
	}

	var exactMatches []int
	targetBase := filepath.Base(cleaned)
	for i, tr := range tracks {
		if tr.FileName == trimmed || filepath.Base(tr.Path) == targetBase || tr.FileName == targetBase {
			exactMatches = append(exactMatches, i)
		}
	}
	if len(exactMatches) == 1 {
		return exactMatches[0], nil
	}
	if len(exactMatches) > 1 {
		return -1, fmt.Errorf("ambiguous track reference %q matched %d tracks", fileRef, len(exactMatches))
	}

	var foldMatches []int
	for i, tr := range tracks {
		if strings.EqualFold(tr.FileName, trimmed) || strings.EqualFold(filepath.Base(tr.Path), targetBase) || strings.EqualFold(tr.FileName, targetBase) {
			foldMatches = append(foldMatches, i)
		}
	}
	if len(foldMatches) == 1 {
		return foldMatches[0], nil
	}
	if len(foldMatches) > 1 {
		return -1, fmt.Errorf("ambiguous track reference %q matched %d tracks", fileRef, len(foldMatches))
	}
	return -1, fmt.Errorf("unknown track %q not found in Mix", fileRef)
}

// DecodeImageDimensions reads image width and height from r, returning (0, 0) on error.
func DecodeImageDimensions(r io.Reader) (int, int) {
	if r == nil {
		return 0, 0
	}
	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// ResolveAutoTrackLayerModeFromReader resolves auto Layer 1 framing from an open Track Visual reader.
func ResolveAutoTrackLayerModeFromReader(r io.Reader, kind render.BackgroundKind) render.TrackLayerMode {
	if kind != render.BackgroundKindImage || r == nil {
		return render.LayerFullscreen
	}
	w, h := DecodeImageDimensions(r)
	return render.ResolveAutoTrackLayerMode(false, w, h)
}

func decodeImageDimensions(path string) (int, int) {
	cleanPath := filepath.Clean(path)
	base := filepath.Base(cleanPath)
	if base == "." || base == string(filepath.Separator) {
		return 0, 0
	}
	// #nosec G703 -- path comes from validated Track Visual/override input; os.OpenRoot confines Open to base.
	root, err := os.OpenRoot(filepath.Dir(cleanPath))
	if err != nil {
		return 0, 0
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(base)
	if err != nil {
		return 0, 0
	}
	defer func() { _ = f.Close() }()
	return DecodeImageDimensions(f)
}

func effectiveTrackLayout(cfg Config, manifest TrackMediaManifest) (TrackMediaLayout, error) {
	cliLayout, err := ValidateTrackMediaLayout(cfg.TrackMediaLayout)
	if err != nil {
		return "", err
	}
	if (strings.TrimSpace(cfg.TrackMediaLayout) == "" || cliLayout == TrackMediaLayoutAuto) && strings.TrimSpace(manifest.Layout) != "" {
		return ValidateTrackMediaLayout(manifest.Layout)
	}
	return cliLayout, nil
}

func effectiveTrackTransition(cfg Config, manifest TrackMediaManifest) (render.TrackTransition, error) {
	cliTr, err := render.ValidateTrackTransition(render.TrackTransition(cfg.TrackTransition))
	if err != nil {
		return "", err
	}
	if (strings.TrimSpace(cfg.TrackTransition) == "" || cliTr == render.TransitionCut) && strings.TrimSpace(manifest.Transition) != "" {
		return render.ValidateTrackTransition(render.TrackTransition(manifest.Transition))
	}
	return cliTr, nil
}

// ResolveSegmentsOptions configures MixPlan.ResolveSegments across CLI, Studio UI, and Estimator callers.
type ResolveSegmentsOptions struct {
	TempDir              string
	ArtProbed            bool
	SkipFileCheck        bool
	DisableAutoDiscovery bool
	Runner               CommandRunner
}

// ResolvedTrackSegments holds resolved Layer 0, per-Track render segments, estimator inputs, and transition.
type ResolvedTrackSegments struct {
	Layer0     render.Layer0Spec
	Segments   []render.TrackSegmentSpec
	Estimates  []render.SegmentEstimateInput
	Transition render.TrackTransition
}

// ResolveSegments resolves Layer 0 and per-Track visual segments for p while reusing any
// manifest retained on p.Manifest (zero disk re-reads after BuildPlan).
func (p MixPlan) ResolveSegments(ctx context.Context, tracks []Track, opts ResolveSegmentsOptions) (ResolvedTrackSegments, error) {
	return resolveTrackSegmentsWithPlan(ctx, p, tracks, opts)
}

// ResolveTrackSegments resolves Layer 0 and per-Track visual segments according to precedence:
// (1) explicit TrackOverrides / manifest entry, (2) sidecar media when auto-discovery is active,
// (3) embedded ID3 attached_pic (extracted into tempDir when non-empty), and (4) LayerBackdrop (L0 Only).
func ResolveTrackSegments(ctx context.Context, cfg Config, tracks []Track, tempDir string, runner CommandRunner) (render.Layer0Spec, []render.TrackSegmentSpec, error) {
	res, err := (MixPlan{Config: cfg}).ResolveSegments(ctx, tracks, ResolveSegmentsOptions{
		TempDir: tempDir,
		Runner:  runner,
	})
	return res.Layer0, res.Segments, err
}

func resolveTrackSegmentsWithPlan(
	ctx context.Context,
	plan MixPlan,
	tracks []Track,
	opts ResolveSegmentsOptions,
) (ResolvedTrackSegments, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ResolvedTrackSegments{}, err
	}
	if len(tracks) == 0 {
		return ResolvedTrackSegments{}, errors.New("at least one .mp3 Track is required")
	}

	cfg := plan.Config
	tempDir := opts.TempDir
	artProbed := opts.ArtProbed
	runner := opts.Runner

	var manifest TrackMediaManifest
	if plan.Manifest != nil {
		manifest = *plan.Manifest
		cfg = applyManifestLayer0(cfg, manifest.Layer0)
	} else if isManifestPath(cfg.TrackMedia) {
		var err error
		manifest, err = ParseTrackMediaManifest(cfg.TrackMedia)
		if err != nil {
			return ResolvedTrackSegments{}, err
		}
		cfg = applyManifestLayer0(cfg, manifest.Layer0)
	}

	layer0, err := buildLayer0SpecFromConfig(cfg)
	if err != nil {
		return ResolvedTrackSegments{}, err
	}
	if !opts.SkipFileCheck && layer0.Mode == render.Layer0Media {
		if err := ValidateBackgroundFile(layer0.BGPath); err != nil {
			return ResolvedTrackSegments{}, err
		}
	}
	layer0.BeatReactive = cfg.BeatReactive
	layer0.MotionSubtlety = cfg.MotionSubtlety
	if cfg.BeatReactive && tempDir != "" && len(tracks) > 0 && isExecRunners(runner, nil) {
		if bpmRes, bpmErr := render.DetectTrackBPM(ctx, tracks[0].Path, nil); bpmErr == nil && bpmRes.HighConfidence {
			layer0.TrackBPM = bpmRes.BPM
		}
	}
	if cfg.AnimateLoops && tempDir != "" && layer0.Mode == render.Layer0Media && layer0.BGKind == render.BackgroundKindImage && strings.TrimSpace(layer0.BGPath) != "" {
		audioForL0 := ""
		if len(tracks) > 0 {
			audioForL0 = tracks[0].Path
		}
		loopRes, animErr := animateStaticVisualForConfig(ctx, cfg, layer0.BGPath, audioForL0, layer0.TrackBPM, string(render.LayerFullscreen), tempDir, runner)
		if animErr != nil {
			return ResolvedTrackSegments{}, fmt.Errorf("animate Layer 0 Mix Backdrop: %w", animErr)
		}
		layer0.BGPath = loopRes.CachedPath
		layer0.BGKind = render.BackgroundKindVideo
	}

	layout, err := effectiveTrackLayout(cfg, manifest)
	if err != nil {
		return ResolvedTrackSegments{}, err
	}
	transition, err := effectiveTrackTransition(cfg, manifest)
	if err != nil {
		return ResolvedTrackSegments{}, err
	}

	overridesByIdx := make(map[int]TrackMediaOverride, len(manifest.Tracks)+len(cfg.TrackOverrides))
	for _, entry := range manifest.Tracks {
		idx, err := matchTrackIndex(entry.File, tracks)
		if err != nil {
			return ResolvedTrackSegments{}, fmt.Errorf("track media manifest: %w", err)
		}
		ov, err := entry.ToOverride(idx, cfg.VisualizerResolution)
		if err != nil {
			return ResolvedTrackSegments{}, fmt.Errorf("track media manifest: %w", err)
		}
		overridesByIdx[idx] = ov
	}

	for _, ov := range cfg.TrackOverrides {
		idx := ov.TrackIndex
		if strings.TrimSpace(ov.TrackFile) != "" {
			matched, err := matchTrackIndex(ov.TrackFile, tracks)
			if err != nil {
				return ResolvedTrackSegments{}, fmt.Errorf("track override: %w", err)
			}
			idx = matched
		} else if idx < 0 || idx >= len(tracks) {
			return ResolvedTrackSegments{}, fmt.Errorf("track override index %d out of range [0, %d)", idx, len(tracks))
		}
		if ov.LayerMode != "" {
			normMode, err := render.ValidateTrackLayerMode(ov.LayerMode)
			if err != nil {
				return ResolvedTrackSegments{}, err
			}
			ov.LayerMode = normMode
		}
		ov.TrackIndex = idx
		overridesByIdx[idx] = ov
	}

	autoDiscover := !opts.DisableAutoDiscovery && (strings.EqualFold(strings.TrimSpace(cfg.TrackMedia), string(TrackMediaAuto)) || manifest.Auto)
	sched := subtitle.BuildChapterSchedule(toChapterTracks(tracks), cfg.Crossfade)

	segments := make([]render.TrackSegmentSpec, len(tracks))
	estInputs := make([]render.SegmentEstimateInput, len(tracks))

	for i, tr := range tracks {
		var slotDur float64
		if i < len(tracks)-1 {
			slotDur = sched.Starts[i+1] - sched.Starts[i]
		} else {
			slotDur = tr.Duration
		}
		if math.IsNaN(slotDur) || math.IsInf(slotDur, 0) || slotDur <= 0 {
			return ResolvedTrackSegments{}, fmt.Errorf("track %d (%s) computed slot duration must be > 0 (got %v)", i+1, tr.FileName, slotDur)
		}

		var (
			mediaPath     string
			mediaKind     render.BackgroundKind
			layerMode     render.TrackLayerMode
			overrideMode  render.TrackLayerMode
			segViz        *render.VisualizerConfig
			segTransition render.TrackTransition
			isEmbeddedID3 bool
			mediaW        int
			mediaH        int
			mediaFPS      float64
		)

		ov, hasOv := overridesByIdx[i]
		if hasOv {
			if ov.Visualizer != nil {
				normViz, err := render.ValidateVisualizerConfig(*ov.Visualizer)
				if err != nil {
					return ResolvedTrackSegments{}, fmt.Errorf("track %d (%s) visualizer: %w", i+1, tr.FileName, err)
				}
				segViz = &normViz
			}
			if strings.TrimSpace(string(ov.Transition)) != "" {
				normTr, err := render.ValidateTrackTransition(ov.Transition)
				if err != nil {
					return ResolvedTrackSegments{}, fmt.Errorf("track %d (%s) transition: %w", i+1, tr.FileName, err)
				}
				segTransition = normTr
			}
			if ov.ExplicitEmpty || ov.LayerMode == render.LayerBackdrop {
				layerMode = render.LayerBackdrop
			} else if ov.UseEmbeddedArt {
				if !tr.HasEmbeddedArt && strings.TrimSpace(ov.MediaPath) == "" {
					return ResolvedTrackSegments{}, fmt.Errorf("track %d (%s) has no embedded ID3 art", i+1, tr.FileName)
				}
				isEmbeddedID3 = true
				mediaKind = render.BackgroundKindImage
				mediaW = tr.EmbeddedArtWidth
				mediaH = tr.EmbeddedArtHeight
				if ov.MediaWidth > 0 {
					mediaW = ov.MediaWidth
				}
				if ov.MediaHeight > 0 {
					mediaH = ov.MediaHeight
				}
				if strings.TrimSpace(ov.MediaPath) != "" {
					mediaPath = strings.TrimSpace(ov.MediaPath)
					if !opts.SkipFileCheck {
						if err := ValidateBackgroundFile(mediaPath); err != nil {
							return ResolvedTrackSegments{}, fmt.Errorf("track %d (%s): %w", i+1, tr.FileName, err)
						}
					}
				} else if tempDir != "" {
					artOut := filepath.Join(tempDir, fmt.Sprintf("art_%d.jpg", i))
					if err := probe.ExtractEmbeddedArt(ctx, tr.Path, artOut, runner); err != nil {
						return ResolvedTrackSegments{}, err
					}
					mediaPath = artOut
				}
				overrideMode = ov.LayerMode
			} else if strings.TrimSpace(ov.MediaPath) != "" {
				mediaPath = strings.TrimSpace(ov.MediaPath)
				if !opts.SkipFileCheck {
					if err := ValidateBackgroundFile(mediaPath); err != nil {
						return ResolvedTrackSegments{}, fmt.Errorf("track %d (%s): %w", i+1, tr.FileName, err)
					}
				}
				if ov.MediaKind != "" {
					mediaKind = ov.MediaKind
				} else {
					k, _, err := render.ClassifyBackground(mediaPath)
					if err != nil {
						return ResolvedTrackSegments{}, fmt.Errorf("track %d (%s): %w", i+1, tr.FileName, err)
					}
					mediaKind = k
				}
				if ov.MediaWidth > 0 {
					mediaW = ov.MediaWidth
				}
				if ov.MediaHeight > 0 {
					mediaH = ov.MediaHeight
				}
				if ov.MediaFPS > 0 {
					mediaFPS = ov.MediaFPS
				}
				overrideMode = ov.LayerMode
			} else {
				overrideMode = ov.LayerMode
			}
		}

		if segViz == nil && layerMode != render.LayerBackdrop && !isEmbeddedID3 && mediaPath == "" && autoDiscover {
			if sidecarPath, sidecarKind, ok := probe.DiscoverSidecarMedia(tr.Path); ok {
				mediaPath = sidecarPath
				mediaKind = render.BackgroundKind(sidecarKind)
			} else {
				hasArt := tr.HasEmbeddedArt
				artW := tr.EmbeddedArtWidth
				artH := tr.EmbeddedArtHeight
				if !hasArt && !artProbed && runner != nil {
					art, err := probe.ProbeEmbeddedArt(ctx, tr.Path, runner)
					if err != nil {
						return ResolvedTrackSegments{}, err
					}
					hasArt = art.HasArt
					artW = art.Width
					artH = art.Height
				}
				if hasArt {
					isEmbeddedID3 = true
					mediaKind = render.BackgroundKindImage
					mediaW = artW
					mediaH = artH
					if tempDir != "" {
						artOut := filepath.Join(tempDir, fmt.Sprintf("art_%d.jpg", i))
						if err := probe.ExtractEmbeddedArt(ctx, tr.Path, artOut, runner); err != nil {
							return ResolvedTrackSegments{}, err
						}
						mediaPath = artOut
					}
				}
			}
		}

		if layerMode == "" {
			if segViz != nil && mediaPath == "" {
				layerMode = render.LayerBackdrop
			} else if mediaPath == "" && !isEmbeddedID3 {
				if overrideMode == render.LayerFullscreen || overrideMode == render.LayerArtCard {
					return ResolvedTrackSegments{}, fmt.Errorf("track %d (%s) requires visual media for layer mode %q", i+1, tr.FileName, overrideMode)
				}
				layerMode = render.LayerBackdrop
			} else {
				needsProbe := (mediaKind == render.BackgroundKindVideo && (mediaFPS <= 0 || mediaW <= 0 || mediaH <= 0)) ||
					(overrideMode == "" && layout == TrackMediaLayoutAuto && !isEmbeddedID3 && (mediaW <= 0 || mediaH <= 0))
				if mediaPath != "" && runner != nil && needsProbe {
					if meta, err := probe.ProbeBackgroundVisual(ctx, mediaPath, runner); err == nil {
						if meta.Width > 0 {
							mediaW = meta.Width
						}
						if meta.Height > 0 {
							mediaH = meta.Height
						}
						if meta.FPS > 0 {
							mediaFPS = meta.FPS
						}
					}
				}
				if (mediaW <= 0 || mediaH <= 0) && mediaPath != "" && mediaKind == render.BackgroundKindImage && overrideMode == "" && layout == TrackMediaLayoutAuto && !isEmbeddedID3 {
					mediaW, mediaH = decodeImageDimensions(mediaPath)
				}

				switch {
				case overrideMode != "":
					layerMode = overrideMode
				case layout == TrackMediaLayoutFullscreen:
					layerMode = render.LayerFullscreen
				case layout == TrackMediaLayoutCard:
					layerMode = render.LayerArtCard
				default:
					layerMode = render.ResolveAutoTrackLayerMode(isEmbeddedID3, mediaW, mediaH)
				}
			}
		}

		segOverlayTitles := cfg.OverlayTitles
		segDimTitles := cfg.DimTitles
		segFontName := cfg.FontName
		segTitleDuration := cfg.TitleDuration
		if hasOv {
			if ov.OverlayTitles != nil {
				segOverlayTitles = *ov.OverlayTitles
			}
			if ov.DimTitles != nil {
				segDimTitles = *ov.DimTitles
			}
			if strings.TrimSpace(ov.FontName) != "" {
				segFontName = strings.TrimSpace(ov.FontName)
			}
			if ov.TitleDuration != nil {
				segTitleDuration = *ov.TitleDuration
			}
		}

		effArtCardPos := strings.TrimSpace(cfg.ArtCardPosition)
		effArtCardSize := strings.TrimSpace(cfg.ArtCardSize)
		if hasOv {
			if strings.TrimSpace(ov.ArtCardPosition) != "" {
				effArtCardPos = strings.TrimSpace(ov.ArtCardPosition)
			}
			if strings.TrimSpace(ov.ArtCardSize) != "" {
				effArtCardSize = strings.TrimSpace(ov.ArtCardSize)
			}
		}

		var segASSPath string
		if segOverlayTitles && tempDir != "" {
			segASSPath = filepath.Join(tempDir, fmt.Sprintf("seg_%d.ass", i))
			var topAlign bool
			if segViz != nil {
				topAlign = !strings.EqualFold(strings.TrimSpace(segViz.Preset), "black") &&
					render.VisualizerUsesTopTitleOverlay(segViz.Position, segViz.Size)
			} else {
				topAlign = layer0.Mode == render.Layer0Visualizer &&
					layerMode != render.LayerFullscreen &&
					!strings.EqualFold(strings.TrimSpace(layer0.Visualizer.Preset), "black") &&
					render.VisualizerUsesTopTitleOverlay(layer0.Visualizer.Position, layer0.Visualizer.Size)
			}
			if layerMode == render.LayerArtCard && render.ArtCardUsesTopTitleOverlay(effArtCardPos) {
				topAlign = true
			}
			if err := subtitle.WriteSegmentASSWithOptions(segASSPath, tr.DisplayTitle, slotDur, subtitle.ASSOptions{
				TitleDuration: segTitleDuration,
				FontName:      segFontName,
				DimTitles:     segDimTitles,
				TopAlign:      topAlign,
			}); err != nil {
				return ResolvedTrackSegments{}, err
			}
		}

		beatReactive := cfg.BeatReactive
		trackBPM := 0.0
		motionSubtlety := cfg.MotionSubtlety
		if hasOv {
			if ov.BeatReactive != nil {
				beatReactive = *ov.BeatReactive
			}
			if ov.TrackBPM > 0 {
				trackBPM = ov.TrackBPM
			}
			if ov.MotionSubtlety > 0 {
				motionSubtlety = ov.MotionSubtlety
			}
		}
		if (beatReactive || cfg.AnimateLoops) && trackBPM <= 0 && tempDir != "" && isExecRunners(runner, nil) {
			if bpmRes, bpmErr := render.DetectTrackBPM(ctx, tr.Path, nil); bpmErr == nil && bpmRes.HighConfidence {
				trackBPM = bpmRes.BPM
			}
		}
		if cfg.AnimateLoops && tempDir != "" && layerMode != render.LayerBackdrop && mediaPath != "" && mediaKind == render.BackgroundKindImage {
			loopRes, animErr := animateStaticVisualForConfig(ctx, cfg, mediaPath, tr.Path, trackBPM, string(layerMode), tempDir, runner)
			if animErr != nil {
				return ResolvedTrackSegments{}, fmt.Errorf("animate track %d (%s) visual: %w", i+1, tr.FileName, animErr)
			}
			mediaPath = loopRes.CachedPath
			mediaKind = render.BackgroundKindVideo
			mediaFPS = render.DefaultLoopFPS
			if loopRes.Width > 0 && loopRes.Height > 0 {
				mediaW = loopRes.Width
				mediaH = loopRes.Height
			} else {
				mediaW = 1920
				mediaH = 1080
			}
		}

		segments[i] = render.TrackSegmentSpec{
			Index:           i,
			StartSec:        sched.Starts[i],
			SlotDuration:    slotDur,
			MediaPath:       mediaPath,
			MediaKind:       mediaKind,
			LayerMode:       layerMode,
			ArtCardPosition: effArtCardPos,
			ArtCardSize:     effArtCardSize,
			Visualizer:      segViz,
			Transition:      segTransition,
			SegmentASSPath:  segASSPath,
			OverlayTitles:   segOverlayTitles,
			BeatReactive:    beatReactive,
			TrackBPM:        trackBPM,
			MotionSubtlety:  motionSubtlety,
		}
		hasReactiveViz := false
		if segViz != nil {
			p := strings.ToLower(strings.TrimSpace(segViz.Preset))
			if p == "" {
				p = render.DefaultVisualizerPreset
			}
			hasReactiveViz = p != "black"
		}
		estInputs[i] = render.SegmentEstimateInput{
			SlotDurationSec: slotDur,
			LayerMode:       layerMode,
			MediaKind:       mediaKind,
			OverlayTitles:   segOverlayTitles,
			MediaFPS:        mediaFPS,
			MediaWidth:      mediaW,
			MediaHeight:     mediaH,
			BeatReactive:    beatReactive,
			HasReactiveViz:  hasReactiveViz,
			Visualizer:      segViz,
		}
	}

	return ResolvedTrackSegments{
		Layer0:     layer0,
		Segments:   segments,
		Estimates:  estInputs,
		Transition: transition,
	}, nil
}

func animateStaticVisualForConfig(
	ctx context.Context,
	cfg Config,
	imagePath, audioPath string,
	trackBPM float64,
	layerMode, workDir string,
	runner CommandRunner,
) (LoopResult, error) {
	absPath, err := filepath.Abs(imagePath)
	if err != nil {
		return LoopResult{}, err
	}
	root, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return LoopResult{}, err
	}
	defer func() { _ = root.Close() }()
	imgBytes, err := root.ReadFile(filepath.Base(absPath))
	if err != nil {
		return LoopResult{}, err
	}
	var pipeRunner render.FramePipeRunner
	if runner == nil || isExecRunners(runner, nil) {
		pipeRunner = render.ExecFramePipeRunner
	}
	followBeat := cfg.BeatReactive || trackBPM > 0
	return GenerateLoop(ctx, LoopRequest{
		ProviderID:      cfg.LoopProvider,
		ModelID:         cfg.LoopModel,
		Prompt:          cfg.LoopPrompt,
		LayerMode:       layerMode,
		MotionSubtlety:  cfg.MotionSubtlety,
		DurationSec:     cfg.LoopDuration,
		FollowTrackBeat: &followBeat,
		TrackBPM:        trackBPM,
		AudioPath:       audioPath,
		SourceBytes:     imgBytes,
		SourceName:      filepath.Base(absPath),
		ConfirmCostUSD:  cfg.LoopMaxCostUSD,
	}, LoopOptions{
		WorkDir:             workDir,
		CacheDir:            cfg.LoopCacheDir,
		ProvidersConfigPath: cfg.ProvidersConfigPath,
		GOOS:                runtime.GOOS,
		Runner:              runner,
		FramePipeRunner:     pipeRunner,
	}, nil)
}
