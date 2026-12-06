// Slideshow: shuffle, repeat, per-photo duration, video handling, transitions, per-item overrides.
import { S, prefs, setPrefs } from './state.js';
import { previewUrl, originalUrl, webUrl } from './api.js';
import { h, icon, ib, dialog, toast, clamp, fmtDate, fmtDur, clear, plural } from './ui.js';
import { thumbUrl } from './api.js';

const DEFAULTS = { photoSecs: 5, videoMode: 'full', videoCap: 30, shuffle: false, repeat: true, transition: 'fade', captions: true, includeVideos: true, mute: false, fill: false };
let ss = null;
export const slideshowOpen = () => !!ss;

function loadSettings() { return { ...DEFAULTS, ...(prefs().ss || {}) }; }

// Opens the settings dialog first (unless opts.now) and then plays.
export function startSlideshow(items, opts = {}) {
  items = (items || []).filter((i) => i.status === 'ready' && !i.trashed);
  if (!items.length) return toast('Nothing to show');
  if (opts.now) return play(items, loadSettings(), opts.start || 0, opts.overrides || {});
  settingsDialog(items, opts);
}

function settingsDialog(items, opts) {
  const s = loadSettings();
  const overrides = {};
  const photos = h('input', { type: 'number', min: 1, max: 120, step: 0.5, value: s.photoSecs });
  const photosR = h('input', { type: 'range', min: 1, max: 30, step: 0.5, value: Math.min(30, s.photoSecs) });
  photosR.oninput = () => { photos.value = photosR.value; }; photos.oninput = () => { photosR.value = clamp(Number(photos.value) || 5, 1, 30); };
  const vmode = h('select', h('option', { value: 'full', selected: s.videoMode === 'full' }, 'Play the whole video'), h('option', { value: 'cap', selected: s.videoMode === 'cap' }, 'Play up to a time limit'));
  const vcap = h('input', { type: 'number', min: 2, max: 3600, value: s.videoCap, style: { width: '90px' } });
  const sel = (k, opts2, v) => h('select', opts2.map(([val, l]) => h('option', { value: val, selected: v === val }, l)));
  const trans = sel('t', [['fade', 'Fade'], ['slide', 'Slide'], ['zoom', 'Slow zoom (Ken Burns)'], ['none', 'None']], s.transition);
  const cb = (label, v) => { const i = h('input', { type: 'checkbox', checked: v }); return [h('label.chk', i, label), i]; };
  const [shL, shuffle] = cb('Shuffle', s.shuffle), [rpL, repeat] = cb('Repeat all', s.repeat), [capL, caps] = cb('Show titles / dates', s.captions);
  const [vidL, vids] = cb('Include videos', s.includeVideos), [muL, mute] = cb('Mute videos', s.mute), [fiL, fill] = cb('Fill the screen (crop to fit)', s.fill);
  const nVid = items.filter((i) => i.kind === 'video').length;
  const per = h('details', h('summary.muted', { style: { cursor: 'pointer' } }, 'Duration per item (optional)'),
    h('div.ssset', { style: { maxHeight: '240px', overflow: 'auto', marginTop: '8px' } }, items.slice(0, 300).map((it) => h('div.pi', h('img', { src: thumbUrl(it), alt: '', loading: 'lazy' }),
      h('span.grow.ellipsis', it.title || it.name), h('input', { type: 'number', min: 1, step: 0.5, placeholder: it.kind === 'video' ? 'cap s' : 'auto', oninput: (e) => { const v = Number(e.target.value); if (v > 0) overrides[it.id] = v; else delete overrides[it.id]; } })))),
    items.length > 300 ? h('p.small.muted', 'Showing the first 300 items; the rest use the defaults.') : null);
  dialog({ title: `Slideshow · ${plural(items.length, 'item')}`, wide: false,
    body: [
      h('div.col', h('label.f', 'Seconds per photo', h('div.row', photosR, photos))),
      nVid ? h('div.col', h('label.f', `Videos (${nVid})`, vmode), h('label.f', 'Time limit per video (seconds)', vcap)) : null,
      h('label.f', 'Transition', trans),
      h('div.col', shL, rpL, nVid ? vidL : null, nVid ? muL : null, capL, fiL),
      items.length > 1 ? per : null,
    ],
    actions: [{ label: 'Cancel' }, { label: 'Start', primary: true, onClick: () => {
      const ns = { photoSecs: clamp(Number(photos.value) || 5, 0.5, 600), videoMode: vmode.value, videoCap: clamp(Number(vcap.value) || 30, 1, 7200), shuffle: shuffle.checked, repeat: repeat.checked,
        transition: trans.value, captions: caps.checked, includeVideos: vids.checked, mute: mute.checked, fill: fill.checked };
      setPrefs({ ss: ns });
      let list = ns.includeVideos ? items : items.filter((i) => i.kind !== 'video');
      if (!list.length) { toast('No photos to show'); return false; }
      let start = opts.start || 0; const startItem = items[start];
      if (startItem) start = Math.max(0, list.findIndex((i) => i.id === startItem.id));
      play(list, ns, start, overrides);
    } }] });
}

