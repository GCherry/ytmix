// Native OS path picker and accessible loopback Web Folder Browser modal.
import { $, appendLog, normalizeFilename, state } from "./state.js";

let fbCallbacks = {
  onRenderAll: () => {},
  onProbeLocal: async () => {},
  onScheduleEstimate: () => {},
};

export function initFileBrowser(callbacks = {}) {
  fbCallbacks = { ...fbCallbacks, ...callbacks };
}

function setBrowseButtonsDisabled(disabled) {
  ["browse-audio-dir-btn", "browse-out-dir-btn", "browse-bg-path-btn"].forEach((id) => {
    const btn = $(id);
    if (btn) btn.disabled = disabled;
  });
}

export async function pickNativePath(target, triggerEl) {
  if (!state.health || !state.health.localPathsAllowed || state.pickerBusy) return;
  const isBG = target === "bgFile";
  const kind = isBG ? "bgFile" : "folder";
  const initialPath = isBG
    ? $("bg-path-input").value.trim()
    : (target === "outDir" ? $("out-dir-input").value.trim() : $("audio-dir-input").value.trim());

  state.pickerBusy = true;
  setBrowseButtonsDisabled(true);
  let fallbackToModal = false;
  try {
    const res = await fetch("/api/fs/pick", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ kind, initialPath }),
    });
    let data = {};
    try {
      data = await res.json();
    } catch {
      data = {};
    }
    if (res.status === 503 && data && data.fallback) {
      fallbackToModal = true;
      return;
    }
    if (!res.ok) {
      appendLog(`Browse error: ${data.error || "Unable to open native picker"}`);
      return;
    }
    if (data.cancelled || !data.path) {
      return;
    }
    if (target === "audioDir") {
      $("audio-dir-input").value = data.path;
      fbCallbacks.onRenderAll();
      await fbCallbacks.onProbeLocal();
    } else if (target === "outDir") {
      $("out-dir-input").value = data.path;
      fbCallbacks.onRenderAll();
    } else if (target === "bgFile") {
      $("bg-path-input").value = data.path;
      fbCallbacks.onRenderAll();
    }
  } catch (err) {
    appendLog(`Browse error: ${err.message}`);
  } finally {
    state.pickerBusy = false;
    const allowLocal = Boolean(state.health && state.health.localPathsAllowed);
    setBrowseButtonsDisabled(!allowLocal);
    if (fallbackToModal && allowLocal) {
      if (target === "audioDir" || target === "outDir") {
        openFSModal(target, triggerEl);
      } else {
        appendLog("Native file picker unavailable in this environment; enter a local Background Visual path manually.");
        $("bg-path-input").focus();
      }
    } else if (triggerEl && typeof triggerEl.focus === "function" && !triggerEl.disabled) {
      triggerEl.focus();
    }
  }
}

export async function openFSModal(mode, triggerEl) {
  if (!state.health || !state.health.localPathsAllowed) return;
  state.fsModal.mode = mode;
  state.fsModal.returnFocusEl = triggerEl || document.activeElement;
  state.fsModal.open = true;

  const isOut = mode === "outDir";
  $("fs-modal-title").textContent = isOut ? "Choose Output Location" : "Choose Audio Folder";
  $("fs-modal-subtitle").textContent = isOut
    ? "Pick or create a destination folder and set output filenames."
    : "Pick a folder containing .mp3 Tracks to scan.";
  $("fs-confirm-btn").textContent = isOut ? "Select This Folder" : "Use Audio Folder";
  $("fs-filenames-section").hidden = !isOut;
  if (isOut) {
    $("fs-modal-out-name").value = $("out-path-input").value.trim() || "output.mp4";
    $("fs-modal-ts-name").value = $("timestamps-path-input").value.trim() || "timestamps.txt";
  }
  $("fs-new-folder-input").value = "";
  setModalError("");

  $("fs-modal").hidden = false;
  const initialPath = isOut ? $("out-dir-input").value.trim() : $("audio-dir-input").value.trim();
  const ok = await loadFSList(initialPath, true);
  if (!ok && initialPath) {
    await loadFSList("", false);
  }
  $("fs-confirm-btn").focus();
}

export function closeFSModal() {
  if (!state.fsModal.open) return;
  state.fsModal.open = false;
  $("fs-modal").hidden = true;
  setModalError("");
  if (state.fsModal.returnFocusEl && typeof state.fsModal.returnFocusEl.focus === "function") {
    state.fsModal.returnFocusEl.focus();
  }
  state.fsModal.returnFocusEl = null;
}

function setModalError(msg) {
  const el = $("fs-modal-error");
  if (!msg) {
    el.textContent = "";
    el.hidden = true;
    return;
  }
  el.textContent = msg;
  el.hidden = false;
}

