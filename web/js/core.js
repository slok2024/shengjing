// 应用核心：状态、路由、侧栏/顶栏、全局弹窗与共享操作
import { get, post, del } from './api.js';
import { icon, brandMark, oliveBranch, ornament } from './icons.js';
import * as UI from './ui.js';
import { prefs, savePrefs, applyTheme, toast, esc } from './ui.js';
import { drawPoster, posterToBlob, POSTER_THEMES } from './poster.js';

import { renderHome } from './pages/home.js';
import { renderReader } from './pages/reader.js';
import { renderSearch } from './pages/search.js';
import { renderPlans, renderPlanDetail } from './pages/plans.js';
import { renderTopics, renderTopicDetail } from './pages/topics.js';
import { renderEncyclopedia, renderEncyclopediaDetail } from './pages/encyclopedia.js';
import { renderLibrary } from './pages/library.js';
import { renderAbout } from './pages/about.js';

const view = document.getElementById('view');

export const app = {
  prefs,
  state: {
    bootstrap: null, books: [], booksById: {}, booksByCode: {}, transByCode: {}, transById: {},
    user: null, daily: null, sources: [], stats: null, appInfo: null, plans: null,
  },
  signal: null,
  route: null,
  currentTitle: '',
  cleanupFns: [],
  routeSeq: 0,
  lastReadKey: null,
};

/* ================= 基础访问器 ================= */
app.navigate = (hash) => {
  if (!hash) hash = '#/home';
  if (!hash.startsWith('#')) hash = '#' + (hash.startsWith('/') ? hash : '/' + hash);
  if (location.hash === hash) { handleRoute(); return; }
  location.hash = hash;
};
app.setPageMeta = (eyebrow, title) => {
  const e = document.getElementById('pageEyebrow');
  const t = document.getElementById('pageTitle');
  if (e) e.textContent = eyebrow || '';
  if (t) t.textContent = title || '';
  document.title = title ? `${title} · 圣言` : '圣言 · 中文圣经研读';
  app.currentTitle = title || '';
};
app.onCleanup = (fn) => { if (typeof fn === 'function') app.cleanupFns.push(fn); };
app.toast = toast;
app.refreshUser = async (summary) => {
  try {
    const user = summary || await get('/user/summary');
    app.state.user = user;
    updateSidebarUser();
    return user;
  } catch { return app.state.user; }
};
app.book = (id) => app.state.booksById[Number(id)] || null;
app.trans = (code) => app.state.transByCode[code] || null;

/* ================= 外壳：侧栏与顶栏 ================= */
const NAV_ITEMS = [
  { key: 'home', label: '今日', href: '#/home', icon: 'home', group: '阅读' },
  { key: 'read', label: '读经', href: '#/read', icon: 'book', group: '阅读' },
  { key: 'search', label: '搜索', href: '#/search', icon: 'search', group: '阅读' },
  { key: 'plans', label: '读经计划', href: '#/plans', icon: 'calendar', group: '阅读' },
  { key: 'topics', label: '主题经文', href: '#/topics', icon: 'sparkles', group: '探索' },
  { key: 'encyclopedia', label: '圣经百科', href: '#/encyclopedia', icon: 'landmark', group: '探索' },
  { key: 'library', label: '收藏与笔记', href: '#/library', icon: 'bookmark', group: '探索' },
  { key: 'about', label: '关于与数据', href: '#/about', icon: 'database', group: '系统' },
];

const MOBILE_NAV = ['home', 'read', 'search', 'plans', 'library'];

function navLink(item, mobile = false) {
  return `<a class="nav-link ${mobile ? 'mnav-link' : ''}" href="${item.href}" data-nav-key="${item.key}">
    ${icon(item.icon, mobile ? 21 : 19)}<span>${esc(mobile ? { home: '今日', read: '读经', search: '搜索', plans: '计划', library: '书房' }[item.key] : item.label)}</span>
  </a>`;
}

function renderSidebar() {
  const sidebar = document.getElementById('sidebar');
  if (!sidebar) return;
  const groups = ['阅读', '探索', '系统'];
  sidebar.innerHTML = `
    <div class="side-glow" aria-hidden="true"></div>
    <a class="brand" href="#/home" aria-label="圣言 · 返回今日">
      ${brandMark(42)}
      <span class="brand-text"><span class="brand-name">圣言</span><span class="brand-sub">BIBLE STUDIO</span></span>
    </a>
    <nav class="side-nav" aria-label="主导航">
      ${groups.map((g) => `
        <div class="side-group">
          <div class="side-label">${g}</div>
          ${NAV_ITEMS.filter((x) => x.group === g).map((x) => navLink(x)).join('')}
        </div>`).join('')}
    </nav>
    <div class="side-foot">
      <div class="side-progress" id="sideProgress"></div>
      <button class="side-verse-btn" type="button" data-action="random-verse">${icon('lamp', 17)}<span>领受一节经文</span></button>
      <div class="side-credit">
        ${oliveBranch('side-branch')}
        <span>你的话是我脚前的灯，<br>是我路上的光。</span>
        <em>诗篇 119:105</em>
      </div>
    </div>`;
  updateSidebarUser();
}

