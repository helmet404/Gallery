// Photo & video editor (crop, rotate, colour, filters, trim) + batch edit dialog.
import { get, post, previewUrl, originalUrl, webUrl, thumbUrl, filmstripUrl } from './api.js';
import { S, on, emit } from './state.js';
import { h, icon, ib, clear, clamp, dialog, confirmDlg, toast, toastError, debounce, fmtDur, plural } from './ui.js';
import { metadataDialog } from './actions.js';

const PRESETS = ['bw', 'noir', 'sepia', 'vivid', 'warm', 'cool', 'fade', 'vintage', 'dramatic', 'matte'];
const PRESET_NAMES = { bw: 'B&W', noir: 'Noir', sepia: 'Sepia', vivid: 'Vivid', warm: 'Warm', cool: 'Cool', fade: 'Fade', vintage: 'Vintage', dramatic: 'Dramatic', matte: 'Matte' };
const PRESET_CSS = { bw: 'grayscale(1)', noir: 'grayscale(1) contrast(1.4)', sepia: 'sepia(1)', vivid: 'saturate(1.45) contrast(1.1)', warm: 'sepia(.25) saturate(1.15) hue-rotate(-8deg)', cool: 'saturate(1.05) hue-rotate(12deg) brightness(1.02)',
  fade: 'contrast(.88) brightness(1.05) saturate(.75)', vintage: 'sepia(.4) contrast(.9) saturate(.8)', dramatic: 'contrast(1.35) saturate(.85)', matte: 'contrast(.92) saturate(.85) brightness(1.04)' };
const SLIDERS = [['brightness', 'Brightness', -100, 100, 1, 0], ['contrast', 'Contrast', -100, 100, 1, 0], ['saturation', 'Saturation', -100, 100, 1, 0], ['warmth', 'Warmth', -100, 100, 1, 0],
  ['hue', 'Hue', -180, 180, 1, 0], ['gamma', 'Gamma', 0.3, 3, 0.05, 1], ['sharpen', 'Sharpen', 0, 100, 1, 0], ['blur', 'Blur', 0, 100, 1, 0], ['vignette', 'Vignette', 0, 100, 1, 0]];
const ASPECTS = [['Free', 0], ['Original', -1], ['1:1', 1], ['4:3', 4 / 3], ['3:2', 3 / 2], ['16:9', 16 / 9], ['3:4', 3 / 4], ['2:3', 2 / 3], ['9:16', 9 / 16]];

export const newOps = () => ({ rotate: 0, flip_h: false, flip_v: false, brightness: 0, contrast: 0, saturation: 0, hue: 0, warmth: 0, gamma: 0, sharpen: 0, blur: 0, vignette: 0, filter: '', max_dim: 0, mute: false, fast_trim: false });
export function hasVisual(o) {
  return !!(o.rotate || o.flip_h || o.flip_v || o.crop || o.brightness || o.contrast || o.saturation || o.hue || o.warmth || (o.gamma && o.gamma !== 1) || o.sharpen || o.blur || o.vignette || o.filter || o.max_dim);
}
export function hasAny(o, video) { return hasVisual(o) || (video && (o.trim || o.mute)); }
// CSS approximation of the colour pipeline for instant feedback (the server render is the truth)
export function cssFilter(o) {
  const f = [];
  if (o.brightness) f.push(`brightness(${(1 + o.brightness / 100 * 0.6).toFixed(3)})`);
  if (o.contrast) f.push(`contrast(${(1 + o.contrast / 100).toFixed(3)})`);
  if (o.saturation) f.push(`saturate(${Math.max(0, 1 + o.saturation / 100).toFixed(3)})`);
  if (o.hue) f.push(`hue-rotate(${o.hue}deg)`);
  if (o.gamma && o.gamma !== 1) f.push(`brightness(${Math.pow(1 / o.gamma, 0.45).toFixed(3)})`);
  if (o.blur) f.push(`blur(${(o.blur / 100 * 5).toFixed(1)}px)`);
  if (o.filter && PRESET_CSS[o.filter]) f.push(PRESET_CSS[o.filter]);
  return f.join(' ') || 'none';
}

