// Track management, health bootstrap, Stage preview, Go-backed CLI/manifest hydration, and render SSE.
import {
  $,
  IMAGE_EXTS,
  PRESETS,
  PRESET_THUMBS,
  RESOLUTIONS,
  THEMES,
  VIDEO_EXTS,
  CATEGORY_DEFS,
  VIZ_PAGE_SIZE,
  activeBgName,
  appendLog,
  baseName,
  canSaveToLanFolder,
  computeSchedule,
  detectRenderingPath,
  effectiveMixArtCardPosition,
  effectiveMixArtCardSize,
  effectiveThemePayload,
  effectiveTrackArtCardPosition,
  effectiveTrackArtCardSize,
  effectiveTrackVisualizerSize,
  effectiveVisualizerSize,
  ensureTrackOverrides,
  extOf,
  filteredPresets,
  formatDurationHuman,
  formatTime,
  getEffectiveStageVisualizer,
  getPreset,
  getResolution,
  getTheme,
  hasTrackOverlayOverride,
  isCustomTheme,
  minVisualizerPctForRes,
  normalizeFilename,
  normalizeHexInput,
  resolveStageArtCardRect,
  resolveStageTopTitleOverlay,
  setBackgroundExts,
  setPresetsCatalog,
  setResolutionsCatalog,
  setThemesCatalog,
  state,
  syncVizPageToSelection,
} from "./state.js";
import {
  clearFadePreview,
  playSelectedTrackAudition,
  resetStageBuffers,
  setAuditionBarRenderer,
  startStageLoop,
  stopAudition,
  stopStageLoop,
} from "./canvas_presets.js";
import {
  formatCSSFontFamily,
  getSoundCLISpec,
  playCompletionSound,
  soundPrefs,
  unlockSoundAudioContext,
} from "./sound_fonts.js";

export async function loadHealth() {
  try {
    const res = await fetch("/api/health");
    const data = await res.json();
    state.health = data;

    if (data.supportedBackgroundExts) {
      setBackgroundExts(data.supportedBackgroundExts.video, data.supportedBackgroundExts.image);
      const bgInput = $("bg-file-input");
      if (bgInput) {
        bgInput.accept = [...IMAGE_EXTS, ...VIDEO_EXTS].join(",");
      }
    }

    if (Array.isArray(data.visualizers) && data.visualizers.length > 0) {
      const prevMap = new Map(PRESETS.map((p) => [p.id, p]));
      setPresetsCatalog(data.visualizers.map((v) => {
        const fallback = prevMap.get(v.id) || {};
        return {
          id: v.id,
          name: v.name || fallback.name || v.id,
          filter: v.filter || fallback.filter || "",
          category: v.category || fallback.category || "spectrum",
          description: v.description || fallback.description || "",
          isDark: typeof v.isDark === "boolean" ? v.isDark : Boolean(fallback.isDark),
          available: typeof v.available === "boolean" ? v.available : true,
        };
      }));
      const current = getPreset(state.visualizer);
      if (current && !current.available) {
        const firstReady = PRESETS.find((p) => p.available);
        if (firstReady) {
          state.visualizer = firstReady.id;
          syncVizPageToSelection();
        }
      }
    }

    if (Array.isArray(data.visualizerThemes) && data.visualizerThemes.length > 0) {
      setThemesCatalog(data.visualizerThemes.map((t) => ({
        id: t.id,
        name: t.name,
        bg: t.bg,
        primary: t.primary,
        secondary: t.secondary,
        glow: t.glow,
      })));
    }

    if (Array.isArray(data.visualizerResolutions) && data.visualizerResolutions.length > 0) {
      setResolutionsCatalog(data.visualizerResolutions.map((r) => ({
        id: r.id,
        name: r.name,
        width: r.width,
        height: r.height,
        description: r.description,
      })));
    }

    const ok = data.ffmpeg && data.ffprobe;
    $("health-dot").className = "health-dot " + (ok ? "is-ok" : "is-bad");
    $("health-text").textContent = ok
      ? `${data.encoder} · ${data.goos}`
      : `Missing: ${!data.ffmpeg ? "ffmpeg " : ""}${!data.ffprobe ? "ffprobe" : ""}`.trim();

    if (!ok) {
      const banner = $("health-banner");
      banner.textContent = "ffmpeg and ffprobe must be installed and available on PATH before probing or rendering.";
      banner.hidden = false;
    }

    if (data.defaults) {
      if (data.defaults.audioDir) {
        $("audio-dir-input").value = data.defaults.audioDir;
      }
      if (data.defaults.bg && data.localPathsAllowed) {
        $("bg-path-input").value = data.defaults.bg;
        setBgMode("local");
      }
      if (data.defaults.outDir && data.localPathsAllowed) {
        $("out-dir-input").value = data.defaults.outDir;
      }
      if (data.defaults.out) {
        $("out-path-input").value = data.defaults.out;
      }
      if (data.defaults.timestamps) {
        $("timestamps-path-input").value = data.defaults.timestamps;
      }
    }

    if (!data.localPathsAllowed) {
      $("tracks-mode-local").disabled = true;
      $("bg-mode-local").disabled = true;
      $("tracks-mode-local").title = "Disabled on LAN / --host 0.0.0.0 sessions";
      $("bg-mode-local").title = "Disabled on LAN / --host 0.0.0.0 sessions";
      $("out-dir-row").hidden = true;
      $("out-dir-input").disabled = true;
      $("browse-out-dir-btn").disabled = true;
      $("browse-audio-dir-btn").hidden = true;
      $("browse-audio-dir-btn").disabled = true;
      $("browse-bg-path-btn").hidden = true;
      $("browse-bg-path-btn").disabled = true;
      $("lan-output-note").hidden = false;
      setTracksMode("upload");
      if (state.bgMode === "local") {
        setBgMode("upload");
      }
    } else {
      $("out-dir-row").hidden = false;
      $("out-dir-input").disabled = false;
      $("browse-out-dir-btn").disabled = false;
      $("browse-audio-dir-btn").hidden = false;
      $("browse-audio-dir-btn").disabled = false;
      $("browse-bg-path-btn").hidden = false;
      $("browse-bg-path-btn").disabled = false;
      $("lan-output-note").hidden = true;
    }
    renderAll();
  } catch (err) {
    $("health-dot").className = "health-dot is-bad";
    $("health-text").textContent = "Server unreachable";
  }
}

export function setTracksMode(mode) {
  state.tracksMode = mode;
  const isUpload = mode === "upload";
  $("tracks-mode-upload").classList.toggle("is-active", isUpload);
  $("tracks-mode-local").classList.toggle("is-active", !isUpload);
  $("tracks-mode-upload").setAttribute("aria-selected", String(isUpload));
  $("tracks-mode-local").setAttribute("aria-selected", String(!isUpload));
  $("tracks-upload-pane").hidden = !isUpload;
  $("tracks-local-pane").hidden = isUpload;
}

export function setBgMode(mode) {
  if (mode !== "upload" && mode !== "local" && mode !== "visualizer" && mode !== "black") return;
  state.bgMode = mode;
  ["upload", "local", "visualizer", "black"].forEach((m) => {
    const btn = $(`bg-mode-${m}`);
    const active = mode === m;
    if (btn) {
      btn.classList.toggle("is-active", active);
      btn.setAttribute("aria-selected", String(active));
    }
  });
  $("bg-upload-pane").hidden = mode !== "upload";
  $("bg-local-pane").hidden = mode !== "local";
  $("bg-visualizer-pane").hidden = mode !== "visualizer";
  if ($("bg-black-pane")) $("bg-black-pane").hidden = mode !== "black";
  if (mode === "visualizer") {
    resetStageBuffers();
    startStageLoop();
  } else {
    clearFadePreview();
    stopStageLoop();
  }
  renderAll();
}

function mapProbedTrack(t) {
  const defSrc = t.defaultMediaSource || "inherit";
  const defMode = t.defaultLayerMode || "backdrop";
  let mediaName = "";
  let mediaKind = "";
  if (defSrc === "sidecar") {
    mediaName = t.sidecarName || "";
    mediaKind = t.sidecarKind || "";
  } else if (defSrc === "id3") {
    mediaName = "Embedded Cover (ID3)";
    mediaKind = "image";
  }
  return {
    ...t,
    mediaSource: defSrc,
    mediaName,
    mediaKind,
    layerMode: defMode,
    layerModePinned: false,
    explicitEmpty: false,
    previewSrc: t.previewUrl || "",
  };
}

export async function probeUploadedFiles(fileList) {
  const files = Array.from(fileList || []).filter((f) => extOf(f.name) === ".mp3");
  if (files.length === 0) {
    appendLog("Select one or more .mp3 files.");
    return;
  }

  const fd = new FormData();
  for (const f of files) {
    fd.append("tracks", f, f.name);
  }

  const isAppend = Boolean(state.sessionId && state.sessionSource === "upload" && state.tracks.length > 0);
  const endpoint = isAppend
    ? `/api/sessions/${encodeURIComponent(state.sessionId)}/tracks`
    : "/api/probe";

  appendLog(isAppend ? `Probing ${files.length} additional Track(s)…` : `Probing ${files.length} uploaded Track(s)…`);
  try {
    const res = await fetch(endpoint, { method: "POST", body: fd });
    const data = await res.json();
    if (!res.ok) {
      throw new Error(data.error || (isAppend ? "Append failed" : "Probe failed"));
    }
    if (isAppend) {
      const rawTracks = Array.isArray(data.tracks) ? data.tracks : [];
      const appended = rawTracks.map(mapProbedTrack);
      state.tracks.push(...appended);
      state.trackMediaError = "";
      appendLog(`Appended ${appended.length} Track(s) (${state.tracks.length} total).`);
      renderAll();
    } else {
      applyProbeResult(data);
    }
  } catch (err) {
    appendLog(`Probe error: ${err.message}`);
  }
}

export async function probeLocalFolder() {
  const audioDir = $("audio-dir-input").value.trim();
  if (!audioDir) return;
  appendLog(`Probing local folder ${audioDir}…`);
  try {
    const res = await fetch("/api/probe", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ audioDir, shuffle: $("shuffle-toggle").checked }),
    });
    const data = await res.json();
    if (!res.ok) {
      throw new Error(data.error || "Local probe failed");
    }
    applyProbeResult(data);
  } catch (err) {
    appendLog(`Probe error: ${err.message}`);
  }
}

function applyProbeResult(data) {
  stopAudition();
  state.sessionId = data.sessionId || "";
  state.sessionSource = data.source || "";
  const rawTracks = Array.isArray(data.tracks) ? data.tracks : [];
  state.tracks = rawTracks.map(mapProbedTrack);
  if ($("shuffle-toggle").checked && state.tracksMode === "upload") {
    shuffleTracksInPlace();
  }
  state.selectedTrackIdx = 0;
  state.perTrackEnabled = false;
  state.editingTrackId = "";
  state.trackMediaError = "";
  appendLog(`Loaded ${state.tracks.length} Track(s).`);
  renderAll();
}

