// Completion sound Web Audio synthesizer and font catalog/comboboxes.
import { $, state } from "./state.js";

const SOUND_STORAGE_ENABLED = "ytmix.sound.enabled";
const SOUND_STORAGE_PRESET = "ytmix.sound.preset";
const SOUND_PRESETS = ["chime", "tape", "ding", "ambient"];
let soundAudioCtx = null;

function loadSoundPrefs() {
  let enabled = true;
  let preset = "chime";
  try {
    const savedEnabled = window.localStorage.getItem(SOUND_STORAGE_ENABLED);
    if (savedEnabled === "false") enabled = false;
    const savedPreset = window.localStorage.getItem(SOUND_STORAGE_PRESET);
    if (savedPreset && SOUND_PRESETS.includes(savedPreset)) preset = savedPreset;
  } catch (_) {}
  return { enabled, preset };
}

export const soundPrefs = loadSoundPrefs();
state.soundEnabled = soundPrefs.enabled;
state.soundPreset = soundPrefs.preset;

export function getSoundCLISpec() {
  return soundPrefs.enabled ? soundPrefs.preset : "none";
}

function saveSoundPrefs() {
  try {
    window.localStorage.setItem(SOUND_STORAGE_ENABLED, String(Boolean(soundPrefs.enabled)));
    window.localStorage.setItem(SOUND_STORAGE_PRESET, soundPrefs.preset);
  } catch (_) {}
}

export function unlockSoundAudioContext() {
  const AC = window.AudioContext || window.webkitAudioContext;
  if (!AC) return null;
  if (!soundAudioCtx) {
    soundAudioCtx = new AC();
  }
  if (soundAudioCtx.state === "suspended") {
    soundAudioCtx.resume().catch(() => {});
  }
  return soundAudioCtx;
}

function scheduleTone(ctx, { freq, type = "sine", start, dur, peak = 0.22, attack = 0.015 }) {
  const osc = ctx.createOscillator();
  const gain = ctx.createGain();
  osc.type = type;
  osc.frequency.setValueAtTime(freq, start);

  gain.gain.setValueAtTime(0.0001, start);
  gain.gain.linearRampToValueAtTime(peak, start + attack);
  gain.gain.exponentialRampToValueAtTime(0.0001, start + dur);

  osc.connect(gain);
  gain.connect(ctx.destination);
  osc.start(start);
  osc.stop(start + dur + 0.02);
}

export function playCompletionSound(kind, presetOverride) {
  if (kind !== "preview" && !soundPrefs.enabled) return;
  let ctx;
  try {
    ctx = unlockSoundAudioContext();
  } catch (_) {
    return;
  }
  if (!ctx) return;

  const now = ctx.currentTime + 0.02;
  if (kind === "error") {
    // Muted descending two-tone (E4 -> C4, soft triangle wave).
    scheduleTone(ctx, { freq: 329.63, type: "triangle", start: now, dur: 0.22, peak: 0.16, attack: 0.014 });
    scheduleTone(ctx, { freq: 261.63, type: "triangle", start: now + 0.15, dur: 0.29, peak: 0.15, attack: 0.014 });
    return;
  }

  const preset = SOUND_PRESETS.includes(presetOverride) ? presetOverride : soundPrefs.preset;
  switch (preset) {
    case "tape": {
      // Short warm low-mid thump + detuned A5 bell pair + soft E6 overtone.
      const thumpOsc = ctx.createOscillator();
      const thumpGain = ctx.createGain();
      thumpOsc.type = "sine";
      thumpOsc.frequency.setValueAtTime(115, now);
      thumpOsc.frequency.exponentialRampToValueAtTime(58, now + 0.055);
      thumpGain.gain.setValueAtTime(0.0001, now);
      thumpGain.gain.linearRampToValueAtTime(0.24, now + 0.006);
      thumpGain.gain.exponentialRampToValueAtTime(0.0001, now + 0.065);
      thumpOsc.connect(thumpGain);
      thumpGain.connect(ctx.destination);
      thumpOsc.start(now);
      thumpOsc.stop(now + 0.08);

      scheduleTone(ctx, { freq: 880.0, type: "sine", start: now + 0.025, dur: 0.42, peak: 0.14, attack: 0.008 });
      scheduleTone(ctx, { freq: 883.0, type: "sine", start: now + 0.025, dur: 0.42, peak: 0.14, attack: 0.008 });
      scheduleTone(ctx, { freq: 1318.51, type: "sine", start: now + 0.025, dur: 0.18, peak: 0.05, attack: 0.008 });
      break;
    }
    case "ding":
      // Crisp two-tone perfect fifth (G4 -> D5).
      scheduleTone(ctx, { freq: 392.0, type: "sine", start: now, dur: 0.24, peak: 0.22, attack: 0.008 });
      scheduleTone(ctx, { freq: 587.33, type: "sine", start: now + 0.095, dur: 0.29, peak: 0.24, attack: 0.008 });
      break;
    case "ambient": {
      // Slow zero-startle pad chord (C4 + E4 + G4 + B4).
      const chord = [
        { freq: 261.63, peak: 0.12 },
        { freq: 329.63, peak: 0.10 },
        { freq: 392.0, peak: 0.10 },
        { freq: 493.88, peak: 0.08 },
      ];
      chord.forEach(({ freq, peak }) => {
        scheduleTone(ctx, { freq, type: "sine", start: now, dur: 1.12, peak, attack: 0.25 });
      });
      break;
    }
    case "chime":
    default: {
      // Warm Studio Chime: rising major-7th arpeggio (F4 -> A4 -> C5 -> E5).
      const notes = [
        { freq: 349.23, offset: 0.0, dur: 0.55 },
        { freq: 440.0, offset: 0.075, dur: 0.52 },
        { freq: 523.25, offset: 0.15, dur: 0.50 },
        { freq: 659.25, offset: 0.225, dur: 0.54 },
      ];
      notes.forEach(({ freq, offset, dur }) => {
        scheduleTone(ctx, { freq, type: "sine", start: now + offset, dur, peak: 0.16, attack: 0.015 });
        scheduleTone(ctx, { freq, type: "triangle", start: now + offset, dur, peak: 0.06, attack: 0.015 });
      });
      break;
    }
  }
}