// sliders for colour/effects; onChange() after each input
export function adjustControls(ops, onChange) {
  const root = h('div.col', { style: { gap: '12px' } }); const rows = [];
  for (const [key, label, min, max, step, def] of SLIDERS) {
    const val = h('b'); const inp = h('input', { type: 'range', min, max, step, value: def });
    const read = () => (key === 'gamma' ? ops.gamma || 1 : ops[key] || 0);
    const draw = () => { inp.value = read(); val.textContent = key === 'gamma' ? Number(read()).toFixed(2) : Math.round(read()); };
    inp.addEventListener('input', () => { const v = Number(inp.value); ops[key] = key === 'gamma' ? (Math.abs(v - 1) < 0.001 ? 0 : v) : v; draw(); onChange(); });
    inp.addEventListener('dblclick', () => { ops[key] = 0; draw(); onChange(); });
    draw(); rows.push(draw);
    root.append(h('div.sl', h('div.l', label, val), inp));
  }
  return { el: root, refresh: () => rows.forEach((f) => f()) };
}

// ---- job tracking (shared with batch edit) ----------------------------------------------
const tracked = new Map();
export function trackJob(id, label, onDone) {
  const t = toast(`${label}…`, { ms: 1e9 });
  tracked.set(id, { t, label, onDone });
}
on('job', (j) => {
  const k = tracked.get(j.id);
  if (!k) { if (j.type === 'edit' && j.status === 'failed') toast(`Edit failed: ${j.error || 'error'}`, { error: true }); else if (j.type === 'edit' && j.status === 'done') emit('changed'); return; }
  if (j.status === 'running') k.t.firstChild.textContent = `${k.label}… ${Math.round((j.progress || 0) * 100)}%`;
  else if (j.status === 'done') {
    tracked.delete(j.id); k.t.remove();
    toast(`${k.label}: done`, { action: j.result ? { label: 'Open', fn: () => k.onDone && k.onDone(j.result) } : null });
    emit('changed');
  } else if (j.status === 'failed') { tracked.delete(j.id); k.t.remove(); toast(`${k.label} failed: ${j.error || 'error'}`, { error: true }); }
});
export async function openResult(id) {
  try { const r = await get(`/api/items?ids=${id}`); if (r.items[0]) { const { openLightbox } = await import('./lightbox.js'); openLightbox({ list: () => r.items, local: r.items, index: 0 }); } } catch (e) { toastError(e); }
}

