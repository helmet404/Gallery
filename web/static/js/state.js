// Shared client state + event bus + small persisted preferences.
import { get, qs } from './api.js';

export const S = {
  user: null, ai: false, tools: '', presets: [],
  albums: [], tags: [], people: [], stats: null,
  route: null,
  items: [], total: 0,           // items currently shown in the grid
  sel: new Set(), selectMode: false,
  gridApi: null,                 // set by grid.js (loadMore, reload, ...)
};

const bus = new EventTarget();
export const emit = (type, detail) => bus.dispatchEvent(new CustomEvent(type, { detail }));
export const on = (type, fn) => { const f = (e) => fn(e.detail); bus.addEventListener(type, f); return () => bus.removeEventListener(type, f); };

const PREF_KEY = 'gallery.prefs.v1';
const defaults = { rowh: 220, sort: 'taken', dir: 'desc', ss: null };
let prefsCache;
export function prefs() {
  if (!prefsCache) {
    try { prefsCache = { ...defaults, ...JSON.parse(localStorage.getItem(PREF_KEY) || '{}') }; } catch { prefsCache = { ...defaults }; }
  }
  return prefsCache;
}
export function setPrefs(p) {
  prefsCache = { ...prefs(), ...p };
  try { localStorage.setItem(PREF_KEY, JSON.stringify(prefsCache)); } catch { /* private mode */ }
}

export async function loadAlbums() { try { S.albums = (await get('/api/albums')).albums || []; } catch { /* */ } emit('albums'); }
export async function loadTags() { try { S.tags = (await get('/api/tags')).tags || []; } catch { /* */ } emit('tags'); }
export async function loadPeople() { try { S.people = (await get('/api/people')).people || []; } catch { /* */ } emit('people'); }
export async function loadStats() {
  try {
    const r = await get('/api/stats');
    S.stats = r.stats; S.tools = r.tools; S.presets = r.presets || []; S.aiHealth = r.ai || null;
  } catch { /* */ }
  emit('stats');
}
export const refreshMeta = () => Promise.all([loadAlbums(), loadTags(), loadPeople(), loadStats()]);
export const albumById = (id) => S.albums.find((a) => a.id === Number(id));
export const albumPath = (id) => { const out = []; let a = albumById(id); const seen = new Set(); while (a && !seen.has(a.id)) { seen.add(a.id); out.unshift(a); a = a.parent_id ? albumById(a.parent_id) : null; } return out; };
export function albumTree() { // flat, depth-annotated, alphabetical within parent
  const kids = new Map();
  for (const a of S.albums) { const k = a.parent_id || 0; if (!kids.has(k)) kids.set(k, []); kids.get(k).push(a); }
  for (const l of kids.values()) l.sort((x, y) => x.name.localeCompare(y.name, undefined, { numeric: true }));
  const out = [];
  const walk = (pid, d) => { for (const a of kids.get(pid) || []) { out.push({ ...a, depth: d }); walk(a.id, d + 1); } };
  walk(0, 0);
  // orphans (parent missing) are shown at the root
  const seen = new Set(out.map((a) => a.id));
  for (const a of S.albums) if (!seen.has(a.id)) out.push({ ...a, depth: 0 });
  return out;
}

// ---- route parsing ---------------------------------------------------------------
const VIEWS = {
  all: 'All media', photos: 'Photos', videos: 'Videos', favorites: 'Favorites', live: 'Live Photos', recent: 'Recently added', trash: 'Trash',
};
export function parseRoute(hash) {
  const [path, query = ''] = (hash || '').replace(/^#/, '').split('?');
  const q = new URLSearchParams(query);
  const seg = path.split('/').filter(Boolean).map((s) => { try { return decodeURIComponent(s); } catch { return s; } });
  const [a, b] = seg;
  if (!a) return { kind: 'grid', key: 'all', title: VIEWS.all, params: { view: 'all' } };
  if (VIEWS[a]) return { kind: 'grid', key: a, title: VIEWS[a], params: { view: a } };
  if (a === 'album' && Number(b)) return { kind: 'grid', key: 'album:' + Number(b), album: Number(b), title: 'Album', params: { view: 'all', album: Number(b) } };
  if (a === 'tag' && b) return { kind: 'grid', key: 'tag:' + b, tagIds: b.split(',').map(Number).filter(Boolean), title: 'Tagged', params: { view: 'all', tag: b } };
  if (a === 'person' && Number(b)) return { kind: 'grid', key: 'person:' + Number(b), person: Number(b), title: 'Person', params: { view: 'all', person: Number(b) } };
  if (a === 'search') return { kind: 'grid', key: 'search', search: true, title: 'Search', params: { q: b || '', mode: q.get('mode') || '' } };
  if (['albums', 'tags', 'people', 'settings'].includes(a)) return { kind: 'page', key: a, page: a };
  return { kind: 'grid', key: 'all', title: VIEWS.all, params: { view: 'all' } };
}
export const hashFor = {
  view: (v) => (v === 'all' ? '#/' : '#/' + v),
  album: (id) => '#/album/' + id,
  tag: (ids) => '#/tag/' + [].concat(ids).join(','),
  person: (id) => '#/person/' + id,
  search: (q, mode) => '#/search/' + encodeURIComponent(q) + (mode ? '?mode=' + mode : ''),
};
export { qs };
