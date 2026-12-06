// Full-screen viewer: images (zoom/pan/swipe), videos, Live Photos (hold to play), info panel.
import { get, post, previewUrl, originalUrl, webUrl, liveUrl, thumbUrl, faceUrl } from './api.js';
import { S, emit, on, albumById, hashFor, loadTags } from './state.js';
import { h, icon, ib, clear, clamp, menu, toast, toastError, fmtBytes, fmtDur, fmtDate, plural } from './ui.js';
import { trashItems, restoreItems, purgeItems, favoriteItems, duplicateItems, addToAlbumDialog, tagDialog, metadataDialog, downloadDialog, setAlbumCover, aiAnalyse, reprocess, removeFromAlbum } from './actions.js';
import { startSlideshow } from './slideshow.js';
import { openEditor } from './editor.js';

let lb = null;
export const lightboxOpen = () => !!lb;
const WEB_IMG = new Set(['jpg', 'jpeg', 'png', 'webp', 'gif', 'avif', 'bmp']);
const extOf = (n) => (n.split('.').pop() || '').toLowerCase();
const overlayAbove = () => !!document.querySelector('.ed,.ss,.scrim,.pop');

export function openLightbox(opts) {
  if (lb) teardown();
  const st = lb = { opts, idx: opts.index || 0, scale: 1, tx: 0, ty: 0, infoOpen: false, showFaces: false, tok: 0, detail: null, idle: null, disposers: [] };
  st.local = opts.local || null;
  const list = () => (st.local || opts.list());
  st.list = list;

  const stage = h('div.stage'), slide = h('div.slide');
  const title = h('div.ttl'), favBtn = ib('heart', 'Favorite (F)', () => toggleFav(), 'fav');
  const top = h('div.top',
    ib('back', 'Close (Esc)', () => close()), title,
    favBtn,
    ib('info', 'Info (I)', () => toggleInfo(), 'infoBtn'),
    ib('edit', 'Edit (E)', () => edit(), 'editBtn'),
    ib('slide', 'Slideshow from here', () => slideshowHere()),
    ib('download', 'Download', () => downloadDialog([cur().id])),
    ib('trash', 'Move to trash (Del)', () => del(), 'delBtn'),
    ib('more', 'More', function () { moreMenu(this); }));
  const bot = h('div.bot');
  const prev = h('button.nv.l', { onclick: () => go(-1), 'aria-label': 'Previous' }, icon('chevl'));
  const next = h('button.nv.r', { onclick: () => go(1), 'aria-label': 'Next' }, icon('chevr'));
  const info = h('div.info.hidden');
  const el = h('div.lb', stage, info);
  stage.append(slide, top, bot, prev, next);
  Object.assign(st, { el, stage, slide, title, favBtn, top, bot, info, prev, next });
  document.body.append(el);
  document.body.style.overflow = 'hidden';
  history.pushState({ lb: 1 }, '', location.href);
  window.addEventListener('keydown', onKey);
  window.addEventListener('popstate', onPop);
  window.addEventListener('hashchange', onHash);
  bindGestures();
  st.disposers.push(on('item', (it) => { const c = cur(); if (c && c.id === it.id) show(true); }));
  bump();
  show();
}

const cur = () => (lb ? lb.list()[lb.idx] : null);
function close() { if (!lb) return; if (history.state && history.state.lb) history.back(); else teardown(); }
function onPop() { if (lb) teardown(); else if (history.state && history.state.lb) history.back(); }
function onHash() { if (lb) teardown(true); }
function teardown() {
  if (!lb) return;
  window.removeEventListener('keydown', onKey); window.removeEventListener('popstate', onPop); window.removeEventListener('hashchange', onHash);
  lb.disposers.forEach((f) => f()); clearTimeout(lb.idle);
  lb.el.remove(); document.body.style.overflow = '';
  const v = lb.el.querySelector('video'); if (v) v.pause();
  lb = null;
}
export const closeLightbox = () => teardown();

