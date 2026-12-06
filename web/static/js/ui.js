// DOM helpers, icons, toasts, dialogs, popup menus, formatting.
const ICONS = {
  image: '<rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="9" cy="9" r="2"/><path d="m21 15-5-5L5 21"/>',
  photo: '<rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="9" cy="9" r="2"/><path d="m21 15-5-5L5 21"/>',
  video: '<rect x="2" y="5" width="14" height="14" rx="3"/><path d="m16 10 6-3v10l-6-3"/>',
  film: '<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M7 3v18M17 3v18M3 8h4M3 12h4M3 16h4M17 8h4M17 12h4M17 16h4"/>',
  heart: '<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7z"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  trash: '<path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6M10 11v6M14 11v6"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  tag: '<path d="M20.6 13.4 13.4 20.6a2 2 0 0 1-2.8 0L3 13V3h10l7.6 7.6a2 2 0 0 1 0 2.8z"/><circle cx="7.5" cy="7.5" r="1.2"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
  users: '<circle cx="9" cy="8" r="3.5"/><path d="M2 20a7 7 0 0 1 14 0M16 4.5a3.5 3.5 0 0 1 0 7M18 20a6 6 0 0 0-3-5.2"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
  upload: '<path d="M12 16V4M7 9l5-5 5 5M4 20h16"/>',
  download: '<path d="M12 4v12M7 11l5 5 5-5M4 20h16"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  x: '<path d="M18 6 6 18M6 6l12 12"/>',
  check: '<path d="m5 12 5 5 9-10"/>',
  chevl: '<path d="m15 18-6-6 6-6"/>', chevr: '<path d="m9 18 6-6-6-6"/>', chevd: '<path d="m6 9 6 6 6-6"/>',
  menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
  more: '<circle cx="5" cy="12" r="1.3"/><circle cx="12" cy="12" r="1.3"/><circle cx="19" cy="12" r="1.3"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.5v.01"/>',
  edit: '<path d="M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16z"/>',
  sliders: '<path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0"/><circle cx="16" cy="6" r="2"/><circle cx="10" cy="12" r="2"/><circle cx="18" cy="18" r="2"/>',
  crop: '<path d="M6 2v14a2 2 0 0 0 2 2h14M2 6h14a2 2 0 0 1 2 2v14"/>',
  rotate: '<path d="M21 12a9 9 0 1 1-3-6.7L21 8M21 3v5h-5"/>',
  flip: '<path d="M12 3v18M8 7 3 12l5 5zM16 7l5 5-5 5z"/>',
  scissors: '<circle cx="6" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M20 4 8.1 15.9M14.5 14.5 20 20M8.1 8.1 12 12"/>',
  play: '<path d="M7 4v16l13-8z"/>', pause: '<path d="M8 5v14M16 5v14"/>',
  slide: '<rect x="2" y="4" width="20" height="13" rx="2"/><path d="M8 21h8M12 17v4M10 8l5 3-5 3z"/>',
  shuffle: '<path d="M16 3h5v5M4 20 21 3M21 16v5h-5M15 15l6 6M4 4l5 5"/>',
  repeat: '<path d="m17 2 4 4-4 4M3 11V9a3 3 0 0 1 3-3h15M7 22l-4-4 4-4M21 13v2a3 3 0 0 1-3 3H3"/>',
  expand: '<path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5"/>',
  zoomin: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5M11 8v6M8 11h6"/>',
  copy: '<rect x="8" y="8" width="13" height="13" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>',
  move: '<path d="M5 9l-3 3 3 3M9 5l3-3 3 3M15 19l-3 3-3-3M19 9l3 3-3 3M2 12h20M12 2v20"/>',
  restore: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8M3 3v5h5"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 0 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 0 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 0 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 0 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/>',
  sparkle: '<path d="M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8zM19 16l.8 2.2L22 19l-2.2.8L19 22l-.8-2.2L16 19l2.2-.8z"/>',
  pin: '<path d="M12 22s7-6.2 7-12a7 7 0 0 0-14 0c0 5.8 7 12 7 12z"/><circle cx="12" cy="10" r="2.5"/>',
  star: '<path d="m12 3 2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1L3.2 9.5l6.1-.9z"/>',
  layers: '<path d="m12 3 9 5-9 5-9-5zM3 13l9 5 9-5"/>',
  live: '<circle cx="12" cy="12" r="3"/><circle cx="12" cy="12" r="7" stroke-dasharray="2 3"/><circle cx="12" cy="12" r="10" />',
  mute: '<path d="M11 5 6 9H2v6h4l5 4zM22 9l-6 6M16 9l6 6"/>',
  vol: '<path d="M11 5 6 9H2v6h4l5 4zM15.5 8.5a5 5 0 0 1 0 7M19 5a10 10 0 0 1 0 14"/>',
  back: '<path d="M19 12H5M11 6l-6 6 6 6"/>',
  face: '<circle cx="12" cy="12" r="9"/><circle cx="9" cy="10" r="1"/><circle cx="15" cy="10" r="1"/><path d="M8.5 15a5 5 0 0 0 7 0"/>',
  merge: '<path d="M6 3v6a6 6 0 0 0 6 6 6 6 0 0 1 6 6M18 3v6a6 6 0 0 1-6 6"/>',
  eye: '<path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',
};
export function icon(name, cls = '') {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  s.setAttribute('viewBox', '0 0 24 24');
  s.setAttribute('class', 'i ' + cls);
  s.innerHTML = ICONS[name] || '';
  return s;
}

