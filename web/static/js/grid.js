// The justified photo grid: sections by month, infinite scroll, selection, drag-to-reorder (manual albums).
import { get, put, patch, qs, thumbUrl, RAW_EXT } from './api.js';
import { S, emit, on, prefs, setPrefs, albumById, albumPath, hashFor, loadAlbums } from './state.js';
import { h, icon, ib, clear, clamp, menu, toast, toastError, plural, fmtDur, monthKey, monthLabel, debounce, confirmDlg } from './ui.js';
import { openLightbox } from './lightbox.js';
import { startSlideshow } from './slideshow.js';
import { emptyTrash, editAlbumDialog, deleteAlbum, createAlbum } from './actions.js';
import { openFilePicker } from './upload.js';

const PAGE = 240;
const isMobile = () => window.matchMedia('(max-width: 820px)').matches;
const rowhNow = () => (isMobile() ? prefs().rowhM || 110 : prefs().rowh);
let ctl = null;

const SORTS = [['taken', 'Date taken'], ['added', 'Date added'], ['name', 'Name'], ['size', 'File size'], ['rating', 'Rating']];

// ---- selection ---------------------------------------------------------------------
export const selectedIds = () => [...S.sel];
export function syncSelection() {
  document.body.classList.toggle('selecting', S.sel.size > 0 || S.selectMode);
  if (ctl) for (const [id, el] of ctl.cells) el.classList.toggle('selected', S.sel.has(id));
  emit('selection');
}
export function clearSelection() { S.sel.clear(); S.selectMode = false; syncSelection(); }
export function selectAll() { for (const it of S.items) S.sel.add(it.id); syncSelection(); }
function toggle(id, range) {
  if (range && ctl && ctl.last != null) {
    const a = S.items.findIndex((i) => i.id === ctl.last), b = S.items.findIndex((i) => i.id === id);
    if (a >= 0 && b >= 0) { const [lo, hi] = a < b ? [a, b] : [b, a]; for (let i = lo; i <= hi; i++) S.sel.add(S.items[i].id); }
  } else if (S.sel.has(id)) S.sel.delete(id); else S.sel.add(id);
  if (ctl) ctl.last = id;
  syncSelection();
}

// ---- cells -------------------------------------------------------------------------
function sig(it) { return [it.v, it.status, it.fav ? 1 : 0, it.web ? 1 : 0, it.trashed ? 1 : 0, it.rating || 0].join(':'); }
function fillCell(el, it) {
  el._sig = sig(it);
  el.className = 'cell' + (it.status === 'processing' || it.status === 'queued' ? ' proc' : '') + (it.status === 'failed' || it.status === 'error' ? ' err' : '') + (it.trashed ? ' trash' : '') + (S.sel.has(it.id) ? ' selected' : '');
  clear(el);
  const ratio = clamp(it.w > 0 && it.h > 0 ? it.w / it.h : 1.4, 0.5, 2.4);
  el.style.setProperty('--w', `calc(var(--rowh) * ${ratio.toFixed(4)})`);
  el.style.setProperty('--g', (ratio * 100).toFixed(1));
  el.style.setProperty('--pb', (100 / ratio).toFixed(3) + '%');
  el.append(h('i'));
  if (it.status === 'ready') {
    const img = h('img.t', { src: thumbUrl(it), loading: 'lazy', decoding: 'async', alt: it.title || it.name, draggable: 'false' });
    img.addEventListener('load', () => img.classList.add('ok'));
    img.addEventListener('error', () => { img.remove(); el.append(h('div.ps', icon(it.kind === 'video' ? 'video' : 'image'))); });
    el.append(img);
  } else {
    el.append(h('div.ps', it.status === 'failed' || it.status === 'error' ? 'Failed to process' : 'Processing…'));
  }
  el.append(h('div.ck', icon('check')));
  const bd = h('div.bd');
  if (it.kind === 'video') bd.append(h('span.p', icon('play'), it.duration ? fmtDur(it.duration) : '', !it.web && it.status === 'ready' ? h('span', { title: 'Transcoding for web playback' }, '…') : null));
  if (it.live) bd.append(h('span.p', icon('live'), 'LIVE'));
  else if (it.animated) bd.append(h('span.p', 'GIF'));
  else if (it.ext && RAW_EXT.has(it.ext)) bd.append(h('span.p', 'RAW'));
  if (bd.children.length) el.append(bd);
  if (it.fav) el.append(h('div.fv', icon('heart')));
}
function makeCell(it) {
  const el = h('div.cell', { dataset: { id: it.id } });
  fillCell(el, it);
  return el;
}

