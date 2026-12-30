// Web Audio Track auditioning, offscreen buffers, and 14 60fps <canvas> preset renderers.
import {
  $,
  appendLog,
  getEffectiveStageVisualizer,
  getTheme,
  resolveStageVisualizerRect,
  state,
} from "./state.js";

let auditionBarRenderer = null;
export function setAuditionBarRenderer(fn) {
  auditionBarRenderer = fn;
}
function notifyAuditionBar() {
  if (typeof auditionBarRenderer === "function") auditionBarRenderer();
}

// Web Audio Track Audition + 14 60fps Canvas Renderers
let audioCtx = null;
let analyser = null;
let analyserL = null;
let analyserR = null;
let freqBuf = null;
let timeBufL = null;
let timeBufR = null;
let mediaSourceCreated = false;
let stageAnimId = 0;

const specCanvas = document.createElement("canvas");
specCanvas.width = 480;
specCanvas.height = 270;
const specCtx = specCanvas.getContext("2d");

const histCanvas = document.createElement("canvas");
histCanvas.width = 480;
histCanvas.height = 220;
const histCtx = histCanvas.getContext("2d");

const phaseCanvas = document.createElement("canvas");
phaseCanvas.width = 480;
phaseCanvas.height = 270;
const phaseCtx = phaseCanvas.getContext("2d");

const radialCanvas = document.createElement("canvas");
radialCanvas.width = 960;
radialCanvas.height = 540;
const radialCtx = radialCanvas.getContext("2d");

const scopeHistory = [];
const MAX_SCOPE_HISTORY = 24;
const peakHold = { L: 0, R: 0, lSmooth: 0, rSmooth: 0 };

export function resetStageBuffers() {
  specCtx.clearRect(0, 0, specCanvas.width, specCanvas.height);
  histCtx.clearRect(0, 0, histCanvas.width, histCanvas.height);
  phaseCtx.clearRect(0, 0, phaseCanvas.width, phaseCanvas.height);
  radialCtx.clearRect(0, 0, radialCanvas.width, radialCanvas.height);
  scopeHistory.length = 0;
  peakHold.L = 0;
  peakHold.R = 0;
  peakHold.lSmooth = 0;
  peakHold.rSmooth = 0;
}

export function clearFadePreview() {
  state.fadePreviewStartMs = null;
  state.fadePreviewFactor = 1;
  state.fadePreviewState = "idle";
  const overlayEl = $("stage-overlay");
  if (overlayEl) {
    overlayEl.style.opacity = "";
  }
}

function ensureAudioGraph() {
  if (!audioCtx) {
    const AC = window.AudioContext || window.webkitAudioContext;
    if (!AC) {
      throw new Error("Web Audio API is not supported in this browser");
    }
    audioCtx = new AC();
    analyser = audioCtx.createAnalyser();
    analyser.fftSize = 1024;
    analyser.smoothingTimeConstant = 0.82;

    const splitter = audioCtx.createChannelSplitter(2);
    analyserL = audioCtx.createAnalyser();
    analyserR = audioCtx.createAnalyser();
    analyserL.fftSize = 512;
    analyserR.fftSize = 512;

    analyser.connect(splitter);
    splitter.connect(analyserL, 0);
    splitter.connect(analyserR, 1);
    analyser.connect(audioCtx.destination);

    freqBuf = new Uint8Array(analyser.frequencyBinCount);
    timeBufL = new Uint8Array(analyserL.fftSize);
    timeBufR = new Uint8Array(analyserR.fftSize);
  }
  if (!mediaSourceCreated) {
    const audioEl = $("audition-audio");
    const mediaSrc = audioCtx.createMediaElementSource(audioEl);
    mediaSrc.connect(analyser);
    mediaSourceCreated = true;
  }
  if (audioCtx.state === "suspended") {
    audioCtx.resume().catch(() => {});
  }
}