export function shuffleTracksInPlace() {
  for (let i = state.tracks.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    const tmp = state.tracks[i];
    state.tracks[i] = state.tracks[j];
    state.tracks[j] = tmp;
  }
}

function moveTrack(index, delta) {
  const target = index + delta;
  if (target < 0 || target >= state.tracks.length) return;
  const tmp = state.tracks[index];
  state.tracks[index] = state.tracks[target];
  state.tracks[target] = tmp;
  if (state.selectedTrackIdx === index) {
    state.selectedTrackIdx = target;
  } else if (state.selectedTrackIdx === target) {
    state.selectedTrackIdx = index;
  }
  renderAll();
}

function removeTrack(index) {
  const wasSelected = index === state.selectedTrackIdx;
  state.tracks.splice(index, 1);
  if (state.tracks.length === 0) {
    stopAudition();
    state.selectedTrackIdx = 0;
    state.sessionSource = "";
  } else if (index < state.selectedTrackIdx) {
    state.selectedTrackIdx = Math.max(0, state.selectedTrackIdx - 1);
  } else if (state.selectedTrackIdx >= state.tracks.length) {
    state.selectedTrackIdx = Math.max(0, state.tracks.length - 1);
    if (wasSelected && state.auditioning) {
      playSelectedTrackAudition();
    }
  } else if (wasSelected && state.auditioning) {
    playSelectedTrackAudition();
  }
  renderAll();
}

function probeClientBgMeta(file, objectUrl, ext) {
  if (!file || !objectUrl) return;
  if (IMAGE_EXTS.has(ext) || ext === ".gif") {
    const img = new Image();
    img.onload = () => {
      if (state.bgObjectUrl !== objectUrl) return;
      state.bgMeta = {
        durationSec: 0,
        fps: 0,
        width: img.naturalWidth || 0,
        height: img.naturalHeight || 0,
      };
      scheduleEstimate(true);
    };
    img.src = objectUrl;
    return;
  }
  if (VIDEO_EXTS.has(ext)) {
    const vid = document.createElement("video");
    vid.preload = "metadata";
    vid.muted = true;
    vid.onloadedmetadata = () => {
      if (state.bgObjectUrl !== objectUrl) return;
      state.bgMeta = {
        durationSec: Number.isFinite(vid.duration) && vid.duration > 0 ? vid.duration : 0,
        fps: 0,
        width: vid.videoWidth || 0,
        height: vid.videoHeight || 0,
      };
      vid.removeAttribute("src");
      scheduleEstimate(true);
    };
    vid.onerror = () => {
      vid.removeAttribute("src");
    };
    vid.src = objectUrl;
  }
}

export function handleBgFile(file) {
  if (!file) return;
  const ext = extOf(file.name);
  if (!VIDEO_EXTS.has(ext) && !IMAGE_EXTS.has(ext)) {
    appendLog(`Unsupported Background Visual extension ${ext || "(none)"}.`);
    return;
  }
  if (state.bgObjectUrl) {
    URL.revokeObjectURL(state.bgObjectUrl);
  }
  state.bgFile = file;
  state.bgObjectUrl = URL.createObjectURL(file);
  state.backdropLoopActive = false;
  state.backdropLoopUrl = "";
  state.backdropLoopProvider = "";
  state.backdropLoopModel = "";
  state.bgMeta = null;
  state.estimate = null;
  state.lastEstimateKey = "";
  state.lastResolvedEstimateKey = "";
  $("bg-upload-label").textContent = file.name;
  probeClientBgMeta(file, state.bgObjectUrl, ext);
  renderAll();
}

export function setLeftTab(tab) {
  if (tab !== "tracks" && tab !== "studio") return;
  state.leftTab = tab;
  const isTracks = tab === "tracks";
  const tabTracks = $("left-tab-tracks");
  const tabStudio = $("left-tab-studio");
  if (tabTracks && tabStudio) {
    tabTracks.classList.toggle("is-active", isTracks);
    tabStudio.classList.toggle("is-active", !isTracks);
    tabTracks.setAttribute("aria-selected", String(isTracks));
    tabStudio.setAttribute("aria-selected", String(!isTracks));
  }
  const paneTracks = $("left-pane-tracks");
  const paneStudio = $("left-pane-studio");
  if (paneTracks) paneTracks.hidden = !isTracks;
  if (paneStudio) paneStudio.hidden = isTracks;
}

export function setRightTab(tab) {
  if (tab !== "chapters" && tab !== "output" && tab !== "telemetry") return;
  state.rightTab = tab;
  ["chapters", "output", "telemetry"].forEach((name) => {
    const btn = $(`right-tab-${name}`);
    const pane = $(`right-pane-${name}`);
    const active = tab === name;
    if (btn) {
      btn.classList.toggle("is-active", active);
      btn.setAttribute("aria-selected", String(active));
    }
    if (pane) {
      pane.hidden = !active;
    }
  });
}

function setTelemetryTabBadge(label, statusClass) {
  const badge = $("telemetry-tab-badge");
  if (!badge) return;
  badge.textContent = label;
  badge.classList.remove("is-running", "is-done", "is-error");
  if (statusClass) {
    badge.classList.add(statusClass);
  }
}

export function renderAuditionBar() {
  const btn = $("audition-btn");
  const stageBtn = $("stage-audition-btn");
  const nameEl = $("audition-track-name");
  const badge = $("audio-source-badge");
  const tr = state.tracks[state.selectedTrackIdx];
  const canAudition = Boolean(state.sessionId && tr && tr.id);

  btn.disabled = !canAudition;
  if (stageBtn) stageBtn.disabled = !canAudition;
  if (state.auditioning && canAudition) {
    btn.textContent = "\u25A0 Stop Audition";
    btn.classList.remove("btn-mint");
    btn.classList.add("btn-gold");
    if (stageBtn) {
      stageBtn.textContent = "\u25A0 Stop";
      stageBtn.classList.remove("btn-mint");
      stageBtn.classList.add("btn-gold");
    }
    nameEl.textContent = tr.displayTitle;
    badge.textContent = "Track Stream";
    badge.classList.add("is-live");
  } else {
    btn.textContent = "\u25B6 Audition Selected Track";
    btn.classList.add("btn-mint");
    btn.classList.remove("btn-gold");
    if (stageBtn) {
      stageBtn.textContent = "\u25B6 Audition";
      stageBtn.classList.add("btn-mint");
      stageBtn.classList.remove("btn-gold");
    }
    nameEl.textContent = tr ? tr.displayTitle : "";
    badge.textContent = "Ambient Sim";
    badge.classList.remove("is-live");
  }
}

function renderStageTrackSelect() {
  const sel = $("stage-track-select");
  if (!sel) return;
  sel.innerHTML = "";
  if (state.tracks.length === 0) {
    const opt = document.createElement("option");
    opt.value = "0";
    opt.textContent = "No Tracks loaded";
    sel.appendChild(opt);
    sel.disabled = true;
    return;
  }
  sel.disabled = false;
  state.tracks.forEach((tr, idx) => {
    const opt = document.createElement("option");
    opt.value = String(idx);
    opt.textContent = `${idx + 1}. ${tr.displayTitle}`;
    if (idx === state.selectedTrackIdx) {
      opt.selected = true;
    }
    sel.appendChild(opt);
  });
}

function trackSourceLabel(tr) {
  if (!tr || tr.explicitEmpty || tr.layerMode === "backdrop") return "L0";
  switch (tr.mediaSource) {
    case "upload": return "Uploaded";
    case "local": return "Local";
    case "sidecar": return "Sidecar";
    case "id3": return "ID3 Art";
    default: return "L0";
  }
}

function reorderTrackById(dragId, targetId, placeAfter) {
  if (!dragId || !targetId || dragId === targetId) return;
  const fromIdx = state.tracks.findIndex((t) => t.id === dragId);
  let toIdx = state.tracks.findIndex((t) => t.id === targetId);
  if (fromIdx < 0 || toIdx < 0) return;

  const selectedTrack = state.tracks[state.selectedTrackIdx];
  const copy = [...state.tracks];
  const [moved] = copy.splice(fromIdx, 1);
  toIdx = copy.findIndex((t) => t.id === targetId);
  if (toIdx < 0) return;
  if (placeAfter) toIdx += 1;
  copy.splice(toIdx, 0, moved);
  state.tracks = copy;
  if (selectedTrack) {
    const nextSel = state.tracks.findIndex((t) => t.id === selectedTrack.id);
    if (nextSel >= 0) state.selectedTrackIdx = nextSel;
  }
  renderAll();
}

export function effectiveTrackLayerMode(tr) {
  if (!tr) return "backdrop";
  if (tr.explicitEmpty) return "backdrop";
  if (!tr.previewSrc && (tr.mediaSource === "inherit" || !tr.mediaSource)) return "backdrop";
  if (tr.layerModePinned && tr.layerMode) return tr.layerMode;
  if (state.trackMediaLayout === "fullscreen") return "fullscreen";
  if (state.trackMediaLayout === "card") return "card";
  return tr.layerMode || tr.defaultLayerMode || "fullscreen";
}

function applyTrackMediaResponse(trackId, data, pinned) {
  const idx = state.tracks.findIndex((t) => t.id === trackId);
  if (idx < 0) return;
  const tr = state.tracks[idx];
  tr.mediaSource = data.source || "inherit";
  tr.mediaName = data.mediaName || "";
  tr.mediaKind = data.mediaKind || "";
  tr.layerMode = data.layerMode || "backdrop";
  tr.layerModePinned = Boolean(pinned);
  tr.explicitEmpty = Boolean(data.explicitEmpty);
  tr.isLoop = Boolean(data.isLoop);
  tr.effectStyle = data.effectStyle || "";
  tr.previewSrc = data.previewUrl ? `${data.previewUrl}?v=${++state.mediaBustCounter}` : "";
  state.trackMediaError = "";
  state.selectedTrackIdx = idx;
}

