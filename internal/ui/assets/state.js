// Shared state, catalogs, and pure scheduling/geometry helpers (leaf ES module).

export const THEME_KEY = "ytmix_theme";
export const VIZ_PAGE_SIZE = 6;
export let VIDEO_EXTS = new Set([".mp4", ".mov", ".gif"]);
export let IMAGE_EXTS = new Set([".jpg", ".jpeg", ".png", ".webp"]);

export const PRESET_THUMBS = {
  black: '<rect x="1" y="1" width="42" height="24" fill="#000000" stroke="#2D2F2E" stroke-width="1"/><path d="M25 8 A6 6 0 1 0 29 17 A4.8 4.8 0 1 1 25 8 Z" fill="#6B6254"/>',
  ember: '<ellipse cx="22" cy="14" rx="16" ry="5" fill="#7C2D12" fill-opacity="0.55"/><path d="M5 14 Q14 10 22 14 T39 14" fill="none" stroke="#B45309" stroke-width="2"/>',
  "night-line": '<path d="M3 19 Q10 17 16 19 T28 19 T41 19" fill="none" stroke="#475569" stroke-width="1.4"/>',
  "night-fog": '<ellipse cx="14" cy="22" rx="11" ry="7" fill="#7C2D12" fill-opacity="0.55"/><ellipse cx="29" cy="22" rx="11" ry="6" fill="#312E81" fill-opacity="0.55"/>',
  "lunar-halo": '<circle cx="22" cy="13" r="7" fill="none" stroke="#9A7648" stroke-width="2.5" stroke-opacity="0.55"/><circle cx="22" cy="13" r="7" fill="none" stroke="#C8AF8A" stroke-width="0.9" stroke-opacity="0.65"/>',
  bars: '<rect x="5" y="14" width="4" height="9" fill="currentColor"/><rect x="11" y="7" width="4" height="16" fill="currentColor"/><rect x="17" y="10" width="4" height="13" fill="currentColor"/><rect x="23" y="4" width="4" height="19" fill="currentColor"/><rect x="29" y="12" width="4" height="11" fill="currentColor"/><rect x="35" y="16" width="4" height="7" fill="currentColor"/>',
  waves: '<path d="M3 13 Q8 4 12 13 T21 13 T30 13 T41 13" fill="none" stroke="currentColor" stroke-width="2"/><line x1="3" y1="13" x2="41" y2="13" stroke="currentColor" stroke-opacity="0.35"/>',
  cqt: '<rect x="4" y="15" width="3" height="6" fill="currentColor"/><rect x="9" y="9" width="3" height="12" fill="currentColor"/><rect x="14" y="5" width="3" height="16" fill="currentColor"/><rect x="19" y="11" width="3" height="10" fill="currentColor"/><rect x="24" y="7" width="3" height="14" fill="currentColor"/><rect x="29" y="13" width="3" height="8" fill="currentColor"/><rect x="34" y="10" width="3" height="11" fill="currentColor"/><line x1="4" y1="22" x2="40" y2="22" stroke="#E8BE5A" stroke-width="1.5"/>',
  radial: '<circle cx="22" cy="13" r="8" fill="none" stroke="currentColor" stroke-width="1.4" stroke-opacity="0.45"/><path d="M22 4 L26 11 L32 13 L25 16 L22 22 L19 16 L12 13 L18 10 Z" fill="none" stroke="currentColor" stroke-width="1.5"/>',
  spectrogram: '<rect x="4" y="5" width="36" height="4" fill="currentColor" fill-opacity="0.25"/><rect x="4" y="10" width="36" height="5" fill="currentColor" fill-opacity="0.55"/><rect x="4" y="16" width="36" height="5" fill="currentColor" fill-opacity="0.9"/>',
  "3dscope": '<path d="M4 20 Q14 14 22 18 T40 15" fill="none" stroke="currentColor" stroke-width="1.5"/><path d="M9 15 Q17 10 23 13 T35 11" fill="none" stroke="currentColor" stroke-opacity="0.65" stroke-width="1.3"/><path d="M14 10 Q20 7 24 9 T31 8" fill="none" stroke="currentColor" stroke-opacity="0.4" stroke-width="1.1"/>',
  histogram: '<path d="M4 21 L12 21 L18 11 L22 5 L26 11 L32 21 L40 21" fill="currentColor" fill-opacity="0.35" stroke="currentColor" stroke-width="1.4"/>',
  phase: '<line x1="22" y1="3" x2="22" y2="23" stroke="#E8BE5A" stroke-width="1" stroke-dasharray="2 2"/><path d="M20 5 L26 9 L17 13 L25 17 L21 21" fill="none" stroke="currentColor" stroke-width="1.7"/>',
  vu: '<rect x="5" y="7" width="28" height="4" rx="1" fill="currentColor"/><rect x="5" y="15" width="22" height="4" rx="1" fill="#E8BE5A"/><line x1="36" y1="6" x2="36" y2="20" stroke="currentColor" stroke-width="1.5"/>',
};