export async function playSelectedTrackAudition() {
  const tr = state.tracks[state.selectedTrackIdx];
  if (!state.sessionId || !tr || !tr.id) {
    stopAudition();
    return;
  }
  try {
    ensureAudioGraph();
    const audioEl = $("audition-audio");
    const nextSrc = `/api/sessions/${encodeURIComponent(state.sessionId)}/tracks/${encodeURIComponent(tr.id)}/audio`;
    if (audioEl.getAttribute("src") !== nextSrc) {
      audioEl.src = nextSrc;
    }
    await audioEl.play();
    state.auditioning = true;
    notifyAuditionBar();
  } catch (err) {
    state.auditioning = false;
    notifyAuditionBar();
    appendLog(`Audio audition error: ${err && err.message ? err.message : "playback failed"}`);
  }
}

export function stopAudition() {
  const audioEl = $("audition-audio");
  if (audioEl) {
    audioEl.pause();
    audioEl.removeAttribute("src");
  }
  if (state.auditioning) {
    state.auditioning = false;
    notifyAuditionBar();
  }
}

export function toggleAudition() {
  if (state.auditioning) {
    stopAudition();
  } else {
    playSelectedTrackAudition();
  }
}

const simFreq = new Float32Array(64);
const simWaveL = new Float32Array(256);
const simWaveR = new Float32Array(256);

function sampleAudio(t) {
  if (state.auditioning && analyser) {
    analyser.getByteFrequencyData(freqBuf);
    analyserL.getByteTimeDomainData(timeBufL);
    analyserR.getByteTimeDomainData(timeBufR);

    for (let i = 0; i < 64; i++) {
      const logIdx = Math.floor(Math.pow(i / 63, 1.7) * (freqBuf.length * 0.65));
      simFreq[i] = freqBuf[Math.min(freqBuf.length - 1, logIdx)] / 255;
    }
    for (let i = 0; i < 256; i++) {
      simWaveL[i] = (timeBufL[i] - 128) / 128;
      simWaveR[i] = (timeBufR[i] - 128) / 128;
    }
    return { freq: simFreq, waveL: simWaveL, waveR: simWaveR };
  }

  const beat = (t * 1.866) % 1;
  const kick = Math.exp(-beat * 6.5);
  const snare = Math.exp(-(((t * 1.866 + 0.5) % 1)) * 9.0) * 0.7;

  for (let i = 0; i < 64; i++) {
    const x = i / 63;
    const bass = Math.exp(-x * 7) * (0.45 + 0.52 * kick);
    const mid = Math.exp(-Math.pow((x - 0.32) * 4.2, 2)) * (0.28 + 0.28 * Math.sin(t * 2.4 + i * 0.25) + 0.25 * snare);
    const air = Math.exp(-Math.pow((x - 0.72) * 5.0, 2)) * (0.14 + 0.16 * Math.sin(t * 5.7 + i * 0.7));
    const shimmer = 0.05 * Math.sin(t * 9.3 + i * 1.1) + 0.05;
    simFreq[i] = Math.max(0.02, Math.min(1, bass + mid + air + shimmer));
  }
  for (let i = 0; i < 256; i++) {
    const ph = (i / 256) * Math.PI * 2;
    const env = 0.35 + 0.5 * kick;
    simWaveL[i] = env * (0.55 * Math.sin(ph * 2 + t * 5.5) + 0.25 * Math.sin(ph * 5 - t * 8.2) + 0.12 * Math.cos(ph * 11 + t * 14));
    simWaveR[i] = env * (0.55 * Math.sin(ph * 2 + t * 5.5 + 0.35) + 0.25 * Math.sin(ph * 5 - t * 8.2 - 0.4) + 0.12 * Math.cos(ph * 11 + t * 14 + 0.6));
  }
  return { freq: simFreq, waveL: simWaveL, waveR: simWaveR };
}

function drawStageBackground(ctx, th, W, H) {
  ctx.fillStyle = th.bg;
  ctx.fillRect(0, 0, W, H);
  const grad = ctx.createRadialGradient(W * 0.5, H * 0.48, 40, W * 0.5, H * 0.5, W * 0.65);
  grad.addColorStop(0, "rgba(255,255,255,0.03)");
  grad.addColorStop(1, "rgba(0,0,0,0.48)");
  ctx.fillStyle = grad;
  ctx.fillRect(0, 0, W, H);
}