// ---- the editor -----------------------------------------------------------------------------
export async function openEditor(item) {
  if (item.status !== 'ready') return toast('Still processing…');
  const video = item.kind === 'video';
  const ops = newOps(); ops.trim = null; ops.crop = null;
  const st = { ops, tab: 'adjust', saveAs: 'copy', format: '', accTimer: 0, accTok: 0, aspect: 0, box: { x: 0, y: 0, w: 1, h: 1 }, cropOn: false };
  const nw = item.w || 1000, nh = item.h || 750;
  const dur = item.duration || 0; let trim = { start: 0, end: dur };

  // canvas
  const cv = h('div.cv'), frame = h('div.frame'), rot = h('div'); rot.style.cssText = 'position:absolute;transform-origin:50% 50%';
  let media;
  if (video) { media = h('video', { playsinline: true, preload: 'auto', poster: previewUrl(item), src: item.web ? webUrl(item) : originalUrl(item), loop: false }); }
  else media = h('img', { src: previewUrl(item), alt: '', draggable: 'false' });
  media.style.cssText = 'width:100%;height:100%;display:block;object-fit:fill';
  const acc = h('img.acc.hidden', { alt: '' }); acc.style.cssText = 'position:absolute;inset:0;width:100%;height:100%;object-fit:fill;pointer-events:none';
  rot.append(media, acc);
  const ovl = h('div.ovl'), vig = h('div.vig');
  const cropLayer = h('div.crop.hidden');
  frame.append(rot, ovl, vig, cropLayer); cv.append(frame);

  const rdims = () => (ops.rotate % 180 ? [nh, nw] : [nw, nh]);
  function layout() {
    const [rw, rh] = rdims();
    const aw = Math.max(100, cv.clientWidth - 32), ah = Math.max(100, cv.clientHeight - 32);
    const k = Math.min(aw / rw, ah / rh, 4);
    const FW = Math.round(rw * k), FH = Math.round(rh * k);
    frame.style.width = FW + 'px'; frame.style.height = FH + 'px';
    const IW = ops.rotate % 180 ? FH : FW, IH = ops.rotate % 180 ? FW : FH;
    Object.assign(rot.style, { width: IW + 'px', height: IH + 'px', left: (FW - IW) / 2 + 'px', top: (FH - IH) / 2 + 'px',
      transform: `scale(${ops.flip_h ? -1 : 1},${ops.flip_v ? -1 : 1}) rotate(${ops.rotate}deg)` });
    st.FW = FW; st.FH = FH; drawCrop();
  }
  const ro = new ResizeObserver(() => layout()); ro.observe(cv);

  // live (CSS) preview + debounced exact preview from the server
  function applyLive() {
    media.style.filter = cssFilter(ops); acc.style.filter = 'none';
    const w = ops.warmth || 0; ovl.style.background = w ? (w > 0 ? `rgba(255,150,40,${Math.abs(w) / 100 * 0.35})` : `rgba(40,130,255,${Math.abs(w) / 100 * 0.35})`) : 'transparent';
    vig.style.background = ops.vignette ? `radial-gradient(ellipse at center, transparent ${60 - ops.vignette * 0.25}%, rgba(0,0,0,${ops.vignette / 100 * 0.85}) 100%)` : 'transparent';
    acc.classList.add('hidden'); media.style.visibility = '';
    clearTimeout(st.accTimer);
    if (st.exact.checked && hasColour()) st.accTimer = setTimeout(exactPreview, 500);
    updateSave();
  }
  const hasColour = () => !!(ops.brightness || ops.contrast || ops.saturation || ops.hue || ops.warmth || (ops.gamma && ops.gamma !== 1) || ops.sharpen || ops.blur || ops.vignette || ops.filter);
  async function exactPreview() {
    const tok = ++st.accTok;
    const o = { ...ops, rotate: 0, flip_h: false, flip_v: false, crop: null, trim: null, max_dim: 0 };
    try {
      const blob = await post(`/api/media/${item.id}/edit/preview`, { ops: o, at: video ? media.currentTime || 0 : 0 }, { blob: true }).catch(() => null)
        || null;
      if (!blob) return;
      if (tok !== st.accTok) return;
      const url = URL.createObjectURL(blob); const old = acc.src; acc.onload = () => { if (tok !== st.accTok) return; acc.classList.remove('hidden'); media.style.filter = 'none'; ovl.style.background = 'transparent'; vig.style.background = 'transparent'; if (old && old.startsWith('blob:')) URL.revokeObjectURL(old); };
      acc.src = url;
    } catch { /* keep CSS preview */ }
  }

  // ---- crop overlay ----
  function drawCrop() {
    clear(cropLayer);
    cropLayer.classList.toggle('hidden', !st.cropOn);
    if (!st.cropOn) return;
    const b = st.box;
    const box = h('div.box', { style: { left: b.x * 100 + '%', top: b.y * 100 + '%', width: b.w * 100 + '%', height: b.h * 100 + '%' } });
    cropLayer.append(box);
    const corners = [['nw', 0, 0], ['ne', 1, 0], ['sw', 0, 1], ['se', 1, 1]], edges = [['n', .5, 0], ['s', .5, 1], ['w', 0, .5], ['e', 1, .5]];
    for (const [id, fx, fy] of corners.concat(st.aspect ? [] : edges)) {
      const hd = h('div.h', { style: { left: (b.x + b.w * fx) * 100 + '%', top: (b.y + b.h * fy) * 100 + '%', cursor: id.length === 2 ? (id === 'nw' || id === 'se' ? 'nwse-resize' : 'nesw-resize') : (id === 'n' || id === 's' ? 'ns-resize' : 'ew-resize') } });
      dragHandle(hd, id); cropLayer.append(hd);
    }
    dragMove(box);
  }
  const frameRatio = () => { const [rw, rh] = rdims(); return rw / rh; }; // pixel w/h of the full rotated frame
  const norm = (e) => { const r = frame.getBoundingClientRect(); return [clamp((e.clientX - r.left) / r.width, 0, 1), clamp((e.clientY - r.top) / r.height, 0, 1)]; };
  function dragMove(box) {
    box.addEventListener('pointerdown', (e) => {
      e.preventDefault(); box.setPointerCapture(e.pointerId);
      const [sx, sy] = norm(e); const b0 = { ...st.box };
      const mv = (ev) => { const [px, py] = norm(ev); st.box.x = clamp(b0.x + px - sx, 0, 1 - b0.w); st.box.y = clamp(b0.y + py - sy, 0, 1 - b0.h); drawCrop(); };
      const up = () => { box.removeEventListener('pointermove', mv); box.removeEventListener('pointerup', up); commitCrop(); };
      box.addEventListener('pointermove', mv); box.addEventListener('pointerup', up);
    });
  }
  function dragHandle(hd, id) {
    hd.addEventListener('pointerdown', (e) => {
      e.preventDefault(); e.stopPropagation(); hd.setPointerCapture(e.pointerId);
      const b0 = { ...st.box };
      const mv = (ev) => {
        const [px, py] = norm(ev); const MIN = 0.04;
        let l = b0.x, r = b0.x + b0.w, t = b0.y, bt = b0.y + b0.h;
        if (st.aspect && id.length === 2) {
          const rho = st.aspect === -1 ? frameRatio() : st.aspect; // desired pixel ratio w/h
          const k = rho / frameRatio();                            // ratio in normalised units: w/h = k
          const ax = id.includes('w') ? r : l, ay = id.includes('n') ? bt : t;
          const sx = id.includes('w') ? -1 : 1, sy = id.includes('n') ? -1 : 1;
          let w = Math.max(Math.abs(px - ax), Math.abs(py - ay) * k);
          const maxW = Math.min(sx > 0 ? 1 - ax : ax, (sy > 0 ? 1 - ay : ay) * k);
          w = clamp(w, MIN, Math.max(MIN, maxW)); const hh = w / k;
          const x2 = ax + sx * w, y2 = ay + sy * hh;
          l = Math.min(ax, x2); r = Math.max(ax, x2); t = Math.min(ay, y2); bt = Math.max(ay, y2);
        } else {
          if (id.includes('w')) l = clamp(px, 0, r - MIN); if (id.includes('e')) r = clamp(px, l + MIN, 1);
          if (id.includes('n')) t = clamp(py, 0, bt - MIN); if (id.includes('s')) bt = clamp(py, t + MIN, 1);
        }
        st.box = { x: l, y: t, w: r - l, h: bt - t }; drawCrop();
      };
      const up = () => { hd.removeEventListener('pointermove', mv); hd.removeEventListener('pointerup', up); commitCrop(); };
      hd.addEventListener('pointermove', mv); hd.addEventListener('pointerup', up);
    });
  }
  function commitCrop() {
    const b = st.box; const full = b.x < 0.002 && b.y < 0.002 && b.w > 0.996 && b.h > 0.996;
    ops.crop = full ? null : { x: +b.x.toFixed(5), y: +b.y.toFixed(5), w: +b.w.toFixed(5), h: +b.h.toFixed(5) };
    updateSave(); if (aspSel) aspSel.refresh && aspSel.refresh();
  }
  function setAspect(a) {
    st.aspect = a;
    if (a) { // fit the largest centred box of that ratio inside the current box
      const rho = a === -1 ? frameRatio() : a; const k = rho / frameRatio();
      const b = st.box; const cx = b.x + b.w / 2, cy = b.y + b.h / 2;
      let w = b.w, hh = w / k; if (hh > b.h) { hh = b.h; w = hh * k; }
      st.box = { x: clamp(cx - w / 2, 0, 1 - w), y: clamp(cy - hh / 2, 0, 1 - hh), w, h: hh };
    }
    commitCrop(); drawCrop();
  }
  function resetGeometry() { ops.crop = null; st.box = { x: 0, y: 0, w: 1, h: 1 }; }
  let aspSel = null;

  // ---- panel tabs ----
  const panelBody = h('div.pbody');
  const tabs = h('div.tabs');
  const TABS = [['adjust', 'Adjust'], ['filters', 'Filters'], ['crop', 'Crop & rotate']].concat(video ? [['trim', 'Trim']] : []).concat([['output', 'Save']]);
  function setTab(t) {
    st.tab = t; st.cropOn = t === 'crop'; layout();
    for (const b of tabs.children) b.classList.toggle('on', b.dataset.t === t);
    clear(panelBody); BUILD[t]();
  }
  for (const [k, l] of TABS) tabs.append(h('button', { dataset: { t: k }, onclick: () => setTab(k) }, l));

  const adjust = adjustControls(ops, applyLive);
  const BUILD = {
    adjust: () => { adjust.refresh(); panelBody.append(adjust.el, h('p.small.muted', { style: { margin: 0 } }, 'Double-click a slider to reset it. A server-rendered preview replaces the quick preview a moment after you stop.')); },
    filters: () => {
      panelBody.append(h('div.presets', [['', 'None']].concat(PRESETS.map((p) => [p, PRESET_NAMES[p]])).map(([p, l]) => {
        const img = h('img', { src: thumbUrl(item), alt: '' }); img.style.filter = p ? PRESET_CSS[p] : 'none';
        return h('button' + (ops.filter === p ? '.on' : ''), { onclick: () => { ops.filter = p; applyLive(); clear(panelBody); BUILD.filters(); } }, img, l);
      })));
    },
    crop: () => {
      const rb = (ic, t, f) => h('button.btn', { title: t, onclick: () => { f(); resetGeometry(); layout(); applyLive(); drawCrop(); } }, icon(ic), t);
      aspSel = { refresh: () => {} };
      panelBody.append(
        h('div.row', { style: { flexWrap: 'wrap' } },
          rb('rotate', 'Left', () => { ops.rotate = (ops.rotate + 270) % 360; }),
          rb('rotate', 'Right', () => { ops.rotate = (ops.rotate + 90) % 360; }),
          rb('flip', 'Flip ↔', () => { ops.flip_h = !ops.flip_h; }), rb('flip', 'Flip ↕', () => { ops.flip_v = !ops.flip_v; })),
        h('div', h('div.small.muted', { style: { marginBottom: '6px' } }, 'Crop shape'),
          h('div.row', { style: { flexWrap: 'wrap', gap: '6px' } }, ASPECTS.map(([l, v]) => h('button.chip' + (st.aspect === v ? '.on' : ''), { style: st.aspect === v ? { borderColor: 'var(--acc)', color: 'var(--acc)' } : {}, onclick: () => { setAspect(v); clear(panelBody); BUILD.crop(); } }, l)))),
        h('p.small.muted', { style: { margin: 0 } }, 'Drag the box or its handles on the picture. Rotation and flips are applied before the crop.'),
        h('button.btn.sm', { onclick: () => { resetGeometry(); st.aspect = 0; drawCrop(); updateSave(); clear(panelBody); BUILD.crop(); } }, 'Reset crop'));
    },
    trim: () => {
      const bar = h('div.trim'); bar.style.backgroundImage = `url(${filmstripUrl(item)})`;
      const sel = h('div.sel'), hl = h('div.hd', { style: { left: 0 } }, icon('chevr')), hr = h('div.hd', icon('chevl')), ph = h('div.ph');
      bar.append(sel, hl, hr, ph);
      const ti = (k) => h('input', { type: 'number', min: 0, max: dur, step: 0.1, onchange: (e) => { setT(k, Number(e.target.value)); } });
      const si = ti('start'), ei = ti('end'); const lenEl = h('b');
      const fastCb = h('input', { type: 'checkbox', checked: ops.fast_trim, onchange: () => { ops.fast_trim = fastCb.checked; updateSave(); } });
      const muteCb = h('input', { type: 'checkbox', checked: ops.mute, onchange: () => { ops.mute = muteCb.checked; updateSave(); } });
      function geom() {
        const W = bar.clientWidth || 300; const a = trim.start / dur, b = trim.end / dur;
        hl.style.left = Math.max(0, a * W - 0) + 'px'; hr.style.left = Math.min(W - 18, b * W - 18) + 'px';
        sel.style.left = a * W + 'px'; sel.style.width = Math.max(4, (b - a) * W) + 'px';
      }
      function draw() {
        geom();
        si.value = trim.start.toFixed(1); ei.value = trim.end.toFixed(1); lenEl.textContent = fmtDur(trim.end - trim.start) + ` (${(trim.end - trim.start).toFixed(1)}s)`;
        ops.trim = trim.start < 0.05 && trim.end > dur - 0.05 ? null : { start: +trim.start.toFixed(2), end: +trim.end.toFixed(2) };
        fastCb.disabled = hasVisual(ops); if (fastCb.disabled) { ops.fast_trim = false; fastCb.checked = false; }
        updateSave();
      }
      function setT(k, v) { v = clamp(v, 0, dur); if (k === 'start') trim.start = Math.min(v, trim.end - 0.2); else trim.end = Math.max(v, trim.start + 0.2); media.currentTime = k === 'start' ? trim.start : Math.max(0, trim.end - 0.05); draw(); }
      const drag = (hd, k) => hd.addEventListener('pointerdown', (e) => {
        e.preventDefault(); e.stopPropagation(); hd.setPointerCapture(e.pointerId);
        const mv = (ev) => { const r = bar.getBoundingClientRect(); setT(k, (clamp((ev.clientX - r.left) / r.width, 0, 1)) * dur); };
        const up = () => { hd.removeEventListener('pointermove', mv); hd.removeEventListener('pointerup', up); };
        hd.addEventListener('pointermove', mv); hd.addEventListener('pointerup', up);
      });
      drag(hl, 'start'); drag(hr, 'end');
      bar.addEventListener('pointerdown', (e) => { if (e.target !== bar && e.target !== sel) return; const r = bar.getBoundingClientRect(); media.currentTime = clamp((e.clientX - r.left) / r.width, 0, 1) * dur; });
      st.trimDraw = draw; st.playhead = ph; st.trimBar = bar;
      const play = h('button.btn', { onclick: () => { if (media.paused) { if (media.currentTime < trim.start || media.currentTime >= trim.end - 0.05) media.currentTime = trim.start; media.play(); play.lastChild.textContent = 'Pause'; } else { media.pause(); play.lastChild.textContent = 'Play selection'; } } }, icon('play'), h('span', 'Play selection'));
      st.playBtn = play;
      panelBody.append(bar, h('div.row', h('label.f.grow', 'Start (s)', si), h('label.f.grow', 'End (s)', ei)), h('div.row', 'Length: ', lenEl), play,
        h('label.chk', muteCb, 'Remove audio'), h('label.chk', fastCb, h('span', 'Fast cut — no re-encode (keyframe-accurate, only without other edits)')));
      // Fill the fields now; only the handle geometry waits for layout. (A deferred full draw() used to be able
      // to overwrite a value typed in the meantime.)
      draw(); setTimeout(geom, 0);
    },
    output: () => {
      const fmt = h('select', { onchange: () => { st.format = fmt.value; } }, [['', 'Same as original'], ['jpg', 'JPEG'], ['png', 'PNG'], ['webp', 'WebP']].map(([v, l]) => h('option', { value: v, selected: st.format === v }, l)));
      const mx = h('select', { onchange: () => { ops.max_dim = Number(mx.value); updateSave(); } }, [[0, 'Original size'], [3840, '3840 px (4K)'], [2560, '2560 px'], [1920, '1920 px (Full HD)'], [1280, '1280 px'], [800, '800 px']].map(([v, l]) => h('option', { value: v, selected: ops.max_dim === v }, l)));
      const seg = h('div.seg', [['copy', 'Save as copy'], ['replace', 'Replace original']].map(([v, l]) => h('button' + (st.saveAs === v ? '.on' : ''), { onclick: () => { st.saveAs = v; for (const b of seg.children) b.classList.toggle('on', b.textContent === l); note.textContent = v === 'copy' ? 'The original stays untouched; the edited version is added next to it.' : 'The edited version takes the original’s place. The original goes to the trash for 30 days.'; } }, l)));
      const note = h('p.small.muted', { style: { margin: 0 } }, st.saveAs === 'copy' ? 'The original stays untouched; the edited version is added next to it.' : '');
      panelBody.append(seg, note, video ? null : h('label.f', 'Format', fmt), h('label.f', 'Longest side', mx),
        h('button.btn', { onclick: async () => { try { const d = await get(`/api/media/${item.id}`); metadataDialog([item.id], d); } catch (e) { toastError(e); } } }, icon('edit'), 'Edit title, date, location…'));
    },
  };

  // ---- footer / save ----
  const saveBtn = h('button.btn.pri', { onclick: save }, icon('check'), 'Save');
  const exact = h('input', { type: 'checkbox', checked: true, onchange: applyLive }); st.exact = exact;
  function updateSave() { saveBtn.disabled = !hasAny(ops, video); }
  async function save() {
    saveBtn.disabled = true;
    try {
      const body = { ops: { ...ops, crop: ops.crop || undefined, trim: ops.trim || undefined }, save_as: st.saveAs, format: st.format };
      const r = await post(`/api/media/${item.id}/edit`, body);
      trackJob(r.job_id, video ? 'Rendering video' : 'Saving edit', openResult);
      close(true);
    } catch (e) { toastError(e); updateSave(); }
  }
  const compare = h('button.btn', { title: 'Hold to see the original' }, icon('eye'), 'Compare');
  const cmpOn = () => { media.style.filter = 'none'; ovl.style.opacity = vig.style.opacity = 0; acc.classList.add('hidden'); };
  const cmpOff = () => { ovl.style.opacity = vig.style.opacity = ''; applyLive(); };
  compare.addEventListener('pointerdown', cmpOn); compare.addEventListener('pointerup', cmpOff); compare.addEventListener('pointerleave', () => { if (ovl.style.opacity === '0') cmpOff(); });
  const reset = h('button.btn', { onclick: () => { Object.assign(ops, newOps(), { trim: null, crop: null }); trim = { start: 0, end: dur }; st.aspect = 0; st.box = { x: 0, y: 0, w: 1, h: 1 }; layout(); applyLive(); setTab(st.tab); } }, icon('restore'), 'Reset');
  const footer = h('footer', reset, compare, h('label.chk', exact, 'Exact preview'), h('span.grow'), h('button.btn', { onclick: () => close() }, 'Cancel'), saveBtn);
  const header = h('header', ib('back', 'Close', () => close()), h('b.grow.ellipsis', item.title || item.name), h('span.muted.small', video ? 'Video editor' : 'Photo editor'));
  const panel = h('div.panel', tabs, panelBody);
  const root = h('div.ed', header, cv, panel, footer);
  document.body.append(root);

  // video: playhead + stop at end of the trim range
  if (video) {
    media.addEventListener('timeupdate', () => {
      if (st.playhead && st.trimBar) { const W = st.trimBar.clientWidth; st.playhead.style.left = (media.currentTime / dur) * W + 'px'; }
      if (trim.end < dur && media.currentTime >= trim.end) { media.pause(); if (st.playBtn) st.playBtn.lastChild.textContent = 'Play selection'; }
    });
    media.addEventListener('ended', () => { if (st.playBtn) st.playBtn.lastChild.textContent = 'Play selection'; });
    media.addEventListener('seeked', () => { if (st.exact.checked && hasColour()) { clearTimeout(st.accTimer); st.accTimer = setTimeout(exactPreview, 250); } });
  }

  async function close(saved) {
    if (!saved && hasAny(ops, video) && !(await confirmDlg('Discard changes?', 'Your edits have not been saved.', 'Discard', true))) return;
    ro.disconnect(); document.removeEventListener('keydown', onKey, true); clearTimeout(st.accTimer);
    if (acc.src && acc.src.startsWith('blob:')) URL.revokeObjectURL(acc.src);
    if (video) media.pause();
    root.remove();
  }
  function onKey(e) { if (e.key === 'Escape' && !document.querySelector('.scrim')) { e.stopPropagation(); e.preventDefault(); close(); } }
  document.addEventListener('keydown', onKey, true);
  setTab('adjust'); layout(); applyLive(); updateSave();
}

