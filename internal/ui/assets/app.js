// Editorial Mix Studio entrypoint (native ES module graph served from embed.FS).
import {
  $,
  VIZ_PAGE_SIZE,
  bindDropzone,
  computeSchedule,
  copyText,
  filteredPresets,
  getResolution,
  getTheme,
  initTheme,
  minVisualizerPctForRes,
  normalizeHexInput,
  state,
} from "./state.js";
import {
  clearFadePreview,
  playSelectedTrackAudition,
  resetStageBuffers,
  toggleAudition,
} from "./canvas_presets.js";
import {
  initFontComboboxes,
  initSoundControls,
  loadFonts,
} from "./sound_fonts.js";
import {
  closeFSModal,
  confirmFSModal,
  createNewFolder,
  handleModalKeydown,
  initFileBrowser,
  loadFSList,
  pickNativePath,
} from "./file_browser.js";
import {
  downloadManifestJSON,
  handleBgFile,
  loadHealth,
  probeLocalFolder,
  probeUploadedFiles,
  renderAll,
  renderAuditionBar,
  renderStage,
  renderStageOverlay,
  renderTracksTable,
  renderVisualizerControls,
  saveToLanFolder,
  scheduleEstimate,
  setBgMode,
  setLeftTab,
  setRightTab,
  setTracksMode,
  shuffleTracksInPlace,
  startRender,
  uploadTrackMedia,
} from "./stage_tracks.js";
import { initLoopDock } from "./loop_dock.js";