function shuffled(n, first) {
  const a = Array.from({ length: n }, (_, i) => i);
  for (let i = n - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [a[i], a[j]] = [a[j], a[i]]; }
  if (first != null && n > 1 && a[0] === first) { const k = 1 + Math.floor(Math.random() * (n - 1)); [a[0], a[k]] = [a[k], a[0]]; }
  return a;
}

function play(items, cfg, start, overrides) {
  if (ss) stop();
  const st = ss = { items, cfg: { ...cfg }, ov: { ...overrides }, order: [], pos: 0, paused: false, timer: null, raf: null, layer: 0, uiT: null, started: 0, dur: 0 };
  const lA = h('div.ly'), lB = h('div.ly');
  const cap = h('div.cap'), pb = h('div.pb'), cnt = h('span.cnt');
  const pp = ib('pause', 'Pause (Space)', () => toggle());
  const ctl = h('div.ctl', ib('x', 'Exit (Esc)', () => stop()), cnt, h('span.grow'),
    ib('shuffle', 'Shuffle (S)', () => { st.cfg.shuffle = !st.cfg.shuffle; reorder(); sync(); }, 'shb'),
    ib('repeat', 'Repeat all (R)', () => { st.cfg.repeat = !st.cfg.repeat; sync(); }, 'rpb'),
    ib('chevd', 'Shorter (-)', () => adjust(-1), 'rot-l'), h('span.small', { 'data-role': 'dur', style: { minWidth: '44px', textAlign: 'center' } }), ib('chevd', 'Longer (+)', () => adjust(1), 'rot-r'),
    ib('chevl', 'Previous (←)', () => step(-1)), pp, ib('chevr', 'Next (→)', () => step(1)),
    ib('vol', 'Mute (M)', () => { st.cfg.mute = !st.cfg.mute; const v = st.el.querySelector('video'); if (v) v.muted = st.cfg.mute; sync(); }, 'mub'),
    ib('expand', 'Fullscreen (F)', () => fs()));
  const el = h('div.ss.t-' + st.cfg.transition + (st.cfg.fill ? '.fill' : ''), lA, lB, cap, ctl, pb);
  Object.assign(st, { el, layers: [lA, lB], cap, pb, cnt, pp, ctl });
  st.el.style.setProperty('--tr', st.cfg.transition === 'none' ? '0s' : st.cfg.transition === 'slide' ? '.6s' : '.9s');
  document.body.append(el);
  document.addEventListener('keydown', onKey, true);
  el.addEventListener('mousemove', ui); el.addEventListener('click', (e) => { if (!e.target.closest('.ctl')) { ui(); toggle(); } });
  el.addEventListener('touchstart', ui, { passive: true });
  document.addEventListener('fullscreenchange', onFs);
  // try fullscreen (needs the click that started us)
  if (document.documentElement.requestFullscreen && !document.fullscreenElement) document.documentElement.requestFullscreen().catch(() => {});
  reorder(start);
  sync(); ui(); showCurrent();
}
function reorder(startIdx) {
  const st = ss; const n = st.items.length;
  const curIdx = st.order.length ? st.order[st.pos] : startIdx;
  if (st.cfg.shuffle) { st.order = shuffled(n); if (curIdx != null) { const k = st.order.indexOf(curIdx); [st.order[0], st.order[k]] = [st.order[k], st.order[0]]; } st.pos = 0; }
  else { st.order = Array.from({ length: n }, (_, i) => i); st.pos = curIdx != null ? curIdx : 0; }
}
function sync() {
  const st = ss; if (!st) return;
  st.el.querySelector('.shb').classList.toggle('on', st.cfg.shuffle);
  st.el.querySelector('.rpb').classList.toggle('on', st.cfg.repeat);
  st.el.querySelector('.mub').classList.toggle('on', !st.cfg.mute);
  st.el.querySelectorAll('.rot-l svg,.rot-r svg').forEach((s, i) => { s.style.transform = i === 0 ? 'rotate(90deg)' : 'rotate(-90deg)'; });
  const it = st.items[st.order[st.pos]];
  st.cnt.textContent = `${st.pos + 1} / ${st.items.length}`;
  const d = st.el.querySelector('[data-role=dur]'); if (it) d.textContent = (it.kind === 'video' && st.cfg.videoMode === 'full' && !st.ov[it.id]) ? 'full' : durFor(it).toFixed(1).replace(/\.0$/, '') + 's';
  st.pp.replaceChildren(icon(st.paused ? 'play' : 'pause'));
}
function durFor(it) {
  const st = ss;
  if (st.ov[it.id]) return st.ov[it.id];
  if (it.kind === 'video') return st.cfg.videoMode === 'cap' ? Math.min(st.cfg.videoCap, it.duration || st.cfg.videoCap) : (it.duration || st.cfg.videoCap);
  return st.cfg.photoSecs;
}
function adjust(dir) {
  const st = ss; const it = st.items[st.order[st.pos]]; if (!it) return;
  const cur = durFor(it); const next = clamp(Math.round((cur + dir * (cur < 10 ? 1 : 5)) * 2) / 2, 1, 600);
  st.ov[it.id] = next; sync(); schedule(true);
  toast(`This ${it.kind}: ${next}s`, { ms: 1200 });
}

