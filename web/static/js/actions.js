// Operations on sets of media items: batch actions and the dialogs they need.
import { post, patch, del, get, put, qs } from './api.js';
import { S, emit, albumTree, albumById, loadAlbums, loadTags, refreshMeta } from './state.js';
import { h, icon, dialog, confirmDlg, promptDlg, toast, toastError, plural, fromLocalInput, toLocalInput, clear } from './ui.js';

const changed = () => emit('changed');

export async function batch(action, ids, extra = {}) {
  const r = await post('/api/batch', { ids, action, ...extra });
  changed();
  return r;
}

export async function trashItems(ids) {
  if (!ids.length) return;
  try {
    await batch('delete', ids);
    toast(`${plural(ids.length, 'item')} moved to trash`, { action: { label: 'Undo', fn: () => restoreItems(ids, true) } });
  } catch (e) { toastError(e); }
}
export async function restoreItems(ids, quiet) {
  try { await batch('restore', ids); if (!quiet) toast(`${plural(ids.length, 'item')} restored`); else toast('Restored'); } catch (e) { toastError(e); }
}
export async function purgeItems(ids) {
  if (!(await confirmDlg('Delete permanently?', `${plural(ids.length, 'item')} will be deleted for good. This cannot be undone.`, 'Delete forever', true))) return false;
  try { await batch('purge', ids); toast('Deleted permanently'); return true; } catch (e) { toastError(e); return false; }
}
export async function emptyTrash() {
  if (!(await confirmDlg('Empty trash?', 'Everything in the trash will be deleted for good.', 'Empty trash', true))) return;
  try { const r = await post('/api/trash/empty'); changed(); toast(`Deleted ${plural(r.affected, 'item')}`); } catch (e) { toastError(e); }
}
export async function favoriteItems(ids, value) {
  try { await batch('favorite', ids, { value }); } catch (e) { toastError(e); }
}
export async function duplicateItems(ids) {
  try { const r = await batch('duplicate', ids); toast(`Duplicated ${plural(r.affected, 'item')}`); return r.ids; } catch (e) { toastError(e); }
}
export async function removeFromAlbum(ids, albumId) {
  try { await batch('remove_from_album', ids, { album_id: albumId }); toast(`Removed from album`); } catch (e) { toastError(e); }
}
export async function aiAnalyse(ids) {
  try { await batch('ai', ids); toast(`Queued AI analysis for ${plural(ids.length, 'item')}`); } catch (e) { toastError(e); }
}
export async function reprocess(ids) {
  try { await batch('reprocess', ids); toast(`Reprocessing ${plural(ids.length, 'item')}`); } catch (e) { toastError(e); }
}