// ---- grouping & render -------------------------------------------------------------
function groups() {
  const p = prefs(); const r = ctl.route;
  const sort = r.search ? null : ctl.sort;
  if (sort !== 'taken' && sort !== 'added') return [{ key: 'all', label: '', items: S.items }];
  const field = sort === 'added' ? 'added' : 'taken';
  const out = []; let cur = null;
  for (const it of S.items) {
    const ts = it[field] || 0; const k = ts ? monthKey(ts) : 'none';
    if (!cur || cur.key !== k) { cur = { key: k, label: ts ? monthLabel(ts) : 'Undated', items: [] }; out.push(cur); }
    cur.items.push(it);
  }
  return out;
}
function render() {
  if (!ctl) return;
  const { content } = ctl;
  const gs = groups();
  const frag = document.createDocumentFragment();
  const keep = new Set();
  for (const g of gs) {
    const grid = h('div.grid');
    for (const it of g.items) {
      keep.add(it.id);
      let el = ctl.cells.get(it.id);
      if (!el) { el = makeCell(it); ctl.cells.set(it.id, el); } else if (el._sig !== sig(it)) fillCell(el, it);
      if (ctl.manual) { el.draggable = true; } else el.removeAttribute('draggable');
      grid.append(el);
    }
    const head = g.label ? h('h3', g.label, h('span.muted.small', plural(g.items.length, 'item')),
      h('button.chip.ck', { title: 'Select this group', onclick: () => { const all = g.items.every((i) => S.sel.has(i.id)); for (const i of g.items) all ? S.sel.delete(i.id) : S.sel.add(i.id); syncSelection(); } }, icon('check'), 'Select')) : null;
    frag.append(h('section.sect', head, grid));
  }
  for (const id of [...ctl.cells.keys()]) if (!keep.has(id)) ctl.cells.delete(id);
  content.replaceChildren(frag);
  if (!S.items.length && !ctl.loading) {
    const r = ctl.route;
    content.append(h('div.empty', icon(r.search ? 'search' : r.key === 'trash' ? 'trash' : 'image'),
      h('b', r.search ? 'No results' : r.key === 'trash' ? 'Trash is empty' : r.key === 'favorites' ? 'No favorites yet' : 'Nothing here yet'),
      h('span', r.search ? 'Try different words, or switch the search mode.' : r.key === 'trash' ? 'Deleted items stay here for 30 days.' : 'Drop photos and videos anywhere on this page to upload them.'),
      !r.search && r.key !== 'trash' ? h('button.btn.pri', { onclick: () => openFilePicker() }, icon('upload'), 'Upload') : null));
  }
  syncSelection();
  updateSub();
  ctl.sentinel.classList.toggle('hidden', S.items.length >= S.total);
}
function updateSub() {
  if (!ctl) return;
  ctl.sub.textContent = S.total ? plural(S.total, 'item') : '';
}