function updateSidebarUser() {
  const box = document.getElementById('sideProgress');
  if (!box) return;
  const u = app.state.user;
  if (!u) { box.innerHTML = ''; return; }
  const pct = Math.min(100, Math.round(u.percent || 0));
  box.innerHTML = `
    <div class="sp-head"><span>${icon('book', 15)} 读经旅程</span><b>${pct}%</b></div>
    <div class="sp-bar"><i style="width:${pct}%"></i></div>
    <div class="sp-meta"><span>已读 ${u.chapters_read} / ${u.chapters_total} 章</span><span>连续 ${u.streak} 天</span></div>`;
}

function renderTopbar() {
  const bar = document.getElementById('topbar');
  if (!bar) return;
  bar.innerHTML = `
    <div class="topbar-heading">
      <div class="topbar-eyebrow" id="pageEyebrow">今日 · TODAY</div>
      <h1 class="topbar-title" id="pageTitle">圣言</h1>
    </div>
    <div class="topbar-tools">
      <button class="search-trigger" type="button" data-action="open-palette" aria-label="搜索经文与书卷">
        ${icon('search', 18)}<span class="st-text">搜索经文、主题，或输入「约 3:16」</span><kbd>Ctrl K</kbd>
      </button>
      <button class="icon-btn topbar-btn" type="button" data-action="random-verse" aria-label="随机一节经文" title="领受一节经文">${icon('lamp', 19)}</button>
      <button class="icon-btn topbar-btn" type="button" data-action="toggle-theme" aria-label="切换明暗主题" title="切换明暗主题" id="themeToggleBtn">${icon(prefs.theme === 'dark' ? 'sun' : 'moon', 19)}</button>
      <button class="avatar-btn" type="button" data-action="go-library" title="我的书房" aria-label="我的书房">
        <span class="avatar-dot">${icon('user', 17)}</span>
        <span class="avatar-text">我的书房</span>
      </button>
    </div>`;
}

function renderMobileNav() {
  const nav = document.getElementById('mobileNav');
  if (!nav) return;
  nav.innerHTML = MOBILE_NAV.map((k) => navLink(NAV_ITEMS.find((x) => x.key === k), true)).join('');
}

function updateActiveNav(top) {
  const key = top || 'home';
  document.querySelectorAll('[data-nav-key]').forEach((a) => {
    const on = a.dataset.navKey === key;
    a.classList.toggle('is-active', on);
    if (on) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current');
  });
}

function updateThemeButtons() {
  const btn = document.getElementById('themeToggleBtn');
  if (btn) btn.innerHTML = icon(prefs.theme === 'dark' ? 'sun' : 'moon', 19);
}

