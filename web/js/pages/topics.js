// 主题经文：主题总览与主题详情
import { get } from '../api.js';
import { icon, ornament, oliveBranch, topicIcon } from '../icons.js';
import * as UI from '../ui.js';

export async function renderTopics(app, { signal }) {
  app.setPageMeta('主题经文 · TOPICS', '按需取用的话语');
  const view = document.getElementById('view');
  view.innerHTML = `<section class="page page-topics"><div class="page-loading">${ornament()}<p>正在按主题整理经文…</p></div></section>`;
  let topics;
  try {
    topics = (await get('/topics', { signal })).topics || [];
  } catch (e) {
    if (e.name === 'AbortError') return;
    view.innerHTML = `<section class="page page-topics"><div class="empty-page">${ornament()}<h1>主题暂时无法载入</h1><p>${UI.esc(e.message)}</p></div></section>`;
    return;
  }
  view.innerHTML = `
  <section class="page page-topics">
    <header class="section-hero">
      <div class="sh-copy">
        <div class="eyebrow">SCRIPTURES BY TOPIC</div>
        <h1>按需取用的话语</h1>
        <p>无论此刻是安慰、力量、等候还是感恩，总有一组经文为你预备。选择一个主题，让神的话贴近你的处境。</p>
        <div class="sh-facts"><span>${icon('sparkles', 15)} ${topics.length} 个主题</span><span>${icon('quote', 15)} ${topics.reduce((n, t) => n + t.count, 0)} 节精选经文</span><span>${icon('book', 15)} 和合本（神版）</span></div>
      </div>
      <div class="sh-art topic-hero-art" aria-hidden="true">
        <div class="tha-ring r1"></div><div class="tha-ring r2"></div>
        <div class="tha-lamp">${icon('lamp', 62)}</div>
        ${oliveBranch('tha-branch')}
      </div>
    </header>
    <div class="topic-grid">
      ${topics.map((t, i) => {
        const ic = topicIcon(t.slug);
        return `<a class="topic-card tone-${UI.esc(t.tone)}" href="#/topics/${UI.esc(t.slug)}" style="--i:${i}">
          <div class="tc-top">
            <div class="tc-watermark" aria-hidden="true">${icon(ic, 110)}</div>
            <div class="tc-icon">${icon(ic, 22)}</div>
            <div class="tc-titles"><h3>${UI.esc(t.name)}</h3><span>${UI.esc(t.name_en)}</span></div>
          </div>
          <div class="tc-body">
            <p class="tc-desc">${UI.esc(t.description)}</p>
            <blockquote class="tc-preview">
              <p><span class="tcq">“</span>${UI.renderText(UI.stripOuterQuote(t.preview?.text || ''))}</p>
              <cite>— ${UI.esc(t.preview?.label || '')}</cite>
            </blockquote>
            <div class="tc-foot"><span class="tc-count">${icon('quote', 14)} ${t.count} 节经文</span><span class="tc-go">进入主题 ${icon('arrowRight', 15)}</span></div>
          </div>
        </a>`;
      }).join('')}
    </div>
    <footer class="topic-foot-note">${icon('info', 15)} 经文按主题人工精选，适合灵修、查经与分享；如需完整上下文，请点击主题内的经节进入读经页。</footer>
  </section>`;
}

export async function renderTopicDetail(app, { signal, slug }) {
  app.setPageMeta('主题经文 · TOPICS', '主题经文');
  const view = document.getElementById('view');
  view.innerHTML = `<section class="page page-topic-detail"><div class="page-loading">${ornament()}<p>正在展开主题经文…</p></div></section>`;
  let topic, all;
  try {
    [topic, all] = await Promise.all([
      get(`/topics/${encodeURIComponent(slug)}`, { signal }),
      get('/topics', { signal }).then((r) => r.topics || []).catch(() => []),
    ]);
  } catch (e) {
    if (e.name === 'AbortError') return;
    view.innerHTML = `<section class="page page-topic-detail"><div class="empty-page">${ornament()}<h1>找不到这个主题</h1><p>${UI.esc(e.message)}</p><a class="btn btn-primary" href="#/topics">${icon('arrowLeft', 16)} 返回主题列表</a></div></section>`;
    return;
  }
  if (signal.aborted) return;
  app.setPageMeta('主题经文 · TOPICS', topic.name);
  const ic = topicIcon(topic.slug);
  const others = all.filter((t) => t.slug !== topic.slug);

  view.innerHTML = `
  <section class="page page-topic-detail">
    <div class="topic-hero tone-${UI.esc(topic.tone)}">
      <div class="th-watermark" aria-hidden="true">${icon(ic, 230)}</div>
      <div class="th-copy">
        <div class="th-top"><a class="back-link light" href="#/topics">${icon('arrowLeft', 15)} 全部主题</a><span class="tag-chip light">${icon(ic, 13)} ${topic.count} 节经文</span></div>
        <div class="th-icon">${icon(ic, 34)}</div>
        <h1>${UI.esc(topic.name)}</h1>
        <div class="th-en">${UI.esc(topic.nameEn)}</div>
        <p>${UI.esc(topic.description)}</p>
      </div>
      <div class="th-orn" aria-hidden="true">${ornament('light')}</div>
    </div>

    <div class="topic-verses">
      ${topic.verses.map((v, i) => `<article class="tv-card" data-idx="${i}">
        <div class="tv-index">${String(i + 1).padStart(2, '0')}</div>
        <div class="tv-body">
          <p class="tv-text">${UI.renderText(v.text)}</p>
          <div class="tv-foot">
            <a class="tv-ref" href="#/read/${v.book_id}/${v.chapter}?v=${v.verse}">— ${UI.esc(v.label)}</a>
            <div class="tv-actions">
              <button type="button" class="tv-btn" data-topic-action="copy" data-idx="${i}" title="复制经文">${icon('copy', 15)}<span>复制</span></button>
              <button type="button" class="tv-btn" data-topic-action="poster" data-idx="${i}" title="生成经文卡片">${icon('image', 15)}<span>卡片</span></button>
              <button type="button" class="tv-btn" data-topic-action="open" data-idx="${i}" title="在圣经中阅读上下文">${icon('book', 15)}<span>读上下文</span></button>
            </div>
          </div>
        </div>
      </article>`).join('')}
    </div>

    <section class="topic-more">
      <div class="section-head small"><div><span class="eyebrow">KEEP EXPLORING</span><h2>探索其他主题</h2></div></div>
      <div class="topic-pills">
        ${others.map((t) => `<a class="topic-pill tone-${UI.esc(t.tone)}" href="#/topics/${UI.esc(t.slug)}">${icon(topicIcon(t.slug), 16)}<span>${UI.esc(t.name)}</span><small>${t.count}</small></a>`).join('')}
      </div>
    </section>
  </section>`;

  view.addEventListener('click', async (e) => {
    const btn = e.target.closest('[data-topic-action]');
    if (!btn) return;
    const v = topic.verses[Number(btn.dataset.idx)];
    if (!v) return;
    const act = btn.dataset.topicAction;
    if (act === 'copy') {
      const ok = await UI.copyText(`“${UI.stripOuterQuote(v.text)}”\n——${v.label}`);
      app.toast(ok ? '经文已复制' : '复制失败', ok ? 'success' : 'error');
    } else if (act === 'poster') {
      app.openPoster({ reference: v.label, text: v.text });
    } else if (act === 'open') {
      app.navigate(`#/read/${v.book_id}/${v.chapter}?v=${v.verse}`);
    }
  });
}