function bindEvents() {
  $("left-tab-tracks").addEventListener("click", () => setLeftTab("tracks"));
  $("left-tab-studio").addEventListener("click", () => setLeftTab("studio"));
  $("right-tab-chapters").addEventListener("click", () => setRightTab("chapters"));
  $("right-tab-output").addEventListener("click", () => setRightTab("output"));
  $("right-tab-telemetry").addEventListener("click", () => setRightTab("telemetry"));

  $("tracks-mode-upload").addEventListener("click", () => setTracksMode("upload"));
  $("tracks-mode-local").addEventListener("click", () => setTracksMode("local"));
  $("bg-mode-upload").addEventListener("click", () => setBgMode("upload"));
  $("bg-mode-local").addEventListener("click", () => setBgMode("local"));
  $("bg-mode-visualizer").addEventListener("click", () => setBgMode("visualizer"));
  if ($("bg-mode-black")) {
    $("bg-mode-black").addEventListener("click", () => setBgMode("black"));
  }

  if ($("per-track-toggle")) {
    $("per-track-toggle").addEventListener("change", (e) => {
      state.perTrackEnabled = Boolean(e.target.checked);
      renderAll();
    });
  }
  if ($("track-layout-select")) {
    $("track-layout-select").addEventListener("change", (e) => {
      state.trackMediaLayout = e.target.value || "auto";
      renderAll();
    });
  }
  if ($("art-card-position-select")) {
    $("art-card-position-select").addEventListener("change", (e) => {
      state.artCardPosition = e.target.value || "center";
      renderAll();
    });
  }
  if ($("art-card-size-select")) {
    $("art-card-size-select").addEventListener("change", (e) => {
      state.artCardSize = e.target.value || "auto";
      renderAll();
    });
  }
  if ($("art-card-custom-pos")) {
    $("art-card-custom-pos").addEventListener("input", (e) => {
      state.artCardCustomPos = e.target.value;
      state.artCardPosition = "custom";
      renderStage();
      scheduleEstimate(false);
    });
  }
  if ($("art-card-custom-size")) {
    $("art-card-custom-size").addEventListener("input", (e) => {
      state.artCardCustomSize = e.target.value;
      state.artCardSize = "custom";
      renderStage();
      scheduleEstimate(false);
    });
  }
  if ($("track-transition-select")) {
    $("track-transition-select").addEventListener("change", (e) => {
      state.trackTransition = e.target.value || "cut";
      renderAll();
    });
  }
  if ($("track-media-file-input")) {
    $("track-media-file-input").addEventListener("change", (e) => {
      const file = e.target.files && e.target.files[0];
      const tid = state.pendingTrackUploadId;
      state.pendingTrackUploadId = "";
      if (file && tid) {
        uploadTrackMedia(tid, file);
      }
    });
  }

  $("audition-btn").addEventListener("click", toggleAudition);
  if ($("stage-audition-btn")) {
    $("stage-audition-btn").addEventListener("click", toggleAudition);
  }
  if ($("stage-track-select")) {
    $("stage-track-select").addEventListener("change", (e) => {
      const nextIdx = Math.max(0, Math.min(state.tracks.length - 1, Number(e.target.value) || 0));
      const changed = state.selectedTrackIdx !== nextIdx;
      state.selectedTrackIdx = nextIdx;
      renderTracksTable(computeSchedule());
      renderStage();
      renderAuditionBar();
      if (changed && state.auditioning) {
        playSelectedTrackAudition();
      }
    });
  }
  $("audition-audio").addEventListener("ended", () => {
    state.auditioning = false;
    renderAuditionBar();
  });

  $("viz-page-prev").addEventListener("click", () => {
    if (state.vizPage > 0) {
      state.vizPage--;
      renderVisualizerControls();
    }
  });
  $("viz-page-next").addEventListener("click", () => {
    const totalPages = Math.max(1, Math.ceil(filteredPresets().length / VIZ_PAGE_SIZE));
    if (state.vizPage < totalPages - 1) {
      state.vizPage++;
      renderVisualizerControls();
    }
  });

  $("viz-theme-select").addEventListener("change", (e) => {
    const next = e.target.value;
    if (next === "custom") {
      if (state.visualizerTheme !== "custom") {
        const prev = getTheme(state.visualizerTheme);
        state.visualizerBaseTheme = prev.id;
        state.visualizerPrimary = prev.primary;
        state.visualizerSecondary = prev.secondary;
        state.visualizerBg = prev.bg;
      }
      state.visualizerTheme = "custom";
    } else {
      state.visualizerTheme = next;
      state.visualizerBaseTheme = next;
    }
    resetStageBuffers();
    renderAll();
  });

  const bindColorPicker = (swatchId, hexId, stateKey) => {
    const swatch = $(swatchId);
    const hexInput = $(hexId);
    if (swatch) {
      swatch.addEventListener("input", (e) => {
        const norm = normalizeHexInput(e.target.value);
        if (!norm) return;
        state.visualizerTheme = "custom";
        state[stateKey] = norm;
        if (hexInput) hexInput.value = norm;
        resetStageBuffers();
        scheduleEstimate(false);
      });
    }
    if (hexInput) {
      hexInput.addEventListener("input", (e) => {
        const norm = normalizeHexInput(e.target.value);
        if (!norm) return;
        state.visualizerTheme = "custom";
        state[stateKey] = norm;
        if (swatch) swatch.value = norm;
        resetStageBuffers();
        scheduleEstimate(false);
      });
      hexInput.addEventListener("blur", () => {
        const norm = normalizeHexInput(hexInput.value);
        hexInput.value = norm || state[stateKey];
      });
    }
  };
  bindColorPicker("viz-color-primary", "viz-color-primary-hex", "visualizerPrimary");
  bindColorPicker("viz-color-secondary", "viz-color-secondary-hex", "visualizerSecondary");
  bindColorPicker("viz-color-bg", "viz-color-bg-hex", "visualizerBg");
  $("viz-resolution-select").addEventListener("change", (e) => {
    state.visualizerResolution = e.target.value || "1080p";
    renderAll();
  });
  const posSelectEl = $("viz-position-select");
  if (posSelectEl) {
    posSelectEl.addEventListener("change", (e) => {
      const nextPos = e.target.value || "center";
      state.visualizerPosition = nextPos;
      if (nextPos !== "center" && state.visualizerSize === "full") {
        state.visualizerSize = "medium";
      }
      resetStageBuffers();
      renderAll();
    });
  }
  const sizeSelectEl = $("viz-size-select");
  if (sizeSelectEl) {
    sizeSelectEl.addEventListener("change", (e) => {
      state.visualizerSize = e.target.value || "full";
      resetStageBuffers();
      renderAll();
    });
  }
  const onCustomDimChange = () => {
    const unitEl = $("viz-custom-unit");
    const unit = unitEl ? unitEl.value : (state.visualizerCustomUnit || "px");
    state.visualizerCustomUnit = unit;
    const wVal = parseFloat($("viz-custom-w").value);
    const hVal = parseFloat($("viz-custom-h").value);
    const res = getResolution(state.visualizerResolution);
    if (unit === "%") {
      const { minW, minH } = minVisualizerPctForRes(res);
      if (!Number.isNaN(wVal)) state.visualizerCustomW = Math.min(100, Math.max(minW, wVal));
      if (!Number.isNaN(hVal)) state.visualizerCustomH = Math.min(100, Math.max(minH, hVal));
    } else {
      if (!Number.isNaN(wVal)) {
        state.visualizerCustomW = Math.min(res.width, Math.max(160, Math.floor(wVal / 2) * 2));
      }
      if (!Number.isNaN(hVal)) {
        state.visualizerCustomH = Math.min(res.height, Math.max(90, Math.floor(hVal / 2) * 2));
      }
    }
    state.visualizerSize = "custom";
    resetStageBuffers();
    renderAll();
  };
  const customWInput = $("viz-custom-w");
  const customHInput = $("viz-custom-h");
  const customUnitSelect = $("viz-custom-unit");
  if (customWInput) customWInput.addEventListener("change", onCustomDimChange);
  if (customHInput) customHInput.addEventListener("change", onCustomDimChange);
  if (customUnitSelect) {
    customUnitSelect.addEventListener("change", () => {
      const nextUnit = customUnitSelect.value || "px";
      state.visualizerCustomUnit = nextUnit;
      if (nextUnit === "%") {
        const { minW, minH } = minVisualizerPctForRes(getResolution(state.visualizerResolution));
        state.visualizerCustomW = 50;
        state.visualizerCustomH = 30;
        if (customWInput) { customWInput.min = String(minW); customWInput.max = "100"; customWInput.step = "0.5"; customWInput.value = "50"; }
        if (customHInput) { customHInput.min = String(minH); customHInput.max = "100"; customHInput.step = "0.5"; customHInput.value = "30"; }
      } else {
        const res = getResolution(state.visualizerResolution);
        state.visualizerCustomW = 1200;
        state.visualizerCustomH = 260;
        if (customWInput) { customWInput.min = "160"; customWInput.max = String(res.width); customWInput.step = "2"; customWInput.value = "1200"; }
        if (customHInput) { customHInput.min = "90"; customHInput.max = String(res.height); customHInput.step = "2"; customHInput.value = "260"; }
      }
      state.visualizerSize = "custom";
      resetStageBuffers();
      renderAll();
    });
  }
  $("viz-glow-toggle").addEventListener("change", (e) => {
    state.visualizerGlow = e.target.checked;
    renderAll();
  });
  $("viz-brightness-slider").addEventListener("input", (e) => {
    state.visualizerBrightness = Number(e.target.value) || 100;
    renderVisualizerControls();
    scheduleEstimate(false);
  });
  document.querySelectorAll("#darkness-box .quick-pill").forEach((pill) => {
    pill.addEventListener("click", () => {
      state.visualizerBrightness = Number(pill.dataset.dim) || 100;
      renderVisualizerControls();
      scheduleEstimate(false);
    });
  });
  $("viz-fade-select").addEventListener("change", (e) => {
    state.fadeToBlackMin = Number(e.target.value) || 0;
    scheduleEstimate(false);
  });
  $("test-fade-btn").addEventListener("click", () => {
    if (state.fadePreviewState === "idle") {
      state.fadePreviewStartMs = performance.now();
      state.fadePreviewFactor = 1;
      state.fadePreviewState = "fading";
      $("test-fade-btn").textContent = "Restore Preview";
    } else {
      clearFadePreview();
      $("test-fade-btn").textContent = "Test 3s Fade";
      $("stage-fade-pill").hidden = true;
    }
  });
  $("dim-titles-toggle").addEventListener("change", (e) => {
    state.dimTitles = e.target.checked;
    renderStageOverlay();
    scheduleEstimate(false);
  });

  $("tracks-file-input").addEventListener("change", (e) => {
    const files = Array.from(e.target.files || []);
    e.target.value = "";
    probeUploadedFiles(files);
  });
  bindDropzone($("tracks-dropzone"), probeUploadedFiles);
  $("browse-audio-dir-btn").addEventListener("click", (e) => pickNativePath("audioDir", e.currentTarget));
  $("probe-local-btn").addEventListener("click", probeLocalFolder);

  $("bg-file-input").addEventListener("change", (e) => handleBgFile(e.target.files[0]));
  bindDropzone($("bg-dropzone"), (files) => handleBgFile(files[0]));
  $("bg-path-input").addEventListener("input", () => renderAll());
  $("browse-bg-path-btn").addEventListener("click", (e) => pickNativePath("bgFile", e.currentTarget));

  $("browse-out-dir-btn").addEventListener("click", (e) => pickNativePath("outDir", e.currentTarget));

  $("shuffle-toggle").addEventListener("change", () => {
    if ($("shuffle-toggle").checked && state.tracks.length > 1) {
      shuffleTracksInPlace();
    }
    renderAll();
  });

  ["crossfade-slider", "normalize-toggle", "overlay-toggle", "font-name-input", "title-duration-input", "audio-dir-input", "out-dir-input", "out-path-input", "timestamps-path-input"].forEach((id) => {
    $(id).addEventListener("input", renderAll);
    $(id).addEventListener("change", renderAll);
  });

  $("copy-chapters-btn").addEventListener("click", () => copyText($("chapters-preview").textContent, $("copy-chapters-btn")));
  if ($("download-manifest-btn")) {
    $("download-manifest-btn").addEventListener("click", downloadManifestJSON);
  }
  $("copy-cli-btn").addEventListener("click", () => copyText($("cli-preview").textContent, $("copy-cli-btn")));
  $("render-btn").addEventListener("click", startRender);
  $("save-lan-folder-btn").addEventListener("click", saveToLanFolder);
  initSoundControls({ onChange: () => scheduleEstimate(false) });

  $("fs-modal-close").addEventListener("click", closeFSModal);
  $("fs-cancel-btn").addEventListener("click", closeFSModal);
  $("fs-up-btn").addEventListener("click", () => {
    if (state.fsModal.parent) loadFSList(state.fsModal.parent, false);
  });
  $("fs-create-folder-btn").addEventListener("click", createNewFolder);
  $("fs-new-folder-input").addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      createNewFolder();
    }
  });
  $("fs-confirm-btn").addEventListener("click", confirmFSModal);
  $("fs-modal").addEventListener("click", (e) => {
    if (e.target === $("fs-modal")) closeFSModal();
  });
  document.addEventListener("keydown", handleModalKeydown);
}

initTheme();
initFileBrowser({
  onRenderAll: renderAll,
  onProbeLocal: probeLocalFolder,
  onScheduleEstimate: scheduleEstimate,
});
bindEvents();
initFontComboboxes();
initLoopDock();
loadHealth();
loadFonts({ onLoaded: renderStageOverlay });
renderAll();
scheduleEstimate(true);
