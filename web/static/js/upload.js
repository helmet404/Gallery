// Upload manager: drag & drop, file/folder picker, concurrent raw uploads with progress.
import { S, emit } from './state.js';
import { h, icon, ib, clear, toast, fmtBytes, plural } from './ui.js';
import { RAW_EXT } from './api.js';

const EXT = new Set('jpg jpeg jpe png gif webp tif tiff heic heif avif bmp jfif mp4 m4v mov mkv webm avi wmv flv mpg mpeg mts m2ts ts 3gp 3g2 ogv mxf'.split(' ').concat([...RAW_EXT]));
const extOf = (n) => (n.split('.').pop() || '').toLowerCase();
const CONC = 3;

const q = []; // {id, file, name, state, pct, msg, batch, album}
let panel, listEl, barEl, titleEl, active = 0, nextId = 1, collapsed = false, doneNotified = true;
let albumGetter = () => 0;
export const setAlbumContext = (fn) => { albumGetter = fn; };

function ensurePanel() {
  if (panel) return;
  titleEl = h('span.grow', 'Uploads');
  barEl = h('i');
  listEl = h('div.items');
  panel = h('div.upl.hidden',
    h('header', { onclick: () => { collapsed = !collapsed; listEl.classList.toggle('hidden', collapsed); } }, icon('upload'), titleEl,
      h('button.ib', { title: 'Clear finished', onclick: (e) => { e.stopPropagation(); clearDone(); } }, icon('check')),
      h('button.ib', { title: 'Close', onclick: (e) => { e.stopPropagation(); if (active === 0) { panel.classList.add('hidden'); q.length = 0; } else toast('Uploads still running'); } }, icon('x'))),
    h('div.prog', barEl), listEl);
  document.body.append(panel);
}
function clearDone() { for (let i = q.length - 1; i >= 0; i--) if (['done', 'dup', 'err'].includes(q[i].state)) q.splice(i, 1); draw(); if (!q.length) panel.classList.add('hidden'); }

function draw() {
  ensurePanel();
  panel.classList.toggle('hidden', q.length === 0);
  const total = q.reduce((a, x) => a + x.file.size, 0) || 1;
  const sent = q.reduce((a, x) => a + (['done', 'dup', 'err'].includes(x.state) ? x.file.size : x.file.size * x.pct / 100), 0);
  barEl.style.width = (sent / total * 100).toFixed(1) + '%';
  const left = q.filter((x) => x.state === 'queued' || x.state === 'up').length;
  const errs = q.filter((x) => x.state === 'err').length;
  titleEl.textContent = left ? `Uploading ${plural(left, 'file')}…` : errs ? `Done — ${plural(errs, 'file')} failed` : 'Upload complete';
  clear(listEl);
  for (const x of q.slice(-80).reverse()) {
    const st = { queued: 'Waiting', up: `${Math.round(x.pct)}%`, proc: 'Processing…', done: 'Added', dup: 'Already in library', err: x.msg || 'Failed' }[x.state];
    listEl.append(h('div.it.' + (x.state === 'err' ? 'err' : x.state === 'done' ? 'done' : x.state === 'dup' ? 'dup' : 'x'),
      h('div.row', h('span.grow.ellipsis', x.name), h('span.st.small', st), x.state === 'err' && x.retry ? h('button.chip', { onclick: () => { x.state = 'queued'; x.pct = 0; pump(); draw(); } }, 'Retry') : null),
      x.state === 'up' ? h('div.b', h('i', { style: { width: x.pct + '%' } })) : null));
  }
}

export function enqueue(files, { album } = {}) {
  const batch = Math.random().toString(36).slice(2, 12) + Date.now().toString(36);
  const alb = album !== undefined ? album : albumGetter();
  let n = 0, bad = 0;
  for (const f of files) {
    const name = f.name || 'unnamed';
    if (!EXT.has(extOf(name))) { bad++; continue; }
    q.push({ id: nextId++, file: f, name, state: 'queued', pct: 0, batch, album: alb || 0, retry: true });
    n++;
  }
  if (bad) toast(`${plural(bad, 'file')} skipped (unsupported type)`);
  if (n) { doneNotified = false; draw(); pump(); }
}