/* ================= 路由 ================= */
function parseRoute() {
  const raw = (location.hash || '#/home').replace(/^#/, '') || '/home';
  const qi = raw.indexOf('?');
  const pathPart = qi >= 0 ? raw.slice(0, qi) : raw;
  const query = new URLSearchParams(qi >= 0 ? raw.slice(qi + 1) : '');
  const segments = pathPart.split('/').filter(Boolean).map((s) => { try { return decodeURIComponent(s); } catch { return s; } });
  return { raw, path: '/' + segments.join('/'), segments, query };
}

function cleanupPage() {
  for (const fn of app.cleanupFns.reverse()) { try { fn(); } catch { /* ignore */ } }
  app.cleanupFns = [];
  if (app.signal) { try { app.signal.abort(); } catch { /* ignore */ } }
  app.signal = null;
  if ('speechSynthesis' in window) { try { window.speechSynthesis.cancel(); } catch { /* ignore */ } }
}

const PAGE_DEFAULT_META = {
  home: ['今日 · TODAY', '愿你的话今日光照你'],
  read: ['读经 · SCRIPTURE', '读经'],
  search: ['搜索 · SEARCH', '在话语中寻找'],
  plans: ['读经计划 · READING PLANS', '在节奏中读经'],
  topics: ['主题经文 · TOPICS', '按需取用的话语'],
  encyclopedia: ['圣经百科 · ENCYCLOPEDIA', '串起救赎叙事的线索'],
  library: ['我的书房 · LIBRARY', '收藏与笔记'],
  about: ['关于 · ABOUT', '关于圣言与数据'],
};

async function dispatchRoute(route, signal) {
  const [a, b, c] = route.segments;
  switch (a) {
    case undefined:
    case 'home': return renderHome(app, { query: route.query, signal });
    case 'read': return renderReader(app, { query: route.query, signal, bookId: Number(b) || 0, chapter: Number(c) || 0 });
    case 'search': return renderSearch(app, { query: route.query, signal });
    case 'plans': return b ? renderPlanDetail(app, { query: route.query, signal, id: decodeURIComponent(b) }) : renderPlans(app, { query: route.query, signal });
    case 'topics': return b ? renderTopicDetail(app, { query: route.query, signal, slug: decodeURIComponent(b) }) : renderTopics(app, { query: route.query, signal });
    case 'encyclopedia': return b ? renderEncyclopediaDetail(app, { query: route.query, signal, slug: decodeURIComponent(b) }) : renderEncyclopedia(app, { query: route.query, signal });
    case 'library': return renderLibrary(app, { query: route.query, signal });
    case 'about': return renderAbout(app, { query: route.query, signal });
    default: return renderNotFound();
  }
}

function renderNotFound() {
  app.setPageMeta('404 · NOT FOUND', '这里没有经文');
  view.innerHTML = `<section class="page page-narrow"><div class="empty-page">${ornament()}<h1>这里没有经文</h1><p>你寻找的页面不存在，或链接已经改变。</p><a class="btn btn-primary" href="#/home">${icon('home', 17)} 回到今日</a></div></section>`;
}

function renderPageError(err) {
  app.setPageMeta('出错了 · ERROR', '页面暂时无法显示');
  view.innerHTML = `<section class="page page-narrow"><div class="empty-page">${ornament()}<h1>页面暂时无法显示</h1><p>${esc(err && err.message ? err.message : '未知错误')}</p><button class="btn btn-primary" type="button" data-action="reload-page">${icon('refresh', 17)} 重新加载</button></div></section>`;
}

async function handleRoute() {
  const seq = ++app.routeSeq;
  app.lastReadKey = null;
  cleanupPage();
  UI.closeAllModals();
  const route = parseRoute();
  app.route = route;
  const top = route.segments[0] || 'home';
  updateActiveNav(top);
  const meta = PAGE_DEFAULT_META[top] || PAGE_DEFAULT_META.home;
  app.setPageMeta(meta[0], meta[1]);
  app.signal = new AbortController();
  const signal = app.signal.signal;
  // 路由切换时先回到页面顶部（带 v 参数的读经页会在渲染后滚动到经节）
  if (!(top === 'read' && route.query.get('v'))) window.scrollTo(0, 0);
  document.body.classList.toggle('is-home', top === 'home');
  try {
    await dispatchRoute(route, signal);
  } catch (err) {
    if (err && err.name === 'AbortError') return;
    if (seq !== app.routeSeq) return;
    console.error('[route]', err);
    renderPageError(err);
  }
}

/* ================= 全局动作 ================= */
const GLOBAL_ACTIONS = new Set(['open-palette', 'toggle-theme', 'random-verse', 'go-library', 'reload-page', 'reload-app', 'toggle-sidebar']);

document.addEventListener('click', (e) => {
  const ext = e.target.closest('a[href^="http"]');
  if (ext) { e.preventDefault(); UI.copyText(ext.href).then((ok) => toast(ok ? '链接已复制，可在浏览器中打开' : '请手动复制链接', 'info')); return; }
  const el = e.target.closest('[data-action]');
  if (!el) return;
  const action = el.dataset.action;
  if (!GLOBAL_ACTIONS.has(action)) return;
  if (action === 'open-palette') { e.preventDefault(); openPalette(); }
  else if (action === 'toggle-theme') { toggleTheme(); }
  else if (action === 'random-verse') { e.preventDefault(); openRandomVerse(); }
  else if (action === 'go-library') { app.navigate('#/library'); }
  else if (action === 'reload-page') { handleRoute(); }
  else if (action === 'reload-app') { location.reload(); }
  else if (action === 'toggle-sidebar') { document.body.classList.toggle('side-collapsed'); }
});

function toggleTheme() {
  prefs.theme = prefs.theme === 'dark' ? 'light' : 'dark';
  savePrefs();
  applyTheme();
  updateThemeButtons();
  toast(prefs.theme === 'dark' ? '已切换至夜读模式' : '已切换至晨光模式', 'info', 1500);
}

document.addEventListener('keydown', (e) => {
  const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || '') || document.activeElement?.isContentEditable;
  const mod = e.ctrlKey || e.metaKey;
  if (mod && e.key.toLowerCase() === 'k') { e.preventDefault(); openPalette(); return; }
  if (e.key === 'F1') { e.preventDefault(); openShortcuts(); return; }
  if (typing || mod || e.altKey) return;
  if (document.querySelector('.modal-overlay')) return;
  if (e.key === '/') { e.preventDefault(); openPalette(); }
});