export let PRESETS = [
  { id: "black", name: "Pure Blackout Screen", filter: "color=c=black", category: "dark", description: "True #000000 pitch-black screen (2 fps)", isDark: true, available: true },
  { id: "ember", name: "Dim Ember Pulse", filter: "showwaves+gblur", category: "dark", description: "Soft warm fireplace ember breath", isDark: true, available: true },
  { id: "night-line", name: "Midnight Whisper Line", filter: "showwaves+pad", category: "dark", description: "Ultra-dim thin hairline on OLED black", isDark: true, available: true },
  { id: "night-fog", name: "Sub-Bass Night Fog", filter: "showfreqs+gblur", category: "dark", description: "Blurred low ambient horizon glow", isDark: true, available: true },
  { id: "lunar-halo", name: "Dim Lunar Halo", filter: "avectorscope+gblur", category: "dark", description: "Faint slow-breathing halo in pitch black", isDark: true, available: true },
  { id: "bars", name: "Spectrum Bars", filter: "showfreqs", category: "spectrum", description: "Classic vertical EQ bars (log freq)", isDark: false, available: true },
  { id: "waves", name: "Smooth Waveform", filter: "showwaves", category: "wave", description: "Centered horizontal sound wave", isDark: false, available: true },
  { id: "cqt", name: "Musical Piano Spectrum", filter: "showcqt", category: "spectrum", description: "Pitch-spaced bars + harmonic ribbon", isDark: false, available: true },
  { id: "radial", name: "Radial / Stereo Burst", filter: "avectorscope", category: "wave", description: "Circular polar stereo bloom", isDark: false, available: true },
  { id: "spectrogram", name: "Scrolling Spectrogram", filter: "showspectrum", category: "spectrum", description: "Flowing frequency heatmap waterfall", isDark: false, available: true },
  { id: "3dscope", name: "3D Depth Ribbon", filter: "a3dscope", category: "wave", description: "Receding 3D waveform corridor", isDark: false, available: true },
  { id: "histogram", name: "Audio Histogram", filter: "ahistogram", category: "meters", description: "Stereo amplitude density + waterfall", isDark: false, available: true },
  { id: "phase", name: "Stereo Phase Meter", filter: "aphasemeter", category: "meters", description: "L/R correlation trace + median line", isDark: false, available: true },
  { id: "vu", name: "Studio VU Meters", filter: "showvolume", category: "meters", description: "Dual-channel L/R console peak bars", isDark: false, available: true },
];

export let THEMES = [
  { id: "studio-mint", name: "Studio Mint & Gold", bg: "#0B0C0D", primary: "#3EE6B5", secondary: "#E8BE5A", glow: "rgba(62, 230, 181, 0.45)" },
  { id: "midnight-cyan", name: "Midnight Cyan", bg: "#070B14", primary: "#38BDF8", secondary: "#818CF8", glow: "rgba(56, 189, 248, 0.45)" },
  { id: "sunset-amber", name: "Sunset Amber", bg: "#120A09", primary: "#FB923C", secondary: "#F43F5E", glow: "rgba(251, 146, 60, 0.45)" },
  { id: "neon-violet", name: "Neon Violet", bg: "#0D0814", primary: "#C084FC", secondary: "#2DD4BF", glow: "rgba(192, 132, 252, 0.45)" },
  { id: "monochrome", name: "Monochrome Paper", bg: "#0A0A0A", primary: "#F3F2EC", secondary: "#949A95", glow: "rgba(243, 242, 236, 0.35)" },
  { id: "oled-ember", name: "OLED Ember (Zero Blue)", bg: "#000000", primary: "#9A3412", secondary: "#5C1E09", glow: "rgba(154, 52, 18, 0.35)" },
  { id: "night-indigo", name: "Deep Night Indigo", bg: "#000000", primary: "#3B4F73", secondary: "#1E293B", glow: "rgba(59, 79, 115, 0.35)" },
  { id: "gold-white", name: "Gold & White", bg: "#0C0B09", primary: "#F8FAFC", secondary: "#EAB308", glow: "rgba(248, 250, 252, 0.42)" },
  { id: "summer-vibe", name: "Summer Vibe", bg: "#081116", primary: "#FACC15", secondary: "#FF6B6B", glow: "rgba(250, 204, 21, 0.45)" },
  { id: "fall-vibe", name: "Fall Vibe", bg: "#130B07", primary: "#D97706", secondary: "#B45309", glow: "rgba(217, 119, 6, 0.45)" },
  { id: "winter-vibe", name: "Winter Vibe", bg: "#070D14", primary: "#BAE6FD", secondary: "#94A3B8", glow: "rgba(186, 230, 253, 0.42)" },
  { id: "spring-vibe", name: "Spring Vibe", bg: "#08120D", primary: "#4ADE80", secondary: "#F9A8D4", glow: "rgba(74, 222, 128, 0.45)" },
];

export let RESOLUTIONS = [
  { id: "1080p", name: "1080p Full HD", width: 1920, height: 1080, description: "1920x1080 · Fast export (~300 MB RAM, default)" },
  { id: "1440p", name: "1440p QHD", width: 2560, height: 1440, description: "2560x1440 · Sharper fullscreen & YouTube VP9 (~490 MB RAM)" },
  { id: "4k", name: "4K UHD", width: 3840, height: 2160, description: "3840x2160 · Max sharpness (~4x slower CPU filter load, large file)" },
];

export const CATEGORY_DEFS = [
  { id: "all", label: "All" },
  { id: "dark", label: "Dark / Sleep" },
  { id: "spectrum", label: "Spectrum" },
  { id: "wave", label: "Wave & 3D" },
  { id: "meters", label: "Meters" },
];