// ---- data ---------------------------------------------------------------------------
function queryFor(route, offset, limit) {
  const p = route.params;
  if (route.search) return '/api/search' + qs({ q: p.q, mode: p.mode, limit, offset });
  return '/api/media' + qs({ view: p.view, album: p.album, tag: p.tag, person: p.person, sort: ctl.sort, dir: ctl.dir, limit, offset });
}
async function fetchPage(offset, limit = PAGE) {
  const token = ctl.token;
  const r = await get(queryFor(ctl.route, offset, limit));
  if (!ctl || token !== ctl.token) return null;
  if (r.semantic === false && ctl.route.params.mode !== 'text' && !ctl.warned) { ctl.warned = true; toast('AI search is unavailable — showing text matches only'); }
  return r;
}
async function loadFirst() {
  ctl.loading = true;
  try {
    const r = await fetchPage(0);
    if (!r) return;
    S.items = r.items || []; S.total = r.total || 0;
    if (ctl.manual) { while (S.items.length < S.total) { const n = await fetchPage(S.items.length, 500); if (!n || !n.items.length) break; S.items.push(...n.items); } }
  } catch (e) { toastError(e); S.items = []; S.total = 0; }
  ctl.loading = false;
  render();
  ctl.main.scrollTop = 0;
}
async function loadMore() {
  if (!ctl || ctl.loading || S.items.length >= S.total) return;
  ctl.loading = true;
  ctl.sentinel.textContent = 'Loading…';
  try {
    const r = await fetchPage(S.items.length);
    if (r && r.items.length) {
      const have = new Set(S.items.map((i) => i.id));
      for (const it of r.items) if (!have.has(it.id)) S.items.push(it);
      S.total = r.total;
    } else S.total = S.items.length;
  } catch (e) { toastError(e); }
  if (ctl) { ctl.loading = false; ctl.sentinel.textContent = ''; render(); }
}
// re-fetch what is currently loaded, keep scroll position and selection
let softBusy = false;
async function reloadSoft() {
  if (!ctl || ctl.loading || softBusy) return;
  softBusy = true;
  const token = ctl.token;
  try {
    const want = clamp(S.items.length, PAGE, 3000);
    const items = []; let total = 0;
    while (items.length < want) {
      const r = await fetchPage(items.length, Math.min(500, want - items.length));
      if (!r || token !== ctl.token) { softBusy = false; return; }
      items.push(...r.items); total = r.total;
      if (r.items.length === 0 || items.length >= total) break;
    }
    const before = S.items.map((i) => i.id + ':' + sig(i)).join('|');
    const after = items.map((i) => i.id + ':' + sig(i)).join('|');
    if (before !== after || total !== S.total) {
      S.items = items; S.total = total;
      for (const id of [...S.sel]) if (!items.some((i) => i.id === id)) S.sel.delete(id);
      render();
    }
  } catch { /* keep what we have */ }
  softBusy = false;
}
const reloadSoftDebounced = debounce(reloadSoft, 350);

