// 圣经百科：分类浏览、词条检索、词条详情与相关经文
import { get } from '../api.js';
import { icon, ornament, oliveBranch } from '../icons.js';
import * as UI from '../ui.js';

const CAT_ICON = { '人物': 'users', '地点': 'mapPin', '主题': 'sparkles', '节期与礼仪': 'flame' };
const catIcon = (c) => CAT_ICON[c] || 'book';

export async function renderEncyclopedia(app, { signal }) {
  app.setPageMeta('圣经百科 · ENCYCLOPEDIA', '串起救赎叙事的线索');
  const view = document.getElementById('view');
  view.innerHTML = `<section class="page page-wiki"><div class="page-loading">${ornament()}<p>正在翻开百科词条…</p></div></section>`;
  let data;
  try { data = await get('/encyclopedia', { signal }); } catch (e) {
    if (e.name === 'AbortError') return;
    view.innerHTML = `<section class="page page-wiki"><div class="empty-page">${ornament()}<h1>百科暂时无法载入</h1><p>${UI.esc(e.message)}</p></div></section>`;
    return;
  }
  if (signal.aborted) return;
  const entries = data.entries || [];
  const categories = data.categories || [];
  let activeCat = '全部';
  let keyword = '';

  view.innerHTML = `
  <section class="page page-wiki">
    <header class="section-hero wiki-hero">
      <div class="sh-copy">
        <div class="eyebrow">BIBLE ENCYCLOPEDIA</div>
        <h1>圣经百科</h1>
        <p>人物、地点、主题与节期礼仪——${entries.length} 个词条，像索引一样串起从创世记到启示录的救赎叙事。</p>
        <div class="sh-facts"><span>${icon('users', 15)} 人物 ${categories.find((c) => c.name === '人物')?.count || 0}</span><span>${icon('mapPin', 15)} 地点 ${categories.find((c) => c.name === '地点')?.count || 0}</span><span>${icon('sparkles', 15)} 主题 ${categories.find((c) => c.name === '主题')?.count || 0}</span><span>${icon('flame', 15)} 节期礼仪 ${categories.find((c) => c.name === '节期与礼仪')?.count || 0}</span></div>
      </div>
      <div class="sh-art wiki-art" aria-hidden="true">
        <div class="wa-glow"></div>
        <div class="wa-stack">
          <span class="wa-tile t1">${icon('users', 30)}</span>
          <span class="wa-tile t2">${icon('mapPin', 30)}</span>
          <span class="wa-tile t3">${icon('sparkles', 30)}</span>
          <span class="wa-tile t4">${icon('flame', 30)}</span>
        </div>
        ${oliveBranch('wa-branch')}
      </div>
    </header>

    <div class="wiki-toolbar">
      <div class="wiki-tabs" id="wikiTabs" role="tablist" aria-label="百科分类">
        <button type="button" class="filter-chip is-active" data-cat="全部" role="tab" aria-selected="true">全部<small>${entries.length}</small></button>
        ${categories.map((c) => `<button type="button" class="filter-chip" data-cat="${UI.esc(c.name)}" role="tab" aria-selected="false">${UI.esc(c.name)}<small>${c.count}</small></button>`).join('')}
      </div>
      <div class="wiki-search">${icon('search', 17)}<input id="wikiSearch" type="search" placeholder="搜索词条，如：亚伯拉罕、圣约、逾越节" aria-label="搜索百科词条" autocomplete="off" /></div>
    </div>
    <div id="wikiGrid" class="wiki-grid-wrap"></div>
  </section>`;

  const grid = view.querySelector('#wikiGrid');
  const tabs = view.querySelector('#wikiTabs');
  const searchInput = view.querySelector('#wikiSearch');

  const cardHTML = (e) => `<a class="wiki-card" href="#/encyclopedia/${UI.esc(e.slug)}">
    <div class="wc-top"><span class="wc-cat">${icon(catIcon(e.category), 14)} ${UI.esc(e.category)}</span><span class="wc-arrow">${icon('arrowUpRight', 16)}</span></div>
    <h3 class="wc-name">${UI.esc(e.name)} <span>${UI.esc(e.name_en)}</span></h3>
    <p class="wc-summary">${UI.esc(e.summary)}</p>
    <div class="wc-tags">${(e.tags || []).slice(0, 3).map((t) => `<span>${UI.esc(t)}</span>`).join('')}</div>
  </a>`;

  const groupHTML = (cat) => {
    const list = entries.filter((e) => e.category === cat);
    if (!list.length) return '';
    return `<section class="wiki-group">
      <div class="wiki-group-head"><span class="wgh-icon">${icon(catIcon(cat), 18)}</span><h2>${UI.esc(cat)}</h2><span class="wgh-count">${list.length} 个词条</span><span class="wgh-line"></span></div>
      <div class="wiki-grid">${list.map(cardHTML).join('')}</div>
    </section>`;
  };

  const renderGrid = () => {
    const kw = keyword.trim().toLowerCase();
    let list = entries;
    if (activeCat !== '全部') list = list.filter((e) => e.category === activeCat);
    if (kw) {
      list = list.filter((e) => `${e.name} ${e.name_en} ${e.category} ${(e.tags || []).join(' ')} ${e.summary}`.toLowerCase().includes(kw));
    }
    if (!list.length) {
      grid.innerHTML = `<div class="empty-state"><div class="empty-art">${icon('search', 30)}</div><h3>没有找到相关词条</h3><p>换一个关键词，或选择「全部」分类浏览。</p><button class="btn btn-ghost" type="button" id="wikiReset">清除筛选</button></div>`;
      grid.querySelector('#wikiReset')?.addEventListener('click', () => { keyword = ''; activeCat = '全部'; searchInput.value = ''; tabs.querySelectorAll('[data-cat]').forEach((b) => { const on = b.dataset.cat === '全部'; b.classList.toggle('is-active', on); b.setAttribute('aria-selected', String(on)); }); renderGrid(); });
      return;
    }
    if (activeCat === '全部' && !kw) {
      grid.innerHTML = categories.map((c) => groupHTML(c.name)).join('');
    } else {
      grid.innerHTML = `<div class="wiki-result-meta">${icon('search', 14)} 找到 <b>${list.length}</b> 个词条${kw ? ` · 关键词「${UI.esc(keyword.trim())}」` : ''}</div><div class="wiki-grid">${list.map(cardHTML).join('')}</div>`;
    }
  };

  tabs.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-cat]');
    if (!btn) return;
    activeCat = btn.dataset.cat;
    tabs.querySelectorAll('[data-cat]').forEach((b) => { const on = b === btn; b.classList.toggle('is-active', on); b.setAttribute('aria-selected', String(on)); });
    renderGrid();
  });
  searchInput.addEventListener('input', () => { keyword = searchInput.value; renderGrid(); });
  renderGrid();
}