function pump() {
  while (active < CONC) {
    const x = q.find((i) => i.state === 'queued');
    if (!x) break;
    send(x);
  }
}
function send(x) {
  active++; x.state = 'up'; x.pct = 0; draw();
  const f = x.file;
  // the server stores "wall clock as UTC": shift the file's mtime by the local offset
  const mtime = Math.floor(f.lastModified / 1000) - new Date(f.lastModified).getTimezoneOffset() * 60;
  const params = new URLSearchParams({ name: x.name, batch: x.batch, mtime: String(mtime) });
  if (x.album) params.set('album', x.album);
  const xhr = new XMLHttpRequest();
  xhr.open('PUT', '/api/upload?' + params.toString());
  xhr.upload.onprogress = (e) => { if (e.lengthComputable) { x.pct = e.loaded / e.total * 100; throttleDraw(); } };
  xhr.onload = () => {
    active--;
    let res = null; try { res = JSON.parse(xhr.responseText); } catch { /* */ }
    if (xhr.status === 401) { x.state = 'err'; x.msg = 'Signed out'; location.reload(); }
    else if (xhr.status >= 200 && xhr.status < 300 && res && res.files && res.files[0]) {
      const r = res.files[0];
      if (r.status === 'duplicate') { x.state = 'dup'; } else if (r.status === 'error') { x.state = 'err'; x.msg = r.error || 'Failed'; x.retry = false; } else x.state = 'done';
    } else { x.state = 'err'; x.msg = (res && res.error) || `HTTP ${xhr.status}`; x.retry = xhr.status !== 413 && xhr.status !== 400; }
    x.pct = 100; finish();
  };
  xhr.onerror = () => { active--; x.state = 'err'; x.msg = 'Network error'; finish(); };
  xhr.onabort = () => { active--; x.state = 'err'; x.msg = 'Cancelled'; finish(); };
  xhr.send(f);
}
let drawT = 0;
function throttleDraw() { const n = Date.now(); if (n - drawT > 150) { drawT = n; draw(); } }
function finish() {
  draw(); pump();
  emit('changed');
  if (active === 0 && !q.some((x) => x.state === 'queued') && !doneNotified) {
    doneNotified = true;
    const ok = q.filter((x) => x.state === 'done').length, dup = q.filter((x) => x.state === 'dup').length, bad = q.filter((x) => x.state === 'err').length;
    toast(`Uploaded ${plural(ok, 'file')}${dup ? `, ${dup} already existed` : ''}${bad ? `, ${bad} failed` : ''}`, { error: !!bad && !ok });
    emit('uploaded');
  }
}

// ---- pickers & drag/drop ----------------------------------------------------------------
export function openFilePicker({ folder = false } = {}) {
  const inp = h('input', { type: 'file', multiple: true, accept: 'image/*,video/*,.heic,.heif,.mkv,.mov,.tif,.tiff,.webm,.avi,' + [...RAW_EXT].map((e) => '.' + e).join(','), style: { display: 'none' } });
  if (folder) inp.webkitdirectory = true;
  inp.addEventListener('change', () => { enqueue([...inp.files]); inp.remove(); });
  document.body.append(inp); inp.click();
}
async function filesFromEntries(items) {
  const out = [];
  // DataTransferItems are only valid while the drop event is being dispatched: take every entry and file
  // synchronously, *before* the first await, or only the first dropped item survives.
  const picked = items.map((it) => ({ entry: it.webkitGetAsEntry ? it.webkitGetAsEntry() : null, file: it.kind === 'file' && it.getAsFile ? it.getAsFile() : null }));
  const walk = async (entry) => {
    if (entry.isFile) await new Promise((res) => entry.file((f) => { out.push(f); res(); }, res));
    else if (entry.isDirectory) {
      const r = entry.createReader();
      for (;;) { const batch = await new Promise((res) => r.readEntries(res, () => res([]))); if (!batch.length) break; for (const e of batch) await walk(e); }
    }
  };
  for (const { entry, file } of picked) { if (entry) await walk(entry); else if (file) out.push(file); }
  return out;
}
export function initDragDrop() {
  let depth = 0, ovl = null;
  const has = (e) => e.dataTransfer && [...(e.dataTransfer.types || [])].includes('Files');
  window.addEventListener('dragenter', (e) => { if (!has(e)) return; depth++; if (!ovl) { ovl = h('div.drop', 'Drop to upload'); document.body.append(ovl); } });
  window.addEventListener('dragleave', (e) => { if (!has(e)) return; depth = Math.max(0, depth - 1); if (!depth && ovl) { ovl.remove(); ovl = null; } });
  window.addEventListener('dragover', (e) => { if (has(e)) e.preventDefault(); });
  window.addEventListener('drop', async (e) => {
    if (!has(e)) return; e.preventDefault(); depth = 0; if (ovl) { ovl.remove(); ovl = null; }
    const items = [...e.dataTransfer.items], plain = [...e.dataTransfer.files];
    const walked = items.some((i) => i.webkitGetAsEntry) ? await filesFromEntries(items) : [];
    enqueue(walked.length ? walked : plain);
  });
  window.addEventListener('paste', (e) => { const fs = [...(e.clipboardData?.files || [])]; if (fs.length && !/input|textarea/i.test(e.target.tagName)) enqueue(fs); });
  window.addEventListener('beforeunload', (e) => { if (active > 0) { e.preventDefault(); e.returnValue = ''; } });
}
