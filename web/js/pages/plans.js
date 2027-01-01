// 读经计划：计划列表与计划详情（进度、今日阅读、逐日勾选）
import { get, post, del } from '../api.js';
import { icon, ornament } from '../icons.js';
import * as UI from '../ui.js';

const PLAN_ICON = {
  'bible-365': 'calendar', 'nt-90': 'dove', 'proverbs-31': 'feather', 'john-21': 'flame',
  'romans-16': 'scroll', 'genesis-7': 'sprout', 'psalms-40': 'lamp',
};
const iconFor = (p) => PLAN_ICON[p.id] || 'book';

function planCard(p) {
  const state = p.started
    ? (p.finished ? `<span class="pc-state done">${icon('checkCircle', 14)} 已完成</span>` : `<span class="pc-state doing">${icon('clock', 14)} 第 ${p.today_day} / ${p.days} 天</span>`)
    : `<span class="pc-state">${p.days} 天</span>`;
  return `<a class="plan-card tone-${UI.esc(p.tone)} ${p.started ? 'is-started' : ''}" href="#/plans/${UI.esc(p.id)}">
    <div class="pc-art">
      <span class="pc-icon">${icon(iconFor(p), 76)}</span>
      <span class="pc-tag">${UI.esc(p.tag)}</span>
      <span class="pc-days"><b>${p.days}</b><small>天</small></span>
    </div>
    <div class="pc-body">
      <div class="pc-sub">${UI.esc(p.subtitle)}</div>
      <h3 class="pc-title">${UI.esc(p.title)}</h3>
      <p class="pc-desc">${UI.esc(p.description)}</p>
      ${p.started ? `<div class="pc-progress"><div class="bar"><i style="width:${Math.min(100, p.percent)}%"></i></div><span>${p.completed_days} / ${p.days} 天 · ${Math.round(p.percent)}%</span></div>` : ''}
      <div class="pc-foot">${state}<span class="pc-go">${p.started ? (p.finished ? '回顾计划' : '继续阅读') : '查看计划'} ${icon('arrowRight', 16)}</span></div>
    </div>
  </a>`;
}

export async function renderPlans(app, { signal }) {
  app.setPageMeta('读经计划 · READING PLANS', '在节奏中读经');
  const view = document.getElementById('view');
  view.innerHTML = `<section class="page page-plans"><div class="page-loading">${ornament()}<p>正在整理读经计划…</p></div></section>`;
  let plans;
  try {
    const res = await get('/plans', { signal });
    plans = res.plans || [];
    app.state.plans = plans;
  } catch (e) {
    if (e.name === 'AbortError') return;
    view.innerHTML = `<section class="page page-plans"><div class="empty-page">${ornament()}<h1>计划暂时无法载入</h1><p>${UI.esc(e.message)}</p><button class="btn btn-primary" type="button" data-action="reload-app">重试</button></div></section>`;
    return;
  }
  const active = plans.filter((p) => p.started && !p.finished);
  const finished = plans.filter((p) => p.started && p.finished);
  const totalDays = plans.reduce((n, p) => n + p.days, 0);
  view.innerHTML = `
  <section class="page page-plans">
    <header class="section-hero">
      <div class="sh-copy"><div class="eyebrow">READING PLANS</div><h1>在节奏中读经</h1><p>不必一次读完整本圣经。选择一个适合当下的节奏，让神的话一天一天地扎根。</p>
        <div class="sh-facts"><span>${icon('calendar', 15)} ${plans.length} 个计划</span><span>${icon('clock', 15)} 从 7 天到 365 天</span><span>${icon('book', 15)} 共 ${UI.formatNumber(totalDays)} 天阅读安排</span></div>
      </div>
      <div class="sh-art" aria-hidden="true"><div class="sh-sun"></div><div class="sh-path"></div><div class="sh-figure">${icon('route', 54)}</div></div>
    </header>

    ${active.length || finished.length ? `
    <section class="plans-active">
      <div class="section-head small"><div><span class="eyebrow">IN PROGRESS</span><h2>${active.length ? '正在进行的计划' : '已完成的计划'}</h2></div><p class="section-sub">${active.length ? '继续今天的阅读，进度会自动保存在本地。' : '感谢你的坚持，愿这些话语继续照亮前路。'}</p></div>
      <div class="active-grid">
        ${(active.length ? active : finished).map((p) => `<div class="active-card tone-${UI.esc(p.tone)}">
          <div class="ac-glow" aria-hidden="true"></div>
          <div class="ac-icon">${icon(iconFor(p), 26)}</div>
          <div class="ac-body">
            <div class="ac-top"><span class="ac-tag">${p.finished ? '已完成' : `第 ${p.today_day} 天 / 共 ${p.days} 天`}</span><span class="ac-pct">${Math.round(p.percent)}%</span></div>
            <h3>${UI.esc(p.title)}</h3>
            <p class="ac-today">${p.finished ? '计划全部完成 · 点击回顾每日阅读' : `今日阅读：${UI.esc(p.today_title || '—')}`}</p>
            <div class="bar"><i style="width:${Math.min(100, p.percent)}%"></i></div>
            <div class="ac-foot"><span>${p.completed_days} / ${p.days} 天 · ${p.finished ? '已完成' : (p.today_done ? '今日已打卡' : '今日待读')}</span><a class="btn btn-sm btn-gold" href="#/plans/${UI.esc(p.id)}">${p.finished ? '回顾计划' : (p.today_done ? '查看计划' : '继续今日阅读')} ${icon('arrowRight', 15)}</a></div>
          </div>
        </div>`).join('')}
      </div>
    </section>` : ''}

    <section class="plans-all">
      <div class="section-head small"><div><span class="eyebrow">ALL PLANS</span><h2>选择你的下一段旅程</h2></div><p class="section-sub">可以同时进行多个计划，进度彼此独立。</p></div>
      <div class="plan-grid">${plans.map(planCard).join('')}</div>
    </section>
    ${finished.length && active.length ? `<p class="plans-footnote">${icon('checkCircle', 15)} 你已完成 ${finished.length} 个计划：${finished.map((p) => UI.esc(p.title)).join('、')}</p>` : ''}
  </section>`;
}