// ---- album picker ------------------------------------------------------------------
export function pickAlbum({ title = 'Choose album', exclude = [], allowNone = false, noneLabel = 'Top level', okLabel = 'Choose' } = {}) {
  return new Promise((res) => {
    let chosen = null, done = false;
    const filter = h('input', { type: 'search', placeholder: 'Filter albums…' });
    const list = h('div.list');
    const draw = () => {
      clear(list);
      const f = filter.value.trim().toLowerCase();
      if (allowNone && !f) list.append(h('div.li' + (chosen === 0 ? '.on' : ''), { onclick: () => { chosen = 0; draw(); } }, icon('folder'), noneLabel));
      for (const a of albumTree()) {
        if (exclude.includes(a.id)) continue;
        if (f && !a.name.toLowerCase().includes(f)) continue;
        list.append(h('div.li' + (chosen === a.id ? '.on' : ''), { style: { paddingLeft: 12 + (f ? 0 : a.depth * 16) + 'px' }, ondblclick: () => ok.click(), onclick: () => { chosen = a.id; draw(); } },
          icon('folder'), h('span.grow.ellipsis', a.name), h('span.muted.small', a.count)));
      }
      if (!list.children.length) list.append(h('div.li.muted', 'No albums yet'));
    };
    filter.addEventListener('input', draw);
    const newBtn = h('button.btn.sm', { onclick: async () => {
      const name = await promptDlg('New album', 'Name', filter.value.trim(), { ok: 'Create' });
      if (!name) return;
      try { const r = await post('/api/albums', { name }); await loadAlbums(); chosen = r.id; filter.value = ''; draw(); } catch (e) { toastError(e); }
    } }, icon('plus'), 'New album');
    draw();
    const d = dialog({ title, body: [h('div.row', filter, newBtn), list],
      actions: [{ label: 'Cancel', onClick: () => { done = true; res(null); } }, { label: okLabel, primary: true, keepOpen: true, onClick: (close) => { if (chosen === null) return false; done = true; res(chosen); close(); return false; } }],
      onClose: () => { if (!done) res(null); } });
    const ok = d.el.querySelector('footer .btn.pri');
  });
}
export async function addToAlbumDialog(ids) {
  const a = await pickAlbum({ title: `Add ${plural(ids.length, 'item')} to album`, okLabel: 'Add' });
  if (!a) return;
  try { await batch('add_to_album', ids, { album_id: a }); toast(`Added to “${albumById(a)?.name || 'album'}”`); loadAlbums(); } catch (e) { toastError(e); }
}
export async function moveToAlbumDialog(ids, fromAlbum) {
  const a = await pickAlbum({ title: `Move ${plural(ids.length, 'item')} to album`, exclude: [fromAlbum], okLabel: 'Move' });
  if (!a) return;
  try { await batch('move', ids, { from_album: fromAlbum, to_album: a }); toast(`Moved to “${albumById(a)?.name || 'album'}”`); loadAlbums(); } catch (e) { toastError(e); }
}

// ---- tags ---------------------------------------------------------------------------
export function tagInput(initial = [], { placeholder = 'Add tag…' } = {}) {
  const tags = [...initial];
  const box = h('div.tagbox'), inp = h('input', { type: 'text', placeholder, list: 'tag-suggest', autocomplete: 'off' });
  const draw = () => {
    clear(box);
    for (const t of tags) box.append(h('span.chip', t, h('button', { type: 'button', onclick: () => { tags.splice(tags.indexOf(t), 1); draw(); } }, icon('x'))));
    box.append(inp);
  };
  const commit = () => { for (const raw of inp.value.split(',')) { const t = raw.trim().toLowerCase(); if (t && !tags.includes(t)) tags.push(t); } inp.value = ''; draw(); inp.focus(); };
  inp.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ',') { if (inp.value.trim()) { e.preventDefault(); e.stopPropagation(); commit(); } }
    else if (e.key === 'Backspace' && !inp.value && tags.length) { tags.pop(); draw(); }
  });
  inp.addEventListener('change', () => { if (inp.value.trim()) commit(); });
  box.addEventListener('click', () => inp.focus());
  draw();
  ensureTagList();
  return { el: box, get: () => { if (inp.value.trim()) commit(); return [...tags]; }, input: inp };
}
export function ensureTagList() {
  let dl = document.getElementById('tag-suggest');
  if (!dl) { dl = h('datalist#tag-suggest'); document.body.append(dl); }
  clear(dl);
  for (const t of S.tags) dl.append(h('option', { value: t.name }));
}
export function tagDialog(ids) {
  const add = tagInput([], { placeholder: 'tags to add (comma or Enter)' });
  const rem = tagInput([], { placeholder: 'tags to remove' });
  const common = [...S.tags].sort((a, b) => b.count - a.count).slice(0, 14);
  const sugg = h('div.sugg', common.map((t) => h('span.chip', { onclick: () => { add.input.value = t.name; add.input.dispatchEvent(new Event('change')); } }, t.name)));
  dialog({ title: `Tag ${plural(ids.length, 'item')}`,
    body: [h('label.f', 'Add tags', add.el), common.length ? sugg : null, h('label.f', 'Remove tags', rem.el)],
    actions: [{ label: 'Cancel' }, { label: 'Apply', primary: true, onClick: async () => {
      const a = add.get(), r = rem.get();
      if (!a.length && !r.length) return;
      await batch('tag', ids, { add: a, remove: r }); loadTags(); toast('Tags updated');
    } }] });
}