// ---- batch edit dialog -------------------------------------------------------------------------
export function batchEditDialog(ids, items) {
  const ops = newOps(); let saveAs = 'copy', format = '';
  const anyVideo = (items || []).some((i) => i.kind === 'video');
  const adj = adjustControls(ops, () => {});
  const presets = h('select', [['', 'No filter']].concat(PRESETS.map((p) => [p, PRESET_NAMES[p]])).map(([v, l]) => h('option', { value: v }, l)));
  presets.onchange = () => { ops.filter = presets.value; };
  const rotSel = h('select', [[0, 'No rotation'], [90, 'Rotate 90° right'], [180, 'Rotate 180°'], [270, 'Rotate 90° left']].map(([v, l]) => h('option', { value: v }, l)));
  rotSel.onchange = () => { ops.rotate = Number(rotSel.value); };
  const fh = h('input', { type: 'checkbox', onchange: () => { ops.flip_h = fh.checked; } }), fv = h('input', { type: 'checkbox', onchange: () => { ops.flip_v = fv.checked; } });
  const mx = h('select', [[0, 'Original size'], [3840, '3840 px'], [2560, '2560 px'], [1920, '1920 px'], [1280, '1280 px'], [800, '800 px']].map(([v, l]) => h('option', { value: v }, l)));
  mx.onchange = () => { ops.max_dim = Number(mx.value); };
  const fmt = h('select', [['', 'Same as original'], ['jpg', 'JPEG'], ['png', 'PNG'], ['webp', 'WebP']].map(([v, l]) => h('option', { value: v }, l))); fmt.onchange = () => { format = fmt.value; };
  const mute = h('input', { type: 'checkbox', onchange: () => { ops.mute = mute.checked; } });
  const sa = h('select', h('option', { value: 'copy' }, 'Save as new copies (originals untouched)'), h('option', { value: 'replace' }, 'Replace originals (originals go to trash)')); sa.onchange = () => { saveAs = sa.value; };
  dialog({ title: `Batch edit ${plural(ids.length, 'item')}`, wide: true,
    body: [h('p.small.muted', { style: { margin: 0 } }, 'The same adjustments are applied to every selected item. Videos are re-encoded in the background; animated images are skipped.'),
      h('label.f', 'Filter', presets), adj.el, h('label.f', 'Rotation', rotSel), h('div.row', h('label.chk', fh, 'Flip horizontally'), h('label.chk', fv, 'Flip vertically')),
      h('div.row', h('label.f.grow', 'Longest side', mx), h('label.f.grow', 'Photo format', fmt)),
      anyVideo ? h('label.chk', mute, 'Remove audio from videos') : null, h('label.f', 'Result', sa)],
    actions: [{ label: 'Cancel' }, { label: 'Apply', primary: true, onClick: async () => {
      if (!hasAny(ops, anyVideo)) { toast('Choose at least one adjustment'); return false; }
      const r = await post('/api/batch', { ids, action: 'edit', edit: { ops, save_as: saveAs, format } });
      emit('changed');
      toast(`Queued ${plural(r.affected || 0, 'edit')}${(r.skipped || []).length ? `, ${r.skipped.length} skipped` : ''}`, { error: !(r.affected > 0) });
      if ((r.skipped || []).length) console.warn('skipped:', r.skipped);
    } }] });
}
