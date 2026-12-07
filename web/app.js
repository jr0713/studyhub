'use strict';

/* ============================================================
   StudyHub · 通用学习平台 — 前端应用
   ============================================================ */

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

const state = {
  user: null,
  authMode: 'login',
  demoMode: false,
  dailyTokenLimit: 0,
  dueCount: 0,
  aiConfigured: false,
  llm: null,
  search: null,
  planFilter: 'all',
  planView: null,
  planTab: 'list',
  usage: null,
  deepDesignRunning: false,
  deepDesignAbort: null,
  generatingPlans: {},
  outlineErrors: {},
  contentGenerating: {},
  contentErrors: {},
  currentLesson: null,
  tutor: null,
  quiz: null,
  reviews: null,
  currentPlan: null,
};

/* ---------------- 工具 ---------------- */

function esc(s) {
  return String(s == null ? '' : s)
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

function splitTableRow(line) {
  let s = String(line || '').trim();
  if (s.startsWith('|')) s = s.slice(1);
  if (s.endsWith('|') && !s.endsWith('\\|')) s = s.slice(0, -1);
  const cells = [];
  let cur = '';
  let i = 0;
  let inCode = false;
  while (i < s.length) {
    if (s.startsWith('<code>', i)) { inCode = true; cur += '<code>'; i += 6; continue; }
    if (s.startsWith('</code>', i)) { inCode = false; cur += '</code>'; i += 7; continue; }
    const ch = s[i];
    if (ch === '\\' && s[i + 1] === '|') { cur += '|'; i += 2; continue; }
    if (ch === '|' && !inCode) { cells.push(cur.trim()); cur = ''; i++; continue; }
    cur += ch;
    i++;
  }
  cells.push(cur.trim());
  return cells;
}

function isTableSeparator(line) {
  const cells = splitTableRow(line);
  if (!cells.length) return false;
  return cells.every(c => /^:?-{1,}:?$/.test(c.trim()));
}

function tableAlign(cell) {
  const c = cell.trim();
  if (/^:-{1,}:$/.test(c)) return 'center';
  if (/-{1,}:$/.test(c)) return 'right';
  if (/^:-{1,}/.test(c)) return 'left';
  return '';
}

function renderTableBlock(lines, start) {
  const header = splitTableRow(lines[start]);
  const sep = splitTableRow(lines[start + 1]);
  const aligns = header.map((_, i) => tableAlign(sep[i] || ''));
  const rows = [];
  let i = start + 2;
  while (i < lines.length) {
    const t = lines[i].trim();
    if (!t || !t.includes('|') || isTableSeparator(t)) break;
    const cells = splitTableRow(t);
    while (cells.length < header.length) cells.push('');
    if (cells.length > header.length) cells.length = header.length;
    rows.push(cells);
    i++;
  }
  const attr = (a) => a ? ` style="text-align:${a}"` : '';
  const th = header.map((c, k) => `<th${attr(aligns[k])}>${c}</th>`).join('');
  const body = rows.map(r => `<tr>${r.map((c, k) => `<td${attr(aligns[k])}>${c}</td>`).join('')}</tr>`).join('');
  return {
    html: `<div class="table-wrap"><table><thead><tr>${th}</tr></thead><tbody>${body}</tbody></table></div>`,
    next: i,
  };
}

function md(src) {
  if (!src) return '';
  let text = String(src).replace(/\r\n/g, '\n');
  const blocks = [];
  text = text.replace(/```[a-zA-Z0-9_+-]*\n?([\s\S]*?)```/g, (m, code) => {
    blocks.push(code.replace(/\n$/, ''));
    return `\u0000CODE${blocks.length - 1}\u0000`;
  });
  text = esc(text);
  text = text.replace(/`([^`\n]+)`/g, '<code>$1</code>');
  text = text.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
  text = text.replace(/(^|[^*])\*([^*\n]+)\*(?!\*)/g, '$1<em>$2</em>');
  text = text.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g,
    '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>');
  const lines = text.split('\n');
  const out = [];
  let list = null;
  let para = [];
  const closeList = () => { if (list) { out.push(`</${list}>`); list = null; } };
  const flushPara = () => { if (para.length) { out.push(`<p>${para.join('<br>')}</p>`); para = []; } };
  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i];
    const line = raw.trim();
    const code = line.match(/^\u0000CODE(\d+)\u0000$/);
    if (code) {
      flushPara(); closeList();
      out.push(`<pre><code>${esc(blocks[Number(code[1])] || '')}</code></pre>`);
      continue;
    }
    if (!line) { flushPara(); closeList(); continue; }
    if (line.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1].trim())) {
      flushPara(); closeList();
      const table = renderTableBlock(lines, i);
      out.push(table.html);
      i = table.next - 1;
      continue;
    }
    let m;
    if ((m = line.match(/^(#{1,4})\s+(.*)$/))) {
      flushPara(); closeList();
      const lvl = Math.min(4, m[1].length);
      out.push(`<h${lvl}>${m[2]}</h${lvl}>`);
      continue;
    }
    if (/^([-*_])\1{2,}$/.test(line)) { flushPara(); closeList(); out.push('<hr>'); continue; }
    if ((m = line.match(/^(?:&gt;|>)\s?(.*)$/))) {
      flushPara(); closeList();
      out.push(`<blockquote><p>${m[1]}</p></blockquote>`);
      continue;
    }
    if ((m = line.match(/^[-*+]\s+(.*)$/))) {
      flushPara();
      if (list !== 'ul') { closeList(); out.push('<ul>'); list = 'ul'; }
      let item = m[1];
      if (/^\[[ xX]\]\s+/.test(item)) {
        const checked = /^\[[xX]\]/.test(item);
        item = item.replace(/^\[[ xX]\]\s+/, '');
        out.push(`<li class="task">${checked ? '☑' : '☐'} ${item}</li>`);
      } else {
        out.push(`<li>${item}</li>`);
      }
      continue;
    }
    if ((m = line.match(/^\d+[.)]\s+(.*)$/))) {
      flushPara();
      if (list !== 'ol') { closeList(); out.push('<ol>'); list = 'ol'; }
      out.push(`<li>${m[1]}</li>`);
      continue;
    }
    closeList();
    para.push(line);
  }
  flushPara(); closeList();
  return out.join('');
}

function initials(name) {
  const n = String(name || '').trim();
  if (!n) return 'S';
  const parts = n.split(/\s+/);
  if (parts.length > 1) return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
  return n.slice(0, 2).toUpperCase();
}

function firstName(name) {
  return String(name || '').trim().split(/\s+/)[0] || '同学';
}

function topicEmoji(topic) {
  const t = String(topic || '');
  const rules = [
    [/python|编程|代码|java|算法|前端|后端|golang|rust|react|linux|数据库/i, '💻'],
    [/数学|物理|化学|生物|微积分|线性代数|统计|概率|几何/i, '🧪'],
    [/英语|日语|韩语|法语|德语|西班牙语|俄语|意大利语|葡萄牙语|阿拉伯语|雅思|托福|口语|单词|语言|翻译/i, '🌍'],
    [/历史|哲学|文学|政治|经济|法律|心理|社会/i, '📚'],
    [/设计|绘画|摄影|音乐|吉他|钢琴|艺术|剪辑|写作|书法/i, '🎨'],
    [/考试|考研|公考|证书|面试|执业|资格/i, '🎯'],
    [/机器|人工智能|\bai\b|深度学习|数据科学|神经网络/i, '🤖'],
    [/健身|运动|健康|营养|瑜伽|跑步|篮球|足球/i, '🏃'],
    [/商业|管理|营销|金融|投资|创业|产品/i, '📈'],
  ];
  for (const [re, emoji] of rules) if (re.test(t)) return emoji;
  return '📖';
}

function fmtDate(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (isNaN(d.getTime())) return '';
  return `${d.getMonth() + 1}月${d.getDate()}日`;
}

function fmtWhen(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  const now = new Date();
  const diff = d.getTime() - now.getTime();
  const day = 86400000;
  if (diff <= 0) {
    const mins = Math.round(-diff / 60000);
    if (mins < 60) return mins <= 1 ? '即将到期' : `${mins} 分钟后`;
    return '已到期';
  }
  if (diff < day) return '今天';
  if (diff < day * 2) return '明天';
  const days = Math.ceil(diff / day);
  if (days <= 30) return `${days} 天后`;
  return fmtDate(iso);
}

function localDateKey(d = new Date()) {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

function greeting() {
  const h = new Date().getHours();
  if (h < 5) return '夜深了';
  if (h < 11) return '早上好';
  if (h < 14) return '中午好';
  if (h < 18) return '下午好';
  return '晚上好';
}

function pct(done, total) {
  if (!total) return 0;
  return Math.round((done / total) * 100);
}

function ringSVG(percent, size = 92) {
  const r = 40;
  const c = 2 * Math.PI * r;
  const off = c - (Math.min(100, Math.max(0, percent)) / 100) * c;
  return `<div class="ring" style="width:${size}px;height:${size}px">
    <svg width="${size}" height="${size}" viewBox="0 0 92 92">
      <circle cx="46" cy="46" r="${r}" fill="none" stroke="var(--surface-3)" stroke-width="8"/>
      <circle cx="46" cy="46" r="${r}" fill="none" stroke="var(--brand)" stroke-width="8" stroke-linecap="round"
        stroke-dasharray="${c.toFixed(1)}" stroke-dashoffset="${off.toFixed(1)}"/>
    </svg>
    <div class="ring-text">${percent}%</div>
  </div>`;
}

/* ---------------- 图标 ---------------- */

const ICONS = {
  'home': '<path d="m3 10 9-7 9 7v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M9 22V12h6v10"/>',
  'book-open': '<path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z"/><path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z"/>',
  'refresh': '<path d="M21 12a9 9 0 1 1-3-6.7"/><path d="M21 3v6h-6"/>',
  'settings': '<path d="M12 15.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7Z"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1Z"/>',
  'plus': '<path d="M5 12h14"/><path d="M12 5v14"/>',
  'arrow-right': '<path d="M5 12h14"/><path d="m12 5 7 7-7 7"/>',
  'arrow-left': '<path d="M19 12H5"/><path d="m12 19-7-7 7-7"/>',
  'chevron-right': '<path d="m9 18 6-6-6-6"/>',
  'chevron-left': '<path d="m15 18-6-6 6-6"/>',
  'chevron-down': '<path d="m6 9 6 6 6-6"/>',
  'check': '<path d="M20 6 9 17l-5-5"/>',
  'check-circle': '<circle cx="12" cy="12" r="9"/><path d="m8.5 12 2.5 2.5 4.5-5"/>',
  'x': '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
  'trash': '<path d="M3 6h18"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M10 11v6"/><path d="M14 11v6"/>',
  'sparkles': '<path d="m12 3 1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9Z"/><path d="M19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8Z"/>',
  'send': '<path d="m22 2-7 20-4-9-9-4Z"/><path d="M22 2 11 13"/>',
  'clock': '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  'target': '<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="5"/><circle cx="12" cy="12" r="1"/>',
  'flame': '<path d="M8.5 14.5A2.5 2.5 0 0 0 11 17c1.4 0 2.5-1.1 2.5-2.5 0-1-.5-1.8-1.2-2.5C11 10.8 10 9.3 10 7c0-1.6.9-3 2.2-3.8C10.4 3.8 8 6.6 8 10c0 .9.2 1.7.5 2.4Z"/><path d="M12 22a8 8 0 1 0 0-16 8 8 0 0 0 0 16Z"/>',
  'layers': '<path d="m12 2 9 5-9 5-9-5Z"/><path d="m3 12 9 5 9-5"/><path d="m3 17 9 5 9-5"/>',
  'play': '<path d="m7 4 13 8-13 8Z"/>',
  'more': '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
  'moon': '<path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8Z"/>',
  'sun': '<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.9 4.9 1.4 1.4"/><path d="m17.7 17.7 1.4 1.4"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.3 17.7-1.4 1.4"/><path d="m19.1 4.9-1.4 1.4"/>',
  'monitor': '<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8"/><path d="M12 17v4"/>',
  'log-out': '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>',
  'user': '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
  'lock': '<rect x="3" y="11" width="18" height="10" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
  'mail': '<rect x="2" y="4" width="20" height="16" rx="2"/><path d="m2 7 10 6 10-6"/>',
  'key': '<circle cx="7.5" cy="15.5" r="4.5"/><path d="m11 12 9-9"/><path d="m16 7 3 3"/><path d="m18 5 2 2"/>',
  'wand': '<path d="m15 4 5 5"/><path d="M3 21 16.5 7.5"/><path d="m6 3 .8 2.2L9 6l-2.2.8L6 9l-.8-2.2L3 6l2.2-.8Z"/><path d="M19 12l.6 1.4L21 14l-1.4.6L19 16l-.6-1.4L17 14l1.4-.6Z"/>',
  'clipboard': '<rect x="5" y="4" width="14" height="18" rx="2"/><path d="M9 4V3a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v1"/><path d="M9 10h6"/><path d="M9 14h6"/><path d="M9 18h4"/>',
  'brain': '<path d="M12 5a3 3 0 0 0-5.7-1.3A3 3 0 0 0 4 7a3 3 0 0 0-1 4.6A3 3 0 0 0 4 17a3 3 0 0 0 3 3 3 3 0 0 0 5-2.2Z"/><path d="M12 5a3 3 0 0 1 5.7-1.3A3 3 0 0 1 20 7a3 3 0 0 1 1 4.6A3 3 0 0 1 20 17a3 3 0 0 1-3 3 3 3 0 0 1-5-2.2Z"/><path d="M12 5v14"/>',
  'calendar': '<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M16 3v4"/><path d="M8 3v4"/><path d="M3 11h18"/>',
  'alert': '<circle cx="12" cy="12" r="9"/><path d="M12 8v5"/><path d="M12 16.5h.01"/>',
  'info': '<circle cx="12" cy="12" r="9"/><path d="M12 11v5"/><path d="M12 7.5h.01"/>',
  'eye': '<path d="M2 12s3.5-6.5 10-6.5S22 12 22 12s-3.5 6.5-10 6.5S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/>',
  'eye-off': '<path d="m3 3 18 18"/><path d="M10.6 5.6A10.7 10.7 0 0 1 12 5.5c6.5 0 10 6.5 10 6.5a17 17 0 0 1-3 3.6"/><path d="M6.2 6.2A17 17 0 0 0 2 12s3.5 6.5 10 6.5a10 10 0 0 0 4.2-.9"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2"/>',
  'menu': '<path d="M3 6h18"/><path d="M3 12h18"/><path d="M3 18h18"/>',
  'award': '<circle cx="12" cy="9" r="6"/><path d="m8.5 14-1 8 4.5-2.5L16.5 22l-1-8"/>',
  'timer': '<circle cx="12" cy="13" r="8"/><path d="M12 9v4l2.5 2.5"/><path d="M9 2h6"/>',
  'edit': '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>',
  'zap': '<path d="M13 2 4 14h6l-1 8 9-12h-6Z"/>',
  'graduation': '<path d="m22 9-10-5L2 9l10 5 10-5Z"/><path d="M6 11v5c0 1.5 2.7 3 6 3s6-1.5 6-3v-5"/><path d="M22 9v6"/>',
  'chart': '<path d="M3 3v18h18"/><rect x="6" y="12" width="3" height="6" rx="1"/><rect x="11" y="8" width="3" height="10" rx="1"/><rect x="16" y="5" width="3" height="13" rx="1"/>',
  'external': '<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5"/>',
  'search': '<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>',
  'folder': '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>',
  'globe': '<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a15 15 0 0 1 0 18a15 15 0 0 1 0-18Z"/>',
};

function icon(name, size = 20) {
  return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name] || ''}</svg>`;
}

/* ---------------- 主题 ---------------- */

const THEME_KEY = 'sh_theme';
const mq = window.matchMedia('(prefers-color-scheme: dark)');

function getThemePref() {
  try { return localStorage.getItem(THEME_KEY) || 'system'; } catch (e) { return 'system'; }
}

function applyTheme(pref) {
  const dark = pref === 'dark' || (pref === 'system' && mq.matches);
  document.documentElement.setAttribute('data-theme', dark ? 'dark' : 'light');
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute('content', dark ? '#0d0f14' : '#f5f6f8');
}

function setTheme(pref) {
  try { localStorage.setItem(THEME_KEY, pref); } catch (e) { /* ignore */ }
  applyTheme(pref);
  $$('.theme-opt').forEach(b => b.classList.toggle('on', b.dataset.theme === pref));
}

mq.addEventListener('change', () => { if (getThemePref() === 'system') applyTheme('system'); });

/* ---------------- API ---------------- */

class ApiError extends Error {
  constructor(message, code, status) {
    super(message);
    this.code = code;
    this.status = status;
  }
}

async function api(path, opts = {}) {
  const init = {
    method: opts.method || 'GET',
    credentials: 'same-origin',
    headers: {},
  };
  if (opts.body !== undefined) {
    init.headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(opts.body);
  }
  let res;
  try {
    res = await fetch(path, init);
  } catch (e) {
    throw new ApiError('网络连接失败，请检查服务是否运行', 'network', 0);
  }
  let data = null;
  const ct = res.headers.get('content-type') || '';
  if (ct.includes('application/json')) {
    try { data = await res.json(); } catch (e) { data = null; }
  }
  if (res.status === 401 && !opts.silent401) {
    state.user = null;
    if (location.hash !== '#/login') location.hash = '#/login';
    else render();
    throw new ApiError('登录已过期，请重新登录', 'unauthorized', 401);
  }
  if (!res.ok) {
    const msg = (data && (data.error || data.message)) || `请求失败（${res.status}）`;
    throw new ApiError(msg, data && data.code, res.status);
  }
  return data;
}

/* ---------------- Toast / Modal ---------------- */

function toast(message, type = 'info', ms = 3800) {
  let box = $('.toasts');
  if (!box) {
    box = document.createElement('div');
    box.className = 'toasts';
    document.body.appendChild(box);
  }
  const t = document.createElement('div');
  t.className = 'toast ' + type;
  const ic = type === 'ok' ? 'check' : type === 'err' ? 'alert' : 'info';
  t.innerHTML = `<span class="ti">${icon(ic, 14)}</span><div>${esc(message)}</div>`;
  box.appendChild(t);
  setTimeout(() => {
    t.classList.add('leaving');
    setTimeout(() => t.remove(), 220);
  }, ms);
}

function mountModal(html, opts = {}) {
  closeModal();
  const wrap = document.createElement('div');
  wrap.className = 'modal-backdrop';
  wrap.id = 'modal-root';
  wrap.innerHTML = `<div class="modal ${opts.wide ? 'wide' : ''}">${html}</div>`;
  document.body.appendChild(wrap);
  document.body.style.overflow = 'hidden';
  if (opts.closeOnBackdrop !== false) {
    wrap.addEventListener('mousedown', (e) => { if (e.target === wrap) closeModal(); });
  }
  return wrap;
}

function closeModal() {
  const m = document.getElementById('modal-root');
  if (m) m.remove();
  document.body.style.overflow = '';
}

function confirmDialog(title, text, confirmText = '确认', danger = false) {
  return new Promise((resolve) => {
    const wrap = mountModal(`
      <div class="modal-head">
        <div><h2>${esc(title)}</h2><p>${esc(text)}</p></div>
      </div>
      <div class="modal-foot">
        <button class="btn btn-ghost" data-confirm="0">取消</button>
        <button class="btn ${danger ? 'btn-danger' : 'btn-primary'}" data-confirm="1">${esc(confirmText)}</button>
      </div>`, { closeOnBackdrop: false });
    const done = (v) => { closeModal(); resolve(v); };
    wrap.addEventListener('click', (e) => {
      if (e.target === wrap) return done(false);
      const b = e.target.closest('[data-confirm]');
      if (b) done(b.dataset.confirm === '1');
    });
  });
}

/* ---------------- 路由与外壳 ---------------- */

let renderSeq = 0;