// ---- showing one item ---------------------------------------------------------------
function show(keepView) {
  const st = lb; const it = cur(); if (!it) return close();
  const tok = ++st.tok;
  if (!keepView) { st.scale = 1; st.tx = st.ty = 0; }
  clear(st.slide); st.slide.style.transform = ''; st.slide.style.opacity = '';
  st.live = null; st.mediaEl = null;
  st.title.replaceChildren(h('b.ellipsis', it.title || it.name), h('span', [fmtDate(it.taken), it.w ? ` · ${it.w}×${it.h}` : '', it.size ? ` · ${fmtBytes(it.size)}` : ''].join('')));
  st.favBtn.classList.toggle('on', !!it.fav);
  st.el.querySelector('.infoBtn').classList.toggle('on', st.infoOpen);
  const trashed = !!it.trashed;
  st.el.querySelector('.delBtn').title = trashed ? 'Delete permanently' : 'Move to trash (Del)';
  st.el.querySelector('.editBtn').classList.toggle('hidden', trashed || it.status !== 'ready' || (it.kind === 'image' && it.animated));
  const n = st.list().length;
  st.prev.classList.toggle('hidden', st.idx <= 0);
  st.next.classList.toggle('hidden', st.idx >= n - 1 && !(st.opts.hasMore && st.opts.hasMore()));
  st.bot.textContent = `${st.idx + 1} / ${st.opts.total ? st.opts.total() : n}`;

  if (it.kind === 'image') {
    const spin = h('div.spin'); st.slide.append(spin);
    const img = h('img.zoomable', { src: it.animated ? originalUrl(it) : previewUrl(it), alt: it.title || it.name, draggable: 'false' });
    img.addEventListener('load', () => { spin.remove(); if (tok === st.tok) { applyT(); drawFaces(); } });
    img.addEventListener('error', () => { spin.remove(); if (!img.dataset.fb) { img.dataset.fb = 1; img.src = originalUrl(it); } else st.slide.append(h('div.note', 'This image cannot be displayed in the browser. Use Download to get the file.')); });
    st.slide.prepend(img); st.mediaEl = img; st.hiRes = false;
    if (it.live) {
      st.slide.append(h('div.live-b', { onclick: () => playLive(true) }, icon('live'), 'LIVE'));
    }
    applyT();
  } else {
    if (it.web) {
      const v = h('video', { controls: true, playsinline: true, poster: previewUrl(it), preload: 'auto', src: webUrl(it) });
      v.addEventListener('error', () => { if (!v.dataset.fb) { v.dataset.fb = 1; v.src = originalUrl(it); } else st.slide.append(h('div.note', 'Your browser cannot play this video. Use Download to save it.')); });
      st.slide.append(v); st.mediaEl = v;
      v.play().catch(() => { /* needs a gesture; controls are visible */ });
    } else {
      st.slide.append(h('img', { src: previewUrl(it), alt: '' }), h('div.spin'), h('div.note', 'Converting this video for web playback… it will start automatically when ready.'));
    }
  }
  // preload neighbours
  for (const d of [1, -1]) { const nb = st.list()[st.idx + d]; if (nb && nb.kind === 'image' && nb.status === 'ready') { const i = new Image(); i.src = previewUrl(nb); } }
  if (st.opts.more && st.opts.hasMore && st.opts.hasMore() && st.idx >= n - 4) st.opts.more().then(() => { if (lb === st) show(true); });
  if (st.infoOpen) loadInfo(it);
  drawFaces();
}
function go(d) {
  const st = lb; if (!st) return;
  const n = st.list().length; const j = st.idx + d;
  if (j < 0) return;
  if (j >= n) { if (st.opts.hasMore && st.opts.hasMore() && st.opts.more) { st.opts.more().then(() => { if (lb === st && st.idx + d < st.list().length) go(d); }); } return; }
  const v = st.slide.querySelector('video'); if (v) v.pause();
  st.idx = j; show(); bump();
}