/* ================= 命令面板 ================= */
let paletteState = null;

function pageLinks() {
  return [
    { href: '#/home', label: '今日 · 首页', icon: 'home', kind: '页面' },
    { href: '#/read', label: '读经', icon: 'book', kind: '页面' },
    { href: '#/search', label: '搜索经文', icon: 'search', kind: '页面' },
    { href: '#/plans', label: '读经计划', icon: 'calendar', kind: '页面' },
    { href: '#/topics', label: '主题经文', icon: 'sparkles', kind: '页面' },
    { href: '#/encyclopedia', label: '圣经百科', icon: 'landmark', kind: '页面' },
    { href: '#/library', label: '收藏与笔记', icon: 'bookmark', kind: '页面' },
    { href: '#/about', label: '关于与数据', icon: 'database', kind: '页面' },
  ];
}
const HOT_SEARCHES = ['爱', '恩典', '平安', '盼望', '永生', '信心', '怜悯', '道路', '真理', '光'];

function openPalette() {
  if (document.querySelector('.palette')) return;
  const m = UI.openModal({
    className: 'palette-modal', dismissible: true,
    html: `<div class="palette" role="combobox" aria-expanded="true" aria-haspopup="listbox">
      <div class="palette-input-row">
        ${icon('search', 21)}
        <input id="paletteInput" type="text" autocomplete="off" spellcheck="false" placeholder="搜索经文、主题，或输入「约 3:16」…" aria-label="搜索经文或跳转" />
        <button class="palette-esc" type="button" data-modal-close>ESC</button>
      </div>
      <div class="palette-results" id="paletteResults" role="listbox"></div>
      <div class="palette-foot">
        <span><kbd>↑</kbd><kbd>↓</kbd> 选择</span><span><kbd>Enter</kbd> 打开</span><span><kbd>Esc</kbd> 关闭</span>
        <span class="palette-brand">${brandMark(16)} 圣言</span>
      </div>
    </div>`,
  });
  const input = m.body.querySelector('#paletteInput');
  const results = m.body.querySelector('#paletteResults');
  paletteState = { m, input, results, items: [], active: 0, ctrl: null, timer: null };
  paletteState.activate = (idx) => {
    paletteState.active = Math.max(0, Math.min(paletteState.items.length - 1, idx));
    results.querySelectorAll('.palette-item').forEach((el, i) => {
      el.classList.toggle('is-active', i === paletteState.active);
      if (i === paletteState.active) el.scrollIntoView({ block: 'nearest' });
    });
  };
  paletteState.run = (idx) => {
    const it = paletteState.items[idx];
    if (!it) return;
    if (it.action) it.action(); else if (it.href) { app.navigate(it.href); m.close(); }
  };
  input.addEventListener('input', () => {
    clearTimeout(paletteState.timer);
    paletteState.timer = setTimeout(() => updatePalette(input.value.trim()), 160);
  });
  input.addEventListener('keydown', (ev) => {
    if (ev.key === 'ArrowDown') { ev.preventDefault(); paletteState.activate(paletteState.active + 1); }
    else if (ev.key === 'ArrowUp') { ev.preventDefault(); paletteState.activate(paletteState.active - 1); }
    else if (ev.key === 'Enter') { ev.preventDefault(); paletteState.run(paletteState.active); }
  });
  results.addEventListener('click', (ev) => {
    const el = ev.target.closest('.palette-item');
    if (!el) return;
    const idx = Number(el.dataset.idx);
    if (Number.isFinite(idx)) paletteState.run(idx);
  });
  m.el.addEventListener('click', (ev) => {
    const hot = ev.target.closest('[data-hot]');
    if (hot) { input.value = hot.dataset.hot; input.focus(); updatePalette(hot.dataset.hot); }
  });
  updatePalette('');
  setTimeout(() => input.focus(), 40);
}

function paletteItemHTML(it, i) {
  return `<button class="palette-item" type="button" role="option" data-idx="${i}">
    <span class="pi-icon pi-${it.tone || 'default'}">${icon(it.icon || 'book', 18)}</span>
    <span class="pi-main"><span class="pi-title">${it.title}</span>${it.sub ? `<span class="pi-sub">${it.sub}</span>` : ''}</span>
    <span class="pi-kind">${esc(it.kind || '')}</span>
    ${it.arrow === false ? '' : icon('arrowUpRight', 15, 'pi-arrow')}
  </button>`;
}

function renderPalette(items, extraHTML = '') {
  if (!paletteState) return;
  paletteState.items = items;
  paletteState.active = 0;
  paletteState.results.innerHTML = extraHTML + items.map((it, i) => paletteItemHTML(it, i)).join('') + (items.length || extraHTML ? '' : `<div class="palette-empty">没有找到相关内容，试试更短的关键词。</div>`);
  paletteState.activate(0);
}