export async function loadFSList(dirPath, silentOnMiss) {
  setModalError("");
  const query = dirPath ? `?path=${encodeURIComponent(dirPath)}` : "";
  try {
    const res = await fetch(`/api/fs/list${query}`);
    const data = await res.json();
    if (!res.ok) {
      if (silentOnMiss && (res.status === 404 || res.status === 403)) {
        return false;
      }
      throw new Error(data.error || "Cannot list directory");
    }
    state.fsModal.current = data.current || "";
    state.fsModal.parent = data.parent || "";
    state.fsModal.roots = Array.isArray(data.roots) ? data.roots : [];
    state.fsModal.entries = Array.isArray(data.entries) ? data.entries : [];
    renderFSModal();
    return true;
  } catch (err) {
    setModalError(err.message);
    return false;
  }
}

function renderFSModal() {
  const rootsBar = $("fs-roots-bar");
  rootsBar.innerHTML = "";
  let bestMatchPath = "";
  for (const root of state.fsModal.roots) {
    if (root.path && state.fsModal.current.startsWith(root.path) && root.path.length > bestMatchPath.length) {
      bestMatchPath = root.path;
    }
  }
  for (const root of state.fsModal.roots) {
    const chip = document.createElement("button");
    chip.type = "button";
    chip.className = "fs-root-chip" + (root.path === bestMatchPath ? " is-active" : "");
    chip.textContent = root.label;
    chip.title = root.path;
    chip.addEventListener("click", () => loadFSList(root.path, false));
    rootsBar.appendChild(chip);
  }

  $("fs-current-path").textContent = state.fsModal.current || "/";
  $("fs-up-btn").disabled = !state.fsModal.parent;

  const listEl = $("fs-entries-list");
  listEl.innerHTML = "";
  if (state.fsModal.entries.length === 0) {
    const empty = document.createElement("div");
    empty.className = "fs-empty";
    empty.textContent = "No subfolders here — click New Folder or confirm this folder.";
    listEl.appendChild(empty);
    return;
  }

  for (const entry of state.fsModal.entries) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "fs-entry-btn";
    btn.setAttribute("role", "option");

    const nameSpan = document.createElement("span");
    nameSpan.textContent = entry.name;

    const metaSpan = document.createElement("span");
    metaSpan.className = "fs-entry-meta";
    metaSpan.textContent = "Open";

    btn.append(nameSpan, metaSpan);
    btn.addEventListener("click", () => loadFSList(entry.path, false));
    listEl.appendChild(btn);
  }
}

export async function createNewFolder() {
  const name = $("fs-new-folder-input").value.trim();
  if (!name) {
    setModalError("Enter a folder name first.");
    $("fs-new-folder-input").focus();
    return;
  }
  setModalError("");
  try {
    const res = await fetch("/api/fs/mkdir", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ parentDir: state.fsModal.current, name }),
    });
    const data = await res.json();
    if (!res.ok) {
      throw new Error(data.error || "Cannot create folder");
    }
    $("fs-new-folder-input").value = "";
    await loadFSList(data.path || state.fsModal.current, false);
  } catch (err) {
    setModalError(err.message);
  }
}

export function confirmFSModal() {
  if (!state.fsModal.current) {
    closeFSModal();
    return;
  }
  if (state.fsModal.mode === "outDir") {
    $("out-dir-input").value = state.fsModal.current;
    $("out-path-input").value = normalizeFilename($("fs-modal-out-name").value, ".mp4", "output.mp4");
    $("timestamps-path-input").value = normalizeFilename($("fs-modal-ts-name").value, ".txt", "timestamps.txt");
    fbCallbacks.onRenderAll();
  } else {
    $("audio-dir-input").value = state.fsModal.current;
    fbCallbacks.onScheduleEstimate(false);
  }
  closeFSModal();
}

export function handleModalKeydown(e) {
  if (!state.fsModal.open) return;
  if (e.key === "Escape") {
    e.preventDefault();
    closeFSModal();
    return;
  }
  if (e.key !== "Tab") return;
  const dialog = $("fs-modal").querySelector(".modal-dialog");
  const focusables = Array.from(
    dialog.querySelectorAll('button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])')
  ).filter((el) => !el.closest("[hidden]"));
  if (focusables.length === 0) return;
  const first = focusables[0];
  const last = focusables[focusables.length - 1];
  if (e.shiftKey && document.activeElement === first) {
    e.preventDefault();
    last.focus();
  } else if (!e.shiftKey && document.activeElement === last) {
    e.preventDefault();
    first.focus();
  }
}
