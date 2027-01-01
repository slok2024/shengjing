// 首页 · 今日
import { get } from '../api.js';
import { icon, ornament, heroArt, oliveBranch, topicIcon } from '../icons.js';
import * as UI from '../ui.js';

const CATEGORY_ORDER = ['律法书', '历史书', '智慧诗歌', '大先知书', '小先知书', '福音书', '教会历史', '保罗书信', '普通书信', '启示录'];

function journeyRing(percent) {
  const pct = Math.max(0, Math.min(100, Number(percent) || 0));
  const r = 46, c = 2 * Math.PI * r;
  const off = c * (1 - pct / 100);
  return `<svg class="ring" viewBox="0 0 120 120" role="img" aria-label="已读 ${pct}%">
    <circle cx="60" cy="60" r="${r}" class="ring-track"/>
    <circle cx="60" cy="60" r="${r}" class="ring-fill" stroke-dasharray="${c.toFixed(2)}" stroke-dashoffset="${off.toFixed(2)}"/>
    <text x="60" y="57" class="ring-num">${Math.round(pct)}<tspan class="ring-pct">%</tspan></text>
    <text x="60" y="76" class="ring-label">全本进度</text>
  </svg>`;
}

export async function renderHome(app, { signal }) {
  app.setPageMeta('今日 · TODAY', '愿你的话今日光照你');
  const view = document.getElementById('view');
  view.innerHTML = `<section class="page page-home"><div class="home-skeleton">${ornament()}<p>正在预备今日的经文…</p></div></section>`;

  let daily = app.state.daily, plans = [];
  let user = app.state.user;
  try {
    const [d, p, u] = await Promise.all([
      get('/daily', { signal }), get('/plans', { signal }), get('/user/summary', { signal }),
    ]);
    daily = d || daily; plans = p?.plans || []; user = u || user;
    app.state.daily = daily; app.state.user = user; app.state.plans = plans;
  } catch (e) {
    if (e.name === 'AbortError') throw e;
    try { const p = await get('/plans', { signal }); plans = p.plans || []; } catch (e2) { if (e2.name === 'AbortError') throw e2; }
  }
  if (!daily) { view.innerHTML = `<section class="page"><div class="empty-page"><h1>暂无金句</h1></div></section>`; return; }

  const last = user?.last_read;
  const primaryHref = last ? `#/read/${last.book_id}/${last.chapter}` : '#/read/1/1';
  const primaryLabel = last ? '继续阅读' : '开始读经';
  const primarySub = last ? `· ${last.label}` : '· 创世记 1';
  const dailyVerseText = UI.stripOuterQuote(daily.text);
  const dailyHref = `#/read/${daily.book_id}/${daily.chapter}?v=${daily.verse}`;
  const activePlan = plans.find((p) => p.started && !p.finished) || null;
  const featured = plans.find((p) => p.id === 'bible-365') || plans[0] || null;
  const s = app.state.stats;

  const particles = Array.from({ length: 16 }).map((_, i) => `<i style="--x:${(i * 37 + 11) % 96}%;--y:${(i * 53 + 17) % 92}%;--d:${(i % 7) * 1.1 + 0.6}s;--s:${2 + (i % 4)}px;--o:${0.18 + (i % 5) * 0.08}"></i>`).join('');

  const planCard = activePlan ? `
    <div class="card plan-widget has-plan">
      <div class="pw-top"><span class="eyebrow">正在进行的计划</span>${icon('calendar', 19)}</div>
      <h3 class="pw-title">${UI.esc(activePlan.title)}</h3>
      <div class="pw-sub">${UI.esc(activePlan.subtitle)}</div>
      <div class="pw-today">
        <span class="pw-day">第 ${activePlan.today_day} 天 / 共 ${activePlan.days} 天</span>
        <b>${UI.esc(activePlan.today_title || '今日阅读')}</b>
      </div>
      <div class="bar"><i style="width:${Math.min(100, activePlan.percent)}%"></i></div>
      <div class="pw-meta"><span>已完成 ${activePlan.completed_days} 天 · ${Math.round(activePlan.percent)}%</span>${activePlan.today_done ? `<span class="done-tag">${icon('checkCircle', 15)} 今日已完成</span>` : `<span class="todo-tag">今日待读</span>`}</div>
      <div class="pw-actions">
        <a class="btn btn-primary btn-sm" href="#/plans/${activePlan.id}">${activePlan.today_done ? '查看计划' : '继续今日阅读'} ${icon('arrowRight', 16)}</a>
        <a class="link-btn" href="#/plans">全部计划</a>
      </div>
    </div>` : featured ? `
    <div class="card plan-widget">
      <div class="pw-top"><span class="eyebrow">推荐读经计划</span>${icon('calendar', 19)}</div>
      <h3 class="pw-title">${UI.esc(featured.title)}</h3>
      <div class="pw-sub">${UI.esc(featured.subtitle)}</div>
      <p class="pw-desc">${UI.esc(featured.description)}</p>
      <div class="pw-actions">
        <a class="btn btn-primary btn-sm" href="#/plans/${featured.id}">查看计划 ${icon('arrowRight', 16)}</a>
        <a class="link-btn" href="#/plans">探索 ${s.plans} 个计划</a>
      </div>
    </div>` : '';

  view.innerHTML = `
  <section class="page page-home">
    <div class="hero">
      <div class="hero-bg" aria-hidden="true">
        <div class="hero-beam beam-a"></div><div class="hero-beam beam-b"></div>
        <div class="hero-stars">${Array.from({ length: 34 }).map((_, i) => `<i style="--x:${(i * 29 + 7) % 100}%;--y:${(i * 17 + 5) % 70}%;--d:${(i % 5) * 0.8}s"></i>`).join('')}</div>
      </div>
      <div class="hero-copy">
        <div class="hero-eyebrow"><span class="hero-eyebrow-line"></span>DAILY LIGHT · 今日金句</div>
        <div class="hero-date">${UI.esc(daily.date_label || '')}</div>
        <blockquote class="hero-verse">
          <span class="hero-quote-mark" aria-hidden="true">“</span>
          <span class="hero-verse-text">${UI.renderText(dailyVerseText)}</span>
        </blockquote>
        <div class="hero-ref-row">
          <span class="hero-ref">— ${UI.esc(daily.ref)}</span>
          <button class="hero-mini" type="button" id="heroCopyDaily" title="复制金句" aria-label="复制今日金句">${icon('copy', 15)}</button>
          <button class="hero-mini" type="button" id="heroPosterDaily" title="生成经文卡片" aria-label="生成今日金句卡片">${icon('image', 15)}</button>
        </div>
        <p class="hero-note">${UI.esc(daily.note || '')}</p>
        <div class="hero-actions">
          <a class="btn btn-gold btn-lg" href="${primaryHref}">${icon(last ? 'book' : 'play', 18)}<span>${primaryLabel} <em>${UI.esc(primarySub)}</em></span></a>
          <a class="btn btn-ghost-light btn-lg" href="${dailyHref}">${icon('arrowUpRight', 17)} 打开今日经文</a>
        </div>
      </div>
      <div class="hero-art" aria-hidden="true">
        <div class="hero-halo"></div>
        ${heroArt()}
      </div>
      <div class="hero-particles" aria-hidden="true">${particles}</div>
      <div class="hero-stats">
        <div><b>${s.books}</b><span>卷书</span></div><i></i>
        <div><b>${UI.formatNumber(s.chapters)}</b><span>章</span></div><i></i>
        <div><b>${UI.formatNumber(s.cuvs_verses)}</b><span>节和合本经文</span></div><i></i>
        <div><b>${s.translations}</b><span>个译本</span></div><i></i>
        <div><b>${(s.cross_refs / 10000).toFixed(1)}<small>万</small></b><span>条交叉引用</span></div>
      </div>
    </div>

    <div class="home-grid">
      <div class="card journey-card">
        <div class="jc-head"><div><span class="eyebrow">YOUR JOURNEY</span><h2>你的读经旅程</h2></div><a class="link-btn" href="#/library">我的书房 ${icon('arrowRight', 14)}</a></div>
        <div class="jc-body">
          <div class="jc-ring">${journeyRing(user?.percent || 0)}</div>
          <div class="jc-stats">
            <div class="jc-main"><b>${UI.formatNumber(user?.chapters_read || 0)}</b><span>/ ${UI.formatNumber(user?.chapters_total || 1189)} 章已读</span></div>
            <div class="jc-mini">
              <div><b>${user?.streak || 0}</b><span>连续读经天数</span></div>
              <div><b>${user?.today_chapters || 0}</b><span>今日已读章数</span></div>
              <div><b>${user?.bookmarks || 0}</b><span>书签</span></div>
              <div><b>${user?.notes || 0}</b><span>笔记</span></div>
            </div>
          </div>
        </div>
        <div class="jc-foot">
          ${last ? `<span>${icon('bookmark', 15)} 上次读到 <b>${UI.esc(last.label)}</b></span><a class="link-btn" href="#/read/${last.book_id}/${last.chapter}">继续阅读 ${icon('arrowRight', 14)}</a>` : `<span>${icon('sprout', 15)} 旅程尚未开始，今天就是最好的日子。</span><a class="link-btn" href="#/read/1/1">从创世记开始 ${icon('arrowRight', 14)}</a>`}
        </div>
      </div>
      ${planCard}
    </div>

    <section class="home-section">
      <div class="section-head">
        <div><span class="eyebrow">EXPLORE</span><h2>在话语里更深一处</h2></div>
        <p class="section-sub">从主题、人物到原文译本，为每一次查考预备路径。</p>
      </div>
      <div class="feature-grid">
        <a class="feature-card fc-topics" href="#/topics">
          <div class="fc-art" aria-hidden="true">${icon('sparkles', 22)}<span>${oliveBranch('fc-branch')}</span></div>
          <div class="fc-kicker">按需取用</div>
          <h3>主题经文</h3>
          <p>在安慰、盼望、力量与爱中，找到此刻需要的那一句话。</p>
          <div class="fc-chips">${['安慰', '盼望', '力量', '平安', '恩典', '爱'].map((t) => `<span>${t}</span>`).join('')}</div>
          <div class="fc-more"><b>${app.state.stats.topics}</b> 个主题 · <b>${app.state.stats.topics * 10}</b> 节经文 ${icon('arrowUpRight', 17)}</div>
        </a>
        <a class="feature-card fc-wiki" href="#/encyclopedia">
          <div class="fc-icon">${icon('landmark', 24)}</div>
          <div class="fc-kicker">人物 · 地点 · 主题 · 节期</div>
          <h3>圣经百科</h3>
          <p>从亚伯拉罕到拔摩岛，${app.state.stats.encyclopedia} 个词条串起救赎叙事。</p>
          <div class="fc-more"><b>${app.state.stats.encyclopedia}</b> 个词条 ${icon('arrowUpRight', 17)}</div>
        </a>
        <a class="feature-card fc-parallel" href="#/read/43/3?versions=cuvs,cuvt,kjv,tr">
          <div class="fc-icon">${icon('columns', 24)}</div>
          <div class="fc-kicker">七译本 · 逐节对齐</div>
          <h3>平行对照</h3>
          <p>和合本简繁、KJV、WEB、ASV 与希腊文、希伯来文原文同屏阅读。</p>
          <div class="fc-langs"><span>和合本</span><span>繁體</span><span>KJV</span><span>WEB</span><span>ASV</span><span>Ελληνικά</span><span>עברית</span></div>
          <div class="fc-more">打开约翰福音 3 章对照 ${icon('arrowUpRight', 17)}</div>
        </a>
      </div>
    </section>

    <section class="home-section books-section">
      <div class="section-head">
        <div><span class="eyebrow">THE 66 BOOKS</span><h2>六十六卷 · 从创世到启示</h2></div>
        <p class="section-sub">点击任意书卷，展开卷首导读与章节。</p>
      </div>
      <div class="book-filters" id="bookFilters" role="tablist" aria-label="按类别筛选书卷"></div>
      <div class="book-grid" id="homeBookGrid"></div>
    </section>

    <section class="home-banner">
      <div class="hb-glow" aria-hidden="true"></div>
      <div class="hb-art" aria-hidden="true">${oliveBranch('hb-branch')}</div>
      <div class="hb-copy">
        <span class="eyebrow light">A WORD FOR THE ROAD</span>
        <h2>“你的话是我脚前的灯，<br>是我路上的光。”</h2>
        <p>不知道从哪里读起？让一节经文成为今天的开始。</p>
      </div>
      <div class="hb-actions">
        <button class="btn btn-gold" type="button" id="homeRandomBtn">${icon('shuffle', 17)} 领受一节经文</button>
        <button class="btn btn-ghost-light" type="button" id="homeHelpBtn">${icon('keyboard', 17)} 快捷键</button>
      </div>
    </section>

    <footer class="app-footer">
      <span>圣言 · 中文圣经研读 <em>v${UI.esc(app.state.app?.version || '1.0.0')}</em></span>
      <span>你的话是我脚前的灯，是我路上的光 · 诗篇 119:105</span>
    </footer>
  </section>`;

  // Hero 小按钮
  view.querySelector('#heroCopyDaily')?.addEventListener('click', async () => {
    const ok = await UI.copyText(`“${dailyVerseText}”\n——${daily.ref}`);
    app.toast(ok ? '今日金句已复制' : '复制失败', ok ? 'success' : 'error');
  });
  view.querySelector('#heroPosterDaily')?.addEventListener('click', () => app.openPoster({ reference: daily.ref, text: daily.text }));
  view.querySelector('#homeRandomBtn')?.addEventListener('click', () => app.openRandomVerse());
  view.querySelector('#homeHelpBtn')?.addEventListener('click', () => app.openShortcuts());

  // 书卷筛选与网格
  const filtersEl = view.querySelector('#bookFilters');
  const gridEl = view.querySelector('#homeBookGrid');
  const books = app.state.books || [];
  const categories = ['全部', ...CATEGORY_ORDER.filter((c) => books.some((b) => b.category === c))];
  let activeCat = '全部';
  const renderFilters = () => {
    filtersEl.innerHTML = categories.map((c) => {
      const n = c === '全部' ? books.length : books.filter((b) => b.category === c).length;
      return `<button type="button" class="filter-chip ${c === activeCat ? 'is-active' : ''}" role="tab" aria-selected="${c === activeCat}" data-cat="${UI.esc(c)}">${UI.esc(c)}<small>${n}</small></button>`;
    }).join('');
  };
  const renderBooks = () => {
    const list = activeCat === '全部' ? books : books.filter((b) => b.category === activeCat);
    gridEl.innerHTML = list.map((b, i) => `
      <button type="button" class="book-card" data-book-id="${b.id}" style="--i:${Math.min(i, 14)}" aria-label="查看${UI.esc(b.name)}导读">
        <span class="bc-num">${String(b.id).padStart(2, '0')}</span>
        <span class="bc-body"><span class="bc-name">${UI.esc(b.name)}</span><span class="bc-en">${UI.esc(b.en)}</span></span>
        <span class="bc-meta"><span>${UI.esc(b.category.replace('书', ''))}</span><span>${b.chapters} 章</span></span>
        <span class="bc-arrow">${icon('arrowUpRight', 15)}</span>
      </button>`).join('');
  };
  renderFilters(); renderBooks();
  filtersEl.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-cat]');
    if (!btn) return;
    activeCat = btn.dataset.cat; renderFilters(); renderBooks();
  });
  gridEl.addEventListener('click', (e) => {
    const card = e.target.closest('[data-book-id]');
    if (card) app.openBookIntro(Number(card.dataset.bookId));
  });
}
