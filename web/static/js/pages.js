// Non-grid pages: albums, tags, people, settings; plus the login screen.
import { get, post, patch, del, thumbUrl, faceUrl } from './api.js';
import { S, emit, on, albumTree, albumById, hashFor, loadAlbums, loadTags, loadPeople, loadStats, refreshMeta } from './state.js';
import { h, icon, ib, clear, toast, toastError, dialog, confirmDlg, promptDlg, fmtBytes, fmtDate, plural, menu } from './ui.js';
import { createAlbum } from './actions.js';

// ---- albums ----------------------------------------------------------------------
export function albumsPage(main) {
  const wrap = h('div'); const cards = h('div.cards');
  const draw = () => {
    clear(cards);
    cards.append(h('div.card.add', { onclick: async () => { const id = await createAlbum(); if (id) location.hash = hashFor.album(id); } }, h('div.cv', h('div.col', { style: { alignItems: 'center' } }, icon('plus'), h('span', 'New album')))));
    for (const a of albumTree().filter((x) => !x.parent_id || !albumById(x.parent_id))) cards.append(albumCard(a));
    const subs = albumTree().filter((x) => x.parent_id && albumById(x.parent_id));
    if (!S.albums.length) cards.append(h('p.muted', { style: { gridColumn: '1/-1' } }, 'Albums let you group photos and videos — create one, then add items from the library.'));
    wrap._subs = subs;
  };
  const albumCard = (a) => {
    const kids = S.albums.filter((x) => x.parent_id === a.id).length;
    return h('div.card', { onclick: () => { location.hash = hashFor.album(a.id); } },
      h('div.cv', { style: a.cover_id ? { backgroundImage: `url(/media/${a.cover_id}/thumb)` } : {} }, a.cover_id ? null : icon('folder')),
      h('div.ct', h('b.ellipsis', a.name), h('span.muted.small', plural(a.count, 'item') + (kids ? ` · ${plural(kids, 'sub-album')}` : ''))));
  };
  wrap.append(h('div.bar', h('h2', 'Albums'), h('span.sub', plural(S.albums.length, 'album'))), cards);
  main.replaceChildren(wrap); draw();
  document.title = 'Albums · Gallery';
  return on('albums', draw);
}

// ---- tags -------------------------------------------------------------------------
export function tagsPage(main) {
  const list = h('div', { style: { padding: '0 16px 30px', display: 'flex', flexWrap: 'wrap', gap: '8px' } });
  const sel = new Set();
  const filter = h('input', { type: 'search', placeholder: 'Filter tags…', style: { maxWidth: '260px' } });
  const openBtn = h('button.btn.pri.hidden', { onclick: () => { location.hash = hashFor.tag([...sel]); } }, icon('search'), 'Show items with all selected');
  const draw = () => {
    clear(list); const f = filter.value.trim().toLowerCase();
    const tags = S.tags.filter((t) => !f || t.name.toLowerCase().includes(f)).sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
    if (!tags.length) list.append(h('p.muted', S.tags.length ? 'No matching tags.' : 'No tags yet. Add tags from the info panel or the selection bar — or let the AI service suggest them.'));
    for (const t of tags) {
      const chip = h('span.chip' + (t.ai_count === t.count ? '.ai' : ''), { style: { cursor: 'pointer', padding: '6px 12px', fontSize: '14px', borderColor: sel.has(t.id) ? 'var(--acc)' : '' } },
        h('span', { onclick: () => { sel.has(t.id) ? sel.delete(t.id) : sel.add(t.id); openBtn.classList.toggle('hidden', !sel.size); draw(); } }, t.name), h('span.muted.small', t.count),
        h('button', { title: 'Tag options', onclick: function (e) { e.stopPropagation(); menu(this, [
          { label: 'Open', icon: 'search', onClick: () => { location.hash = hashFor.tag(t.id); } },
          { label: 'Rename', icon: 'edit', onClick: async () => { const n = await promptDlg('Rename tag', 'Name', t.name); if (n && n !== t.name) { try { await patch(`/api/tags/${t.id}`, { name: n }); await loadTags(); } catch (er) { toastError(er); } } } },
          { label: 'Delete tag', icon: 'trash', danger: true, onClick: async () => { if (await confirmDlg('Delete tag?', `“${t.name}” will be removed from ${plural(t.count, 'item')}.`, 'Delete', true)) { try { await del(`/api/tags/${t.id}`); await loadTags(); } catch (er) { toastError(er); } } } },
        ], { align: 'right' }); } }, icon('more')));
      list.append(chip);
    }
  };
  filter.addEventListener('input', draw);
  main.replaceChildren(h('div.bar', h('h2', 'Tags'), h('span.sub', plural(S.tags.length, 'tag')), h('span.grow'), filter, openBtn), list);
  document.title = 'Tags · Gallery'; draw();
  return on('tags', draw);
}