export async function uploadTrackMedia(trackId, file) {
  if (!state.sessionId || !trackId || !file) return;
  const ext = extOf(file.name);
  if (!VIDEO_EXTS.has(ext) && !IMAGE_EXTS.has(ext)) {
    state.trackMediaError = `Unsupported media extension ${ext || "(none)"}.`;
    renderTracksTable(computeSchedule());
    return;
  }
  const fd = new FormData();
  fd.append("file", file, file.name);
  try {
    const res = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(trackId)}/media`, {
      method: "POST",
      body: fd,
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "Track media upload failed");
    applyTrackMediaResponse(trackId, data, false);
    state.perTrackEnabled = true;
    renderAll();
  } catch (err) {
    state.trackMediaError = err.message;
    renderTracksTable(computeSchedule());
  }
}

async function bindTrackLocalMedia(trackId, localPath) {
  if (!state.sessionId || !trackId) return;
  const trimmed = String(localPath || "").trim();
  if (!trimmed) {
    state.trackMediaError = "Enter a local image or video path.";
    renderTracksTable(computeSchedule());
    return;
  }
  try {
    const res = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(trackId)}/media`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ localPath: trimmed }),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "Failed to bind local Track media");
    applyTrackMediaResponse(trackId, data, false);
    state.perTrackEnabled = true;
    renderAll();
  } catch (err) {
    state.trackMediaError = err.message;
    renderTracksTable(computeSchedule());
  }
}