function routeInfo() {
  const h = (location.hash || '#/dashboard').replace(/^#\/?/, '') || 'dashboard';
  const parts = h.split('/').filter(Boolean);
  return { name: parts[0] || 'dashboard', id: parts[1] ? Number(parts[1]) : 0 };
}

function go(hash) {
  if (location.hash === hash) render();
  else location.hash = hash;
}

function shellHTML() {
  return `
  <div class="shell">
    <div class="sidebar-scrim" id="sidebar-scrim" data-action="close-sidebar"></div>
    <aside class="sidebar" id="sidebar">
      <a class="brand" href="#/dashboard">
        <span class="brand-mark">${icon('book-open', 20)}</span>
        <span><span class="brand-name">StudyHub</span><span class="brand-sub" style="display:block">学习中心</span></span>
      </a>
      <nav class="nav">
        <a class="nav-item" data-nav="dashboard" href="#/dashboard">${icon('home', 19)}<span>总览</span></a>
        <a class="nav-item" data-nav="plans" href="#/plans">${icon('book-open', 19)}<span>学习计划</span></a>
        <a class="nav-item" data-nav="reviews" href="#/reviews">${icon('refresh', 19)}<span>复习中心</span><span id="nav-review-badge" class="nav-badge hidden">0</span></a>
        <a class="nav-item" data-nav="usage" href="#/usage">${icon('chart', 19)}<span>用量统计</span></a>
        <div class="nav-label">账户</div>
        <a class="nav-item" data-nav="settings" href="#/settings">${icon('settings', 19)}<span>设置</span></a>
      </nav>
      <div class="sidebar-foot">
        <div class="user-card">
          <div class="avatar" id="shell-avatar">S</div>
          <div style="min-width:0">
            <div class="u-name" id="shell-name">学习者</div>
            <div class="u-mail" id="shell-mail"></div>
          </div>
          <button class="logout btn btn-icon btn-text" data-action="logout" title="退出登录" aria-label="退出登录">${icon('log-out', 17)}</button>
        </div>
      </div>
    </aside>
    <main class="main">
      <div class="mobile-bar">
        <button class="hamburger" data-action="open-sidebar" aria-label="打开菜单">${icon('menu', 20)}</button>
        <a class="brand" href="#/dashboard">
          <span class="brand-mark">${icon('book-open', 18)}</span>
          <span class="brand-name">StudyHub</span>
        </a>
        <span class="spacer"></span>
        <div class="avatar" id="shell-avatar-m" style="width:32px;height:32px;font-size:12px">S</div>
      </div>
      <div id="view" class="view"></div>
    </main>
  </div>`;
}

function ensureShell() {
  if (!$('.shell')) {
    document.body.innerHTML = shellHTML();
  }
  updateUserCard();
}

function updateUserCard() {
  if (!state.user) return;
  const name = state.user.name || '学习者';
  const ini = initials(name);
  const set = (id, val) => { const el = document.getElementById(id); if (el) el.textContent = val; };
  set('shell-name', name);
  set('shell-mail', state.user.email || '');
  set('shell-avatar', ini);
  set('shell-avatar-m', ini);
  $$('.avatar').forEach(el => { if (el.id === 'shell-avatar' || el.id === 'shell-avatar-m') el.textContent = ini; });
  updateNavBadge();
}

function updateNavBadge() {
  const b = document.getElementById('nav-review-badge');
  if (!b) return;
  if (state.dueCount > 0) {
    b.textContent = state.dueCount > 99 ? '99+' : String(state.dueCount);
    b.classList.remove('hidden');
  } else {
    b.classList.add('hidden');
  }
}

function setActiveNav(name) {
  $$('.nav-item[data-nav]').forEach(el => {
    const on = el.dataset.nav === name || (name === 'plan' || name === 'lesson') && el.dataset.nav === 'plans';
    el.classList.toggle('active', on);
  });
}

async function render() {
  const seq = ++renderSeq;
  closeModal();
  if (!state.user) {
    document.body.innerHTML = authHTML();
    return;
  }
  ensureShell();
  const { name, id } = routeInfo();
  setActiveNav(name);
  const view = document.getElementById('view');
  if (!view) return;
  try {
    if (name === 'dashboard') await viewDashboard(view, seq);
    else if (name === 'plans') await viewPlans(view, seq);
    else if (name === 'plan') await viewPlan(view, seq, id);
    else if (name === 'lesson') await viewLesson(view, seq, id);
    else if (name === 'reviews') await viewReviews(view, seq);
    else if (name === 'usage') await viewUsage(view, seq);
    else if (name === 'settings') await viewSettings(view, seq);
    else { location.hash = '#/dashboard'; }
  } catch (err) {
    if (seq !== renderSeq) return;
    if (err instanceof ApiError && err.status === 401) return;
    view.innerHTML = errorHTML(err.message || '页面加载失败');
  }
  updateNavBadge();
}

function errorHTML(message) {
  return `<div class="empty error-page">
    <div class="empty-art">${icon('alert', 30)}</div>
    <h3>加载失败</h3>
    <p>${esc(message)}</p>
    <div class="row">
      <button class="btn btn-primary" data-action="reload">重新加载</button>
      <a class="btn btn-ghost" href="#/dashboard">回到总览</a>
    </div>
  </div>`;
}

/* ---------------- 登录 / 注册 ---------------- */

function authHTML() {
  const isReg = state.authMode === 'register';
  return `
  <div class="auth">
    <section class="auth-brand">
      <div class="brand">
        <span class="brand-mark">${icon('book-open', 20)}</span>
        <span><span class="brand-name">StudyHub</span><span class="brand-sub" style="display:block">学习中心</span></span>
      </div>
      <div class="auth-hero">
        <h1>想学什么，<br>就从这里开始。</h1>
        <p>通用学习平台。输入任何你想学的主题，StudyHub 会为你规划路径、讲解知识、出题检验，并按照遗忘曲线安排复习。</p>
        <div class="auth-features">
          <div class="auth-feature">
            <span class="fi">${icon('wand', 18)}</span>
            <div><div class="ft">AI 定制学习路径</div><div class="fs">从目标出发，拆成循序渐进的模块与课时</div></div>
          </div>
          <div class="auth-feature">
            <span class="fi">${icon('brain', 18)}</span>
            <div><div class="ft">随堂 AI 辅导</div><div class="fs">哪里不懂问哪里，结合讲义给出具体解释</div></div>
          </div>
          <div class="auth-feature">
            <span class="fi">${icon('refresh', 18)}</span>
            <div><div class="ft">遗忘曲线复习</div><div class="fs">错题与要点自动进入复习队列，越学越牢</div></div>
          </div>
        </div>
      </div>
      <div class="auth-foot">StudyHub · 任何主题，都可以开始学</div>
    </section>
    <section class="auth-panel">
      <div class="auth-card">
        <div class="auth-tabs">
          <button class="${!isReg ? 'on' : ''}" data-action="auth-mode" data-mode="login">登录</button>
          ${state.demoMode ? '' : `<button class="${isReg ? 'on' : ''}" data-action="auth-mode" data-mode="register">注册</button>`}
        </div>
        <h2>${isReg ? '创建你的学习空间' : '欢迎回来'}</h2>
        <p class="sub">${isReg ? '注册后即可创建学习计划，所有数据保存在你自己的服务器上。' : '登录后继续你的学习进度。'}</p>
        <form id="auth-form" class="auth-form">
          ${isReg ? `<div class="field"><label for="auth-name">昵称</label><input class="input" id="auth-name" name="name" maxlength="40" required placeholder="怎么称呼你？" autocomplete="nickname"></div>` : ''}
          <div class="field"><label for="auth-email">邮箱</label><input class="input" id="auth-email" name="email" type="email" required placeholder="you@example.com" autocomplete="email"></div>
          <div class="field"><label for="auth-password">密码</label><input class="input" id="auth-password" name="password" type="password" required minlength="8" placeholder="${isReg ? '至少 8 位字符' : '输入密码'}" autocomplete="${isReg ? 'new-password' : 'current-password'}"></div>
          <div id="auth-error" class="auth-error hidden"></div>
          <button class="btn btn-primary btn-lg btn-block" id="auth-submit" type="submit">${isReg ? '创建账号' : '登录'}</button>
        </form>
        <div class="auth-switch">
          ${state.demoMode
            ? '演示环境暂不开放注册，请使用活动提供的测试账号登录。'
            : `${isReg ? '已经有账号了？' : '还没有账号？'}
               <button data-action="auth-mode" data-mode="${isReg ? 'login' : 'register'}">${isReg ? '直接登录' : '免费注册'}</button>`}
        </div>
        <div class="auth-note">${state.demoMode ? '演示环境：模型与检索设置只读，AI 每日用量有限。' : '学习数据仅保存在你部署的服务器与数据库中。'}</div>
      </div>
    </section>
  </div>`;
}

async function submitAuth(form) {
  const isReg = state.authMode === 'register';
  const errBox = document.getElementById('auth-error');
  const btn = document.getElementById('auth-submit');
  const fd = new FormData(form);
  const body = {
    email: String(fd.get('email') || '').trim(),
    password: String(fd.get('password') || ''),
  };
  if (isReg) body.name = String(fd.get('name') || '').trim();
  if (errBox) { errBox.textContent = ''; errBox.classList.add('hidden'); }
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 请稍候…'; }
  try {
    const res = await api(isReg ? '/api/auth/register' : '/api/auth/login', { method: 'POST', body });
    state.user = res.user;
    state.dueCount = 0;
    await loadLLMSettings();
    if (location.hash !== '#/dashboard') location.hash = '#/dashboard';
    render();
    toast(isReg ? '账号已创建，开始学习吧' : `欢迎回来，${firstName(state.user.name)}`, 'ok');
  } catch (e) {
    if (errBox) { errBox.textContent = e.message; errBox.classList.remove('hidden'); }
    if (btn) { btn.disabled = false; btn.textContent = isReg ? '创建账号' : '登录'; }
  }
}

/* ---------------- 总览 ---------------- */

async function viewDashboard(view, seq) {
  view.innerHTML = `<div class="empty" style="min-height:40vh"><span class="spin" style="color:var(--brand);width:24px;height:24px"></span></div>`;
  const [sres, pres, dres] = await Promise.all([
    api('/api/stats'), api('/api/plans'), api('/api/reviews/due'),
  ]);
  if (seq !== renderSeq) return;
  const stats = sres.stats;
  const plans = pres.plans;
  const due = dres.reviews;
  state.dueCount = dres.due_count;
  updateNavBadge();

  let activePlan = plans.find(p => p.total_lessons > 0 && p.done_lessons < p.total_lessons)
    || plans.find(p => p.total_lessons === 0) || null;
  let next = null;
  if (activePlan) {
    try {
      const d = await api('/api/plans/' + activePlan.id);
      if (seq !== renderSeq) return;
      activePlan = d.plan;
      next = d.next_lesson;
    } catch (e) { /* ignore */ }
  }

  const week = stats.week || [];
  const weekMax = Math.max(1, ...week.map(d => d.count));
  const weekSum = week.reduce((a, b) => a + b.count, 0);
  const todayKey = localDateKey();

  const statCard = (cls, ic, value, label, note) => `
    <div class="card stat-card">
      <div class="stat-top"><span class="stat-icon ${cls}">${icon(ic, 18)}</span><span class="stat-note">${note || ''}</span></div>
      <div class="stat-value">${value}</div>
      <div class="stat-label">${label}</div>
    </div>`;

  const planCards = plans.slice(0, 3).map(planCardHTML).join('');

  view.innerHTML = `
    <section class="hero">
      <div class="hello">${greeting()}，${esc(firstName(state.user.name))}</div>
      <h1>今天想学点什么？</h1>
      <p>输入任何主题——语言、编程、数学、考试、乐器或兴趣爱好，StudyHub 会为你规划一条可执行的学习路径。</p>
      <div class="hero-form">
        <input class="input" id="hero-topic" maxlength="120" placeholder="例如：Python 编程入门、微积分、雅思口语、摄影构图…">
        <button class="btn" data-action="hero-create">开始学习 ${icon('arrow-right', 17)}</button>
      </div>
      <div class="hero-ideas">
        ${['Python 编程入门', '大学物理·力学', '雅思口语 6.5', '机器学习基础', '中国近代史', '吉他弹唱'].map(t =>
          `<span class="hero-idea" data-action="hero-idea" data-topic="${esc(t)}">${esc(t)}</span>`).join('')}
      </div>
    </section>

    <div class="stat-grid">
      ${statCard('i-brand', 'layers', stats.plans, '学习计划', '进行中')}
      ${statCard('i-green', 'check-circle', stats.lessons_done, '已学课时', '累计完成')}
      ${statCard('i-amber', 'flame', stats.streak_days, '连续学习', stats.streak_days > 0 ? '天' : '从今天开始')}
      ${statCard('i-red', 'refresh', stats.due_reviews, '待复习', stats.due_reviews > 0 ? '该巩固了' : '暂无到期')}
    </div>

    ${plans.length === 0 ? `
      <div class="card mt-6">
        <div class="empty">
          <div class="empty-art">${icon('graduation', 30)}</div>
          <h3>从第一个学习计划开始</h3>
          <p>告诉 StudyHub 你想学什么，AI 会把它拆成模块和课时，并带着你一节一节学下去。</p>
          <button class="btn btn-primary" data-action="open-plan-modal">${icon('plus', 17)} 创建学习计划</button>
        </div>
      </div>` : `
      <div class="dash-grid">
        <div class="col" style="gap:16px">
          ${activePlan ? continueCardHTML(activePlan, next) : ''}
          <div class="card card-pad">
            <div class="row" style="justify-content:space-between">
              <h2 style="font-size:16px;margin:0">本周学习</h2>
              <span class="text-xs muted">共 ${weekSum} 次学习动作</span>
            </div>
            <div class="week-chart">
              ${week.map(d => {
                const h = d.count === 0 ? 4 : Math.max(8, Math.round((d.count / weekMax) * 100));
                return `<div class="week-bar ${d.date === todayKey ? 'today' : ''}">
                  <div class="bar-track"><div class="bar-fill" style="height:${h}%"></div></div>
                  <div class="bar-label">${d.label}</div>
                </div>`;
              }).join('')}
            </div>
          </div>
        </div>
        <div class="col" style="gap:16px">
          <div class="card card-pad">
            <div class="row" style="justify-content:space-between;margin-bottom:6px">
              <h2 style="font-size:16px;margin:0">今天要复习</h2>
              <span class="chip ${due.length ? 'chip-amber' : ''}">${dres.due_count} 张</span>
            </div>
            ${due.length ? due.slice(0, 4).map(r => `
              <div class="mini-review">
                <span class="dot"></span>
                <div style="min-width:0"><div class="t">${esc(r.concept)}</div><div class="s">${esc(r.plan_topic)} · ${esc(r.lesson_title)}</div></div>
              </div>`).join('') : `<div class="text-sm muted" style="padding:18px 0 8px">今天没有到期的复习，可以去学新内容。</div>`}
            <a class="btn ${due.length ? 'btn-soft' : 'btn-ghost'} btn-block mt-4" href="#/reviews">${due.length ? '开始复习' : '查看复习计划'}</a>
          </div>
          <div class="card card-pad">
            <h2 style="font-size:16px;margin:0 0 6px">最近动态</h2>
            ${(stats.recent || []).length ? stats.recent.map(a => `
              <div class="activity-item">
                <span class="activity-icon">${icon(activityIcon(a.kind), 15)}</span>
                <div style="min-width:0"><div class="t">${esc(a.detail || activityLabel(a.kind))}</div>
                  <div class="s">${esc(a.plan_name || '')} · ${fmtDate(a.at)}</div></div>
              </div>`).join('') : `<div class="text-sm muted" style="padding:16px 0 6px">开始第一节课后，这里会记录你的学习动态。</div>`}
          </div>
        </div>
      </div>
      <div class="section-title">
        <h2>我的学习计划</h2>
        <a class="more" href="#/plans">全部计划 ${icon('chevron-right', 14)}</a>
      </div>
      <div class="plan-grid">${planCards}</div>
    `}
  `;
}

function activityIcon(kind) {
  if (kind === 'lesson_done') return 'check-circle';
  if (kind === 'quiz') return 'clipboard';
  if (kind === 'review') return 'refresh';
  return 'zap';
}

function activityLabel(kind) {
  if (kind === 'lesson_done') return '完成了一节课';
  if (kind === 'quiz') return '完成了一次练习';
  if (kind === 'review') return '完成了一次复习';
  return '学习动态';
}

function continueCardHTML(plan, next) {
  const p = pct(plan.done_lessons, plan.total_lessons);
  return `
    <div class="card card-pad continue-card">
      <div class="row" style="justify-content:space-between">
        <span class="eyebrow">继续学习</span>
        <span class="chip chip-brand">${esc(plan.level)}</span>
      </div>
      <div class="row" style="gap:12px;align-items:flex-start">
        <span class="plan-emoji">${topicEmoji(plan.topic)}</span>
        <div style="min-width:0">
          <h3>${esc(plan.topic)}</h3>
          <div class="text-xs muted">${plan.done_lessons}/${plan.total_lessons} 节 · ${p}%</div>
        </div>
      </div>
      <div class="lesson-goal">${next
        ? `下一节：<strong>${esc(next.title)}</strong><br><span style="color:var(--faint)">${esc(next.objective || '')}</span>`
        : '课程已全部学完，去复习巩固，或再学一个新主题。'}</div>
      <div class="progress"><span style="width:${p}%"></span></div>
      <div class="continue-foot">
        <span class="text-xs muted">${next ? '保持节奏，今天再进一步' : '可以回顾任意课时'}</span>
        <a class="btn btn-primary btn-sm" href="${next ? '#/lesson/' + next.id : '#/plan/' + plan.id}">
          ${next ? '继续学习' : '查看课程'} ${icon('arrow-right', 15)}
        </a>
      </div>
    </div>`;
}

/* ---------------- 学习计划列表 ---------------- */

function planCardHTML(p) {
  const percent = pct(p.done_lessons, p.total_lessons);
  const done = p.total_lessons > 0 && p.done_lessons >= p.total_lessons;
  return `
    <div class="card card-hover plan-card" data-href="#/plan/${p.id}" role="link" tabindex="0">
      <button class="btn btn-icon btn-text plan-menu" data-action="plan-delete" data-id="${p.id}" title="删除计划" aria-label="删除计划">${icon('trash', 15)}</button>
      <div class="plan-top">
        <div class="plan-emoji">${topicEmoji(p.topic)}</div>
        <div style="min-width:0">
          <h3>${esc(p.topic)}</h3>
          <div class="plan-goal">${esc(p.goal || p.summary || '还没有填写具体目标，可以边学边明确')}</div>
        </div>
      </div>
      <div class="plan-meta">
        <span class="chip">${esc(p.level)}</span>
        <span class="chip">${icon('clock', 12)} ${p.daily_minutes} 分钟/天</span>
        <span class="chip">${p.total_lessons} 节</span>
        ${done ? '<span class="chip chip-green">已完成</span>' : ''}
      </div>
      <div class="plan-progress">
        <div class="row"><span>学习进度</span><span>${p.done_lessons}/${p.total_lessons} · ${percent}%</span></div>
        <div class="progress ${done ? 'green' : ''}"><span style="width:${percent}%"></span></div>
      </div>
    </div>`;
}

async function viewPlans(view, seq) {
  view.innerHTML = `<div class="empty" style="min-height:30vh"><span class="spin" style="color:var(--brand);width:24px;height:24px"></span></div>`;
  const res = await api('/api/plans');
  if (seq !== renderSeq) return;
  const plans = res.plans;
  const filter = state.planFilter;
  const filtered = plans.filter(p => {
    if (filter === 'active') return p.done_lessons < p.total_lessons || p.total_lessons === 0;
    if (filter === 'done') return p.total_lessons > 0 && p.done_lessons >= p.total_lessons;
    return true;
  });
  view.innerHTML = `
    <div class="page-head">
      <div><h1>学习计划</h1><p>你想学的每一个主题，都可以成为一条清晰的学习路径。</p></div>
      <button class="btn btn-primary" data-action="open-plan-modal">${icon('plus', 17)} 新建学习计划</button>
    </div>
    <div class="row wrap" style="margin-bottom:18px">
      <div class="seg">
        <button class="${filter === 'all' ? 'on' : ''}" data-action="plan-filter" data-filter="all">全部 ${plans.length}</button>
        <button class="${filter === 'active' ? 'on' : ''}" data-action="plan-filter" data-filter="active">进行中</button>
        <button class="${filter === 'done' ? 'on' : ''}" data-action="plan-filter" data-filter="done">已完成</button>
      </div>
    </div>
    ${filtered.length ? `<div class="plan-grid">${filtered.map(planCardHTML).join('')}</div>` : `
      <div class="card"><div class="empty">
        <div class="empty-art">${icon(filter === 'done' ? 'award' : 'book-open', 30)}</div>
        <h3>${filter === 'done' ? '还没有完成的计划' : plans.length ? '这个筛选下暂时没有计划' : '还没有学习计划'}</h3>
        <p>${filter === 'done' ? '完成一门课程后，它会出现在这里。' : '输入一个主题，让 StudyHub 为你规划学习路径。'}</p>
        <button class="btn btn-primary" data-action="open-plan-modal">${icon('plus', 17)} 新建学习计划</button>
      </div></div>`}
  `;
}

/* ---------------- 新建计划 ---------------- */

const TOPIC_IDEAS = ['Python 编程入门', '大学物理·力学', '雅思口语 6.5', '机器学习基础', '中国近代史', '吉他弹唱', '商业数据分析', '摄影构图'];

function openPlanModal(prefill = '') {
  mountModal(`
    <form id="create-plan-form">
      <div class="modal-head">
        <div><h2>新建学习计划</h2><p>不用提前想清楚怎么学，告诉 StudyHub 你想学什么就够了。</p></div>
        <button type="button" class="modal-close" data-action="close-modal" aria-label="关闭">${icon('x', 17)}</button>
      </div>
      <div class="modal-body">
        <div class="field">
          <label for="create-topic">想学什么 <span style="color:var(--red)">*</span></label>
          <input class="input" id="create-topic" name="topic" maxlength="120" required
            placeholder="例如：Python 编程入门、微积分、雅思口语、摄影构图…" value="${esc(prefill)}">
          <div class="idea-chips">
            ${TOPIC_IDEAS.map(t => `<span class="idea-chip" data-action="pick-topic" data-topic="${esc(t)}">${esc(t)}</span>`).join('')}
          </div>
        </div>
        <div class="field">
          <label for="create-goal">学习目标（选填）</label>
          <textarea class="textarea" id="create-goal" name="goal" maxlength="500"
            placeholder="例如：三个月内能独立写一个数据分析脚本；或：通过期末考试。写清楚了，路径会更贴合你。"></textarea>
          <div class="hint">学习内部系统、小众项目或你自己做的产品时，强烈建议在高级设置中导入 README / 设计文档，否则模型只能按主题泛化。</div>
        </div>
        <div class="field">
          <label>当前水平</label>
          <input type="hidden" name="level" id="create-level" value="入门">
          <div class="seg" data-seg="level">
            ${['零基础', '入门', '进阶', '熟练'].map((v, i) => `<button type="button" class="${i === 1 ? 'on' : ''}" data-action="seg-pick" data-target="create-level" data-value="${v}">${v}</button>`).join('')}
          </div>
        </div>
        <div class="field">
          <label>每天愿意投入多久</label>
          <input type="hidden" name="daily_minutes" id="create-minutes" value="30">
          <div class="seg" data-seg="minutes">
            ${[15, 30, 45, 60].map(v => `<button type="button" class="${v === 30 ? 'on' : ''}" data-action="seg-pick" data-target="create-minutes" data-value="${v}">${v} 分钟</button>`).join('')}
          </div>
          <div class="hint">AI 会按这个节奏安排课程容量。</div>
        </div>
        <details class="advanced-box">
          <summary>${icon('settings', 15)} 高级设置 <span>参考资料 · 学习风格 · 前置知识</span></summary>
          <div class="advanced-inner">
            <div class="field">
              <label for="create-source">参考资料 / 知识来源（推荐）</label>
              <textarea class="textarea" id="create-source" name="source_text" maxlength="60000"
                style="min-height:120px"
                placeholder="把项目 README、设计文档、架构说明或课程笔记粘贴到这里。AI 会优先基于这些材料生成课程，而不是猜。"></textarea>
              <div class="row wrap" style="gap:8px">
                <button type="button" class="btn btn-ghost btn-sm" data-action="import-source">${icon('book-open', 15)} 导入文本文件</button>
                <span class="hint" id="source-count">0 / 60000 字</span>
              </div>
              <input type="file" id="source-file" accept=".md,.markdown,.txt,.rst,.json,.yaml,.yml,.go,.py,.ts,.tsx,.js,.java,.sql,.html,.css" multiple hidden>
              <div class="hint">支持 .md / .txt / 代码等文本文件。资料会作为课程依据；不提供时，AI 只能按主题泛化，容易“浮于表面”。</div>
            </div>
            <div class="field">
              <label for="create-folder">本地项目文件夹（可选）</label>
              <div class="input-group">
                <input class="input" id="create-folder" name="source_path" maxlength="1000" placeholder="例如：C:\Users\you\code\my-project">
                <button type="button" class="btn btn-ghost" data-action="scan-folder" data-mode="create">${icon('folder', 16)} 读取文件夹</button>
              </div>
              <input type="hidden" name="folder_text" id="create-folder-text">
              <input type="hidden" name="folder_files" id="create-folder-files" value="0">
              <div class="hint" id="create-folder-status">服务端会读取文本/代码文件，自动跳过 node_modules、.git、二进制与密钥文件。该功能会读取服务器本机文件，请只导入你信任的目录。</div>
            </div>
            <div class="field">
              <label>学习风格</label>
              <input type="hidden" name="style" id="create-style" value="平衡">
              <div class="seg" data-seg="style">
                ${[['平衡', '平衡兼顾'], ['原理优先', '原理优先'], ['应用优先', '应用优先']].map(([v, label], i) => `<button type="button" class="${i === 0 ? 'on' : ''}" data-action="seg-pick" data-target="create-style" data-value="${v}">${label}</button>`).join('')}
              </div>
              <div class="hint">原理优先会多讲推导与机制；应用优先会先给可运行例子、少讲理论；平衡则两者交替。</div>
            </div>
            <div class="field">
              <label for="create-prereq">前置知识</label>
              <textarea class="textarea" id="create-prereq" name="prerequisites" maxlength="1000"
                placeholder="例如：学过高等数学；线性代数只记得一点；完全没写过代码。写清楚哪些会、哪些不会，AI 会据此调整路径。"></textarea>
            </div>
            <div class="field">
              <label>前置知识怎么处理</label>
              <input type="hidden" name="prereq_mode" id="create-prereq-mode" value="auto">
              <div class="seg" data-seg="prereq">
                ${[['auto', '自动补课'], ['skip', '跳过前置'], ['just_in_time', '用到再补']].map(([v, label], i) => `<button type="button" class="${i === 0 ? 'on' : ''}" data-action="seg-pick" data-target="create-prereq-mode" data-value="${v}">${label}</button>`).join('')}
              </div>
              <div class="hint">自动补课会在开头加一个前置模块；跳过前置适合已经掌握；用到再补会在具体课时里插入简短回顾。</div>
            </div>
          </div>
        </details>
        <div id="create-error" class="auth-error hidden"></div>
      </div>
      <div class="modal-foot">
        <button type="button" class="btn btn-ghost" data-action="close-modal">取消</button>
        <button class="btn btn-primary" id="create-submit" type="submit">${icon('sparkles', 16)} 生成学习路径</button>
      </div>
    </form>`, { wide: false });
  setTimeout(() => {
    const t = document.getElementById('create-topic');
    if (t) t.focus();
    updateSourceCount();
  }, 60);
}

function updateSourceCount(taId = 'create-source', countId = 'source-count') {
  const ta = document.getElementById(taId);
  const el = document.getElementById(countId);
  if (!ta || !el) return;
  el.textContent = `${Array.from(ta.value).length} / 60000 字`;
}

async function importSourceFiles(files, taId = 'create-source', countId = 'source-count') {
  const ta = document.getElementById(taId);
  if (!ta || !files || !files.length) return;
  const parts = [];
  for (const f of files) {
    if (f.size > 4 * 1024 * 1024) {
      toast(`${f.name} 超过 4MB，已跳过`, 'err');
      continue;
    }
    try {
      const text = await f.text();
      parts.push(`===== 文件：${f.name} =====\n\n${text}`);
    } catch (e) {
      toast(`读取 ${f.name} 失败`, 'err');
    }
  }
  if (!parts.length) return;
  let combined = (ta.value.trim() ? ta.value.trim() + '\n\n' : '') + parts.join('\n\n');
  const chars = Array.from(combined);
  if (chars.length > 60000) {
    combined = chars.slice(0, 60000).join('');
    toast('资料已截断到 60000 字', 'info');
  }
  ta.value = combined;
  updateSourceCount(taId, countId);
  toast(`已导入 ${parts.length} 个文件`, 'ok');
}

async function scanFolder(mode) {
  const edit = mode === 'edit';
  const pathEl = document.getElementById(edit ? 'edit-folder' : 'create-folder');
  const textEl = document.getElementById(edit ? 'edit-folder-text' : 'create-folder-text');
  const filesEl = document.getElementById(edit ? 'edit-folder-files' : 'create-folder-files');
  const statusEl = document.getElementById(edit ? 'edit-folder-status' : 'create-folder-status');
  const btn = document.querySelector(`[data-action="scan-folder"][data-mode="${mode}"]`);
  if (!pathEl || !textEl || !filesEl) return;
  const path = pathEl.value.trim();
  if (!path) { toast('请先填写文件夹路径', 'err'); return; }
  const old = btn ? btn.innerHTML : '';
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 读取中…'; }
  try {
    const res = await api('/api/folders/scan', { method: 'POST', body: { path } });
    const f = res.folder || {};
    textEl.value = f.text || '';
    textEl.dataset.path = f.path || path;
    filesEl.value = String(f.files || 0);
    if (statusEl) {
      statusEl.style.color = 'var(--green)';
      statusEl.textContent = `已读取 ${f.files} 个文件 / ${f.chars} 字${f.truncated ? '（已截断）' : ''}${f.skipped ? ' · ' + f.skipped : ''}`;
    }
    toast(`已读取 ${f.files} 个文件`, 'ok');
  } catch (e) {
    if (statusEl) { statusEl.style.color = 'var(--red)'; statusEl.textContent = e.message; }
    toast(e.message, 'err', 6000);
  } finally {
    if (btn) { btn.disabled = false; btn.innerHTML = old; }
  }
}

async function openEditPlanModal(planId) {
  let data = null;
  if (state.planView && state.planView.data.plan.id === planId) data = state.planView.data;
  else data = await api('/api/plans/' + planId);
  const srcRes = await api('/api/plans/' + planId + '/source');
  const plan = data.plan;
  const source = srcRes.source_text || '';
  const folderText = srcRes.folder_text || '';
  const sourcePath = srcRes.source_path || plan.source_path || '';
  const folderFiles = srcRes.folder_files || plan.folder_files || 0;
  mountModal(`
    <form id="edit-plan-form" data-id="${plan.id}">
      <div class="modal-head">
        <div><h2>编辑学习设置</h2><p>补充参考资料、调整学习风格或前置知识。保存后可重新生成课程大纲。</p></div>
        <button type="button" class="modal-close" data-action="close-modal">${icon('x', 17)}</button>
      </div>
      <div class="modal-body">
        <div class="field"><label for="edit-topic">学习主题</label><input class="input" id="edit-topic" name="topic" maxlength="120" value="${esc(plan.topic)}" required></div>
        <div class="field"><label for="edit-goal">学习目标</label><textarea class="textarea" id="edit-goal" name="goal" maxlength="500">${esc(plan.goal)}</textarea></div>
        <div class="field">
          <label>当前水平</label>
          <input type="hidden" name="level" id="edit-level" value="${esc(plan.level)}">
          <div class="seg" data-seg="edit-level">
            ${['零基础', '入门', '进阶', '熟练'].map(v => `<button type="button" class="${plan.level === v ? 'on' : ''}" data-action="seg-pick" data-target="edit-level" data-value="${v}">${v}</button>`).join('')}
          </div>
        </div>
        <div class="field">
          <label>学习风格</label>
          <input type="hidden" name="style" id="edit-style" value="${esc(plan.style || '平衡')}">
          <div class="seg" data-seg="edit-style">
            ${[['平衡', '平衡兼顾'], ['原理优先', '原理优先'], ['应用优先', '应用优先']].map(([v, label]) => `<button type="button" class="${(plan.style || '平衡') === v ? 'on' : ''}" data-action="seg-pick" data-target="edit-style" data-value="${v}">${label}</button>`).join('')}
          </div>
        </div>
        <div class="field">
          <label for="edit-prereq">前置知识</label>
          <textarea class="textarea" id="edit-prereq" name="prerequisites" maxlength="1000">${esc(plan.prerequisites || '')}</textarea>
        </div>
        <div class="field">
          <label>前置处理</label>
          <input type="hidden" name="prereq_mode" id="edit-prereq-mode" value="${esc(plan.prereq_mode || 'auto')}">
          <div class="seg" data-seg="edit-prereq">
            ${[['auto', '自动补课'], ['skip', '跳过前置'], ['just_in_time', '用到再补']].map(([v, label]) => `<button type="button" class="${(plan.prereq_mode || 'auto') === v ? 'on' : ''}" data-action="seg-pick" data-target="edit-prereq-mode" data-value="${v}">${label}</button>`).join('')}
          </div>
        </div>
        <div class="field">
          <label for="edit-source">参考资料 / 知识来源</label>
          <textarea class="textarea" id="edit-source" name="source_text" maxlength="60000" style="min-height:160px"
            placeholder="粘贴 README、设计文档、架构说明或课程笔记。">${esc(source)}</textarea>
          <div class="row wrap" style="gap:8px">
            <button type="button" class="btn btn-ghost btn-sm" data-action="import-edit-source">${icon('book-open', 15)} 导入文本文件</button>
            <span class="hint" id="edit-source-count">${Array.from(source).length} / 60000 字</span>
          </div>
          <input type="file" id="edit-source-file" accept=".md,.markdown,.txt,.rst,.json,.yaml,.yml,.go,.py,.ts,.tsx,.js,.java,.sql,.html,.css" multiple hidden>
          <div class="hint">对于内部系统、自己做的项目或小众主题，导入 README 与 docs 后重新生成，课程会落到真实模块与机制，而不是泛化目录。</div>
          ${folderFiles > 0 ? `<div class="hint" style="color:var(--green)">已从本地文件夹读取 ${folderFiles} 个文件，文件夹内容单独保存在下方「本地项目文件夹」中。</div>` : ''}
        </div>
        <div class="field">
          <label for="edit-folder">本地项目文件夹（可选）</label>
          <div class="input-group">
            <input class="input" id="edit-folder" name="source_path" maxlength="1000" value="${esc(sourcePath)}" placeholder="例如：C:\Users\you\code\my-project">
            <button type="button" class="btn btn-ghost" data-action="scan-folder" data-mode="edit">${icon('folder', 16)} 读取文件夹</button>
          </div>
          <input type="hidden" name="folder_text" id="edit-folder-text" value="${esc(folderText)}" data-path="${esc(sourcePath)}">
          <input type="hidden" name="folder_files" id="edit-folder-files" value="${folderFiles}">
          <div class="hint" id="edit-folder-status">${folderFiles > 0 ? `已读取 ${folderFiles} 个文件 / ${Array.from(folderText).length} 字` : '服务端会读取文本/代码文件，自动跳过 node_modules、.git、二进制与密钥文件。该功能会读取服务器本机文件，请只导入你信任的目录。'}</div>
        </div>
        <div class="field">
          <label>每天投入</label>
          <input type="hidden" name="daily_minutes" id="edit-minutes" value="${plan.daily_minutes}">
          <div class="seg" data-seg="edit-minutes">
            ${[15, 30, 45, 60].map(v => `<button type="button" class="${plan.daily_minutes === v ? 'on' : ''}" data-action="seg-pick" data-target="edit-minutes" data-value="${v}">${v} 分钟</button>`).join('')}
          </div>
        </div>
        <div id="edit-error" class="auth-error hidden"></div>
      </div>
      <div class="modal-foot">
        <button type="button" class="btn btn-ghost" data-action="close-modal">取消</button>
        <button class="btn btn-primary" type="submit" id="edit-submit">保存设置</button>
      </div>
    </form>`, { wide: true });
}

async function submitEditPlan(form) {
  const id = Number(form.dataset.id || 0);
  const fd = new FormData(form);
  const err = document.getElementById('edit-error');
  const btn = document.getElementById('edit-submit');
  const body = {
    topic: String(fd.get('topic') || '').trim(),
    goal: String(fd.get('goal') || '').trim(),
    level: String(fd.get('level') || '入门'),
    style: String(fd.get('style') || '平衡'),
    prereq_mode: String(fd.get('prereq_mode') || 'auto'),
    prerequisites: String(fd.get('prerequisites') || '').trim(),
    source_text: String(fd.get('source_text') || '').trim(),
    source_path: String(fd.get('source_path') || '').trim(),
    folder_text: String(fd.get('folder_text') || '').trim(),
    folder_files: Number(fd.get('folder_files') || 0),
    daily_minutes: Number(fd.get('daily_minutes') || 30),
  };
  if (!body.topic) { err.textContent = '学习主题不能为空'; err.classList.remove('hidden'); return; }
  if (body.source_path && !body.folder_text) { err.textContent = '已填写文件夹路径，请先点击「读取文件夹」'; err.classList.remove('hidden'); return; }
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 保存中…'; }
  try {
    await api('/api/plans/' + id, { method: 'PATCH', body });
    closeModal();
    toast('学习设置已保存', 'ok');
    state.planView = null;
    const mode = await chooseDesignMode();
    if (mode === 'quick') {
      const ok = await confirmDialog('用新设置快速重新生成大纲？', '已有的课时进度、练习记录与复习卡会被替换。', '重新生成');
      if (ok) runOutline(id, { force: true });
      else render();
      return;
    }
    if (mode === 'deep') {
      const ok = await confirmDialog('用新设置开始深度设计？', 'AI 会重新研究资料、联网检索、构建概念图、起草、自我批判与修订。预计 1-3 分钟并消耗较多 Token；已有的课时进度、练习记录与复习卡会被替换。', '开始深度设计');
      if (ok) runDeepDesign(id);
      else render();
      return;
    }
    render();
  } catch (e) {
    if (err) { err.textContent = e.message; err.classList.remove('hidden'); }
    if (btn) { btn.disabled = false; btn.textContent = '保存设置'; }
  }
}

async function submitCreatePlan(form) {
  const fd = new FormData(form);
  const topic = String(fd.get('topic') || '').trim();
  const goal = String(fd.get('goal') || '').trim();
  const level = String(fd.get('level') || '入门');
  const style = String(fd.get('style') || '平衡');
  const prereqMode = String(fd.get('prereq_mode') || 'auto');
  const prerequisites = String(fd.get('prerequisites') || '').trim();
  const sourceText = String(fd.get('source_text') || '').trim();
  const sourcePath = String(fd.get('source_path') || '').trim();
  const folderText = String(fd.get('folder_text') || '').trim();
  const folderFiles = Number(fd.get('folder_files') || 0);
  const daily = Number(fd.get('daily_minutes') || 30);
  const err = document.getElementById('create-error');
  const btn = document.getElementById('create-submit');
  if (!topic) {
    err.textContent = '请先填写想学的内容';
    err.classList.remove('hidden');
    return;
  }
  if (sourcePath && !folderText) {
    err.textContent = '已填写文件夹路径，请先点击「读取文件夹」';
    err.classList.remove('hidden');
    return;
  }
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 正在创建…'; }
  try {
    const res = await api('/api/plans', { method: 'POST', body: {
      topic, goal, level, style, prereq_mode: prereqMode, prerequisites,
      source_text: sourceText, source_path: sourcePath, folder_text: folderText,
      folder_files: folderFiles, daily_minutes: daily,
    } });
    closeModal();
    toast('学习计划已创建，正在为你设计课程…', 'ok');
    go('#/plan/' + res.plan.id);
  } catch (e) {
    if (err) { err.textContent = e.message; err.classList.remove('hidden'); }
    if (btn) { btn.disabled = false; btn.innerHTML = `${icon('sparkles', 16)} 生成学习路径`; }
  }
}

/* ---------------- 计划详情 ---------------- */

function generatingHTML(title, sub) {
  const tips = [
    '好的学习路径不是把目录堆在一起，而是先建立框架，再逐步深入。',
    '课程会按你的每日时间控制容量，避免一次塞太多。',
    '每一节课都会配一份可自学的讲义，以及一次理解检验。',
    '学完之后，关键知识点会按遗忘曲线自动安排复习。',
  ];
  return `<div class="card"><div class="generating">
    <div class="gen-orb"><span class="inner">${icon('sparkles', 24)}</span></div>
    <h2>${esc(title)}</h2>
    <p>${esc(sub)}</p>
    <div class="gen-tip">${tips[Math.floor(Math.random() * tips.length)]}</div>
  </div></div>`;
}

function planHeaderHTML(plan) {
  return `
    <a class="back-link" href="#/plans">${icon('arrow-left', 14)} 返回学习计划</a>
    <div class="detail-head">
      <span class="plan-emoji">${topicEmoji(plan.topic)}</span>
      <div style="min-width:0">
        <h1>${esc(plan.topic)}</h1>
        <p class="summary">${esc(plan.summary || plan.goal || '正在为你整理课程内容…')}</p>
        <div class="row wrap mt-2">
          <span class="chip chip-brand">${esc(plan.level)}</span>
          <span class="chip chip-blue">${icon('wand', 12)} ${esc(plan.style || '平衡')}</span>
          <span class="chip">${icon('layers', 12)} ${esc(prereqModeLabel(plan.prereq_mode))}</span>
          <span class="chip">${icon('clock', 12)} ${plan.daily_minutes} 分钟/天</span>
          <span class="chip">${plan.total_lessons} 节课</span>
          ${plan.source_chars ? `<span class="chip chip-green">${icon('book-open', 12)} 资料驱动</span>` : ''}
          ${plan.folder_files ? `<span class="chip chip-blue">${icon('folder', 12)} 本地文件夹</span>` : ''}
          ${plan.design_run_id ? `<span class="chip chip-brand">${icon('brain', 12)} 深度设计</span>` : ''}
          ${plan.goal ? `<span class="chip chip-blue" title="${esc(plan.goal)}">${icon('target', 12)} ${esc(clip(plan.goal, 22))}</span>` : ''}
        </div>
        ${plan.prerequisites ? `<div class="prereq-line">${icon('layers', 13)} 前置：${esc(clip(plan.prerequisites, 120))}</div>` : ''}
      </div>
    </div>`;
}

function moduleCardHTML(mod, index, total) {
  const done = mod.lessons.filter(l => l.status === 'done').length;
  return `
    <div class="card module-card">
      <div class="module-head">
        <span class="module-num">${String(index + 1).padStart(2, '0')}</span>
        <div style="min-width:0">
          <h3>${esc(mod.title)}</h3>
          <div class="m-sum">${esc(mod.summary || '')}</div>
          ${mod.objective ? `<div class="m-obj">${icon('target', 11)} ${esc(clip(mod.objective, 90))}</div>` : ''}
        </div>
        <span class="m-progress">${done}/${mod.lessons.length}</span>
      </div>
      ${mod.lessons.map(l => {
        const meta = masteryMeta(l);
        return `
        <div class="lesson-row ${l.status === 'done' ? 'done' : l.status === 'doing' ? 'doing' : ''}" data-href="#/lesson/${l.id}" role="link" tabindex="0">
          <span class="status-dot">${l.status === 'done' ? icon('check', 12) : ''}</span>
          <div style="min-width:0">
            <div class="l-title">${esc(l.title)}${meta.cls !== 'm-none' ? ` <span class="mastery-badge ${meta.cls}">${meta.label}</span>` : ''}</div>
            <div class="l-obj">${esc(l.objective || '')}</div>
          </div>
          <span class="l-go">${icon('chevron-right', 17)}</span>
        </div>`;
      }).join('')}
    </div>`;
}

function clip(s, n) {
  const a = Array.from(String(s || ''));
  return a.length > n ? a.slice(0, n).join('') + '…' : a.join('');
}

function fmtTokens(n) {
  n = Number(n || 0);
  if (n >= 1000000) return (n / 1000000).toFixed(n >= 10000000 ? 0 : 1) + 'M';
  if (n >= 1000) return (n / 1000).toFixed(n >= 100000 ? 0 : 1) + 'K';
  return String(n);
}

function prereqModeLabel(mode) {
  if (mode === 'skip') return '跳过前置';
  if (mode === 'just_in_time') return '用到再补';
  return '自动补课';
}

const MASTERY = {
  not_started: { label: '未开始', cls: 'm-none' },
  learning: { label: '学习中', cls: 'm-learning' },
  review: { label: '待复习', cls: 'm-review' },
  consolidated: { label: '已学完', cls: 'm-done' },
  mastered: { label: '已掌握', cls: 'm-mastered' },
};

function masteryMeta(lesson) {
  return MASTERY[lesson.mastery] || MASTERY.not_started;
}

function knowledgeTreeHTML(plan) {
  const mods = plan.modules || [];
  if (!mods.length) {
    return `<div class="empty" style="padding:40px 20px"><div class="empty-art">${icon('layers', 28)}</div><h3>还没有课时</h3><p>生成课程后，这里会显示完整的知识树。</p></div>`;
  }
  if (window.innerWidth <= 700) return knowledgeTreeMobileHTML(plan);
  const nodeW = 172, gap = 14, pad = 20, rootW = 240;
  const cols = mods.length;
  const rowWidth = cols * nodeW + Math.max(0, cols - 1) * gap;
  const width = Math.max(760, pad * 2 + rowWidth);
  const startX = Math.max(pad, (width - rowWidth) / 2);
  const rootX = (width - rootW) / 2, rootY = 14, rootH = 102;
  const moduleY = 160, moduleH = 76;
  const lessonStart = 272, lessonH = 62, lessonGap = 12;
  const maxLessons = Math.max(1, ...mods.map(m => m.lessons.length));
  const height = lessonStart + maxLessons * (lessonH + lessonGap) + 26;
  const overall = pct(plan.done_lessons, plan.total_lessons);
  const links = [];
  const busY = 134;
  links.push(`<path class="tree-link" d="M ${width / 2} ${rootY + rootH} V ${busY}"/>`);
  mods.forEach((m, i) => {
    const colX = startX + i * (nodeW + gap);
    const cx = colX + nodeW / 2;
    links.push(`<path class="tree-link" d="M ${width / 2} ${busY} H ${cx} V ${moduleY}"/>`);
    if (m.lessons.length) {
      const spineX = colX + 8;
      const lastCenter = lessonStart + (m.lessons.length - 1) * (lessonH + lessonGap) + lessonH / 2;
      links.push(`<path class="tree-link" d="M ${cx} ${moduleY + moduleH} V ${moduleY + moduleH + 14} H ${spineX} V ${lastCenter}"/>`);
      m.lessons.forEach((l, j) => {
        const cy = lessonStart + j * (lessonH + lessonGap) + lessonH / 2;
        links.push(`<path class="tree-link" d="M ${spineX} ${cy} H ${colX + 16}"/>`);
      });
    }
  });

  const nodes = [];
  nodes.push(`<div class="tree-node tree-root" style="left:${rootX}px;top:${rootY}px;width:${rootW}px;height:${rootH}px">
    <div class="tr-kicker">学习计划</div>
    <div class="tr-title">${esc(clip(plan.topic, 20))}</div>
    <div class="tr-progress"><div class="progress"><span style="width:${overall}%"></span></div><span>${overall}%</span></div>
    <div class="tr-sub">${plan.done_lessons}/${plan.total_lessons} 节 · ${esc(plan.style || '平衡')}</div>
  </div>`);

  mods.forEach((m, i) => {
    const colX = startX + i * (nodeW + gap);
    const done = m.lessons.filter(l => l.status === 'done').length;
    const mp = pct(done, m.lessons.length);
    nodes.push(`<div class="tree-node tree-module ${mp === 100 ? 'is-done' : ''}" style="left:${colX}px;top:${moduleY}px;width:${nodeW}px;height:${moduleH}px">
      <div class="tm-top">
        <span class="module-num">${String(i + 1).padStart(2, '0')}</span>
        <div style="min-width:0"><div class="tm-title">${esc(clip(m.title, 22))}</div><div class="tm-sub">${done}/${m.lessons.length} 节 · ${mp}%</div></div>
      </div>
      <div class="progress" style="height:5px;margin-top:8px"><span style="width:${mp}%"></span></div>
    </div>`);
    m.lessons.forEach((l, j) => {
      const meta = masteryMeta(l);
      nodes.push(`<div class="tree-node tree-lesson ${meta.cls}" data-href="#/lesson/${l.id}" role="link" tabindex="0"
        style="left:${colX + 16}px;top:${lessonStart + j * (lessonH + lessonGap)}px;width:${nodeW - 16}px;height:${lessonH}px">
        <div class="tl-top"><span class="tl-dot">${l.mastery === 'mastered' ? icon('check', 9) : ''}</span><span class="tl-title">${esc(clip(l.title, 26))}</span></div>
        <div class="tl-bottom"><span class="mastery-badge ${meta.cls}">${meta.label}</span>${l.quiz_attempts ? `<span class="tl-score">练习 ${Math.round((l.quiz_accuracy || 0) * 100)}%</span>` : ''}</div>
      </div>`);
    });
  });

  return `<div class="tree-wrap">
    <div class="tree-canvas" style="width:${width}px;height:${height}px">
      <svg class="tree-svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" aria-hidden="true">${links.join('')}</svg>
      ${nodes.join('')}
    </div>
  </div>
  <div class="tree-legend">
    ${Object.entries(MASTERY).map(([, v]) => `<span class="legend-item"><i class="legend-dot ${v.cls}"></i>${v.label}</span>`).join('')}
    <span class="legend-hint">可左右滚动 · 点击课时开始学习</span>
  </div>`;
}

function knowledgeTreeMobileHTML(plan) {
  const mods = plan.modules || [];
  const overall = pct(plan.done_lessons, plan.total_lessons);
  const legend = Object.entries(MASTERY).map(([, v]) => `<span class="legend-item"><i class="legend-dot ${v.cls}"></i>${v.label}</span>`).join('');
  return `<div class="tree-mobile">
    <div class="tmb-root">
      <div class="tr-kicker">学习计划</div>
      <div class="tr-title">${esc(plan.topic)}</div>
      <div class="tr-progress"><div class="progress"><span style="width:${overall}%"></span></div><span>${overall}%</span></div>
      <div class="tr-sub">${plan.done_lessons}/${plan.total_lessons} 节 · ${esc(plan.style || '平衡')}</div>
    </div>
    <div class="tmb-branches">
      ${mods.map((m, i) => {
        const done = m.lessons.filter(l => l.status === 'done').length;
        const mp = pct(done, m.lessons.length);
        return `<div class="tmb-branch">
          <div class="tmb-module ${mp === 100 ? 'is-done' : ''}">
            <span class="module-num">${String(i + 1).padStart(2, '0')}</span>
            <div style="min-width:0;flex:1"><div class="tm-title">${esc(m.title)}</div><div class="tm-sub">${done}/${m.lessons.length} 节 · ${mp}%</div></div>
            <span class="tmb-pct">${mp}%</span>
          </div>
          <div class="tmb-leaves">
            ${m.lessons.map(l => {
              const meta = masteryMeta(l);
              return `<div class="tmb-lesson ${meta.cls}" data-href="#/lesson/${l.id}" role="link" tabindex="0">
                <span class="tl-dot">${l.mastery === 'mastered' ? icon('check', 9) : ''}</span>
                <div style="min-width:0;flex:1">
                  <div class="tmb-l-title">${esc(l.title)}</div>
                  <div class="tmb-l-meta"><span class="mastery-badge ${meta.cls}">${meta.label}</span>${l.quiz_attempts ? `<span>练习 ${Math.round((l.quiz_accuracy || 0) * 100)}%</span>` : ''}</div>
                </div>
                <span class="l-go">${icon('chevron-right', 15)}</span>
              </div>`;
            }).join('')}
          </div>
        </div>`;
      }).join('')}
    </div>
    <div class="tree-legend">${legend}</div>
  </div>`;
}

function planTabContentHTML(plan, resources, webResources, trace) {
  if (state.planTab === 'tree') return `<div class="card tree-card">${knowledgeTreeHTML(plan)}</div>`;
  if (state.planTab === 'resources') return resourcePanelHTML(plan.id, resources, webResources || []);
  if (state.planTab === 'trace') return designTraceHTML(trace);
  return `${designNotesHTML(plan)}<div class="modules">${plan.modules.map((m, i) => moduleCardHTML(m, i, plan.modules.length)).join('')}</div>`;
}

function designNotesHTML(plan) {
  if (!plan.design_notes) return '';
  return `<div class="card design-notes-card">
    <details>
      <summary>${icon('brain', 17)} <span>AI 路线设计说明</span><small>学习策略 / 里程碑 / 验收方式</small></summary>
      <div class="prose" style="padding:4px 18px 18px">${md(plan.design_notes)}</div>
    </details>
  </div>`;
}

function designPhaseLabel(p) {
  return ({
    research: '研究', analysis: '分析', model: '概念建模',
    draft: '起草', critique: '自我批判', revise: '修订', validate: '校验',
    read: '阅读',
  })[p] || p;
}

function designStepHTML(step, live) {
  const failed = step.status === 'failed';
  return `<div class="deep-step ${failed ? 'failed' : 'done'}">
    <span class="deep-dot">${failed ? icon('x', 11) : icon('check', 11)}</span>
    <div class="deep-body">
      <div class="deep-title">
        <span>${esc(step.title)}</span>
        <span class="deep-phase">${esc(designPhaseLabel(step.phase || ''))}</span>
        ${step.tokens ? `<span class="chip">${fmtTokens(step.tokens)} tokens</span>` : ''}
        ${live ? '<span class="spin" style="width:13px;height:13px;color:var(--brand)"></span>' : ''}
      </div>
      ${step.detail ? `<details class="deep-detail"><summary>查看阶段分析</summary><div class="prose">${md(step.detail)}</div></details>` : ''}
    </div>
  </div>`;
}

function designTraceHTML(trace) {
  if (!trace || !trace.run) {
    return `<div class="card"><div class="empty"><div class="empty-art">${icon('brain', 28)}</div><h3>还没有深度设计记录</h3><p>使用「深度重新设计」后，这里会显示每个阶段的判断、检索与评审。</p></div></div>`;
  }
  const run = trace.run;
  const statusChip = run.status === 'done' ? '<span class="chip chip-green">已完成</span>'
    : run.status === 'failed' ? '<span class="chip chip-red">失败</span>'
    : '<span class="chip chip-amber">运行中</span>';
  return `<div class="card trace-card">
    <div class="trace-head">
      <div>
        <h2>${icon('brain', 18)} AI 深度设计过程</h2>
        <div class="text-xs muted">${fmtDateTime(run.created_at)} · 模型 ${esc(run.model || '未记录')} · ${fmtTokens(run.total_tokens)} tokens</div>
      </div>
      ${statusChip}
    </div>
    ${run.error ? `<div class="test-result err" style="margin:0 16px 12px">${icon('alert', 15)} ${esc(run.error)}</div>` : ''}
    <div class="deep-steps" style="padding:0 16px 18px">
      ${(trace.steps || []).map(st => designStepHTML(st, false)).join('') || '<div class="text-sm muted">暂无阶段记录</div>'}
    </div>
  </div>`;
}

function designModeCardsHTML() {
  return `<div class="design-mode-grid modal-mode-grid">
    <div class="design-mode deep" data-mode="deep" role="button" tabindex="0">
      <span class="design-recommend">推荐</span>
      <h3>${icon('sparkles', 18)} 深度设计路线</h3>
      <p>先研究资料与网络、构建概念依赖图，再起草、自我批判、修订和校验。</p>
      <ul><li>多阶段推理与自我审查</li><li>每节课含原因、关键概念与验收方式</li><li>预计 1–3 分钟，消耗较多 Token</li></ul>
    </div>
    <div class="design-mode quick" data-mode="quick" role="button" tabindex="0">
      <h3>${icon('zap', 18)} 快速生成</h3>
      <p>一次生成大纲，适合先看结构或时间有限时使用。</p>
      <ul><li>速度快、消耗少</li><li>内容相对简略</li><li>之后仍可深度设计</li></ul>
    </div>
  </div>`;
}

function chooseDesignMode() {
  return new Promise((resolve) => {
    const wrap = mountModal(`
      <div class="modal-head">
        <div><h2>如何设计 / 重新设计路线？</h2><p>深度设计会先做研究和自我评审；快速生成只写一次大纲。</p></div>
        <button class="modal-close" data-mode="cancel" type="button">${icon('x', 17)}</button>
      </div>
      <div class="modal-body">${designModeCardsHTML()}</div>
      <div class="modal-foot"><button class="btn btn-ghost" data-mode="cancel" type="button">取消</button></div>`, { wide: true, closeOnBackdrop: false });
    const onKey = (e) => { if (e.key === 'Escape') done(null); };
    const done = (m) => {
      document.removeEventListener('keydown', onKey);
      closeModal();
      resolve(m);
    };
    document.addEventListener('keydown', onKey);
    wrap.addEventListener('click', (e) => {
      if (e.target === wrap) return done(null);
      const b = e.target.closest('[data-mode]');
      if (!b) return;
      const mode = b.dataset.mode;
      done(mode === 'cancel' ? null : mode);
    });
  });
}

async function beginDeepDesign(planId) {
  if (state.deepDesignRunning) return;
  const pv = state.planView;
  const hasLessons = pv && pv.data.plan.id === planId && pv.data.plan.total_lessons > 0;
  if (hasLessons) {
    const ok = await confirmDialog(
      '开始深度重新设计？',
      'AI 会重新研究资料、联网检索、构建概念图、起草、自我批判与修订。预计 1-3 分钟并消耗较多 Token；现有课时进度、练习记录与复习卡会被替换。',
      '开始深度设计'
    );
    if (!ok) return;
  }
  runDeepDesign(planId);
}

async function runDeepDesign(planId) {
  if (state.deepDesignRunning) return;
  const controller = new AbortController();
  state.deepDesignRunning = true;
  state.deepDesignAbort = controller;
  mountModal(`
    <div class="modal-head">
      <div><h2>${icon('brain', 18)} AI 正在深度设计路线</h2><p>研究 → 概念建模 → 起草 → 自我批判 → 修订 → 校验</p></div>
      <button class="modal-close" id="deep-close" disabled>${icon('x', 17)}</button>
    </div>
    <div class="modal-body">
      <div class="deep-run-status" id="deep-status">正在准备…</div>
      <div class="deep-steps" id="deep-steps"></div>
      <div class="deep-usage" id="deep-usage"></div>
    </div>
    <div class="modal-foot">
      <span class="deep-stop-wrap"><button class="btn btn-text btn-sm" id="deep-stop" type="button">${icon('x', 14)} 停止设计</button></span>
      <button class="btn btn-primary" id="deep-done" disabled type="button">查看新路线</button>
    </div>`, { wide: true, closeOnBackdrop: false });

  const stepsEl = document.getElementById('deep-steps');
  const statusEl = document.getElementById('deep-status');
  const usageEl = document.getElementById('deep-usage');
  const doneBtn = document.getElementById('deep-done');
  const closeBtn = document.getElementById('deep-close');
  let finished = false;

  const showError = (msg) => {
    if (statusEl) statusEl.innerHTML = `<span style="color:var(--red)">${icon('alert', 15)} ${esc(msg)}</span>`;
    if (doneBtn) { doneBtn.disabled = false; doneBtn.textContent = '关闭'; doneBtn.onclick = () => { closeModal(); render(); }; }
    if (closeBtn) { closeBtn.disabled = false; closeBtn.onclick = () => { closeModal(); render(); }; }
    const stop = document.getElementById('deep-stop');
    if (stop) stop.remove();
  };

  try {
    const res = await fetch(`/api/plans/${planId}/deep-design`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: '{}',
      signal: controller.signal,
    });
    if (!res.ok) {
      let data = null;
      try { data = await res.json(); } catch (e) { /* ignore */ }
      throw new ApiError((data && data.error) || `设计失败（${res.status}）`, data && data.code, res.status);
    }
    if (!res.body) throw new ApiError('当前浏览器不支持流式响应', 'no_stream', 0);
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      let idx;
      while ((idx = buf.indexOf('\n\n')) >= 0) {
        const chunk = buf.slice(0, idx);
        buf = buf.slice(idx + 2);
        for (const line of chunk.split('\n')) {
          if (!line.startsWith('data:')) continue;
          let evt;
          try { evt = JSON.parse(line.slice(5).trim()); } catch (e) { continue; }
          if (evt.type === 'step') {
            const existing = document.getElementById(`deep-step-${evt.seq}`);
            if (evt.status === 'running') {
              if (!existing) {
                const el = document.createElement('div');
                el.id = `deep-step-${evt.seq}`;
                el.className = 'deep-step running';
                el.innerHTML = `<span class="deep-dot"><span class="spin" style="width:13px;height:13px;color:var(--brand)"></span></span>
                  <div class="deep-body"><div class="deep-title"><span>${esc(evt.title)}</span><span class="deep-phase">${esc(designPhaseLabel(evt.phase || ''))}</span></div><div class="deep-wait">思考中…</div></div>`;
                stepsEl.appendChild(el);
              }
              if (statusEl) statusEl.textContent = evt.title;
            } else {
              const el = existing || document.createElement('div');
              el.id = `deep-step-${evt.seq}`;
              const tmp = document.createElement('div');
              tmp.innerHTML = designStepHTML(evt, false);
              el.replaceWith(tmp.firstElementChild);
              if (statusEl) statusEl.textContent = evt.title + (evt.tokens ? ` · 本阶段 ${fmtTokens(evt.tokens)} tokens` : '');
            }
            stepsEl.scrollTop = stepsEl.scrollHeight;
          } else if (evt.type === 'heartbeat') {
            if (statusEl && !finished) statusEl.textContent = '仍在思考，请稍候…';
          } else if (evt.type === 'note') {
            const note = document.createElement('div');
            note.className = 'deep-note';
            note.innerHTML = `${icon('info', 14)} ${esc(evt.detail || '')}`;
            stepsEl.appendChild(note);
          } else if (evt.type === 'error') {
            finished = true;
            showError(evt.error || '深度设计失败');
            if (evt.usage && usageEl) usageEl.textContent = `本次已消耗约 ${fmtTokens(evt.usage.total)} tokens`;
            toast(evt.error || '深度设计失败', 'err', 7000);
          } else if (evt.type === 'final') {
            finished = true;
            state.planView = null;
            state.deepDesignRunning = false;
            state.deepDesignAbort = null;
            if (statusEl) statusEl.innerHTML = `<span style="color:var(--green)">${icon('check-circle', 15)} 深度设计完成</span>`;
            if (usageEl && evt.usage) usageEl.textContent = `共 ${evt.usage.calls || 0} 次模型调用 · ${fmtTokens(evt.usage.total)} tokens`;
            if (doneBtn) {
              doneBtn.disabled = false;
              doneBtn.textContent = '查看新路线';
              doneBtn.onclick = () => { closeModal(); render(); };
            }
            if (closeBtn) { closeBtn.disabled = false; closeBtn.onclick = () => { closeModal(); render(); }; }
            const stop = document.getElementById('deep-stop');
            if (stop) stop.remove();
            toast(`深度设计完成，共 ${fmtTokens((evt.usage || {}).total || 0)} tokens`, 'ok', 5000);
            setTimeout(() => {
              if (!document.getElementById('deep-done')) return;
              closeModal();
              render();
            }, 1200);
          }
        }
      }
    }
    if (!finished) showError('设计连接中断，请检查服务日志后重试');
  } catch (e) {
    if (controller.signal.aborted) {
      toast('已停止深度设计', 'info');
      closeModal();
    } else {
      finished = true;
      showError(e.message || '深度设计失败');
      toast(e.message || '深度设计失败', 'err', 7000);
    }
  } finally {
    state.deepDesignRunning = false;
    state.deepDesignAbort = null;
  }
}