function localPaletteItems(q) {
  const items = [];
  const ql = q.toLowerCase();
  if (!q) {
    for (const p of pageLinks().slice(0, 5)) items.push({ ...p, icon: p.icon });
    return items;
  }
  for (const p of pageLinks()) {
    if (p.label.toLowerCase().includes(ql) || p.kind.includes(q)) items.push({ ...p });
  }
  for (const b of app.state.books) {
    if (items.length >= 9) break;
    if (b.name.includes(q) || b.short === q || b.en.toLowerCase().includes(ql) || b.code.toLowerCase() === ql) {
      items.push({ title: `${b.name} <span class="pi-en">${esc(b.en)}</span>`, sub: `${b.testament === 'OT' ? '旧约' : '新约'} · ${b.category} · ${b.chapters} 章`, icon: 'book', kind: '书卷', href: `#/read/${b.id}/1` });
    }
  }
  return items.slice(0, 8);
}

async function updatePalette(q) {
  if (!paletteState) return;
  if (paletteState.ctrl) paletteState.ctrl.abort();
  const ctrl = new AbortController();
  paletteState.ctrl = ctrl;
  const ps = paletteState;
  if (!q) {
    const items = localPaletteItems('');
    const hot = `<div class="palette-section"><div class="palette-label">热门搜索</div><div class="palette-chips">${HOT_SEARCHES.map((h) => `<button type="button" class="chip chip-btn" data-hot="${esc(h)}">${esc(h)}</button>`).join('')}</div></div>`;
    renderPalette(items, hot);
    return;
  }
  const local = localPaletteItems(q);
  // 先展示本地结果，再异步补全
  let ref = null, hits = [];
  try {
    const [r, s] = await Promise.all([
      get(`/resolve?q=${encodeURIComponent(q)}`, { signal: ctrl.signal }).catch((e) => { if (e.name === 'AbortError') throw e; return null; }),
      get(`/search?q=${encodeURIComponent(q)}&version=cuvs&limit=6`, { signal: ctrl.signal }).catch((e) => { if (e.name === 'AbortError') throw e; return null; }),
    ]);
    if (ctrl.signal.aborted || ps !== paletteState) return;
    ref = r; hits = s?.results || [];
  } catch (e) { if (e.name === 'AbortError') return; }
  const items = [];
  if (ref) {
    const href = ref.kind === 'book' ? `#/read/${ref.book_id}/1` : `#/read/${ref.book_id}/${ref.chapter}${ref.verse ? `?v=${ref.verse}` : ''}`;
    items.push({ title: esc(ref.label), sub: ref.kind === 'book' ? '书卷' : (ref.verse ? `第 ${ref.chapter} 章 ${ref.verse} 节` : `第 ${ref.chapter} 章`), icon: 'compass', kind: '直达经文', href, tone: 'gold' });
  }
  items.push(...local);
  for (const h of hits) {
    items.push({
      title: `<span class="pi-ref">${esc(h.ref)}</span> <span class="pi-text">${UI.renderText(h.text.length > 46 ? h.text.slice(0, 46) + '…' : h.text, UI.queryTerms(q))}</span>`,
      sub: '', icon: 'quote', kind: '经文', href: `#/read/${h.book_id}/${h.chapter}?v=${h.verse}`,
    });
  }
  items.push({ title: `查看「${esc(q)}」的全部搜索结果`, sub: '在全部 31,021 节经文中搜索', icon: 'search', kind: '搜索', href: `#/search?q=${encodeURIComponent(q)}`, tone: 'gold' });
  if (!hits.length && !ref) {
    // 仍保留搜索全部入口
  }
  renderPalette(items.slice(0, 14));
}