// ---- metadata -----------------------------------------------------------------------
// ids: array; item: optional single item detail to prefill
export function metadataDialog(ids, item) {
  const single = ids.length === 1 && item;
  const touched = new Set();
  const T = (name, el) => { el.addEventListener('input', () => touched.add(name)); return el; };
  const title = T('title', h('input', { type: 'text', value: single ? item.title || '' : '', placeholder: single ? '' : 'leave blank to keep; use {n} / {nn} / {nnn} to number' }));
  const desc = T('description', h('textarea', { rows: 3, value: single ? item.description || '' : '', placeholder: single ? '' : 'leave blank to keep' }));
  const taken = T('taken', h('input', { type: 'datetime-local', value: single ? toLocalInput(item.taken_at || item.taken) : '' }));
  const shift = { d: h('input', { type: 'number', value: 0, style: { width: '70px' } }), h: h('input', { type: 'number', value: 0, style: { width: '70px' } }), m: h('input', { type: 'number', value: 0, style: { width: '70px' } }) };
  const rating = T('rating', h('select', ...[['', single ? '—' : 'keep'], [0, 'No rating'], [1, '★'], [2, '★★'], [3, '★★★'], [4, '★★★★'], [5, '★★★★★']].map(([v, l]) => h('option', { value: v, selected: single ? String(item.rating || 0) === String(v) : v === '' }, l))));
  const lat = T('gps', h('input', { type: 'number', step: 'any', value: single && item.lat != null ? item.lat : '', placeholder: 'latitude' }));
  const lon = T('gps', h('input', { type: 'number', step: 'any', value: single && item.lon != null ? item.lon : '', placeholder: 'longitude' }));
  const clearGps = h('input', { type: 'checkbox' });
  const body = [
    h('label.f', single ? 'Title' : 'Title (applied to all)', title),
    h('label.f', 'Description', desc),
    h('label.f', 'Date taken' + (single ? '' : ' (set all to…)'), taken),
    single ? null : h('div.f', h('div.small.muted', { style: { marginBottom: '4px' } }, 'Or shift all dates by'), h('div.row', shift.d, 'd', shift.h, 'h', shift.m, 'min')),
    h('label.f', 'Rating', rating),
    h('div.f', h('div.small.muted', { style: { marginBottom: '4px' } }, 'GPS location'), h('div.row', lat, lon)),
    h('label.chk', clearGps, 'Remove GPS location'),
  ];
  dialog({ title: single ? 'Edit details' : `Edit details of ${plural(ids.length, 'item')}`, body, wide: false,
    actions: [{ label: 'Cancel' }, { label: 'Save', primary: true, onClick: async () => {
      const meta = {}; let tpl = '';
      if (touched.has('title')) { if (!single && /\{n+\}/.test(title.value)) tpl = title.value; else meta.title = title.value; }
      if (touched.has('description')) meta.description = desc.value;
      if (touched.has('taken')) { const t = fromLocalInput(taken.value); if (t) meta.taken_at = t; else meta.clear_taken_at = true; }
      const secs = (Number(shift.d?.value) || 0) * 86400 + (Number(shift.h?.value) || 0) * 3600 + (Number(shift.m?.value) || 0) * 60;
      if (secs) meta.shift_seconds = secs;
      if (touched.has('rating') && rating.value !== '') meta.rating = Number(rating.value);
      if (clearGps.checked) meta.clear_gps = true;
      else if (touched.has('gps') && lat.value !== '' && lon.value !== '') meta.lat = Number(lat.value), meta.lon = Number(lon.value);
      if (!Object.keys(meta).length && !tpl) return;
      if (single) await patch(`/api/media/${ids[0]}`, meta);
      else await batch('metadata', ids, { meta, title_template: tpl });
      changed(); toast('Details saved');
    } }] });
}