function designChoiceHTML(plan) {
  return `<div class="design-choice mt-6">
    <div class="design-choice-head">
      <div class="empty-art">${icon('brain', 30)}</div>
      <div><h2>选择路线设计方式</h2><p>深度设计会先研究、建模、评审和修订，再给你一条可执行的学习路线；快速生成只做一次大纲。</p></div>
    </div>
    <div class="design-mode-grid">
      <div class="design-mode deep" data-action="deep-design" data-id="${plan.id}" role="button" tabindex="0">
        <span class="design-recommend">推荐</span>
        <h3>${icon('sparkles', 18)} 深度设计路线</h3>
        <p>AI 先做领域与学习者分析，联网研究与阅读资料，构建概念依赖图，再起草、自我批判、修订和校验。</p>
        <ul>
          <li>多阶段推理与自我审查</li>
          <li>概念顺序、前置依赖与检查点</li>
          <li>每节课含“为什么学 / 关键概念 / 验收方式”</li>
          <li>设计过程可追溯</li>
        </ul>
        <div class="design-mode-foot">预计 1–3 分钟 · 多次模型调用 · 消耗较多 Token</div>
      </div>
      <div class="design-mode quick" data-action="quick-outline" data-id="${plan.id}" role="button" tabindex="0">
        <h3>${icon('zap', 18)} 快速生成</h3>
        <p>一次生成课程大纲，适合先看结构、时间有限时使用。</p>
        <ul>
          <li>速度快、消耗少</li>
          <li>内容相对简略</li>
          <li>之后仍可深度重新设计</li>
        </ul>
        <div class="design-mode-foot">十几秒 · 单次生成</div>
      </div>
    </div>
    <div class="design-choice-note">${icon('info', 14)} 深度设计会先花时间与 Token 做研究；如果你已经提供了资料或启用了网络检索，效果会更明显。</div>
  </div>`;
}