// ---- header ------------------------------------------------------------------------
function buildHeader(route) {
  const p = prefs();
  const a = route.album ? albumById(route.album) : null;
  ctl.sort = a ? (a.sort || 'taken') : p.sort;
  ctl.dir = a ? (a.sort_dir || 'desc') : p.dir;
  ctl.manual = !!a && ctl.sort === 'manual';

  const titleEl = h('h2', route.title);
  ctl.titleEl = titleEl;
  ctl.sub = h('span.sub');
  const crumbs = h('div.crumbs');
  const left = h('div.col', { style: { gap: '2px' } }, crumbs, h('div.row', titleEl, ctl.sub));
  const right = h('div.row', { style: { marginLeft: 'auto', flexWrap: 'wrap' } });
  const bar = h('div.bar', left, right);
  ctl.bar = bar; ctl.crumbs = crumbs; ctl.right = right;
  drawHeader(route);
  return bar;
}
function drawHeader(route) {
  const { crumbs, right, titleEl } = ctl;
  clear(crumbs); clear(right);
  const a = route.album ? albumById(route.album) : null;
  if (a) {
    titleEl.textContent = a.name;
    const path = albumPath(a.id).slice(0, -1);
    crumbs.append(h('a', { href: '#/albums' }, 'Albums'), ...path.flatMap((x) => [' / ', h('a', { href: hashFor.album(x.id) }, x.name)]));
  } else if (route.person) {
    const pr = S.people.find((x) => x.id === route.person);
    titleEl.textContent = pr ? pr.name || 'Unnamed person' : 'Person';
    crumbs.append(h('a', { href: '#/people' }, 'People'));
  } else if (route.tagIds) {
    titleEl.textContent = 'Tagged';
    crumbs.append(h('a', { href: '#/tags' }, 'Tags'));
    const chips = h('span.row', { style: { gap: '6px', flexWrap: 'wrap' } }, route.tagIds.map((id) => {
      const t = S.tags.find((x) => x.id === id);
      return h('span.chip', t ? t.name : '#' + id, route.tagIds.length > 1 ? h('button', { title: 'Remove from filter', onclick: () => { location.hash = hashFor.tag(route.tagIds.filter((x) => x !== id)); } }, icon('x')) : null);
    }));
    titleEl.replaceChildren(chips);
  } else if (route.search) {
    titleEl.textContent = `Results for “${route.params.q}”`;
  }
  document.title = (titleEl.textContent || 'Gallery') + ' · Gallery';
  if (a && a.description) crumbs.append(h('span', { style: { marginLeft: '10px' } }, a.description));

  // sorting (not for search: relevance order)
  if (!route.search && route.key !== 'recent') {
    const sel = h('select', { title: 'Sort', onchange: () => changeSort(sel.value) }, SORTS.concat(a ? [['manual', 'Manual order']] : []).map(([v, l]) => h('option', { value: v, selected: ctl.sort === v }, l)));
    right.append(sel, ib(ctl.dir === 'asc' ? 'chevd' : 'chevd', ctl.dir === 'asc' ? 'Ascending (click for descending)' : 'Descending (click for ascending)', () => changeDir(), 'sm'));
    right.lastChild.style.transform = ctl.dir === 'asc' ? 'rotate(180deg)' : '';
    if (ctl.manual) right.lastChild.classList.add('hidden');
  }
  const zoom = h('input', { type: 'range', min: isMobile() ? 60 : 90, max: isMobile() ? 260 : 420, value: rowhNow(), title: 'Thumbnail size', 'aria-label': 'Thumbnail size', oninput: () => { document.documentElement.style.setProperty('--rowh', zoom.value + 'px'); setPrefs(isMobile() ? { rowhM: Number(zoom.value) } : { rowh: Number(zoom.value) }); } });
  right.append(zoom);
  right.append(ib('check', 'Select', () => { S.selectMode = !S.selectMode; if (!S.selectMode) S.sel.clear(); syncSelection(); }, 'sm'));
  right.append(ib('slide', 'Slideshow of everything shown', () => slideshowAll()));
  if (a) {
    right.append(ib('upload', 'Upload to this album', () => openFilePicker()));
    right.append(ib('more', 'Album options', function () { menu(this, [
      { label: 'Rename / settings', icon: 'edit', onClick: () => editAlbumDialog(a) },
      { label: 'New sub-album', icon: 'plus', onClick: async () => { const id = await createAlbum([], a.id); if (id) location.hash = hashFor.album(id); } },
      'hr',
      { label: 'Delete album', icon: 'trash', danger: true, onClick: async () => { if (await deleteAlbum(a)) location.hash = '#/albums'; } },
    ], { align: 'right' }); }));
  }
  if (route.key === 'trash') right.append(h('button.btn.sm.danger', { onclick: emptyTrash }, icon('trash'), 'Empty trash'));
  if (route.person) {
    const pr = S.people.find((x) => x.id === route.person);
    right.append(h('button.btn.sm', { onclick: () => import('./pages.js').then((m) => m.renamePerson(pr || { id: route.person, name: '' })) }, icon('edit'), 'Rename'));
  }
}
async function changeSort(v) {
  const r = ctl.route;
  if (r.album) { try { await patch(`/api/albums/${r.album}`, { sort: v }); await loadAlbums(); } catch (e) { return toastError(e); } }
  else setPrefs({ sort: v });
  ctl.sort = v; ctl.manual = !!r.album && v === 'manual';
  drawHeader(r); loadFirst();
}
async function changeDir() {
  const r = ctl.route; const d = ctl.dir === 'asc' ? 'desc' : 'asc';
  if (r.album) { try { await patch(`/api/albums/${r.album}`, { sort_dir: d }); await loadAlbums(); } catch (e) { return toastError(e); } }
  else setPrefs({ dir: d });
  ctl.dir = d; drawHeader(r); loadFirst();
}
async function slideshowAll() {
  if (!S.items.length) return toast('Nothing to show');
  // make sure everything is loaded (up to a sane cap), the slideshow should cover the whole view
  if (S.items.length < S.total) {
    const t = toast('Loading all items…', { ms: 20000 });
    while (ctl && S.items.length < S.total && S.items.length < 5000) { const r = await fetchPage(S.items.length, 500); if (!r || !r.items.length) break; S.items.push(...r.items); }
    t.remove(); render();
  }
  startSlideshow(S.items.filter((i) => i.status === 'ready'));
}

