// 读经页：单栏 / 平行对照、交叉引用、书签、高亮、笔记、卡片、朗读与专注模式
import { get, post } from '../api.js';
import { icon, ornament, oliveBranch } from '../icons.js';
import * as UI from '../ui.js';
import { prefs, savePrefs } from '../ui.js';

const HL = ['gold', 'rose', 'sage', 'sky', 'violet'];
const HL_NAME = { gold: '金黄', rose: '玫瑰', sage: '鼠尾草绿', sky: '天蓝', violet: '紫罗兰' };
const THEMES = [
  { id: 'parchment', name: '晨光', color: '#f7f1e3' },
  { id: 'white', name: '素纸', color: '#fffdf9' },
  { id: 'sepia', name: '护眼', color: '#efe2c8' },
  { id: 'night', name: '夜幕', color: '#121826' },
];
const SPEECH_LANG = { cuvs: 'zh-CN', cuvt: 'zh-CN', kjv: 'en-US', web: 'en-US', asv: 'en-US', tr: 'el-GR', wlc: 'he-IL' };
const TOPBAR_H = 68;
const WIDE_BREAK = 1380;

export async function renderReader(app, ctx) {
  const { signal } = ctx;
  const view = document.getElementById('view');
  let book = app.book(ctx.bookId);
  if (!book) {
    const lr = app.state.user?.last_read;
    const target = lr ? `#/read/${lr.book_id}/${lr.chapter}` : '#/read/1/1';
    app.navigate(target);
    return;
  }
  let chapter = Number(ctx.chapter) || 1;
  if (chapter < 1 || chapter > book.chapters) {
    app.navigate(`#/read/${book.id}/1`);
    return;
  }

  const allTrans = app.state.bootstrap.translations;
  const transByCode = Object.fromEntries(allTrans.map((t) => [t.code, t]));
  // 清理版本偏好
  prefs.versions = [...new Set((prefs.versions || []).filter((c) => transByCode[c]))];
  if (!prefs.versions.length) prefs.versions = ['cuvs', 'kjv', 'web'];
  prefs.versions = prefs.versions.slice(0, 4);
  // 支持通过 URL 指定对照译本（如 ?versions=cuvs,cuvt,kjv,tr）
  const qVersions = ctx.query.get('versions');
  if (qVersions) {
    const picked = [...new Set(qVersions.split(',').map((s) => s.trim().toLowerCase()).filter((c) => transByCode[c]))].slice(0, 4);
    if (picked.length) {
      prefs.versions = picked;
      prefs.parallel = picked.length > 1;
      savePrefs();
    }
  }
  const hasT = (t) => (book.testament === 'OT' ? t.has_ot : t.has_nt);
  const eligiblePrefs = () => prefs.versions.map((c) => transByCode[c]).filter((t) => t && hasT(t));

  const R = {
    book, chapter, shell: null, passage: null, ann: { bookmarks: [], highlights: {}, notes: {} },
    bookmarkSet: new Set(), maps: [], effective: [], primaryCode: 'cuvs', selected: 0,
    navBookId: book.id, navTab: book.testament, xrefs: null, xrefReq: 0, speaking: false,
    recorded: false, pop: null, focus: false, loading: true,
  };
  const isNarrow = () => window.innerWidth < WIDE_BREAK;
  let navOpen = !isNarrow() && prefs.navOpen !== false;
  let asideOpen = !isNarrow() && prefs.asideOpen !== false;

  function effectiveVersions() {
    let list;
    if (prefs.parallel) {
      list = eligiblePrefs();
      if (!list.length) list = [transByCode.cuvs];
    } else {
      const primary = eligiblePrefs()[0] || transByCode.cuvs;
      list = [primary];
    }
    return list;
  }

  function labelFor(v, endV) {
    endV = endV || v;
    return `${book.name} ${chapter}:${v}${endV > v ? `-${endV}` : ''}`;
  }
  function baseText(v) { return R.maps[0]?.get(v) || ''; }

  function syncHash(selected) {
    const params = new URLSearchParams();
    if (selected) params.set('v', String(selected));
    const q = params.toString();
    history.replaceState(null, '', `#/read/${book.id}/${chapter}${q ? `?${q}` : ''}`);
  }

  function closePopovers() {
    R.pop = null;
    view.querySelectorAll('.popover.is-open').forEach((p) => p.classList.remove('is-open'));
    view.querySelectorAll('[data-pop].is-open').forEach((b) => b.classList.remove('is-open'));
  }

  /* ---------- 加载数据 ---------- */
  async function loadPassage() {
    R.effective = effectiveVersions();
    R.primaryCode = R.effective[0].code;
    const res = await get(`/passage?book=${book.id}&chapter=${chapter}&versions=${R.effective.map((t) => t.code).join(',')}`, { signal });
    R.passage = res;
    R.maps = res.versions.map((v) => new Map(v.verses.map((x) => [x.v, x.text])));
    // 主译本不可用时兜底
    if (!res.versions[0]?.available) {
      const fallback = app.state.transByCode.cuvs;
      R.effective = [fallback]; R.primaryCode = 'cuvs';
      const res2 = await get(`/passage?book=${book.id}&chapter=${chapter}&versions=cuvs`, { signal });
      R.passage = res2; R.maps = res2.versions.map((v) => new Map(v.verses.map((x) => [x.v, x.text])));
    }
    R.loading = false;
  }

  async function loadAnnotations() {
    try {
      const a = await get(`/annotations?book=${book.id}&chapter=${chapter}`, { signal });
      R.ann = { bookmarks: a.bookmarks || [], highlights: a.highlights || {}, notes: a.notes || {} };
      R.bookmarkSet = new Set(R.ann.bookmarks);
    } catch (e) { if (e.name === 'AbortError') throw e; }
  }

  /* ---------- 渲染：整页骨架 ---------- */
  function shellHTML() {
    return `<div class="reader-shell ${navOpen ? 'nav-open' : ''} ${asideOpen ? 'aside-open' : ''} ${prefs.parallel ? 'is-parallel' : ''}" data-reader-theme="${UI.esc(prefs.readerTheme)}">
      <aside class="reader-nav" aria-label="书卷目录">
        <div class="rn-head"><span class="rn-title">${icon('book', 16)} 书卷目录</span><button class="icon-btn rn-close" type="button" data-r="toggle-nav" aria-label="关闭目录">${icon('x', 18)}</button></div>
        <div class="rn-tabs" role="tablist">
          <button type="button" class="rn-tab ${R.navTab === 'OT' ? 'is-active' : ''}" data-r="nav-tab" data-test="OT" role="tab" aria-selected="${R.navTab === 'OT'}">旧约<small>39</small></button>
          <button type="button" class="rn-tab ${R.navTab === 'NT' ? 'is-active' : ''}" data-r="nav-tab" data-test="NT" role="tab" aria-selected="${R.navTab === 'NT'}">新约<small>27</small></button>
        </div>
        <div class="rn-list" id="rnList"></div>
      </aside>
      <div class="reader-stage">
        <div class="reader-toolbar" id="readerToolbar"></div>
        <article class="reader-paper" id="readerPaper" aria-live="polite"></article>
      </div>
      <aside class="reader-aside" aria-label="研读旁注" id="readerAside"></aside>
      <div class="reader-scrim" data-r="close-panels" aria-hidden="true"></div>
      <div class="reader-dock" id="verseDock" aria-live="polite"></div>
    </div>`;
  }

  /* ---------- 渲染：目录 ---------- */
  function navListHTML() {
    const list = app.state.books.filter((b) => b.testament === R.navTab);
    return list.map((b) => {
      const expanded = b.id === R.navBookId;
      const chips = expanded ? `<div class="rn-chapters">${Array.from({ length: b.chapters }, (_, i) => i + 1).map((n) => `<button type="button" class="rn-ch ${b.id === book.id && n === chapter ? 'is-current' : ''}" data-nav-chapter="${b.id}:${n}" aria-label="${UI.esc(b.name)}第${n}章">${n}</button>`).join('')}</div>` : '';
      return `<div class="rn-book ${expanded ? 'is-expanded' : ''}">
        <button type="button" class="rn-book-head" data-nav-book="${b.id}" aria-expanded="${expanded}">
          <span class="rn-book-name">${UI.esc(b.name)}</span><span class="rn-book-meta">${b.chapters} 章</span>${icon(expanded ? 'chevronUp' : 'chevronDown', 15)}
        </button>${chips}
      </div>`;
    }).join('');
  }

  function renderNavList() {
    const box = view.querySelector('#rnList');
    if (!box) return;
    box.innerHTML = navListHTML();
    view.querySelectorAll('.rn-tab').forEach((b) => {
      const on = b.dataset.test === R.navTab;
      b.classList.toggle('is-active', on); b.setAttribute('aria-selected', String(on));
    });
    const cur = box.querySelector('.rn-ch.is-current');
    if (cur) {
      const top = cur.offsetTop - box.clientHeight / 2 + cur.offsetHeight;
      box.scrollTop = Math.max(0, top);
    }
  }

  /* ---------- 渲染：工具栏 ---------- */
  function toolbarHTML() {
    const primary = transByCode[R.primaryCode] || transByCode.cuvs;
    const eff = R.effective;
    const verRows = allTrans.map((t) => {
      const avail = hasT(t);
      const included = eff.some((x) => x.code === t.code);
      const isPrimary = R.primaryCode === t.code;
      const order = eff.findIndex((x) => x.code === t.code);
      return `<div class="ver-row ${included ? 'is-included' : ''} ${avail ? '' : 'is-disabled'}">
        <button type="button" class="ver-main" data-r="version-pick" data-code="${t.code}" ${avail ? '' : 'disabled'}>
          <span class="ver-check ${prefs.parallel ? '' : 'is-radio'}">${included ? icon('check', 13) : ''}</span>
          <span class="ver-text"><b>${UI.esc(t.short)} <em>${UI.esc(t.name)}</em></b><small>${UI.esc(t.language)} · ${t.year || '—'} · ${t.license}${avail ? '' : ' · 不含本约'}</small></span>
          ${included ? `<span class="ver-order">${order + 1}</span>` : ''}
        </button>
        ${prefs.parallel && avail && !isPrimary ? `<button type="button" class="ver-primary" data-r="version-primary" data-code="${t.code}" title="设为主译本">${icon('star', 14)}</button>` : ''}
      </div>`;
    }).join('');
    const themeBtns = THEMES.map((t) => `<button type="button" class="rs-theme ${prefs.readerTheme === t.id ? 'is-active' : ''}" data-r="rtheme" data-theme="${t.id}"><i style="background:${t.color}"></i><span>${t.name}</span></button>`).join('');
    return `
      <div class="rt-left">
        <button class="icon-btn rt-icon" type="button" data-r="toggle-nav" title="书卷目录" aria-label="打开或收起书卷目录">${icon('panelLeft', 19)}</button>
        <nav class="rt-crumb" aria-label="当前位置"><span>${UI.esc(book.name)}</span><i>/</i><b>第 ${chapter} 章</b></nav>
      </div>
      <div class="rt-right">
        <button class="rt-btn ${prefs.parallel ? 'is-on' : ''}" type="button" data-r="parallel-toggle" title="单栏 / 平行对照" aria-pressed="${prefs.parallel}">${icon('columns', 17)}<span>${prefs.parallel ? '对照' : '单栏'}</span></button>
        <div class="pop-wrap">
          <button class="rt-btn" type="button" data-pop="versions" aria-haspopup="true" aria-expanded="false">${icon('book', 17)}<span>${UI.esc(primary.short)}${prefs.parallel && eff.length > 1 ? ` +${eff.length - 1}` : ''}</span>${icon('chevronDown', 14)}</button>
          <div class="popover version-pop" data-pop-panel="versions" role="dialog" aria-label="选择译本">
            <div class="pop-head"><b>译本</b><small>${prefs.parallel ? '平行对照最多 4 个译本；星标可设为主译本' : '选择一个译本阅读'}</small></div>
            <div class="ver-list">${verRows}</div>
            <div class="pop-foot-tip">${icon('info', 14)} 交叉引用与注解始终以和合本（神版）为基准。</div>
          </div>
        </div>
        <div class="pop-wrap">
          <button class="rt-btn" type="button" data-pop="settings" aria-haspopup="true" aria-expanded="false">${icon('type', 17)}<span>阅读设置</span></button>
          <div class="popover settings-pop" data-pop-panel="settings" role="dialog" aria-label="阅读设置">
            <div class="rs-group"><div class="rs-label">阅读主题</div><div class="rs-themes">${themeBtns}</div></div>
            <div class="rs-group"><div class="rs-label">字号 <span class="rs-val" id="rsFontVal">${prefs.fontSize}px</span></div>
              <div class="rs-stepper"><button type="button" class="icon-btn" data-r="font-minus" aria-label="减小字号">${icon('minus', 16)}</button><i class="rs-size-dot" id="rsFontDot" style="font-size:${Math.min(22, prefs.fontSize * 0.72)}px">文</i><button type="button" class="icon-btn" data-r="font-plus" aria-label="增大字号">${icon('plus', 16)}</button></div></div>
            <div class="rs-group"><div class="rs-label">行距</div><div class="seg" id="rsLineHeight">${[[1.7, '紧凑'], [1.9, '标准'], [2.1, '宽松']].map(([v, n]) => `<button type="button" class="${Number(prefs.lineHeight) === v ? 'is-active' : ''}" data-r="line-height" data-value="${v}">${n}</button>`).join('')}</div></div>
            <div class="rs-group"><div class="rs-label">正文字体</div><div class="seg" id="rsFontFamily"><button type="button" class="${prefs.font === 'serif' ? 'is-active' : ''}" data-r="font-family" data-value="serif">宋体 · 典雅</button><button type="button" class="${prefs.font === 'sans' ? 'is-active' : ''}" data-r="font-family" data-value="sans">黑体 · 清晰</button></div></div>
            <div class="rs-group rs-inline"><div class="rs-label">显示经节编号</div><button type="button" class="switch ${prefs.verseNumbers ? 'is-on' : ''}" data-r="toggle-num" role="switch" aria-checked="${prefs.verseNumbers}" aria-label="显示经节编号"><i></i></button></div>
          </div>
        </div>
        <button class="icon-btn rt-icon" type="button" data-r="toggle-aside" title="研读旁注" aria-label="打开或收起研读旁注">${icon('panelRight', 19)}</button>
        <button class="icon-btn rt-icon rt-focus" type="button" data-r="focus-toggle" title="专注阅读 (F)" aria-label="进入或退出专注阅读">${icon('expand', 18)}</button>
      </div>`;
  }

  /* ---------- 渲染：正文 ---------- */
  function illuminated(text) {
    const chars = Array.from(text);
    if (chars.length && /[\u3400-\u9fff]/.test(chars[0])) {
      return `<span class="drop-cap" aria-hidden="true">${UI.esc(chars[0])}</span>${UI.renderText(chars.slice(1).join(''))}`;
    }
    return UI.renderText(text);
  }

  function verseHTML(v, index) {
    const color = R.ann.highlights[String(v.v)] || '';
    const isBm = R.bookmarkSet.has(v.v);
    const note = R.ann.notes[String(v.v)];
    return `<div class="verse ${isBm ? 'is-bookmarked' : ''} ${color ? `hl-${color}` : ''} ${note ? 'has-note' : ''}" data-v="${v.v}" id="v-${v.v}" role="button" tabindex="0" aria-label="${UI.esc(book.name)} ${chapter}:${v.v}，点击选中">
      <span class="verse-num" aria-hidden="true">${v.v}</span>
      <div class="verse-body">
        <p class="verse-text">${index === 0 ? illuminated(v.text) : UI.renderText(v.text)}</p>
        <div class="verse-note-preview" data-note-for="${v.v}"></div>
      </div>
      <span class="verse-flag" aria-hidden="true">${icon('bookmark', 13)}</span>
    </div>`;
  }

  function parallelHTML() {
    const cols = R.effective;
    const baseVerses = R.passage.versions[0].verses;
    const head = `<div class="parallel-head" style="--cols:${cols.length}">
      <div class="ph-num">节</div>
      ${cols.map((t) => `<div class="ph-ver"><b>${UI.esc(t.short)}</b><small>${UI.esc(t.language)}</small></div>`).join('')}
    </div>`;
    const rows = baseVerses.map((v, idx) => {
      const cells = cols.map((t, i) => {
        const txt = R.maps[i]?.get(v.v);
        const dir = t.lang === 'he' ? 'rtl' : 'ltr';
        return `<div class="pv-cell ${t.lang === 'he' ? 'is-rtl' : ''}" dir="${dir}" lang="${t.lang === 'he' ? 'he' : t.lang === 'grc' ? 'el' : t.lang}">${txt ? (idx === 0 ? illuminated(txt) : UI.renderText(txt)) : '<span class="pv-missing">—</span>'}</div>`;
      }).join('');
      return `<div class="pv-row" data-v="${v.v}" id="v-${v.v}" tabindex="0" role="button" aria-label="${UI.esc(book.name)} ${chapter}:${v.v}">
        <div class="pv-num"><span class="pv-n">${v.v}</span><span class="pv-bookmark">${icon('bookmark', 10)}</span><span class="pv-note-dot"></span></div>${cells}
      </div>`;
    }).join('');
    return `<div class="parallel-wrap" style="--cols:${cols.length}">
      <div class="parallel-scroll"><div class="parallel-grid" id="parallelGrid">${head}${rows}</div></div>
      <div class="parallel-hint">${icon('info', 14)} 横向滑动可查看全部译本；点击任意一行选中经节并使用底部工具。</div>
    </div>`;
  }

  function paperHTML() {
    const p = R.passage;
    const baseVerses = p.versions[0].verses;
    const primary = transByCode[R.primaryCode] || transByCode.cuvs;
    const isPar = prefs.parallel && R.effective.length > 1;
    const themeNote = { parchment: '晨光', white: '素纸', sepia: '护眼', night: '夜幕' }[prefs.readerTheme] || '';
    const prevHref = p.prev ? `#/read/${p.prev.book_id}/${p.prev.chapter}` : '';
    const nextHref = p.next ? `#/read/${p.next.book_id}/${p.next.chapter}` : '';
    return `
      <header class="chapter-head">
        <div class="ch-eyebrow">${UI.esc(book.en.toUpperCase())} <span>·</span> CHAPTER ${chapter}</div>
        <div class="ch-title-row"><h1 class="ch-title">${UI.esc(book.name)}</h1><span class="ch-badge">第 ${chapter} 章</span></div>
        <div class="ch-meta"><span class="ch-theme">${UI.esc(book.theme)}</span><i></i><span>${baseVerses.length} 节</span><i></i><span>${UI.esc(primary.name)}</span></div>
        <div class="ch-orn">${ornament()}</div>
        <div class="ch-actions">
          <button class="chip-btn" type="button" data-r="speak-toggle" id="speakBtn">${icon('volume', 15)} <span>朗读本章</span></button>
          <button class="chip-btn" type="button" data-r="book-intro">${icon('info', 15)} 卷首导读</button>
          <button class="chip-btn" type="button" data-r="parallel-toggle">${icon('columns', 15)} ${isPar ? '退出对照' : '平行对照'}</button>
          <span class="ch-hint">${icon('lamp', 14)} 点击经节，开启研读工具</span>
        </div>
      </header>
      ${isPar ? parallelHTML() : `<div class="verse-list" id="verseList">${baseVerses.map((v, i) => verseHTML(v, i)).join('')}</div>`}
      <footer class="chapter-foot">
        ${p.prev ? `<a class="pn-card pn-prev" href="${prevHref}"><span class="pn-arrow">${icon('arrowLeft', 17)}</span><span><small>上一章</small><b>${UI.esc(p.prev.label)}</b></span></a>` : `<span class="pn-card pn-disabled"><span class="pn-arrow">${icon('arrowLeft', 17)}</span><span><small>上一章</small><b>已是首章</b></span></span>`}
        <a class="pn-top" href="#readerTop" id="toTop" title="回到顶部">${icon('chevronUp', 17)}<span>顶部</span></a>
        ${p.next ? `<a class="pn-card pn-next" href="${nextHref}"><span><small>下一章</small><b>${UI.esc(p.next.label)}</b></span><span class="pn-arrow">${icon('arrowRight', 17)}</span></a>` : `<span class="pn-card pn-disabled pn-next"><span><small>下一章</small><b>已是末章</b></span><span class="pn-arrow">${icon('arrowRight', 17)}</span></span>`}
      </footer>
      <div class="paper-colophon"><span>${icon('feather', 13)} 圣言 · ${UI.esc(primary.name)}</span><span>阅读主题：${themeNote}</span><span>共 ${baseVerses.length} 节</span></div>`;
  }

  /* ---------- 渲染：旁注 ---------- */
  function chapterAnnotations() {
    const items = [];
    const bm = [...R.bookmarkSet].sort((a, b) => a - b);
    for (const v of bm) items.push({ v, ic: icon('bookmark', 13), cls: 'is-bm', label: `第 ${v} 节`, sub: '书签' });
    for (const [k, c] of Object.entries(R.ann.highlights)) {
      const v = Number(k);
      items.push({ v, ic: `<i class="hl-dot-mini hl-${c}"></i>`, cls: 'is-hl', label: `第 ${v} 节`, sub: `${HL_NAME[c] || ''}高亮` });
    }
    for (const [k, n] of Object.entries(R.ann.notes)) {
      const v = Number(k);
      const preview = n.content.replace(/\s+/g, ' ').slice(0, 30) + (n.content.length > 30 ? '…' : '');
      items.push({ v, ic: icon('note', 13), cls: 'is-note', label: `第 ${v} 节`, sub: preview });
    }
    items.sort((a, b) => a.v - b.v || a.cls.localeCompare(b.cls));
    return items;
  }

  function asideHTML() {
    const v = R.selected;
    const text = v ? baseText(v) : '';
    const items = chapterAnnotations();
    const annHTML = items.length
      ? `<div class="ra-ann-list">${items.map((it) => `<button type="button" class="ra-ann-item ${it.cls} ${it.v === v ? 'is-current' : ''}" data-select-verse="${it.v}"><span class="aa-ic">${it.ic}</span><span class="aa-t"><b>${it.label}</b><small>${UI.esc(it.sub)}</small></span></button>`).join('')}</div>`
      : '';
    return `
      <div class="ra-head"><span class="ra-title">${icon('feather', 16)} 研读旁注</span><button class="icon-btn ra-close" type="button" data-r="toggle-aside" aria-label="关闭旁注">${icon('x', 18)}</button></div>
      <div class="ra-body">
        ${v ? `<div class="ra-selected"><div class="ra-selected-label">${icon('quote', 13)} 当前经节</div><div class="ra-ref">${UI.esc(labelFor(v))}</div><p>${UI.renderText(text)}</p></div>` : `<div class="ra-hint"><div class="ra-hint-ic">${icon('lamp', 24)}</div><b>点击任意经节</b><p>查看交叉引用、添加书签与高亮，或写下你的默想。</p></div>`}
        ${v ? `<section class="ra-section"><div class="ra-sec-head"><h4>${icon('share', 15)} 交叉引用</h4><span id="xrefCount">${R.xrefs ? `${R.xrefs.total} 处` : '…'}</span></div><div id="xrefList" class="xref-list"><div class="xref-loading"><i></i><i></i><i></i></div></div></section>` : ''}
        ${annHTML ? `<section class="ra-section"><div class="ra-sec-head"><h4>${icon('bookmark', 15)} 本章标注</h4><span>${items.length} 条</span></div>${annHTML}</section>` : ''}
        <section class="ra-section ra-book-card">
          <div class="ra-book-eyebrow">卷首导读 · ${UI.esc(book.en.toUpperCase())}</div>
          <h4>${UI.esc(book.name)}</h4>
          <p>${UI.esc(book.summary)}</p>
          <button class="link-btn" type="button" data-r="book-intro">打开书卷导读 ${icon('arrowRight', 14)}</button>
        </section>
      </div>`;
  }

  function xrefsHTML() {
    const x = R.xrefs;
    if (!x) return `<div class="xref-loading"><i></i><i></i><i></i></div>`;
    if (!x.items.length) return `<div class="xref-empty">${icon('compass', 18)}<span>这节经文暂未收录交叉引用。</span></div>`;
    const items = x.items.map((it, i) => `<button type="button" class="xref-item" data-xref-book="${it.book_id}" data-xref-ch="${it.chapter}" data-xref-v="${it.verse}">
        <span class="xi-idx">${String(i + 1).padStart(2, '0')}</span>
        <span class="xi-main">
          <span class="xi-top"><b>${UI.esc(it.label)}</b><em class="xi-votes" title="交叉引用社区投票权重">↑ ${it.votes}</em></span>
          <span class="xi-text">${UI.renderText(it.text || '（和合本此处无对应节）')}</span>
        </span>
      </button>`).join('');
    const more = x.total > x.items.length ? `<button type="button" class="xref-more" data-r="xref-more">显示全部 ${x.total} 处交叉引用 ${icon('chevronDown', 14)}</button>` : '';
    return items + more;
  }

  async function loadXrefs(limit = 12) {
    const v = R.selected;
    if (!v) { R.xrefs = null; return; }
    const reqId = ++R.xrefReq;
    const box = view.querySelector('#xrefList');
    if (box) box.innerHTML = `<div class="xref-loading"><i></i><i></i><i></i></div>`;
    try {
      const data = await get(`/crossrefs?book=${book.id}&chapter=${chapter}&verse=${v}&limit=${limit}`, { signal });
      if (reqId !== R.xrefReq || v !== R.selected) return;
      R.xrefs = data;
      const list = view.querySelector('#xrefList');
      const cnt = view.querySelector('#xrefCount');
      if (cnt) cnt.textContent = `${data.total} 处`;
      if (list) list.innerHTML = xrefsHTML();
    } catch (e) {
      if (e.name === 'AbortError') return;
      if (reqId !== R.xrefReq) return;
      const list = view.querySelector('#xrefList');
      if (list) list.innerHTML = `<div class="xref-empty">${icon('alert', 16)}<span>交叉引用载入失败：${UI.esc(e.message)}</span></div>`;
    }
  }

  function renderAside(keepScroll = false) {
    const aside = view.querySelector('#readerAside');
    if (!aside) return;
    const sc = aside.scrollTop;
    aside.innerHTML = asideHTML();
    if (keepScroll) aside.scrollTop = Math.min(sc, aside.scrollHeight - aside.clientHeight);
    else aside.scrollTop = 0;
    if (R.selected) { R.xrefs = null; loadXrefs(12); }
  }

  /* ---------- Dock ---------- */
  function renderDock() {
    const dock = view.querySelector('#verseDock');
    if (!dock) return;
    const v = R.selected;
    if (!v) { dock.classList.remove('is-visible'); dock.innerHTML = ''; return; }
    const cur = R.ann.highlights[String(v)] || '';
    const bm = R.bookmarkSet.has(v);
    const note = R.ann.notes[String(v)];
    dock.innerHTML = `<div class="dock-inner">
      <div class="dock-ref"><span class="dock-ref-label">${UI.esc(labelFor(v))}</span><span class="dock-ref-sub">${UI.esc(transByCode[R.primaryCode]?.short || '和合本')}</span></div>
      <div class="dock-actions">
        <button type="button" class="dock-btn ${bm ? 'is-on' : ''}" data-r="bookmark" title="书签 (B)">${icon('bookmark', 17)}<span>书签</span></button>
        <div class="dock-hl" role="group" aria-label="高亮颜色">
          ${HL.map((c) => `<button type="button" class="hl-dot hl-${c} ${cur === c ? 'is-on' : ''}" data-r="highlight" data-color="${c}" title="高亮：${HL_NAME[c]}" aria-label="高亮：${HL_NAME[c]}" aria-pressed="${cur === c}"></button>`).join('')}
          <button type="button" class="hl-clear ${cur ? '' : 'is-dim'}" data-r="highlight" data-color="" title="清除高亮" aria-label="清除高亮">${icon('x', 13)}</button>
        </div>
        <button type="button" class="dock-btn ${note ? 'is-on' : ''}" data-r="note" title="笔记 (N)">${icon('note', 17)}<span>笔记</span></button>
        <button type="button" class="dock-btn" data-r="copy" title="复制经文 (C)">${icon('copy', 17)}<span>复制</span></button>
        <button type="button" class="dock-btn" data-r="poster" title="生成经文卡片">${icon('image', 17)}<span>卡片</span></button>
        <button type="button" class="dock-btn dock-x" data-r="clear-selection" title="关闭" aria-label="关闭经节工具栏">${icon('x', 17)}</button>
      </div>
    </div>`;
    dock.classList.add('is-visible');
  }

  function refreshVerseDOM() {
    const shell = R.shell;
    if (!shell) return;
    shell.querySelectorAll('[data-v]').forEach((el) => {
      const v = Number(el.dataset.v);
      const color = R.ann.highlights[String(v)] || '';
      el.classList.toggle('is-selected', R.selected === v);
      el.classList.toggle('is-bookmarked', R.bookmarkSet.has(v));
      el.classList.toggle('has-note', Boolean(R.ann.notes[String(v)]));
      for (const c of HL) el.classList.toggle(`hl-${c}`, color === c);
      const box = el.querySelector('[data-note-for]');
      if (box) {
        const n = R.ann.notes[String(v)];
        box.innerHTML = n ? `${icon('note', 13)}<span>${UI.esc(n.content)}</span>` : '';
      }
    });
  }

  /* ---------- 选中经节 ---------- */
  function selectVerse(v, { scroll = false, updateHash = true } = {}) {
    R.selected = Number(v) || 0;
    refreshVerseDOM();
    renderDock();
    renderAside(false);
    if (updateHash) syncHash(R.selected);
    if (scroll && R.selected) {
      requestAnimationFrame(() => {
        const el = view.querySelector(`[data-v="${R.selected}"]`);
        if (!el) return;
        const top = el.getBoundingClientRect().top + window.scrollY - TOPBAR_H - 110;
        window.scrollTo({ top: Math.max(0, top), behavior: 'smooth' });
      });
    }
  }

  /* ---------- 完整渲染 ---------- */
  function applyReaderVars() {
    const shell = view.querySelector('.reader-shell');
    if (!shell) return;
    shell.dataset.readerTheme = prefs.readerTheme;
    shell.dataset.primaryLang = transByCode[R.primaryCode]?.lang || 'zh-Hans';
    shell.classList.toggle('is-parallel', Boolean(prefs.parallel && R.effective.length > 1));
    shell.classList.toggle('no-verse-nums', !prefs.verseNumbers);
    shell.classList.toggle('font-sans', prefs.font === 'sans');
    shell.style.setProperty('--reader-font-size', `${prefs.fontSize}px`);
    shell.style.setProperty('--reader-line-height', String(prefs.lineHeight));
  }

  function renderAll() {
    view.innerHTML = shellHTML();
    R.shell = view.querySelector('.reader-shell');
    applyReaderVars();
    updateShellPanels();
    view.querySelector('#readerToolbar').innerHTML = toolbarHTML();
    view.querySelector('#readerPaper').innerHTML = paperHTML();
    renderNavList();
    renderAside(false);
    renderDock();
    refreshVerseDOM();
    updateSpeakBtn();
    const paper = view.querySelector('#readerPaper');
    paper.addEventListener('click', onPaperClick, false);
    R.shell.addEventListener('click', onShellClick);
    R.shell.addEventListener('keydown', onShellKeydown);
    // 选中经节（从 URL 或保留状态）
  }

  function updateShellPanels() {
    const shell = R.shell || view.querySelector('.reader-shell');
    if (!shell) return;
    shell.classList.toggle('nav-open', navOpen);
    shell.classList.toggle('aside-open', asideOpen);
    shell.classList.toggle('is-focus', R.focus);
    document.body.classList.toggle('focus-mode', Boolean(R.focus));
  }

  function onPaperClick(e) {
    if (e.target.closest('a')) return;
    const el = e.target.closest('[data-v]');
    if (el) {
      const v = Number(el.dataset.v);
      if (R.selected === v && !e.target.closest('.drop-cap')) { /* 再次点击保持选中 */ }
      selectVerse(v, { updateHash: true });
    }
  }

  function cycleReaderTheme() {
    const order = THEMES.map((t) => t.id);
    prefs.readerTheme = order[(order.indexOf(prefs.readerTheme) + 1) % order.length];
    savePrefs(); applyReaderVars(); syncSettingsUI();
    app.toast(`阅读主题：${THEMES.find((t) => t.id === prefs.readerTheme).name}`, 'info', 1400);
  }

  function syncSettingsUI() {
    const shell = R.shell;
    if (!shell) return;
    const fv = view.querySelector('#rsFontVal'); if (fv) fv.textContent = `${prefs.fontSize}px`;
    const fd = view.querySelector('#rsFontDot'); if (fd) fd.style.fontSize = `${Math.min(22, prefs.fontSize * 0.72)}px`;
    view.querySelectorAll('[data-r="rtheme"]').forEach((b) => b.classList.toggle('is-active', b.dataset.theme === prefs.readerTheme));
    view.querySelectorAll('#rsLineHeight button').forEach((b) => b.classList.toggle('is-active', Number(b.dataset.value) === Number(prefs.lineHeight)));
    view.querySelectorAll('#rsFontFamily button').forEach((b) => b.classList.toggle('is-active', b.dataset.value === prefs.font));
    const sw = view.querySelector('[data-r="toggle-num"]');
    if (sw) { sw.classList.toggle('is-on', prefs.verseNumbers); sw.setAttribute('aria-checked', String(prefs.verseNumbers)); }
    const sp = view.querySelector('#speakBtn');
    if (sp) sp.innerHTML = prefs.verseNumbers ? icon('volume', 15) + '<span>朗读本章</span>' : icon('volume', 15) + '<span>朗读本章</span>';
  }

  function setFont(delta) {
    prefs.fontSize = Math.max(16, Math.min(30, Number(prefs.fontSize) + delta));
    savePrefs(); applyReaderVars(); syncSettingsUI();
  }

  function updateSpeakBtn() {
    const btn = view.querySelector('#speakBtn');
    if (!btn) return;
    btn.classList.toggle('is-speaking', R.speaking);
    btn.innerHTML = `${icon(R.speaking ? 'pause' : 'volume', 15)} <span>${R.speaking ? '停止朗读' : '朗读本章'}</span>`;
  }

  function toggleSpeak() {
    if (!('speechSynthesis' in window)) { app.toast('当前环境不支持语音朗读', 'error'); return; }
    if (R.speaking) {
      try { window.speechSynthesis.cancel(); } catch { /* ignore */ }
      R.speaking = false; updateSpeakBtn(); return;
    }
    const baseVerses = R.passage.versions[0].verses;
    const text = `${book.name}，第${chapter}章。` + baseVerses.map((v) => v.text.replace(/[“”「」『』]/g, '')).join(' ');
    const u = new SpeechSynthesisUtterance(text);
    u.lang = SPEECH_LANG[R.primaryCode] || 'zh-CN';
    u.rate = 0.94; u.pitch = 1;
    u.onend = () => { R.speaking = false; updateSpeakBtn(); };
    u.onerror = () => { R.speaking = false; updateSpeakBtn(); };
    try {
      window.speechSynthesis.cancel();
      window.speechSynthesis.speak(u);
      R.speaking = true; updateSpeakBtn();
      app.toast('正在朗读本章，再次点击可停止（若系统未安装相应语音包可能无声）', 'info', 2400);
    } catch (e) { app.toast('朗读启动失败：' + e.message, 'error'); }
  }

  /* ---------- 版本与平行对照 ---------- */
  async function reloadData({ keepSelection = true } = {}) {
    const prevSelected = keepSelection ? R.selected : 0;
    closePopovers();
    try {
      if (signal.aborted) return;
      // 先保留旧界面并加淡出，待数据到达再整体重绘
      const paper = view.querySelector('#readerPaper');
      if (paper) paper.classList.add('is-loading');
      await loadPassage();
      if (signal.aborted) return;
      R.selected = prevSelected && R.maps[0].has(prevSelected) ? prevSelected : 0;
      R.xrefs = null;
      renderAll();
      if (R.selected) {
        syncHash(R.selected); renderDock(); renderAside(false);
        requestAnimationFrame(() => {
          const el = view.querySelector(`[data-v="${R.selected}"]`);
          if (el) {
            const top = el.getBoundingClientRect().top + window.scrollY - TOPBAR_H - 128;
            window.scrollTo({ top: Math.max(0, top), behavior: 'auto' });
          }
        });
      } else {
        syncHash(0);
        window.scrollTo({ top: 0, behavior: 'auto' });
      }
    } catch (e) {
      if (e.name === 'AbortError') return;
      app.toast(e.message || '载入失败', 'error');
      const paper = view.querySelector('#readerPaper');
      if (paper) {
        paper.classList.remove('is-loading');
        paper.innerHTML = `<div class="reader-error"><div class="re-art">${ornament()}</div><h2>这一章暂时无法显示</h2><p>${UI.esc(e.message || '')}</p><button class="btn btn-primary" type="button" data-r="retry-load">重新载入</button></div>`;
      }
    }
  }

  async function toggleParallel() {
    prefs.parallel = !prefs.parallel;
    if (prefs.parallel) {
      const avail = eligiblePrefs();
      if (avail.length < 2) {
        const extra = ['kjv', 'web', 'cuvt', 'asv'].map((c) => transByCode[c]).find((t) => hasT(t) && !prefs.versions.includes(t.code));
        if (extra) prefs.versions = [...prefs.versions, extra.code];
      }
      if (window.innerWidth < 1560) { navOpen = false; asideOpen = false; updateShellPanels(); }
    }
    savePrefs();
    await reloadData({ keepSelection: true });
    app.toast(prefs.parallel ? '已进入平行对照模式' : '已切换为单栏阅读', 'info', 1600);
  }

  async function pickVersion(code, e) {
    e?.stopPropagation();
    const t = transByCode[code];
    if (!t || !hasT(t)) { app.toast('该译本不包含当前约', 'info'); return; }
    if (!prefs.parallel) {
      if (prefs.versions[0] === code) { closePopovers(); return; }
      prefs.versions = [code, ...prefs.versions.filter((c) => c !== code)];
    } else {
      const inc = prefs.versions.includes(code);
      if (inc) {
        if (eligiblePrefs().length <= 1) { app.toast('至少保留一个可用译本', 'info'); return; }
        prefs.versions = prefs.versions.filter((c) => c !== code);
      } else {
        const avail = eligiblePrefs();
        if (avail.length >= 4) { app.toast('最多同时对照 4 个译本', 'info'); return; }
        prefs.versions = [...prefs.versions, code];
      }
    }
    savePrefs();
    closePopovers();
    await reloadData({ keepSelection: true });
  }

  async function makePrimary(code, e) {
    e?.stopPropagation();
    const t = transByCode[code];
    if (!t || !hasT(t)) return;
    prefs.versions = [code, ...prefs.versions.filter((c) => c !== code)].slice(0, 4);
    savePrefs(); closePopovers();
    await reloadData({ keepSelection: true });
  }

  /* ---------- 经节操作 ---------- */
  let pendingOp = false;
  async function toggleBookmark() {
    const v = R.selected; if (!v || pendingOp) return;
    pendingOp = true;
    const next = !R.bookmarkSet.has(v);
    try {
      await post('/bookmarks', { book_id: book.id, chapter, verse: v, translation: R.primaryCode, active: next });
      if (next) R.bookmarkSet.add(v); else R.bookmarkSet.delete(v);
      R.ann.bookmarks = [...R.bookmarkSet];
      refreshVerseDOM(); renderDock(); renderAside(true);
      app.refreshUser();
      app.toast(next ? `已添加书签 · ${labelFor(v)}` : '已移除书签', 'success', 1700);
    } catch (e) { app.toast(e.message || '操作失败', 'error'); }
    pendingOp = false;
  }

  async function setHighlight(color) {
    const v = R.selected; if (!v || pendingOp) return;
    pendingOp = true;
    try {
      await post('/highlights', { book_id: book.id, chapter, verse: v, translation: R.primaryCode, color });
      if (color) R.ann.highlights[String(v)] = color; else delete R.ann.highlights[String(v)];
      refreshVerseDOM(); renderDock(); renderAside(true);
      app.refreshUser();
      if (color) app.toast(`已用${HL_NAME[color] || ''}标记 ${labelFor(v)}`, 'success', 1400);
      else app.toast('已清除高亮', 'info', 1400);
    } catch (e) { app.toast(e.message || '操作失败', 'error'); }
    pendingOp = false;
  }

  function cycleHighlight() {
    const v = R.selected; if (!v) return;
    const cur = R.ann.highlights[String(v)] || '';
    const next = HL[(HL.indexOf(cur) + 1) % (HL.length + 1)] || '';
    setHighlight(next);
  }

  function openNote() {
    const v = R.selected; if (!v) return;
    const existing = R.ann.notes[String(v)];
    app.openPendingNote({
      bookId: book.id, chapter, verse: v, label: labelFor(v), text: baseText(v), translation: R.primaryCode,
      existing: existing?.content || '',
      onSaved: (note) => {
        if (note) R.ann.notes[String(v)] = note; else delete R.ann.notes[String(v)];
        refreshVerseDOM(); renderDock(); renderAside(true);
      },
    });
  }

  async function copySelected() {
    const v = R.selected; if (!v) return;
    const ok = await UI.copyText(`“${UI.stripOuterQuote(baseText(v))}”\n——${labelFor(v)}`);
    app.toast(ok ? `已复制 · ${labelFor(v)}` : '复制失败，请手动选择文本', ok ? 'success' : 'error');
  }

  function posterSelected() {
    const v = R.selected; if (!v) return;
    app.openPoster({ reference: labelFor(v), text: baseText(v) });
  }

  function selectStep(delta) {
    const verses = R.passage.versions[0].verses;
    if (!verses.length) return;
    const nums = verses.map((x) => x.v);
    let idx = R.selected ? nums.indexOf(R.selected) : -1;
    idx = Math.max(0, Math.min(nums.length - 1, idx + delta));
    selectVerse(nums[idx], { scroll: true });
  }

  /* ---------- 事件委托 ---------- */
  function onShellClick(e) {
    const popBtn = e.target.closest('[data-pop]');
    if (popBtn) {
      e.stopPropagation();
      const name = popBtn.dataset.pop;
      const panel = view.querySelector(`[data-pop-panel="${name}"]`);
      const willOpen = !panel.classList.contains('is-open');
      closePopovers();
      if (willOpen) { panel.classList.add('is-open'); popBtn.classList.add('is-open'); popBtn.setAttribute('aria-expanded', 'true'); R.pop = name; }
      return;
    }
    if (!e.target.closest('.pop-wrap')) closePopovers();

    const xref = e.target.closest('[data-xref-book]');
    if (xref) {
      const b = Number(xref.dataset.xrefBook), c = Number(xref.dataset.xrefCh), v = Number(xref.dataset.xrefV);
      if (b === book.id && c === chapter) { selectVerse(v, { scroll: true }); }
      else app.navigate(`#/read/${b}/${c}?v=${v}`);
      return;
    }
    const sel = e.target.closest('[data-select-verse]');
    if (sel) { selectVerse(Number(sel.dataset.selectVerse), { scroll: true }); return; }
    const navBook = e.target.closest('[data-nav-book]');
    if (navBook) {
      const id = Number(navBook.dataset.navBook);
      R.navBookId = R.navBookId === id ? 0 : id;
      renderNavList();
      return;
    }
    const navCh = e.target.closest('[data-nav-chapter]');
    if (navCh) {
      const [b, c] = navCh.dataset.navChapter.split(':').map(Number);
      if (b === book.id && c === chapter) return;
      app.navigate(`#/read/${b}/${c}`);
      return;
    }
    const el = e.target.closest('[data-r]');
    if (!el) return;
    const r = el.dataset.r;
    switch (r) {
      case 'toggle-nav':
        navOpen = !navOpen;
        if (navOpen && window.innerWidth < WIDE_BREAK) asideOpen = false;
        prefs.navOpen = navOpen; savePrefs(); updateShellPanels();
        break;
      case 'toggle-aside':
        asideOpen = !asideOpen;
        if (asideOpen && window.innerWidth < WIDE_BREAK) navOpen = false;
        prefs.asideOpen = asideOpen; savePrefs(); updateShellPanels(); renderAside(true);
        break;
      case 'close-panels': navOpen = false; asideOpen = false; updateShellPanels(); break;
      case 'nav-tab': R.navTab = el.dataset.test; R.navBookId = (R.navTab === book.testament) ? book.id : (app.state.books.find((b) => b.testament === R.navTab)?.id || 0); renderNavList(); break;
      case 'parallel-toggle': toggleParallel(); break;
      case 'version-pick': pickVersion(el.dataset.code, e); break;
      case 'version-primary': makePrimary(el.dataset.code, e); break;
      case 'rtheme': prefs.readerTheme = el.dataset.theme; savePrefs(); applyReaderVars(); syncSettingsUI(); break;
      case 'font-minus': setFont(-1); break;
      case 'font-plus': setFont(1); break;
      case 'line-height': prefs.lineHeight = Number(el.dataset.value); savePrefs(); applyReaderVars(); syncSettingsUI(); break;
      case 'font-family': prefs.font = el.dataset.value; savePrefs(); applyReaderVars(); syncSettingsUI(); break;
      case 'toggle-num': prefs.verseNumbers = !prefs.verseNumbers; savePrefs(); applyReaderVars(); syncSettingsUI(); break;
      case 'focus-toggle': R.focus = !R.focus; updateShellPanels(); closePopovers(); break;
      case 'book-intro': app.openBookIntro(book.id); break;
      case 'speak-toggle': toggleSpeak(); break;
      case 'bookmark': toggleBookmark(); break;
      case 'highlight': setHighlight(el.dataset.color || ''); break;
      case 'note': openNote(); break;
      case 'copy': copySelected(); break;
      case 'poster': posterSelected(); break;
      case 'clear-selection': selectVerse(0); break;
      case 'xref-more': loadXrefs(60); break;
      case 'retry-load': reloadData({ keepSelection: true }); break;
      default: break;
    }
  }

  function onShellKeydown(e) {
    if (e.target.closest('input,textarea,select')) return;
    if (e.key === 'Enter' || e.key === ' ') {
      const el = e.target.closest('[data-v]');
      if (el) { e.preventDefault(); selectVerse(Number(el.dataset.v)); }
    }
  }

  function onDocClick(e) {
    if (!e.target.closest('.pop-wrap')) closePopovers();
  }

  function onGlobalKey(e) {
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || '') || document.activeElement?.isContentEditable;
    if (typing) return;
    if (document.querySelector('.modal-overlay')) return;
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const key = e.key;
    if (key === 'Escape') {
      if (R.pop) { closePopovers(); return; }
      if (R.selected) { selectVerse(0); return; }
      if (R.focus) { R.focus = false; updateShellPanels(); }
      return;
    }
    switch (key) {
      case 'ArrowLeft': { e.preventDefault(); const prev = R.passage.prev; if (prev) app.navigate(`#/read/${prev.book_id}/${prev.chapter}`); break; }
      case 'ArrowRight': { e.preventDefault(); const next = R.passage.next; if (next) app.navigate(`#/read/${next.book_id}/${next.chapter}`); break; }
      case 'j': e.preventDefault(); selectStep(1); break;
      case 'k': e.preventDefault(); selectStep(-1); break;
      case 'b': if (R.selected) { e.preventDefault(); toggleBookmark(); } break;
      case 'n': if (R.selected) { e.preventDefault(); openNote(); } break;
      case 'h': if (R.selected) { e.preventDefault(); cycleHighlight(); } break;
      case 'c': if (R.selected) { e.preventDefault(); copySelected(); } break;
      case 't': e.preventDefault(); cycleReaderTheme(); break;
      case 'f': e.preventDefault(); R.focus = !R.focus; updateShellPanels(); break;
      default: break;
    }
  }

  /* ---------- 启动：载入 → 渲染 → 选中 ---------- */
  view.innerHTML = `<div class="reader-boot"><div class="reader-boot-inner">${ornament()}<p>正在展开 ${UI.esc(book.name)} 第 ${chapter} 章…</p></div></div>`;
  try {
    await Promise.all([loadPassage(), loadAnnotations()]);
  } catch (e) {
    if (e.name === 'AbortError') return;
    view.innerHTML = `<div class="reader-boot"><div class="reader-error"><div class="re-art">${ornament()}</div><h2>无法打开这段经文</h2><p>${UI.esc(e.message || '未知错误')}</p><a class="btn btn-primary" href="#/read/${book.id}/1">回到第 1 章</a></div></div>`;
    return;
  }
  if (signal.aborted) return;

  app.setPageMeta('读经 · SCRIPTURE', `${book.name} · 第 ${chapter} 章`);
  R.selected = 0;
  renderAll();
  document.addEventListener('click', onDocClick);
  window.addEventListener('keydown', onGlobalKey);

  // 滚动到顶部按钮（纸页内链接）
  view.querySelector('#toTop')?.addEventListener('click', (e) => { e.preventDefault(); window.scrollTo({ top: 0, behavior: 'smooth' }); });

  // 选中 URL 指定的经节，或保持之前状态
  const qv = Number(ctx.query.get('v')) || 0;
  if (qv) {
    const nums = R.passage.versions[0].verses.map((x) => x.v);
    const pick = nums.includes(qv) ? qv : (nums.find((n) => n >= qv) || nums[nums.length - 1] || 0);
    if (pick) {
      R.selected = pick; syncHash(pick);
      refreshVerseDOM(); renderDock(); renderAside(false);
      requestAnimationFrame(() => {
        const el = view.querySelector(`[data-v="${pick}"]`);
        if (el) {
          const top = el.getBoundingClientRect().top + window.scrollY - TOPBAR_H - 110;
          window.scrollTo({ top: Math.max(0, top), behavior: 'auto' });
          el.classList.add('is-flash');
          setTimeout(() => el.classList.remove('is-flash'), 1900);
        }
      });
    } else {
      syncHash(0);
    }
  } else {
    syncHash(0);
  }

  // 记录阅读进度（每章一次）
  if (!R.recorded) {
    R.recorded = true;
    post('/reading/progress', { book_id: book.id, chapter, translation: R.primaryCode })
      .then((summary) => { app.refreshUser(summary); }).catch(() => {});
  }

  // 清理
  app.onCleanup(() => {
    document.removeEventListener('click', onDocClick);
    window.removeEventListener('keydown', onGlobalKey);
    document.body.classList.remove('focus-mode');
    if (R.speaking) { try { window.speechSynthesis.cancel(); } catch { /* ignore */ } R.speaking = false; }
  });
}
