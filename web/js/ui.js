// 基础 UI 工具：转义、偏好设置、提示、弹窗、剪贴板、下载与格式化
import { icon } from './icons.js';

/* ---------------- 文本 ---------------- */
export function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function escapeRegExp(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'); }

/** 把经文文本安全地转为 HTML：保留“神”前的敬语间隙、转义、可选高亮 */
export function renderText(text, terms = []) {
  const raw = String(text ?? '');
  const cleaned = [...new Set((terms || []).map((t) => String(t).trim()).filter(Boolean))].sort((a, b) => b.length - a.length);
  let parts = [{ text: raw, mark: false }];
  if (cleaned.length) {
    const re = new RegExp(cleaned.map(escapeRegExp).join('|'), 'gi');
    const out = [];
    let last = 0, m;
    while ((m = re.exec(raw)) !== null) {
      if (m.index > last) out.push({ text: raw.slice(last, m.index), mark: false });
      out.push({ text: m[0], mark: true });
      last = m.index + m[0].length;
      if (!m[0].length) re.lastIndex++;
    }
    if (last < raw.length) out.push({ text: raw.slice(last), mark: false });
    parts = out;
  }
  return parts.map((p) => {
    const h = esc(p.text).replace(/\u3000/g, '<span class="holy-gap" aria-hidden="true"></span>');
    return p.mark ? `<mark class="search-mark">${h}</mark>` : h;
  }).join('');
}

/** 从搜索表达式中提取正向关键词（用于前端高亮） */
export function queryTerms(q) {
  const s = String(q || '').replace(/[“”]/g, '"');
  const terms = [];
  for (const group of s.split(/\s+OR\s+/i)) {
    let cur = '', inQ = false;
    const push = () => {
      let t = cur.trim(); cur = '';
      if (!t || t.startsWith('-')) return;
      terms.push(t);
    };
    for (const ch of group) {
      if (ch === '"') { if (inQ) { push(); inQ = false; } else { if (cur.trim()) push(); inQ = true; } }
      else if (/\s/.test(ch) && !inQ) push();
      else cur += ch;
    }
    push();
  }
  return [...new Set(terms.filter(Boolean))];
}

/* ---------------- 偏好设置 ---------------- */
const PREFS_KEY = 'shengyan.prefs.v1';
const DEFAULT_PREFS = {
  theme: 'light',
  readerTheme: 'parchment',
  fontSize: 20,
  lineHeight: 1.9,
  font: 'serif',
  verseNumbers: true,
  parallel: false,
  versions: ['cuvs', 'kjv', 'web'],
  navOpen: true,
  asideOpen: true,
};

function loadPrefs() {
  try {
    const saved = JSON.parse(localStorage.getItem(PREFS_KEY) || '{}');
    const p = { ...DEFAULT_PREFS, ...saved };
    if (!Array.isArray(p.versions) || !p.versions.length) p.versions = [...DEFAULT_PREFS.versions];
    if (!['light', 'dark'].includes(p.theme)) p.theme = 'light';
    return p;
  } catch { return { ...DEFAULT_PREFS }; }
}

export const prefs = loadPrefs();

export function savePrefs() {
  try { localStorage.setItem(PREFS_KEY, JSON.stringify(prefs)); } catch { /* 忽略存储失败 */ }
}

export function applyTheme() {
  document.documentElement.dataset.theme = prefs.theme;
  document.documentElement.style.colorScheme = prefs.theme === 'dark' ? 'dark' : 'light';
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute('content', prefs.theme === 'dark' ? '#0e131f' : '#f4efe4');
}

/* ---------------- Toast ---------------- */
let toastRoot = null;
export function toast(message, type = 'info', ms = 2800) {
  if (!toastRoot) {
    toastRoot = document.createElement('div');
    toastRoot.id = 'toasts';
    toastRoot.setAttribute('aria-live', 'polite');
    document.body.appendChild(toastRoot);
  }
  const el = document.createElement('div');
  el.className = `toast toast-${type}`;
  const ic = type === 'success' ? 'checkCircle' : type === 'error' ? 'alert' : 'info';
  el.innerHTML = `${icon(ic, 18)}<span>${esc(message)}</span>`;
  toastRoot.appendChild(el);
  requestAnimationFrame(() => el.classList.add('is-in'));
  setTimeout(() => {
    el.classList.remove('is-in');
    setTimeout(() => el.remove(), 260);
  }, ms);
}

/* ---------------- 弹窗（支持堆叠） ---------------- */
const modalStack = [];
let modalZ = 1000;

document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape' && modalStack.length) {
    const top = modalStack[modalStack.length - 1];
    if (top.dismissible) { e.preventDefault(); top.close(); }
  }
}, true);