function webProviderLabel(p) {
  return ({ bing: 'Bing', tavily: 'Tavily', serper: 'Serper', brave: 'Brave', searxng: 'SearXNG' })[p] || p || '网络';
}

function webResourceCardHTML(w) {
  return `<a class="resource-card web-resource" href="${esc(w.url)}" target="_blank" rel="noopener noreferrer">
    <div class="resource-top">
      <span class="resource-icon" style="background:var(--green-soft);color:var(--green)">${icon('search', 18)}</span>
      <div style="min-width:0;flex:1">
        <div class="resource-provider">${esc(webProviderLabel(w.provider))} · 网络检索</div>
        <div class="resource-title">${esc(w.title)}</div>
      </div>
      <span class="resource-open">${icon('external', 14)}</span>
    </div>
    <p class="resource-desc">${esc(w.snippet || '')}</p>
    <div class="resource-tags">
      <span class="chip chip-green">AI 检索</span>
      <span class="chip">${esc(clip(w.query || '', 26))}</span>
      <span class="resource-meta">${fmtDate(w.created_at)}</span>
    </div>
  </a>`;
}

function resourcePanelHTML(planId, resources, webResources) {
  const web = webResources || [];
  const webSection = `<div class="web-section">
    <div class="web-head">
      <div>
        <h2>${icon('search', 16)} 网络检索结果</h2>
        <div class="text-xs muted">AI 在生成课程前先检索网络，这里展示真实链接；生成大纲时也会参考这些结果。</div>
      </div>
      <button class="btn btn-ghost btn-sm" data-action="research-plan" data-id="${planId}">${icon('refresh', 15)} ${web.length ? '重新检索' : '立即检索'}</button>
    </div>
    ${web.length
      ? `<div class="resource-grid">${web.map(webResourceCardHTML).join('')}</div>`
      : `<div class="web-empty">${icon('info', 15)} 还没有网络检索结果。生成大纲时会自动检索；也可以点击右侧按钮立即检索。若检索未启用，请先到「设置 → 网络检索」配置。</div>`}
  </div>`;
  return `<div class="resource-panel">
    ${webSection}
    <div class="resource-divider"><span>精选资源库</span></div>
    ${resourceGridHTML(resources, 'plan')}
  </div>`;
}