export const state = {
  health: null,
  sessionId: "",
  sessionSource: "",    // "" | "upload" | "local"
  tracksMode: "upload", // "upload" | "local"
  bgMode: "upload",     // "upload" | "local" | "visualizer" | "black"
  tracks: [],           // { id, fileName, displayTitle, duration, ... }
  selectedTrackIdx: 0,
  perTrackEnabled: false,
  trackMediaLayout: "auto",   // "auto" | "fullscreen" | "card"
  trackTransition: "cut",     // "cut" | "dip"
  editingTrackId: "",
  pendingTrackUploadId: "",
  trackMediaError: "",
  dragTrackId: "",
  mediaBustCounter: 0,
  bgFile: null,
  bgObjectUrl: "",
  bgMeta: null,
  backdropLoopUrl: "",
  backdropLoopActive: false,
  backdropLoopProvider: "",
  backdropLoopModel: "",
  previewManifest: null,
  stagePreview: null,
  cliCommand: "",
  soundEnabled: true,
  soundPreset: "chime",
  estimate: null,
  estimateTimer: 0,
  estimateSeq: 0,
  lastEstimateKey: "",
  lastResolvedEstimateKey: "",
  rendering: false,
  eventSource: null,
  lastCompleteJob: null,
  visualizer: "bars",
  visualizerTheme: "studio-mint",
  visualizerBaseTheme: "studio-mint",
  visualizerPrimary: "#3EE6B5",
  visualizerSecondary: "#E8BE5A",
  visualizerBg: "#0B0C0D",
  visualizerResolution: "1080p",
  visualizerPosition: "center",
  visualizerSize: "full",
  visualizerCustomW: 1200,
  visualizerCustomH: 260,
  visualizerCustomUnit: "px",
  artCardPosition: "center",
  artCardSize: "auto",
  artCardCustomPos: "120,80",
  artCardCustomSize: "600x400",
  visualizerGlow: true,
  visualizerBrightness: 100,
  fadeToBlackMin: 0,
  dimTitles: false,
  vizCategory: "all",
  vizPage: 0,
  fadePreviewStartMs: null,
  fadePreviewFactor: 1,
  fadePreviewState: "idle", // "idle" | "fading" | "blackout"
  auditioning: false,
  pickerBusy: false,
  leftTab: "tracks",      // "tracks" | "studio"
  rightTab: "chapters",   // "chapters" | "output" | "telemetry"
  fsModal: {
    open: false,
    mode: "outDir", // "outDir" | "audioDir"
    current: "",
    parent: "",
    roots: [],
    entries: [],
    returnFocusEl: null,
  },
};

export const $ = (id) => (typeof document !== "undefined" ? document.getElementById(id) : null);

export function extOf(name) {
  const idx = name.lastIndexOf(".");
  return idx >= 0 ? name.slice(idx).toLowerCase() : "";
}

export function baseName(path) {
  if (!path) return "";
  const parts = path.replace(/\\/g, "/").split("/");
  return parts[parts.length - 1] || path;
}

export function normalizeFilename(raw, defaultExt, fallback) {
  const trimmed = String(raw || "").trim();
  if (!trimmed || trimmed.endsWith("/") || trimmed.endsWith("\\")) return fallback;
  const base = baseName(trimmed);
  if (!base || base === "." || base === "..") return fallback;
  const dotIdx = base.lastIndexOf(".");
  if (dotIdx === -1) {
    return `${trimmed}${defaultExt}`;
  }
  return trimmed;
}

export function canSaveToLanFolder() {
  return Boolean(
    typeof window !== "undefined" &&
    state.health &&
    !state.health.localPathsAllowed &&
    typeof window.showDirectoryPicker === "function" &&
    window.isSecureContext
  );
}

export function formatTime(sec, forceHours) {
  const s = Math.max(0, Math.round(sec));
  const hrs = Math.floor(s / 3600);
  const mins = Math.floor((s % 3600) / 60);
  const rem = s % 60;
  if (forceHours || hrs > 0) {
    return `${String(hrs).padStart(2, "0")}:${String(mins).padStart(2, "0")}:${String(rem).padStart(2, "0")}`;
  }
  return `${String(mins).padStart(2, "0")}:${String(rem).padStart(2, "0")}`;
}

export function formatDurationHuman(sec) {
  const s = Math.max(0, Math.round(Number(sec) || 0));
  if (s < 60) {
    return `${s}s`;
  }
  const hrs = Math.floor(s / 3600);
  const mins = Math.floor((s % 3600) / 60);
  const rem = s % 60;
  if (hrs > 0) {
    return mins > 0 ? `${hrs}h ${mins}m` : `${hrs}h`;
  }
  return rem > 0 ? `${mins}m ${rem}s` : `${mins}m`;
}

export function getPreset(id) {
  return PRESETS.find((p) => p.id === id) || PRESETS[0];
}

