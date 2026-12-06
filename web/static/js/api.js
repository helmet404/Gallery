// Thin fetch wrapper + server-sent events.
export class ApiError extends Error {
  constructor(status, message) { super(message); this.status = status; }
}

const listeners = { unauth: [] };
export const onUnauth = (fn) => listeners.unauth.push(fn);

export async function api(method, url, body, opts = {}) {
  const init = { method, headers: {}, credentials: 'same-origin', signal: opts.signal };
  if (body !== undefined && body !== null) {
    init.headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  }
  let res;
  try { res = await fetch(url, init); }
  catch (e) { if (e.name === 'AbortError') throw e; throw new ApiError(0, 'Network error'); }
  if (res.status === 401 && !opts.quiet401) listeners.unauth.forEach((f) => f());
  if (!res.ok) {
    let msg = res.statusText;
    try { const j = await res.json(); msg = j.error || j.message || msg; } catch { /* not json */ }
    throw new ApiError(res.status, msg);
  }
  if (opts.blob) return res.blob();
  if (res.status === 204) return null;
  const ct = res.headers.get('content-type') || '';
  return ct.includes('json') ? res.json() : res.text();
}
export const get = (u, o) => api('GET', u, null, o);
export const post = (u, b, o) => api('POST', u, b ?? {}, o);
export const patch = (u, b, o) => api('PATCH', u, b ?? {}, o);
export const put = (u, b, o) => api('PUT', u, b ?? {}, o);
export const del = (u, o) => api('DELETE', u, null, o);

export const qs = (o) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== null && v !== '') p.set(k, v);
  const s = p.toString();
  return s ? '?' + s : '';
};

// media URLs; ?v= makes them immutable-cacheable (the server bumps v when derived files change)
export const thumbUrl = (it) => `/media/${it.id}/thumb?v=${it.v}`;
export const previewUrl = (it) => `/media/${it.id}/preview?v=${it.v}`;
export const originalUrl = (it) => `/media/${it.id}/original?v=${it.v}`;
export const webUrl = (it) => `/media/${it.id}/web?v=${it.v}`;
export const liveUrl = (it) => `/media/${it.id}/live?v=${it.v}`;
export const filmstripUrl = (it) => `/media/${it.id}/filmstrip?v=${it.v}`;
export const faceUrl = (id) => `/media/face/${id}`;

const EVENTS = ['media.new', 'media.updated', 'media.ai', 'media.trashed', 'purged', 'job', 'batch', 'albums', 'tags'];
export function connectEvents(handler) {
  let es, closed = false;
  const open = () => {
    if (closed) return;
    es = new EventSource('/api/events');
    for (const t of EVENTS) {
      es.addEventListener(t, (e) => { let d = {}; try { d = JSON.parse(e.data); } catch { /* ignore */ } handler(t, d); });
    }
    es.addEventListener('hello', () => handler('hello', {}));
    es.onerror = () => { /* EventSource retries by itself (server sends retry: 3000) */ };
  };
  open();
  return () => { closed = true; es && es.close(); };
}

// camera RAW extensions (kept in step with internal/media/raw.go)
export const RAW_EXT = new Set('dng cr2 cr3 crw nef nrw arw sr2 srf orf rw2 rwl raf pef srw x3f 3fr fff erf mrw kdc dcr iiq mef mos'.split(' '));