// ---- actions ------------------------------------------------------------------------
async function toggleFav() { const it = cur(); const v = !it.fav; it.fav = v; lb.favBtn.classList.toggle('on', v); await favoriteItems([it.id], v); }
function edit() {
  const it = cur(); if (!it || it.trashed) return;
  const v = lb.slide.querySelector('video'); if (v) v.pause();
  openEditor(it);
}
function slideshowHere() {
  const st = lb; const l = st.list().filter((i) => i.status === 'ready' && !i.trashed); const it = cur();
  const i = l.findIndex((x) => x.id === it.id);
  teardownKeepHistory(); startSlideshow(l, { start: Math.max(0, i) });
}
function teardownKeepHistory() { if (history.state && history.state.lb) { const f = () => { window.removeEventListener('popstate', f); }; history.back(); } teardown(); }
async function del() {
  const it = cur(); if (!it) return;
  if (it.trashed) { if (await purgeItems([it.id])) removed(it.id); return; }
  await trashItems([it.id]); removed(it.id);
}
function removed(id) {
  const st = lb; if (!st) return;
  if (st.local) { const i = st.local.findIndex((x) => x.id === id); if (i >= 0) st.local.splice(i, 1); }
  else if (S.gridApi) S.gridApi.drop([id]);
  const l = st.list();
  if (!l.length) return close();
  st.idx = Math.min(st.idx, l.length - 1); show();
}
function moreMenu(anchor) {
  const it = cur(); const st = lb;
  const a = st.opts.album;
  const items = [];
  if (it.trashed) items.push({ label: 'Restore', icon: 'restore', onClick: async () => { await restoreItems([it.id]); removed(it.id); } });
  else {
    items.push({ label: 'Add to album…', icon: 'folder', onClick: () => addToAlbumDialog([it.id]) });
    items.push({ label: 'Tags…', icon: 'tag', onClick: () => tagDialog([it.id]) });
    items.push({ label: 'Edit details…', icon: 'edit', onClick: async () => { const d = await get(`/api/media/${it.id}`); metadataDialog([it.id], d); } });
    items.push({ label: 'Duplicate', icon: 'copy', onClick: () => duplicateItems([it.id]) });
    if (a) { items.push({ label: 'Set as album cover', icon: 'image', onClick: () => setAlbumCover(a, it.id) }); items.push({ label: 'Remove from this album', icon: 'x', onClick: async () => { await removeFromAlbum([it.id], a); removed(it.id); } }); }
    items.push('hr');
    if (S.ai) items.push({ label: 'Re-run AI analysis', icon: 'sparkle', onClick: () => aiAnalyse([it.id]) });
    items.push({ label: 'Reprocess file', icon: 'restore', onClick: () => reprocess([it.id]) });
  }
  menu(anchor, items, { align: 'right' });
}

// ---- keyboard / idle UI -------------------------------------------------------------
function onKey(e) {
  if (!lb || overlayAbove()) return;
  if (e.target.closest && e.target.closest('input,textarea,select')) return;
  const v = lb.slide.querySelector('video');
  switch (e.key) {
    case 'Escape': close(); break;
    case 'ArrowRight': if (!(v && e.shiftKey)) go(1); else v.currentTime += 5; break;
    case 'ArrowLeft': if (!(v && e.shiftKey)) go(-1); else v.currentTime -= 5; break;
    case ' ': if (v) { e.preventDefault(); v.paused ? v.play() : v.pause(); } else { e.preventDefault(); go(1); } break;
    case 'i': case 'I': toggleInfo(); break;
    case 'f': case 'F': toggleFav(); break;
    case 'e': case 'E': edit(); break;
    case 'Delete': case 'Backspace': del(); break;
    case '+': case '=': zoomBy(1.4); break;
    case '-': zoomBy(1 / 1.4); break;
    case '0': lb.scale = 1; lb.tx = lb.ty = 0; applyT(); break;
    default: return;
  }
  bump();
}
function bump() {
  const st = lb; if (!st) return;
  st.el.classList.remove('idle'); clearTimeout(st.idle);
  st.idle = setTimeout(() => { if (lb === st && !st.infoOpen && !st.el.querySelector('.pop')) st.el.classList.add('idle'); }, 3200);
}