async function runPlanResearch(planId) {
  const btn = document.querySelector('[data-action="research-plan"]');
  const old = btn ? btn.innerHTML : '';
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 检索中…'; }
  try {
    const res = await api(`/api/plans/${planId}/research`, { method: 'POST', body: {} });
    if (state.planView && state.planView.data.plan.id === planId) {
      state.planView.webResources = res.web_resources || [];
      state.planTab = 'resources';
      paintPlanPage();
    }
    toast(`已检索到 ${res.count || 0} 条结果`, 'ok');
  } catch (e) {
    toast(e.message, 'err', 6000);
    if (btn) { btn.disabled = false; btn.innerHTML = old; }
  }
}

const RESOURCE_KIND_ICON = {
  '课程': 'graduation', '文档': 'book-open', '练习': 'clipboard',
  '视频': 'play', '工具': 'settings', '社区': 'user',
};

function resourceCardHTML(r) {
  return `<a class="resource-card" href="${esc(r.url)}" target="_blank" rel="noopener noreferrer">
    <div class="resource-top">
      <span class="resource-icon">${icon(RESOURCE_KIND_ICON[r.kind] || 'book-open', 18)}</span>
      <div style="min-width:0;flex:1">
        <div class="resource-provider">${esc(r.provider)} · ${esc(r.kind)}</div>
        <div class="resource-title">${esc(r.title)}</div>
      </div>
      <span class="resource-open">${icon('external', 14)}</span>
    </div>
    <p class="resource-desc">${esc(r.description)}</p>
    <div class="resource-tags">
      ${(r.tags || []).slice(0, 4).map(t => `<span class="chip">${esc(t)}</span>`).join('')}
      <span class="resource-meta">${esc(r.language)} · ${esc(r.level)}</span>
    </div>
  </a>`;
}

function resourceGridHTML(resources, scope) {
  if (!resources || !resources.length) {
    return `<div class="card"><div class="empty">
      <div class="empty-art">${icon('book-open', 28)}</div>
      <h3>暂时没有匹配的资源</h3>
      <p>资源会根据主题与关键词自动匹配。换一个主题或稍后再试。</p>
    </div></div>`;
  }
  return `<div class="resource-note">${icon('info', 14)} 精选自公开学习网站，打开后在新标签页查看。${scope === 'lesson' ? '建议配合本节练习使用。' : '也可以作为课程之外的补充。'}</div>
    <div class="resource-grid">${resources.map(resourceCardHTML).join('')}</div>`;
}

function learningSettingsHTML(plan) {
  return `<div class="card card-pad">
    <div class="row" style="justify-content:space-between;margin-bottom:12px">
      <h2 style="font-size:15px;margin:0">学习设置</h2>
      <div class="row" style="gap:6px">
        <span class="chip">${esc(plan.level)}</span>
        <button class="btn btn-text btn-sm" data-action="edit-plan" data-id="${plan.id}">${icon('edit', 14)} 编辑</button>
      </div>
    </div>
    <div class="side-facts">
      <div class="side-fact"><span class="k">学习风格</span><span>${esc(plan.style || '平衡')}</span></div>
      <div class="side-fact"><span class="k">前置处理</span><span>${esc(prereqModeLabel(plan.prereq_mode))}</span></div>
      <div class="side-fact"><span class="k">每日投入</span><span>${plan.daily_minutes} 分钟</span></div>
      ${plan.folder_files ? `<div class="side-fact"><span class="k">本地文件夹</span><span>${plan.folder_files} 个文件 · ${fmtTokens(plan.folder_chars)} 字</span></div>` : ''}
      <div class="side-fact"><span class="k">AI 用量</span><span>${fmtTokens(plan.usage_tokens)} tokens</span></div>
    </div>
    ${plan.prerequisites ? `<div class="prereq-box"><div class="prereq-label">前置知识</div><div>${esc(plan.prerequisites)}</div></div>` : '<div class="text-xs faint mt-4">未填写前置知识。创建计划时可以补充，让路径更贴合你的起点。</div>'}
    ${plan.source_chars
      ? `<div class="prereq-box source-box"><div class="prereq-label">知识来源</div><div>已提供 ${Number(plan.source_chars).toLocaleString()} 字资料${plan.folder_chars ? `（其中本地文件夹 ${Number(plan.folder_chars).toLocaleString()} 字）` : ''}，课程优先依据它生成。</div>
          ${plan.source_path ? `<div class="source-path">${icon('folder', 12)} ${esc(plan.source_path)}</div>` : ''}
          <details class="source-details"><summary>查看资料预览</summary><pre class="source-preview">${esc(plan.source_preview || '')}…</pre></details></div>`
      : '<div class="text-xs faint mt-4" style="line-height:1.6">未提供参考资料：AI 只能按主题泛化。学习内部系统或小众项目时，建议新建计划并导入 README / 设计文档。</div>'}
  </div>`;
}

async function viewPlan(view, seq, id) {
  if (!id) { go('#/plans'); return; }
  const data = await api('/api/plans/' + id);
  if (seq !== renderSeq) return;
  const plan = data.plan;
  const next = data.next_lesson;
  state.currentPlan = plan;
  state.aiConfigured = !!state.llm && state.llm.configured;

  if (state.generatingPlans[id]) {
    state.planView = null;
    view.innerHTML = planHeaderHTML(plan) + `<div class="mt-6">${generatingHTML('正在设计学习路径…', 'AI 正在根据你的主题、目标、学习风格与前置知识拆分模块和课时，通常需要十几秒到一分钟。')}</div>`;
    return;
  }
  if (plan.total_lessons === 0) {
    state.planView = null;
    if (state.outlineErrors[id]) {
      view.innerHTML = planHeaderHTML(plan) + `<div class="card mt-6"><div class="empty">
        <div class="empty-art" style="background:var(--red-soft);color:var(--red)">${icon('alert', 30)}</div>
        <h3>课程大纲生成失败</h3>
        <p>${esc(state.outlineErrors[id])}</p>
        <div class="row wrap center">
          <button class="btn btn-primary" data-action="deep-design" data-id="${id}">${icon('sparkles', 16)} 深度设计路线</button>
          <button class="btn btn-ghost" data-action="outline-retry" data-id="${id}">快速重试</button>
          <button class="btn btn-ghost" data-action="outline-demo" data-id="${id}">先用通用模板</button>
          <a class="btn btn-text" href="#/settings">检查 AI 设置</a>
        </div>
      </div></div>`;
      return;
    }
    view.innerHTML = planHeaderHTML(plan) + designChoiceHTML(plan);
    return;
  }

  let resources = [];
  let webResources = [];
  let trace = null;
  if (plan.design_run_id) {
    try {
      const tr = await api(`/api/plans/${id}/design-trace`);
      if (seq !== renderSeq) return;
      trace = tr.trace || null;
    } catch (e) { /* ignore */ }
  }
  try {
    const r = await api(`/api/plans/${id}/resources`);
    if (seq !== renderSeq) return;
    resources = r.resources || [];
    webResources = r.web_resources || [];
  } catch (e) { /* 资源加载失败不影响课程 */ }
  if (seq !== renderSeq) return;
  if (!state.planView || state.planView.data.plan.id !== plan.id) state.planTab = 'list';
  state.planView = { data, resources, webResources, trace };
  paintPlanPage();
}

function paintPlanPage() {
  const view = document.getElementById('view');
  const pv = state.planView;
  if (!view || !pv) return;
  const { data, resources, webResources, trace } = pv;
  const plan = data.plan;
  const next = data.next_lesson;
  const percent = pct(plan.done_lessons, plan.total_lessons);
  const allDone = plan.done_lessons >= plan.total_lessons;
  view.innerHTML = `
    ${planHeaderHTML(plan)}
    ${(!state.aiConfigured) ? `<div class="lesson-notice mt-4" style="margin-bottom:14px">${icon('info', 16)}
      <div>当前未配置 AI 模型，课程大纲来自通用学习模板。配置后重新生成，可获得针对「${esc(plan.topic)}」的专属内容。<a href="#/settings">去设置</a></div></div>` : ''}
    ${(!plan.source_chars) ? `<div class="lesson-notice mt-4" style="margin-bottom:14px">${icon('alert', 16)}
      <div style="display:flex;gap:10px;align-items:flex-start;flex-wrap:wrap"><span style="flex:1;min-width:220px">这个计划没有参考资料，AI 只能按主题泛化。学习内部系统、小众项目或你自己做的产品时，请导入 README / 设计文档后重新生成。</span>
      <button class="btn btn-ghost btn-sm" data-action="edit-plan" data-id="${plan.id}">${icon('book-open', 14)} 补充资料</button></div></div>` : ''}
    <div class="detail-grid mt-4">
      <div>
        <div class="plan-tabs">
          <button class="plan-tab ${state.planTab === 'list' ? 'on' : ''}" data-action="plan-tab" data-tab="list">${icon('layers', 15)} 课程列表 <span class="tab-count">${plan.total_lessons}</span></button>
          <button class="plan-tab ${state.planTab === 'tree' ? 'on' : ''}" data-action="plan-tab" data-tab="tree">${icon('chart', 15)} 知识树</button>
          <button class="plan-tab ${state.planTab === 'resources' ? 'on' : ''}" data-action="plan-tab" data-tab="resources">${icon('book-open', 15)} 推荐资源 <span class="tab-count">${resources.length}</span></button>
          ${(plan.design_run_id || (trace && trace.run)) ? `<button class="plan-tab ${state.planTab === 'trace' ? 'on' : ''}" data-action="plan-tab" data-tab="trace">${icon('brain', 15)} 设计过程</button>` : ''}
        </div>
        <div class="plan-tab-body">${planTabContentHTML(plan, resources, webResources || [], trace)}</div>
      </div>
      <aside class="col" style="gap:14px">
        <div class="card progress-card">
          <div class="ring-wrap">
            ${ringSVG(percent)}
            <div>
              <div class="text-xs muted">整体进度</div>
              <div style="font-size:15px;font-weight:800;margin-top:2px">${allDone ? '全部完成 🎉' : '正在推进'}</div>
              <div class="text-xs faint" style="margin-top:3px">${plan.done_lessons} / ${plan.total_lessons} 节</div>
            </div>
          </div>
          <div class="facts">
            <div class="fact"><div class="v">${plan.modules.length}</div><div class="k">模块</div></div>
            <div class="fact"><div class="v">${plan.total_lessons - plan.done_lessons}</div><div class="k">剩余课时</div></div>
          </div>
          <a class="btn btn-primary btn-block" href="${next ? '#/lesson/' + next.id : '#/reviews'}">
            ${next ? `${icon('play', 16)} 继续学习` : `${icon('refresh', 16)} 去复习巩固`}
          </a>
          <div class="detail-actions">
            <button class="btn btn-soft btn-sm" data-action="deep-design" data-id="${plan.id}">${icon('sparkles', 15)} 深度重新设计</button>
            <button class="btn btn-ghost btn-sm" data-action="plan-regenerate" data-id="${plan.id}">${icon('refresh', 15)} 重新生成大纲</button>
            <button class="btn btn-text btn-sm" data-action="plan-delete" data-id="${plan.id}" style="color:var(--red)">${icon('trash', 15)} 删除计划</button>
          </div>
        </div>
        ${learningSettingsHTML(plan)}
      </aside>
    </div>`;
}

async function runOutline(id, opts = {}) {
  if (state.generatingPlans[id]) return;
  state.generatingPlans[id] = true;
  delete state.outlineErrors[id];
  render();
  try {
    const res = await api(`/api/plans/${id}/outline`, { method: 'POST', body: { force: !!opts.force, demo: !!opts.demo } });
    if (res.research_error) toast('联网检索失败：' + res.research_error, 'err', 6000);
    const extra = res.research_count ? `，并检索到 ${res.research_count} 条网络资料` : '';
    toast(opts.demo ? `已生成通用学习路径${extra}` : `课程大纲已生成${extra}`, 'ok', 4500);
  } catch (e) {
    state.outlineErrors[id] = e.message;
    toast(e.message, 'err', 6000);
  } finally {
    delete state.generatingPlans[id];
    render();
  }
}

/* ---------------- 课时页 ---------------- */

function tutorMessageHTML(m) {
  if (m.role === 'user') {
    return `<div class="msg user"><span class="role">${icon('user', 14)}</span><div class="bubble">${esc(m.content)}</div></div>`;
  }
  return `<div class="msg"><span class="role">${icon('sparkles', 14)}</span><div class="bubble"><div class="prose">${md(m.content)}</div></div></div>`;
}

function splitBriefList(s) {
  return String(s || '').split(/[,，、;；]/).map(x => x.trim()).filter(Boolean);
}