async function revertTrackMediaToDefault(trackId) {
  if (!state.sessionId || !trackId) return;
  try {
    const res = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(trackId)}/media`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ revertToDefault: true }),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "Failed to restore default Track media");
    applyTrackMediaResponse(trackId, data, false);
    state.perTrackEnabled = true;
    renderAll();
  } catch (err) {
    state.trackMediaError = err.message;
    renderTracksTable(computeSchedule());
  }
}

export async function setTrackLayerMode(trackId, mode) {
  const idx = state.tracks.findIndex((t) => t.id === trackId);
  if (idx < 0 || !state.sessionId) return;
  const tr = state.tracks[idx];
  if (mode === "backdrop") {
    try {
      const res = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(trackId)}/media?mode=backdrop`, {
        method: "DELETE",
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || "Failed to set L0 Only");
      applyTrackMediaResponse(trackId, data, true);
      state.perTrackEnabled = true;
      renderAll();
    } catch (err) {
      state.trackMediaError = err.message;
      renderTracksTable(computeSchedule());
    }
    return;
  }

  const hasMedia = Boolean(tr.previewSrc) || (tr.defaultMediaSource === "sidecar" || tr.defaultMediaSource === "id3") || tr.mediaSource === "upload" || tr.mediaSource === "local";
  if (!hasMedia) {
    state.editingTrackId = trackId;
    state.trackMediaError = "Attach an image or video first before selecting Fullscreen or Art Card.";
    state.selectedTrackIdx = idx;
    renderTracksTable(computeSchedule());
    return;
  }

  try {
    const res = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(trackId)}/media`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ layerMode: mode }),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "Failed to update layer mode");
    applyTrackMediaResponse(trackId, data, true);
    state.perTrackEnabled = true;
    renderAll();
  } catch (err) {
    state.editingTrackId = trackId;
    state.trackMediaError = err.message;
    renderTracksTable(computeSchedule());
  }
}

function renderPerTrackBar() {
  const toggle = $("per-track-toggle");
  const hint = $("per-track-hint");
  const layoutSel = $("track-layout-select");
  const cardPosSel = $("art-card-position-select");
  const cardSizeSel = $("art-card-size-select");
  const cardCustomRow = $("art-card-custom-row");
  const cardCustomPosWrap = $("art-card-custom-pos-wrap");
  const cardCustomSizeWrap = $("art-card-custom-size-wrap");
  const transSel = $("track-transition-select");
  if (!toggle || !hint) return;

  toggle.checked = state.perTrackEnabled;
  if (layoutSel) layoutSel.value = state.trackMediaLayout;
  if (cardPosSel) cardPosSel.value = state.artCardPosition;
  if (cardSizeSel) cardSizeSel.value = state.artCardSize;
  if (cardCustomPosWrap) cardCustomPosWrap.hidden = state.artCardPosition !== "custom";
  if (cardCustomSizeWrap) cardCustomSizeWrap.hidden = state.artCardSize !== "custom";
  if (cardCustomRow) cardCustomRow.hidden = state.artCardPosition !== "custom" && state.artCardSize !== "custom";
  if (transSel) transSel.value = state.trackTransition;

  const autoPaired = state.tracks.filter((t) => t.defaultMediaSource === "sidecar" || t.defaultMediaSource === "id3").length;
  const customAttached = state.tracks.filter((t) => t.mediaSource === "upload" || t.mediaSource === "local").length;
  if (!state.perTrackEnabled) {
    hint.textContent = autoPaired > 0
      ? `Off · ${autoPaired} Track(s) have auto-paired art (sidecar / ID3)`
      : "Off — using Layer 0 Mix Backdrop only";
  } else {
    const parts = ["Active · Option A"];
    if (customAttached > 0) parts.push(`${customAttached} custom`);
    if (autoPaired > 0) parts.push(`${autoPaired} auto-paired`);
    parts.push(state.trackTransition === "dip" ? "0.5s dip" : "cut");
    hint.textContent = parts.join(" · ");
  }
}

export function renderTracksTable(sched) {
  const badgeEl = $("left-tracks-badge");
  const durEl = $("left-tab-duration");
  if (badgeEl) badgeEl.textContent = `(${state.tracks.length})`;
  if (durEl) durEl.textContent = formatTime(sched.totalDuration, false);

  renderPerTrackBar();

  const tbody = $("track-tbody");
  tbody.innerHTML = "";
  if (state.tracks.length === 0) {
    const row = document.createElement("tr");
    row.className = "empty-row";
    const cell = document.createElement("td");
    cell.colSpan = 5;
    cell.textContent = "No Tracks loaded. Upload .mp3 files or probe a local folder.";
    row.appendChild(cell);
    tbody.appendChild(row);
    $("tracks-summary").textContent = "0 Tracks · 00:00";
    renderStageTrackSelect();
    renderAuditionBar();
    return;
  }

  $("tracks-summary").textContent = `${state.tracks.length} Track(s) · ${formatTime(sched.totalDuration, false)}`;
  renderStageTrackSelect();
  const includeHours = sched.totalDuration >= 3600;
  const localAllowed = Boolean(state.health && state.health.localPathsAllowed);

  state.tracks.forEach((tr, idx) => {
    const row = document.createElement("tr");
    row.className = "track-row" + (idx === state.selectedTrackIdx ? " is-selected" : "");
    row.draggable = !state.rendering && state.tracks.length > 1;
    row.dataset.trackId = tr.id;

    row.addEventListener("dragstart", (e) => {
      if (e.target.closest("button, input, select, a")) {
        e.preventDefault();
        return;
      }
      state.dragTrackId = tr.id;
      row.classList.add("is-dragging");
      if (e.dataTransfer) {
        e.dataTransfer.effectAllowed = "move";
        e.dataTransfer.setData("text/plain", tr.id);
      }
    });
    row.addEventListener("dragover", (e) => {
      if (!state.dragTrackId || state.dragTrackId === tr.id) return;
      e.preventDefault();
      const rect = row.getBoundingClientRect();
      const after = e.clientY > rect.top + rect.height / 2;
      row.classList.toggle("is-drag-over-top", !after);
      row.classList.toggle("is-drag-over-bottom", after);
    });
    row.addEventListener("dragleave", () => {
      row.classList.remove("is-drag-over-top", "is-drag-over-bottom");
    });
    row.addEventListener("drop", (e) => {
      e.preventDefault();
      const rect = row.getBoundingClientRect();
      const after = e.clientY > rect.top + rect.height / 2;
      row.classList.remove("is-drag-over-top", "is-drag-over-bottom");
      const dragId = state.dragTrackId || (e.dataTransfer ? e.dataTransfer.getData("text/plain") : "");
      state.dragTrackId = "";
      reorderTrackById(dragId, tr.id, after);
    });
    row.addEventListener("dragend", () => {
      state.dragTrackId = "";
      document.querySelectorAll(".track-row").forEach((r) => {
        r.classList.remove("is-dragging", "is-drag-over-top", "is-drag-over-bottom");
      });
    });

    row.addEventListener("click", (e) => {
      if (e.target.closest("button, input, select")) return;
      const changed = state.selectedTrackIdx !== idx;
      state.selectedTrackIdx = idx;
      renderTracksTable(sched);
      renderStage();
      renderAuditionBar();
      if (changed && state.auditioning) {
        playSelectedTrackAudition();
      }
    });

    const tdStart = document.createElement("td");
    tdStart.className = "col-start";
    tdStart.textContent = formatTime(sched.starts[idx] || 0, includeHours);

    const tdTitle = document.createElement("td");
    const titleCell = document.createElement("div");
    titleCell.className = "track-title-cell";

    const grip = document.createElement("span");
    grip.className = "drag-grip mono";
    grip.title = "Drag to reorder";
    grip.textContent = "⋮⋮";

    const showThumb = !tr.explicitEmpty && tr.layerMode !== "backdrop" && Boolean(tr.previewSrc);
    let thumbEl;
    if (showThumb && tr.mediaKind === "video") {
      thumbEl = document.createElement("video");
      thumbEl.className = "track-thumb";
      thumbEl.src = tr.previewSrc;
      thumbEl.muted = true;
      thumbEl.loop = true;
      thumbEl.autoplay = true;
      thumbEl.playsInline = true;
    } else if (showThumb) {
      thumbEl = document.createElement("img");
      thumbEl.className = "track-thumb";
      thumbEl.src = tr.previewSrc;
      thumbEl.alt = "";
    } else {
      thumbEl = document.createElement("span");
      thumbEl.className = "track-thumb track-thumb-l0 mono";
      thumbEl.textContent = "L0";
    }

    const metaDiv = document.createElement("div");
    metaDiv.className = "track-title-meta";

    const titleSpan = document.createElement("span");
    titleSpan.className = "track-display-title";
    titleSpan.textContent = tr.displayTitle;

    const subDiv = document.createElement("div");
    subDiv.className = "track-media-sub";
    const srcPill = document.createElement("span");
    const isTrackViz = tr.mediaSource === "visualizer";
    const srcType = isTrackViz ? "visualizer" : (!tr.explicitEmpty && tr.layerMode !== "backdrop" ? tr.mediaSource : "inherit");
    srcPill.className = `source-pill mono is-${srcType}`;
    srcPill.textContent = isTrackViz ? `Viz · ${tr.vizOverride?.preset || "bars"}` : trackSourceLabel(tr);
    const mediaNameSpan = document.createElement("span");
    mediaNameSpan.className = "track-media-name mono";
    mediaNameSpan.textContent = isTrackViz
      ? `${tr.vizOverride?.theme || "studio-mint"} · ${tr.vizOverride?.position || "center"}`
      : ((!tr.explicitEmpty && tr.layerMode !== "backdrop" && tr.mediaName)
        ? tr.mediaName
        : "Layer 0 Mix Backdrop");
    subDiv.append(srcPill, mediaNameSpan);
    if (tr.isLoop && !isTrackViz && !tr.explicitEmpty && tr.layerMode !== "backdrop") {
      const loopBadge = document.createElement("span");
      loopBadge.className = "source-pill mono is-upload";
      loopBadge.textContent = tr.beatReactive && tr.trackBpm > 0
        ? `Loop · ${Math.round(tr.trackBpm)} BPM`
        : "Loop";
      subDiv.append(loopBadge);
    }
    if (hasTrackOverlayOverride(tr)) {
      const ovBadge = document.createElement("span");
      ovBadge.className = "source-pill mono is-overlay-custom";
      ovBadge.textContent = tr.overlayOverride?.show === "hide" ? "No Title" : "Overlay Custom";
      subDiv.append(ovBadge);
    }

    metaDiv.append(titleSpan, subDiv);
    titleCell.append(grip, thumbEl, metaDiv);
    tdTitle.appendChild(titleCell);

    const tdVisual = document.createElement("td");
    tdVisual.className = "col-visual";
    const visWrap = document.createElement("div");
    visWrap.className = "visual-controls-wrap";

    const pills = document.createElement("div");
    pills.className = "mode-pills";
    const effectiveMode = effectiveTrackLayerMode(tr);
    [
      { id: "fullscreen", label: "Fullscreen" },
      { id: "card", label: "Art Card" },
      { id: "backdrop", label: "L0 Only" },
    ].forEach((m) => {
      const pillBtn = document.createElement("button");
      pillBtn.type = "button";
      pillBtn.className = "mode-pill" + (effectiveMode === m.id ? " is-active" : "");
      pillBtn.textContent = m.label;
      pillBtn.disabled = state.rendering;
      pillBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        setTrackLayerMode(tr.id, m.id);
      });
      pills.appendChild(pillBtn);
    });

    const pickerBtn = document.createElement("button");
    pickerBtn.type = "button";
    pickerBtn.className = "media-picker-btn" + (state.editingTrackId === tr.id ? " is-open" : "");
    pickerBtn.textContent = "Media▾";
    pickerBtn.disabled = state.rendering;
    pickerBtn.addEventListener("click", (e) => {
      e.stopPropagation();
      state.trackMediaError = "";
      state.editingTrackId = state.editingTrackId === tr.id ? "" : tr.id;
      state.selectedTrackIdx = idx;
      renderTracksTable(sched);
      renderStage();
      renderAuditionBar();
    });

    visWrap.append(pills, pickerBtn);
    tdVisual.appendChild(visWrap);

    const tdLen = document.createElement("td");
    tdLen.className = "col-len";
    tdLen.textContent = formatTime(tr.duration, false);

    const tdAct = document.createElement("td");
    tdAct.className = "col-actions";
    const wrap = document.createElement("div");
    wrap.className = "row-actions";

    const upBtn = document.createElement("button");
    upBtn.type = "button";
    upBtn.className = "icon-btn";
    upBtn.textContent = "▲";
    upBtn.ariaLabel = `Move ${tr.displayTitle} up`;
    upBtn.disabled = idx === 0 || state.rendering;
    upBtn.addEventListener("click", () => moveTrack(idx, -1));

    const downBtn = document.createElement("button");
    downBtn.type = "button";
    downBtn.className = "icon-btn";
    downBtn.textContent = "▼";
    downBtn.ariaLabel = `Move ${tr.displayTitle} down`;
    downBtn.disabled = idx === state.tracks.length - 1 || state.rendering;
    downBtn.addEventListener("click", () => moveTrack(idx, 1));

    const delBtn = document.createElement("button");
    delBtn.type = "button";
    delBtn.className = "icon-btn is-remove";
    delBtn.textContent = "×";
    delBtn.ariaLabel = `Remove ${tr.displayTitle}`;
    delBtn.disabled = state.rendering;
    delBtn.addEventListener("click", () => removeTrack(idx));

    wrap.append(upBtn, downBtn, delBtn);
    tdAct.appendChild(wrap);
    row.append(tdStart, tdTitle, tdVisual, tdLen, tdAct);
    tbody.appendChild(row);

    if (state.editingTrackId === tr.id) {
      const drawerRow = document.createElement("tr");
      drawerRow.className = "track-media-drawer-row";
      const drawerCell = document.createElement("td");
      drawerCell.colSpan = 5;

      const drawer = document.createElement("div");
      drawer.className = "track-media-drawer";

      const actions = document.createElement("div");
      actions.className = "drawer-actions";

      const uploadBtn = document.createElement("button");
      uploadBtn.type = "button";
      uploadBtn.className = "btn btn-mint";
      uploadBtn.textContent = "Upload File…";
      uploadBtn.addEventListener("click", () => {
        state.pendingTrackUploadId = tr.id;
        const fileIn = $("track-media-file-input");
        fileIn.value = "";
        fileIn.click();
      });
      actions.appendChild(uploadBtn);

      if (tr.defaultMediaSource === "sidecar" || tr.defaultMediaSource === "id3") {
        const defBtn = document.createElement("button");
        defBtn.type = "button";
        defBtn.className = "btn btn-secondary";
        defBtn.textContent = tr.defaultMediaSource === "sidecar" ? `Use Sidecar (${tr.sidecarName})` : "Use ID3 Cover";
        defBtn.addEventListener("click", () => revertTrackMediaToDefault(tr.id));
        actions.appendChild(defBtn);
      }

      const l0Btn = document.createElement("button");
      l0Btn.type = "button";
      l0Btn.className = "btn btn-secondary";
      l0Btn.textContent = "L0 Only";
      l0Btn.addEventListener("click", () => setTrackLayerMode(tr.id, "backdrop"));
      actions.appendChild(l0Btn);

      const doneBtn = document.createElement("button");
      doneBtn.type = "button";
      doneBtn.className = "btn btn-ghost";
      doneBtn.textContent = "Done";
      doneBtn.addEventListener("click", () => {
        state.editingTrackId = "";
        state.trackMediaError = "";
        renderTracksTable(sched);
      });
      actions.appendChild(doneBtn);
      drawer.appendChild(actions);

      if (localAllowed) {
        const localRow = document.createElement("div");
        localRow.className = "drawer-local-row";
        const localInput = document.createElement("input");
        localInput.type = "text";
        localInput.className = "input mono";
        localInput.placeholder = "Local path to image, GIF, or MP4…";
        const bindBtn = document.createElement("button");
        bindBtn.type = "button";
        bindBtn.className = "btn btn-secondary";
        bindBtn.textContent = "Use Local Path";
        bindBtn.addEventListener("click", () => bindTrackLocalMedia(tr.id, localInput.value));
        localRow.append(localInput, bindBtn);
        drawer.appendChild(localRow);
      }

      if (state.trackMediaError) {
        const errEl = document.createElement("p");
        errEl.className = "field-hint error-text";
        errEl.textContent = state.trackMediaError;
        drawer.appendChild(errEl);
      }

      drawerCell.appendChild(drawer);
      drawerRow.appendChild(drawerCell);
      tbody.appendChild(drawerRow);
    }
  });
  renderAuditionBar();
}

export function renderVisualizerControls() {
  const chipsHost = $("viz-cat-chips");
  chipsHost.innerHTML = "";
  CATEGORY_DEFS.forEach((cat) => {
    const count = cat.id === "all" ? PRESETS.length : PRESETS.filter((p) => p.category === cat.id).length;
    const chip = document.createElement("button");
    chip.type = "button";
    chip.className = "cat-chip" + (state.vizCategory === cat.id ? " is-active" : "");
    chip.textContent = `${cat.label} (${count})`;
    chip.addEventListener("click", () => {
      state.vizCategory = cat.id;
      syncVizPageToSelection();
      renderVisualizerControls();
    });
    chipsHost.appendChild(chip);
  });

  const filtered = filteredPresets();
  const totalPages = Math.max(1, Math.ceil(filtered.length / VIZ_PAGE_SIZE));
  if (state.vizPage >= totalPages) state.vizPage = totalPages - 1;
  if (state.vizPage < 0) state.vizPage = 0;

  const sliceStart = state.vizPage * VIZ_PAGE_SIZE;
  const pagePresets = filtered.slice(sliceStart, sliceStart + VIZ_PAGE_SIZE);
  const activeTheme = getTheme(state.visualizerTheme);

  const grid = $("viz-preset-grid");
  grid.innerHTML = "";
  pagePresets.forEach((p) => {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "preset-card"
      + (p.isDark ? " is-dark-preset" : "")
      + (state.visualizer === p.id ? " is-selected" : "")
      + (!p.available ? " is-unavailable" : "");
    btn.disabled = !p.available;
    btn.setAttribute("aria-pressed", String(state.visualizer === p.id));
    if (!p.available) {
      btn.title = `${p.name} requires FFmpeg filter metadata unavailable on this system`;
    }

    const top = document.createElement("div");
    top.className = "preset-card-top";

    const svgNS = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(svgNS, "svg");
    svg.setAttribute("class", "preset-thumb");
    svg.setAttribute("viewBox", "0 0 44 26");
    svg.style.color = activeTheme.primary;
    svg.innerHTML = Object.prototype.hasOwnProperty.call(PRESET_THUMBS, p.id) ? PRESET_THUMBS[p.id] : "";

    const topRight = document.createElement("div");
    topRight.className = "preset-top-right";
    if (!p.available) {
      const unavail = document.createElement("span");
      unavail.className = "unavailable-tag mono";
      unavail.textContent = "N/A";
      topRight.appendChild(unavail);
    } else if (p.isDark) {
      const sleepTag = document.createElement("span");
      sleepTag.className = "sleep-tag mono";
      sleepTag.textContent = "Sleep";
      topRight.appendChild(sleepTag);
    }
    const checkDot = document.createElement("span");
    checkDot.className = "preset-check";
    checkDot.setAttribute("aria-hidden", "true");
    topRight.appendChild(checkDot);

    top.append(svg, topRight);

    const metaWrap = document.createElement("div");
    const nameEl = document.createElement("div");
    nameEl.className = "preset-name";
    nameEl.textContent = p.name;
    const slugEl = document.createElement("div");
    slugEl.className = "preset-slug mono";
    slugEl.textContent = `${p.id} · ${p.filter}`;
    metaWrap.append(nameEl, slugEl);

    const descEl = document.createElement("div");
    descEl.className = "preset-desc";
    descEl.textContent = p.description;

    btn.append(top, metaWrap, descEl);
    btn.addEventListener("click", () => {
      if (!p.available) return;
      if (state.visualizer !== p.id) {
        state.visualizer = p.id;
        resetStageBuffers();
        clearFadePreview();
      }
      renderAll();
    });
    grid.appendChild(btn);
  });

  const pager = $("viz-pager");
  pager.hidden = totalPages <= 1;
  if (totalPages > 1) {
    $("viz-page-prev").disabled = state.vizPage === 0;
    $("viz-page-next").disabled = state.vizPage >= totalPages - 1;
    $("viz-page-info").textContent = `${state.vizPage + 1} / ${totalPages}`;
    const dotsHost = $("viz-page-dots");
    dotsHost.innerHTML = "";
    for (let i = 0; i < totalPages; i++) {
      const dot = document.createElement("button");
      dot.type = "button";
      dot.className = "preset-page-dot" + (i === state.vizPage ? " is-active" : "");
      dot.setAttribute("aria-label", `Page ${i + 1} of ${totalPages}`);
      dot.setAttribute("aria-selected", String(i === state.vizPage));
      dot.addEventListener("click", () => {
        state.vizPage = i;
        renderVisualizerControls();
      });
      dotsHost.appendChild(dot);
    }
  }

  const isBlack = state.visualizer === "black";
  const themeSelect = $("viz-theme-select");
  themeSelect.innerHTML = "";
  THEMES.forEach((th) => {
    const opt = document.createElement("option");
    opt.value = th.id;
    opt.textContent = th.name;
    if (th.id === state.visualizerTheme) opt.selected = true;
    themeSelect.appendChild(opt);
  });
  const customOpt = document.createElement("option");
  customOpt.value = "custom";
  customOpt.textContent = "Custom Colors…";
  if (state.visualizerTheme === "custom") customOpt.selected = true;
  themeSelect.appendChild(customOpt);
  themeSelect.disabled = isBlack;

  const customColorsBar = $("viz-custom-colors");
  if (customColorsBar) {
    customColorsBar.hidden = isBlack || !isCustomTheme();
    const syncPair = (swatchId, hexId, value) => {
      const swatch = $(swatchId);
      const hexInput = $(hexId);
      const norm = normalizeHexInput(value);
      if (swatch && norm) swatch.value = norm;
      if (hexInput && document.activeElement !== hexInput && norm) hexInput.value = norm;
    };
    syncPair("viz-color-primary", "viz-color-primary-hex", state.visualizerPrimary);
    syncPair("viz-color-secondary", "viz-color-secondary-hex", state.visualizerSecondary);
    syncPair("viz-color-bg", "viz-color-bg-hex", state.visualizerBg);
  }

  const glowToggle = $("viz-glow-toggle");
  glowToggle.checked = state.visualizerGlow;
  glowToggle.disabled = isBlack;

  const resSelect = $("viz-resolution-select");
  if (resSelect) {
    resSelect.innerHTML = "";
    RESOLUTIONS.forEach((res) => {
      const opt = document.createElement("option");
      opt.value = res.id;
      opt.textContent = `${res.name} (${res.width}x${res.height})`;
      if (res.id === state.visualizerResolution) opt.selected = true;
      resSelect.appendChild(opt);
    });
  }
  const resHint = $("viz-resolution-hint");
  if (resHint) {
    resHint.textContent = getResolution(state.visualizerResolution).description;
  }

  const activeRes = getResolution(state.visualizerResolution);
  const posSel = $("viz-position-select");
  if (posSel) {
    posSel.value = state.visualizerPosition || "center";
    posSel.disabled = isBlack;
  }
  const sizeSel = $("viz-size-select");
  if (sizeSel) {
    sizeSel.value = state.visualizerSize || "full";
    sizeSel.disabled = isBlack;
  }
  const customRow = $("viz-custom-size-row");
  const customWEl = $("viz-custom-w");
  const customHEl = $("viz-custom-h");
  const customUnitEl = $("viz-custom-unit");
  if (customRow && customWEl && customHEl) {
    customRow.hidden = isBlack || state.visualizerSize !== "custom";
    const unit = state.visualizerCustomUnit || "px";
    if (customUnitEl) {
      customUnitEl.value = unit;
      customUnitEl.disabled = isBlack;
    }
    if (unit === "%") {
      const { minW, minH } = minVisualizerPctForRes(activeRes);
      customWEl.min = String(minW);
      customWEl.max = "100";
      customWEl.step = "0.5";
      customHEl.min = String(minH);
      customHEl.max = "100";
      customHEl.step = "0.5";
      const pw = Math.min(100, Math.max(minW, Number(state.visualizerCustomW) || 50));
      const ph = Math.min(100, Math.max(minH, Number(state.visualizerCustomH) || 30));
      state.visualizerCustomW = pw;
      state.visualizerCustomH = ph;
      if (document.activeElement !== customWEl) customWEl.value = String(pw);
      if (document.activeElement !== customHEl) customHEl.value = String(ph);
    } else {
      customWEl.min = "160";
      customWEl.max = String(activeRes.width);
      customWEl.step = "2";
      customHEl.min = "90";
      customHEl.max = String(activeRes.height);
      customHEl.step = "2";
      const cw = Math.min(activeRes.width, Math.max(160, Math.floor((Number(state.visualizerCustomW) || 1200) / 2) * 2));
      const ch = Math.min(activeRes.height, Math.max(90, Math.floor((Number(state.visualizerCustomH) || 260) / 2) * 2));
      state.visualizerCustomW = cw;
      state.visualizerCustomH = ch;
      if (document.activeElement !== customWEl) customWEl.value = String(cw);
      if (document.activeElement !== customHEl) customHEl.value = String(ch);
    }
    customWEl.disabled = isBlack;
    customHEl.disabled = isBlack;
  }

  $("darkness-mode-note").textContent = isBlack ? "Pure #000000 blackout (0% light)" : "Applies across any visualizer preset";
  $("viz-brightness-slider").value = String(state.visualizerBrightness);
  $("viz-brightness-slider").disabled = isBlack;
  $("viz-brightness-val").textContent = isBlack ? "0% (Blackout)" : `${state.visualizerBrightness}%`;

  document.querySelectorAll("#darkness-box .quick-pill").forEach((pill) => {
    const val = Number(pill.dataset.dim);
    pill.disabled = isBlack;
    pill.classList.toggle("is-active", !isBlack && val === state.visualizerBrightness);
  });

  const fadeSel = $("viz-fade-select");
  fadeSel.value = String(state.fadeToBlackMin);
  fadeSel.disabled = isBlack;
  const testFadeBtn = $("test-fade-btn");
  testFadeBtn.disabled = isBlack;
  testFadeBtn.textContent = state.fadePreviewState === "idle" ? "Test 3s Fade" : "Restore Preview";
  $("blackout-fade-hint").hidden = !isBlack;
  $("dim-titles-toggle").checked = state.dimTitles;
}

function setStageMediaSlot(imgEl, vidEl, src, kind) {
  if (!imgEl || !vidEl) return;
  if (!src || !kind) {
    imgEl.hidden = true;
    imgEl.removeAttribute("src");
    delete imgEl.dataset.currentSrc;
    if (!vidEl.paused) {
      try { vidEl.pause(); } catch (_) {}
    }
    vidEl.hidden = true;
    vidEl.removeAttribute("src");
    return;
  }
  if (kind === "video") {
    imgEl.hidden = true;
    imgEl.removeAttribute("src");
    delete imgEl.dataset.currentSrc;
    if (vidEl.getAttribute("src") !== src) {
      vidEl.src = src;
      vidEl.load();
    }
    vidEl.hidden = false;
    const playPromise = vidEl.play();
    if (playPromise && typeof playPromise.catch === "function") {
      playPromise.catch(() => {});
    }
  } else {
    if (!vidEl.paused) {
      try { vidEl.pause(); } catch (_) {}
    }
    vidEl.hidden = true;
    vidEl.removeAttribute("src");
    if (imgEl.dataset.currentSrc !== src) {
      imgEl.dataset.currentSrc = src;
      imgEl.src = src;
    }
    imgEl.hidden = false;
  }
}

export function renderStage() {
  const info = detectRenderingPath();
  const frame = $("stage-frame");
  const img = $("stage-img");
  const vid = $("stage-video");
  const canvas = $("stage-canvas");
  const empty = $("stage-empty");
  const l1FullWrap = $("stage-l1-fullscreen");
  const l1FullImg = $("stage-l1-img");
  const l1FullVid = $("stage-l1-video");
  const l1CardWrap = $("stage-l1-card-wrap");
  const l1CardEl = l1CardWrap ? l1CardWrap.querySelector(".stage-l1-card") : null;
  const l1CardImg = $("stage-l1-card-img");
  const l1CardVid = $("stage-l1-card-video");

  const tr = state.tracks[state.selectedTrackIdx];
  const trackVizActive = Boolean(state.perTrackEnabled && tr && tr.mediaSource === "visualizer");
  const resolvedMode = effectiveTrackLayerMode(tr);
  const l1Active = Boolean(state.perTrackEnabled && tr && !trackVizActive && !tr.explicitEmpty && resolvedMode !== "backdrop" && tr.previewSrc);
  const l1Mode = l1Active ? (resolvedMode === "card" ? "card" : "fullscreen") : "backdrop";
  const showL0 = !(l1Active && l1Mode === "fullscreen");

  if (frame) {
    frame.classList.toggle("is-black-l0", showL0 && !trackVizActive && state.bgMode === "black");
  }

  if (l1CardEl) {
    if (l1Active && l1Mode === "card") {
      const res = getResolution(state.visualizerResolution);
      const effCardPos = effectiveTrackArtCardPosition(tr) || effectiveMixArtCardPosition();
      const effCardSize = effectiveTrackArtCardSize(tr) || effectiveMixArtCardSize();
      const rect = resolveStageArtCardRect(res.width, res.height, effCardPos, effCardSize, state.selectedTrackIdx);
      l1CardEl.style.left = `${((rect.x / rect.canvasW) * 100).toFixed(4)}%`;
      l1CardEl.style.top = `${((rect.y / rect.canvasH) * 100).toFixed(4)}%`;
      l1CardEl.style.width = `${((rect.outerW / rect.canvasW) * 100).toFixed(4)}%`;
      l1CardEl.style.height = `${((rect.outerH / rect.canvasH) * 100).toFixed(4)}%`;
    }
    if (l1Active && l1Mode === "card" && (tr.isLoop || tr.beatReactive)) {
      l1CardEl.dataset.loopStyle = tr.effectStyle || "warm-glow";
      const periodSec = tr.trackBpm > 0 ? Math.max(0.3, Math.min(2.0, 60 / tr.trackBpm)) : 1.0;
      l1CardEl.style.setProperty("--beat-period", `${periodSec.toFixed(3)}s`);
    } else {
      l1CardEl.dataset.loopStyle = "";
    }
  }

  if (l1Active && l1Mode === "fullscreen") {
    if (l1FullWrap) l1FullWrap.hidden = false;
    if (l1CardWrap) l1CardWrap.hidden = true;
    setStageMediaSlot(l1FullImg, l1FullVid, tr.previewSrc, tr.mediaKind || "image");
    setStageMediaSlot(l1CardImg, l1CardVid, "", "");
  } else if (l1Active && l1Mode === "card") {
    if (l1FullWrap) l1FullWrap.hidden = true;
    if (l1CardWrap) l1CardWrap.hidden = false;
    setStageMediaSlot(l1FullImg, l1FullVid, "", "");
    setStageMediaSlot(l1CardImg, l1CardVid, tr.previewSrc, tr.mediaKind || "image");
  } else {
    if (l1FullWrap) l1FullWrap.hidden = true;
    if (l1CardWrap) l1CardWrap.hidden = true;
    setStageMediaSlot(l1FullImg, l1FullVid, "", "");
    setStageMediaSlot(l1CardImg, l1CardVid, "", "");
  }

  if (trackVizActive || (showL0 && state.bgMode === "visualizer")) {
    setStageMediaSlot(img, vid, "", "");
    empty.hidden = true;
    canvas.hidden = false;
    startStageLoop();
  } else if (showL0 && state.bgMode === "black") {
    canvas.hidden = true;
    $("stage-fade-pill").hidden = true;
    stopStageLoop();
    setStageMediaSlot(img, vid, "", "");
    empty.hidden = true;
  } else if (showL0) {
    canvas.hidden = true;
    $("stage-fade-pill").hidden = true;
    stopStageLoop();

    const bgName = activeBgName();
    let src = "";
    let kind = info.kind;
    if (state.backdropLoopActive && state.backdropLoopUrl) {
      src = state.backdropLoopUrl;
      kind = "video";
    } else if (state.bgMode === "upload" && state.bgObjectUrl) {
      src = state.bgObjectUrl;
    } else if (state.bgMode === "local" && bgName && state.health && state.health.localPathsAllowed) {
      src = `/api/preview-bg?path=${encodeURIComponent(bgName)}`;
    }
    if (!src || !kind) {
      setStageMediaSlot(img, vid, "", "");
      empty.hidden = false;
    } else {
      empty.hidden = true;
      setStageMediaSlot(img, vid, src, kind);
    }
  } else {
    canvas.hidden = true;
    $("stage-fade-pill").hidden = true;
    stopStageLoop();
    setStageMediaSlot(img, vid, "", "");
    empty.hidden = true;
  }

  if (state.perTrackEnabled && tr) {
    const effTrans = (tr.overlayOverride && tr.overlayOverride.transition) || state.trackTransition;
    if (trackVizActive) {
      const effViz = getEffectiveStageVisualizer();
      $("stage-bg-badge").textContent = `Track Viz: ${effViz.preset}`;
      $("stage-path-badge").textContent = "Option A";
      const metaEl = $("stage-fps-meta");
      if (metaEl) {
        metaEl.textContent = `Track ${state.selectedTrackIdx + 1}: Per-Track Auto Visualizer (${effViz.preset} · ${effViz.position}) · ${effTrans === "dip" ? "0.5s Dip" : "Cut"}`;
      }
    } else {
      const modeLabel = l1Mode === "card" ? "Art Card" : l1Mode === "fullscreen" ? "Fullscreen" : "L0 Only";
      const l0Label = state.bgMode === "visualizer" ? `viz: ${getPreset(state.visualizer).id}` : state.bgMode === "black" ? "Black" : (activeBgName() ? baseName(activeBgName()) : "L0");
      $("stage-bg-badge").textContent = `${modeLabel} · ${l0Label}`;
      $("stage-path-badge").textContent = "Option A";
      const metaEl = $("stage-fps-meta");
      if (metaEl) {
        metaEl.textContent = `Track ${state.selectedTrackIdx + 1}: ${modeLabel} · ${effTrans === "dip" ? "0.5s Dip" : "Cut"} (Segmented Option A)`;
      }
    }
  } else if (state.bgMode === "visualizer") {
    const preset = getPreset(state.visualizer);
    $("stage-bg-badge").textContent = `viz: ${preset.id}`;
    $("stage-path-badge").textContent = "Path D";
    renderStageFpsMeta(info);
  } else if (state.bgMode === "black") {
    $("stage-bg-badge").textContent = "Black (#000)";
    $("stage-path-badge").textContent = "Path D";
    renderStageFpsMeta(info);
  } else {
    const bgName = activeBgName();
    $("stage-bg-badge").textContent = bgName ? baseName(bgName) : "No visual";
    $("stage-path-badge").textContent = info.path || "Select BG";
    renderStageFpsMeta(info);
  }

  renderStageOverlay();
}

export function renderStageOverlay() {
  const overlayEl = $("stage-overlay");
  const overlayText = $("stage-overlay-text");
  const tr = state.tracks[state.selectedTrackIdx];
  const ov = (state.perTrackEnabled && tr && tr.overlayOverride) ? tr.overlayOverride : null;

  let enabled = $("overlay-toggle").checked;
  if (ov && ov.show === "show") enabled = true;
  if (ov && ov.show === "hide") enabled = false;
  if (!enabled) {
    overlayEl.hidden = true;
    return;
  }
  const title = tr ? tr.displayTitle : "Display Title";
  overlayText.textContent = `♪ ${title}`;
  const effFont = (ov && String(ov.font || "").trim()) || $("font-name-input").value.trim() || "Arial";
  overlayText.style.fontFamily = formatCSSFontFamily(effFont);
  let effDim = Boolean(state.dimTitles);
  if (ov && ov.dim === "on") effDim = true;
  if (ov && ov.dim === "off") effDim = false;
  overlayEl.classList.toggle("is-dim", effDim);

  const effViz = getEffectiveStageVisualizer();
  const vizActive = effViz.isTrackOverride || state.bgMode === "visualizer";
  const effSizeStr = effViz.isTrackOverride ? effectiveTrackVisualizerSize(effViz) : effectiveVisualizerSize();
  const trackVizActive = Boolean(state.perTrackEnabled && tr && tr.mediaSource === "visualizer");
  const resolvedMode = effectiveTrackLayerMode(tr);
  const l1CardActive = Boolean(state.perTrackEnabled && tr && !trackVizActive && !tr.explicitEmpty && resolvedMode === "card" && tr.previewSrc);
  const effCardPos = effectiveTrackArtCardPosition(tr) || effectiveMixArtCardPosition();
  const useTop = resolveStageTopTitleOverlay(effViz, effSizeStr, l1CardActive, effCardPos, state.selectedTrackIdx);
  overlayEl.classList.toggle("is-top", useTop);
  overlayEl.hidden = false;
}

export function renderAll() {
  const cf = Number($("crossfade-slider").value) || 0;
  $("crossfade-val").textContent = `${cf.toFixed(1)} s`;
  $("crossfade-badge").textContent = `${cf.toFixed(1)}s Crossfade`;

  const sched = computeSchedule();
  const warn = $("crossfade-warning");
  if (!sched.validCrossfade) {
    warn.textContent = `Crossfade (${cf}s) must be less than shortest Track (${sched.minDuration.toFixed(2)}s).`;
    warn.hidden = false;
  } else {
    warn.hidden = true;
  }

  renderVisualizerControls();
  renderTracksTable(sched);
  if (typeof state.syncLoopDock === "function") {
    state.syncLoopDock();
  }
  $("chapters-preview").textContent = sched.text;
  renderStage();
  syncOutputTargetsUI();

  const vizReady = state.bgMode === "visualizer" && Boolean(getPreset(state.visualizer).available);
  const blackReady = state.bgMode === "black";
  const hasBg = blackReady || vizReady || (Boolean(activeBgName()) && Boolean(detectRenderingPath().path));
  const hasTracks = state.tracks.length > 0;
  $("render-btn").disabled = state.rendering || !hasTracks || !hasBg || !sched.validCrossfade;

  scheduleEstimate(false);
  renderEstimateUI();
}

function renderStageFpsMeta(info) {
  const el = $("stage-fps-meta");
  if (!el) return;
  if (state.perTrackEnabled && state.tracks.length > 0) {
    return;
  }
  const est = state.estimate;
  if (est && est.renderingPath && est.renderingPath === info.path) {
    if (est.renderingPath === "Path A" || est.renderingPath === "Path B") {
      const fps = Math.round(est.loopFPS || 30);
      if (est.loopDurationSec > 0 && est.loopCycles > 0) {
        el.textContent = `${est.loopDurationSec.toFixed(1)}s loop · ${fps} fps · ×${est.loopCycles} cycles (${est.renderingPath})`;
        return;
      }
      el.textContent = `Loop · ${fps} fps (${est.renderingPath})`;
      return;
    }
    if (est.renderingPath === "Path C") {
      const overlay = $("overlay-toggle").checked;
      el.textContent = `Still image · ${overlay ? "10 fps" : "2 fps"} · -tune stillimage (${est.renderingPath})`;
      return;
    }
    if (est.renderingPath === "Path D") {
      el.textContent = `Auto Visualizer · ${info.fpsLabel}`;
      return;
    }
  }
  el.textContent = info.fpsLabel;
}

function buildTrackOverridesPayload() {
  if (!state.perTrackEnabled || !state.sessionId) return [];
  return state.tracks.map((tr) => {
    const dto = {
      trackId: tr.id,
      layerMode: tr.explicitEmpty ? "backdrop" : (tr.layerModePinned ? (tr.layerMode || "") : ""),
      source: tr.explicitEmpty ? "backdrop" : (tr.mediaSource || "inherit"),
    };
    const trCardPos = effectiveTrackArtCardPosition(tr);
    if (trCardPos) dto.artCardPosition = trCardPos;
    const trCardSize = effectiveTrackArtCardSize(tr);
    if (trCardSize) dto.artCardSize = trCardSize;
    if (tr.mediaSource === "visualizer") {
      ensureTrackOverrides(tr);
      const v = tr.vizOverride;
      dto.source = "visualizer";
      dto.layerMode = "backdrop";
      dto.visualizer = {
        preset: v.preset || "bars",
        theme: v.theme === "custom" ? "" : (v.theme || "studio-mint"),
        position: v.position || "center",
        size: effectiveTrackVisualizerSize(v),
        glow: v.glow !== false,
        brightness: Number(v.brightness) || 100,
      };
      if (v.theme === "custom") {
        dto.visualizer.primaryColor = v.primaryColor || "#3EE6B5";
        dto.visualizer.secondaryColor = v.secondaryColor || "#E8BE5A";
        dto.visualizer.bgColor = v.bgColor || "#0B0C0D";
      }
    }
    if (tr.overlayOverride) {
      const o = tr.overlayOverride;
      if (o.show === "show") dto.overlayTitles = true;
      else if (o.show === "hide") dto.overlayTitles = false;
      if (o.dim === "on") dto.dimTitles = true;
      else if (o.dim === "off") dto.dimTitles = false;
      if (String(o.font || "").trim() !== "") dto.fontName = String(o.font).trim();
      if (String(o.duration ?? "").trim() !== "") {
        const parsedDur = parseInt(String(o.duration).trim(), 10);
        if (!Number.isNaN(parsedDur) && parsedDur >= 0) {
          dto.titleDuration = parsedDur;
        }
      }
      if (String(o.transition || "").trim() !== "") dto.transition = String(o.transition).trim();
    }
    if (typeof tr.beatReactive === "boolean") dto.beatReactive = tr.beatReactive;
    if (Number(tr.trackBpm) > 0) dto.trackBpm = Number(tr.trackBpm);
    if (Number(tr.motionSubtlety) > 0) dto.motionSubtlety = Number(tr.motionSubtlety);
    if (tr.isLoop) dto.isLoop = true;
    if (tr.loopProvider) dto.loopProvider = tr.loopProvider;
    if (tr.loopModel) dto.loopModel = tr.loopModel;
    if (tr.mediaName && tr.mediaSource !== "id3") dto.mediaName = tr.mediaName;
    return dto;
  });
}

export function buildEstimatePayload(sched) {
  const info = detectRenderingPath();
  const localAllowed = Boolean(!state.health || state.health.localPathsAllowed);
  const audioDir = state.tracksMode === "local" ? ($("audio-dir-input").value.trim() || "./tracks") : "./tracks";
  const outDir = localAllowed ? $("out-dir-input").value.trim() : "";
  const out = normalizeFilename($("out-path-input").value, ".mp4", "output.mp4");
  const timestamps = normalizeFilename($("timestamps-path-input").value, ".txt", "timestamps.txt");
  const useBackdropLoop = Boolean(state.backdropLoopActive && state.backdropLoopUrl && (state.bgMode === "upload" || state.bgMode === "local"));
  const hasAnyLoop = useBackdropLoop || state.tracks.some((tr) => Boolean(tr.isLoop));
  const hasAnyBeat = state.tracks.some((tr) => Boolean(tr.beatReactive));
  const loopProv = state.backdropLoopProvider || (state.tracks.find((tr) => tr.loopProvider && tr.loopProvider !== "local")?.loopProvider) || "";
  const loopModel = state.backdropLoopModel || (state.tracks.find((tr) => tr.loopModel)?.loopModel) || "";

  let previewOnly = !sched || !sched.validCrossfade || state.tracks.length === 0 || !info.path;
  const payload = {
    previewOnly: false,
    audioDir,
    outDir,
    out,
    timestamps,
    bgMode: state.bgMode,
    layer0Mode: state.bgMode,
    crossfade: Number($("crossfade-slider").value) || 0,
    normalize: $("normalize-toggle").checked,
    overlayTitles: $("overlay-toggle").checked,
    titleDuration: Math.max(0, Math.round(Number($("title-duration-input").value) || 0)),
    fontName: $("font-name-input").value.trim() || "Arial",
    shuffle: $("shuffle-toggle").checked,
    dimTitles: Boolean(state.dimTitles),
    segmented: state.perTrackEnabled,
    trackMediaLayout: state.trackMediaLayout,
    artCardPosition: effectiveMixArtCardPosition(),
    artCardSize: effectiveMixArtCardSize(),
    trackTransition: state.trackTransition,
    useBackdropLoop,
    animateLoops: hasAnyLoop,
    beatReactive: hasAnyBeat,
    loopProvider: loopProv,
    loopModel,
    sound: getSoundCLISpec(),
  };

  if (state.sessionId && state.tracks.length > 0) {
    payload.sessionId = state.sessionId;
    payload.trackIds = state.tracks.map((t) => t.id);
    if (state.perTrackEnabled) {
      payload.trackOverrides = buildTrackOverridesPayload();
    }
  } else if (state.tracks.length > 0) {
    payload.trackDurations = state.tracks.map((t) => t.duration);
  }

  if (state.bgMode === "black") {
    payload.visualizer = "black";
    payload.visualizerResolution = state.visualizerResolution;
  } else if (state.bgMode === "visualizer") {
    if (!getPreset(state.visualizer).available) {
      previewOnly = true;
    }
    const thPayload = effectiveThemePayload();
    payload.visualizer = state.visualizer;
    payload.visualizerTheme = thPayload.visualizerTheme;
    if (thPayload.visualizerPrimary) payload.visualizerPrimary = thPayload.visualizerPrimary;
    if (thPayload.visualizerSecondary) payload.visualizerSecondary = thPayload.visualizerSecondary;
    if (thPayload.visualizerBg) payload.visualizerBg = thPayload.visualizerBg;
    payload.visualizerResolution = state.visualizerResolution;
    payload.visualizerPosition = state.visualizerPosition;
    payload.visualizerSize = effectiveVisualizerSize();
    payload.visualizerGlow = state.visualizerGlow;
    payload.visualizerBrightness = state.visualizerBrightness;
    payload.fadeToBlackMinutes = state.visualizer === "black" ? 0 : state.fadeToBlackMin;
  } else if (state.bgMode === "upload") {
    if (!useBackdropLoop) {
      if (!state.bgFile) {
        previewOnly = true;
      } else {
        payload.bgName = state.bgFile.name;
        if (state.bgMeta) {
          payload.bgMeta = state.bgMeta;
        }
      }
    }
  } else if (state.bgMode === "local") {
    const bgPath = $("bg-path-input").value.trim();
    if (!useBackdropLoop) {
      if (!localAllowed || !bgPath) {
        previewOnly = true;
      }
      if (localAllowed && bgPath) {
        payload.bgPath = bgPath;
      }
    } else if (localAllowed && bgPath) {
      payload.bgPath = bgPath;
    }
  }

  payload.previewOnly = previewOnly;
  return payload;
}

export function scheduleEstimate(force) {
  const sched = computeSchedule();
  const payload = buildEstimatePayload(sched);
  const key = JSON.stringify(payload);
  if (!force && key === state.lastEstimateKey) {
    return;
  }
  state.lastEstimateKey = key;
  clearTimeout(state.estimateTimer);
  const delay = force ? 0 : 140;
  state.estimateTimer = setTimeout(() => {
    fetchEstimate(payload);
  }, delay);
}

function applyPreviewResponse(data, isPreviewOnly, payloadKey) {
  state.estimate = isPreviewOnly ? null : data;
  if (typeof payloadKey === "string") {
    state.lastResolvedEstimateKey = payloadKey;
  }
  if (typeof data.cliCommand === "string") {
    state.cliCommand = data.cliCommand;
    const cliEl = $("cli-preview");
    if (cliEl) cliEl.textContent = data.cliCommand;
  }
  if (data.manifest) {
    state.previewManifest = data.manifest;
  }
  if (data.stage) {
    state.stagePreview = data.stage;
  }
  renderEstimateUI();
  renderStage();
  renderStageFpsMeta(detectRenderingPath());
}

export async function fetchEstimate(payload) {
  const seq = ++state.estimateSeq;
  const payloadKey = JSON.stringify(payload);
  try {
    let res = await fetch("/api/estimate", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: payloadKey,
    });
    if (!res.ok && !payload.previewOnly) {
      if (seq !== state.estimateSeq) return null;
      res = await fetch("/api/estimate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...payload, previewOnly: true }),
      });
      if (!res.ok) {
        if (seq === state.estimateSeq) state.lastEstimateKey = "";
        return null;
      }
      const fallbackData = await res.json();
      if (seq !== state.estimateSeq) return null;
      applyPreviewResponse(fallbackData, true, payloadKey);
      return fallbackData;
    }
    if (!res.ok) {
      if (seq === state.estimateSeq) state.lastEstimateKey = "";
      return null;
    }
    const data = await res.json();
    if (seq !== state.estimateSeq) return null;
    applyPreviewResponse(data, Boolean(payload.previewOnly), payloadKey);
    return data;
  } catch {
    if (seq === state.estimateSeq) state.lastEstimateKey = "";
    return null;
  }
}

export function syncOutputTargetsUI() {
  const out = normalizeFilename($("out-path-input").value, ".mp4", "output.mp4");
  const ts = normalizeFilename($("timestamps-path-input").value, ".txt", "timestamps.txt");
  const targetEl = $("render-btn-target");
  if (targetEl) targetEl.textContent = baseName(out);
  const cliEl = $("cli-preview");
  if (cliEl && state.cliCommand) {
    cliEl.textContent = state.cliCommand;
  }
  if (state.lastCompleteJob) {
    $("download-output-link").download = baseName(out) || state.lastCompleteJob.outputName || "output.mp4";
    $("download-ts-link").download = baseName(ts) || state.lastCompleteJob.timestampsName || "timestamps.txt";
  }
}

export async function downloadManifestJSON() {
  const payload = buildEstimatePayload(computeSchedule());
  const key = JSON.stringify(payload);
  if (!state.previewManifest || state.lastResolvedEstimateKey !== key) {
    clearTimeout(state.estimateTimer);
    state.lastEstimateKey = key;
    await fetchEstimate(payload);
  }
  if (!state.previewManifest || state.lastResolvedEstimateKey !== key) {
    appendLog("Manifest preview unavailable right now; check your Mix configuration.");
    return;
  }
  const blob = new Blob([JSON.stringify(state.previewManifest, null, 2)], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = "track_media_manifest.json";
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function renderEstimateUI() {
  const strip = $("estimate-strip");
  const pill = $("estimate-pill");
  const legend = $("estimate-legend");
  const segAudio = $("cost-seg-audio");
  const segVideo = $("cost-seg-video");
  const btnEst = $("render-btn-est");
  if (!strip || !pill || !legend || !segAudio || !segVideo) return;

  const est = state.estimate;
  if (!est || !(est.pointSec > 0)) {
    strip.hidden = true;
    if (btnEst) btnEst.textContent = "";
    return;
  }

  strip.hidden = false;
  const lowStr = formatDurationHuman(est.lowSec);
  const highStr = formatDurationHuman(est.highSec);
  const pointStr = formatDurationHuman(est.pointSec);
  const pathBadge = est.segmented ? `${est.renderingPath} · Segmented` : est.renderingPath;
  pill.textContent = `Est. ~${lowStr} – ${highStr} · ${pathBadge}`;

  const rawAudioW = est.weights && typeof est.weights.audio === "number" ? est.weights.audio : 0.5;
  const audioPct = Math.max(0, Math.min(100, Math.round(rawAudioW * 100)));
  const videoPct = Math.max(0, 100 - audioPct);
  legend.textContent = `Audio ${audioPct}% · Video ${videoPct}%`;
  segAudio.style.width = `${audioPct}%`;
  segVideo.style.width = `${videoPct}%`;
  if (btnEst) {
    btnEst.textContent = ` (Est. ~${pointStr})`;
  }
}

function resetTelemetry() {
  state.lastCompleteJob = null;
  $("progress-fill").style.width = "0%";
  $("telemetry-state").textContent = "Running";
  setTelemetryTabBadge("Running", "is-running");
  const accEl = $("telemetry-accuracy");
  if (accEl) {
    accEl.hidden = true;
    accEl.textContent = "";
  }
  $("download-bar").hidden = true;
  $("save-lan-folder-btn").hidden = true;
  $("save-lan-folder-btn").textContent = "Save to Folder…";
  $("save-lan-folder-btn").disabled = false;
  document.querySelectorAll("#step-list li").forEach((li) => {
    li.classList.remove("is-active", "is-done", "is-error");
  });
}

function markStep(stepNum, isDone) {
  document.querySelectorAll("#step-list li").forEach((li) => {
    const n = Number(li.dataset.step);
    if (n < stepNum) {
      li.classList.remove("is-active");
      li.classList.add("is-done");
    } else if (n === stepNum) {
      li.classList.toggle("is-done", Boolean(isDone));
      li.classList.toggle("is-active", !isDone);
    }
  });
}

export async function startRender() {
  if (state.rendering) return;
  if (soundPrefs.enabled) {
    unlockSoundAudioContext();
  }
  if (state.eventSource) {
    state.eventSource.close();
    state.eventSource = null;
  }

  const outVal = normalizeFilename($("out-path-input").value, ".mp4", "output.mp4");
  const tsVal = normalizeFilename($("timestamps-path-input").value, ".txt", "timestamps.txt");
  $("out-path-input").value = outVal;
  $("timestamps-path-input").value = tsVal;

  const localAllowed = Boolean(state.health && state.health.localPathsAllowed);
  const outDirVal = localAllowed ? $("out-dir-input").value.trim() : "";

  state.rendering = true;
  resetTelemetry();
  setRightTab("telemetry");
  $("telemetry-log").textContent = "Submitting Mix configuration…";
  renderAll();

  const cfgPayload = {
    sessionId: state.sessionId,
    trackIds: state.tracks.map((t) => t.id),
    bgMode: state.bgMode,
    layer0Mode: state.bgMode,
    bgPath: state.bgMode === "local" ? $("bg-path-input").value.trim() : "",
    outDir: outDirVal,
    out: outVal,
    timestamps: tsVal,
    crossfade: Number($("crossfade-slider").value) || 0,
    normalize: $("normalize-toggle").checked,
    overlayTitles: $("overlay-toggle").checked,
    titleDuration: Math.max(0, Math.round(Number($("title-duration-input").value) || 0)),
    fontName: $("font-name-input").value.trim() || "Arial",
    shuffle: $("shuffle-toggle").checked,
    visualizer: state.bgMode === "visualizer" ? state.visualizer : (state.bgMode === "black" ? "black" : ""),
    ...effectiveThemePayload(),
    visualizerResolution: state.visualizerResolution,
    visualizerPosition: state.visualizerPosition,
    visualizerSize: effectiveVisualizerSize(),
    visualizerGlow: state.visualizerGlow,
    visualizerBrightness: state.visualizerBrightness,
    fadeToBlackMinutes: (state.bgMode === "black" || state.visualizer === "black") ? 0 : state.fadeToBlackMin,
    dimTitles: state.dimTitles,
    segmented: state.perTrackEnabled,
    trackMediaLayout: state.trackMediaLayout,
    artCardPosition: effectiveMixArtCardPosition(),
    artCardSize: effectiveMixArtCardSize(),
    trackTransition: state.trackTransition,
    trackOverrides: buildTrackOverridesPayload(),
    useBackdropLoop: Boolean(state.backdropLoopActive && state.backdropLoopUrl && (state.bgMode === "upload" || state.bgMode === "local")),
  };

  try {
    let res;
    if (state.bgMode === "upload" && state.bgFile && !cfgPayload.useBackdropLoop) {
      const fd = new FormData();
      fd.append("config", JSON.stringify(cfgPayload));
      fd.append("bg", state.bgFile, state.bgFile.name);
      res = await fetch("/api/render", { method: "POST", body: fd });
    } else {
      res = await fetch("/api/render", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(cfgPayload),
      });
    }

    const data = await res.json();
    if (!res.ok) {
      throw new Error(data.error || "Failed to start Mix render");
    }

    appendLog(`Job ${data.jobId} started (${data.renderingPath}).`);
    subscribeSSE(data.eventsUrl);
  } catch (err) {
    state.rendering = false;
    $("telemetry-state").textContent = "Error";
    setTelemetryTabBadge("Error", "is-error");
    appendLog(`Error: ${err.message}`);
    renderAll();
  }
}

function subscribeSSE(eventsUrl) {
  const es = new EventSource(eventsUrl);
  state.eventSource = es;

  es.addEventListener("step", (e) => {
    const payload = JSON.parse(e.data);
    markStep(payload.step, false);
    const pct = payload.progress || 0;
    $("progress-fill").style.width = `${pct}%`;
    if (typeof payload.remainingSec === "number" && payload.remainingSec >= 0) {
      const remText = `~${formatDurationHuman(payload.remainingSec)}`;
      $("telemetry-state").textContent = `Running · ${pct}% · ${remText} left`;
      setTelemetryTabBadge(`${pct}% · ${remText}`, "is-running");
    } else {
      $("telemetry-state").textContent = `Running · ${pct}%`;
      setTelemetryTabBadge(`${pct}%`, "is-running");
    }
    appendLog(payload.message);
  });

  es.addEventListener("progress", (e) => {
    const payload = JSON.parse(e.data);
    const pct = Math.max(0, Math.min(99, Number(payload.progress) || 0));
    $("progress-fill").style.width = `${pct}%`;
    const parts = ["Running", `${pct}%`];
    if (payload.speed) {
      parts.push(payload.speed);
    }
    let badgeText = `${pct}%`;
    if (typeof payload.remainingSec === "number" && payload.remainingSec >= 0) {
      const remText = `~${formatDurationHuman(payload.remainingSec)}`;
      parts.push(`${remText} left`);
      badgeText = `${pct}% · ${remText}`;
    }
    $("telemetry-state").textContent = parts.join(" · ");
    setTelemetryTabBadge(badgeText, "is-running");
  });

  es.addEventListener("log", (e) => {
    const payload = JSON.parse(e.data);
    appendLog(payload.message);
  });

  es.addEventListener("complete", (e) => {
    const payload = JSON.parse(e.data);
    es.close();
    state.eventSource = null;
    state.rendering = false;
    state.lastCompleteJob = payload;
    markStep(6, true);
    $("progress-fill").style.width = "100%";
    $("telemetry-state").textContent = `Complete (${payload.renderingPath})`;
    setTelemetryTabBadge("Done", "is-done");
    if (typeof payload.estimatedSec === "number" && payload.estimatedSec > 0 && typeof payload.actualSec === "number") {
      const diffPct = Math.round(((payload.actualSec - payload.estimatedSec) / payload.estimatedSec) * 100);
      const sign = diffPct > 0 ? "+" : "";
      const accText = `Estimated ~${formatDurationHuman(payload.estimatedSec)} · Actual ${formatDurationHuman(payload.actualSec)} (${sign}${diffPct}%)`;
      const accEl = $("telemetry-accuracy");
      if (accEl) {
        accEl.textContent = accText;
        accEl.hidden = false;
      }
      appendLog(accText);
    }
    if (payload.timestampsText) {
      $("chapters-preview").textContent = payload.timestampsText;
    }
    const outLink = $("download-output-link");
    outLink.href = payload.outputUrl;
    outLink.download = payload.outputName || "output.mp4";
    const tsLink = $("download-ts-link");
    tsLink.href = payload.timestampsUrl;
    tsLink.download = payload.timestampsName || "timestamps.txt";

    const saveBtn = $("save-lan-folder-btn");
    saveBtn.hidden = !canSaveToLanFolder();
    saveBtn.textContent = "Save to Folder…";
    saveBtn.disabled = false;

    $("download-bar").hidden = false;
    renderAll();
    scheduleEstimate(true);
    playCompletionSound("complete");
  });

  es.addEventListener("error", (e) => {
    if (e.data) {
      const payload = JSON.parse(e.data);
      appendLog(`Render failed: ${payload.message}`);
      playCompletionSound("error");
    } else {
      appendLog("Telemetry connection closed.");
    }
    document.querySelectorAll("#step-list li.is-active").forEach((li) => {
      li.classList.remove("is-active");
      li.classList.add("is-error");
    });
    es.close();
    state.eventSource = null;
    state.rendering = false;
    $("telemetry-state").textContent = "Failed";
    setTelemetryTabBadge("Failed", "is-error");
    renderAll();
  });
}

export async function saveToLanFolder() {
  if (!state.lastCompleteJob || !canSaveToLanFolder()) return;
  let dirHandle;
  try {
    dirHandle = await window.showDirectoryPicker({ mode: "readwrite" });
  } catch (err) {
    if (err && err.name === "AbortError") return;
    appendLog(`Save error: ${err ? err.message : "directory picker failed"}`);
    return;
  }

  const saveBtn = $("save-lan-folder-btn");
  saveBtn.disabled = true;
  saveBtn.textContent = "Saving…";

  const outName = baseName(normalizeFilename($("out-path-input").value, ".mp4", state.lastCompleteJob.outputName || "output.mp4"));
  const tsName = baseName(normalizeFilename($("timestamps-path-input").value, ".txt", state.lastCompleteJob.timestampsName || "timestamps.txt"));

  try {
    await writeResponseToFileHandle(dirHandle, outName, state.lastCompleteJob.outputUrl);
    await writeResponseToFileHandle(dirHandle, tsName, state.lastCompleteJob.timestampsUrl);
    saveBtn.textContent = `Saved to ${dirHandle.name || "Folder"}`;
    appendLog(`Saved ${outName} and ${tsName} to folder "${dirHandle.name || "selected"}".`);
  } catch (err) {
    saveBtn.textContent = "Save to Folder…";
    appendLog(`Save error: ${err.message}`);
  } finally {
    saveBtn.disabled = false;
  }
}

async function writeResponseToFileHandle(dirHandle, fileName, url) {
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error(`download ${fileName} failed (${res.status})`);
  }
  const fh = await dirHandle.getFileHandle(fileName, { create: true });
  const writable = await fh.createWritable();
  if (res.body && typeof res.body.pipeTo === "function") {
    await res.body.pipeTo(writable);
    return;
  }
  const blob = await res.blob();
  await writable.write(blob);
  await writable.close();
}

setAuditionBarRenderer(renderAuditionBar);