function applyGlow(ctx, th, radius) {
  if (state.visualizerGlow) {
    ctx.shadowColor = th.glow;
    ctx.shadowBlur = radius;
  } else {
    ctx.shadowBlur = 0;
  }
}

function renderPresetBlack(ctx, W, H) {
  ctx.fillStyle = "#000000";
  ctx.fillRect(0, 0, W, H);
}

function renderPresetEmber(ctx, audio, W, H, t) {
  ctx.fillStyle = "#000000";
  ctx.fillRect(0, 0, W, H);

  const bass = (audio.freq[0] + audio.freq[1] + audio.freq[2] + audio.freq[3]) * 0.25;
  const breathe = 0.5 + 0.5 * Math.sin(t * 0.9);
  const midY = H * 0.60;

  const glowGrad = ctx.createRadialGradient(W * 0.5, midY, 12, W * 0.5, midY, W * 0.46);
  glowGrad.addColorStop(0, `rgba(154, 52, 18, ${(0.18 + bass * 0.16 + breathe * 0.04).toFixed(3)})`);
  glowGrad.addColorStop(0.45, `rgba(92, 30, 9, ${(0.10 + bass * 0.08).toFixed(3)})`);
  glowGrad.addColorStop(1, "rgba(0, 0, 0, 0)");
  ctx.fillStyle = glowGrad;
  ctx.fillRect(0, 0, W, H);

  const padX = 96;
  const spanW = W - padX * 2;
  [
    { width: 22, color: "rgba(124, 45, 18, 0.22)", blur: 24 },
    { width: 10, color: "rgba(154, 52, 18, 0.34)", blur: 14 },
    { width: 3.5, color: "rgba(194, 88, 34, 0.46)", blur: 6 },
  ].forEach((layer) => {
    ctx.save();
    ctx.strokeStyle = layer.color;
    ctx.lineWidth = layer.width;
    ctx.lineCap = "round";
    if (state.visualizerGlow) {
      ctx.shadowColor = "rgba(154, 52, 18, 0.45)";
      ctx.shadowBlur = layer.blur;
    }
    ctx.beginPath();
    for (let i = 0; i < 128; i++) {
      const x = padX + (i / 127) * spanW;
      const env = Math.sin((i / 127) * Math.PI);
      const y = midY + audio.waveL[i * 2] * (48 + bass * 30) * env;
      if (i === 0) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    }
    ctx.stroke();
    ctx.restore();
  });
}

function renderPresetNightLine(ctx, audio, th, W, H) {
  ctx.fillStyle = "#000000";
  ctx.fillRect(0, 0, W, H);

  const baseY = H * 0.72;
  const padX = 80;
  const spanW = W - padX * 2;

  ctx.strokeStyle = "rgba(51, 65, 85, 0.20)";
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.moveTo(padX, baseY);
  ctx.lineTo(W - padX, baseY);
  ctx.stroke();

  ctx.save();
  ctx.strokeStyle = th.id === "oled-ember" ? "rgba(154, 52, 18, 0.55)" : "rgba(71, 96, 130, 0.58)";
  ctx.lineWidth = 1.6;
  if (state.visualizerGlow) {
    ctx.shadowColor = "rgba(59, 79, 115, 0.35)";
    ctx.shadowBlur = 5;
  }
  ctx.beginPath();
  for (let i = 0; i < 180; i++) {
    const idx = Math.floor((i / 179) * 255);
    const x = padX + (i / 179) * spanW;
    const env = Math.pow(Math.sin((i / 179) * Math.PI), 0.6);
    const y = baseY + audio.waveL[idx] * (H * 0.08) * env;
    if (i === 0) ctx.moveTo(x, y);
    else ctx.lineTo(x, y);
  }
  ctx.stroke();
  ctx.restore();
}