// ---- events -------------------------------------------------------------------------
function bindEvents(content) {
  let press = null, suppress = false;
  content.addEventListener('click', (e) => {
    if (suppress) { suppress = false; return; }
    const cell = e.target.closest('.cell'); if (!cell) return;
    const id = Number(cell.dataset.id); const it = S.items.find((i) => i.id === id); if (!it) return;
    if (e.target.closest('.ck') || S.sel.size > 0 || S.selectMode || e.ctrlKey || e.metaKey || e.shiftKey) { toggle(id, e.shiftKey); return; }
    if (it.status === 'failed' || it.status === 'error') {
      get('/api/media/' + it.id).then((d) => toast(`Could not process ${it.name}${d && d.error ? ': ' + d.error : ''}`, { error: true })).catch(() => toast('This file could not be processed', { error: true }));
      return;
    }
    if (it.status !== 'ready') return toast('Still processing…');
    openLightbox({ list: () => S.items, index: S.items.findIndex((i) => i.id === id), more: loadMore, hasMore: () => S.items.length < S.total, album: ctl.route.album });
  });
  content.addEventListener('pointerdown', (e) => {
    // A long-press selects on a timer and swallows the click that normally follows it. Some browsers (Android Chrome)
    // send no click after a long-press, so the flag must not outlive the press: any new press starts clean.
    suppress = false;
    if (e.pointerType !== 'touch') return;
    const cell = e.target.closest('.cell'); if (!cell) return;
    const x = e.clientX, y = e.clientY;
    press = { x, y, t: setTimeout(() => { suppress = true; toggle(Number(cell.dataset.id)); navigator.vibrate && navigator.vibrate(15); press = null; }, 480) };
  });
  const cancel = (e) => { if (press && (e.type !== 'pointermove' || Math.hypot(e.clientX - press.x, e.clientY - press.y) > 8)) { clearTimeout(press.t); press = null; } };
  content.addEventListener('pointermove', cancel); content.addEventListener('pointerup', cancel); content.addEventListener('pointercancel', cancel);
  content.addEventListener('contextmenu', (e) => { if (e.target.closest('.cell') && 'ontouchstart' in window) e.preventDefault(); });
  // drag to reorder (manual albums)
  let dragId = null;
  content.addEventListener('dragstart', (e) => { const c = e.target.closest('.cell'); if (!c || !ctl.manual) return e.preventDefault(); dragId = Number(c.dataset.id); e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', String(dragId)); });
  content.addEventListener('dragover', (e) => { const c = e.target.closest('.cell'); if (!c || dragId == null) return; e.preventDefault(); content.querySelectorAll('.dragover').forEach((x) => x !== c && x.classList.remove('dragover')); c.classList.add('dragover'); });
  content.addEventListener('dragleave', (e) => { const c = e.target.closest('.cell'); if (c) c.classList.remove('dragover'); });
  content.addEventListener('drop', async (e) => {
    const c = e.target.closest('.cell'); if (!c || dragId == null) return; e.preventDefault();
    const to = Number(c.dataset.id); const from = dragId; dragId = null;
    c.classList.remove('dragover');
    if (to === from) return;
    const ids = S.items.map((i) => i.id); const fi = ids.indexOf(from); ids.splice(fi, 1);
    let ti = ids.indexOf(to); const toOld = S.items.findIndex((i) => i.id === to); if (toOld > fi) ti += 1;
    ids.splice(ti, 0, from);
    const byId = new Map(S.items.map((i) => [i.id, i])); S.items = ids.map((i) => byId.get(i)); render();
    try { await put(`/api/albums/${ctl.route.album}/order`, { ids }); } catch (err) { toastError(err); reloadSoft(); }
  });
  content.addEventListener('dragend', () => { dragId = null; content.querySelectorAll('.dragover').forEach((x) => x.classList.remove('dragover')); });
}

// ---- public API ---------------------------------------------------------------------
export const grid = {
  mount(main, route) {
    grid.unmount();
    S.items = []; S.total = 0; S.sel.clear(); S.selectMode = false;
    const content = h('div.content');
    const sentinel = h('div.sentinel.hidden');
    ctl = { route, main, content, sentinel, cells: new Map(), token: Math.random(), loading: false, last: null, offs: [] };
    const bar = buildHeader(route);
    main.replaceChildren(bar, content, sentinel);
    bindEvents(content);
    ctl.io = new IntersectionObserver((en) => { if (en.some((x) => x.isIntersecting)) loadMore(); }, { root: main, rootMargin: '1400px 0px' });
    ctl.io.observe(sentinel);
    ctl.offs.push(on('albums', () => { if (ctl && (route.album || route.person || route.tagIds)) { drawHeader(route); } }));
    ctl.offs.push(on('people', () => { if (ctl && route.person) drawHeader(route); }));
    ctl.offs.push(on('tags', () => { if (ctl && route.tagIds) drawHeader(route); }));
    ctl.offs.push(on('reload', () => reloadSoftDebounced()));
    document.documentElement.style.setProperty('--rowh', rowhNow() + 'px');
    syncSelection();
    loadFirst();
  },
  unmount() {
    if (!ctl) return;
    ctl.io && ctl.io.disconnect(); ctl.offs.forEach((f) => f()); ctl.token = null; ctl = null;
    S.items = []; S.total = 0; S.sel.clear(); S.selectMode = false;
    document.body.classList.remove('selecting');
    emit('selection');
  },
  reload: () => reloadSoftDebounced(),
  loadMore,
  active: () => !!ctl,
  // server told us an item changed: patch it in place if we show it
  update(item) {
    if (!ctl) return;
    const i = S.items.findIndex((x) => x.id === item.id);
    if (i < 0) return;
    S.items[i] = { ...S.items[i], ...item };
    const el = ctl.cells.get(item.id);
    if (el) fillCell(el, S.items[i]);
    emit('item', S.items[i]);
  },
  // remove items from view immediately (after trash/purge) without waiting for a reload
  drop(ids) {
    if (!ctl) return;
    const s = new Set(ids);
    const n = S.items.length;
    S.items = S.items.filter((i) => !s.has(i.id));
    S.total = Math.max(0, S.total - (n - S.items.length));
    for (const id of ids) S.sel.delete(id);
    render();
  },
};
S.gridApi = grid;