export async function renderPlanDetail(app, { signal, id }) {
  app.setPageMeta('读经计划 · READING PLANS', '计划详情');
  const view = document.getElementById('view');
  view.innerHTML = `<section class="page page-plan-detail"><div class="page-loading">${ornament()}<p>正在展开计划…</p></div></section>`;
  let p;
  try {
    p = await get(`/plans/${encodeURIComponent(id)}`, { signal });
  } catch (e) {
    if (e.name === 'AbortError') return;
    view.innerHTML = `<section class="page page-plan-detail"><div class="empty-page">${ornament()}<h1>找不到这个计划</h1><p>${UI.esc(e.message)}</p><a class="btn btn-primary" href="#/plans">${icon('arrowLeft', 16)} 返回全部计划</a></div></section>`;
    return;
  }
  let filter = 'all';

  const scheduleRows = (d) => d.schedule.filter((day) => filter === 'all' || (filter === 'done' ? day.done : !day.done));
  const scheduleHTML = (d) => {
    const rows = scheduleRows(d);
    if (!rows.length) return `<div class="ps-empty">${icon(filter === 'done' ? 'circle' : 'checkCircle', 22)}<p>${filter === 'done' ? '还没有已完成的阅读。' : '太棒了，这个计划已全部完成！'}</p></div>`;
    return rows.map((day) => `<div class="ps-day ${day.done ? 'is-done' : ''} ${day.is_today ? 'is-today' : ''} ${!d.started ? 'is-preview' : ''}" data-day="${day.day}">
      <div class="ps-daynum"><span>${day.day}</span><small>DAY</small></div>
      <div class="ps-content">
        <div class="ps-title">${UI.esc(day.title)} ${day.is_today ? '<em class="today-tag">今日</em>' : ''}</div>
        <div class="ps-readings">${day.readings.map((r) => `<a class="reading-chip" href="#/read/${r.book_id}/${r.start_chapter}">${icon('book', 13)} ${UI.esc(r.label)}</a>`).join('')}</div>
      </div>
      <button type="button" class="ps-check ${day.done ? 'is-on' : ''}" data-toggle-day="${day.day}" ${d.started ? '' : 'disabled'} aria-label="${day.done ? '取消完成' : '标记完成'}第 ${day.day} 天" title="${d.started ? (day.done ? '取消完成' : '标记为已完成') : '开始计划后即可打卡'}">${day.done ? icon('check', 16) : ''}</button>
    </div>`).join('');
  };

  const fullHTML = (d) => {
    const ic = iconFor(d);
    const today = d.started ? d.schedule.find((x) => x.day === d.today_day) : d.schedule[0];
    const todayBlock = d.started && d.finished
      ? `<div class="today-card is-finished"><div class="tc-icon">${icon('crown', 28)}</div><div class="tc-body"><div class="eyebrow">MISSION COMPLETE</div><h3>计划已完成</h3><p>愿这些话语在你的里面成为生命的根，也成为祝福别人的泉源。</p></div></div>`
      : today ? `<div class="today-card ${d.started ? '' : 'is-preview'}">
          <div class="tc-head"><div><div class="eyebrow">${d.started ? "TODAY'S READING" : 'FIRST DAY PREVIEW'}</div><h3>${d.started ? `第 ${d.today_day} 天 · ` : '第 1 天 · '}${UI.esc(today.title)}</h3></div>${d.started ? (d.today_done ? `<span class="done-badge">${icon('checkCircle', 16)} 今日已完成</span>` : `<span class="todo-badge">${icon('clock', 15)} 今日待读</span>`) : `<span class="preview-badge">${icon('eye', 15)} 开始前的预览</span>`}</div>
          <div class="tc-readings">${today.readings.map((r) => `<a class="tc-reading" href="#/read/${r.book_id}/${r.start_chapter}"><span class="tcr-ic">${icon('book', 18)}</span><span><b>${UI.esc(r.label)}</b><small>点击打开经文 · 可继续阅读后续章节</small></span>${icon('arrowRight', 17)}</a>`).join('')}</div>
          ${!d.started ? `<div class="tc-note">${icon('info', 15)} 点击右侧「开始这个计划」，今天就会成为你的第 1 天。</div>` : d.finished ? '' : `<div class="tc-actions"><button type="button" class="btn btn-primary" id="planToggleToday">${d.today_done ? `${icon('refresh', 16)} 取消今日完成` : `${icon('check', 17)} 标记今日已完成`}</button><span class="tc-hint">完成后，今天的安排会记入你的读经旅程。</span></div>`}
        </div>` : '';

    const actions = d.started
      ? `${d.finished ? `<span class="ph-done">${icon('crown', 20)} 计划已完成</span>` : ''}
         <button type="button" class="btn btn-ghost-light" id="planRestart">${icon('refresh', 17)} ${d.finished ? '再读一遍' : '重新开始'}</button>
         <button type="button" class="btn btn-ghost-light btn-quiet" id="planAbandon">${d.finished ? '清除完成记录' : '退出计划'}</button>`
      : `<button type="button" class="btn btn-gold btn-lg" id="planStart">${icon('play', 18)} 开始这个计划</button><span class="ph-start-note">开始后每天都会显示「今日阅读」，进度自动保存。</span>`;

    return `
    <section class="page page-plan-detail">
      <div class="plan-hero tone-${UI.esc(d.tone)}">
        <div class="ph-glow" aria-hidden="true"></div>
        <div class="ph-art" aria-hidden="true">${icon(ic, 150)}</div>
        <div class="ph-copy">
          <div class="ph-top"><a class="back-link light" href="#/plans">${icon('arrowLeft', 15)} 全部计划</a><span class="tag-chip light">${UI.esc(d.tag)}</span></div>
          <div class="ph-sub">${UI.esc(d.subtitle)}</div>
          <h1>${UI.esc(d.title)}</h1>
          <p class="ph-desc">${UI.esc(d.description)}</p>
          <div class="ph-stats">
            <div><b>${d.days}</b><span>天读完</span></div>
            <div><b>${d.completed_days}</b><span>已完成</span></div>
            <div><b>${Math.round(d.percent)}%</b><span>当前进度</span></div>
          </div>
          <div class="ph-progress"><i style="width:${Math.min(100, d.percent)}%"></i></div>
          <div class="ph-actions">${actions}</div>
          ${d.started ? `<div class="ph-dates">${icon('calendar', 14)} 开始于 ${UI.esc(d.start_date)} · 今天是第 ${d.today_day} 天${d.finished ? ' · 全部完成' : (d.today_title ? ` · 今日：${UI.esc(d.today_title)}` : '')}</div>` : ''}
        </div>
      </div>

      ${todayBlock}

      <section class="plan-schedule">
        <div class="ps-head">
          <div><div class="eyebrow">DAILY SCHEDULE</div><h2>每日安排</h2><p>共 ${d.days} 天 · ${d.completed_days} 天已完成 · 点击章节即可开始阅读</p></div>
          <div class="seg ps-filter" id="planFilter" role="tablist" aria-label="筛选每日安排">
            <button type="button" data-filter="all" class="${filter === 'all' ? 'is-active' : ''}">全部 <small>${d.days}</small></button>
            <button type="button" data-filter="todo" class="${filter === 'todo' ? 'is-active' : ''}">未完成 <small>${d.days - d.completed_days}</small></button>
            <button type="button" data-filter="done" class="${filter === 'done' ? 'is-active' : ''}">已完成 <small>${d.completed_days}</small></button>
          </div>
        </div>
        <div class="ps-list" id="planSchedule">${scheduleHTML(d)}</div>
      </section>
    </section>`;
  };

  const bind = () => {
    view.querySelector('#planStart')?.addEventListener('click', async (ev) => {
      const btn = ev.currentTarget; btn.disabled = true;
      try {
        const res = await post(`/plans/${encodeURIComponent(id)}/start`, {});
        p = res; app.toast('计划已开始，愿神的话每日引导你', 'success'); await app.refreshUser(); mount();
      } catch (e) { btn.disabled = false; app.toast(e.message || '开始失败', 'error'); }
    });
    view.querySelector('#planRestart')?.addEventListener('click', async () => {
      const ok = await UI.confirmDialog({ title: '重新开始这个计划？', message: '当前计划的完成记录会被清空，并从今天重新计算第 1 天。', confirmText: '重新开始' });
      if (!ok) return;
      try {
        p = await post(`/plans/${encodeURIComponent(id)}/start`, { restart: true });
        app.toast('计划已重新开始', 'success'); await app.refreshUser(); mount();
      } catch (e) { app.toast(e.message || '操作失败', 'error'); }
    });
    view.querySelector('#planAbandon')?.addEventListener('click', async () => {
      const ok = await UI.confirmDialog({ title: p.finished ? '清除完成记录？' : '退出这个计划？', message: '该计划的开始日期与所有打卡记录都会被清除，无法恢复。', confirmText: p.finished ? '清除记录' : '退出计划', danger: true });
      if (!ok) return;
      try {
        await del(`/plans/${encodeURIComponent(id)}`);
        app.toast('已退出计划', 'success'); await app.refreshUser();
        p = await get(`/plans/${encodeURIComponent(id)}`, { signal });
        mount();
      } catch (e) { app.toast(e.message || '操作失败', 'error'); }
    });
    view.querySelector('#planToggleToday')?.addEventListener('click', () => toggleDay(p.today_day, !p.today_done));
    const filterBox = view.querySelector('#planFilter');
    filterBox?.addEventListener('click', (ev) => {
      const btn = ev.target.closest('[data-filter]');
      if (!btn) return;
      filter = btn.dataset.filter;
      filterBox.querySelectorAll('button').forEach((b) => b.classList.toggle('is-active', b === btn));
      const list = view.querySelector('#planSchedule');
      if (list) list.innerHTML = scheduleHTML(p);
    });
    const list = view.querySelector('#planSchedule');
    list?.addEventListener('click', (ev) => {
      const check = ev.target.closest('[data-toggle-day]');
      if (check && !check.disabled) {
        const day = Number(check.dataset.toggleDay);
        const item = p.schedule.find((x) => x.day === day);
        if (item) toggleDay(day, !item.done);
      }
    });
  };

  async function toggleDay(day, done) {
    try {
      const y = window.scrollY;
      p = await post(`/plans/${encodeURIComponent(id)}/progress`, { day, done });
      app.toast(done ? `第 ${day} 天已完成，感谢你的坚持` : `已取消第 ${day} 天的完成标记`, done ? 'success' : 'info', 1800);
      await app.refreshUser();
      mount(y);
    } catch (e) { app.toast(e.message || '操作失败', 'error'); }
  }

  function mount(keepY = 0) {
    app.setPageMeta('读经计划 · READING PLANS', p.title);
    view.innerHTML = fullHTML(p);
    bind();
    if (keepY) window.scrollTo(0, keepY);
  }

  mount();
}