function lessonHTML(d, resources) {
  const l = d.lesson;
  const plan = d.plan;
  const msgs = d.tutor_messages || [];
  const meta = masteryMeta(l);
  const briefConcepts = splitBriefList(l.key_concepts);
  const briefRefs = splitBriefList(l.source_refs);
  const hasBrief = !!(l.why || briefConcepts.length || l.assessment || briefRefs.length);
  return `
    <a class="back-link" href="#/plan/${plan.id}">${icon('arrow-left', 14)} 返回《${esc(plan.topic)}》</a>
    <div class="lesson-layout">
      <div class="lesson-main">
        <div class="lesson-head">
          <div class="lesson-eyebrow">
            <span class="chip chip-brand">${esc(l.module_title || '课程')}</span>
            <span>第 ${l.position} 节</span>
            ${l.status === 'done' ? '<span class="chip chip-green">已完成</span>' : ''}
            ${meta.cls !== 'm-none' ? `<span class="mastery-badge ${meta.cls}">${meta.label}</span>` : ''}
            ${l.review_due > 0 ? `<span class="chip chip-amber">复习卡 ${l.review_due} 张</span>` : ''}
          </div>
          <h1>${esc(l.title)}</h1>
          <div class="lesson-objective">${icon('target', 17)}<div><strong>本节目标：</strong>${esc(l.objective || '理解并掌握本节核心内容')}</div></div>
          <div class="lesson-actions">
            <button class="btn ${l.status === 'done' ? 'btn-ghost' : 'btn-primary'}" data-action="lesson-complete" data-id="${l.id}" ${l.status === 'done' ? 'disabled' : ''}>
              ${icon('check-circle', 16)} ${l.status === 'done' ? '本节已完成' : '标记为本节已学完'}
            </button>
            <button class="btn btn-ghost" data-action="quiz-open" data-id="${l.id}">${icon('clipboard', 16)} 随堂练习</button>
            <button class="btn btn-text btn-sm" data-action="content-regen" data-id="${l.id}">${icon('refresh', 15)} 重新生成讲义</button>
          </div>
          ${hasBrief ? `<div class="card lesson-brief">
            ${l.why ? `<div class="brief-item"><span class="brief-label">为什么学</span><div>${esc(l.why)}</div></div>` : ''}
            ${briefConcepts.length ? `<div class="brief-item"><span class="brief-label">关键概念</span><div class="brief-chips">${briefConcepts.map(c => `<span class="chip chip-brand">${esc(c)}</span>`).join('')}</div></div>` : ''}
            ${l.assessment ? `<div class="brief-item"><span class="brief-label">验收方式</span><div>${esc(l.assessment)}</div></div>` : ''}
            ${briefRefs.length ? `<div class="brief-item"><span class="brief-label">资料依据</span><div class="brief-chips">${briefRefs.map(r => `<span class="chip">${esc(r)}</span>`).join('')}</div></div>` : ''}
          </div>` : ''}
          ${!d.ai_configured ? `<div class="lesson-notice" style="margin-bottom:16px">${icon('info', 16)}
            <div>当前未配置 AI 模型，本节讲义为通用学习框架。配置后可获得针对本节的专属讲解。<a href="#/settings">去设置</a></div></div>` : ''}
        </div>
        <div class="card prose-card">
          <div class="prose" id="lesson-prose">
            ${l.content ? md(l.content) : `<div class="skeleton sk-line" style="width:42%"></div><div class="skeleton sk-line"></div><div class="skeleton sk-line" style="width:88%"></div><div class="skeleton sk-line" style="width:72%"></div>`}
          </div>
        </div>
        ${resources && resources.length ? `<div class="card card-pad lesson-resource-card">
          <div class="row" style="justify-content:space-between;margin-bottom:12px">
            <h2 style="font-size:16px;margin:0">本节推荐资源</h2>
            <span class="text-xs muted">精选公开资源 · 新标签页打开</span>
          </div>
          <div class="resource-grid">${resources.map(resourceCardHTML).join('')}</div>
        </div>` : ''}
      </div>

      <aside class="tutor card" id="tutor-panel">
        <div class="tutor-head">
          <span class="tutor-avatar">${icon('sparkles', 17)}</span>
          <div style="min-width:0">
            <div class="t">AI 学习伙伴</div>
            <div class="s"><span class="chip-dot" style="color:${d.ai_configured ? 'var(--green)' : 'var(--faint)'};width:6px;height:6px;border-radius:50%;background:currentColor"></span>${d.ai_configured ? '基于本节讲义回答' : '未配置模型'}</div>
          </div>
          <span class="spacer"></span>
          <button class="btn btn-icon btn-text" data-action="tutor-clear" data-id="${l.id}" title="清空对话">${icon('trash', 15)}</button>
        </div>
        <div class="tutor-body" id="tutor-body">
          ${msgs.length ? msgs.map(tutorMessageHTML).join('') : `<div class="tutor-empty">
            <div class="big">${icon('brain', 22)}</div>
            有不懂的地方，直接问。<br>我会结合本节讲义来回答。
          </div>`}
        </div>
        <div class="tutor-suggest" id="tutor-suggest">
          ${['用一个例子解释本节重点', '帮我梳理本节知识结构', '我卡在这里：', '出一个小问题考考我'].map(t =>
            `<button type="button" class="suggest-chip" data-action="tutor-suggest" data-text="${esc(t)}">${esc(t)}</button>`).join('')}
        </div>
        <form class="tutor-compose" id="tutor-form" data-id="${l.id}">
          <div class="box">
            <textarea id="tutor-input" rows="1" maxlength="4000" placeholder="输入你的问题…（Enter 发送，Shift+Enter 换行）"></textarea>
            <button class="send" type="submit" id="tutor-send" title="发送">${icon('send', 16)}</button>
          </div>
          <div class="tutor-note">AI 可能会出错，重要知识请交叉验证</div>
        </form>
      </aside>
    </div>`;
}

async function viewLesson(view, seq, id) {
  if (!id) { go('#/dashboard'); return; }
  const d = await api('/api/lessons/' + id);
  if (seq !== renderSeq) return;
  let resources = [];
  try {
    const r = await api(`/api/plans/${d.plan.id}/resources?lesson_id=${id}`);
    if (seq !== renderSeq) return;
    resources = r.resources || [];
  } catch (e) { /* 资源加载失败不影响学习 */ }
  if (seq !== renderSeq) return;
  state.currentLesson = d;
  state.aiConfigured = !!d.ai_configured;
  state.currentLessonResources = resources;
  view.innerHTML = lessonHTML(d, resources);
  bindLessonPage(d, seq);
  scrollTutorBottom();
  if (!d.lesson.content) {
    runContent(id, { force: false });
  }
}

function bindLessonPage(d, seq) {
  const input = document.getElementById('tutor-input');
  if (input) {
    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.shiftKey) {
        e.preventDefault();
        const form = document.getElementById('tutor-form');
        if (form) form.requestSubmit();
      }
    });
    input.addEventListener('input', () => {
      input.style.height = 'auto';
      input.style.height = Math.min(120, input.scrollHeight) + 'px';
    });
  }
  const body = document.getElementById('tutor-body');
  if (body) body.scrollTop = body.scrollHeight;
}

function scrollTutorBottom() {
  const body = document.getElementById('tutor-body');
  if (body) body.scrollTop = body.scrollHeight;
}

async function runContent(id, opts = {}) {
  if (state.contentGenerating[id]) return;
  state.contentGenerating[id] = true;
  delete state.contentErrors[id];
  const prose = document.getElementById('lesson-prose');
  if (prose) {
    prose.innerHTML = `<div class="row" style="color:var(--muted);font-size:13px;margin-bottom:14px"><span class="spin" style="color:var(--brand)"></span> 正在为这节课准备讲义…</div>
      <div class="skeleton sk-line" style="width:42%"></div><div class="skeleton sk-line"></div><div class="skeleton sk-line" style="width:88%"></div><div class="skeleton sk-line" style="width:72%"></div>`;
  }
  try {
    const res = await api(`/api/lessons/${id}/content`, { method: 'POST', body: { force: !!opts.force, demo: !!opts.demo } });
    const current = document.getElementById('lesson-prose');
    if (current && current === prose) current.innerHTML = md(res.content);
    if (state.currentLesson && state.currentLesson.lesson.id === id) state.currentLesson.lesson.content = res.content;
  } catch (e) {
    state.contentErrors[id] = e.message;
    const current = document.getElementById('lesson-prose');
    if (current && current === prose) {
      current.innerHTML = `<div class="empty" style="padding:30px 12px">
        <div class="empty-art" style="background:var(--red-soft);color:var(--red)">${icon('alert', 26)}</div>
        <h3 style="font-size:15px">讲义生成失败</h3>
        <p style="font-size:13px">${esc(e.message)}</p>
        <div class="row wrap center">
          <button class="btn btn-primary btn-sm" data-action="content-retry" data-id="${id}">重试</button>
          <button class="btn btn-ghost btn-sm" data-action="content-demo" data-id="${id}">使用通用框架</button>
          <a class="btn btn-text btn-sm" href="#/settings">检查 AI 设置</a>
        </div>
      </div>`;
    }
  } finally {
    delete state.contentGenerating[id];
  }
}

/* ---------------- AI 辅导流式对话 ---------------- */

function appendTutorMessage(role, content) {
  const body = document.getElementById('tutor-body');
  if (!body) return null;
  const empty = body.querySelector('.tutor-empty');
  if (empty) empty.remove();
  const wrap = document.createElement('div');
  if (role === 'user') {
    wrap.className = 'msg user';
    wrap.innerHTML = `<span class="role">${icon('user', 14)}</span><div class="bubble">${esc(content)}</div>`;
  } else {
    wrap.className = 'msg';
    wrap.innerHTML = `<span class="role">${icon('sparkles', 14)}</span><div class="bubble"><div class="prose"></div></div>`;
  }
  body.appendChild(wrap);
  scrollTutorBottom();
  return wrap;
}

function setTutorBusy(busy) {
  if (!state.tutor) return;
  state.tutor.busy = busy;
  const send = document.getElementById('tutor-send');
  const input = document.getElementById('tutor-input');
  if (send) send.disabled = busy;
  if (input) input.disabled = busy;
  $$('.suggest-chip').forEach(b => { b.disabled = busy; });
}

async function sendTutorMessage(lessonId, text) {
  if (state.tutor && state.tutor.busy) return;
  const msg = String(text || '').trim();
  if (!msg) return;
  if (!state.tutor) state.tutor = { lessonId, busy: false };
  setTutorBusy(true);
  appendTutorMessage('user', msg);
  const input = document.getElementById('tutor-input');
  if (input) { input.value = ''; input.style.height = 'auto'; }

  const holder = appendTutorMessage('assistant', '');
  const bubble = holder ? holder.querySelector('.prose') : null;
  if (bubble) bubble.innerHTML = '<span class="typing"><i></i><i></i><i></i></span>';

  let full = '';
  let scheduled = false;
  let pendingErr = '';
  const paint = () => {
    if (!bubble) return;
    bubble.innerHTML = md(full) + (full ? '<span style="opacity:.45">▍</span>' : '');
    const body = document.getElementById('tutor-body');
    if (body) body.scrollTop = body.scrollHeight;
  };
  const schedule = () => {
    if (scheduled) return;
    scheduled = true;
    requestAnimationFrame(() => { scheduled = false; paint(); });
  };

  try {
    const res = await fetch(`/api/lessons/${lessonId}/tutor`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ message: msg }),
    });
    if (!res.ok) {
      let data = null;
      try { data = await res.json(); } catch (e) { /* ignore */ }
      throw new ApiError((data && data.error) || '发送失败', data && data.code, res.status);
    }
    if (!res.body) throw new ApiError('当前浏览器不支持流式响应', 'no_stream', 0);
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      let idx;
      while ((idx = buf.indexOf('\n\n')) >= 0) {
        const chunk = buf.slice(0, idx);
        buf = buf.slice(idx + 2);
        for (const line of chunk.split('\n')) {
          if (!line.startsWith('data:')) continue;
          let evt;
          try { evt = JSON.parse(line.slice(5).trim()); } catch (e) { continue; }
          if (evt.delta) { full += evt.delta; schedule(); }
          if (evt.error) pendingErr = evt.error;
        }
      }
    }
    if (full) paint();
    if (pendingErr && !full) throw new ApiError(pendingErr, 'ai_error', 0);
    if (pendingErr && full) toast('回答中断：' + pendingErr, 'err', 5000);
  } catch (e) {
    if (bubble) {
      if (!full) {
        holder.className = 'msg error';
        bubble.innerHTML = esc(e.message || '回答失败，请稍后重试');
      } else {
        bubble.innerHTML = md(full);
        toast(e.message || '回答中断', 'err');
      }
    }
  } finally {
    if (bubble && full) paint();
    setTutorBusy(false);
    scrollTutorBottom();
  }
}

/* ---------------- 练习 ---------------- */

function quizErrorHTML(e, lessonId) {
  return `<div class="modal-head">
      <div><h2>随堂练习</h2><p>用几道题检验一下本节的掌握情况。</p></div>
      <button class="modal-close" data-action="quiz-close">${icon('x', 17)}</button>
    </div>
    <div class="modal-body">
      <div class="empty" style="padding:26px 10px">
        <div class="empty-art" style="background:var(--red-soft);color:var(--red)">${icon('alert', 28)}</div>
        <h3 style="font-size:16px">练习暂时无法生成</h3>
        <p style="font-size:13px">${esc(e.message || '生成失败')}</p>
        <div class="row wrap center">
          <button class="btn btn-primary btn-sm" data-action="quiz-open" data-id="${lessonId}">重试</button>
          <a class="btn btn-ghost btn-sm" href="#/settings" data-action="quiz-close">检查 AI 设置</a>
        </div>
      </div>
    </div>`;
}

async function openQuiz(lessonId) {
  mountModal(`<div class="modal-head"><div><h2>随堂练习</h2><p>正在根据本节讲义出题…</p></div>
    <button class="modal-close" data-action="quiz-close">${icon('x', 17)}</button></div>
    <div class="modal-body"><div class="center" style="padding:46px"><span class="spin" style="color:var(--brand);width:26px;height:26px"></span></div></div>`, { wide: true });
  try {
    const res = await api(`/api/lessons/${lessonId}/quiz`, { method: 'POST', body: { force: false } });
    if (!res.questions || !res.questions.length) throw new ApiError('没有生成题目，请重试', 'no_quiz', 0);
    state.quiz = { lessonId, questions: res.questions, answers: {}, index: 0, result: null };
    renderQuiz();
  } catch (e) {
    mountModal(quizErrorHTML(e, lessonId), { wide: true });
  }
}

function renderQuiz() {
  const q = state.quiz;
  if (!q) return;
  if (q.result) return renderQuizResult();
  const cur = q.questions[q.index];
  const selected = q.answers[cur.id];
  const answered = Object.keys(q.answers).length;
  const isLast = q.index === q.questions.length - 1;
  mountModal(`
    <div class="modal-head">
      <div><h2>随堂练习</h2><p>共 ${q.questions.length} 题 · 已作答 ${answered} 题 · 答错的题会自动加入复习</p></div>
      <button class="modal-close" data-action="quiz-close">${icon('x', 17)}</button>
    </div>
    <div class="modal-body quiz-shell">
      <div class="quiz-top">
        <div class="quiz-dots">
          ${q.questions.map((_, i) => `<i class="${i === q.index ? 'on' : q.answers[q.questions[i].id] !== undefined ? 'ok' : ''}"></i>`).join('')}
        </div>
        <span class="text-xs muted nowrap">${q.index + 1} / ${q.questions.length}</span>
      </div>
      <div class="quiz-q">${esc(cur.question)}</div>
      <div class="quiz-options">
        ${cur.options.map((opt, i) => `
          <button type="button" class="quiz-opt ${selected === i ? 'on' : ''}" data-action="quiz-pick" data-i="${i}">
            <span class="k">${'ABCD'[i] || i + 1}</span><span>${esc(opt)}</span>
          </button>`).join('')}
      </div>
    </div>
    <div class="modal-foot">
      <button class="btn btn-ghost" data-action="quiz-prev" ${q.index === 0 ? 'disabled' : ''}>上一题</button>
      <span class="spacer"></span>
      ${isLast
        ? `<button class="btn btn-primary" data-action="quiz-submit">提交答案 ${icon('check', 16)}</button>`
        : `<button class="btn btn-primary" data-action="quiz-next" ${selected === undefined ? 'disabled' : ''}>下一题 ${icon('arrow-right', 16)}</button>`}
    </div>`, { wide: true });
}

async function submitQuiz() {
  const q = state.quiz;
  if (!q) return;
  const answers = Object.entries(q.answers).map(([questionId, choice]) => ({ question_id: Number(questionId), choice }));
  const btn = document.querySelector('[data-action="quiz-submit"]');
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 正在批改…'; }
  try {
    const res = await api(`/api/lessons/${q.lessonId}/quiz/submit`, { method: 'POST', body: { answers } });
    q.result = res;
    renderQuizResult();
    if (res.reviews_added > 0) {
      toast(`已把 ${res.reviews_added} 道错题加入复习队列`, 'info', 4500);
      state.dueCount += res.reviews_added;
      updateNavBadge();
    }
  } catch (e) {
    toast(e.message, 'err');
    if (btn) { btn.disabled = false; btn.innerHTML = '提交答案'; }
  }
}

function renderQuizResult() {
  const q = state.quiz;
  const r = q.result;
  const percent = Math.round((r.score / r.total) * 100);
  const byId = {};
  (r.answers || []).forEach(a => { byId[a.question_id] = a; });
  const accent = percent >= 80 ? 'var(--green)' : percent >= 60 ? 'var(--accent)' : 'var(--red)';
  mountModal(`
    <div class="modal-head">
      <div><h2>练习结果</h2><p>${percent >= 80 ? '掌握得不错，继续保持。' : percent >= 60 ? '基础有了，注意错题中的薄弱点。' : '别急，错题已经加入复习，过一会儿再练一遍。'}</p></div>
      <button class="modal-close" data-action="quiz-close">${icon('x', 17)}</button>
    </div>
    <div class="modal-body">
      <div class="score-hero">
        <div class="score-big" style="color:${accent}">${r.score}<small> / ${r.total}</small></div>
        <div>
          <div style="font-weight:800">正确率 ${percent}%</div>
          <div class="text-xs muted mt-2">${r.reviews_added ? `答错的 ${r.reviews_added} 道题已加入复习` : '全部答对，没有新增复习'}</div>
        </div>
      </div>
      <div>
        ${q.questions.map((question, i) => {
          const a = byId[question.id];
          if (!a) return '';
          const chosen = a.choice >= 0 ? question.options[a.choice] : '未作答';
          return `<div class="result-item">
            <div class="q">${i + 1}. ${esc(question.question)}</div>
            <div class="a ${a.correct ? 'ok' : 'no'}">${a.correct ? '✓ 回答正确' : '✗ 你的答案：' + esc(chosen) + '　正确答案：' + esc(question.options[a.answer])}</div>
            ${a.explanation ? `<div class="exp">${esc(a.explanation)}</div>` : ''}
          </div>`;
        }).join('')}
      </div>
    </div>
    <div class="modal-foot">
      <button class="btn btn-ghost" data-action="quiz-retry">${icon('refresh', 15)} 再练一组</button>
      <button class="btn btn-primary" data-action="quiz-close">完成</button>
    </div>`, { wide: true });
}

async function retryQuiz() {
  const q = state.quiz;
  if (!q) return;
  mountModal(`<div class="modal-head"><div><h2>随堂练习</h2><p>正在重新出题…</p></div>
    <button class="modal-close" data-action="quiz-close">${icon('x', 17)}</button></div>
    <div class="modal-body"><div class="center" style="padding:46px"><span class="spin" style="color:var(--brand);width:26px;height:26px"></span></div></div>`, { wide: true });
  try {
    const res = await api(`/api/lessons/${q.lessonId}/quiz`, { method: 'POST', body: { force: true } });
    state.quiz = { lessonId: q.lessonId, questions: res.questions, answers: {}, index: 0, result: null };
    renderQuiz();
  } catch (e) {
    mountModal(quizErrorHTML(e, q.lessonId), { wide: true });
  }
}

/* ---------------- 复习中心 ---------------- */

async function viewReviews(view, seq) {
  view.innerHTML = `<div class="empty" style="min-height:30vh"><span class="spin" style="color:var(--brand);width:24px;height:24px"></span></div>`;
  const [dueRes, allRes] = await Promise.all([api('/api/reviews/due'), api('/api/reviews')]);
  if (seq !== renderSeq) return;
  state.dueCount = dueRes.due_count;
  updateNavBadge();
  state.reviews = {
    queue: dueRes.reviews,
    index: 0,
    revealed: false,
    all: allRes.reviews,
  };
  renderReviewView(view);
}

function renderReviewView(view) {
  const r = state.reviews;
  const now = Date.now();
  const upcoming = (r.all || []).filter(x => new Date(x.due_at).getTime() > now).slice(0, 8);
  const current = r.index < r.queue.length ? r.queue[r.index] : null;

  let main;
  if (current) {
    main = `
      <div class="review-progress">
        <span>今日复习 · 第 ${r.index + 1} / ${r.queue.length} 张</span>
        <span>${r.revealed ? '对照参考答案，判断自己的掌握程度' : '先在心里回答，再显示参考答案'}</span>
      </div>
      <div class="card review-card">
        <div class="review-meta">
          <span class="chip chip-brand">${esc(current.plan_topic)}</span>
          <span class="chip">${esc(current.lesson_title)}</span>
          <span class="chip">第 ${current.reps + 1} 次复习</span>
        </div>
        <div class="review-concept">${esc(current.concept)}</div>
        ${r.revealed
          ? `<div class="review-detail">${esc(current.detail || '试着复述本节要点，并举一个自己的例子。')}</div>`
          : `<div class="review-detail hidden-detail">${icon('eye', 18)}<span style="margin-left:8px">答案已隐藏，先自己回忆一遍</span></div>`}
        ${!r.revealed
          ? `<button class="btn btn-primary btn-block" data-action="review-reveal">${icon('eye', 17)} 显示参考答案</button>`
          : `<div class="review-actions">
              <button class="grade-btn again" data-action="review-grade" data-result="again">忘记了<small>10 分钟后再见</small></button>
              <button class="grade-btn hard" data-action="review-grade" data-result="hard">有点模糊<small>缩短间隔</small></button>
              <button class="grade-btn good" data-action="review-grade" data-result="good">记住了<small>拉长间隔</small></button>
            </div>`}
      </div>`;
  } else {
    main = `<div class="card"><div class="empty">
      <div class="empty-art" style="background:var(--green-soft);color:var(--green)">${icon('check-circle', 30)}</div>
      <h3>${r.queue.length ? '今天的复习完成了' : '今天没有到期的复习'}</h3>
      <p>${r.queue.length ? '按时完成复习，记忆会越来越牢。可以去学新内容，或提前查看后续安排。' : '去学习新内容，或完成一节课后，要点会自动进入复习队列。'}</p>
      <div class="row wrap center">
        <a class="btn btn-primary" href="#/dashboard">回到总览</a>
        <a class="btn btn-ghost" href="#/plans">继续学习</a>
      </div>
    </div></div>`;
  }

  view.innerHTML = `
    <div class="page-head">
      <div><h1>复习中心</h1><p>按遗忘曲线安排复习，把学过的真正变成自己的。</p></div>
      <span class="chip ${state.dueCount ? 'chip-amber' : 'chip-green'}">${state.dueCount ? state.dueCount + ' 张待复习' : '已清空今日复习'}</span>
    </div>
    <div class="review-wrap">
      ${main}
      <div class="card card-pad mt-6">
        <div class="row" style="justify-content:space-between;margin-bottom:8px">
          <h2 style="font-size:16px;margin:0">接下来的复习</h2>
          <span class="text-xs muted">${upcoming.length} 项</span>
        </div>
        ${upcoming.length ? upcoming.map(x => `
          <div class="upcoming-row">
            <span class="activity-icon">${icon('refresh', 15)}</span>
            <div style="min-width:0"><div class="t">${esc(x.concept)}</div><div class="s">${esc(x.plan_topic)} · ${esc(x.lesson_title)}</div></div>
            <span class="when">${fmtWhen(x.due_at)}</span>
          </div>`).join('') : '<div class="text-sm muted" style="padding:14px 0">还没有更多待安排的复习。</div>'}
      </div>
      <div class="card card-pad mt-6">
        <div class="row" style="gap:10px;margin-bottom:8px"><span class="stat-icon i-brand">${icon('brain', 18)}</span><h2 style="font-size:16px;margin:0">为什么这样安排？</h2></div>
        <p class="text-sm muted" style="margin:0;line-height:1.75">复习间隔会随着掌握程度动态调整：记住一次，下次间隔拉长；有点模糊，间隔缩短；忘记了，10 分钟后就再出现。错题和课时要点都会自动进入队列，你只需要按时来复习。</p>
      </div>
    </div>`;
}