export function openModal({ title = '', eyebrow = '', html = '', className = '', dismissible = true, onClose = null } = {}) {
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay';
  overlay.style.zIndex = String(++modalZ);
  const prevFocus = document.activeElement;
  overlay.innerHTML = `
    <div class="modal ${className}" role="dialog" aria-modal="true" aria-label="${esc(title || '对话框')}" tabindex="-1">
      <div class="modal-chrome">
        ${eyebrow ? `<div class="modal-eyebrow">${esc(eyebrow)}</div>` : ''}
        ${title ? `<h2 class="modal-title">${esc(title)}</h2>` : '<div></div>'}
        ${dismissible ? `<button class="icon-btn modal-x" type="button" aria-label="关闭" data-modal-close>${icon('x', 20)}</button>` : '<span></span>'}
      </div>
      <div class="modal-body">${html}</div>
    </div>`;
  let closed = false;
  const entry = {
    el: overlay, dismissible,
    close: () => {
      if (closed) return;
      closed = true;
      overlay.classList.remove('is-in');
      const i = modalStack.indexOf(entry);
      if (i >= 0) modalStack.splice(i, 1);
      setTimeout(() => overlay.remove(), 220);
      if (typeof onClose === 'function') { try { onClose(); } catch { /* ignore */ } }
      if (prevFocus && prevFocus.focus) { try { prevFocus.focus({ preventScroll: true }); } catch { /* ignore */ } }
    },
  };
  overlay.addEventListener('mousedown', (e) => {
    if (e.target === overlay && dismissible) entry.close();
  });
  overlay.addEventListener('click', (e) => {
    if (e.target.closest('[data-modal-close]')) entry.close();
  });
  document.body.appendChild(overlay);
  modalStack.push(entry);
  requestAnimationFrame(() => {
    overlay.classList.add('is-in');
    const modal = overlay.querySelector('.modal');
    if (modal) modal.focus({ preventScroll: true });
  });
  return {
    el: overlay,
    modal: overlay.querySelector('.modal'),
    body: overlay.querySelector('.modal-body'),
    close: entry.close,
  };
}

export function closeAllModals() {
  while (modalStack.length) modalStack[modalStack.length - 1].close();
}

export function confirmDialog({ title = '请确认', message = '', confirmText = '确定', cancelText = '取消', danger = false } = {}) {
  return new Promise((resolve) => {
    let answered = false;
    const m = openModal({
      title,
      className: 'modal-sm',
      html: `<p class="confirm-msg">${esc(message)}</p>
        <div class="modal-actions">
          <button class="btn btn-ghost" type="button" data-cancel>${esc(cancelText)}</button>
          <button class="btn ${danger ? 'btn-danger' : 'btn-primary'}" type="button" data-ok>${esc(confirmText)}</button>
        </div>`,
      onClose: () => { if (!answered) resolve(false); },
    });
    m.body.querySelector('[data-cancel]').addEventListener('click', () => { answered = true; m.close(); resolve(false); });
    m.body.querySelector('[data-ok]').addEventListener('click', () => { answered = true; m.close(); resolve(true); });
    setTimeout(() => m.body.querySelector('[data-ok]')?.focus(), 50);
  });
}

/* ---------------- 剪贴板 / 下载 ---------------- */
export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch { /* 降级 */ }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.cssText = 'position:fixed;left:-9999px;top:0;opacity:0';
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand('copy');
    ta.remove();
    return ok;
  } catch { return false; }
}

export function downloadBlob(blob, filename) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url; a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 4000);
}

export function downloadText(text, filename, mime = 'text/plain;charset=utf-8') {
  downloadBlob(new Blob([text], { type: mime }), filename);
}

/* ---------------- 时间与格式 ---------------- */
export function formatDateTime(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso).slice(0, 16);
  const now = new Date();
  const pad = (n) => String(n).padStart(2, '0');
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  if (d.toDateString() === now.toDateString()) return `今天 ${hm}`;
  const y = new Date(now); y.setDate(now.getDate() - 1);
  if (d.toDateString() === y.toDateString()) return `昨天 ${hm}`;
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hm}`;
}

export function formatDateShort(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return `${d.getMonth() + 1}月${d.getDate()}日`;
}

export function formatBytes(n) {
  if (!Number.isFinite(n)) return '-';
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GB`;
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${(n / (1 << 10)).toFixed(0)} KB`;
  return `${n} B`;
}

export function formatNumber(n) {
  return Number(n || 0).toLocaleString('zh-CN');
}

/** 去掉中文经文中位于开头的引号，用于卡片排版（不改变数据库原文） */
export function stripOuterQuote(text) {
  return String(text || '').replace(/^[“「『]\s*/, '').replace(/[”」』]\s*$/, '');
}

export function highlightColorName(c) {
  return { gold: '金黄', rose: '玫瑰', sage: '鼠尾草绿', sky: '天蓝', violet: '紫罗兰' }[c] || '高亮';
}

/** 简单懒加载图片占位（当前仅 SVG，无需处理） */
export function scrollToEl(el, offset = 96) {
  if (!el) return;
  const top = el.getBoundingClientRect().top + window.scrollY - offset;
  window.scrollTo({ top: Math.max(0, top), behavior: 'smooth' });
}

/** 带方向的空状态插图 */
export function emptyState({ iconName = 'book', title = '', text = '', action = '' } = {}) {
  return `<div class="empty-state">
    <div class="empty-art">${icon(iconName, 34)}</div>
    <h3>${esc(title)}</h3>
    <p>${esc(text)}</p>
    ${action}
  </div>`;
}
