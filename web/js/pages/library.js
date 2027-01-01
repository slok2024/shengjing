// 我的书房：书签、高亮、笔记管理与 Markdown 导出
import { get, post } from '../api.js';
import { icon, ornament } from '../icons.js';
import * as UI from '../ui.js';

const TABS = [
  { key: 'notes', label: '笔记', icon: 'note' },
  { key: 'highlights', label: '高亮', icon: 'sparkles' },
  { key: 'bookmarks', label: '书签', icon: 'bookmark' },
];
const HL_NAME = { gold: '金黄', rose: '玫瑰', sage: '鼠尾草绿', sky: '天蓝', violet: '紫罗兰' };

function statCards(u) {
  const pct = Math.round(u.percent || 0);
  return `<div class="lib-stats">
    <div class="ls-card ls-progress"><div class="ls-top"><span>读经进度</span><b>${pct}%</b></div><div class="bar"><i style="width:${Math.min(100, pct)}%"></i></div><small>${u.chapters_read} / ${u.chapters_total} 章 · 今日已读 ${u.today_chapters} 章</small></div>
    <div class="ls-card"><span class="ls-ic">${icon('flame', 20)}</span><div><b>${u.streak}<small> 天</small></b><span>连续读经</span></div></div>
    <div class="ls-card"><span class="ls-ic">${icon('bookmark', 20)}</span><div><b>${u.bookmarks}<small> 条</small></b><span>收藏书签</span></div></div>
    <div class="ls-card"><span class="ls-ic">${icon('note', 20)}</span><div><b>${u.notes}<small> 条</small></b><span>灵修笔记</span></div></div>
  </div>`;
}

function emptyFor(tab) {
  const map = {
    notes: { ic: 'note', title: '还没有笔记', text: '在读经时点击任意经节，选择「笔记」，把此刻的感动写下来。', action: `<a class="btn btn-primary" href="#/read">${icon('book', 16)} 去读经</a>` },
    highlights: { ic: 'sparkles', title: '还没有高亮经文', text: '用五种颜色标记让你停留的经节，日后回看会成为路标。', action: `<a class="btn btn-primary" href="#/read">${icon('book', 16)} 去读经</a>` },
    bookmarks: { ic: 'bookmark', title: '还没有书签', text: '把重要的经节加入书签，一念之间就能回到那里。', action: `<a class="btn btn-primary" href="#/read">${icon('book', 16)} 去读经</a>` },
  };
  const c = map[tab];
  return `<div class="empty-state lib-empty"><div class="empty-art">${icon(c.ic, 32)}</div><h3>${c.title}</h3><p>${c.text}</p>${c.action}</div>`;
}