async function gradeReview(result) {
  const r = state.reviews;
  if (!r || r.index >= r.queue.length) return;
  const cur = r.queue[r.index];
  $$('[data-action="review-grade"]').forEach(b => { b.disabled = true; });
  try {
    const res = await api(`/api/reviews/${cur.id}/grade`, { method: 'POST', body: { result } });
    state.dueCount = Math.max(0, state.dueCount - 1);
    updateNavBadge();
    toast(result === 'again' ? '这张卡片 10 分钟后再见' : `已安排到 ${fmtWhen(res.review.due_at)}`, 'ok', 2600);
    r.index++;
    r.revealed = false;
    if (r.index >= r.queue.length) {
      try {
        const all = await api('/api/reviews');
        r.all = all.reviews;
      } catch (e) { /* ignore */ }
    }
    const view = document.getElementById('view');
    if (view) renderReviewView(view);
  } catch (e) {
    toast(e.message, 'err');
    $$('[data-action="review-grade"]').forEach(b => { b.disabled = false; });
  }
}

/* ---------------- 用量统计 ---------------- */

function usagePurposeLabel(k) {
  return ({
    outline: '课程大纲',
    lesson_content: '课时讲义',
    quiz: '练习生成',
    tutor: 'AI 辅导',
    test: '连接测试',
    deep_analysis: '深度分析',
    deep_concept_map: '概念建模',
    deep_draft: '路线起草',
    deep_critique: '自我评审',
    deep_revise: '路线修订',
  })[k] || k || '其他';
}