// ---- download -----------------------------------------------------------------------
export function downloadDialog(ids) {
  const mode = h('select', h('option', { value: '' }, 'Original file, unchanged'), h('option', { value: 'embed' }, 'Original with my edited title / date / GPS written into the file'),
    h('option', { value: 'gps' }, 'Remove GPS location (privacy)'), h('option', { value: 'all' }, 'Remove all metadata (EXIF, GPS, camera…)'));
  dialog({ title: ids.length === 1 ? 'Download' : `Download ${plural(ids.length, 'item')} as .zip`, body: [h('label.f', 'Metadata', mode), h('p.small.muted', { style: { margin: 0 } }, 'Metadata options apply to photos; the stored original is never modified.')],
    actions: [{ label: 'Cancel' }, { label: 'Download', primary: true, onClick: () => {
      const q = {};
      if (mode.value === 'embed') q.embed = 1; else if (mode.value) q.strip = mode.value;
      const url = ids.length === 1 ? `/api/media/${ids[0]}/download${qs(q)}` : `/api/download${qs({ ids: ids.join(','), ...q })}`;
      const a = h('a', { href: url, download: '' }); document.body.append(a); a.click(); a.remove();
    } }] });
}
export function quickDownload(id) {
  const a = h('a', { href: `/media/${id}/original?dl=1`, download: '' }); document.body.append(a); a.click(); a.remove();
}

// ---- albums -------------------------------------------------------------------------
export async function createAlbum(ids = [], parentId = null) {
  const name = await promptDlg('New album', 'Name', '', { ok: 'Create' });
  if (!name) return null;
  try { const r = await post('/api/albums', { name, ids, parent_id: parentId }); await loadAlbums(); toast(`Album “${name}” created`); return r.id; } catch (e) { toastError(e); return null; }
}
export function editAlbumDialog(a) {
  const name = h('input', { type: 'text', value: a.name }), desc = h('textarea', { rows: 3, value: a.description || '' });
  let parent = a.parent_id || 0;
  const pBtn = h('button.btn', { type: 'button', onclick: async () => {
    const kids = new Set(); const walk = (id) => { for (const x of S.albums) if (x.parent_id === id && !kids.has(x.id)) { kids.add(x.id); walk(x.id); } }; walk(a.id);
    const p = await pickAlbum({ title: 'Move album into…', allowNone: true, exclude: [a.id, ...kids], okLabel: 'Move here' });
    if (p === null) return; parent = p; pBtn.lastChild.textContent = parent ? albumById(parent)?.name : 'Top level';
  } }, icon('folder'), h('span', a.parent_id ? albumById(a.parent_id)?.name || 'Top level' : 'Top level'));
  dialog({ title: 'Album settings', body: [h('label.f', 'Name', name), h('label.f', 'Description', desc), h('div.f', h('div.small.muted', { style: { marginBottom: '4px' } }, 'Parent album'), pBtn)],
    actions: [{ label: 'Cancel' }, { label: 'Save', primary: true, onClick: async () => {
      const body = { name: name.value.trim() || a.name, description: desc.value };
      if (parent !== (a.parent_id || 0)) { if (parent) body.parent_id = parent; else body.clear_parent = true; }
      await patch(`/api/albums/${a.id}`, body); await loadAlbums(); changed(); toast('Album updated');
    } }] });
}
export async function deleteAlbum(a) {
  if (!(await confirmDlg('Delete album?', `“${a.name}” will be deleted. The photos and videos in it are kept in your library.`, 'Delete album', true))) return false;
  try { await del(`/api/albums/${a.id}`); await loadAlbums(); toast('Album deleted'); return true; } catch (e) { toastError(e); return false; }
}
export async function setAlbumCover(albumId, mediaId) {
  try { await patch(`/api/albums/${albumId}`, { cover_id: mediaId }); await loadAlbums(); toast('Cover updated'); } catch (e) { toastError(e); }
}
export { put, get };