export async function renderLibrary(app, { query, signal }) {
  app.setPageMeta('我的书房 · LIBRARY', '收藏与笔记');
  let tab = query.get('tab') || 'notes';
  if (!TABS.some((t) => t.key === tab)) tab = 'notes';
  const view = document.getElementById('view');

  const load = async () => {
    const [lib, user] = await Promise.all([get('/library', { signal }), get('/user/summary', { signal })]);
    return { lib, user };
  };

  view.innerHTML = `<section class="page page-library"><div class="page-loading">${ornament()}<p>正在打开你的书房…</p></div></section>`;
  let data;
  try { data = await load(); } catch (e) {
    if (e.name === 'AbortError') return;
    view.innerHTML = `<section class="page page-library"><div class="empty-page">${ornament()}<h1>书房暂时无法打开</h1><p>${UI.esc(e.message)}</p></div></section>`;
    return;
  }
  if (signal.aborted) return;
  app.refreshUser(data.user);

  let currentTab = tab;

  const noteCard = (n, i) => `<article class="lib-card lib-note">
    <div class="lc-side"><span class="lc-badge">${icon('note', 15)} 笔记</span><a class="lc-ref" href="#/read/${n.book_id}/${n.chapter}?v=${n.verse}">${UI.esc(n.label)}</a><span class="lc-time">${UI.esc(UI.formatDateTime(n.updated_at))}</span></div>
    <div class="lc-main">
      <blockquote class="lc-verse">${UI.renderText(n.text || '（无经文文本）')}</blockquote>
      <div class="lc-note-content">${UI.esc(n.content)}</div>
      <div class="lc-actions">
        <button type="button" class="tv-btn" data-lib-action="edit" data-kind="notes" data-idx="${i}">${icon('note', 14)}<span>编辑</span></button>
        <button type="button" class="tv-btn" data-lib-action="delete-note" data-kind="notes" data-idx="${i}">${icon('trash', 14)}<span>删除</span></button>
        <a class="tv-btn" href="#/read/${n.book_id}/${n.chapter}?v=${n.verse}">${icon('book', 14)}<span>打开经文</span></a>
      </div>
    </div>
  </article>`;

  const hlCard = (h, i) => `<article class="lib-card lib-hl hl-border-${UI.esc(h.color)}">
    <div class="lc-side"><span class="lc-badge"><i class="hl-dot-mini hl-${UI.esc(h.color)}"></i> ${UI.esc(HL_NAME[h.color] || '高亮')}</span><a class="lc-ref" href="#/read/${h.book_id}/${h.chapter}?v=${h.verse}">${UI.esc(h.label)}</a><span class="lc-time">${UI.esc(UI.formatDateTime(h.updated_at))}</span></div>
    <div class="lc-main">
      <blockquote class="lc-verse hl-${UI.esc(h.color)}">${UI.renderText(h.text || '（无经文文本）')}</blockquote>
      <div class="lc-actions">
        <button type="button" class="tv-btn" data-lib-action="poster" data-kind="highlights" data-idx="${i}">${icon('image', 14)}<span>经文卡片</span></button>
        <button type="button" class="tv-btn" data-lib-action="unhighlight" data-kind="highlights" data-idx="${i}">${icon('x', 14)}<span>移除高亮</span></button>
        <a class="tv-btn" href="#/read/${h.book_id}/${h.chapter}?v=${h.verse}">${icon('book', 14)}<span>打开经文</span></a>
      </div>
    </div>
  </article>`;

  const bmCard = (b, i) => `<article class="lib-card lib-bm">
    <div class="lc-side"><span class="lc-badge">${icon('bookmark', 15)} 书签</span><a class="lc-ref" href="#/read/${b.book_id}/${b.chapter}?v=${b.verse}">${UI.esc(b.label)}</a><span class="lc-time">${UI.esc(UI.formatDateTime(b.created_at))}</span></div>
    <div class="lc-main">
      <blockquote class="lc-verse">${UI.renderText(b.text || '（无经文文本）')}</blockquote>
      <div class="lc-actions">
        <button type="button" class="tv-btn" data-lib-action="copy" data-kind="bookmarks" data-idx="${i}">${icon('copy', 14)}<span>复制</span></button>
        <button type="button" class="tv-btn" data-lib-action="poster" data-kind="bookmarks" data-idx="${i}">${icon('image', 14)}<span>经文卡片</span></button>
        <button type="button" class="tv-btn" data-lib-action="unbookmark" data-kind="bookmarks" data-idx="${i}">${icon('x', 14)}<span>移除书签</span></button>
        <a class="tv-btn" href="#/read/${b.book_id}/${b.chapter}?v=${b.verse}">${icon('book', 14)}<span>打开经文</span></a>
      </div>
    </div>
  </article>`;

  const contentHTML = () => {
    const lib = data.lib;
    const counts = { notes: lib.notes.length, highlights: lib.highlights.length, bookmarks: lib.bookmarks.length };
    let body = '';
    if (currentTab === 'notes') body = lib.notes.length ? lib.notes.map(noteCard).join('') : emptyFor('notes');
    else if (currentTab === 'highlights') body = lib.highlights.length ? lib.highlights.map(hlCard).join('') : emptyFor('highlights');
    else body = lib.bookmarks.length ? lib.bookmarks.map(bmCard).join('') : emptyFor('bookmarks');
    return `
      <div class="lib-head">
        <div><div class="eyebrow">MY LIBRARY</div><h1>我的书房</h1><p>把读过的、被触动的、尚未想明白的，都存放在这里。</p></div>
        <div class="lib-head-actions">
          <button type="button" class="btn btn-ghost" id="libPreviewExport">${icon('eye', 16)} 预览导出</button>
          <button type="button" class="btn btn-primary" id="libExport">${icon('download', 16)} 导出 Markdown</button>
        </div>
      </div>
      ${statCards(data.user)}
      <div class="lib-tabs" role="tablist" aria-label="书房分类">
        ${TABS.map((t) => `<button type="button" class="lib-tab ${currentTab === t.key ? 'is-active' : ''}" data-lib-tab="${t.key}" role="tab" aria-selected="${currentTab === t.key}">${icon(t.icon, 17)}<span>${t.label}</span><small>${counts[t.key]}</small></button>`).join('')}
        <span class="lib-tab-hint">${icon('info', 14)} 所有内容仅保存在本机数据库</span>
      </div>
      <div class="lib-list ${currentTab === 'notes' ? 'is-notes' : ''}">${body}</div>`;
  };

  const bind = () => {
    const box = view.querySelector('#libContent');
    if (!box) return;
    box.querySelectorAll('[data-lib-tab]').forEach((b) => b.addEventListener('click', () => { app.navigate(`#/library?tab=${b.dataset.libTab}`); }));
    box.querySelector('#libExport')?.addEventListener('click', exportMarkdown);
    box.querySelector('#libPreviewExport')?.addEventListener('click', previewMarkdown);
    box.onclick = onAction;
  };

  async function refresh(keepScroll = false) {
    const y = window.scrollY;
    try {
      data = await load();
      app.refreshUser(data.user);
      const box = view.querySelector('#libContent');
      if (box) { box.innerHTML = contentHTML(); bind(); } else { renderFull(); }
      if (keepScroll) window.scrollTo(0, y);
    } catch (e) { if (e.name !== 'AbortError') app.toast(e.message || '刷新失败', 'error'); }
  }

  function renderFull() {
    view.innerHTML = `<section class="page page-library"><div id="libContent">${contentHTML()}</div></section>`;
    bind();
  }

  async function onAction(ev) {
    const btn = ev.target.closest('[data-lib-action]');
    if (!btn) return;
    const kind = btn.dataset.kind;
    const idx = Number(btn.dataset.idx);
    const item = data.lib[kind]?.[idx];
    if (!item) return;
    const action = btn.dataset.libAction;
    if (action === 'edit') {
      app.openPendingNote({
        bookId: item.book_id, chapter: item.chapter, verse: item.verse, label: item.label, text: item.text,
        translation: item.translation || 'cuvs', existing: item.content,
        onSaved: () => refresh(true),
      });
    } else if (action === 'delete-note') {
      const ok = await UI.confirmDialog({ title: '删除这条笔记？', message: `${item.label} 的笔记删除后无法恢复。`, confirmText: '删除笔记', danger: true });
      if (!ok) return;
      try { await post('/notes', { book_id: item.book_id, chapter: item.chapter, verse: item.verse, translation: item.translation || 'cuvs', content: '' }); app.toast('笔记已删除', 'success'); await refresh(true); } catch (e) { app.toast(e.message, 'error'); }
    } else if (action === 'unhighlight') {
      try { await post('/highlights', { book_id: item.book_id, chapter: item.chapter, verse: item.verse, translation: item.translation || 'cuvs', color: '' }); app.toast('已移除高亮', 'success'); await refresh(true); } catch (e) { app.toast(e.message, 'error'); }
    } else if (action === 'unbookmark') {
      try { await post('/bookmarks', { book_id: item.book_id, chapter: item.chapter, verse: item.verse, translation: item.translation || 'cuvs', active: false }); app.toast('已移除书签', 'success'); await refresh(true); } catch (e) { app.toast(e.message, 'error'); }
    } else if (action === 'copy') {
      const ok = await UI.copyText(`“${UI.stripOuterQuote(item.text)}”\n——${item.label}`);
      app.toast(ok ? '经文已复制' : '复制失败', ok ? 'success' : 'error');
    } else if (action === 'poster') {
      app.openPoster({ reference: item.label, text: item.text });
    }
  }

  async function exportMarkdown() {
    try {
      const md = await get('/export/markdown');
      const stamp = new Date().toISOString().slice(0, 10).replace(/-/g, '');
      UI.downloadText(md, `圣言读经笔记-${stamp}.md`, 'text/markdown;charset=utf-8');
      app.toast('已导出 Markdown 文件', 'success');
    } catch (e) { app.toast(e.message || '导出失败', 'error'); }
  }

  async function previewMarkdown() {
    let md = '';
    try { md = await get('/export/markdown'); } catch (e) { app.toast(e.message || '导出失败', 'error'); return; }
    const m = UI.openModal({
      title: 'Markdown 导出预览', eyebrow: 'EXPORT PREVIEW', className: 'export-modal',
      html: `<pre class="export-pre" id="exportPre">${UI.esc(md)}</pre>
        <div class="modal-actions"><span class="muted">共 ${md.split('\n').length} 行 · ${md.length} 字符</span><div class="actions-right"><button type="button" class="btn btn-ghost" id="exportCopyBtn">${icon('copy', 16)} 复制全文</button><button type="button" class="btn btn-primary" id="exportDlBtn">${icon('download', 16)} 下载 .md</button></div></div>`,
    });
    m.body.querySelector('#exportCopyBtn').addEventListener('click', async () => { const ok = await UI.copyText(md); app.toast(ok ? '已复制 Markdown 全文' : '复制失败', ok ? 'success' : 'error'); });
    m.body.querySelector('#exportDlBtn').addEventListener('click', () => { const stamp = new Date().toISOString().slice(0, 10).replace(/-/g, ''); UI.downloadText(md, `圣言读经笔记-${stamp}.md`, 'text/markdown;charset=utf-8'); app.toast('已开始下载', 'success'); });
  }

  renderFull();
}