function renderPresetNightFog(ctx, audio, W, H, t) {
  ctx.fillStyle = "#000000";
  ctx.fillRect(0, 0, W, H);

  const pools = [
    { x: 0.22, bin: 1, r: 230, rgb: "124, 45, 18" },
    { x: 0.38, bin: 4, r: 260, rgb: "154, 52, 18" },
    { x: 0.52, bin: 7, r: 280, rgb: "59, 46, 118" },
    { x: 0.68, bin: 10, r: 245, rgb: "49, 46, 129" },
    { x: 0.80, bin: 14, r: 210, rgb: "124, 45, 18" },
  ];

  pools.forEach((p, idx) => {
    const energy = audio.freq[p.bin] || 0.2;
    const driftX = W * p.x + Math.sin(t * 0.45 + idx * 1.4) * 24;
    const centerY = H * (0.90 - energy * 0.10);
    const radius = p.r + energy * 110;
    const alpha = Math.min(0.36, 0.10 + energy * 0.26);

    const grad = ctx.createRadialGradient(driftX, centerY, 8, driftX, centerY, radius);
    grad.addColorStop(0, `rgba(${p.rgb}, ${alpha.toFixed(3)})`);
    grad.addColorStop(0.55, `rgba(${p.rgb}, ${(alpha * 0.38).toFixed(3)})`);
    grad.addColorStop(1, "rgba(0, 0, 0, 0)");
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, W, H);
  });
}

function renderPresetLunarHalo(ctx, audio, th, W, H, t) {
  radialCtx.fillStyle = "rgba(0, 0, 0, 0.09)";
  radialCtx.fillRect(0, 0, W, H);

  const bass = (audio.freq[0] + audio.freq[1] + audio.freq[2]) / 3;
  const cx = W * 0.5;
  const cy = H * 0.48;
  const baseR = 114 + bass * 38 + Math.sin(t * 0.8) * 6;

  radialCtx.save();
  radialCtx.strokeStyle = th.id === "night-indigo"
    ? "rgba(59, 79, 115, 0.26)"
    : "rgba(154, 118, 72, 0.24)";
  radialCtx.lineWidth = 14;
  if (state.visualizerGlow) {
    radialCtx.shadowColor = th.id === "night-indigo"
      ? "rgba(59, 79, 115, 0.35)"
      : "rgba(154, 118, 72, 0.35)";
    radialCtx.shadowBlur = 22;
  }
  radialCtx.beginPath();
  for (let i = 0; i < 96; i++) {
    const a = (i / 96) * Math.PI * 2;
    const mod = audio.waveL[(i * 2) % 256] * 14;
    const x = cx + Math.cos(a) * (baseR + mod);
    const y = cy + Math.sin(a) * (baseR + mod);
    if (i === 0) radialCtx.moveTo(x, y);
    else radialCtx.lineTo(x, y);
  }
  radialCtx.closePath();
  radialCtx.stroke();

  radialCtx.strokeStyle = th.id === "night-indigo"
    ? "rgba(148, 163, 184, 0.24)"
    : "rgba(200, 175, 138, 0.24)";
  radialCtx.lineWidth = 1.6;
  radialCtx.stroke();
  radialCtx.restore();

  ctx.fillStyle = "#000000";
  ctx.fillRect(0, 0, W, H);
  ctx.drawImage(radialCanvas, 0, 0);
}

function renderPresetBars(ctx, audio, th, W, H) {
  const count = 48;
  const padX = 88;
  const usableW = W - padX * 2;
  const step = usableW / count;
  const barW = step * 0.68;
  const baseY = H * 0.78;
  const maxH = H * 0.56;

  const grad = ctx.createLinearGradient(0, baseY - maxH, 0, baseY);
  grad.addColorStop(0, th.secondary);
  grad.addColorStop(1, th.primary);
  ctx.fillStyle = grad;
  applyGlow(ctx, th, 16);

  for (let i = 0; i < count; i++) {
    const val = audio.freq[Math.floor((i / count) * 63)];
    const bh = Math.max(4, val * maxH);
    const x = padX + i * step;
    ctx.fillRect(x, baseY - bh, barW, bh);
  }
  ctx.shadowBlur = 0;

  ctx.fillStyle = th.primary;
  ctx.globalAlpha = 0.22;
  for (let i = 0; i < count; i++) {
    const val = audio.freq[Math.floor((i / count) * 63)];
    const bh = Math.max(2, val * maxH * 0.16);
    ctx.fillRect(padX + i * step, baseY + 4, barW, bh);
  }
  ctx.globalAlpha = 1;
}