// DOM append/prepend/replaceChildren would print the string "null" for null/undefined/false children.
// The UI code builds trees with conditional children, so make those methods skip empty values.
for (const proto of [Element.prototype, DocumentFragment.prototype]) {
  for (const m of ['append', 'prepend', 'replaceChildren']) {
    const orig = proto[m];
    proto[m] = function (...kids) { return orig.apply(this, kids.flat(3).filter((k) => k !== null && k !== undefined && k !== false)); };
  }
}

// h('div.cls#id', {onclick, style:{}, dataset:{}}, ...children)
export function h(tag, attrs, ...kids) {
  let id, cls = [];
  const m = tag.match(/^([a-z0-9]*)((?:[.#][\w-]+)*)$/i);
  const el = document.createElement(m && m[1] ? m[1] : 'div');
  if (m && m[2]) for (const part of m[2].match(/[.#][\w-]+/g)) (part[0] === '#' ? (id = part.slice(1)) : cls.push(part.slice(1)));
  if (id) el.id = id;
  if (cls.length) el.className = cls.join(' ');
  if (attrs && typeof attrs === 'object' && !(attrs instanceof Node) && !Array.isArray(attrs)) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === null || v === false) continue;
      if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2), v);
      else if (k === 'style' && typeof v === 'object') Object.assign(el.style, v);
      else if (k === 'class') el.className += ' ' + v;
      else if (k === 'dataset') Object.assign(el.dataset, v);
      else if (k === 'value' || k === 'checked' || k === 'disabled' || k === 'selected') el[k] = v;
      else el.setAttribute(k, v === true ? '' : v);
    }
  } else if (attrs !== undefined) kids.unshift(attrs);
  add(el, kids);
  return el;
}
function add(el, kids) {
  for (const k of kids.flat(3)) {
    if (k === null || k === undefined || k === false) continue;
    el.append(k instanceof Node ? k : document.createTextNode(String(k)));
  }
}
export const $ = (sel, root = document) => root.querySelector(sel);
export const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];
export const clear = (el) => { while (el.firstChild) el.removeChild(el.firstChild); return el; };
export const ib = (name, title, onclick, cls = '') => h('button.ib' + (cls ? '.' + cls.split(' ').join('.') : ''), { title, 'aria-label': title, onclick }, icon(name));

// ---- formatting ---------------------------------------------------------------
export function fmtBytes(n) {
  if (!n) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB', 'TB']; let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (n >= 100 || i === 0 ? n.toFixed(0) : n.toFixed(1)) + ' ' + u[i];
}
export function fmtDur(s) {
  if (!isFinite(s)) return '';
  s = Math.max(0, Math.round(s));
  const m = Math.floor(s / 60), ss = s % 60;
  if (m >= 60) return `${Math.floor(m / 60)}:${String(m % 60).padStart(2, '0')}:${String(ss).padStart(2, '0')}`;
  return `${m}:${String(ss).padStart(2, '0')}`;
}
const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
// timestamps are "wall clock as UTC" seconds, so format with UTC getters
export function fmtDate(sec, withTime = true) {
  if (!sec) return '';
  const d = new Date(sec * 1000);
  const s = `${DAYS[d.getUTCDay()]} ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()].slice(0, 3)} ${d.getUTCFullYear()}`;
  return withTime ? `${s}, ${String(d.getUTCHours()).padStart(2, '0')}:${String(d.getUTCMinutes()).padStart(2, '0')}` : s;
}
export const monthKey = (sec) => { const d = new Date(sec * 1000); return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`; };
export const monthLabel = (sec) => { const d = new Date(sec * 1000); return `${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`; };
export function toLocalInput(sec) { // seconds -> value for <input type=datetime-local>
  if (!sec) return '';
  return new Date(sec * 1000).toISOString().slice(0, 16);
}
export function fromLocalInput(v) { // -> seconds (wall-clock-as-UTC)
  if (!v) return null;
  const t = Date.parse(v.length === 16 ? v + ':00Z' : v + 'Z');
  return isNaN(t) ? null : Math.floor(t / 1000);
}
export const debounce = (fn, ms) => { let t; const d = (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); }; d.cancel = () => clearTimeout(t); return d; };
export const clamp = (v, a, b) => Math.min(b, Math.max(a, v));
export const plural = (n, w) => `${n} ${w}${n === 1 ? '' : 's'}`;

// ---- toasts -------------------------------------------------------------------
let toastBox;
export function toast(msg, opts = {}) {
  if (!toastBox) { toastBox = h('div.toasts'); document.body.append(toastBox); }
  const el = h('div.toast' + (opts.error ? '.err' : ''), h('span', msg));
  if (opts.action) el.append(h('button', { onclick: () => { opts.action.fn(); el.remove(); } }, opts.action.label));
  toastBox.append(el);
  const t = setTimeout(() => el.remove(), opts.ms || (opts.error ? 6000 : 3500));
  el.addEventListener('click', (e) => { if (e.target === el) { clearTimeout(t); el.remove(); } });
  return el;
}
export const toastError = (e) => toast(e && e.message ? e.message : String(e), { error: true });

// ---- dialogs ------------------------------------------------------------------
// dialog({title, body, actions:[{label, primary, danger, keepOpen, onClick(close)}], wide}) -> {close, el}
export function dialog({ title, body, actions = [], wide = false, onClose }) {
  const prev = document.activeElement;
  const scrim = h('div.scrim');
  const box = h('div.dlg' + (wide ? '.wide' : ''), { role: 'dialog', 'aria-modal': 'true' });
  const close = (v) => { scrim.remove(); document.removeEventListener('keydown', onKey, true); if (prev && prev.focus) try { prev.focus(); } catch { /* */ } onClose && onClose(v); };
  const onKey = (e) => { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
  document.addEventListener('keydown', onKey, true);
  if (title) box.append(h('header', title));
  box.append(h('div.bd', body));
  if (actions.length) {
    const f = h('footer');
    for (const a of actions) {
      const b = h('button.btn' + (a.primary ? '.pri' : '') + (a.danger ? '.danger' : '') + (a.danger && a.primary ? '.fill' : ''), {
        onclick: async () => {
          if (!a.onClick) return close();
          b.disabled = true;
          try { const r = await a.onClick(close, b); if (r !== false && !a.keepOpen) close(r); } catch (e) { toastError(e); }
          b.disabled = false;
        },
      }, a.label);
      f.append(b);
    }
    box.append(f);
  }
  scrim.append(box);
  scrim.addEventListener('mousedown', (e) => { if (e.target === scrim) close(); });
  document.body.append(scrim);
  const first = box.querySelector('input,textarea,select');
  if (first) setTimeout(() => first.focus(), 30);
  box.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && e.target.tagName === 'INPUT' && !e.isComposing) {
      const p = box.querySelector('footer .btn.pri'); if (p) { e.preventDefault(); p.click(); }
    }
  });
  return { close, el: box };
}
export function confirmDlg(title, text, okLabel = 'OK', danger = false) {
  return new Promise((res) => {
    let done = false;
    dialog({ title, body: h('p', { style: { margin: 0, color: 'var(--fg2)', whiteSpace: 'pre-line' } }, text),
      actions: [{ label: 'Cancel', onClick: () => { done = true; res(false); } }, { label: okLabel, primary: true, danger, onClick: () => { done = true; res(true); } }],
      onClose: () => { if (!done) res(false); } });
  });
}
export function promptDlg(title, label, value = '', { multiline = false, ok = 'Save' } = {}) {
  return new Promise((res) => {
    const inp = multiline ? h('textarea', { rows: 4, value }) : h('input', { type: 'text', value });
    let done = false;
    dialog({ title, body: h('label.f', label, inp),
      actions: [{ label: 'Cancel', onClick: () => { done = true; res(null); } }, { label: ok, primary: true, onClick: () => { done = true; res(inp.value.trim()); } }],
      onClose: () => { if (!done) res(null); } });
  });
}

// ---- popup menu ---------------------------------------------------------------
let openMenu;
export function closeMenu() { if (openMenu) { openMenu.remove(); openMenu = null; } }
// items: [{label, icon, onClick, danger}] | 'hr'
export function menu(anchor, items, { align = 'left' } = {}) {
  closeMenu();
  const el = h('div.pop');
  for (const it of items) {
    if (!it) continue;
    if (it === 'hr') { el.append(h('hr')); continue; }
    el.append(h('div.mi' + (it.danger ? '.danger' : ''), { onclick: () => { closeMenu(); it.onClick(); } }, it.icon ? icon(it.icon) : null, it.label));
  }
  document.body.append(el);
  const r = anchor.getBoundingClientRect();
  const w = el.offsetWidth, hh = el.offsetHeight;
  let x = align === 'right' ? r.right - w : r.left;
  let y = r.bottom + 4;
  if (y + hh > innerHeight - 8) y = Math.max(8, r.top - hh - 4);
  el.style.left = clamp(x, 8, innerWidth - w - 8) + 'px';
  el.style.top = y + 'px';
  openMenu = el;
  setTimeout(() => document.addEventListener('mousedown', function f(e) { if (!el.contains(e.target)) { closeMenu(); } document.removeEventListener('mousedown', f); }, { once: false }), 0);
  return el;
}