/* ================= 随机经文 ================= */
async function openRandomVerse() {
  let data;
  try { data = await get('/random?version=cuvs'); } catch (e) { toast(e.message || '获取失败', 'error'); return; }
  const render = (d) => {
    if (!document.querySelector('.random-modal')) {
      const m = UI.openModal({
        title: '领受一节经文', eyebrow: 'A VERSE FOR YOU', className: 'random-modal',
        html: `<div class="random-body"></div>`,
      });
      // 保存容器引用
      paletteRandom.container = m.body.querySelector('.random-body');
      paletteRandom.modal = m;
      m.el.addEventListener('click', () => { if (!document.body.contains(m.el)) paletteRandom.container = null; });
    }
    const box = paletteRandom.container;
    if (!box || !document.body.contains(box)) return;
    box.innerHTML = `
      <div class="random-art">${ornament()}</div>
      <blockquote class="random-verse">${UI.renderText(d.text)}</blockquote>
      <div class="random-ref">— ${esc(d.label)} —</div>
      <div class="random-actions">
        <a class="btn btn-primary" href="#/read/${d.book_id}/${d.chapter}?v=${d.verse}" data-modal-close>${icon('book', 17)} 去读这一章</a>
        <button class="btn btn-ghost" type="button" data-r="copy">${icon('copy', 17)} 复制经文</button>
        <button class="btn btn-ghost" type="button" data-r="poster">${icon('image', 16)} 生成卡片</button>
        <button class="btn btn-ghost" type="button" data-r="again">${icon('shuffle', 17)} 再来一节</button>
      </div>`;
  };
  render(data);
  const box = paletteRandom.container;
  if (!box) return;
  // 只绑定一次（通过替换 onclick）
  box.onclick = async (ev) => {
    const btn = ev.target.closest('[data-r]');
    if (!btn) return;
    if (btn.dataset.r === 'copy') {
      const current = paletteRandom.current || data;
      const ok = await UI.copyText(`“${UI.stripOuterQuote(current.text)}”\n——${current.label}`);
      toast(ok ? '经文已复制' : '复制失败，请手动选择文本', ok ? 'success' : 'error');
    } else if (btn.dataset.r === 'again') {
      try { data = await get('/random?version=cuvs'); paletteRandom.current = data; render(data); } catch (e) { toast(e.message, 'error'); }
    } else if (btn.dataset.r === 'poster') {
      const current = paletteRandom.current || data;
      openPoster({ reference: current.label, text: current.text });
    }
  };
}

/* ================= 经文卡片 ================= */
function openPoster({ reference, text }) {
  const cleanText = UI.stripOuterQuote(text);
  const m = UI.openModal({
    title: '分享经文卡片', eyebrow: 'VERSE CARD', className: 'poster-modal',
    html: `<div class="poster-layout">
      <div class="poster-preview"><canvas id="posterCanvas" aria-label="经文卡片预览"></canvas></div>
      <div class="poster-side">
        <p class="poster-lead">把今天的话语存下来，或分享给需要的人。</p>
        <div class="poster-ref">${esc(reference)}</div>
        <div class="field-label">选择卡片风格</div>
        <div class="poster-themes" role="radiogroup" aria-label="卡片风格">
          ${POSTER_THEMES.map((t, i) => `<button type="button" class="poster-theme ${i === 0 ? 'is-active' : ''}" data-theme="${t.id}" role="radio" aria-checked="${i === 0}"><i style="background:${t.swatch}"></i><span>${t.name}</span></button>`).join('')}
        </div>
        <div class="poster-note">${icon('info', 15)} 图片为 1080 × 1440 高清尺寸，适合保存或分享。</div>
        <div class="poster-actions">
          <button class="btn btn-primary btn-block" type="button" id="posterDownload">${icon('download', 17)} 下载高清图片</button>
          <div class="poster-row">
            <button class="btn btn-ghost" type="button" id="posterCopyImg">${icon('copy', 16)} 复制图片</button>
            <button class="btn btn-ghost" type="button" id="posterCopyText">${icon('quote', 16)} 复制经文</button>
          </div>
        </div>
      </div>
    </div>`,
  });
  const canvas = m.body.querySelector('#posterCanvas');
  let theme = 'dawn';
  const redraw = () => drawPoster(canvas, { text: cleanText, reference, theme });
  redraw();
  m.body.querySelectorAll('.poster-theme').forEach((b) => {
    b.addEventListener('click', () => {
      theme = b.dataset.theme;
      m.body.querySelectorAll('.poster-theme').forEach((x) => { x.classList.toggle('is-active', x === b); x.setAttribute('aria-checked', x === b ? 'true' : 'false'); });
      redraw();
    });
  });
  m.body.querySelector('#posterDownload').addEventListener('click', async () => {
    try {
      const blob = await posterToBlob(canvas);
      const safeRef = reference.replace(/[\\/:*?"<>|]/g, '').replace(/\s+/g, '');
      UI.downloadBlob(blob, `圣言经文卡片-${safeRef}.png`);
      toast('已生成图片，请在下载中查看', 'success');
    } catch (e) { toast(e.message || '生成图片失败', 'error'); }
  });
  m.body.querySelector('#posterCopyImg').addEventListener('click', async () => {
    try {
      if (!navigator.clipboard || !window.ClipboardItem) throw new Error('当前环境不支持复制图片');
      const blob = await posterToBlob(canvas);
      await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })]);
      toast('图片已复制到剪贴板', 'success');
    } catch (e) { toast(e.message || '当前环境不支持复制图片，请使用下载', 'error'); }
  });
  m.body.querySelector('#posterCopyText').addEventListener('click', async () => {
    const ok = await UI.copyText(`“${cleanText}”\n——${reference}`);
    toast(ok ? '经文已复制' : '复制失败', ok ? 'success' : 'error');
  });
}