function renderPresetWaves(ctx, audio, th, W, H) {
  const midY = H * 0.5;
  const amp = H * 0.28;
  const padX = 56;
  const usableW = W - padX * 2;

  ctx.strokeStyle = th.primary;
  ctx.lineWidth = 2.5;
  applyGlow(ctx, th, 14);
  ctx.beginPath();
  for (let i = 0; i < 160; i++) {
    const idx = Math.floor((i / 160) * 255);
    const v = Math.abs(audio.waveL[idx]);
    const x = padX + (i / 159) * usableW;
    const h = Math.max(2, v * amp);
    ctx.moveTo(x, midY - h);
    ctx.lineTo(x, midY + h);
  }
  ctx.stroke();

  ctx.strokeStyle = th.secondary;
  ctx.lineWidth = 2;
  ctx.beginPath();
  for (let i = 0; i < 256; i++) {
    const x = padX + (i / 255) * usableW;
    const y = midY + audio.waveR[i] * amp * 0.85;
    if (i === 0) ctx.moveTo(x, y);
    else ctx.lineTo(x, y);
  }
  ctx.stroke();
  ctx.shadowBlur = 0;
}

function renderPresetCqt(ctx, audio, th, W, H) {
  const keys = 60;
  const padX = 64;
  const usableW = W - padX * 2;
  const step = usableW / keys;
  const splitY = H * 0.64;

  applyGlow(ctx, th, 14);
  for (let i = 0; i < keys; i++) {
    const val = audio.freq[Math.min(63, Math.floor(i * 0.95))];
    const h = Math.max(3, val * H * 0.44);
    ctx.fillStyle = i % 12 === 0 ? th.secondary : th.primary;
    ctx.fillRect(padX + i * step, splitY - h, step * 0.72, h);
  }
  ctx.shadowBlur = 0;

  ctx.fillStyle = "rgba(255,255,255,0.12)";
  ctx.fillRect(padX, splitY + 3, usableW, 6);
  for (let i = 0; i < keys; i += 12) {
    ctx.fillStyle = th.secondary;
    ctx.fillRect(padX + i * step, splitY + 2, 3, 8);
  }

  for (let i = 0; i < keys; i++) {
    const val = audio.freq[Math.min(63, Math.floor(i * 0.95))];
    ctx.fillStyle = th.primary;
    ctx.globalAlpha = 0.12 + val * 0.65;
    ctx.fillRect(padX + i * step, splitY + 15, step * 0.85, H * 0.14);
  }
  ctx.globalAlpha = 1;
}

function renderPresetRadial(ctx, audio, th, W, H) {
  radialCtx.fillStyle = "rgba(5, 6, 6, 0.22)";
  radialCtx.fillRect(0, 0, W, H);

  const cx = W * 0.5;
  const cy = H * 0.49;
  const baseR = 92 + audio.freq[2] * 38;

  radialCtx.save();
  radialCtx.strokeStyle = th.primary;
  radialCtx.lineWidth = 2;
  if (state.visualizerGlow) {
    radialCtx.shadowColor = th.glow;
    radialCtx.shadowBlur = 14;
  }
  radialCtx.beginPath();
  for (let i = 0; i < 128; i++) {
    const a = (i / 128) * Math.PI * 2;
    const r = baseR + audio.waveL[i * 2] * 95 + audio.waveR[i * 2] * 45;
    const x = cx + Math.cos(a) * r;
    const y = cy + Math.sin(a) * r;
    if (i === 0) radialCtx.moveTo(x, y);
    else radialCtx.lineTo(x, y);
  }
  radialCtx.closePath();
  radialCtx.stroke();

  radialCtx.strokeStyle = th.secondary;
  radialCtx.lineWidth = 1.4;
  radialCtx.beginPath();
  for (let i = 0; i < 64; i++) {
    const l = audio.waveL[i * 4] * 120;
    const r = audio.waveR[i * 4] * 120;
    const px = cx + (l - r) * 0.7;
    const py = cy - (l + r) * 0.7;
    if (i === 0) radialCtx.moveTo(px, py);
    else radialCtx.lineTo(px, py);
  }
  radialCtx.stroke();
  radialCtx.restore();

  ctx.drawImage(radialCanvas, 0, 0);
}