export function normalizeHexInput(raw) {
  const clean = String(raw || "").trim().replace(/^#/, "");
  if (!/^[0-9a-fA-F]{6}$/.test(clean)) return "";
  return `#${clean.toUpperCase()}`;
}

export function hexToGlowRgba(hex) {
  const norm = normalizeHexInput(hex) || "#3EE6B5";
  const r = parseInt(norm.slice(1, 3), 16);
  const g = parseInt(norm.slice(3, 5), 16);
  const b = parseInt(norm.slice(5, 7), 16);
  return `rgba(${r}, ${g}, ${b}, 0.45)`;
}

export function isCustomTheme() {
  return state.visualizerTheme === "custom";
}

export function effectiveThemePayload() {
  if (isCustomTheme()) {
    return {
      visualizerTheme: state.visualizerBaseTheme || "studio-mint",
      visualizerPrimary: normalizeHexInput(state.visualizerPrimary) || "#3EE6B5",
      visualizerSecondary: normalizeHexInput(state.visualizerSecondary) || "#E8BE5A",
      visualizerBg: normalizeHexInput(state.visualizerBg) || "#0B0C0D",
    };
  }
  return {
    visualizerTheme: state.visualizerTheme,
    visualizerPrimary: "",
    visualizerSecondary: "",
    visualizerBg: "",
  };
}

export function getTheme(id) {
  if (id === "custom") {
    const primary = normalizeHexInput(state.visualizerPrimary) || "#3EE6B5";
    const secondary = normalizeHexInput(state.visualizerSecondary) || "#E8BE5A";
    const bg = normalizeHexInput(state.visualizerBg) || "#0B0C0D";
    return {
      id: "custom",
      name: "Custom",
      bg,
      primary,
      secondary,
      glow: hexToGlowRgba(primary),
    };
  }
  return THEMES.find((t) => t.id === id) || THEMES[0];
}

export function getResolution(id) {
  return RESOLUTIONS.find((r) => r.id === id) || RESOLUTIONS[0];
}

export function filteredPresets() {
  if (state.vizCategory === "all") return PRESETS;
  return PRESETS.filter((p) => p.category === state.vizCategory);
}

export function syncVizPageToSelection() {
  const list = filteredPresets();
  const idx = list.findIndex((p) => p.id === state.visualizer);
  if (idx >= 0) {
    state.vizPage = Math.floor(idx / VIZ_PAGE_SIZE);
  } else {
    state.vizPage = 0;
  }
}

export function setBackgroundExts(videoExts, imageExts) {
  if (Array.isArray(videoExts) && videoExts.length > 0) {
    VIDEO_EXTS = new Set(videoExts.map((e) => String(e).toLowerCase()));
  }
  if (Array.isArray(imageExts) && imageExts.length > 0) {
    IMAGE_EXTS = new Set(imageExts.map((e) => String(e).toLowerCase()));
  }
}

export function setPresetsCatalog(next) {
  if (Array.isArray(next) && next.length > 0) PRESETS = next;
}

export function setThemesCatalog(next) {
  if (Array.isArray(next) && next.length > 0) THEMES = next;
}

export function setResolutionsCatalog(next) {
  if (Array.isArray(next) && next.length > 0) RESOLUTIONS = next;
}

export function computeSchedule() {
  const slider = $("crossfade-slider");
  const crossfade = slider ? (Number(slider.value) || 0) : 0;
  if (state.tracks.length === 0) {
    return { starts: [], totalDuration: 0, text: "00:00 Add .mp3 Tracks to preview chapters", validCrossfade: true, minDuration: 0 };
  }

  let minDuration = Infinity;
  const starts = [0];
  for (let i = 0; i < state.tracks.length; i++) {
    if (state.tracks[i].duration < minDuration) {
      minDuration = state.tracks[i].duration;
    }
    if (i > 0) {
      const prev = starts[i - 1] + state.tracks[i - 1].duration - crossfade;
      starts.push(Math.max(0, prev));
    }
  }

  const last = state.tracks.length - 1;
  const totalDuration = starts[last] + state.tracks[last].duration;
  const includeHours = totalDuration >= 3600;
  const lines = state.tracks.map((tr, i) => `${formatTime(starts[i], includeHours)} ${tr.displayTitle}`);
  const validCrossfade = !(crossfade > 0 && state.tracks.length > 1 && crossfade >= minDuration);
  return { starts, totalDuration, text: lines.join("\n"), validCrossfade, minDuration };
}

export function activeBgName() {
  if (state.bgMode === "upload" && state.bgFile) {
    return state.bgFile.name;
  }
  if (state.bgMode === "local") {
    return $("bg-path-input").value.trim();
  }
  return "";
}

export function detectRenderingPath() {
  const ovEl = $("overlay-toggle");
  const overlay = Boolean(ovEl && ovEl.checked);
  if (state.bgMode === "black") {
    const resSpec = getResolution(state.visualizerResolution);
    return {
      path: "Path D",
      kind: "black",
      fpsLabel: overlay ? `${resSpec.id} · 10 fps · -tune stillimage · Pure #000000 Blackout` : `${resSpec.id} · 2 fps · -tune stillimage · Pure #000000 Blackout`,
    };
  }
  if (state.bgMode === "visualizer") {
    const preset = getPreset(state.visualizer);
    const resSpec = getResolution(state.visualizerResolution);
    if (preset.id === "black") {
      return {
        path: "Path D",
        kind: "visualizer",
        fpsLabel: overlay ? `${resSpec.id} · 10 fps · -tune stillimage · Pure #000000 Blackout` : `${resSpec.id} · 2 fps · -tune stillimage · Pure #000000 Blackout`,
      };
    }
    return {
      path: "Path D",
      kind: "visualizer",
      fpsLabel: `${resSpec.id} · 30 fps · FFmpeg ${preset.filter}`,
    };
  }

  if (state.backdropLoopActive && state.backdropLoopUrl && (state.bgMode === "upload" || state.bgMode === "local")) {
    return {
      path: overlay ? "Path B" : "Path A",
      kind: "video",
      fpsLabel: overlay ? "Native FPS · Burned .ass" : "30 fps · Stream Copy Loop",
    };
  }

  const bgName = activeBgName();
  const ext = extOf(bgName);
  if (VIDEO_EXTS.has(ext)) {
    return {
      path: overlay ? "Path B" : "Path A",
      kind: "video",
      fpsLabel: overlay ? "Native FPS · Burned .ass" : "30 fps · Stream Copy Loop",
    };
  }
  if (IMAGE_EXTS.has(ext)) {
    return {
      path: "Path C",
      kind: "image",
      fpsLabel: overlay ? "10 fps · -tune stillimage" : "2 fps · -tune stillimage",
    };
  }
  return { path: "", kind: "", fpsLabel: "Select Background Visual or Auto Visualizer" };
}

export function initTheme() {
  if (typeof localStorage === "undefined" || typeof document === "undefined") return;
  const saved = localStorage.getItem(THEME_KEY);
  const theme = saved === "light" ? "light" : "dark";
  applyTheme(theme);
  $("theme-toggle").addEventListener("click", () => {
    const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
    applyTheme(next);
    localStorage.setItem(THEME_KEY, next);
  });
}

export function applyTheme(theme) {
  if (typeof document === "undefined") return;
  document.documentElement.dataset.theme = theme;
  $("theme-label").textContent = theme === "dark" ? "Studio Paper" : "Obsidian Chassis";
}

export function ensureTrackOverrides(tr) {
  if (!tr) return null;
  if (!tr.vizOverride) {
    tr.vizOverride = {
      preset: state.visualizer || "bars",
      theme: state.visualizerTheme || "studio-mint",
      primaryColor: state.visualizerPrimary || "#3EE6B5",
      secondaryColor: state.visualizerSecondary || "#E8BE5A",
      bgColor: state.visualizerBg || "#0B0C0D",
      position: state.visualizerPosition || "center",
      size: state.visualizerSize || "full",
      customW: state.visualizerCustomW || 1200,
      customH: state.visualizerCustomH || 260,
      customUnit: state.visualizerCustomUnit || "px",
      glow: state.visualizerGlow !== false,
      brightness: Number(state.visualizerBrightness) || 100,
    };
  }
  if (!tr.artCardOverride) {
    tr.artCardOverride = {
      position: "",
      size: "",
      customPos: state.artCardCustomPos || "120,80",
      customSize: state.artCardCustomSize || "600x400",
    };
  }
  if (!tr.overlayOverride) {
    tr.overlayOverride = {
      show: "inherit",
      dim: "inherit",
      font: "",
      duration: "",
      transition: "",
    };
  }
  return tr;
}

export function hasTrackArtCardOverride(tr) {
  if (!tr || !tr.artCardOverride) return false;
  return String(tr.artCardOverride.position || "").trim() !== "" ||
    String(tr.artCardOverride.size || "").trim() !== "";
}

export function hasTrackOverlayOverride(tr) {
  if (!tr || !tr.overlayOverride) return false;
  const o = tr.overlayOverride;
  return o.show !== "inherit" ||
    o.dim !== "inherit" ||
    String(o.font || "").trim() !== "" ||
    String(o.duration ?? "").trim() !== "" ||
    String(o.transition || "").trim() !== "";
}

export function isTrackCustomized(tr) {
  if (!tr) return false;
  return tr.mediaSource === "visualizer" ||
    tr.mediaSource === "upload" ||
    tr.mediaSource === "local" ||
    Boolean(tr.isLoop) ||
    Boolean(tr.layerModePinned) ||
    Boolean(tr.explicitEmpty) ||
    hasTrackArtCardOverride(tr) ||
    hasTrackOverlayOverride(tr);
}

export function minVisualizerPctForRes(res) {
  const r = res || getResolution(state.visualizerResolution);
  const w = r.width || 1920;
  const h = r.height || 1080;
  return {
    minW: Math.max(1, Math.ceil((160 / w) * 10000) / 100),
    minH: Math.max(1, Math.ceil((90 / h) * 10000) / 100),
  };
}

export function effectiveTrackVisualizerSize(viz) {
  if (!viz) return "full";
  if (viz.size === "custom") {
    const res = getResolution(state.visualizerResolution);
    if (viz.customUnit === "%") {
      const { minW, minH } = minVisualizerPctForRes(res);
      const pw = Math.min(100, Math.max(minW, Number(viz.customW) || 50));
      const ph = Math.min(100, Math.max(minH, Number(viz.customH) || 30));
      return `${pw}%x${ph}%`;
    }
    const cw = Math.min(res.width, Math.max(160, Math.floor((Number(viz.customW) || 1200) / 2) * 2));
    const ch = Math.min(res.height, Math.max(90, Math.floor((Number(viz.customH) || 260) / 2) * 2));
    return `${cw}x${ch}`;
  }
  return viz.size || "full";
}

export function effectiveMixArtCardPosition() {
  if (state.artCardPosition === "custom") {
    return String(state.artCardCustomPos || "").trim() || "120,80";
  }
  return state.artCardPosition || "center";
}

export function effectiveMixArtCardSize() {
  if (state.artCardSize === "custom") {
    return String(state.artCardCustomSize || "").trim() || "600x400";
  }
  return state.artCardSize || "auto";
}

export function effectiveTrackArtCardPosition(tr) {
  if (tr && tr.artCardOverride && tr.artCardOverride.position) {
    if (tr.artCardOverride.position === "custom") {
      return String(tr.artCardOverride.customPos || "").trim() || "120,80";
    }
    return tr.artCardOverride.position;
  }
  return "";
}

export function effectiveTrackArtCardSize(tr) {
  if (tr && tr.artCardOverride && tr.artCardOverride.size) {
    if (tr.artCardOverride.size === "custom") {
      return String(tr.artCardOverride.customSize || "").trim() || "600x400";
    }
    return tr.artCardOverride.size;
  }
  return "";
}

export function artCardUsesTopTitleOverlay(pos) {
  return String(pos || "").trim().toLowerCase() === "bottom-left";
}

export function parsePxOrPctTokenJS(raw, canvasDim, allowZero) {
  const tok = String(raw || "").trim();
  if (!tok) return null;
  if (tok.endsWith("%")) {
    const pct = Number(tok.slice(0, -1).trim());
    if (!Number.isFinite(pct)) return null;
    if (allowZero ? (pct < 0 || pct > 100) : (pct <= 0 || pct > 100)) return null;
    return Math.round((canvasDim * pct) / 100);
  }
  if (!/^-?\d+$/.test(tok)) return null;
  const v = parseInt(tok, 10);
  if (Number.isNaN(v)) return null;
  return v;
}

export function resolveArtCardRectJS(canvasW, canvasH, posStr, sizeStr) {
  const even = (v) => Math.max(2, Math.floor(v / 2) * 2);
  const w = even(canvasW || 1920);
  const h = even(canvasH || 1080);
  const borderTotal = 4;
  const minDim = 64;
  const posKey = String(posStr || "center").trim().toLowerCase() || "center";
  const sizeKey = String(sizeStr || "auto").trim().toLowerCase() || "auto";
  const isCorner = ["top-left", "top-right", "bottom-left", "bottom-right"].includes(posKey);
  const namedPos = ["center", "left-half", "right-half", "top-left", "top-right", "bottom-left", "bottom-right"].includes(posKey);

  let isCustomPos = false;
  let customX = 0;
  let customY = 0;
  if (!namedPos && posKey.includes(",")) {
    const parts = posKey.split(",");
    if (parts.length === 2) {
      const px = parsePxOrPctTokenJS(parts[0], w, true);
      const py = parsePxOrPctTokenJS(parts[1], h, true);
      if (px !== null && py !== null && px >= 0 && py >= 0 && px <= w && py <= h) {
        isCustomPos = true;
        customX = Math.floor(px / 2) * 2;
        customY = Math.floor(py / 2) * 2;
      }
    }
  }

  const sizeRatios = { large: 0.64, medium: 0.48, small: 0.30 };
  let boxW;
  let boxH;
  if (sizeKey === "auto" || sizeRatios[sizeKey] !== undefined) {
    const pct = sizeKey === "auto" ? (isCorner ? 0.30 : 0.64) : sizeRatios[sizeKey];
    const side = pct === 0.64 ? even(Math.floor((h * 64) / 100)) : even(Math.round(h * pct));
    boxW = Math.max(minDim, Math.min(side, Math.min(w, h)));
    boxH = boxW;
  } else {
    const parts = sizeKey.replace("×", "x").split("x");
    const pw = parts.length === 2 ? parsePxOrPctTokenJS(parts[0], w, false) : null;
    const ph = parts.length === 2 ? parsePxOrPctTokenJS(parts[1], h, false) : null;
    if (pw !== null && ph !== null && pw >= minDim && ph >= minDim && pw <= w && ph <= h) {
      boxW = Math.max(minDim, Math.min(w, even(pw)));
      boxH = Math.max(minDim, Math.min(h, even(ph)));
    } else {
      const pct = isCorner ? 0.30 : 0.64;
      const side = pct === 0.64 ? even(Math.floor((h * 64) / 100)) : even(Math.round(h * pct));
      boxW = side;
      boxH = side;
    }
  }

  const maxInnerW = even(w - borderTotal);
  const maxInnerH = even(h - borderTotal);
  boxW = Math.max(minDim, Math.min(boxW, maxInnerW));
  boxH = Math.max(minDim, Math.min(boxH, maxInnerH));
  const outerW = boxW + borderTotal;
  const outerH = boxH + borderTotal;
  const marginX = even(Math.round(w * 0.05));
  const marginY = even(Math.round(h * 0.05));

  let x = Math.floor((w - outerW) / 2);
  let y = Math.floor((h - outerH) / 2);
  if (isCustomPos) {
    x = customX;
    y = customY;
  } else if (posKey === "left-half") {
    x = Math.floor((w / 2 - outerW) / 2);
  } else if (posKey === "right-half") {
    x = Math.floor(w / 2 + (w / 2 - outerW) / 2);
  } else if (posKey === "top-left") {
    x = marginX;
    y = marginY;
  } else if (posKey === "top-right") {
    x = w - outerW - marginX;
    y = marginY;
  } else if (posKey === "bottom-left") {
    x = marginX;
    y = h - outerH - marginY;
  } else if (posKey === "bottom-right") {
    x = w - outerW - marginX;
    y = h - outerH - marginY;
  }

  x = Math.max(0, Math.min(x, w - outerW));
  y = Math.max(0, Math.min(y, h - outerH));
  x = Math.floor(x / 2) * 2;
  y = Math.floor(y / 2) * 2;
  return { x, y, w: boxW, h: boxH, outerW, outerH, canvasW: w, canvasH: h };
}

export function getEffectiveStageVisualizer() {
  const tr = state.tracks[state.selectedTrackIdx];
  if (state.perTrackEnabled && tr && tr.mediaSource === "visualizer") {
    ensureTrackOverrides(tr);
    const v = tr.vizOverride;
    return {
      isTrackOverride: true,
      preset: v.preset || "bars",
      theme: v.theme || "studio-mint",
      primaryColor: v.primaryColor || "#3EE6B5",
      secondaryColor: v.secondaryColor || "#E8BE5A",
      bgColor: v.bgColor || "#0B0C0D",
      position: v.position || "center",
      size: v.size || "full",
      customW: v.customW || 1200,
      customH: v.customH || 260,
      customUnit: v.customUnit || "px",
      glow: v.glow !== false,
      brightness: Number(v.brightness) || 100,
    };
  }
  return {
    isTrackOverride: false,
    preset: state.visualizer || "bars",
    theme: state.visualizerTheme || "studio-mint",
    primaryColor: state.visualizerPrimary || "#3EE6B5",
    secondaryColor: state.visualizerSecondary || "#E8BE5A",
    bgColor: state.visualizerBg || "#0B0C0D",
    position: state.visualizerPosition || "center",
    size: state.visualizerSize || "full",
    customW: state.visualizerCustomW || 1200,
    customH: state.visualizerCustomH || 260,
    customUnit: state.visualizerCustomUnit || "px",
    glow: state.visualizerGlow !== false,
    brightness: Number(state.visualizerBrightness) || 100,
  };
}

export function effectiveVisualizerSize() {
  if (state.visualizerSize === "custom") {
    const res = getResolution(state.visualizerResolution);
    if (state.visualizerCustomUnit === "%") {
      const { minW, minH } = minVisualizerPctForRes(res);
      const pw = Math.min(100, Math.max(minW, Number(state.visualizerCustomW) || 50));
      const ph = Math.min(100, Math.max(minH, Number(state.visualizerCustomH) || 30));
      return `${pw}%x${ph}%`;
    }
    const cw = Math.min(res.width, Math.max(160, Math.floor((Number(state.visualizerCustomW) || 1200) / 2) * 2));
    const ch = Math.min(res.height, Math.max(90, Math.floor((Number(state.visualizerCustomH) || 260) / 2) * 2));
    return `${cw}x${ch}`;
  }
  return state.visualizerSize || "full";
}

export function visualizerUsesTopTitleOverlay(pos, size) {
  if (!size || size === "full") return false;
  return pos === "bottom" || pos === "bottom-left" || pos === "bottom-right";
}

export function resolveVisualizerRectJS(W, H, vizCfg) {
  const cfg = vizCfg || getEffectiveStageVisualizer();
  const size = cfg.size || "full";
  if (size === "full") {
    return { x: 0, y: 0, w: W, h: H, isSub: false };
  }
  const even = (v) => Math.max(2, Math.floor(v / 2) * 2);
  const sizeRatios = {
    large: [0.75, 0.75],
    medium: [0.55, 0.55],
    small: [0.35, 0.35],
    "compact-bar": [0.60, 0.22],
  };
  let boxW = W;
  let boxH = H;
  if (size === "custom") {
    const unit = cfg.customUnit || state.visualizerCustomUnit || "px";
    if (unit === "%") {
      const res = getResolution(state.visualizerResolution);
      const { minW, minH } = minVisualizerPctForRes(res);
      const pw = Math.min(100, Math.max(minW, Number(cfg.customW) || 50));
      const ph = Math.min(100, Math.max(minH, Number(cfg.customH) || 30));
      boxW = Math.min(W, even(Math.round((pw / 100) * W)));
      boxH = Math.min(H, even(Math.round((ph / 100) * H)));
    } else {
      const res = getResolution(state.visualizerResolution);
      const cw = Math.min(res.width, Math.max(160, even(Number(cfg.customW) || 1200)));
      const ch = Math.min(res.height, Math.max(90, even(Number(cfg.customH) || 260)));
      boxW = Math.min(W, even(Math.round((cw / res.width) * W)));
      boxH = Math.min(H, even(Math.round((ch / res.height) * H)));
    }
  } else if (sizeRatios[size]) {
    boxW = even(Math.round(W * sizeRatios[size][0]));
    boxH = even(Math.round(H * sizeRatios[size][1]));
  }
  if (boxW >= W && boxH >= H) {
    return { x: 0, y: 0, w: W, h: H, isSub: false };
  }
  const marginX = even(Math.round(W * 0.05));
  const marginY = even(Math.round(H * 0.05));
  let x = Math.floor((W - boxW) / 2);
  let y = Math.floor((H - boxH) / 2);
  const pos = cfg.position || "center";
  if (pos === "top") {
    y = marginY;
  } else if (pos === "bottom") {
    y = H - boxH - marginY;
  } else if (pos === "bottom-left") {
    x = marginX;
    y = H - boxH - marginY;
  } else if (pos === "bottom-right") {
    x = W - boxW - marginX;
    y = H - boxH - marginY;
  }
  x = Math.max(0, Math.min(W - boxW, x));
  y = Math.max(0, Math.min(H - boxH, y));
  x = Math.floor(x / 2) * 2;
  y = Math.floor(y / 2) * 2;
  return { x, y, w: boxW, h: boxH, isSub: true };
}

// Go-backed Stage geometry resolvers with even-aligned optimistic fallback during drags.
export function resolveStageArtCardRect(canvasW, canvasH, posStr, sizeStr, trackIdx) {
  const sp = state.stagePreview;
  const wantPos = String(posStr || "center").trim();
  const wantSize = String(sizeStr || "auto").trim();
  if (sp && sp.canvasWidth === (canvasW || 1920) && sp.canvasHeight === (canvasH || 1080)) {
    let cand = null;
    if (typeof trackIdx === "number" && Array.isArray(sp.tracks)) {
      const entry = sp.tracks.find((t) => t && t.trackIndex === trackIdx && t.artCard);
      if (entry && entry.artCard) cand = entry.artCard;
    }
    if (!cand && sp.artCard) cand = sp.artCard;
    if (cand && cand.valid && cand.position === wantPos && cand.size === wantSize && cand.rect) {
      return {
        x: cand.rect.x,
        y: cand.rect.y,
        w: cand.rect.width,
        h: cand.rect.height,
        outerW: cand.outerWidth,
        outerH: cand.outerHeight,
        canvasW: cand.canvasWidth,
        canvasH: cand.canvasHeight,
      };
    }
  }
  return resolveArtCardRectJS(canvasW, canvasH, posStr, sizeStr);
}

export function resolveStageVisualizerRect(W, H, vizCfg) {
  const cfg = vizCfg || getEffectiveStageVisualizer();
  const sizeStr = cfg.isTrackOverride ? effectiveTrackVisualizerSize(cfg) : effectiveVisualizerSize();
  const posStr = String(cfg.position || "center").trim().toLowerCase();
  const res = getResolution(state.visualizerResolution);
  const sp = state.stagePreview;
  if (sp && sp.canvasWidth === res.width && sp.canvasHeight === res.height) {
    let cand = null;
    if (cfg.isTrackOverride && Array.isArray(sp.tracks)) {
      const entry = sp.tracks.find((t) => t && t.trackIndex === state.selectedTrackIdx && t.visualizer);
      if (entry && entry.visualizer) cand = entry.visualizer;
    } else if (!cfg.isTrackOverride && sp.visualizer) {
      cand = sp.visualizer;
    }
    if (cand && cand.valid && cand.position === posStr && cand.size === sizeStr && cand.rect) {
      if (!cand.isSub) {
        return { x: 0, y: 0, w: W, h: H, isSub: false };
      }
      const sx = W / cand.canvasWidth;
      const sy = H / cand.canvasHeight;
      const bw = Math.min(W, Math.max(2, Math.floor(Math.round(cand.rect.width * sx) / 2) * 2));
      const bh = Math.min(H, Math.max(2, Math.floor(Math.round(cand.rect.height * sy) / 2) * 2));
      const bx = Math.max(0, Math.min(W - bw, Math.floor(Math.round(cand.rect.x * sx) / 2) * 2));
      const by = Math.max(0, Math.min(H - bh, Math.floor(Math.round(cand.rect.y * sy) / 2) * 2));
      return { x: bx, y: by, w: bw, h: bh, isSub: true };
    }
  }
  return resolveVisualizerRectJS(W, H, cfg);
}

export function resolveStageTopTitleOverlay(effViz, effSizeStr, l1CardActive, effCardPos, trackIdx) {
  const sp = state.stagePreview;
  const vizActive = effViz.isTrackOverride || state.bgMode === "visualizer";
  let vizTop = false;
  if (vizActive && effViz.preset !== "black") {
    let cand = null;
    if (sp && effViz.isTrackOverride && Array.isArray(sp.tracks)) {
      const entry = sp.tracks.find((t) => t && t.trackIndex === trackIdx && t.visualizer);
      if (entry && entry.visualizer) cand = entry.visualizer;
    } else if (sp && !effViz.isTrackOverride && sp.visualizer) {
      cand = sp.visualizer;
    }
    if (cand && cand.valid && cand.position === String(effViz.position || "center").trim().toLowerCase() && cand.size === effSizeStr) {
      vizTop = Boolean(cand.topTitleOverlay);
    } else {
      vizTop = visualizerUsesTopTitleOverlay(effViz.position, effSizeStr);
    }
  }
  let cardTop = false;
  if (l1CardActive) {
    let cand = null;
    if (sp && typeof trackIdx === "number" && Array.isArray(sp.tracks)) {
      const entry = sp.tracks.find((t) => t && t.trackIndex === trackIdx && t.artCard);
      if (entry && entry.artCard) cand = entry.artCard;
    }
    if (!cand && sp && sp.artCard) cand = sp.artCard;
    if (cand && cand.valid && cand.position === String(effCardPos || "center").trim()) {
      cardTop = Boolean(cand.topTitleOverlay);
    } else {
      cardTop = artCardUsesTopTitleOverlay(effCardPos);
    }
  }
  return vizTop || cardTop;
}

export function appendLog(line) {
  const log = $("telemetry-log");
  if (!log) return;
  log.textContent = log.textContent === "Ready to render." ? line : `${log.textContent}\n${line}`;
  log.scrollTop = log.scrollHeight;
}

export function bindDropzone(el, onFiles) {
  el.addEventListener("dragover", (e) => {
    e.preventDefault();
    el.classList.add("is-dragover");
  });
  el.addEventListener("dragleave", () => el.classList.remove("is-dragover"));
  el.addEventListener("drop", (e) => {
    e.preventDefault();
    el.classList.remove("is-dragover");
    if (e.dataTransfer && e.dataTransfer.files) {
      onFiles(e.dataTransfer.files);
    }
  });
}

export async function copyText(text, btn) {
  const prev = btn.textContent;
  try {
    await navigator.clipboard.writeText(text);
    btn.textContent = "Copied";
  } catch {
    btn.textContent = "Failed";
  }
  setTimeout(() => {
    btn.textContent = prev;
  }, 1200);
}
