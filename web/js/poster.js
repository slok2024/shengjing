// 经文分享卡片：使用 Canvas 绘制 1080×1440 的“可保存图片”

export const POSTER_THEMES = [
  { id: 'dawn', name: '晨光', swatch: 'linear-gradient(135deg,#fbf2df,#e9c98f)' },
  { id: 'night', name: '夜祷', swatch: 'linear-gradient(135deg,#101b31,#c9a25c)' },
  { id: 'olive', name: '旷野', swatch: 'linear-gradient(135deg,#e7ecdc,#9aa885)' },
];

function mulberry32(seed) {
  let a = seed >>> 0;
  return () => {
    a |= 0; a = (a + 0x6D2B79F5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const CN_SERIF = '"Noto Serif SC","Source Han Serif SC","Songti SC","STSong","SimSun",serif';
const CN_SANS = '"Inter","Segoe UI","PingFang SC","Microsoft YaHei",sans-serif';
const LATIN = '"Cormorant Garamond","Georgia","Times New Roman",serif';

function palette(themeId) {
  if (themeId === 'night') {
    return {
      bg1: '#0b1325', bg2: '#1a2a49', accent: '#dcb870', accent2: '#f3d79c', ink: '#f7f1e4', soft: '#c8c1b1',
      border: 'rgba(220,184,112,.72)', borderSoft: 'rgba(220,184,112,.25)', glow: 'rgba(240,196,112,.22)',
      hill1: 'rgba(7,12,24,.55)', hill2: 'rgba(6,10,20,.8)', seal: '#13203a', sealText: '#f2d79c', mark: 'rgba(243,215,156,.55)',
    };
  }
  if (themeId === 'olive') {
    return {
      bg1: '#f1f2e7', bg2: '#dfe6d2', accent: '#6c7e57', accent2: '#a2874c', ink: '#263122', soft: '#5f6c58',
      border: 'rgba(108,126,87,.65)', borderSoft: 'rgba(108,126,87,.22)', glow: 'rgba(255,250,230,.75)',
      hill1: 'rgba(125,145,110,.25)', hill2: 'rgba(84,104,76,.32)', seal: '#42553c', sealText: '#f6edda', mark: 'rgba(66,85,60,.45)',
    };
  }
  return {
    bg1: '#fdf7ea', bg2: '#f0dfc0', accent: '#a97933', accent2: '#c79a4f', ink: '#1f2533', soft: '#6d6252',
    border: 'rgba(169,121,51,.65)', borderSoft: 'rgba(169,121,51,.22)', glow: 'rgba(255,214,140,.7)',
    hill1: 'rgba(190,150,92,.22)', hill2: 'rgba(120,84,48,.2)', seal: '#15233d', sealText: '#f2d79c', mark: 'rgba(165,116,46,.45)',
  };
}

function roundRect(ctx, x, y, w, h, r) {
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.arcTo(x + w, y, x + w, y + h, r);
  ctx.arcTo(x + w, y + h, x, y + h, r);
  ctx.arcTo(x, y + h, x, y, r);
  ctx.arcTo(x, y, x + w, y, r);
  ctx.closePath();
}

function drawDiamond(ctx, x, y, r, color, fill = false) {
  ctx.save();
  ctx.beginPath();
  ctx.moveTo(x, y - r); ctx.lineTo(x + r, y); ctx.lineTo(x, y + r); ctx.lineTo(x - r, y); ctx.closePath();
  if (fill) { ctx.fillStyle = color; ctx.fill(); } else { ctx.strokeStyle = color; ctx.lineWidth = 2; ctx.stroke(); }
  ctx.restore();
}

function drawOrnament(ctx, y, P, half = 230) {
  ctx.save();
  ctx.strokeStyle = P.border; ctx.lineWidth = 2; ctx.lineCap = 'round';
  ctx.beginPath(); ctx.moveTo(540 - half, y); ctx.lineTo(540 - 26, y); ctx.moveTo(540 + 26, y); ctx.lineTo(540 + half, y); ctx.stroke();
  ctx.strokeStyle = P.accent; ctx.lineWidth = 2.4;
  drawDiamond(ctx, 540, y, 12, P.accent, false);
  drawDiamond(ctx, 540, y, 5, P.accent, true);
  ctx.fillStyle = P.border;
  ctx.beginPath(); ctx.arc(540 - 40, y, 3.5, 0, Math.PI * 2); ctx.arc(540 + 40, y, 3.5, 0, Math.PI * 2); ctx.fill();
  ctx.restore();
}

function drawMark(ctx, x, y, size, P) {
  ctx.save();
  roundRect(ctx, x, y, size, size, size * 0.28);
  ctx.fillStyle = P.seal; ctx.fill();
  ctx.strokeStyle = P.accent; ctx.lineWidth = 2.2; ctx.stroke();
  ctx.fillStyle = P.sealText;
  ctx.font = `600 ${Math.round(size * 0.52)}px ${CN_SERIF}`;
  ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
  ctx.fillText('言', x + size / 2, y + size / 2 + size * 0.03);
  ctx.restore();
}

function wrapText(ctx, text, maxWidth) {
  const noStart = '，。、；：！？）」』”’》〉…';
  const noEnd = '（「『“‘《〈';
  const lines = [];
  const paragraphs = String(text).replace(/\u3000/g, ' ').split(/\n+/);
  for (const para of paragraphs) {
    let line = '';
    for (const ch of Array.from(para)) {
      const test = line + ch;
      if (line && ctx.measureText(test).width > maxWidth) {
        if (noStart.includes(ch)) {
          line = test; // 标点不落单，允许轻微溢出
          continue;
        }
        if (noEnd.includes(line[line.length - 1])) {
          const last = line[line.length - 1];
          lines.push(line.slice(0, -1));
          line = last + ch;
          continue;
        }
        lines.push(line);
        line = ch;
      } else {
        line = test;
      }
    }
    if (line) lines.push(line);
  }
  return lines;
}

function drawBackground(ctx, W, H, P, themeId) {
  const g = ctx.createLinearGradient(0, 0, W, H);
  g.addColorStop(0, P.bg1); g.addColorStop(1, P.bg2);
  ctx.fillStyle = g; ctx.fillRect(0, 0, W, H);

  const rnd = mulberry32(themeId === 'night' ? 77 : themeId === 'olive' ? 131 : 19);

  if (themeId === 'night') {
    // 星空
    for (let i = 0; i < 160; i++) {
      const x = rnd() * W, y = rnd() * H * 0.78, r = 0.6 + rnd() * 1.9;
      ctx.beginPath(); ctx.arc(x, y, r, 0, Math.PI * 2);
      ctx.fillStyle = `rgba(247,231,193,${0.15 + rnd() * 0.55})`; ctx.fill();
    }
    // 光晕
    const gl = ctx.createRadialGradient(540, 570, 20, 540, 570, 560);
    gl.addColorStop(0, P.glow); gl.addColorStop(0.55, 'rgba(220,184,112,.07)'); gl.addColorStop(1, 'rgba(220,184,112,0)');
    ctx.fillStyle = gl; ctx.fillRect(0, 0, W, H);
    // 哥特拱窗线稿
    ctx.save(); ctx.strokeStyle = 'rgba(220,184,112,.26)'; ctx.lineWidth = 3;
    ctx.beginPath(); ctx.moveTo(170, 1270); ctx.lineTo(170, 520); ctx.bezierCurveTo(170, 300, 330, 160, 540, 96);
    ctx.bezierCurveTo(750, 160, 910, 300, 910, 520); ctx.lineTo(910, 1270); ctx.stroke();
    ctx.strokeStyle = 'rgba(220,184,112,.12)'; ctx.lineWidth = 1.5;
    ctx.beginPath(); ctx.moveTo(196, 1250); ctx.lineTo(196, 524); ctx.bezierCurveTo(196, 318, 346, 186, 540, 124);
    ctx.bezierCurveTo(734, 186, 884, 318, 884, 524); ctx.lineTo(884, 1250); ctx.stroke();
    // 光束
    const beam = ctx.createLinearGradient(540, 150, 540, 900);
    beam.addColorStop(0, 'rgba(247,226,178,.16)'); beam.addColorStop(1, 'rgba(247,226,178,0)');
    ctx.fillStyle = beam; ctx.beginPath(); ctx.moveTo(470, 160); ctx.lineTo(610, 160); ctx.lineTo(760, 980); ctx.lineTo(320, 980); ctx.closePath(); ctx.fill();
    ctx.restore();
  } else {
    // 光芒
    ctx.save();
    ctx.translate(themeId === 'olive' ? 840 : 760, themeId === 'olive' ? 260 : 300);
    const gl = ctx.createRadialGradient(0, 0, 10, 0, 0, 620);
    gl.addColorStop(0, P.glow); gl.addColorStop(0.55, themeId === 'olive' ? 'rgba(255,250,230,.18)' : 'rgba(255,214,140,.25)'); gl.addColorStop(1, 'rgba(255,255,255,0)');
    ctx.fillStyle = gl; ctx.beginPath(); ctx.arc(0, 0, 620, 0, Math.PI * 2); ctx.fill();
    for (let i = 0; i < 15; i++) {
      ctx.save(); ctx.rotate((i * Math.PI * 2) / 15 + 0.25);
      const rg = ctx.createLinearGradient(80, 0, 760, 0);
      rg.addColorStop(0, themeId === 'olive' ? 'rgba(255,252,236,.34)' : 'rgba(255,239,198,.42)'); rg.addColorStop(1, 'rgba(255,239,198,0)');
      ctx.fillStyle = rg; ctx.beginPath(); ctx.moveTo(86, -16); ctx.lineTo(780, -74); ctx.lineTo(780, 74); ctx.lineTo(86, 16); ctx.closePath(); ctx.fill();
      ctx.restore();
    }
    ctx.restore();
  }

  // 远山层叠
  ctx.save();
  ctx.fillStyle = P.hill1;
  ctx.beginPath(); ctx.moveTo(0, 1260);
  ctx.bezierCurveTo(180, 1160, 310, 1190, 450, 1230); ctx.bezierCurveTo(610, 1150, 760, 1140, 900, 1210); ctx.bezierCurveTo(980, 1230, 1040, 1220, 1080, 1190);
  ctx.lineTo(1080, 1440); ctx.lineTo(0, 1440); ctx.closePath(); ctx.fill();
  ctx.fillStyle = P.hill2;
  ctx.beginPath(); ctx.moveTo(0, 1320);
  ctx.bezierCurveTo(220, 1250, 370, 1310, 560, 1320); ctx.bezierCurveTo(760, 1290, 910, 1260, 1080, 1310);
  ctx.lineTo(1080, 1440); ctx.lineTo(0, 1440); ctx.closePath(); ctx.fill();
  ctx.restore();

  // 纸纹颗粒
  for (let i = 0; i < 2600; i++) {
    const x = rnd() * W, y = rnd() * H, a = rnd() * 0.045;
    ctx.fillStyle = themeId === 'night' ? `rgba(255,255,255,${a})` : `rgba(70,48,20,${a})`;
    ctx.fillRect(x, y, 1 + rnd() * 1.4, 1 + rnd() * 1.4);
  }
}

function drawBranch(ctx, x, y, scale, flip, color) {
  ctx.save();
  ctx.translate(x, y); ctx.scale(flip ? -scale : scale, scale);
  ctx.strokeStyle = color; ctx.fillStyle = color; ctx.lineWidth = 3; ctx.lineCap = 'round';
  ctx.beginPath(); ctx.moveTo(0, 0); ctx.bezierCurveTo(60, -14, 128, -52, 210, -120); ctx.stroke();
  const leaves = [
    [42, -12, 16, -10, 18, -30], [76, -28, 18, -14, 24, -38], [112, -50, 20, -18, 24, -44], [148, -74, 20, -22, 22, -46], [184, -100, 18, -24, 16, -42]
  ];
  for (const [lx, ly, w, h, ex, ey] of leaves) {
    ctx.beginPath(); ctx.moveTo(lx, ly); ctx.quadraticCurveTo(lx + w, ly + h * 0.3, lx + ex, ly + ey); ctx.quadraticCurveTo(lx + w * 0.2, ly + 4, lx, ly); ctx.fill();
    ctx.beginPath(); ctx.moveTo(lx + 2, ly - 2); ctx.quadraticCurveTo(lx + w * 0.7, ly + h * 0.7, lx + 18, ly + 22); ctx.stroke();
  }
  ctx.restore();
}

/**
 * 在给定 canvas 上绘制分享卡片。
 * @param {HTMLCanvasElement} canvas
 * @param {{text:string, reference:string, theme:string}} opts
 */
export function drawPoster(canvas, { text, reference, theme = 'dawn' }) {
  const W = 1080, H = 1440;
  canvas.width = W; canvas.height = H;
  const ctx = canvas.getContext('2d');
  const P = palette(theme);
  drawBackground(ctx, W, H, P, theme);

  // 边框
  ctx.save();
  roundRect(ctx, 40, 40, W - 80, H - 80, 26); ctx.strokeStyle = P.border; ctx.lineWidth = 2.6; ctx.stroke();
  roundRect(ctx, 56, 56, W - 112, H - 112, 18); ctx.strokeStyle = P.borderSoft; ctx.lineWidth = 1.4; ctx.stroke();
  // 四角小菱形
  [[40, 40], [W - 40, 40], [40, H - 40], [W - 40, H - 40]].forEach(([x, y]) => drawDiamond(ctx, x, y, 9, P.accent, true));
  ctx.restore();

  // 顶部品牌
  drawMark(ctx, 104, 102, 66, P);
  ctx.save();
  ctx.textAlign = 'left'; ctx.textBaseline = 'middle';
  ctx.fillStyle = P.ink; ctx.font = `600 34px ${CN_SERIF}`;
  ctx.fillText('圣言', 190, 124);
  ctx.fillStyle = P.soft; ctx.font = `500 17px ${LATIN}`;
  if ('letterSpacing' in ctx) ctx.letterSpacing = '4px';
  ctx.fillText('SACRED WORD · DAILY LIGHT', 190, 157);
  if ('letterSpacing' in ctx) ctx.letterSpacing = '0px';
  // 右上角小标记
  ctx.textAlign = 'right'; ctx.fillStyle = P.soft; ctx.font = `500 20px ${CN_SANS}`;
  ctx.fillText(theme === 'night' ? '夜祷' : theme === 'olive' ? '旷野' : '晨光', 976, 132);
  ctx.restore();

  drawOrnament(ctx, 224, P, 200);

  // 引号
  ctx.save();
  ctx.fillStyle = P.accent;
  ctx.globalAlpha = 0.26;
  ctx.font = `700 250px ${LATIN}`;
  ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
  ctx.fillText('“', 540, 380);
  ctx.restore();

  // 正文排版
  const clean = String(text).replace(/^[“「『]+/, '').replace(/[”」』]+$/, '').trim();
  const len = Array.from(clean).length;
  let fontSize = 66, maxWidth = 820, lineHeight = 1.72;
  if (len > 36) fontSize = 58;
  if (len > 64) fontSize = 52;
  if (len > 96) fontSize = 46;
  if (len > 140) fontSize = 40;
  if (len > 200) { fontSize = 36; maxWidth = 836; }
  ctx.save();
  ctx.font = `600 ${fontSize}px ${CN_SERIF}`;
  ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
  ctx.fillStyle = P.ink;
  const lines = wrapText(ctx, clean, maxWidth);
  const lh = fontSize * lineHeight;
  const blockH = lines.length * lh;
  let startY = 760 - blockH / 2 + lh / 2;
  if (startY < 310) startY = 310;
  // 文字柔光底
  const tg = ctx.createRadialGradient(540, 760, 60, 540, 760, 460);
  tg.addColorStop(0, theme === 'night' ? 'rgba(20,32,56,.45)' : 'rgba(255,252,243,.5)'); tg.addColorStop(1, 'rgba(255,255,255,0)');
  ctx.fillStyle = tg; ctx.fillRect(90, startY - 100, 900, blockH + 200);
  ctx.fillStyle = P.ink;
  lines.forEach((line, i) => ctx.fillText(line, 540, startY + i * lh));
  ctx.restore();

  // 出处
  const refY = Math.min(startY + blockH + 78, 1210);
  ctx.save();
  ctx.strokeStyle = P.border; ctx.lineWidth = 2;
  ctx.beginPath(); ctx.moveTo(430, refY - 30); ctx.lineTo(500, refY - 30); ctx.moveTo(580, refY - 30); ctx.lineTo(650, refY - 30); ctx.stroke();
  drawDiamond(ctx, 540, refY - 30, 8, P.accent, true);
  ctx.fillStyle = P.accent; ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
  ctx.font = `600 37px ${CN_SERIF}`;
  ctx.fillText(reference, 540, refY + 24);
  ctx.restore();

  // 底部橄榄枝与署名
  drawBranch(ctx, 110, 1390, 1.05, false, theme === 'night' ? 'rgba(202,171,110,.4)' : 'rgba(108,126,87,.42)');
  drawBranch(ctx, W - 110, 1390, 1.05, true, theme === 'night' ? 'rgba(202,171,110,.4)' : 'rgba(108,126,87,.42)');
  ctx.save();
  ctx.textAlign = 'center'; ctx.fillStyle = P.soft; ctx.font = `500 21px ${CN_SANS}`;
  ctx.fillText('你的话是我脚前的灯，是我路上的光 · 诗篇 119:105', 540, 1386);
  ctx.restore();
}

export function posterToBlob(canvas) {
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('图片生成失败'))), 'image/png');
  });
}