function showCurrent() {
  const st = ss; if (!st) return;
  clearTimeout(st.timer); cancelAnimationFrame(st.raf);
  const it = st.items[st.order[st.pos]];
  const from = st.layers[st.layer], to = st.layers[1 - st.layer];
  st.layer = 1 - st.layer;
  const prevV = from.querySelector('video'); if (prevV) setTimeout(() => prevV.pause(), 900);
  clear(to);
  let node;
  if (it.kind === 'video') {
    node = h('video', { playsinline: true, muted: st.cfg.mute, poster: previewUrl(it), preload: 'auto', src: it.web ? webUrl(it) : originalUrl(it) });
    node.muted = st.cfg.mute;
    node.addEventListener('ended', () => { if (!st.paused && !st.ov[it.id] && st.cfg.videoMode === 'full') advance(); });
    node.addEventListener('error', () => { if (!node.dataset.fb) { node.dataset.fb = 1; node.src = originalUrl(it); } else { toast('Skipping a video that cannot be played', { error: true }); advance(); } });
    node.addEventListener('canplay', () => { if (!st.paused) node.play().catch(() => { node.muted = true; node.play().catch(() => {}); }); }, { once: true });
  } else {
    node = h('img', { src: previewUrl(it), alt: '' });
    if (it.animated) node.src = originalUrl(it);
    node.style.setProperty('--dur', durFor(it) + 's');
    node.addEventListener('error', () => { if (!node.dataset.fb) { node.dataset.fb = 1; node.src = originalUrl(it); } else advance(); });
  }
  to.append(node);
  st.cap.style.opacity = st.cfg.captions ? 1 : 0;
  st.cap.replaceChildren(h('div', it.title || it.name), h('div.small', { style: { opacity: .8 } }, fmtDate(it.taken)));
  const reveal = () => { if (ss !== st) return; to.classList.add('on'); from.classList.remove('on'); schedule(); };
  if (node.tagName === 'IMG') { if (node.complete && node.naturalWidth) reveal(); else { node.addEventListener('load', reveal, { once: true }); setTimeout(reveal, 4000); } }
  else { let done = false; const go2 = () => { if (!done) { done = true; reveal(); } }; node.addEventListener('loadeddata', go2, { once: true }); setTimeout(go2, 2500); }
  // preload next photo
  const nx = peekNext(); if (nx && nx.kind === 'image') { const i = new Image(); i.src = previewUrl(nx); }
  sync();
}
function peekNext() { const st = ss; const p = st.pos + 1; if (p < st.order.length) return st.items[st.order[p]]; return st.cfg.repeat ? st.items[st.order[0]] : null; }