export function initSoundControls({ onChange } = {}) {
  const toggle = $("sound-notify-toggle");
  const select = $("sound-preset-select");
  const previewBtn = $("sound-preview-btn");
  if (!toggle || !select || !previewBtn) return;

  toggle.checked = soundPrefs.enabled;
  select.value = soundPrefs.preset;
  select.disabled = !soundPrefs.enabled;

  toggle.addEventListener("change", () => {
    soundPrefs.enabled = toggle.checked;
    state.soundEnabled = soundPrefs.enabled;
    select.disabled = !soundPrefs.enabled;
    saveSoundPrefs();
    if (soundPrefs.enabled) {
      unlockSoundAudioContext();
    }
    if (typeof onChange === "function") onChange();
  });
  select.addEventListener("change", () => {
    if (SOUND_PRESETS.includes(select.value)) {
      soundPrefs.preset = select.value;
      state.soundPreset = soundPrefs.preset;
      saveSoundPrefs();
      if (typeof onChange === "function") onChange();
    }
  });
  previewBtn.addEventListener("click", () => {
    playCompletionSound("preview", select.value);
  });
}

export function formatCSSFontFamily(fontName) {
  const clean = String(fontName || "Arial").trim() || "Arial";
  return `"${clean.replace(/\\/g, "\\\\").replace(/"/g, '\\"')}", sans-serif`;
}

const fontCatalog = {
  defaultFont: "Arial",
  bundled: [],
  system: [],
};
const fontComboboxRefreshers = [];