/* ================= 书卷导读 ================= */
async function openBookIntro(bookId) {
  const book = app.book(bookId);
  if (!book) return;
  const [, kc, kv] = String(book.key_verse_ref || '').split('.');
  const keyLabel = `${book.name} ${kc || ''}:${kv || ''}`;
  const m = UI.openModal({
    className: 'book-modal', title: '',
    html: `<div class="book-intro">
      <div class="book-intro-hero">
        <div class="book-num">${String(book.id).padStart(2, '0')}</div>
        <div class="book-intro-title">
          <div class="book-en">${esc(book.en.toUpperCase())}</div>
          <h2>${esc(book.name)}</h2>
          <div class="book-meta-chips"><span>${book.testament === 'OT' ? '旧约' : '新约'}</span><span>${esc(book.category)}</span><span>${book.chapters} 章 · ${UI.formatNumber(book.verses)} 节</span></div>
        </div>
      </div>
      <p class="book-summary">${esc(book.summary)}</p>
      <div class="book-facts">
        <div><span>作者</span><b>${esc(book.author)}</b></div>
        <div><span>成书 / 背景</span><b>${esc(book.date)}</b></div>
        <div><span>主题</span><b>${esc(book.theme)}</b></div>
      </div>
      <blockquote class="book-key">
        <div class="book-key-label">${icon('quote', 14)} 关键经节 · ${esc(keyLabel)}</div>
        <p>${UI.renderText(book.key_verse_text)}</p>
      </blockquote>
      <div class="book-intro-actions">
        <a class="btn btn-primary" href="#/read/${book.id}/1" data-modal-close>${icon('book', 17)} 从第 1 章开始阅读</a>
        <button class="btn btn-ghost" type="button" id="copyKeyVerse">${icon('copy', 16)} 复制关键经节</button>
      </div>
      <div class="chapter-picker">
        <div class="field-label">选择章节</div>
        <div class="chapter-chips" id="bookChapters"><span class="muted">正在载入章节…</span></div>
      </div>
    </div>`,
  });
  m.body.querySelector('#copyKeyVerse').addEventListener('click', async () => {
    const ok = await UI.copyText(`“${UI.stripOuterQuote(book.key_verse_text)}”\n——${keyLabel}`);
    toast(ok ? '经节已复制' : '复制失败', ok ? 'success' : 'error');
  });
  try {
    const detail = await get(`/books/${book.id}`);
    const box = m.body.querySelector('#bookChapters');
    if (box) {
      box.innerHTML = detail.chapter_counts.map((c) => `<a class="chapter-chip ${c.chapter === 1 ? 'is-first' : ''}" href="#/read/${book.id}/${c.chapter}" data-modal-close title="本章 ${c.verses} 节"><b>${c.chapter}</b><small>${c.verses} 节</small></a>`).join('');
    }
  } catch (e) {
    const box = m.body.querySelector('#bookChapters');
    if (box) box.innerHTML = `<span class="muted">章节载入失败：${esc(e.message)}</span>`;
  }
}

/* ================= 笔记编辑 ================= */
async function openNoteEditor({ bookId, chapter, verse, label, text = '', translation = 'cuvs', existing = '', onSaved = null }) {
  const m = UI.openModal({
    title: '写下笔记', eyebrow: 'JOURNAL', className: 'note-modal',
    html: `<div class="note-context">
        <div class="note-ref">${esc(label)}</div>
        ${text ? `<div class="note-verse">${UI.renderText(text)}</div>` : ''}
      </div>
      <label class="field-label" for="noteContent">我的默想</label>
      <textarea id="noteContent" class="textarea" rows="7" maxlength="5000" placeholder="这句话如何触动你？把它写下来，日后回看会成为恩典的记号。">${esc(existing || '')}</textarea>
      <div class="note-foot"><span class="muted">最多 5000 字 · 自动保存在本地数据库</span></div>
      <div class="modal-actions">
        ${existing ? `<button class="btn btn-ghost btn-danger-text" type="button" id="noteDelete">${icon('trash', 16)} 删除笔记</button>` : '<span></span>'}
        <div class="actions-right">
          <button class="btn btn-ghost" type="button" data-modal-close>取消</button>
          <button class="btn btn-primary" type="button" id="noteSave">${icon('check', 17)} 保存笔记</button>
        </div>
      </div>`,
  });
  const ta = m.body.querySelector('#noteContent');
  setTimeout(() => ta.focus(), 80);
  const save = async (content) => {
    try {
      const res = await post('/notes', { book_id: bookId, chapter, verse, translation, content });
      toast(content.trim() ? '笔记已保存' : '笔记已删除', 'success');
      m.close();
      await app.refreshUser();
      if (typeof onSaved === 'function') onSaved(res.note);
    } catch (e) { toast(e.message || '保存失败', 'error'); }
  };
  m.body.querySelector('#noteSave').addEventListener('click', () => save(ta.value));
  const delBtn = m.body.querySelector('#noteDelete');
  if (delBtn) delBtn.addEventListener('click', async () => {
    const ok = await UI.confirmDialog({ title: '删除这条笔记？', message: '删除后无法恢复。', confirmText: '删除', danger: true });
    if (ok) save('');
  });
}