function renderPresetSpectrogram(ctx, audio, th, W, H) {
  const sw = specCanvas.width;
  const sh = specCanvas.height;
  specCtx.drawImage(specCanvas, -2, 0);

  for (let y = 0; y < sh; y++) {
    const bin = Math.floor(((sh - 1 - y) / sh) * 63);
    const v = audio.freq[bin];
    if (v < 0.08) {
      specCtx.fillStyle = th.bg;
    } else {
      specCtx.fillStyle = v > 0.62 ? th.secondary : th.primary;
      specCtx.globalAlpha = Math.min(1, v * 1.15);
    }
    specCtx.fillRect(sw - 2, y, 2, 1);
    specCtx.globalAlpha = 1;
  }

  ctx.save();
  applyGlow(ctx, th, 8);
  ctx.drawImage(specCanvas, 48, 36, W - 96, H - 88);
  ctx.restore();
  ctx.strokeStyle = "rgba(255,255,255,0.12)";
  ctx.strokeRect(48, 36, W - 96, H - 88);
}

function renderPreset3DScope(ctx, audio, th, W, H) {
  const slice = [];
  for (let i = 0; i < 64; i++) {
    slice.push(audio.waveL[i * 4]);
  }
  scopeHistory.unshift(slice);
  if (scopeHistory.length > MAX_SCOPE_HISTORY) scopeHistory.pop();

  for (let d = scopeHistory.length - 1; d >= 0; d--) {
    const depth = d / MAX_SCOPE_HISTORY;
    const scale = 1 - depth * 0.62;
    const yBase = H * (0.76 - depth * 0.5);
    const alpha = (1 - depth) * 0.9;
    const pts = scopeHistory[d];

    ctx.save();
    ctx.globalAlpha = alpha;
    ctx.strokeStyle = d === 0 ? th.secondary : th.primary;
    ctx.lineWidth = d === 0 ? 3 : 1.5;
    if (d < 3) applyGlow(ctx, th, 12);

    ctx.beginPath();
    const span = (W - 140) * scale;
    const startX = (W - span) * 0.5;
    for (let i = 0; i < pts.length; i++) {
      const x = startX + (i / (pts.length - 1)) * span;
      const y = yBase + pts[i] * 72 * scale;
      if (i === 0) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    }
    ctx.stroke();
    ctx.restore();
  }
}

function renderPresetHistogram(ctx, audio, th, W, H) {
  const bins = 48;
  const counts = new Float32Array(bins);
  for (let i = 0; i < 256; i++) {
    const idx = Math.max(0, Math.min(bins - 1, Math.floor((audio.waveL[i] * 0.5 + 0.5) * (bins - 1))));
    counts[idx] += 1;
  }

  const hw = histCanvas.width;
  histCtx.drawImage(histCanvas, 0, 2);
  for (let i = 0; i < bins; i++) {
    const density = Math.min(1, counts[i] / 18);
    histCtx.fillStyle = density > 0.55 ? th.secondary : th.primary;
    histCtx.globalAlpha = 0.08 + density * 0.85;
    histCtx.fillRect((i / bins) * hw, 0, hw / bins, 2);
  }
  histCtx.globalAlpha = 1;

  ctx.drawImage(histCanvas, 64, H * 0.38, W - 128, H * 0.45);

  const padX = 64;
  const step = (W - padX * 2) / bins;
  ctx.fillStyle = th.primary;
  applyGlow(ctx, th, 10);
  for (let i = 0; i < bins; i++) {
    const barH = Math.min(115, (counts[i] / 18) * 115);
    ctx.fillRect(padX + i * step, H * 0.34 - barH, step - 2, barH);
  }
  ctx.shadowBlur = 0;
}

