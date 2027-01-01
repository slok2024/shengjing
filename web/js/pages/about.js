// 关于与数据：应用介绍、系统信息、数据库备份与数据来源许可
import { get, post } from '../api.js';
import { icon, brandMark, ornament, oliveBranch } from '../icons.js';
import * as UI from '../ui.js';

function row(label, value, extra = '') {
  return `<div class="info-row"><dt>${UI.esc(label)}</dt><dd>${value}${extra}</dd></div>`;
}

function backupList(items) {
  if (!items || !items.length) return `<div class="backup-empty">${icon('hardDrive', 18)}<span>还没有备份记录。点击上方按钮即可生成第一份快照。</span></div>`;
  return `<div class="backup-list">${items.map((b) => `<div class="backup-item"><span class="bi-ic">${icon('database', 16)}</span><span class="bi-main"><b>${UI.esc(b.name)}</b><small>${UI.esc(UI.formatDateTime(b.created_at))}</small></span><span class="bi-size">${UI.formatBytes(b.size)}</span></div>`).join('')}</div>`;
}

export async function renderAbout(app, { signal }) {
  app.setPageMeta('关于 · ABOUT', '关于圣言与数据');
  const view = document.getElementById('view');
  const a = app.state.appInfo || { version: '1.0.0', data_version: '—', built_at: '' };
  view.innerHTML = `
  <section class="page page-about">
    <header class="about-hero">
      <div class="ah-glow" aria-hidden="true"></div>
      <div class="ah-mark">${brandMark(74)}</div>
      <div class="ah-copy">
        <div class="eyebrow light">ABOUT SHENGYAN</div>
        <h1>圣言 <span>中文圣经研读</span></h1>
        <p>一个安静、完整、完全本地的中文圣经研读工具。经文、对照译本、交叉引用、百科与读经计划都在同一个 SQLite 文件里，所有阅读记录与笔记也只属于你。</p>
        <div class="ah-chips"><span>${icon('sparkles', 13)} v${UI.esc(a.version)}</span><span>${icon('database', 13)} 数据 ${UI.esc(a.data_version || '—')}</span><span>${icon('shield', 13)} 单文件 · 本地优先 · 无需联网</span></div>
      </div>
      <div class="ah-branch" aria-hidden="true">${oliveBranch('')}</div>
    </header>
    <div id="aboutContent"><div class="page-loading">${ornament()}<p>正在读取系统与数据库信息…</p></div></div>
    <div class="about-benediction">${ornament()}<p>“愿恩惠、平安从　神我们的父并主耶稣基督归与你们。”</p><cite>— 罗马书 1:7</cite></div>
  </section>`;

  const box = view.querySelector('#aboutContent');
  let info = null;

  const contentHTML = (d) => {
    const s = d.stats;
    return `
    <section class="about-features">
      <div class="af-card"><span class="af-ic">${icon('book', 22)}</span><b>${s.books} 卷 · ${UI.formatNumber(s.chapters)} 章</b><p>${UI.formatNumber(s.cuvs_verses)} 节和合本（神版）经文，保留原书分节与括号小字，覆盖旧约与新约全本。</p></div>
      <div class="af-card"><span class="af-ic">${icon('columns', 22)}</span><b>${s.translations} 个译本平行对照</b><p>简体与繁体和合本、KJV、WEB、ASV，以及希腊文 TR 与希伯来文 WLC 原文，逐节对齐。</p></div>
      <div class="af-card"><span class="af-ic">${icon('share', 22)}</span><b>${UI.formatNumber(s.cross_refs)} 条交叉引用</b><p>来自 OpenBible.info 的社区投票数据，按权重排序；配合书签、五色高亮、笔记与经文卡片，构成完整研读闭环。</p></div>
      <div class="af-card"><span class="af-ic">${icon('calendar', 22)}</span><b>${s.plans} 个读经计划 · ${s.encyclopedia} 个百科词条</b><p>${s.topics} 个主题、${s.topic_verses || 150} 节主题经文与 570 天读经安排，让每日读经有路可循。</p></div>
    </section>

    <div class="about-grid">
      <section class="card sys-card">
        <div class="about-card-head"><div><div class="eyebrow">SYSTEM & DATABASE</div><h2>系统与数据库</h2></div><span class="status-pill ${d.integrity === 'ok' ? 'is-ok' : 'is-bad'}">${icon(d.integrity === 'ok' ? 'checkCircle' : 'alert', 14)} ${d.integrity === 'ok' ? '完整性检查通过' : '检查异常'}</span></div>
        <dl class="info-rows">
          ${row('数据库文件', `<code class="path-code">${UI.esc(d.db_path)}</code>`, `<button type="button" class="copy-mini" data-copy="${UI.esc(d.db_path)}" title="复制路径" aria-label="复制数据库路径">${icon('copy', 14)}</button>`)}
          ${row('数据库大小', `${UI.formatBytes(d.db_size)} <small>（${UI.formatNumber(d.db_pages)} 页 × ${d.db_page_size} 字节）</small>`)}
          ${row('日志模式', `<code>${UI.esc(d.db_journal_mode || 'delete')}</code> <small>单文件运行，不产生长期 WAL 旁文件</small>`)}
          ${row('数据版本', `${UI.esc(d.app.data_version)} <small>构建于 ${UI.esc((d.app.built_at || '').replace('T', ' ').replace('Z', ' UTC'))}</small>`)}
          ${row('程序版本', `圣言 v${UI.esc(d.app.version)} <small>Go ${UI.esc(d.go_version)} · ${UI.esc(d.os)}/${UI.esc(d.arch)} · ${d.num_cpu} 核</small>`)}
          ${row('已运行', `${Math.floor(d.uptime_seconds / 60)} 分 ${d.uptime_seconds % 60} 秒`)}
          ${row('全库经文', `${UI.formatNumber(s.all_verses)} 节 <small>（7 个译本合计）</small>`)}
        </dl>
        <div class="sys-actions">
          <a class="btn btn-ghost btn-sm" href="#/library">${icon('note', 15)} 前往书房导出笔记</a>
          <button type="button" class="btn btn-ghost btn-sm" data-open-shortcuts>${icon('keyboard', 15)} 快捷键帮助</button>
          <button type="button" class="btn btn-ghost btn-sm" data-action="random-verse">${icon('lamp', 15)} 领受一节经文</button>
        </div>
      </section>

      <section class="card backup-card">
        <div class="about-card-head"><div><div class="eyebrow">BACKUP</div><h2>数据库快照</h2></div>${icon('hardDrive', 22)}</div>
        <p class="backup-desc">备份使用 SQLite 的 <code>VACUUM INTO</code> 生成一致性快照，不中断阅读；文件保存在数据库同级的 <code>backups/</code> 目录中，可直接作为独立数据库使用。</p>
        <button type="button" class="btn btn-primary backup-btn" id="doBackup">${icon('database', 17)} 立即备份数据库</button>
        ${lastBackupHTML}
        <div class="field-label">最近备份</div>
        <div id="backupList">${backupList(d.backups)}</div>
      </section>
    </div>

    <section class="sources-section">
      <div class="section-head small"><div><span class="eyebrow">SOURCES & LICENSES</span><h2>数据来源与许可</h2></div><p class="section-sub">每一份文本都可追溯。若将本项目用于公开或商业分发，请按各来源的许可自行核对。</p></div>
      <div class="sources-list">
        ${(d.sources || []).map((src, i) => `<article class="source-card">
          <div class="src-idx">${String(i + 1).padStart(2, '0')}</div>
          <div class="src-main">
            <div class="src-top"><h3>${UI.esc(src.name)}</h3><span class="src-license">${UI.esc(src.license)}</span></div>
            <div class="src-usage">${icon('book', 14)} ${UI.esc(src.usage)}</div>
            <p class="src-note">${UI.esc(src.note)}</p>
            <div class="src-url"><span>${UI.esc(src.url)}</span><button type="button" class="copy-mini" data-copy="${UI.esc(src.url)}" title="复制链接" aria-label="复制来源链接">${icon('copy', 13)}</button></div>
          </div>
        </article>`).join('')}
      </div>
    </section>

    <section class="about-notes card">
      <div class="about-card-head"><div><div class="eyebrow">NOTES</div><h2>使用与版权说明</h2></div>${icon('info', 22)}</div>
      <ul class="about-ul">
        <li><b>和合本正文：</b>和合本（1919）在多数司法管辖区属公有领域，但香港圣经公会曾就港澳地区主张权利。本项目采用 IoannesRui/cuvs 的简体神版数据，繁体版由简体经 OpenCC 按字转换，并非特定印刷版的影印录入。</li>
        <li><b>开放许可：</b>OpenBible.info 交叉引用依 CC BY 许可使用，请保留出处；Westminster Leningrad Codex 依 WLC License 使用，版权归 J. Alan Groves Center for Advanced Biblical Research。</li>
        <li><b>原创内容：</b>书卷导读、百科词条、主题经文、每日金句与读经计划为本项目编辑整理，供学习参考；作者、年代等含传统观点，不代表任何宗派的权威定论。</li>
        <li><b>本地与隐私：</b>程序只监听 127.0.0.1 回环地址，不向任何服务器发送数据；书签、笔记、阅读进度与搜索记录均保存在 bible.db 中。删除数据库文件即可完全清除。</li>
      </ul>
    </section>`;
  };

  let lastBackupHTML = '';

  async function loadInfo() {
    info = await get('/system/info', { signal });
    if (signal.aborted) return;
    box.innerHTML = contentHTML(info);
  }

  box.onclick = async (ev) => {
    const copyBtn = ev.target.closest('[data-copy]');
    if (copyBtn) {
      const ok = await UI.copyText(copyBtn.dataset.copy);
      app.toast(ok ? '已复制' : '复制失败', ok ? 'success' : 'error', 1500);
      return;
    }
    const shortcuts = ev.target.closest('[data-open-shortcuts]');
    if (shortcuts) { app.openShortcuts(); return; }
    const backup = ev.target.closest('#doBackup');
    if (backup) {
      backup.disabled = true;
      const old = backup.innerHTML;
      backup.innerHTML = `${icon('refresh', 17)} 正在生成快照…`;
      try {
        const res = await post('/system/backup', {});
        lastBackupHTML = `<div class="backup-result">${icon('checkCircle', 18)}<div><b>备份完成</b><span>${UI.esc(res.name)} · ${UI.formatBytes(res.size)} · 用时 ${res.elapsed_ms.toFixed(0)} ms</span><code>${UI.esc(res.path)}</code></div></div>`;
        app.toast('数据库备份完成', 'success');
        info = await get('/system/info', { signal });
        if (!signal.aborted) box.innerHTML = contentHTML(info);
      } catch (e) {
        app.toast(e.message || '备份失败', 'error');
        backup.disabled = false; backup.innerHTML = old;
      }
    }
  };

  try { await loadInfo(); } catch (e) {
    if (e.name === 'AbortError') return;
    box.innerHTML = `<div class="card"><div class="empty-state"><div class="empty-art">${icon('alert', 30)}</div><h3>系统信息读取失败</h3><p>${UI.esc(e.message)}</p><button class="btn btn-primary" type="button" id="retryAbout">重试</button></div></div>`;
    box.querySelector('#retryAbout')?.addEventListener('click', () => { box.innerHTML = `<div class="page-loading">${ornament()}<p>正在读取…</p></div>`; loadInfo().catch((er) => app.toast(er.message, 'error')); });
  }
}