/* ================= 快捷键帮助 ================= */
function openShortcuts() {
  const groups = [
    ['全局', [['Ctrl / ⌘ + K', '打开命令面板（搜索经文、书卷与页面）'], ['/', '打开命令面板'], ['F1', '显示本帮助'], ['Esc', '关闭弹窗或退出面板']]],
    ['读经', [['← / →', '上一章 / 下一章（输入框外）'], ['J / K', '选中下一节 / 上一节'], ['B', '为选中经节添加或取消书签'], ['N', '为选中经节写笔记'], ['H', '切换高亮颜色（金 → 玫瑰 → 鼠尾草 → 天蓝 → 紫罗兰）'], ['T', '切换阅读主题（晨光 / 素纸 / 护眼 / 夜幕）'], ['F', '进入或退出专注阅读'], ['C', '复制选中经节的经文']]],
    ['原生菜单', [['文件', '备份数据库、打开数据目录、退出'], ['导航', '快速前往今日、读经、搜索、计划、百科、主题与书房'], ['帮助', '快捷键帮助与关于圣言']]],
  ];
  UI.openModal({
    title: '快捷键与使用帮助', eyebrow: 'HELP & SHORTCUTS', className: 'shortcut-modal',
    html: `<div class="shortcut-intro">圣言的所有功能都可以用键盘更快完成。在输入框中输入文字时，单键快捷键会自动停用。</div>
      ${groups.map(([g, rows]) => `<section class="shortcut-group"><h3>${esc(g)}</h3><div class="shortcut-grid">${rows.map(([k, d]) => `<div class="shortcut-row"><span class="shortcut-keys">${k.split(' / ').map((x) => `<kbd>${esc(x)}</kbd>`).join(' ')}</span><span class="shortcut-desc">${esc(d)}</span></div>`).join('')}</div></section>`).join('')}`,
  });
}

/* ================= 共享操作（供页面调用） ================= */
app.openBookIntro = openBookIntro;
app.openPoster = openPoster;
app.openPendingNote = openNoteEditor;
app.openShortcuts = openShortcuts;
app.openRandomVerse = openRandomVerse;
app.openPalette = openPalette;
app.toggleTheme = toggleTheme;
app.HOT_SEARCHES = HOT_SEARCHES;
app.pageLinks = pageLinks;

const paletteRandom = { container: null, modal: null, current: null };

document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible' && app.state.user) app.refreshUser();
});

/* Native 菜单调用的 JS 桥 */
window.Shengyan = {
  navigate: (hash) => app.navigate(hash),
  openShortcuts: () => openShortcuts(),
  openAbout: () => app.navigate('#/about'),
  openPalette: () => openPalette(),
};

/* ================= 启动 ================= */
function showBootError(err) {
  view.innerHTML = `<section class="boot-error"><div class="boot-error-card">${brandMark(52)}<h1>无法启动圣言</h1><p>${esc(err.message || '未知错误')}</p><p class="muted">请确认 bible.db 与程序位于同一目录并重新启动。</p><button class="btn btn-primary" type="button" data-action="reload-app">重试</button></div></section>`;
}

async function boot() {
  renderSidebar();
  renderTopbar();
  renderMobileNav();
  applyTheme();
  updateThemeButtons();
  try {
    const data = await get('/bootstrap');
    app.state.bootstrap = data;
    app.state.appInfo = data.app;
    app.state.stats = data.stats;
    app.state.books = data.books;
    app.state.sources = data.sources || [];
    app.state.user = data.user;
    app.state.daily = data.daily;
    for (const b of data.books) { app.state.booksById[b.id] = b; app.state.booksByCode[b.code] = b; }
    for (const t of data.translations) { app.state.transByCode[t.code] = t; app.state.transById[t.code] = t; app.state.transById[t.code] = t; }
    for (const t of data.translations) { app.state.transById[t.code] = t; }
    updateSidebarUser();
  } catch (err) {
    showBootError(err);
    const boot = document.getElementById('appBoot'); if (boot) boot.remove();
    return;
  }
  const bootEl = document.getElementById('appBoot');
  if (bootEl) { bootEl.classList.add('is-hidden'); setTimeout(() => bootEl.remove(), 650); }
  window.addEventListener('hashchange', handleRoute);
  await handleRoute();
}

boot();