function registerBundledFontFaces(bundled) {
  let styleEl = document.getElementById("bundled-font-faces");
  if (!styleEl) {
    styleEl = document.createElement("style");
    styleEl.id = "bundled-font-faces";
    document.head.appendChild(styleEl);
  }
  const rules = [];
  for (const f of bundled) {
    if (!f || !f.family || !f.url) continue;
    const safeFam = String(f.family).replace(/\\/g, "\\\\").replace(/"/g, '\\"');
    const safeUrl = String(f.url).replace(/"/g, "%22");
    rules.push(`@font-face { font-family: "${safeFam}"; src: url("${safeUrl}") format("truetype"); font-display: swap; }`);
  }
  styleEl.textContent = rules.join("\n");
}

export async function loadFonts({ onLoaded } = {}) {
  try {
    const res = await fetch("/api/fonts");
    if (!res.ok) return;
    const data = await res.json();
    fontCatalog.defaultFont = data.defaultFont || "Arial";
    fontCatalog.bundled = Array.isArray(data.bundled) ? data.bundled : [];
    fontCatalog.system = Array.isArray(data.system) ? data.system : [];
    registerBundledFontFaces(fontCatalog.bundled);
    fontComboboxRefreshers.forEach((fn) => fn());
    if (typeof onLoaded === "function") onLoaded();
  } catch {
    // Keep graceful fallback to typed font names.
  }
}

export function initFontComboboxes() {
  document.querySelectorAll(".font-combobox").forEach((wrap) => {
    const input = wrap.querySelector(".font-combobox-input");
    const toggleBtn = wrap.querySelector(".font-combobox-toggle");
    const menu = wrap.querySelector(".font-combobox-menu");
    if (!input || !menu) return;

    const isTrackPicker = wrap.dataset.fontPicker === "track";
    let isOpen = false;
    let activeIdx = -1;

    const getOptions = () => Array.from(menu.querySelectorAll(".font-combobox-option"));

    const setActive = (idx) => {
      const opts = getOptions();
      if (opts.length === 0) {
        activeIdx = -1;
        return;
      }
      activeIdx = ((idx % opts.length) + opts.length) % opts.length;
      opts.forEach((o, i) => {
        const active = i === activeIdx;
        o.classList.toggle("is-active", active);
        if (active) o.scrollIntoView({ block: "nearest" });
      });
    };

    const renderMenu = (filterText) => {
      const q = String(filterText || "").trim().toLowerCase();
      const currentVal = input.value.trim();
      menu.innerHTML = "";
      activeIdx = -1;

      const appendOption = (family, tag, previewFont, valueOverride) => {
        const val = valueOverride !== undefined ? valueOverride : family;
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "font-combobox-option";
        btn.setAttribute("role", "option");
        btn.dataset.fontValue = val;
        const isSelected = val.toLowerCase() === currentVal.toLowerCase();
        if (isSelected) btn.classList.add("is-selected");
        btn.setAttribute("aria-selected", String(isSelected));

        const nameSpan = document.createElement("span");
        nameSpan.className = "font-combobox-option-name";
        nameSpan.textContent = family;
        if (previewFont) {
          nameSpan.style.fontFamily = formatCSSFontFamily(previewFont);
        }
        btn.appendChild(nameSpan);

        if (tag) {
          const tagSpan = document.createElement("span");
          tagSpan.className = "font-combobox-option-tag";
          tagSpan.textContent = tag;
          btn.appendChild(tagSpan);
        }

        btn.addEventListener("mousedown", (e) => {
          e.preventDefault();
          selectFont(val);
        });
        menu.appendChild(btn);
      };

      const appendGroup = (label) => {
        const hdr = document.createElement("div");
        hdr.className = "font-combobox-group";
        hdr.textContent = label;
        menu.appendChild(hdr);
      };

      if (isTrackPicker && (!q || "inherit mix default".includes(q))) {
        appendOption("Inherit Mix Default", "Default", null, "");
      }

      const matchedBundled = fontCatalog.bundled.filter((f) => {
        if (!q) return true;
        return f.family.toLowerCase().includes(q) || String(f.category || "").toLowerCase().includes(q);
      });
      if (matchedBundled.length > 0) {
        appendGroup(`Bundled Fonts · SIL OFL (${matchedBundled.length})`);
        matchedBundled.forEach((f) => appendOption(f.family, f.category || "Bundled", f.family));
      }

      const matchedSystem = fontCatalog.system.filter((fam) => !q || fam.toLowerCase().includes(q));
      if (matchedSystem.length > 0) {
        appendGroup(`System Fonts (${matchedSystem.length})`);
        matchedSystem.forEach((fam) => appendOption(fam, "", null));
      }

      if (menu.children.length === 0) {
        const empty = document.createElement("div");
        empty.className = "font-combobox-empty";
        empty.textContent = q
          ? `No listed font matches "${filterText.trim()}". Press Enter to use it as a custom font.`
          : "No fonts discovered yet.";
        menu.appendChild(empty);
      }
    };

    const openMenu = (showAll) => {
      renderMenu(showAll ? "" : input.value);
      menu.hidden = false;
      isOpen = true;
      input.setAttribute("aria-expanded", "true");
    };

    const closeMenu = () => {
      menu.hidden = true;
      isOpen = false;
      activeIdx = -1;
      input.setAttribute("aria-expanded", "false");
    };

    let suppressOpen = false;
    const selectFont = (val) => {
      input.value = val;
      closeMenu();
      suppressOpen = true;
      try {
        input.dispatchEvent(new Event("input", { bubbles: true }));
      } finally {
        suppressOpen = false;
      }
    };

    input.addEventListener("focus", () => openMenu(true));
    input.addEventListener("input", () => {
      if (suppressOpen) return;
      if (!isOpen) {
        openMenu(false);
      } else {
        renderMenu(input.value);
      }
    });
    input.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        if (!isOpen) openMenu(true);
        setActive(activeIdx + 1);
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        if (!isOpen) openMenu(true);
        setActive(activeIdx - 1);
      } else if (e.key === "Enter") {
        if (isOpen && activeIdx >= 0) {
          e.preventDefault();
          const opts = getOptions();
          if (opts[activeIdx]) selectFont(opts[activeIdx].dataset.fontValue || "");
        } else {
          closeMenu();
        }
      } else if (e.key === "Escape" || e.key === "Tab") {
        closeMenu();
      }
    });

    if (toggleBtn) {
      toggleBtn.addEventListener("mousedown", (e) => {
        e.preventDefault();
        if (isOpen) {
          closeMenu();
        } else {
          input.focus();
          openMenu(true);
        }
      });
    }

    document.addEventListener("mousedown", (e) => {
      if (isOpen && !wrap.contains(e.target)) {
        closeMenu();
      }
    });

    fontComboboxRefreshers.push(() => {
      if (isOpen) renderMenu(input.value);
    });
  });
}