function renderPresetPhase(ctx, audio, th, W, H) {
  let num = 0;
  let denL = 0;
  let denR = 0;
  for (let i = 0; i < 256; i++) {
    num += audio.waveL[i] * audio.waveR[i];
    denL += audio.waveL[i] * audio.waveL[i];
    denR += audio.waveR[i] * audio.waveR[i];
  }
  const corr = denL > 0 && denR > 0 ? num / Math.sqrt(denL * denR) : 0;

  const pw = phaseCanvas.width;
  phaseCtx.drawImage(phaseCanvas, 0, 2);
  phaseCtx.fillStyle = "rgba(0,0,0,0.35)";
  phaseCtx.fillRect(0, 0, pw, 2);

  const xPos = ((corr + 1) * 0.5) * (pw - 20) + 10;
  phaseCtx.fillStyle = th.primary;
  phaseCtx.fillRect(xPos - 4, 0, 8, 3);

  const boxX = 110;
  const boxW = W - 220;
  ctx.drawImage(phaseCanvas, boxX, 42, boxW, H - 96);

  ctx.strokeStyle = th.secondary;
  ctx.setLineDash([5, 5]);
  ctx.beginPath();
  ctx.moveTo(W * 0.5, 42);
  ctx.lineTo(W * 0.5, H - 54);
  ctx.stroke();
  ctx.setLineDash([]);

  ctx.fillStyle = th.secondary;
  applyGlow(ctx, th, 12);
  const liveX = boxX + ((corr + 1) * 0.5) * boxW;
  ctx.beginPath();
  ctx.arc(liveX, 52, 6, 0, Math.PI * 2);
  ctx.fill();
  ctx.shadowBlur = 0;
}

function renderPresetVu(ctx, audio, th, W, H) {
  let rmsL = 0;
  let rmsR = 0;
  for (let i = 0; i < 256; i++) {
    rmsL += audio.waveL[i] * audio.waveL[i];
    rmsR += audio.waveR[i] * audio.waveR[i];
  }
  const levelL = Math.min(1, Math.sqrt(rmsL / 256) * 2.1);
  const levelR = Math.min(1, Math.sqrt(rmsR / 256) * 2.1);
  peakHold.lSmooth = peakHold.lSmooth * 0.72 + levelL * 0.28;
  peakHold.rSmooth = peakHold.rSmooth * 0.72 + levelR * 0.28;
  peakHold.L = Math.max(peakHold.L * 0.985, peakHold.lSmooth);
  peakHold.R = Math.max(peakHold.R * 0.985, peakHold.rSmooth);

  const padX = 110;
  const barW = W - padX * 2;
  const barH = 44;
  const segments = 32;
  const segGap = 4;
  const segW = (barW - segGap * (segments - 1)) / segments;

  [
    { label: "CH L", val: peakHold.lSmooth, peak: peakHold.L, y: H * 0.36 },
    { label: "CH R", val: peakHold.rSmooth, peak: peakHold.R, y: H * 0.54 },
  ].forEach((ch) => {
    ctx.fillStyle = "rgba(243,242,236,0.75)";
    ctx.font = "bold 14px monospace";
    ctx.fillText(ch.label, padX - 54, ch.y + 28);

    ctx.fillStyle = "rgba(255,255,255,0.06)";
    ctx.fillRect(padX, ch.y, barW, barH);

    applyGlow(ctx, th, 10);
    const lit = Math.round(ch.val * segments);
    for (let s = 0; s < segments; s++) {
      if (s < lit) {
        ctx.fillStyle = s > segments * 0.78 ? th.secondary : th.primary;
      } else {
        ctx.fillStyle = "rgba(255,255,255,0.07)";
        ctx.shadowBlur = 0;
      }
      ctx.fillRect(padX + s * (segW + segGap), ch.y + 4, segW, barH - 8);
    }
    ctx.shadowBlur = 0;

    const peakX = padX + Math.min(barW - 3, ch.peak * barW);
    ctx.fillStyle = th.secondary;
    ctx.fillRect(peakX, ch.y - 3, 3, barH + 6);
  });
}

