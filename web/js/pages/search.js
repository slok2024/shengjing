// 搜索页：经文检索、直达引用、筛选、分页与搜索历史
import { get, del } from '../api.js';
import { icon, ornament } from '../icons.js';
import * as UI from '../ui.js';

const PAGE_SIZE = 15;

function buildHash({ q = '', version = 'cuvs', testament = 'all', book = '', sort = 'relevance', page = 1 }) {
  const sp = new URLSearchParams();
  if (q) sp.set('q', q);
  if (version && version !== 'cuvs') sp.set('version', version);
  if (testament && testament !== 'all') sp.set('testament', testament);
  if (book) sp.set('book', book);
  if (sort && sort !== 'relevance') sp.set('sort', sort);
  if (page > 1) sp.set('page', page);
  const s = sp.toString();
  return `#/search${s ? '?' + s : ''}`;
}

function readerHref(h) {
  return `#/read/${h.book_id}/${h.chapter}?v=${h.verse}`;
}

export async function renderSearch(app, { query, signal }) {
  const q = (query.get('q') || '').trim();
  const version = query.get('version') || 'cuvs';
  const testament = query.get('testament') || 'all';
  const book = query.get('book') || '';
  const sort = query.get('sort') || 'relevance';
  const page = Math.max(1, Number(query.get('page')) || 1);
  app.setPageMeta('搜索 · SEARCH', q ? `“${q}” 的搜索结果` : '在话语中寻找');
  const view = document.getElementById('view');
  const trans = app.state.bootstrap.translations;
  const books = app.state.books;

  view.innerHTML = `
  <section class="page page-search">
    <header class="search-hero">
      <div class="eyebrow">SEARCH THE SCRIPTURES</div>
      <h1>寻找，就寻见</h1>
      <p>在 ${UI.formatNumber(app.state.stats.cuvs_verses)} 节和合本经文与 ${app.state.stats.translations} 个译本中，寻找此刻需要的一句话。</p>
    </header>
    <form class="search-panel" id="searchForm" role="search" autocomplete="off">
      <div class="search-main">
        <span class="sm-icon">${icon('search', 22)}</span>
        <input id="searchInput" type="search" name="q" value="${UI.esc(q)}" placeholder="输入关键词，例如：恩典、平安、神爱世人、约 3:16" aria-label="搜索关键词" maxlength="100" />
        <button class="btn btn-primary search-submit" type="submit">${icon('search', 17)} 搜索</button>
      </div>
      <div class="search-filters">
        <label class="sf-item"><span>译本</span><select id="fVersion">
          <option value="all">全部中英译本</option>
          ${trans.filter((t) => t.searchable).map((t) => `<option value="${t.code}" ${version === t.code ? 'selected' : ''}>${UI.esc(t.short)} · ${UI.esc(t.language)}</option>`).join('')}
          ${trans.filter((t) => !t.searchable).map((t) => `<option value="${t.code}" ${version === t.code ? 'selected' : ''}>${UI.esc(t.short)}</option>`).join('')}
        </select></label>
        <label class="sf-item"><span>范围</span><select id="fScope">
          <option value="all" ${testament === 'all' ? 'selected' : ''}>全本圣经</option>
          <option value="ot" ${testament === 'ot' ? 'selected' : ''}>旧约（39 卷）</option>
          <option value="nt" ${testament === 'nt' ? 'selected' : ''}>新约（27 卷）</option>
        </select></label>
        <label class="sf-item"><span>书卷</span><select id="fBook">
          <option value="">全部书卷</option>
          ${books.map((b) => `<option value="${b.id}" ${String(b.id) === String(book) ? 'selected' : ''}>${UI.esc(b.name)}</option>`).join('')}
        </select></label>
        <label class="sf-item"><span>排序</span><select id="fSort">
          <option value="relevance" ${sort === 'relevance' ? 'selected' : ''}>相关度优先</option>
          <option value="canonical" ${sort === 'canonical' ? 'selected' : ''}>正典次序</option>
        </select></label>
      </div>
      <div class="search-syntax">
        <span class="ss-label">${icon('sparkles', 14)} 搜索语法</span>
        <button type="button" class="ss-chip" data-syntax='"神爱世人"'><code>"神爱世人"</code> 连续短语</button>
        <button type="button" class="ss-chip" data-syntax="神 爱"><code>神 爱</code> 同时包含</button>
        <button type="button" class="ss-chip" data-syntax="平安 OR 盼望"><code>平安 OR 盼望</code> 任一</button>
        <button type="button" class="ss-chip" data-syntax="神 -耶稣"><code>神 -耶稣</code> 排除</button>
      </div>
    </form>
    <div id="searchContent" class="search-content"></div>
  </section>`;

  const form = view.querySelector('#searchForm');
  const input = view.querySelector('#searchInput');
  const fVersion = view.querySelector('#fVersion');
  const fScope = view.querySelector('#fScope');
  const fBook = view.querySelector('#fBook');
  const fSort = view.querySelector('#fSort');
  const content = view.querySelector('#searchContent');

  const navigateWith = (overrides = {}) => {
    app.navigate(buildHash({ q: input.value.trim(), version: fVersion.value, testament: fScope.value, book: fBook.value, sort: fSort.value, page: 1, ...overrides }));
  };
  form.addEventListener('submit', (e) => { e.preventDefault(); navigateWith(); });
  for (const sel of [fVersion, fScope, fBook, fSort]) sel.addEventListener('change', () => navigateWith());
  view.querySelectorAll('[data-syntax]').forEach((btn) => btn.addEventListener('click', () => {
    const syn = btn.dataset.syntax;
    input.value = input.value.trim() ? `${input.value.trim()} ${syn}` : syn;
    input.focus();
    input.setSelectionRange(input.value.length, input.value.length);
  }));

  const bindQuickSearch = (root) => {
    root.querySelectorAll('[data-q]').forEach((el) => el.addEventListener('click', () => {
      const text = el.dataset.q;
      app.navigate(buildHash({ q: text }));
    }));
  };

  /* ---------- 无关键词：发现与历史 ---------- */
  if (!q) {
    content.innerHTML = `
      <div class="search-discovery">
        <section class="card sd-card">
          <div class="sd-head"><div><div class="eyebrow">POPULAR</div><h3>大家都在寻找</h3></div>${icon('sparkles', 22)}</div>
          <div class="hot-cloud">${app.HOT_SEARCHES.map((h) => `<button type="button" class="hot-word" data-q="${UI.esc(h)}">${UI.esc(h)}</button>`).join('')}</div>
          <p class="sd-tip">${icon('lightbulb', 15)} 也可以直接输入经文出处，如 <button type="button" class="inline-ref" data-goto-ref="约 3:16">约 3:16</button> 或 <button type="button" class="inline-ref" data-goto-ref="诗篇 23">诗篇 23</button>。</p>
        </section>
        <section class="card sd-card">
          <div class="sd-head"><div><div class="eyebrow">RECENT</div><h3>最近搜索</h3></div><button type="button" class="link-btn" id="clearHistory">${icon('trash', 14)} 清空记录</button></div>
          <div id="historyList" class="history-list"><div class="mini-loading">正在读取记录…</div></div>
        </section>
        <section class="search-quote-panel">${ornament()}<blockquote>“寻找，就寻见；叩门，就给你们开门。”</blockquote><cite>— 马太福音 7:7</cite></section>
      </div>`;
    bindQuickSearch(content);
    content.querySelector('#clearHistory')?.addEventListener('click', async () => {
      try { await del('/search/history'); app.toast('搜索记录已清空', 'success'); loadHistory(); } catch (e) { app.toast(e.message, 'error'); }
    });
    const loadHistory = async () => {
      const box = content.querySelector('#historyList');
      if (!box) return;
      try {
        const res = await get('/search/history?limit=8', { signal });
        if (!res.items.length) {
          box.innerHTML = `<div class="history-empty">${icon('clock', 18)}<span>还没有搜索记录，试试上方的热门关键词。</span></div>`;
          return;
        }
        box.innerHTML = res.items.map((h, i) => `<button type="button" class="history-item" data-q="${UI.esc(h.query)}">
          <span class="hi-idx">${String(i + 1).padStart(2, '0')}</span>
          <span class="hi-main"><b>${UI.esc(h.query)}</b><small>${UI.esc((app.trans(h.scope)?.short) || (h.scope === 'all' ? '全部译本' : h.scope))} · ${h.results} 节结果 · ${h.took_ms.toFixed(2)} ms</small></span>
          <span class="hi-time">${UI.esc(UI.formatDateTime(h.created_at))}</span>
          ${icon('arrowUpRight', 15)}
        </button>`).join('');
        bindQuickSearch(box);
      } catch (e) {
        if (e.name === 'AbortError') return;
        box.innerHTML = `<div class="history-empty">${icon('alert', 16)}<span>记录载入失败</span></div>`;
      }
    };
    loadHistory();
    return;
  }

  /* ---------- 有关键词：搜索 ---------- */
  content.innerHTML = `<div class="search-loading"><div class="sl-bar"><i></i><i></i><i></i><i></i></div><p>正在经文中寻找“${UI.esc(q)}”…</p></div>`;
  const offset = (page - 1) * PAGE_SIZE;
  const params = new URLSearchParams({ q, version, limit: String(PAGE_SIZE), offset: String(offset), sort });
  if (book) params.set('book', book); else if (testament !== 'all') params.set('testament', testament);
  let res;
  try {
    res = await get(`/search?${params.toString()}`, { signal });
  } catch (e) {
    if (e.name === 'AbortError') return;
    content.innerHTML = `<div class="card search-error">${icon('alert', 24)}<h3>搜索暂时不可用</h3><p>${UI.esc(e.message || '请稍后再试')}</p><button class="btn btn-ghost" type="button" data-action="reload-app">${icon('refresh', 16)} 重试</button></div>`;
    return;
  }
  if (signal.aborted) return;

  const terms = UI.queryTerms(q);
  const items = res.results || [];
  const totalPages = Math.max(1, Math.ceil(res.total / PAGE_SIZE));
  const verObj = app.trans(version);
  const verLabel = version === 'all' ? '全部中英译本' : `${verObj?.short || version}`;
  const scopeLabel = book ? (app.book(Number(book))?.name || '所选书卷') : testament === 'ot' ? '旧约' : testament === 'nt' ? '新约' : '全本圣经';

  // 解析条件描述
  const condText = (res.parsed?.groups || []).map((g) => {
    const must = g.must.map((t) => `<span class="cond-term">${UI.esc(t)}</span>`).join('<i>+</i>');
    const not = g.not.length ? `<small>排除 ${g.not.map((t) => UI.esc(t)).join('、')}</small>` : '';
    return `<span class="cond-group">${must}${not}</span>`;
  }).join('<span class="cond-or">OR</span>');

  let html = '';
  if (res.reference) {
    const r = res.reference;
    const href = r.kind === 'book' ? `#/read/${r.book_id}/1` : `#/read/${r.book_id}/${r.chapter}${r.verse ? `?v=${r.verse}` : ''}`;
    const sub = r.kind === 'book' ? '整卷书' : r.verse ? `第 ${r.chapter} 章 ${r.verse}${r.end_verse > r.verse ? `–${r.end_verse}` : ''} 节` : `第 ${r.chapter} 章`;
    html += `<a class="ref-card" href="${href}">
      <div class="ref-ic">${icon('compass', 24)}</div>
      <div class="ref-main"><div class="ref-eyebrow">DIRECT REFERENCE · 直达经文</div><div class="ref-title">${UI.esc(r.label)}</div><div class="ref-sub">${UI.esc(r.book_code)} · ${sub}</div></div>
      <div class="ref-go">打开经文 ${icon('arrowRight', 17)}</div>
    </a>`;
  }

  html += `<div class="sr-meta">
    <div class="sr-meta-left"><span class="sr-count"><b>${UI.formatNumber(res.total)}</b> 节经文</span><span class="sr-dot">·</span><span class="sr-time">用时 <b>${res.took_ms.toFixed(2)} ms</b></span><span class="sr-dot">·</span><span>${UI.esc(verLabel)}</span><span class="sr-dot">·</span><span>${UI.esc(scopeLabel)}</span></div>
    <div class="sr-cond">${condText}</div>
  </div>`;

  if (!items.length) {
    if (!res.reference) {
      html += `<div class="empty-state search-empty">
        <div class="empty-art">${icon('search', 32)}</div>
        <h3>没有找到“${UI.esc(q)}”</h3>
        <p>${book || testament !== 'all' ? '当前筛选范围内没有匹配，试试放宽范围或译本。' : '可以尝试更短的关键词、检查错别字，或使用上面的搜索语法。'}</p>
        <div class="empty-actions">
          ${(book || testament !== 'all' || version !== 'cuvs') ? `<button class="btn btn-primary" type="button" data-q="${UI.esc(q)}">${icon('refresh', 16)} 在全部和合本经文中搜索</button>` : ''}
        </div>
        <div class="empty-hot">${app.HOT_SEARCHES.slice(0, 6).map((h) => `<button type="button" class="chip chip-btn" data-q="${UI.esc(h)}">${UI.esc(h)}</button>`).join('')}</div>
      </div>`;
    }
  } else {
    html += `<div class="result-list">${items.map((h) => `
      <a class="result-card" href="${readerHref(h)}">
        <div class="rc-side"><span class="rc-book">${UI.esc(h.book_short)}</span><span class="rc-ch">${h.chapter}:${h.verse}</span></div>
        <div class="rc-main">
          <div class="rc-top"><span class="rc-ref">${UI.esc(h.ref)}</span><span class="rc-ver">${UI.esc(h.version_short)}</span></div>
          <p class="rc-text">${UI.renderText(h.text, terms)}</p>
        </div>
        <span class="rc-arrow">${icon('arrowUpRight', 18)}</span>
      </a>`).join('')}</div>`;
    if (totalPages > 1) {
      const base = { q, version, testament, book, sort };
      html += `<nav class="pagination" aria-label="搜索结果分页">
        <button type="button" class="page-btn" data-page="${page - 1}" ${page <= 1 ? 'disabled' : ''}>${icon('chevronLeft', 16)} 上一页</button>
        <span class="page-info"><b>${page}</b> / ${totalPages} 页</span>
        <button type="button" class="page-btn" data-page="${page + 1}" ${page >= totalPages ? 'disabled' : ''}>下一页 ${icon('chevronRight', 16)}</button>
      </nav>`;
    }
  }
  content.innerHTML = html;
  bindQuickSearch(content);
  content.querySelectorAll('[data-page]').forEach((btn) => btn.addEventListener('click', () => {
    if (btn.disabled) return;
    const p = Number(btn.dataset.page);
    if (p >= 1 && p <= totalPages) app.navigate(buildHash({ q, version, testament, book, sort, page: p }));
  }));
  content.querySelectorAll('[data-goto-ref]').forEach((el) => el.addEventListener('click', async () => {
    try {
      const r = await get(`/resolve?q=${encodeURIComponent(el.dataset.gotoRef)}`);
      app.navigate(r.kind === 'book' ? `#/read/${r.book_id}/1` : `#/read/${r.book_id}/${r.chapter}${r.verse ? `?v=${r.verse}` : ''}`);
    } catch (err) { app.toast(err.message || '无法解析引用', 'error'); }
  }));
}