// (re)start the countdown for the current item
function schedule(restart) {
  const st = ss; if (!st) return;
  clearTimeout(st.timer); cancelAnimationFrame(st.raf);
  const it = st.items[st.order[st.pos]];
  const fullVideo = it.kind === 'video' && st.cfg.videoMode === 'full' && !st.ov[it.id];
  const secs = durFor(it);
  const v = st.layers[st.layer].querySelector('video');
  if (st.paused) return;
  if (it.kind === 'video' && v) { v.muted = st.cfg.mute; v.play().catch(() => {}); }
  const t0 = performance.now();
  let lastT = -1, lastAt = t0;   // watchdog: a full-length video that stops making progress must not freeze the show
  const tick = () => {
    if (ss !== st) return;
    if (fullVideo && v) {
      if (v.currentTime !== lastT) { lastT = v.currentTime; lastAt = performance.now(); }
      else if (v.ended || performance.now() - lastAt > 8000) return advance();
    }
    let frac;
    if (fullVideo && v && v.duration) frac = v.currentTime / v.duration; else frac = (performance.now() - t0) / (secs * 1000);
    st.pb.style.width = Math.min(100, frac * 100) + '%';
    if (!fullVideo && frac >= 1) return advance();
    st.raf = requestAnimationFrame(tick);
  };
  st.raf = requestAnimationFrame(tick);
}
function advance() { step(1, true); }
function step(d, auto) {
  const st = ss; if (!st) return;
  let p = st.pos + d;
  if (p >= st.order.length) {
    if (!st.cfg.repeat) { if (auto) { return stop(); } p = st.order.length - 1; }
    else { if (st.cfg.shuffle) { const last = st.order[st.order.length - 1]; st.order = shuffled(st.items.length, last); } p = 0; }
  }
  if (p < 0) { p = st.cfg.repeat ? st.order.length - 1 : 0; }
  st.pos = p; showCurrent();
}
function toggle() {
  const st = ss; if (!st) return;
  st.paused = !st.paused;
  const v = st.el.querySelector('.ly.on video');
  if (st.paused) { clearTimeout(st.timer); cancelAnimationFrame(st.raf); if (v) v.pause(); } else schedule(true);
  sync();
}
function ui() { const st = ss; if (!st) return; st.el.classList.add('ui'); clearTimeout(st.uiT); st.uiT = setTimeout(() => ss && ss.el.classList.remove('ui'), 2800); }
function fs() { if (document.fullscreenElement) document.exitFullscreen(); else document.documentElement.requestFullscreen && document.documentElement.requestFullscreen().catch(() => {}); }
function onFs() { /* leaving fullscreen with Esc exits the slideshow too (browser consumes Esc) */ if (ss && !document.fullscreenElement && ss.wasFs) stop(); if (ss && document.fullscreenElement) ss.wasFs = true; }
function onKey(e) {
  if (!ss) return;
  if (document.querySelector('.scrim')) return;
  const k = e.key;
  const map = { Escape: () => stop(), ' ': () => toggle(), ArrowRight: () => step(1), ArrowLeft: () => step(-1), s: () => { ss.cfg.shuffle = !ss.cfg.shuffle; reorder(); sync(); }, S: null,
    r: () => { ss.cfg.repeat = !ss.cfg.repeat; sync(); }, f: () => fs(), m: () => { ss.cfg.mute = !ss.cfg.mute; const v = ss.el.querySelector('video'); if (v) v.muted = ss.cfg.mute; sync(); },
    '+': () => adjust(1), '=': () => adjust(1), '-': () => adjust(-1), c: () => { ss.cfg.captions = !ss.cfg.captions; ss.cap.style.opacity = ss.cfg.captions ? 1 : 0; } };
  const f = map[k] || map[k.toLowerCase && k.toLowerCase()];
  if (f) { e.preventDefault(); e.stopPropagation(); f(); ui(); }
}
export function stop() {
  const st = ss; if (!st) return;
  clearTimeout(st.timer); cancelAnimationFrame(st.raf); clearTimeout(st.uiT);
  document.removeEventListener('keydown', onKey, true); document.removeEventListener('fullscreenchange', onFs);
  st.el.querySelectorAll('video').forEach((v) => v.pause());
  st.el.remove(); ss = null;
  if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
}