function fmtDateTime(iso) {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return '';
  return `${d.getMonth() + 1}月${d.getDate()}日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

function usageDailyHTML(daily) {
  const map = {};
  (daily || []).forEach(d => { map[d.date] = d; });
  const days = [];
  const today = new Date();
  for (let i = 13; i >= 0; i--) {
    const d = new Date(today);
    d.setDate(today.getDate() - i);
    const key = localDateKey(d);
    const hit = map[key] || { tokens: 0, calls: 0 };
    days.push({ key, label: `${d.getMonth() + 1}/${d.getDate()}`, tokens: hit.tokens || 0, calls: hit.calls || 0 });
  }
  const max = Math.max(1, ...days.map(d => d.tokens));
  return `<div class="usage-chart">
    ${days.map(d => {
      const h = d.tokens === 0 ? 0 : Math.max(6, Math.round((d.tokens / max) * 100));
      return `<div class="usage-bar" title="${d.key} · ${fmtTokens(d.tokens)} tokens">
        <div class="bar-track"><div class="bar-fill ${d.tokens === 0 ? 'zero' : ''}" style="height:${h}%"></div></div>
        <div class="bar-label">${d.label}</div>
      </div>`;
    }).join('')}
  </div>`;
}

function usageBreakdownHTML(items, opts = {}) {
  if (!items || !items.length) return '<div class="text-sm muted" style="padding:12px 0">暂无数据</div>';
  const max = Math.max(1, ...items.map(x => x.tokens));
  return `<div class="usage-breakdown">
    ${items.map(x => {
      const label = opts.planLinks && x.key
        ? `<a href="#/plan/${esc(x.key)}">${esc(x.label)}</a>`
        : esc(x.label);
      return `<div class="ub-row">
        <div class="ub-label" title="${esc(x.label)}">${label}</div>
        <div class="ub-bar"><span style="width:${Math.max(2, Math.round(x.tokens / max * 100))}%"></span></div>
        <div class="ub-value">${fmtTokens(x.tokens)}<small>${x.calls} 次</small></div>
      </div>`;
    }).join('')}
  </div>`;
}

async function viewUsage(view, seq) {
  view.innerHTML = `<div class="empty" style="min-height:30vh"><span class="spin" style="color:var(--brand);width:24px;height:24px"></span></div>`;
  const res = await api('/api/usage');
  if (seq !== renderSeq) return;
  const u = res.usage;
  const t = u.totals;
  const estimatedPct = t.calls ? Math.round((t.estimated_calls / t.calls) * 100) : 0;

  if (!t.calls) {
    view.innerHTML = `
      <div class="page-head"><div><h1>用量统计</h1><p>查看不同模型、学习计划与功能分别消耗了多少 Token。</p></div></div>
      <div class="card"><div class="empty">
        <div class="empty-art">${icon('chart', 30)}</div>
        <h3>还没有 AI 用量记录</h3>
        <p>配置模型并生成课程大纲、讲义、练习或使用 AI 辅导后，这里会显示每次调用的 Token 消耗。</p>
        <div class="row wrap center">
          <a class="btn btn-primary" href="#/settings">配置 AI 模型</a>
          <a class="btn btn-ghost" href="#/plans">去学习</a>
        </div>
      </div></div>`;
    return;
  }

  const statCard = (cls, ic, value, label, note) => `
    <div class="card stat-card">
      <div class="stat-top"><span class="stat-icon ${cls}">${icon(ic, 18)}</span><span class="stat-note">${note || ''}</span></div>
      <div class="stat-value">${value}</div>
      <div class="stat-label">${label}</div>
    </div>`;

  view.innerHTML = `
    <div class="page-head">
      <div><h1>用量统计</h1><p>按模型、学习计划与功能查看 Token 消耗；部分模型不返回 usage 时会标记为估算。</p></div>
      <a class="btn btn-ghost btn-sm" href="#/settings">${icon('settings', 15)} 模型设置</a>
    </div>
    <div class="stat-grid">
      ${statCard('i-brand', 'zap', fmtTokens(t.total_tokens), '总 Token', '输入 + 输出')}
      ${statCard('i-green', 'arrow-right', fmtTokens(t.prompt_tokens), '输入 Token', '提示词')}
      ${statCard('i-amber', 'sparkles', fmtTokens(t.completion_tokens), '输出 Token', '模型生成')}
      ${statCard('i-red', 'refresh', t.calls, '调用次数', `${estimatedPct}% 为估算`)}
    </div>
    <div class="usage-grid">
      <div class="card card-pad usage-span-2">
        <div class="row" style="justify-content:space-between;margin-bottom:8px">
          <h2 style="font-size:16px;margin:0">近 14 天消耗</h2>
          <span class="text-xs muted">${fmtTokens(t.total_tokens)} tokens 累计</span>
        </div>
        ${usageDailyHTML(u.daily)}
      </div>
      <div class="card card-pad">
        <h2 style="font-size:16px;margin:0 0 4px">按模型</h2>
        <div class="text-xs muted" style="margin-bottom:10px">哪个模型消耗最多</div>
        ${usageBreakdownHTML(u.by_model)}
      </div>
      <div class="card card-pad">
        <h2 style="font-size:16px;margin:0 0 4px">按功能</h2>
        <div class="text-xs muted" style="margin-bottom:10px">大纲、讲义、练习与辅导</div>
        ${usageBreakdownHTML(u.by_purpose)}
      </div>
      <div class="card card-pad usage-span-2">
        <h2 style="font-size:16px;margin:0 0 4px">按学习计划</h2>
        <div class="text-xs muted" style="margin-bottom:10px">哪个项目用了多少</div>
        ${usageBreakdownHTML(u.by_plan, { planLinks: true })}
      </div>
    </div>
    <div class="card mt-6">
      <div class="card-pad" style="padding-bottom:8px">
        <div class="row" style="justify-content:space-between">
          <h2 style="font-size:16px;margin:0">最近调用</h2>
          <span class="text-xs muted">最近 ${u.recent.length} 次</span>
        </div>
      </div>
      <div class="usage-table-wrap">
        <table class="usage-table">
          <thead><tr><th>时间</th><th>功能</th><th>模型</th><th>学习计划</th><th class="num">输入</th><th class="num">输出</th><th class="num">合计</th><th>来源</th></tr></thead>
          <tbody>
            ${u.recent.map(r => `<tr>
              <td class="nowrap">${fmtDateTime(r.created_at)}</td>
              <td>${esc(usagePurposeLabel(r.purpose))}</td>
              <td><span class="chip">${esc(r.model || '未记录')}</span></td>
              <td>${r.plan_id > 0 ? `<a href="#/plan/${r.plan_id}" style="color:var(--brand)">${esc(r.plan_topic || '学习计划')}</a>` : '<span class="faint">—</span>'}</td>
              <td class="num">${fmtTokens(r.prompt_tokens)}</td>
              <td class="num">${fmtTokens(r.completion_tokens)}</td>
              <td class="num" style="font-weight:700">${fmtTokens(r.total_tokens)}</td>
              <td>${r.estimated ? '<span class="chip chip-amber">估算</span>' : '<span class="chip chip-green">实际</span>'}</td>
            </tr>`).join('')}
          </tbody>
        </table>
      </div>
    </div>
    <div class="usage-note">${icon('info', 14)} “估算”表示模型服务没有返回 usage 统计，StudyHub 按字符数进行保守估算；不代表账单金额。实际计费以模型服务商为准。</div>`;
}

/* ---------------- 设置 ---------------- */

function searchCardHTML(search) {
  search = search || { provider: 'bing', configured: false };
  const provider = search.provider || 'bing';
  return `<section class="card setting-card">
    <div class="sc-head">
      <span class="sc-icon">${icon('search', 19)}</span>
      <div class="grow"><h2>网络检索</h2><div class="sc-sub">生成大纲前先联网检索，推荐真实链接。Bing 无需 Key；也可接入 Tavily / Serper / Brave / SearXNG。</div></div>
      <span class="chip ${search.configured ? 'chip-green' : 'chip-amber'}">${search.configured ? '已启用' : '未启用'}</span>
    </div>
    <form id="search-form" class="form-stack">
      <div class="form-row">
        <div class="field">
          <label>检索服务</label>
          <select class="select" name="provider" id="search-provider">
            ${[['bing', 'Bing（免费，无需 Key）'], ['tavily', 'Tavily（需要 Key）'], ['serper', 'Serper.dev（需要 Key）'], ['brave', 'Brave Search（需要 Key）'], ['searxng', 'SearXNG（自建实例）'], ['off', '关闭网络检索']].map(([v, l]) => `<option value="${v}" ${provider === v ? 'selected' : ''}>${l}</option>`).join('')}
          </select>
        </div>
        <div class="field"><label for="search-proxy">代理（可选）</label><input class="input" id="search-proxy" name="proxy" value="${esc(search.proxy || '')}" placeholder="http://127.0.0.1:7897"></div>
      </div>
      <div class="form-row">
        <div class="field"><label for="search-key">API Key</label><input class="input" id="search-key" name="api_key" type="password" autocomplete="off" placeholder="${search.api_key_set ? '已保存 ' + esc(search.api_key_hint) + '，留空保持不变' : 'Tavily / Serper / Brave 需要填写'}"></div>
        <div class="field"><label for="search-base">SearXNG 实例地址</label><input class="input" id="search-base" name="base_url" value="${esc(search.base_url || '')}" placeholder="https://searx.example.com"></div>
      </div>
      <div id="search-test-result" class="test-result info hidden"></div>
      <div class="row wrap">
        <button class="btn btn-primary" type="submit" id="search-save">${icon('check', 16)} 保存检索设置</button>
        <button class="btn btn-ghost" type="button" data-action="search-test" id="search-test-btn">${icon('search', 16)} 测试检索</button>
        <span class="text-xs faint">Bing 为网页检索，可能受网络环境影响；可配置代理或使用 API 服务。</span>
      </div>
    </form>
  </section>`;
}

function settingsHTML(llm, search) {
  const u = state.user;
  const pref = getThemePref();
  return `
    <div class="page-head">
      <div><h1>设置</h1><p>管理你的账号、AI 模型与界面偏好。</p></div>
    </div>
    ${state.demoMode ? `<div class="lesson-notice" style="margin-bottom:16px">${icon('info', 16)}
      <div>演示环境：注册、账号资料、模型与检索设置均为只读${state.dailyTokenLimit ? `；每个账号每日 AI 用量上限 ${fmtTokens(state.dailyTokenLimit)} tokens` : ''}。你仍可创建学习计划、学习、提问、练习和复习。</div></div>` : ''}
    <div class="settings-grid">
      <div class="settings-stack">
        <section class="card setting-card">
          <div class="sc-head">
            <span class="sc-icon">${icon('sparkles', 19)}</span>
            <div class="grow"><h2>AI 模型</h2><div class="sc-sub">学习路径、讲义、出题与答疑都使用这个模型。支持任何 OpenAI 兼容接口与 Anthropic 接口。</div></div>
            <span class="chip ${llm.configured ? 'chip-green' : 'chip-amber'}">${llm.configured ? '已配置' : '未配置'}</span>
          </div>
          <form id="llm-form" class="form-stack">
            <div class="field">
              <label>接口类型</label>
              <input type="hidden" name="format" id="llm-format" value="${esc(llm.format || 'openai')}">
              <div class="seg" data-seg="format">
                <button type="button" class="${llm.format !== 'anthropic' ? 'on' : ''}" data-action="llm-format" data-value="openai">OpenAI 兼容</button>
                <button type="button" class="${llm.format === 'anthropic' ? 'on' : ''}" data-action="llm-format" data-value="anthropic">Anthropic</button>
              </div>
            </div>
            <div class="field">
              <label for="llm-base">接口地址（Base URL）</label>
              <input class="input" id="llm-base" name="base_url" maxlength="400" value="${esc(llm.base_url || '')}"
                placeholder="${llm.format === 'anthropic' ? 'https://api.anthropic.com' : 'https://api.openai.com/v1'}">
              <div class="hint">OpenAI 兼容接口填写到 <code>/v1</code> 这一类路径；留空使用官方默认地址。</div>
              <div class="idea-chips">
                <span class="idea-chip" data-action="llm-preset" data-format="openai" data-base="https://api.openai.com/v1" data-model="gpt-4o-mini">OpenAI</span>
                <span class="idea-chip" data-action="llm-preset" data-format="openai" data-base="https://api.deepseek.com/v1" data-model="deepseek-chat">DeepSeek</span>
                <span class="idea-chip" data-action="llm-preset" data-format="openai" data-base="https://api.moonshot.cn/v1" data-model="moonshot-v1-8k">Kimi</span>
                <span class="idea-chip" data-action="llm-preset" data-format="openai" data-base="https://open.bigmodel.cn/api/paas/v4" data-model="glm-4-flash">智谱</span>
                <span class="idea-chip" data-action="llm-preset" data-format="openai" data-base="http://127.0.0.1:11434/v1" data-model="qwen2.5:7b">本地 Ollama</span>
              </div>
            </div>
            <div class="form-row">
              <div class="field">
                <label for="llm-model">模型名称</label>
                <input class="input" id="llm-model" name="model" maxlength="160" value="${esc(llm.model || '')}" placeholder="例如：gpt-4o-mini / deepseek-chat">
              </div>
              <div class="field">
                <label for="llm-key">API Key</label>
                <div class="input-wrap">
                  <input class="input" id="llm-key" name="api_key" type="password" autocomplete="off"
                    placeholder="${llm.api_key_set ? '已保存 ' + esc(llm.api_key_hint) + '，留空保持不变' : '输入 API Key'}">
                  <span class="trail"><button type="button" class="btn btn-icon btn-text" data-action="toggle-key" title="显示/隐藏">${icon('eye', 16)}</button></span>
                </div>
              </div>
            </div>
            <div id="llm-test-result" class="test-result info hidden"></div>
            <div class="row wrap">
              <button class="btn btn-primary" type="submit" id="llm-save">${icon('check', 16)} 保存设置</button>
              <button class="btn btn-ghost" type="button" data-action="llm-test" id="llm-test-btn">${icon('zap', 16)} 测试连接</button>
              ${llm.api_key_set ? `<button class="btn btn-text btn-sm" type="button" data-action="llm-clear-key">清除 Key</button>` : ''}
              <span class="text-xs faint">API Key 仅保存在你的数据库中。</span>
            </div>
          </form>
        </section>

        ${searchCardHTML(search || state.search)}

        <section class="card setting-card">
          <div class="sc-head">
            <span class="sc-icon">${icon('user', 19)}</span>
            <div class="grow"><h2>个人资料</h2><div class="sc-sub">修改昵称，邮箱为登录账号不可修改。</div></div>
          </div>
          <form id="profile-form" class="form-stack">
            <div class="form-row">
              <div class="field"><label for="profile-name">昵称</label><input class="input" id="profile-name" name="name" maxlength="40" value="${esc(u.name)}"></div>
              <div class="field"><label>邮箱</label><input class="input" value="${esc(u.email)}" disabled></div>
            </div>
            <div><button class="btn btn-ghost" type="submit" id="profile-save">保存资料</button></div>
          </form>
        </section>

        <section class="card setting-card">
          <div class="sc-head">
            <span class="sc-icon">${icon('lock', 19)}</span>
            <div class="grow"><h2>登录密码</h2><div class="sc-sub">定期更换密码可以让账号更安全。</div></div>
          </div>
          <form id="password-form" class="form-stack">
            <div class="form-row">
              <div class="field"><label for="pw-current">当前密码</label><input class="input" id="pw-current" name="current_password" type="password" autocomplete="current-password"></div>
              <div class="field"><label for="pw-new">新密码</label><input class="input" id="pw-new" name="new_password" type="password" minlength="8" autocomplete="new-password" placeholder="至少 8 位"></div>
            </div>
            <div><button class="btn btn-ghost" type="submit" id="pw-save">更新密码</button></div>
          </form>
        </section>

        <section class="card setting-card">
          <div class="sc-head">
            <span class="sc-icon">${icon('sun', 19)}</span>
            <div class="grow"><h2>外观</h2><div class="sc-sub">选择你喜欢的界面主题。</div></div>
          </div>
          <div class="theme-options">
            <button class="theme-opt ${pref === 'light' ? 'on' : ''}" data-action="theme-set" data-theme="light">${icon('sun', 18)} 浅色</button>
            <button class="theme-opt ${pref === 'dark' ? 'on' : ''}" data-action="theme-set" data-theme="dark">${icon('moon', 18)} 深色</button>
            <button class="theme-opt ${pref === 'system' ? 'on' : ''}" data-action="theme-set" data-theme="system">${icon('monitor', 18)} 跟随系统</button>
          </div>
        </section>
      </div>

      <aside class="col" style="gap:16px">
        <div class="card card-pad">
          <div class="row" style="gap:12px;margin-bottom:14px">
            <div class="avatar" style="width:44px;height:44px;font-size:15px">${initials(u.name)}</div>
            <div style="min-width:0"><div style="font-weight:800">${esc(u.name)}</div><div class="text-xs faint">${esc(u.email)}</div></div>
          </div>
          <div class="side-facts">
            <div class="side-fact"><span class="k">账号创建</span><span>${fmtDate(u.created_at)}</span></div>
            <div class="side-fact"><span class="k">AI 模型</span><span>${llm.configured ? esc(llm.model || '已配置') : '未配置'}</span></div>
            <div class="side-fact"><span class="k">数据存储</span><span>本地数据库</span></div>
          </div>
          <button class="btn btn-danger btn-block mt-6" data-action="logout">${icon('log-out', 16)} 退出登录</button>
        </div>
        <div class="card card-pad">
          <div class="row" style="gap:10px;margin-bottom:8px"><span class="brand-mark" style="width:32px;height:32px;border-radius:10px">${icon('book-open', 17)}</span>
            <h2 style="font-size:15px;margin:0">关于 StudyHub</h2></div>
          <p class="text-sm muted" style="margin:0;line-height:1.7">StudyHub 是一个通用学习平台。输入任何想学的主题，它会把目标拆成可执行的路径，提供讲义、AI 辅导、练习与遗忘曲线复习。</p>
          <div class="side-fact" style="margin-top:12px"><span class="k">版本</span><span>1.0.0</span></div>
        </div>
      </aside>
    </div>`;
}

async function viewSettings(view, seq) {
  const [llmRes, searchRes] = await Promise.all([api('/api/settings/llm'), api('/api/settings/search')]);
  if (seq !== renderSeq) return;
  state.llm = llmRes.llm;
  state.search = searchRes.search;
  state.aiConfigured = !!llmRes.llm.configured;
  view.innerHTML = settingsHTML(llmRes.llm, searchRes.search);
}

async function saveSearch(form) {
  const fd = new FormData(form);
  const keyEl = document.getElementById('search-key');
  const body = {
    provider: String(fd.get('provider') || 'bing'),
    api_key: keyEl ? keyEl.value : '',
    base_url: String(fd.get('base_url') || '').trim(),
    proxy: String(fd.get('proxy') || '').trim(),
  };
  const btn = document.getElementById('search-save');
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 保存中…'; }
  try {
    const res = await api('/api/settings/search', { method: 'PUT', body });
    state.search = res.search;
    toast('检索设置已保存', 'ok');
    render();
  } catch (e) {
    toast(e.message, 'err', 5000);
    if (btn) { btn.disabled = false; btn.innerHTML = `${icon('check', 16)} 保存检索设置`; }
  }
}

async function testSearch() {
  const form = document.getElementById('search-form');
  const btn = document.getElementById('search-test-btn');
  const box = document.getElementById('search-test-result');
  if (!form) return;
  const fd = new FormData(form);
  const body = {
    provider: String(fd.get('provider') || 'bing'),
    api_key: String(fd.get('api_key') || ''),
    base_url: String(fd.get('base_url') || ''),
    proxy: String(fd.get('proxy') || ''),
    query: 'Python 编程 教程',
  };
  if (box) { box.className = 'test-result info'; box.classList.remove('hidden'); box.innerHTML = '<span class="spin"></span> 正在检索…'; }
  if (btn) btn.disabled = true;
  try {
    const res = await api('/api/settings/search/test', { method: 'POST', body });
    const list = (res.results || []).slice(0, 3).map(r => `<div style="margin-top:5px"><a href="${esc(r.url)}" target="_blank" rel="noopener noreferrer" style="color:var(--green);font-weight:700">${esc(r.title)}</a><div class="text-xs faint">${esc(r.url)}</div></div>`).join('');
    if (box) { box.className = 'test-result ok'; box.innerHTML = `${icon('check-circle', 15)} 检索成功（${res.latency_ms} ms，${(res.results || []).length} 条）${list}`; }
  } catch (e) {
    if (box) { box.className = 'test-result err'; box.innerHTML = `${icon('alert', 15)} ${esc(e.message)}`; }
  } finally {
    if (btn) btn.disabled = false;
  }
}

async function saveLLM(form) {
  const fd = new FormData(form);
  const keyEl = document.getElementById('llm-key');
  const rawKey = keyEl ? keyEl.value : '';
  const body = {
    format: String(fd.get('format') || 'openai'),
    base_url: String(fd.get('base_url') || '').trim(),
    model: String(fd.get('model') || '').trim(),
    api_key: rawKey ? rawKey : '',
  };
  const btn = document.getElementById('llm-save');
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 保存中…'; }
  try {
    const res = await api('/api/settings/llm', { method: 'PUT', body });
    state.llm = res.llm;
    state.aiConfigured = res.llm.configured;
    if (keyEl) { keyEl.value = ''; keyEl.placeholder = res.llm.api_key_set ? '已保存 ' + res.llm.api_key_hint + '，留空保持不变' : '输入 API Key'; }
    toast('AI 设置已保存', 'ok');
  } catch (e) {
    toast(e.message, 'err', 5000);
  } finally {
    if (btn) { btn.disabled = false; btn.innerHTML = `${icon('check', 16)} 保存设置`; }
  }
}

async function testLLM() {
  const btn = document.getElementById('llm-test-btn');
  const box = document.getElementById('llm-test-result');
  const form = document.getElementById('llm-form');
  if (!form) return;
  const fd = new FormData(form);
  const body = {
    format: String(fd.get('format') || 'openai'),
    base_url: String(fd.get('base_url') || '').trim(),
    model: String(fd.get('model') || '').trim(),
    api_key: String(fd.get('api_key') || '').trim(),
  };
  if (box) { box.className = 'test-result info'; box.classList.remove('hidden'); box.innerHTML = '<span class="spin"></span> 正在连接模型服务…'; }
  if (btn) btn.disabled = true;
  try {
    const res = await api('/api/settings/llm/test', { method: 'POST', body });
    if (box) { box.className = 'test-result ok'; box.innerHTML = `${icon('check-circle', 15)} 连接成功（${res.latency_ms} ms）：${esc(res.reply || '正常')}`; }
  } catch (e) {
    if (box) { box.className = 'test-result err'; box.innerHTML = `${icon('alert', 15)} ${esc(e.message)}`; }
  } finally {
    if (btn) btn.disabled = false;
  }
}

async function clearLLMKey() {
  const ok = await confirmDialog('清除已保存的 API Key？', '清除后需要重新填写 Key 才能使用需要鉴权的模型服务。', '清除', true);
  if (!ok) return;
  const form = document.getElementById('llm-form');
  if (!form) return;
  const fd = new FormData(form);
  try {
    const res = await api('/api/settings/llm', { method: 'PUT', body: {
      format: String(fd.get('format') || 'openai'),
      base_url: String(fd.get('base_url') || '').trim(),
      model: String(fd.get('model') || '').trim(),
      api_key: '__clear__',
    } });
    state.llm = res.llm;
    state.aiConfigured = res.llm.configured;
    toast('已清除 API Key', 'ok');
    render();
  } catch (e) {
    toast(e.message, 'err');
  }
}

async function saveProfile(form) {
  const fd = new FormData(form);
  const name = String(fd.get('name') || '').trim();
  const btn = document.getElementById('profile-save');
  if (btn) { btn.disabled = true; btn.textContent = '保存中…'; }
  try {
    const res = await api('/api/me', { method: 'PATCH', body: { name } });
    state.user = res.user;
    updateUserCard();
    toast('资料已更新', 'ok');
  } catch (e) {
    toast(e.message, 'err');
  } finally {
    if (btn) { btn.disabled = false; btn.textContent = '保存资料'; }
  }
}

async function savePassword(form) {
  const fd = new FormData(form);
  const current = String(fd.get('current_password') || '');
  const next = String(fd.get('new_password') || '');
  const btn = document.getElementById('pw-save');
  if (!next || next.length < 8) { toast('新密码至少需要 8 位', 'err'); return; }
  if (btn) { btn.disabled = true; btn.textContent = '更新中…'; }
  try {
    await api('/api/me', { method: 'PATCH', body: { current_password: current, new_password: next } });
    form.reset();
    toast('密码已更新', 'ok');
  } catch (e) {
    toast(e.message, 'err');
  } finally {
    if (btn) { btn.disabled = false; btn.textContent = '更新密码'; }
  }
}

/* ---------------- 全局事件 ---------------- */

document.addEventListener('click', (e) => {
  const el = e.target.closest('[data-action]');
  if (el) {
    const action = el.dataset.action;
    if (action === 'auth-mode') {
      state.authMode = el.dataset.mode === 'register' ? 'register' : 'login';
      render();
      return;
    }
    if (action === 'logout') {
      doLogout();
      return;
    }
    if (action === 'open-sidebar') { const s = document.getElementById('sidebar'); const sc = document.getElementById('sidebar-scrim'); if (s) s.classList.add('open'); if (sc) sc.classList.add('show'); return; }
    if (action === 'close-sidebar') { const s = document.getElementById('sidebar'); const sc = document.getElementById('sidebar-scrim'); if (s) s.classList.remove('open'); if (sc) sc.classList.remove('show'); return; }
    if (action === 'reload') { render(); return; }
    if (action === 'close-modal') { closeModal(); return; }
    if (action === 'hero-create') {
      const t = document.getElementById('hero-topic');
      openPlanModal(t ? t.value.trim() : '');
      return;
    }
    if (action === 'hero-idea') { openPlanModal(el.dataset.topic || ''); return; }
    if (action === 'open-plan-modal') { openPlanModal(''); return; }
    if (action === 'import-source') { const f = document.getElementById('source-file'); if (f) f.click(); return; }
    if (action === 'import-edit-source') { const f = document.getElementById('edit-source-file'); if (f) f.click(); return; }
    if (action === 'edit-plan') { openEditPlanModal(Number(el.dataset.id)); return; }
    if (action === 'research-plan') { runPlanResearch(Number(el.dataset.id)); return; }
    if (action === 'deep-design') { beginDeepDesign(Number(el.dataset.id)); return; }
    if (action === 'quick-outline') { runOutline(Number(el.dataset.id), { force: false }); return; }
    if (action === 'deep-stop') { if (state.deepDesignAbort) state.deepDesignAbort.abort(); return; }
    if (action === 'scan-folder') { scanFolder(el.dataset.mode || 'create'); return; }
    if (action === 'search-test') { testSearch(); return; }
    if (action === 'pick-topic') { const t = document.getElementById('create-topic'); if (t) { t.value = el.dataset.topic || ''; t.focus(); } return; }
    if (action === 'seg-pick') {
      const target = document.getElementById(el.dataset.target);
      if (target) target.value = el.dataset.value;
      const group = el.closest('[data-seg]');
      if (group) $$('button', group).forEach(b => b.classList.toggle('on', b === el));
      return;
    }
    if (action === 'plan-filter') { state.planFilter = el.dataset.filter || 'all'; render(); return; }
    if (action === 'plan-tab') { state.planTab = el.dataset.tab || 'list'; paintPlanPage(); return; }
    if (action === 'plan-delete') { e.preventDefault(); e.stopPropagation(); deletePlan(Number(el.dataset.id)); return; }
    if (action === 'plan-regenerate') { regeneratePlan(Number(el.dataset.id)); return; }
    if (action === 'outline-retry') { runOutline(Number(el.dataset.id), { force: false }); return; }
    if (action === 'outline-demo') { runOutline(Number(el.dataset.id), { force: true, demo: true }); return; }
    if (action === 'lesson-complete') { completeLesson(Number(el.dataset.id)); return; }
    if (action === 'content-regen') { runContent(Number(el.dataset.id), { force: true }); return; }
    if (action === 'content-retry') { runContent(Number(el.dataset.id), { force: true }); return; }
    if (action === 'content-demo') { runContent(Number(el.dataset.id), { force: true, demo: true }); return; }
    if (action === 'quiz-open') { openQuiz(Number(el.dataset.id)); return; }
    if (action === 'quiz-close') { state.quiz = null; closeModal(); return; }
    if (action === 'quiz-pick') {
      if (!state.quiz) return;
      const q = state.quiz.questions[state.quiz.index];
      state.quiz.answers[q.id] = Number(el.dataset.i);
      renderQuiz();
      return;
    }
    if (action === 'quiz-next') { if (state.quiz) { state.quiz.index = Math.min(state.quiz.questions.length - 1, state.quiz.index + 1); renderQuiz(); } return; }
    if (action === 'quiz-prev') { if (state.quiz) { state.quiz.index = Math.max(0, state.quiz.index - 1); renderQuiz(); } return; }
    if (action === 'quiz-submit') { submitQuiz(); return; }
    if (action === 'quiz-retry') { retryQuiz(); return; }
    if (action === 'review-reveal') { if (state.reviews) { state.reviews.revealed = true; const v = document.getElementById('view'); if (v) renderReviewView(v); } return; }
    if (action === 'review-grade') { gradeReview(el.dataset.result || 'good'); return; }
    if (action === 'tutor-clear') { clearTutor(Number(el.dataset.id)); return; }
    if (action === 'tutor-suggest') {
      const input = document.getElementById('tutor-input');
      if (input) { input.value = el.dataset.text || ''; input.focus(); }
      return;
    }
    if (action === 'toggle-key') {
      const k = document.getElementById('llm-key');
      if (k) k.type = k.type === 'password' ? 'text' : 'password';
      return;
    }
    if (action === 'llm-format') {
      const target = document.getElementById('llm-format');
      if (target) target.value = el.dataset.value;
      const group = el.closest('[data-seg]');
      if (group) $$('button', group).forEach(b => b.classList.toggle('on', b === el));
      const base = document.getElementById('llm-base');
      if (base) base.placeholder = el.dataset.value === 'anthropic' ? 'https://api.anthropic.com' : 'https://api.openai.com/v1';
      return;
    }
    if (action === 'llm-preset') {
      const f = document.getElementById('llm-format');
      const b = document.getElementById('llm-base');
      const m = document.getElementById('llm-model');
      if (f) f.value = el.dataset.format || 'openai';
      $$('[data-action="llm-format"]').forEach(x => x.classList.toggle('on', x.dataset.value === (el.dataset.format || 'openai')));
      if (b) b.value = el.dataset.base || '';
      if (m) m.value = el.dataset.model || '';
      return;
    }
    if (action === 'llm-test') { testLLM(); return; }
    if (action === 'llm-clear-key') { clearLLMKey(); return; }
    if (action === 'theme-set') { setTheme(el.dataset.theme || 'system'); return; }
  }

  // 卡片 / 课时行导航
  const navEl = e.target.closest('[data-href]');
  if (navEl && !e.target.closest('button') && !e.target.closest('a')) {
    location.hash = navEl.dataset.href;
    const s = document.getElementById('sidebar');
    if (s) s.classList.remove('open');
    const sc = document.getElementById('sidebar-scrim');
    if (sc) sc.classList.remove('show');
    return;
  }

  // 移动端点击导航后收起
  const navItem = e.target.closest('.nav-item');
  if (navItem) {
    const s = document.getElementById('sidebar');
    if (s) s.classList.remove('open');
    const sc = document.getElementById('sidebar-scrim');
    if (sc) sc.classList.remove('show');
  }
});

document.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && e.target.matches('[data-href]')) {
    location.hash = e.target.dataset.href;
  }
  if (e.key === 'Enter' && e.target.id === 'hero-topic') {
    e.preventDefault();
    openPlanModal(e.target.value.trim());
  }
  if (e.key === 'Escape') {
    if (state.deepDesignRunning) return;
    const m = document.getElementById('modal-root');
    if (m) closeModal();
  }
});

document.addEventListener('change', (e) => {
  if (e.target && e.target.id === 'source-file') {
    const files = Array.from(e.target.files || []);
    importSourceFiles(files);
    e.target.value = '';
  }
  if (e.target && e.target.id === 'edit-source-file') {
    const files = Array.from(e.target.files || []);
    importSourceFiles(files, 'edit-source', 'edit-source-count');
    e.target.value = '';
  }
});

document.addEventListener('input', (e) => {
  if (e.target && e.target.id === 'create-source') updateSourceCount();
  if (e.target && e.target.id === 'edit-source') updateSourceCount('edit-source', 'edit-source-count');
  if (e.target && (e.target.id === 'create-folder' || e.target.id === 'edit-folder')) {
    const edit = e.target.id === 'edit-folder';
    const textEl = document.getElementById(edit ? 'edit-folder-text' : 'create-folder-text');
    const filesEl = document.getElementById(edit ? 'edit-folder-files' : 'create-folder-files');
    const statusEl = document.getElementById(edit ? 'edit-folder-status' : 'create-folder-status');
    const cur = e.target.value.trim();
    if (!cur) {
      if (textEl) { textEl.value = ''; textEl.dataset.path = ''; }
      if (filesEl) filesEl.value = '0';
      if (statusEl) { statusEl.style.color = ''; statusEl.textContent = '服务端会读取文本/代码文件，自动跳过 node_modules、.git、二进制与密钥文件。'; }
    } else if (textEl && textEl.value && textEl.dataset.path !== cur) {
      textEl.value = '';
      textEl.dataset.path = '';
      if (filesEl) filesEl.value = '0';
      if (statusEl) { statusEl.style.color = 'var(--accent)'; statusEl.textContent = '路径已修改，请点击「读取文件夹」重新读取'; }
    }
  }
});

document.addEventListener('submit', (e) => {
  const form = e.target;
  if (!form || !form.id) return;
  if (form.id === 'auth-form') { e.preventDefault(); submitAuth(form); return; }
  if (form.id === 'create-plan-form') { e.preventDefault(); submitCreatePlan(form); return; }
  if (form.id === 'edit-plan-form') { e.preventDefault(); submitEditPlan(form); return; }
  if (form.id === 'tutor-form') {
    e.preventDefault();
    const input = document.getElementById('tutor-input');
    const lessonId = Number(form.dataset.id || 0);
    if (input && lessonId) sendTutorMessage(lessonId, input.value);
    return;
  }
  if (form.id === 'llm-form') { e.preventDefault(); saveLLM(form); return; }
  if (form.id === 'search-form') { e.preventDefault(); saveSearch(form); return; }
  if (form.id === 'profile-form') { e.preventDefault(); saveProfile(form); return; }
  if (form.id === 'password-form') { e.preventDefault(); savePassword(form); return; }
});

async function doLogout() {
  try { await api('/api/auth/logout', { method: 'POST' }); } catch (e) { /* ignore */ }
  state.user = null;
  state.dueCount = 0;
  state.llm = null;
  state.aiConfigured = false;
  state.authMode = 'login';
  if (location.hash !== '#/login') location.hash = '#/login';
  render();
  toast('已退出登录', 'info');
}

async function deletePlan(id) {
  const ok = await confirmDialog('删除这个学习计划？', '课程、练习记录与复习卡片会一并删除，且无法恢复。', '删除', true);
  if (!ok) return;
  try {
    await api('/api/plans/' + id, { method: 'DELETE' });
    state.generatingPlans = {};
    state.outlineErrors = {};
    toast('已删除学习计划', 'ok');
    const { name } = routeInfo();
    if ((name === 'plan' || name === 'lesson') && routeInfo().id === id) go('#/plans');
    else render();
  } catch (e) {
    toast(e.message, 'err');
  }
}

async function regeneratePlan(id) {
  const mode = await chooseDesignMode();
  if (!mode) return;
  if (mode === 'quick') {
    const ok = await confirmDialog('快速重新生成课程大纲？', '当前课时、练习记录与复习卡片会被新的课程结构替换。', '重新生成');
    if (ok) runOutline(id, { force: true });
    return;
  }
  const ok = await confirmDialog('开始深度重新设计？', 'AI 会重新研究资料、联网检索、构建概念图、起草、自我批判与修订。预计 1-3 分钟并消耗较多 Token；现有课时进度、练习记录与复习卡会被替换。', '开始深度设计');
  if (ok) runDeepDesign(id);
}

async function completeLesson(id) {
  const btn = document.querySelector('[data-action="lesson-complete"]');
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span> 保存中…'; }
  try {
    await api(`/api/lessons/${id}/complete`, { method: 'POST', body: {} });
    toast('已记录本节完成，要点加入复习队列', 'ok');
    const res = await api('/api/reviews/due');
    state.dueCount = res.due_count;
    updateNavBadge();
    render();
  } catch (e) {
    toast(e.message, 'err');
    if (btn) { btn.disabled = false; }
  }
}

async function clearTutor(id) {
  const ok = await confirmDialog('清空本节对话？', '历史消息会被删除，讲义与学习进度不受影响。', '清空', true);
  if (!ok) return;
  try {
    await api(`/api/lessons/${id}/tutor`, { method: 'DELETE' });
    const body = document.getElementById('tutor-body');
    if (body) body.innerHTML = `<div class="tutor-empty"><div class="big">${icon('brain', 22)}</div>有不懂的地方，直接问。<br>我会结合本节讲义来回答。</div>`;
    toast('对话已清空', 'ok');
  } catch (e) {
    toast(e.message, 'err');
  }
}

/* ---------------- 启动 ---------------- */

window.addEventListener('hashchange', () => { render(); });

async function loadLLMSettings() {
  try {
    const l = await api('/api/settings/llm', { silent401: true });
    state.llm = l.llm;
    state.aiConfigured = !!l.llm.configured;
  } catch (e) { /* ignore */ }
}

async function boot() {
  applyTheme(getThemePref());
  try {
    const h = await fetch('/api/health', { credentials: 'same-origin' });
    if (h.ok) {
      const hj = await h.json();
      state.demoMode = !!hj.demo_mode;
      state.dailyTokenLimit = Number(hj.daily_token_limit || 0);
      if (state.demoMode) state.authMode = 'login';
    }
  } catch (e) { /* ignore */ }
  try {
    const res = await api('/api/me', { silent401: true });
    state.user = res.user;
    await loadLLMSettings();
  } catch (e) {
    state.user = null;
  }
  if (!location.hash) {
    location.hash = state.user ? '#/dashboard' : '#/login';
  }
  render();
}

boot();