// ---- zoom / pan / swipe ---------------------------------------------------------------
function applyT() {
  const st = lb; const img = st && st.mediaEl; if (!img || img.tagName !== 'IMG') return;
  const w = img.offsetWidth * st.scale, hgt = img.offsetHeight * st.scale;
  const sw = st.stage.clientWidth, sh = st.stage.clientHeight;
  const mx = Math.max(0, (w - sw) / 2), my = Math.max(0, (hgt - sh) / 2);
  st.tx = clamp(st.tx, -mx, mx); st.ty = clamp(st.ty, -my, my);
  img.style.transform = st.scale === 1 && !st.tx && !st.ty ? '' : `translate(${st.tx}px,${st.ty}px) scale(${st.scale})`;
  img.classList.toggle('grab', st.scale > 1);
  if (st.scale > 1.6 && !st.hiRes) hiRes();
  drawFaces();
}
function hiRes() {
  const st = lb; const it = cur(); const img = st.mediaEl;
  if (!it || it.kind !== 'image' || !WEB_IMG.has(extOf(it.name)) || it.animated) return;
  st.hiRes = true;
  const big = new Image(); big.onload = () => { if (lb === st && st.mediaEl === img) img.src = big.src; }; big.src = originalUrl(it);
}
function zoomAt(newScale, px, py) {
  const st = lb; const img = st.mediaEl; if (!img || img.tagName !== 'IMG') return;
  const r = st.stage.getBoundingClientRect();
  const cx = px - (r.left + r.width / 2), cy = py - (r.top + r.height / 2);
  const s2 = clamp(newScale, 1, 10), k = s2 / st.scale;
  st.tx = cx - (cx - st.tx) * k; st.ty = cy - (cy - st.ty) * k; st.scale = s2;
  if (s2 <= 1.001) { st.scale = 1; st.tx = st.ty = 0; }
  applyT();
}
function zoomBy(f) { const r = lb.stage.getBoundingClientRect(); zoomAt(lb.scale * f, r.left + r.width / 2, r.top + r.height / 2); }