function stageFrameLoop(nowMs) {
  const effViz = getEffectiveStageVisualizer();
  if (!effViz.isTrackOverride && state.bgMode !== "visualizer") {
    stageAnimId = 0;
    return;
  }
  const canvas = $("stage-canvas");
  const ctx = canvas.getContext("2d");
  const W = canvas.width;
  const H = canvas.height;
  const t = nowMs * 0.001;

  if (effViz.preset === "black") {
    renderPresetBlack(ctx, W, H);
    $("stage-fade-pill").hidden = true;
  } else {
    const th = effViz.theme === "custom"
      ? {
          id: "custom",
          name: "Custom Colors",
          primary: effViz.primaryColor || "#3EE6B5",
          secondary: effViz.secondaryColor || "#E8BE5A",
          bg: effViz.bgColor || "#0B0C0D",
        }
      : getTheme(effViz.theme);
    const audio = sampleAudio(t);
    const isDarkPreset = effViz.preset === "ember" || effViz.preset === "night-line" ||
      effViz.preset === "night-fog" || effViz.preset === "lunar-halo";
    if (isDarkPreset) {
      ctx.fillStyle = "#000000";
      ctx.fillRect(0, 0, W, H);
    } else {
      drawStageBackground(ctx, th, W, H);
    }

    const rect = resolveStageVisualizerRect(W, H, effViz);
    ctx.save();
    if (rect.isSub) {
      ctx.beginPath();
      ctx.rect(rect.x, rect.y, rect.w, rect.h);
      ctx.clip();
      ctx.translate(rect.x, rect.y);
      ctx.scale(rect.w / W, rect.h / H);
    }
    switch (effViz.preset) {
      case "ember": renderPresetEmber(ctx, audio, W, H, t); break;
      case "night-line": renderPresetNightLine(ctx, audio, th, W, H); break;
      case "night-fog": renderPresetNightFog(ctx, audio, W, H, t); break;
      case "lunar-halo": renderPresetLunarHalo(ctx, audio, th, W, H, t); break;
      case "bars": renderPresetBars(ctx, audio, th, W, H); break;
      case "waves": renderPresetWaves(ctx, audio, th, W, H); break;
      case "cqt": renderPresetCqt(ctx, audio, th, W, H); break;
      case "radial": renderPresetRadial(ctx, audio, th, W, H); break;
      case "spectrogram": renderPresetSpectrogram(ctx, audio, th, W, H); break;
      case "3dscope": renderPreset3DScope(ctx, audio, th, W, H); break;
      case "histogram": renderPresetHistogram(ctx, audio, th, W, H); break;
      case "phase": renderPresetPhase(ctx, audio, th, W, H); break;
      case "vu": renderPresetVu(ctx, audio, th, W, H); break;
      default: renderPresetBars(ctx, audio, th, W, H); break;
    }
    ctx.restore();

    const fadePill = $("stage-fade-pill");
    if (state.fadePreviewState === "fading" && state.fadePreviewStartMs !== null) {
      const elapsed = (nowMs - state.fadePreviewStartMs) / 3000;
      if (elapsed >= 1) {
        state.fadePreviewFactor = 0;
        state.fadePreviewState = "blackout";
        fadePill.hidden = false;
        fadePill.textContent = "Blackout active (0% light)";
        $("test-fade-btn").textContent = "Restore Preview";
      } else {
        state.fadePreviewFactor = 1 - elapsed;
        fadePill.hidden = false;
        fadePill.textContent = `Fading to black… ${Math.round(state.fadePreviewFactor * 100)}%`;
      }
    } else if (state.fadePreviewState === "blackout") {
      fadePill.hidden = false;
      fadePill.textContent = "Blackout active (0% light)";
    } else {
      fadePill.hidden = true;
    }

    const effectiveBrightness = (effViz.brightness / 100) * state.fadePreviewFactor;
    if (effectiveBrightness < 0.999) {
      ctx.fillStyle = `rgba(0, 0, 0, ${(1 - effectiveBrightness).toFixed(3)})`;
      ctx.fillRect(0, 0, W, H);
    }
    $("stage-overlay").style.opacity = state.fadePreviewState === "idle" ? "" : state.fadePreviewFactor.toFixed(3);
  }

  stageAnimId = requestAnimationFrame(stageFrameLoop);
}

export function startStageLoop() {
  if (!stageAnimId) {
    stageAnimId = requestAnimationFrame(stageFrameLoop);
  }
}

export function stopStageLoop() {
  if (stageAnimId) {
    cancelAnimationFrame(stageAnimId);
    stageAnimId = 0;
  }
}