// ---- people -----------------------------------------------------------------------
export async function renamePerson(p) {
  const n = await promptDlg('Name this person', 'Name', p.name || '');
  if (n === null) return;
  try { await patch(`/api/people/${p.id}`, { name: n }); await loadPeople(); } catch (e) { toastError(e); }
}
export function peoplePage(main) {
  const cards = h('div.cards'); let mergeFrom = null;
  const draw = () => {
    clear(cards);
    if (!S.people.length) cards.append(h('p.muted', { style: { gridColumn: '1/-1' } }, S.ai ? 'No faces found yet. Faces are detected automatically after upload by the AI service.' : 'People grouping needs the AI service (set GALLERY_AI_URL).'));
    for (const p of S.people) {
      cards.append(h('div.card.person', { style: mergeFrom === p.id ? { borderColor: 'var(--warn)' } : {}, onclick: async () => {
        if (mergeFrom && mergeFrom !== p.id) {
          const from = S.people.find((x) => x.id === mergeFrom);
          if (await confirmDlg('Merge people?', `Combine “${from.name || 'Unnamed'}” into “${p.name || 'Unnamed'}”? They will be treated as the same person.`, 'Merge')) {
            try { await post(`/api/people/${mergeFrom}/merge`, { into: p.id }); toast('Merged'); } catch (e) { toastError(e); }
          }
          mergeFrom = null; await loadPeople(); return;
        }
        location.hash = hashFor.person(p.id);
      } },
        h('div.cv', { style: p.cover_face_id ? { backgroundImage: `url(${faceUrl(p.cover_face_id)})` } : {} }, p.cover_face_id ? null : icon('user')),
        h('div.ct', h('div.row', h('b.grow.ellipsis', p.name || 'Unnamed'), h('button.ib', { style: { width: '28px', height: '28px' }, title: 'Options', onclick: function (e) { e.stopPropagation(); menu(this, [
          { label: 'Rename', icon: 'edit', onClick: () => renamePerson(p) },
          { label: 'Merge into another person…', icon: 'merge', onClick: () => { mergeFrom = p.id; toast('Now click the person to merge into'); draw(); } },
          { label: 'Hide this person', icon: 'eye', danger: true, onClick: async () => { if (await confirmDlg('Hide person?', 'Their faces will no longer be grouped. Photos are not deleted.', 'Hide', true)) { try { await del(`/api/people/${p.id}`); await loadPeople(); } catch (er) { toastError(er); } } } }], { align: 'right' }); } }, icon('more'))),
          h('span.muted.small', plural(p.count, 'photo')))));
    }
  };
  main.replaceChildren(h('div.bar', h('h2', 'People'), h('span.sub', plural(S.people.length, 'person'))), cards);
  document.title = 'People · Gallery'; draw();
  return on('people', draw);
}