function bindGestures() {
  const st = lb, stage = st.stage;
  const ptrs = new Map(); let g = null, lastTap = 0, liveT = null;
  stage.addEventListener('wheel', (e) => { if (st.mediaEl && st.mediaEl.tagName === 'IMG') { e.preventDefault(); zoomAt(st.scale * Math.exp(-e.deltaY * 0.0018), e.clientX, e.clientY); } else if (!st.mediaEl) { /* */ } }, { passive: false });
  stage.addEventListener('mousemove', bump);
  stage.addEventListener('dblclick', (e) => { if (e.target.tagName === 'IMG') zoomAt(st.scale > 1.05 ? 1 : 2.5, e.clientX, e.clientY); });
  stage.addEventListener('pointerdown', (e) => {
    if (e.target.closest('.top,.nv,.live-b,.note') || e.target.tagName === 'VIDEO') return;
    bump();
    stage.setPointerCapture(e.pointerId); ptrs.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (ptrs.size === 1) {
      g = { x: e.clientX, y: e.clientY, tx: st.tx, ty: st.ty, t: Date.now(), moved: false, mode: null };
      if (cur() && cur().live && st.scale === 1) liveT = setTimeout(() => playLive(false), 320);
    } else if (ptrs.size === 2) {
      clearTimeout(liveT); stopLive();
      const [a, b] = [...ptrs.values()];
      g = { pinch: true, d: Math.hypot(a.x - b.x, a.y - b.y), s: st.scale, moved: true };
    }
  });
  stage.addEventListener('pointermove', (e) => {
    if (!ptrs.has(e.pointerId) || !g) return;
    ptrs.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (g.pinch && ptrs.size >= 2) {
      const [a, b] = [...ptrs.values()]; const d = Math.hypot(a.x - b.x, a.y - b.y);
      zoomAt(g.s * d / g.d, (a.x + b.x) / 2, (a.y + b.y) / 2); return;
    }
    const dx = e.clientX - g.x, dy = e.clientY - g.y;
    if (!g.moved && Math.hypot(dx, dy) > 8) { g.moved = true; clearTimeout(liveT); stopLive(); }
    if (!g.moved) return;
    if (st.scale > 1) { st.tx = g.tx + dx; st.ty = g.ty + dy; applyT(); return; }
    if (!g.mode) g.mode = Math.abs(dx) > Math.abs(dy) ? 'h' : 'v';
    if (g.mode === 'h') st.slide.style.transform = `translateX(${dx}px)`;
    else { st.slide.style.transform = `translateY(${Math.max(0, dy)}px)`; st.slide.style.opacity = String(clamp(1 - Math.max(0, dy) / 420, 0.2, 1)); }
  });
  const end = (e) => {
    if (!ptrs.has(e.pointerId)) return;
    ptrs.delete(e.pointerId); clearTimeout(liveT); stopLive();
    if (!g) return;
    if (g.pinch) { if (ptrs.size < 2) g = null; return; }
    const dx = e.clientX - g.x, dy = e.clientY - g.y;
    const wasLive = g.livePlayed;
    if (st.scale === 1 && g.moved) {
      st.slide.style.transition = 'transform .18s, opacity .18s';
      if (g.mode === 'h' && Math.abs(dx) > 70) { st.slide.style.transform = ''; st.slide.style.opacity = ''; go(dx < 0 ? 1 : -1); }
      else if (g.mode === 'v' && dy > 110) { close(); }
      else { st.slide.style.transform = ''; st.slide.style.opacity = ''; }
      setTimeout(() => { if (lb === st) st.slide.style.transition = ''; }, 220);
    } else if (!g.moved && e.pointerType !== 'mouse' && !wasLive) {
      const now = Date.now();
      if (now - lastTap < 280 && st.mediaEl && st.mediaEl.tagName === 'IMG') { zoomAt(st.scale > 1.05 ? 1 : 2.5, e.clientX, e.clientY); lastTap = 0; }
      else { lastTap = now; st.el.classList.toggle('idle'); }
    }
    g = null;
  };
  stage.addEventListener('pointerup', end); stage.addEventListener('pointercancel', end);
}

// ---- live photo ---------------------------------------------------------------------
function playLive(once) {
  const st = lb; const it = cur(); if (!st || !it || !it.live || st.live) return;
  const v = h('video', { src: liveUrl(it), muted: true, playsinline: true, autoplay: true });
  const img = st.mediaEl;
  v.style.cssText = 'position:absolute;max-width:100%;max-height:100%;object-fit:contain;pointer-events:none';
  if (img) { v.style.width = img.offsetWidth * st.scale + 'px'; v.style.height = img.offsetHeight * st.scale + 'px'; v.style.transform = img.style.transform; }
  v.addEventListener('ended', () => { if (once) stopLive(); });
  v.addEventListener('error', () => stopLive());
  st.slide.append(v); st.live = v; v.play().catch(() => stopLive());
  if (img) img.style.visibility = 'hidden';
  v.addEventListener('playing', () => { if (st.live === v && img) img.style.visibility = 'hidden'; });
}
function stopLive() {
  const st = lb; if (!st || !st.live) return;
  st.live.remove(); st.live = null; if (st.mediaEl) st.mediaEl.style.visibility = '';
}

