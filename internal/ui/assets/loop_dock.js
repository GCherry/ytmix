// Per-Track Visual/Overlay overrides and Track/Backdrop Seamless Loop dock.
import {
  $,
  PRESETS,
  THEMES,
  ensureTrackOverrides,
  hasTrackOverlayOverride,
  isTrackCustomized,
  state,
} from "./state.js";
import {
  effectiveTrackLayerMode,
  renderAll,
  setTrackLayerMode,
} from "./stage_tracks.js";

export function initLoopDock() {
  const dock = $("track-loop-dock");
  if (!dock) return;

  const styleDescriptions = {
    "warm-glow": "Pulsing warm outer halo + beat-synced inner glow dots",
    "rain-mist": "Seamless diagonal rain streaks + cool beat-reactive mist",
    "ambient-drift": "Floating mint dust motes + soft outer halo pulse",
    "micro-parallax": "Clean minimal breathe + subtle micro-parallax (no dots)",
  };

  const loopState = {
    mode: "static",
    effectStyle: "warm-glow",
    refFiles: Object.create(null),
    bpmCache: Object.create(null),
    bpmOverrides: Object.create(null),
    selectedTrackId: null,
    lastTrackEstimateKey: "",
    lastTrackEstimateUsd: 0,
    lastBackdropEstimateKey: "",
    lastBackdropEstimateUsd: 0,
  };

  const parseEngine = (val) => {
    if (!val || val === "local") return { providerId: "local", modelId: "" };
    const parts = val.split("|");
    return { providerId: parts[0] || "local", modelId: parts[1] || "" };
  };

  const snapLoopDurationForBPM = (bpm) => {
    if (!bpm || bpm < 30 || bpm > 260) return { beats: 0, dur: 6.0 };
    const beatSec = 60 / bpm;
    const candidates = [8, 4, 16, 12, 6];
    for (let i = 0; i < candidates.length; i += 1) {
      const d = candidates[i] * beatSec;
      if (d >= 3.0 && d <= 10.0) {
        return { beats: candidates[i], dur: Math.round(d * 100) / 100 };
      }
    }
    const clamped = Math.max(3.0, Math.min(10.0, Math.round(8 * beatSec * 100) / 100));
    return { beats: Math.max(2, Math.round(clamped / beatSec)), dur: clamped };
  };

  const getActiveTrack = () => {
    if (!state.tracks || state.tracks.length === 0) return null;
    const idx = Math.max(0, Math.min(state.selectedTrackIdx || 0, state.tracks.length - 1));
    return state.tracks[idx] || null;
  };

  const effectiveTrackBPM = (tr) => {
    if (!tr) return 0;
    const ov = loopState.bpmOverrides[tr.id];
    if (typeof ov === "number" && ov >= 40 && ov <= 220) return ov;
    const cached = loopState.bpmCache[tr.id];
    if (cached && Number(cached.bpm) > 0) return Number(cached.bpm);
    return Number(tr.trackBpm) || 0;
  };

  const syncPromptVisibility = () => {
    const eng = parseEngine($("track-loop-engine").value);
    const promptEl = $("track-loop-prompt");
    const descEl = $("track-loop-style-desc");
    const isLocal = eng.providerId === "local";
    if (promptEl) promptEl.hidden = isLocal;
    if (descEl) descEl.hidden = !isLocal;
  };

  const applyTrackBPMDisplay = (tr) => {
    const badge = $("track-loop-bpm-badge");
    const bpmInput = $("track-loop-bpm-input");
    const resetBtn = $("track-loop-bpm-reset");
    const beatToggle = $("track-loop-beat-toggle");
    if (!tr) {
      if (bpmInput) bpmInput.value = "";
      if (resetBtn) resetBtn.hidden = true;
      if (badge) badge.textContent = "Select a Track";
      return;
    }
    const ov = loopState.bpmOverrides[tr.id];
    const detected = loopState.bpmCache[tr.id];
    const hasOverride = typeof ov === "number" && ov >= 40 && ov <= 220;
    if (resetBtn) resetBtn.hidden = !hasOverride;

    if (hasOverride) {
      if (bpmInput && document.activeElement !== bpmInput) bpmInput.value = String(Math.round(ov));
      const snapped = snapLoopDurationForBPM(ov);
      if (badge) badge.textContent = `${snapped.beats} beats = ${snapped.dur}s (custom)`;
      if (beatToggle && beatToggle.checked) {
        $("track-loop-duration").value = String(snapped.dur);
      }
      return;
    }

    if (detected) {
      const rounded = detected.bpm > 0 ? Math.round(detected.bpm) : "";
      if (bpmInput && document.activeElement !== bpmInput) bpmInput.value = rounded ? String(rounded) : "";
      if (badge) {
        badge.textContent = detected.highConfidence
          ? `${detected.snappedBeats} beats = ${detected.snappedDurationSec}s`
          : "Ambient (edit BPM to lock)";
      }
      if (beatToggle) beatToggle.checked = !!detected.highConfidence;
      if (detected.highConfidence && detected.snappedDurationSec >= 3) {
        $("track-loop-duration").value = String(detected.snappedDurationSec);
      }
    }
  };

  const waitForLoopJobSSE = (eventsUrl, statusEl) => new Promise((resolve, reject) => {
    const es = new EventSource(eventsUrl);
    const cleanup = () => {
      try { es.close(); } catch (_) {}
    };
    es.addEventListener("progress", (e) => {
      try {
        const ev = JSON.parse(e.data);
        const pct = Math.round(Math.max(0, Math.min(1, Number(ev.fraction) || 0)) * 100);
        statusEl.textContent = ev.message ? `${ev.message} (${pct}%)` : `Generating… ${pct}%`;
      } catch (_) {}
    });
    es.addEventListener("complete", (e) => {
      cleanup();
      try {
        resolve(JSON.parse(e.data));
      } catch (err) {
        reject(err);
      }
    });
    es.addEventListener("error", (e) => {
      cleanup();
      if (e && e.data) {
        try {
          const payload = JSON.parse(e.data);
          reject(new Error(payload.error || "Loop generation failed"));
          return;
        } catch (_) {}
      }
      reject(new Error("Loop progress stream disconnected"));
    });
  });

  const refreshTrackEstimate = async (force) => {
    const tr = getActiveTrack();
    const eng = parseEngine($("track-loop-engine").value);
    const dur = parseFloat($("track-loop-duration").value) || 6.0;
    const badge = $("track-loop-cost-badge");
    if (!tr || !state.sessionId) {
      loopState.lastTrackEstimateUsd = 0;
      loopState.lastTrackEstimateKey = "";
      badge.textContent = eng.providerId === "local" ? "$0.00" : "Est. pending";
      return;
    }
    const key = `${state.sessionId}|${tr.id}|${eng.providerId}|${eng.modelId}|${dur.toFixed(2)}`;
    if (!force && key === loopState.lastTrackEstimateKey) return;
    loopState.lastTrackEstimateKey = key;
    try {
      const resp = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(tr.id)}/loop/estimate`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ providerId: eng.providerId, modelId: eng.modelId, durationSec: dur, resolution: "1080p" }),
      });
      if (resp.ok) {
        const data = await resp.json();
        loopState.lastTrackEstimateUsd = Number(data.estimatedUsd || 0);
        badge.textContent = data.summary || `$${loopState.lastTrackEstimateUsd.toFixed(2)}`;
      }
    } catch (_) {}
  };

  const refreshBackdropEstimate = async (force) => {
    const engSel = $("backdrop-loop-engine");
    const badge = $("backdrop-loop-cost-badge");
    if (!engSel || !badge) return;
    const eng = parseEngine(engSel.value);
    if (!state.sessionId) {
      loopState.lastBackdropEstimateUsd = 0;
      loopState.lastBackdropEstimateKey = "";
      badge.textContent = eng.providerId === "local"
        ? "$0.00 (uses uploaded Background Visual)"
        : "Est. pending (probe Tracks first)";
      return;
    }
    const key = `${state.sessionId}|${eng.providerId}|${eng.modelId}|6.0`;
    if (!force && key === loopState.lastBackdropEstimateKey) return;
    loopState.lastBackdropEstimateKey = key;
    try {
      const resp = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/backdrop/loop/estimate`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ providerId: eng.providerId, modelId: eng.modelId, durationSec: 6.0, resolution: "1080p" }),
      });
      if (resp.ok) {
        const data = await resp.json();
        loopState.lastBackdropEstimateUsd = Number(data.estimatedUsd || 0);
        badge.textContent = data.summary || `$${loopState.lastBackdropEstimateUsd.toFixed(2)}`;
      }
    } catch (_) {}
  };

  const ensureTrackBPM = async (tr) => {
    if (!tr || !state.sessionId) return;
    const badge = $("track-loop-bpm-badge");
    if (loopState.bpmOverrides[tr.id] || loopState.bpmCache[tr.id]) {
      applyTrackBPMDisplay(tr);
      return;
    }
    badge.textContent = "Detecting BPM…";
    try {
      const resp = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(tr.id)}/bpm`, {
        method: "POST",
      });
      if (!resp.ok) {
        badge.textContent = "Enter BPM or free-run";
        return;
      }
      const b = await resp.json();
      loopState.bpmCache[tr.id] = b;
      applyTrackBPMDisplay(tr);
      refreshTrackEstimate(true);
    } catch (_) {
      badge.textContent = "Enter BPM or free-run";
    }
  };

  const syncDockFraming = (tr) => {
    const framing = $("loop-dock-framing");
    if (!framing) return;
    const activeMode = tr ? effectiveTrackLayerMode(tr) : "";
    framing.querySelectorAll(".mode-pill").forEach((btn) => {
      const m = btn.dataset.layerMode;
      btn.classList.toggle("is-active", Boolean(tr) && activeMode === m);
      btn.disabled = !tr || state.rendering;
    });
  };

  const populateTrackVizDropdowns = () => {
    const presetSel = $("track-viz-preset");
    if (presetSel && PRESETS.length > 0 && presetSel.options.length !== PRESETS.length) {
      const prev = presetSel.value;
      presetSel.innerHTML = "";
      PRESETS.forEach((p) => {
        const opt = document.createElement("option");
        opt.value = p.id;
        opt.textContent = p.name || p.id;
        if (p.available === false) opt.disabled = true;
        presetSel.appendChild(opt);
      });
      if (prev) presetSel.value = prev;
    }
    const themeSel = $("track-viz-theme");
    if (themeSel && THEMES.length > 0 && themeSel.options.length !== THEMES.length + 1) {
      const prev = themeSel.value;
      themeSel.innerHTML = "";
      THEMES.forEach((th) => {
        const opt = document.createElement("option");
        opt.value = th.id;
        opt.textContent = th.name || th.id;
        themeSel.appendChild(opt);
      });
      const customOpt = document.createElement("option");
      customOpt.value = "custom";
      customOpt.textContent = "Custom Colors…";
      themeSel.appendChild(customOpt);
      if (prev) themeSel.value = prev;
    }
  };

  const syncPerTrackSections = (tr) => {
    populateTrackVizDropdowns();
    const statusBadge = $("track-override-status-badge");
    const resetBtn = $("track-reset-defaults-btn");
    const sumSource = $("dock-sum-source");
    const sumViz = $("dock-sum-viz");
    const sumLoop = $("dock-sum-loop");
    const sumOverlay = $("dock-sum-overlay");
    const secSource = $("dock-sec-source");
    const secViz = $("dock-sec-viz");
    const secLoop = $("dock-sec-loop");
    const secOverlay = $("dock-sec-overlay");

    if (!tr) {
      if (statusBadge) {
        statusBadge.textContent = "Inherits Mix Default";
        statusBadge.classList.remove("is-custom");
      }
      if (resetBtn) resetBtn.disabled = true;
      if (sumSource) { sumSource.textContent = "Inherit Mix Default"; sumSource.classList.remove("is-custom"); }
      if (sumViz) { sumViz.textContent = "Inactive (Inherit)"; sumViz.classList.remove("is-custom"); }
      if (sumLoop) { sumLoop.textContent = "Static File"; sumLoop.classList.remove("is-custom"); }
      if (sumOverlay) { sumOverlay.textContent = "Inherit Mix Default"; sumOverlay.classList.remove("is-custom"); }
      [secSource, secViz, secLoop, secOverlay].forEach((s) => s && s.classList.remove("is-overridden"));
      return;
    }

    ensureTrackOverrides(tr);
    const custom = isTrackCustomized(tr);
    if (statusBadge) {
      statusBadge.textContent = custom ? "Custom Override" : "Inherits Mix Default";
      statusBadge.classList.toggle("is-custom", custom);
    }
    if (resetBtn) resetBtn.disabled = state.rendering || !custom;

    const srcGroup = tr.mediaSource === "visualizer"
      ? "visualizer"
      : (tr.mediaSource === "upload" || tr.mediaSource === "local" || tr.mediaSource === "sidecar" || tr.mediaSource === "id3") && !tr.explicitEmpty
        ? "file"
        : "inherit";

    const srcPills = $("track-source-pills");
    if (srcPills) {
      srcPills.querySelectorAll(".mode-pill").forEach((b) => {
        b.classList.toggle("is-active", b.dataset.trackSource === srcGroup);
        b.disabled = state.rendering;
      });
    }

    const framingRow = $("track-framing-row");
    if (framingRow) framingRow.hidden = srcGroup === "visualizer";

    const resolvedLayer = effectiveTrackLayerMode(tr);
    const showTrackArtCard = srcGroup !== "visualizer" && resolvedLayer === "card";
    const ac = tr.artCardOverride;
    if ($("track-art-card-row")) $("track-art-card-row").hidden = !showTrackArtCard;
    if ($("track-art-card-pos")) $("track-art-card-pos").value = ac.position || "";
    if ($("track-art-card-size")) $("track-art-card-size").value = ac.size || "";
    const showTrackAcCustomPos = showTrackArtCard && ac.position === "custom";
    const showTrackAcCustomSize = showTrackArtCard && ac.size === "custom";
    if ($("track-art-card-custom-pos-wrap")) $("track-art-card-custom-pos-wrap").hidden = !showTrackAcCustomPos;
    if ($("track-art-card-custom-size-wrap")) $("track-art-card-custom-size-wrap").hidden = !showTrackAcCustomSize;
    if ($("track-art-card-custom-row")) $("track-art-card-custom-row").hidden = !showTrackAcCustomPos && !showTrackAcCustomSize;
    if ($("track-art-card-custom-pos") && document.activeElement !== $("track-art-card-custom-pos")) {
      $("track-art-card-custom-pos").value = ac.customPos || "120,80";
    }
    if ($("track-art-card-custom-size") && document.activeElement !== $("track-art-card-custom-size")) {
      $("track-art-card-custom-size").value = ac.customSize || "600x400";
    }

    const vizActive = srcGroup === "visualizer";
    const vizInactiveEl = $("track-viz-inactive");
    const vizControlsEl = $("track-viz-controls");
    if (vizInactiveEl) vizInactiveEl.hidden = vizActive;
    if (vizControlsEl) vizControlsEl.hidden = !vizActive;

    const v = tr.vizOverride;
    if ($("track-viz-preset")) $("track-viz-preset").value = v.preset || "bars";
    if ($("track-viz-theme")) $("track-viz-theme").value = v.theme || "studio-mint";
    if ($("track-viz-custom-colors")) $("track-viz-custom-colors").hidden = v.theme !== "custom";
    if ($("track-viz-primary")) $("track-viz-primary").value = v.primaryColor || "#3EE6B5";
    if ($("track-viz-primary-hex")) $("track-viz-primary-hex").value = v.primaryColor || "#3EE6B5";
    if ($("track-viz-secondary")) $("track-viz-secondary").value = v.secondaryColor || "#E8BE5A";
    if ($("track-viz-secondary-hex")) $("track-viz-secondary-hex").value = v.secondaryColor || "#E8BE5A";
    if ($("track-viz-bg")) $("track-viz-bg").value = v.bgColor || "#0B0C0D";
    if ($("track-viz-bg-hex")) $("track-viz-bg-hex").value = v.bgColor || "#0B0C0D";
    if ($("track-viz-position")) $("track-viz-position").value = v.position || "center";
    if ($("track-viz-size")) $("track-viz-size").value = v.size || "full";
    if ($("track-viz-custom-size-row")) $("track-viz-custom-size-row").hidden = v.size !== "custom";
    if ($("track-viz-custom-unit")) $("track-viz-custom-unit").value = v.customUnit || "px";
    if ($("track-viz-custom-w") && document.activeElement !== $("track-viz-custom-w")) $("track-viz-custom-w").value = String(v.customW || 1200);
    if ($("track-viz-custom-h") && document.activeElement !== $("track-viz-custom-h")) $("track-viz-custom-h").value = String(v.customH || 260);
    if ($("track-viz-brightness")) $("track-viz-brightness").value = String(v.brightness || 100);
    if ($("track-viz-brightness-val")) $("track-viz-brightness-val").textContent = `${v.brightness || 100}%`;
    if ($("track-viz-glow")) $("track-viz-glow").checked = v.glow !== false;

    const o = tr.overlayOverride;
    const showPills = $("track-ov-show-pills");
    if (showPills) {
      showPills.querySelectorAll(".mode-pill").forEach((b) => {
        b.classList.toggle("is-active", b.dataset.ovShow === (o.show || "inherit"));
        b.disabled = state.rendering;
      });
    }
    const dimPills = $("track-ov-dim-pills");
    if (dimPills) {
      dimPills.querySelectorAll(".mode-pill").forEach((b) => {
        b.classList.toggle("is-active", b.dataset.ovDim === (o.dim || "inherit"));
        b.disabled = state.rendering;
      });
    }
    if ($("track-ov-font") && document.activeElement !== $("track-ov-font")) $("track-ov-font").value = o.font || "";
    if ($("track-ov-duration") && document.activeElement !== $("track-ov-duration")) $("track-ov-duration").value = o.duration ?? "";
    if ($("track-ov-transition")) $("track-ov-transition").value = o.transition || "";

    // Section summary pills & gold override accents
    const modeLbl = effectiveTrackLayerMode(tr) === "card" ? "Art Card" : effectiveTrackLayerMode(tr) === "fullscreen" ? "Fullscreen" : "L0 Only";
    const srcSummary = srcGroup === "inherit" ? "Inherit Mix Default" : (srcGroup === "visualizer" ? `Auto Viz · ${v.preset}` : `File · ${modeLbl}`);
    if (sumSource) {
      sumSource.textContent = srcSummary;
      sumSource.classList.toggle("is-custom", srcGroup !== "inherit" || Boolean(tr.layerModePinned));
    }
    if (secSource) secSource.classList.toggle("is-overridden", srcGroup !== "inherit" || Boolean(tr.layerModePinned));

    if (sumViz) {
      sumViz.textContent = vizActive ? `${v.preset} · ${v.theme} · ${v.position} · ${v.brightness}%` : "Inactive (Inherit)";
      sumViz.classList.toggle("is-custom", vizActive);
    }
    if (secViz) secViz.classList.toggle("is-overridden", vizActive);

    const loopCustom = Boolean(tr.isLoop) || loopState.mode === "animate";
    if (sumLoop) {
      sumLoop.textContent = tr.isLoop ? `Loop · ${tr.effectStyle || "warm-glow"}` : (loopState.mode === "animate" ? `Animate · ${loopState.effectStyle}` : "Static File");
      sumLoop.classList.toggle("is-custom", loopCustom);
    }
    if (secLoop) secLoop.classList.toggle("is-overridden", Boolean(tr.isLoop));

    const ovCustom = hasTrackOverlayOverride(tr);
    const ovParts = [];
    if (o.show && o.show !== "inherit") ovParts.push(o.show === "hide" ? "Hidden" : "Shown");
    if (o.dim && o.dim !== "inherit") ovParts.push(o.dim === "on" ? "Dim" : "Bright");
    if (String(o.font || "").trim()) ovParts.push(String(o.font).trim());
    if (String(o.duration ?? "").trim()) ovParts.push(`${o.duration}s`);
    if (o.transition) ovParts.push(o.transition === "dip" ? "0.5s Dip" : "Cut");
    if (sumOverlay) {
      sumOverlay.textContent = ovParts.length ? ovParts.join(" · ") : "Inherit Mix Default";
      sumOverlay.classList.toggle("is-custom", ovCustom);
    }
    if (secOverlay) secOverlay.classList.toggle("is-overridden", ovCustom);
  };

  const syncDockToTrack = () => {
    const tr = getActiveTrack();
    const label = $("loop-dock-track-label");
    const btn = $("track-loop-generate-btn");
    syncDockFraming(tr);
    syncPromptVisibility();
    syncPerTrackSections(tr);
    if (!tr) {
      label.textContent = "Select a Track above";
      btn.disabled = true;
      loopState.selectedTrackId = null;
      applyTrackBPMDisplay(null);
      return;
    }
    label.textContent = `Track ${state.selectedTrackIdx + 1}: ${tr.displayTitle || tr.fileName || tr.id}`;
    btn.disabled = state.rendering;
    const trackChanged = loopState.selectedTrackId !== tr.id;
    if (trackChanged) {
      loopState.selectedTrackId = tr.id;
      const fileInput = $("track-loop-file-input");
      if (fileInput) fileInput.value = "";
      const refEl = $("track-loop-ref-name");
      if (refEl) {
        const perTrackRef = loopState.refFiles[tr.id];
        refEl.textContent = perTrackRef ? perTrackRef.name : "Defaults to Track cover art / sidecar";
      }
      if (tr.isLoop && tr.effectStyle) {
        loopState.effectStyle = tr.effectStyle;
        dock.querySelectorAll(".loop-preset-btn").forEach((b) => {
          b.classList.toggle("is-active", b.dataset.style === loopState.effectStyle);
        });
        const descEl = $("track-loop-style-desc");
        if (descEl) {
          descEl.textContent = styleDescriptions[loopState.effectStyle] || styleDescriptions["warm-glow"];
        }
      }
      if (loopState.mode === "animate") {
        ensureTrackBPM(tr);
      }
    }
    if (loopState.mode === "animate") {
      refreshTrackEstimate(false);
    }
  };

  state.syncLoopDock = syncDockToTrack;

  const refreshAfterTrackOverride = () => {
    if (!state.perTrackEnabled) {
      state.perTrackEnabled = true;
      const toggle = $("per-track-toggle");
      if (toggle) toggle.checked = true;
    }
    renderAll();
  };

  const srcPillsWrap = $("track-source-pills");
  if (srcPillsWrap) {
    srcPillsWrap.querySelectorAll(".mode-pill").forEach((pillBtn) => {
      pillBtn.addEventListener("click", () => {
        const tr = getActiveTrack();
        if (!tr) return;
        ensureTrackOverrides(tr);
        const next = pillBtn.dataset.trackSource;
        if (next === "inherit") {
          tr.mediaSource = "inherit";
          tr.explicitEmpty = false;
          tr.layerModePinned = false;
          renderAll();
        } else if (next === "visualizer") {
          tr.mediaSource = "visualizer";
          tr.explicitEmpty = false;
          tr.layerModePinned = false;
          const secViz = $("dock-sec-viz");
          if (secViz) secViz.open = true;
          refreshAfterTrackOverride();
        } else if (next === "file") {
          if (tr.mediaSource === "visualizer") {
            tr.mediaSource = tr.previewSrc ? "upload" : "inherit";
          }
          tr.explicitEmpty = false;
          refreshAfterTrackOverride();
        }
      });
    });
  }

  const enableVizBtn = $("track-enable-viz-btn");
  if (enableVizBtn) {
    enableVizBtn.addEventListener("click", () => {
      const tr = getActiveTrack();
      if (!tr) return;
      ensureTrackOverrides(tr);
      tr.mediaSource = "visualizer";
      tr.explicitEmpty = false;
      tr.layerModePinned = false;
      refreshAfterTrackOverride();
    });
  }

  const jumpDefaultsBtn = $("track-jump-defaults-btn");
  if (jumpDefaultsBtn) {
    jumpDefaultsBtn.addEventListener("click", () => {
      const tabBtn = $("left-tab-studio");
      if (tabBtn) tabBtn.click();
    });
  }

  const resetDefaultsBtn = $("track-reset-defaults-btn");
  if (resetDefaultsBtn) {
    resetDefaultsBtn.addEventListener("click", () => {
      const tr = getActiveTrack();
      if (!tr) return;
      tr.mediaSource = "inherit";
      tr.explicitEmpty = false;
      tr.layerModePinned = false;
      tr.layerMode = "";
      tr.isLoop = false;
      tr.loopProvider = "";
      tr.loopModel = "";
      tr.vizOverride = null;
      tr.artCardOverride = null;
      tr.overlayOverride = null;
      ensureTrackOverrides(tr);
      renderAll();
    });
  }

  const bindTrackArtCardChange = (id, fn, evt = "change") => {
    const el = $(id);
    if (!el) return;
    el.addEventListener(evt, () => {
      const tr = getActiveTrack();
      if (!tr) return;
      ensureTrackOverrides(tr);
      fn(tr.artCardOverride, el);
      refreshAfterTrackOverride();
    });
  };
  bindTrackArtCardChange("track-art-card-pos", (ac, el) => { ac.position = el.value; });
  bindTrackArtCardChange("track-art-card-size", (ac, el) => { ac.size = el.value; });
  bindTrackArtCardChange("track-art-card-custom-pos", (ac, el) => { ac.customPos = el.value; ac.position = "custom"; }, "input");
  bindTrackArtCardChange("track-art-card-custom-size", (ac, el) => { ac.customSize = el.value; ac.size = "custom"; }, "input");

  const bindTrackVizChange = (id, fn, evt = "change") => {
    const el = $(id);
    if (!el) return;
    el.addEventListener(evt, () => {
      const tr = getActiveTrack();
      if (!tr) return;
      ensureTrackOverrides(tr);
      fn(tr.vizOverride, el);
      refreshAfterTrackOverride();
    });
  };
  bindTrackVizChange("track-viz-preset", (v, el) => { v.preset = el.value; });
  bindTrackVizChange("track-viz-theme", (v, el) => { v.theme = el.value; });
  bindTrackVizChange("track-viz-position", (v, el) => { v.position = el.value; });
  bindTrackVizChange("track-viz-size", (v, el) => { v.size = el.value; });
  bindTrackVizChange("track-viz-custom-w", (v, el) => { v.customW = Number(el.value) || (v.customUnit === "%" ? 50 : 1200); }, "input");
  bindTrackVizChange("track-viz-custom-h", (v, el) => { v.customH = Number(el.value) || (v.customUnit === "%" ? 30 : 260); }, "input");
  bindTrackVizChange("track-viz-custom-unit", (v, el) => {
    v.customUnit = el.value || "px";
    if (v.customUnit === "%") {
      v.customW = 50;
      v.customH = 30;
    } else {
      v.customW = 1200;
      v.customH = 260;
    }
    v.size = "custom";
  });
  bindTrackVizChange("track-viz-brightness", (v, el) => { v.brightness = Number(el.value) || 100; }, "input");
  bindTrackVizChange("track-viz-glow", (v, el) => { v.glow = el.checked; });

  [
    ["track-viz-primary", "track-viz-primary-hex", "primaryColor"],
    ["track-viz-secondary", "track-viz-secondary-hex", "secondaryColor"],
    ["track-viz-bg", "track-viz-bg-hex", "bgColor"],
  ].forEach(([swatchId, hexId, prop]) => {
    const swatch = $(swatchId);
    const hex = $(hexId);
    if (swatch) {
      swatch.addEventListener("input", () => {
        const tr = getActiveTrack();
        if (!tr) return;
        ensureTrackOverrides(tr);
        tr.vizOverride[prop] = swatch.value.toUpperCase();
        if (hex) hex.value = swatch.value.toUpperCase();
        refreshAfterTrackOverride();
      });
    }
    if (hex) {
      hex.addEventListener("input", () => {
        const val = hex.value.trim();
        if (!/^#[0-9a-fA-F]{6}$/.test(val)) return;
        const tr = getActiveTrack();
        if (!tr) return;
        ensureTrackOverrides(tr);
        tr.vizOverride[prop] = val.toUpperCase();
        if (swatch) swatch.value = val.toUpperCase();
        refreshAfterTrackOverride();
      });
    }
  });

  const ovShowWrap = $("track-ov-show-pills");
  if (ovShowWrap) {
    ovShowWrap.querySelectorAll(".mode-pill").forEach((pillBtn) => {
      pillBtn.addEventListener("click", () => {
        const tr = getActiveTrack();
        if (!tr) return;
        ensureTrackOverrides(tr);
        tr.overlayOverride.show = pillBtn.dataset.ovShow || "inherit";
        refreshAfterTrackOverride();
      });
    });
  }
  const ovDimWrap = $("track-ov-dim-pills");
  if (ovDimWrap) {
    ovDimWrap.querySelectorAll(".mode-pill").forEach((pillBtn) => {
      pillBtn.addEventListener("click", () => {
        const tr = getActiveTrack();
        if (!tr) return;
        ensureTrackOverrides(tr);
        tr.overlayOverride.dim = pillBtn.dataset.ovDim || "inherit";
        refreshAfterTrackOverride();
      });
    });
  }
  const bindTrackOvChange = (id, fn, evt = "input") => {
    const el = $(id);
    if (!el) return;
    el.addEventListener(evt, () => {
      const tr = getActiveTrack();
      if (!tr) return;
      ensureTrackOverrides(tr);
      fn(tr.overlayOverride, el);
      refreshAfterTrackOverride();
    });
  };
  bindTrackOvChange("track-ov-font", (o, el) => { o.font = el.value; }, "input");
  bindTrackOvChange("track-ov-duration", (o, el) => { o.duration = el.value; }, "input");
  bindTrackOvChange("track-ov-transition", (o, el) => { o.transition = el.value; }, "change");

  const framingWrap = $("loop-dock-framing");
  if (framingWrap) {
    framingWrap.querySelectorAll(".mode-pill").forEach((pillBtn) => {
      pillBtn.addEventListener("click", () => {
        const tr = getActiveTrack();
        if (!tr) return;
        setTrackLayerMode(tr.id, pillBtn.dataset.layerMode);
      });
    });
  }

  const setMode = (mode) => {
    loopState.mode = mode;
    $("loop-mode-static").classList.toggle("is-active", mode === "static");
    $("loop-mode-animate").classList.toggle("is-active", mode === "animate");
    $("loop-mode-static").setAttribute("aria-selected", String(mode === "static"));
    $("loop-mode-animate").setAttribute("aria-selected", String(mode === "animate"));
    $("loop-dock-animate-body").hidden = mode !== "animate";
    syncPerTrackSections(getActiveTrack());
    if (mode === "animate") {
      const tr = getActiveTrack();
      if (tr) ensureTrackBPM(tr);
      refreshTrackEstimate(true);
    }
  };

  $("loop-mode-static").addEventListener("click", () => setMode("static"));
  $("loop-mode-animate").addEventListener("click", () => setMode("animate"));

  dock.querySelectorAll(".loop-preset-btn").forEach((btn) => {
    btn.addEventListener("click", () => {
      loopState.effectStyle = btn.dataset.style || "warm-glow";
      dock.querySelectorAll(".loop-preset-btn").forEach((b) => b.classList.toggle("is-active", b === btn));
      const descEl = $("track-loop-style-desc");
      if (descEl) {
        descEl.textContent = styleDescriptions[loopState.effectStyle] || styleDescriptions["warm-glow"];
      }
    });
  });

  const bpmInput = $("track-loop-bpm-input");
  if (bpmInput) {
    bpmInput.addEventListener("input", () => {
      const tr = getActiveTrack();
      if (!tr) return;
      const val = parseFloat(bpmInput.value);
      if (!Number.isFinite(val) || val < 40 || val > 220) return;
      loopState.bpmOverrides[tr.id] = val;
      $("track-loop-beat-toggle").checked = true;
      applyTrackBPMDisplay(tr);
      refreshTrackEstimate(true);
    });
  }

  const bpmReset = $("track-loop-bpm-reset");
  if (bpmReset) {
    bpmReset.addEventListener("click", () => {
      const tr = getActiveTrack();
      if (!tr) return;
      delete loopState.bpmOverrides[tr.id];
      applyTrackBPMDisplay(tr);
      refreshTrackEstimate(true);
    });
  }

  $("track-loop-beat-toggle").addEventListener("change", () => {
    const tr = getActiveTrack();
    if (tr) applyTrackBPMDisplay(tr);
    refreshTrackEstimate(true);
  });

  $("track-loop-file-input").addEventListener("change", (e) => {
    const file = e.target.files && e.target.files[0];
    const tr = getActiveTrack();
    if (tr) {
      if (file) {
        loopState.refFiles[tr.id] = file;
      } else {
        delete loopState.refFiles[tr.id];
      }
    }
    $("track-loop-ref-name").textContent = file ? file.name : "Defaults to Track cover art / sidecar";
  });

  $("track-loop-subtlety").addEventListener("input", () => {
    $("track-loop-subtlety-val").textContent = `${$("track-loop-subtlety").value}%`;
  });
  $("track-loop-engine").addEventListener("change", () => {
    syncPromptVisibility();
    refreshTrackEstimate(true);
  });
  $("track-loop-duration").addEventListener("change", () => refreshTrackEstimate(true));

  $("track-loop-generate-btn").addEventListener("click", async () => {
    const tr = getActiveTrack();
    if (!tr || !state.sessionId) return;
    const statusEl = $("track-loop-status");
    const btn = $("track-loop-generate-btn");
    const eng = parseEngine($("track-loop-engine").value);
    const activeBPM = effectiveTrackBPM(tr);
    await refreshTrackEstimate(false);
    let confirmCostUsd = 0;
    if (eng.providerId !== "local" && loopState.lastTrackEstimateUsd > 0) {
      confirmCostUsd = loopState.lastTrackEstimateUsd;
      if (typeof window.confirm === "function" && !window.confirm(`Generate seamless loop via ${eng.providerId} for estimated ~$${confirmCostUsd.toFixed(2)}?`)) {
        return;
      }
    }
    const opts = {
      providerId: eng.providerId,
      modelId: eng.modelId,
      prompt: $("track-loop-prompt").value.trim(),
      effectStyle: loopState.effectStyle,
      motionSubtlety: parseInt($("track-loop-subtlety").value, 10) || 45,
      durationSec: parseFloat($("track-loop-duration").value) || 6.0,
      resolution: "1080p",
      lockStartEndFrame: $("track-loop-lock-frames").checked,
      autoSeamPolish: $("track-loop-seam-polish").checked,
      followTrackBeat: $("track-loop-beat-toggle").checked,
      trackBpm: activeBPM,
      layerMode: effectiveTrackLayerMode(tr) === "card" ? "card" : "fullscreen",
      confirmCostUsd,
    };
    btn.disabled = true;
    statusEl.textContent = "Starting seamless loop generation…";
    try {
      const fd = new FormData();
      fd.append("options", JSON.stringify(opts));
      const refFile = loopState.refFiles[tr.id] || null;
      if (refFile) fd.append("file", refFile);
      const resp = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(tr.id)}/loop/generate?async=1`, {
        method: "POST",
        body: fd,
      });
      const startData = await resp.json();
      if (!resp.ok) throw new Error(startData.error || `HTTP ${resp.status}`);
      const data = startData.eventsUrl
        ? await waitForLoopJobSSE(startData.eventsUrl, statusEl)
        : startData;

      tr.mediaSource = "upload";
      tr.mediaKind = "video";
      tr.mediaName = data.mediaName;
      tr.previewSrc = `${data.previewUrl}?v=${++state.mediaBustCounter}`;
      tr.layerMode = data.layerMode || tr.layerMode || "fullscreen";
      tr.layerModePinned = true;
      tr.explicitEmpty = false;
      tr.isLoop = true;
      tr.loopProvider = data.providerId || eng.providerId || "local";
      tr.loopModel = data.modelId || eng.modelId || "";
      tr.effectStyle = data.effectStyle || loopState.effectStyle;
      tr.beatReactive = Boolean(data.beatReactive);
      tr.trackBpm = Number(data.trackBpm || activeBPM || 0);
      tr.motionSubtlety = Number(data.motionSubtlety || opts.motionSubtlety || 0);
      state.perTrackEnabled = true;

      statusEl.textContent = data.fromCache
        ? `Loaded cached ${data.durationSec}s ${loopState.effectStyle} loop ($0.00).`
        : `Attached ${data.durationSec}s ${loopState.effectStyle} loop (${data.providerId}).`;
      renderAll();
    } catch (err) {
      statusEl.textContent = `Loop error: ${err.message}`;
    } finally {
      btn.disabled = false;
    }
  });

  const bgEngSel = $("backdrop-loop-engine");
  if (bgEngSel) {
    bgEngSel.addEventListener("change", () => refreshBackdropEstimate(true));
  }

  const bgGenBtn = $("backdrop-loop-generate-btn");
  if (bgGenBtn) {
    bgGenBtn.addEventListener("click", async () => {
      const statusEl = $("backdrop-loop-status");
      if (!state.sessionId) {
        statusEl.textContent = "Probe or upload Tracks first to initialize a session.";
        return;
      }
      const file = state.bgFile || ($("bg-file-input") && $("bg-file-input").files && $("bg-file-input").files[0]);
      if (!file) {
        statusEl.textContent = "Drop or select a Background Visual image/video above first.";
        return;
      }
      const eng = parseEngine($("backdrop-loop-engine").value);
      const bgStyle = ($("backdrop-loop-style") && $("backdrop-loop-style").value) || "warm-glow";
      await refreshBackdropEstimate(false);
      let confirmCostUsd = 0;
      if (eng.providerId !== "local" && loopState.lastBackdropEstimateUsd > 0) {
        confirmCostUsd = loopState.lastBackdropEstimateUsd;
        if (typeof window.confirm === "function" && !window.confirm(`Animate Layer 0 Mix Backdrop via ${eng.providerId} for estimated ~$${confirmCostUsd.toFixed(2)}?`)) {
          return;
        }
      }
      bgGenBtn.disabled = true;
      statusEl.textContent = "Starting Layer 0 Mix Backdrop loop…";
      try {
        const fd = new FormData();
        fd.append("options", JSON.stringify({
          providerId: eng.providerId,
          modelId: eng.modelId,
          effectStyle: bgStyle,
          prompt: $("backdrop-loop-prompt").value.trim(),
          durationSec: 6.0,
          resolution: "1080p",
          layerMode: "fullscreen",
          confirmCostUsd,
        }));
        fd.append("file", file);
        const resp = await fetch(`/api/sessions/${encodeURIComponent(state.sessionId)}/backdrop/loop/generate?async=1`, {
          method: "POST",
          body: fd,
        });
        const startData = await resp.json();
        if (!resp.ok) throw new Error(startData.error || `HTTP ${resp.status}`);
        const data = startData.eventsUrl
          ? await waitForLoopJobSSE(startData.eventsUrl, statusEl)
          : startData;

        state.backdropLoopUrl = `${data.previewUrl}?v=${++state.mediaBustCounter}`;
        state.backdropLoopActive = true;
        state.backdropLoopProvider = data.providerId || eng.providerId || "local";
        state.backdropLoopModel = data.modelId || eng.modelId || "";
        statusEl.textContent = data.fromCache
          ? `Layer 0 Mix Backdrop loop loaded from cache (${data.durationSec}s · $0.00).`
          : `Layer 0 Mix Backdrop loop active (${data.durationSec}s · ${bgStyle}).`;
        renderAll();
      } catch (err) {
        statusEl.textContent = `Backdrop loop error: ${err.message}`;
      } finally {
        bgGenBtn.disabled = false;
      }
    });
  }
}