// ---- settings ---------------------------------------------------------------------
export function settingsPage(main) {
  const box = h('div.page');
  main.replaceChildren(h('div.bar', h('h2', 'Settings & status')), box);
  document.title = 'Settings · Gallery';
  let stop = false;
  const draw = async () => {
    await loadStats();
    let jobs = []; try { jobs = (await get('/api/jobs')).jobs || []; } catch { /* */ }
    if (stop) return;
    const s = S.stats || {};
    const kv = (k, v) => h('div', h('b', v), h('span', k));
    const ai = S.aiHealth;
    clear(box);
    box.append(
      h('section', h('h3', 'Library'), h('div.kv', kv('Photos', s.Photos ?? 0), kv('Videos', s.Videos ?? 0), kv('Albums', s.Albums ?? 0), kv('Tags', s.Tags ?? 0), kv('People', s.People ?? 0), kv('In trash', s.Trashed ?? 0), kv('Storage used', fmtBytes(s.Bytes || 0)))),
      h('section', h('h3', 'Processing'), h('div.kv', kv('Queued', s.JobsQueued ?? 0), kv('Running', s.JobsRunning ?? 0), kv('Failed', s.JobsFailed ?? 0)),
        h('p.small.muted', { style: { marginBottom: 0 } }, `Tools: ${S.tools || 'unknown'}`),
        h('p.small.muted', { style: { margin: 0 } }, S.ai ? `AI service: ${ai ? (ai.status === 'ok' ? `online (${ai.backend}, faces ${ai.faces ? 'on' : 'off'}, OCR ${ai.ocr ? 'on' : 'off'})` : ai.status + (ai.error ? ' — ' + ai.error : '')) : 'unknown'}` : 'AI service: not configured'),
        jobs.length ? h('table.t', { style: { marginTop: '10px' } }, h('tr', h('th', 'Job'), h('th', 'Item'), h('th', 'Status')), jobs.slice(0, 15).map((j) => h('tr', h('td', j.type), h('td', '#' + j.media_id), h('td', j.status + (j.error ? ` — ${j.error}` : ''))))) : null,
        S.user && S.user.is_admin ? h('div.row', { style: { marginTop: '10px' } }, h('button.btn.sm', { onclick: async () => { try { const r = await post('/api/admin/reindex'); toast(`Queued ${r.queued} items for re-analysis`); } catch (e) { toastError(e); } } }, icon('sparkle'), 'Re-run AI on everything')) : null),
      accountSection(), S.user && S.user.is_admin ? await usersSection() : null);
  };
  const accountSection = () => {
    const cur = h('input', { type: 'password', autocomplete: 'current-password', placeholder: 'Current password' }), nw = h('input', { type: 'password', autocomplete: 'new-password', placeholder: 'New password (8+ characters)' });
    return h('section', h('h3', `Account · ${S.user.username}`), h('div.col', { style: { maxWidth: '340px' } }, cur, nw,
      h('button.btn', { onclick: async () => { try { await post('/api/me/password', { current: cur.value, new: nw.value }); toast('Password changed'); cur.value = nw.value = ''; } catch (e) { toastError(e); } } }, 'Change password')));
  };
  const usersSection = async () => {
    let users = []; try { users = (await get('/api/users')).users || []; } catch { return null; }
    const un = h('input', { type: 'text', placeholder: 'Username' }), pw = h('input', { type: 'password', placeholder: 'Password (8+ characters)', autocomplete: 'new-password' }), adm = h('input', { type: 'checkbox' });
    return h('section', h('h3', 'Users'), h('table.t', users.map((u) => h('tr', h('td', u.username), h('td.muted', u.is_admin ? 'admin' : ''), h('td', u.id !== S.user.id ? h('button.chip', { onclick: async () => { if (await confirmDlg('Delete user?', `Remove ${u.username}? Their uploads stay in the shared library.`, 'Delete', true)) { try { await del(`/api/users/${u.id}`); draw(); } catch (e) { toastError(e); } } } }, 'Delete') : '')))),
      h('div.row', { style: { marginTop: '10px', flexWrap: 'wrap' } }, un, pw, h('label.chk', adm, 'Admin'),
        h('button.btn', { onclick: async () => { try { await post('/api/users', { username: un.value, password: pw.value, is_admin: adm.checked }); toast('User created'); draw(); } catch (e) { toastError(e); } } }, 'Add user')));
  };
  draw();
  const off = on('changed', () => { /* keep static */ });
  return () => { stop = true; off(); };
}

// ---- login --------------------------------------------------------------------------
export async function loginScreen(onOk) {
  // A brand-new library has no users yet: ask for the first account instead of a login.
  let needed = false;
  try { needed = !!(await get('/api/setup', { quiet401: true })).needed; } catch { /* fall through to the normal login */ }
  const app = document.getElementById('app'); clear(app);
  const err = h('div.err');
  const u = h('input', { type: 'text', autocomplete: 'username', placeholder: 'Username', autofocus: true });
  const p = h('input', { type: 'password', autocomplete: needed ? 'new-password' : 'current-password', placeholder: needed ? 'Password (at least 8 characters)' : 'Password' });
  const p2 = needed ? h('input', { type: 'password', autocomplete: 'new-password', placeholder: 'Repeat password' }) : null;
  const btn = h('button.btn.pri', { type: 'submit', style: { justifyContent: 'center' } }, needed ? 'Create account' : 'Sign in');
  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault(); err.textContent = '';
    if (needed) {
      if (p.value.length < 8) { err.textContent = 'The password must be at least 8 characters'; return; }
      if (p.value !== p2.value) { err.textContent = 'The two passwords do not match'; p2.select(); return; }
    }
    btn.disabled = true;
    try {
      if (needed) await post('/api/setup', { username: u.value, password: p.value }, { quiet401: true });
      else await post('/api/login', { username: u.value, password: p.value }, { quiet401: true });
      onOk();
    } catch (ex) { err.textContent = !needed && ex.status === 401 ? 'Wrong username or password' : ex.message; btn.disabled = false; p.select(); }
  } }, h('h1', icon('image'), 'Gallery'),
  needed ? h('p.muted', { style: { margin: 0 } }, 'Welcome! Create the first account. It will be the administrator.') : null,
  u, p, p2, err, btn);
  app.append(h('div.login', form));
}
