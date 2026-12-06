// App shell: boot, auth, sidebar, header, router, selection bar, live updates.
import { get, post, connectEvents, onUnauth, thumbUrl, faceUrl } from './api.js';
import { S, on, emit, parseRoute, hashFor, albumTree, loadAlbums, loadTags, loadPeople, loadStats, refreshMeta, albumById } from './state.js';
import { h, icon, ib, clear, menu, toast, toastError, plural, debounce, $, confirmDlg } from './ui.js';
import { grid, selectedIds, clearSelection, selectAll, syncSelection } from './grid.js';
import { closeLightbox, lightboxOpen } from './lightbox.js';
import { startSlideshow } from './slideshow.js';
import { openFilePicker, initDragDrop, setAlbumContext } from './upload.js';
import { albumsPage, tagsPage, peoplePage, settingsPage, loginScreen } from './pages.js';
import { openEditor, batchEditDialog } from './editor.js';
import * as A from './actions.js';

let shell = {}, pageCleanup = null, stopEvents = null, booted = false;

// ---- boot -----------------------------------------------------------------------------
async function boot() {
  document.documentElement.classList.add('auto');
  try {
    const me = await get('/api/me', { quiet401: true });
    S.user = me.user; S.ai = !!me.ai;
  } catch { return loginScreen(boot); }
  buildShell();
  await refreshMeta();
  A.ensureTagList();
  initDragDrop();
  setAlbumContext(() => (S.route && S.route.album) || 0);
  if (stopEvents) stopEvents();
  stopEvents = connectEvents(onServerEvent);
  if (!booted) { window.addEventListener('hashchange', route); window.addEventListener('keydown', onGlobalKey); booted = true; }
  route();
}
onUnauth(() => { if (stopEvents) { stopEvents(); stopEvents = null; } if (!document.querySelector('.login')) { grid.unmount(); loginScreen(boot); } });

// ---- layout ---------------------------------------------------------------------------
function buildShell() {
  const app = document.getElementById('app'); clear(app);
  const searchInp = h('input', { type: 'search', placeholder: 'Search photos, tags, text in images…', 'aria-label': 'Search', autocomplete: 'off' });
  const modeSel = h('select', { title: 'Search mode', class: S.ai ? '' : 'hidden' }, [['', 'Smart'], ['text', 'Text only'], ['semantic', 'AI only']].map(([v, l]) => h('option', { value: v }, l)));
  const go = (replace) => {
    const q = searchInp.value.trim();
    if (!q) { if (S.route && S.route.search) location.hash = '#/'; return; }
    const target = hashFor.search(q, modeSel.value);
    if (replace && S.route && S.route.search) history.replaceState(null, '', target), route(); else location.hash = target;
  };
  const live = debounce(() => go(true), 450);
  searchInp.addEventListener('input', live);
  searchInp.addEventListener('keydown', (e) => { if (e.key === 'Enter') { live.cancel(); go(false); } if (e.key === 'Escape') searchInp.blur(); });
  modeSel.addEventListener('change', () => go(true));
  const userBtn = ib('user', 'Account', function () { menu(this, [
    { label: S.user.username, icon: 'user', onClick: () => { location.hash = '#/settings'; } },
    { label: 'Settings & status', icon: 'settings', onClick: () => { location.hash = '#/settings'; } },
    'hr', { label: 'Sign out', icon: 'logout', onClick: async () => { try { await post('/api/logout'); } catch { /* */ } location.hash = '#/'; location.reload(); } }], { align: 'right' }); });
  const head = h('header.head',
    ib('menu', 'Menu', () => document.body.classList.toggle('nav-open'), 'menu-btn'),
    h('a.brand', { href: '#/' }, icon('image'), h('span', 'Gallery')),
    h('form.search', { onsubmit: (e) => { e.preventDefault(); live.cancel(); go(false); } }, icon('search'), searchInp, modeSel),
    h('span.grow'),
    h('button.btn.pri', { onclick: () => openFilePicker() }, icon('upload'), h('span.up-l', 'Upload')),
    ib('folder', 'Upload a folder', () => openFilePicker({ folder: true })), userBtn);
  const side = h('nav.side'); const main = h('main.main#main');
  const selbar = h('div.selbar.hidden');
  app.append(h('div.shell', head, side, main), selbar);
  Object.assign(shell, { head, side, main, selbar, searchInp, modeSel });
  side.addEventListener('click', (e) => { if (e.target.closest('a')) document.body.classList.remove('nav-open'); });
  main.addEventListener('scroll', () => {}, { passive: true });
  on('albums', drawSide); on('tags', drawSide); on('people', drawSide); on('stats', drawSide); on('selection', drawSelbar);
  on('changed', () => { grid.reload(); refreshMetaSoon(); });
  on('tags', A.ensureTagList);
  document.addEventListener('click', (e) => { if (document.body.classList.contains('nav-open') && !e.target.closest('.side,.menu-btn')) document.body.classList.remove('nav-open'); });
}
const refreshMetaSoon = debounce(() => { loadAlbums(); loadStats(); loadTags(); loadPeople(); }, 700);