export async function renderEncyclopediaDetail(app, { signal, slug }) {
  app.setPageMeta('圣经百科 · ENCYCLOPEDIA', '词条');
  const view = document.getElementById('view');
  view.innerHTML = `<section class="page page-wiki-detail"><div class="page-loading">${ornament()}<p>正在展开词条…</p></div></section>`;
  let e;
  try { e = await get(`/encyclopedia/${encodeURIComponent(slug)}`, { signal }); } catch (err) {
    if (err.name === 'AbortError') return;
    view.innerHTML = `<section class="page page-wiki-detail"><div class="empty-page">${ornament()}<h1>没有找到这个词条</h1><p>${UI.esc(err.message)}</p><a class="btn btn-primary" href="#/encyclopedia">${icon('arrowLeft', 16)} 返回圣经百科</a></div></section>`;
    return;
  }
  if (signal.aborted) return;
  app.setPageMeta('圣经百科 · ENCYCLOPEDIA', e.name);

  view.innerHTML = `
  <section class="page page-wiki-detail">
    <a class="back-link" href="#/encyclopedia">${icon('arrowLeft', 15)} 圣经百科</a>
    <div class="wiki-detail-layout">
      <article class="wiki-article">
        <header class="wa-head">
          <div class="wa-cat-chip">${icon(catIcon(e.category), 15)} ${UI.esc(e.category)}</div>
          <h1>${UI.esc(e.name)}</h1>
          <div class="wa-en">${UI.esc(e.name_en)}</div>
          <div class="wa-tags">${(e.tags || []).map((t) => `<span>${UI.esc(t)}</span>`).join('')}</div>
        </header>
        <div class="wa-orn">${ornament()}</div>
        <p class="wa-lead">${UI.esc(e.summary)}</p>

        <section class="wa-scriptures">
          <div class="wa-sec-head"><h2>相关经文</h2><span>${(e.scriptures || []).length} 处 · 和合本（神版）</span></div>
          <div class="wa-scripture-list">
            ${(e.scriptures || []).map((s) => `<div class="wa-scripture">
              <div class="was-mark">${icon('quote', 16)}</div>
              <div class="was-body">
                <p class="was-text">${UI.renderText(s.text || '（和合本此处无对应经文）')}</p>
                <div class="was-foot"><a class="was-ref" href="#/read/${s.book_id}/${s.chapter}?v=${s.verse}">— ${UI.esc(s.label)}</a>
                  <div class="was-actions"><button type="button" class="tv-btn" data-wiki-copy="${UI.esc(s.ref)}"><span>复制</span></button><a class="tv-btn" href="#/read/${s.book_id}/${s.chapter}?v=${s.verse}">${icon('book', 14)}<span>读上下文</span></a></div>
                </div>
              </div>
            </div>`).join('')}
          </div>
          <p class="wa-note">${icon('info', 14)} 范围为节选时，卡片展示该段首节；点击「读上下文」查看完整经文。</p>
        </section>
      </article>

      <aside class="wiki-side">
        ${(e.related || []).length ? `<div class="card wiki-related">
          <div class="eyebrow">RELATED ENTRIES</div>
          <h3>相关词条</h3>
          <div class="wr-list">${e.related.map((r) => `<a class="wr-item" href="#/encyclopedia/${UI.esc(r.slug)}"><span class="wr-ic">${icon(catIcon(r.category), 16)}</span><span class="wr-text"><b>${UI.esc(r.name)}</b><small>${UI.esc(r.name_en)} · ${UI.esc(r.category)}</small></span>${icon('arrowRight', 15)}</a>`).join('')}</div>
        </div>` : ''}
        <div class="card wiki-tip">
          <div class="wt-icon">${icon('lamp', 22)}</div>
          <h3>让话语照进生活</h3>
          <p>读到一个触动你的主题？到「主题经文」中寻找贴近此刻处境的经文。</p>
          <a class="btn btn-primary btn-sm" href="#/topics">${icon('sparkles', 15)} 浏览主题经文</a>
        </div>
        <div class="card wiki-about">
          <div class="eyebrow">ABOUT THIS ENTRY</div>
          <p>词条由本项目编辑整理，依据公有领域圣经文本与教会历代共识编写；书卷作者、年代等含传统观点者已在相关页面注明，仅供学习参考。</p>
        </div>
      </aside>
    </div>
  </section>`;

  view.addEventListener('click', async (ev) => {
    const btn = ev.target.closest('[data-wiki-copy]');
    if (!btn) return;
    const ref = btn.dataset.wikiCopy;
    const s = (e.scriptures || []).find((x) => x.ref === ref);
    if (!s) return;
    const ok = await UI.copyText(`“${UI.stripOuterQuote(s.text)}”\n——${s.label}`);
    app.toast(ok ? '经文已复制' : '复制失败', ok ? 'success' : 'error');
  });
}