// ---- face boxes ---------------------------------------------------------------------
function drawFaces() {
  const st = lb; if (!st) return;
  st.slide.querySelectorAll('.facebox').forEach((x) => x.remove());
  const img = st.mediaEl;
  if (!st.showFaces || !st.detail || !img || img.tagName !== 'IMG' || st.detail.id !== cur()?.id) return;
  const W = img.offsetWidth * st.scale, H = img.offsetHeight * st.scale;
  const left = img.offsetLeft + (img.offsetWidth - W) / 2 + st.tx, top = img.offsetTop + (img.offsetHeight - H) / 2 + st.ty;
  for (const f of st.detail.faces || []) {
    st.slide.append(h('div.facebox', { style: { left: left + f.x * W + 'px', top: top + f.y * H + 'px', width: f.w * W + 'px', height: f.h * H + 'px' } }, f.name ? h('span', f.name) : null));
  }
}

// ---- info panel ---------------------------------------------------------------------
function toggleInfo() {
  const st = lb; st.infoOpen = !st.infoOpen;
  st.el.querySelector('.infoBtn').classList.toggle('on', st.infoOpen);
  st.info.classList.toggle('hidden', !st.infoOpen);
  if (st.infoOpen) { loadInfo(cur()); clearTimeout(st.idle); st.el.classList.remove('idle'); } else { st.showFaces = false; drawFaces(); bump(); }
  setTimeout(() => { if (lb === st) { applyT(); drawFaces(); } }, 30);
}
async function loadInfo(it) {
  const st = lb; const box = st.el.querySelector('.info'); const tok = st.tok;
  box.replaceChildren(h('p.muted', 'Loading…'));
  try {
    const d = await get(`/api/media/${it.id}`);
    if (lb !== st || tok !== st.tok) return;
    st.detail = d; renderInfo(d, box); drawFaces();
    if (S.ai && it.kind === 'image' && !it.trashed) {
      const sim = await get(`/api/media/${it.id}/similar`);
      if (lb !== st || tok !== st.tok || !(sim.items || []).length) return;
      const items = sim.items.filter((i) => i.status === 'ready').slice(0, 12);
      box.append(h('div', h('h5', 'Similar'), h('div.sim', items.map((s, i) => h('img', { src: thumbUrl(s), alt: '', loading: 'lazy', onclick: () => openLightbox({ list: () => items, local: items.slice(), index: i }) })))));
    }
  } catch (e) { box.replaceChildren(h('p.muted', e.message)); }
}
const SKIP = /^(SourceFile|ExifToolVersion|FileName|Directory|FilePermissions|FileInodeChangeDate|FileAccessDate|FileModifyDate|FileType|FileTypeExtension|MIMEType|Warning|ThumbnailImage|PreviewImage|MakerNote|ICC_Profile)/;
function renderInfo(d, box) {
  const row = (k, v) => (v === '' || v == null ? null : [h('dt', k), h('dd', v)]);
  const dl = h('dl', ...[
    row('Taken', fmtDate(d.taken_at || d.taken)), row('Added', fmtDate(d.added)),
    row('File', d.name), row('Size', fmtBytes(d.size)),
    row('Dimensions', d.w ? `${d.w} × ${d.h}${d.w * d.h > 1e6 ? ` (${(d.w * d.h / 1e6).toFixed(1)} MP)` : ''}` : ''),
    row('Duration', d.duration ? fmtDur(d.duration) : ''), row('Camera', d.camera),
    d.kind === 'video' ? row('Video', [d.vcodec, d.fps ? Math.round(d.fps * 100) / 100 + ' fps' : '', d.container].filter(Boolean).join(' · ')) : null,
    d.kind === 'video' ? row('Audio', d.acodec || 'none') : null,
    row('Type', d.mime),
    d.lat != null ? row('Location', h('a', { href: `https://www.openstreetmap.org/?mlat=${d.lat}&mlon=${d.lon}#map=15/${d.lat}/${d.lon}`, target: '_blank', rel: 'noopener noreferrer' }, `${d.lat.toFixed(5)}, ${d.lon.toFixed(5)}`)) : null,
    d.rating ? row('Rating', '★'.repeat(d.rating)) : null,
    d.source_id ? row('Edited from', h('a', { href: '#', onclick: async (e) => { e.preventDefault(); const r = await get(`/api/items?ids=${d.source_id}`); if (r.items[0]) openLightbox({ list: () => r.items, local: r.items, index: 0 }); } }, `#${d.source_id}`)) : null,
  ].filter(Boolean).flat());
  const tagEl = h('div');
  const drawTags = (tags) => {
    clear(tagEl);
    tagEl.append(h('div.sugg', tags.map((t) => h('span.chip' + (t.source === 'ai' ? '.ai' : ''), { title: t.source === 'ai' ? `AI tag (${Math.round(t.confidence * 100)}%)` : '' }, t.name,
      h('button', { title: 'Remove tag', onclick: async () => { try { const r = await post(`/api/media/${d.id}/tags`, { remove: [t.name] }); drawTags(r.tags); loadTags(); emit('changed'); } catch (e) { toastError(e); } } }, icon('x'))))));
    const inp = h('input', { type: 'text', placeholder: 'Add a tag…', list: 'tag-suggest', style: { marginTop: '8px' } });
    inp.addEventListener('keydown', async (e) => {
      e.stopPropagation();
      if (e.key !== 'Enter' || !inp.value.trim()) return;
      try { const r = await post(`/api/media/${d.id}/tags`, { add: inp.value.split(',').map((x) => x.trim()).filter(Boolean) }); drawTags(r.tags); loadTags(); emit('changed'); } catch (er) { toastError(er); }
    });
    tagEl.append(inp);
  };
  drawTags(d.tags || []);
  const faces = (d.faces || []).filter((f) => f.person_id);
  const peopleEl = (d.faces || []).length ? h('div', h('h5', 'People'), h('div.fc', faces.map((f) => h('a', { href: hashFor.person(f.person_id) }, h('img', { src: faceUrl(f.id), alt: '' }), h('span.ellipsis', { style: { maxWidth: '56px' } }, f.name || 'Unnamed'))),
    h('button.chip', { onclick: () => { lb.showFaces = !lb.showFaces; drawFaces(); } }, icon('face'), 'Show boxes'))) : null;
  const exif = d.exif && typeof d.exif === 'object' ? Object.entries(d.exif).filter(([k, v]) => !SKIP.test(k) && v !== null && typeof v !== 'object' && String(v).length < 100) : [];
  box.replaceChildren(
    h('div.row', h('b.grow.ellipsis', d.title || d.name), h('button.btn.sm', { onclick: () => metadataDialog([d.id], d) }, icon('edit'), 'Edit')),
    d.description ? h('p', { style: { margin: 0, whiteSpace: 'pre-wrap' } }, d.description) : null,
    dl,
    h('div', h('h5', 'Tags'), tagEl),
    h('div', h('h5', 'Albums'), h('div.sugg', (d.albums || []).map((a) => h('a.chip', { href: hashFor.album(a.id) }, icon('folder'), a.name)), h('button.chip', { onclick: () => addToAlbumDialog([d.id]) }, icon('plus'), 'Add'))),
    peopleEl,
    (d.versions || []).length ? h('div', h('h5', 'Edited versions'), h('div.sim', d.versions.map((v, i) => h('img', { src: thumbUrl(v), alt: '', onclick: () => openLightbox({ list: () => d.versions, local: d.versions.slice(), index: i }) })))) : null,
    d.ocr ? h('div', h('h5', 'Text in image'), h('p.small', { style: { margin: 0, whiteSpace: 'pre-wrap', userSelect: 'text' } }, d.ocr)) : null,
    exif.length ? h('details', h('summary.muted.small', { style: { cursor: 'pointer' } }, `Metadata (${exif.length})`), h('dl', { style: { marginTop: '8px' } }, exif.flatMap(([k, v]) => [h('dt', k), h('dd', String(v))]))) : null,
  );
}