function drawSide() {
  const { side } = shell; if (!side) return;
  const key = S.route ? S.route.key : '';
  const st = S.stats || {};
  const nav = (href, ic, label, k, count, depth) => h('a.nav' + (key === k ? '.on' : '') + (depth != null ? '.sub' : ''), { href, style: depth != null ? { '--d': depth } : {} }, icon(ic), h('span.ellipsis', label), count != null && count !== '' ? h('span.n', count) : null);
  clear(side);
  side.append(
    nav('#/', 'image', 'All media', 'all', (st.Photos || 0) + (st.Videos || 0) || ''),
    nav('#/photos', 'photo', 'Photos', 'photos', st.Photos || ''), nav('#/videos', 'video', 'Videos', 'videos', st.Videos || ''),
    nav('#/favorites', 'heart', 'Favorites', 'favorites'), nav('#/live', 'live', 'Live Photos', 'live'), nav('#/recent', 'clock', 'Recently added', 'recent'),
    h('h4', 'Albums', h('button', { title: 'New album', onclick: async () => { const id = await A.createAlbum(); if (id) location.hash = hashFor.album(id); } }, icon('plus'))),
    nav('#/albums', 'folder', 'All albums', 'albums', S.albums.length || ''),
    ...albumTree().slice(0, 40).map((a) => nav(hashFor.album(a.id), 'folder', a.name, 'album:' + a.id, a.count, Math.min(a.depth, 4))),
    h('h4', 'Tags'), nav('#/tags', 'tag', 'All tags', 'tags', S.tags.length || ''),
    ...[...S.tags].sort((a, b) => b.count - a.count).slice(0, 8).map((t) => nav(hashFor.tag(t.id), 'tag', t.name, 'tag:' + t.id, t.count)),
    S.people.length ? h('h4', 'People') : null,
    S.people.length ? h('div.people-row', S.people.slice(0, 12).map((p) => h('img', { src: p.cover_face_id ? faceUrl(p.cover_face_id) : '', title: p.name || 'Unnamed', alt: p.name || 'person', onclick: () => { location.hash = hashFor.person(p.id); document.body.classList.remove('nav-open'); } }))) : null,
    S.people.length ? nav('#/people', 'users', 'All people', 'people', S.people.length) : null,
    h('h4', 'System'), nav('#/trash', 'trash', 'Trash', 'trash', st.Trashed || ''), nav('#/settings', 'settings', 'Settings', 'settings'));
}

// ---- routing --------------------------------------------------------------------------
function route() {
  if (!shell.main) return;
  if (lightboxOpen()) closeLightbox();
  const r = parseRoute(location.hash); S.route = r;
  if (pageCleanup) { pageCleanup(); pageCleanup = null; }
  grid.unmount();
  document.body.classList.remove('nav-open');
  if (shell.searchInp && !r.search && document.activeElement !== shell.searchInp) shell.searchInp.value = '';
  if (r.search && document.activeElement !== shell.searchInp) { shell.searchInp.value = r.params.q; shell.modeSel.value = r.params.mode || ''; }
  const main = shell.main;
  if (r.kind === 'grid') grid.mount(main, r);
  else pageCleanup = ({ albums: albumsPage, tags: tagsPage, people: peoplePage, settings: settingsPage }[r.page])(main);
  main.scrollTop = 0;
  drawSide(); drawSelbar();
}

// ---- selection bar ---------------------------------------------------------------------
function drawSelbar() {
  const bar = shell.selbar; if (!bar) return;
  const n = S.sel.size;
  bar.classList.toggle('hidden', n === 0);
  if (!n) return;
  const ids = selectedIds(); const items = S.items.filter((i) => S.sel.has(i.id));
  const inTrash = S.route && S.route.key === 'trash'; const alb = S.route && S.route.album;
  const allFav = items.length && items.every((i) => i.fav);
  clear(bar);
  const b = (ic, t, f) => ib(ic, t, f);
  bar.append(b('x', 'Clear selection (Esc)', clearSelection), h('span.cnt', `${n} selected`),
    h('button.btn.sm', { style: { background: '#fff2', borderColor: 'transparent', color: '#fff' }, onclick: () => (S.sel.size >= S.items.length && S.items.length >= S.total ? clearSelection() : selectAll()) }, S.sel.size >= S.items.length && S.items.length >= S.total ? 'Select none' : 'Select all'), h('span.sep'));
  if (inTrash) {
    bar.append(b('restore', 'Restore', async () => { await A.restoreItems(ids); grid.drop(ids); }), b('trash', 'Delete forever', async () => { if (await A.purgeItems(ids)) grid.drop(ids); }));
    return;
  }
  bar.append(
    b('heart', allFav ? 'Remove from favorites' : 'Add to favorites', () => A.favoriteItems(ids, !allFav)),
    b('folder', 'Add to album', () => A.addToAlbumDialog(ids)),
    alb ? b('move', 'Move to another album', () => A.moveToAlbumDialog(ids, alb)) : null,
    b('tag', 'Tags', () => A.tagDialog(ids)),
    b('sliders', n === 1 ? 'Edit photo/video' : 'Batch edit', () => (n === 1 ? (items[0] ? openEditor(items[0]) : null) : batchEditDialog(ids, items))),
    b('edit', 'Edit details', () => A.metadataDialog(ids)),
    b('copy', 'Duplicate', () => A.duplicateItems(ids)),
    b('slide', 'Slideshow', () => startSlideshow(items.length ? items : S.items.filter((i) => S.sel.has(i.id)))),
    b('download', 'Download', () => A.downloadDialog(ids)),
    ib('more', 'More', function () { menu(this, [
      alb ? { label: 'Remove from this album', icon: 'x', onClick: async () => { await A.removeFromAlbum(ids, alb); grid.drop(ids); } } : null,
      alb && n === 1 ? { label: 'Use as album cover', icon: 'image', onClick: () => A.setAlbumCover(alb, ids[0]) } : null,
      S.ai ? { label: 'Run AI analysis again', icon: 'sparkle', onClick: () => A.aiAnalyse(ids) } : null,
      { label: 'Reprocess files', icon: 'restore', onClick: () => A.reprocess(ids) }], { align: 'right' }); }),
    h('span.sep'), b('trash', 'Move to trash', async () => { await A.trashItems(ids); grid.drop(ids); }));
}

// ---- server events ---------------------------------------------------------------------
function onServerEvent(type, d) {
  switch (type) {
    case 'media.updated': grid.update(d); break;
    case 'media.new': case 'media.trashed': case 'purged': case 'batch': emit('changed-remote'); grid.reload(); refreshMetaSoon(); break;
    case 'media.ai': grid.reload(); loadTags(); loadPeople(); break;
    case 'albums': loadAlbums(); grid.reload(); break;
    case 'tags': loadTags(); break;
    case 'job': emit('job', d); if (d.status === 'done' || d.status === 'failed') refreshMetaSoon(); break;
    case 'hello': grid.reload(); refreshMetaSoon(); break;
    default: break;
  }
}

// ---- global keys -----------------------------------------------------------------------
function onGlobalKey(e) {
  if (document.querySelector('.lb,.ed,.ss,.scrim')) return;
  const t = e.target; const typing = t && /input|textarea|select/i.test(t.tagName);
  if (e.key === '/' && !typing) { e.preventDefault(); shell.searchInp.focus(); return; }
  if (typing) return;
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a' && grid.active()) { e.preventDefault(); selectAll(); }
  else if (e.key === 'Escape' && (S.sel.size || S.selectMode)) clearSelection();
  else if ((e.key === 'Delete') && S.sel.size) { const ids = selectedIds(); (S.route.key === 'trash' ? A.purgeItems(ids).then((ok) => ok && grid.drop(ids)) : A.trashItems(ids).then(() => grid.drop(ids))); }
}

boot();
