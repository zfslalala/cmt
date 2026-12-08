// qg resolve UI · render.js
import { $, esc, showFatal } from "./dom.js";
import { AI, SESSION, buildBatch, buildPieces, countBatch, currentFile, mustResolve, overrideOf, regionClass, segLens, segRows, sideType, state, unresolvedCount } from "./state.js";

export function focusFirstConflict() {
  const f = currentFile && currentFile();
  if (!f || f.status !== "pending") return;
  const segs = f.segs.map((seg, i) => ({ seg, i })).filter(x => x.seg.kind === "conflict");
  if (!segs.length) return;
  const unresolved = segs.find(x => f.resolutions[x.seg.conflictIndex].origin === "unresolved");
  const pick = unresolved || segs[0];
  state.activeSeg = pick.i;
  render();
  const el = document.querySelector(`.region[data-seg="${pick.i}"]`);
  if (el) el.scrollIntoView({ block: "center" });
}

// ===== 虚拟滚动：大段只渲染视口附近的行，用空白撑起总高度 =====
const ROW_H = 21;             // 与 CSS line-height 一致
const WINDOW_ROWS = 400;      // 一次渲染的行数
const WINDOW_THRESHOLD = 800; // 超过这么多行才启用
const WINDOW_MARGIN = 120;    // 离窗口边缘多少行时重渲染

function shouldWindow(seg, rows) {
  // 冲突块通常很小，且每行可编辑，保持整段渲染；
  // 其余大段（未变更上下文、自动并入的 ours/theirs）都走窗口化。
  return !state.wrap && seg.kind !== "conflict" && rows > WINDOW_THRESHOLD;
}

function spacer(rows) {
  return `<div class="wspacer" style="grid-column:1/-1;height:${rows * ROW_H}px"></div>`;
}

// 只渲染 [start,end) 这一段的行（不含外层 region 容器与 spacer）。
export function regionRowsHtml(f, seg, idx, no, start, end) {
  const { oursL, theirsL, resultL, rows } = segRows(f, seg, idx);
  const editable = seg.kind !== "ctx";
  const ci = seg.kind === "conflict" ? seg.conflictIndex : null;
  const tO = sideType(seg, "ours"), tT = sideType(seg, "theirs");
  const res = ci !== null ? (f.resolutions[ci] || { origin: "unresolved", lines: [] }) : null;
  const resolved = ci !== null && res.origin !== "unresolved";
  const clsO = ci !== null ? (resolved ? null : "conflict") : tO;
  const clsT = ci !== null ? (resolved ? null : "conflict") : tT;
  const clsR = ci !== null ? (resolved ? "resolved" : "conflict") : (tO || tT);
  const delO = tO === "deleted" ? seg.e - seg.s : 0;
  const delT = tT === "deleted" ? seg.e - seg.s : 0;
  let html = "";
  for (let k = start; k < end; k++) {
    const o = oursL[k], t = theirsL[k], r = resultL[k];
    const ec = editable ? 'contenteditable="true" spellcheck="false"' : "";

    const isConflict = ci !== null;
    const isAI = isConflict && res.origin === "ai";
    const isAuto = editable && !isConflict;
    const seamL = editable
      ? `<div class="seam left"><div class="band ${clsO || ""}"></div>${k === 0 && isAI ? '<span class="ai-tag" title="这块由 AI 合并">AI</span>' : ""}${k === 0
          ? (isConflict
            ? `<button class="arrow" title="把 ours 这一块并入中间" data-act="resolve" data-ci="${ci}" data-how="ours"><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 8h10"/><path d="M8.5 4 12.5 8l-4 4"/></svg></button>`
            : `<span class="donemark" title="这一块已自动并入中间，无需操作"><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 8.5 6.2 11.7 13 4.5"/></svg></span>`)
          : ""}</div>`
      : `<div class="seam"></div>`;
    const seamR = editable
      ? `<div class="seam right"><div class="band ${clsT || ""}"></div>${k === 0
          ? (isConflict
            ? `<button class="arrow" title="把 theirs 这一块并入中间" data-act="resolve" data-ci="${ci}" data-how="theirs"><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M13.5 8h-10"/><path d="M7.5 4 3.5 8l4 4"/></svg></button>`
            : `<span class="donemark" title="这一块已自动并入中间，无需操作"><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 8.5 6.2 11.7 13 4.5"/></svg></span>`)
          : ""}</div>`
      : `<div class="seam"></div>`;

    const oHtml = o === undefined
      ? (delO && k === 0 ? `<span class="delmark">已删除 ${delO} 行</span>` : "")
      : esc(o);
    const tHtml = t === undefined
      ? (delT && k === 0 ? `<span class="delmark">已删除 ${delT} 行</span>` : "")
      : esc(t);

    html += `<div class="ln">${o !== undefined ? no.o + k : ""}</div>`
         +  `<div class="cell ours ${o === undefined ? "pad" : ""} ${clsO || ""}">${oHtml}</div>`
         +  seamL
         +  `<div class="ln">${r !== undefined ? no.r + k : ""}</div>`
         +  `<div class="cell result ${r === undefined ? "pad" : ""} ${clsR || ""}" ${ec} data-k="${k}">${r === undefined ? "" : esc(r)}</div>`
         +  seamR
         +  `<div class="ln">${t !== undefined ? no.t + k : ""}</div>`
         +  `<div class="cell theirs ${t === undefined ? "pad" : ""} ${clsT || ""}">${tHtml}</div>`;
  }
  return html;
}

export function renderRegion(f, seg, idx, no) {
  const { rows } = segRows(f, seg, idx);
  const windowed = shouldWindow(seg, rows);
  const start = 0;
  const end = windowed ? Math.min(rows, WINDOW_ROWS) : rows;
  const cls = regionClass(f, seg);
  const ci = seg.kind === "conflict" ? seg.conflictIndex : null;
  const clickable = seg.kind !== "ctx" ? `data-act="pick" data-seg="${idx}"` : "";

  let html = `<div class="region ${cls}${state.activeSeg === idx ? " active" : ""}" data-seg="${idx}"`
    + ` ${ci !== null ? `data-ci="${ci}"` : ""} ${clickable}`
    + ` data-si="${idx}" data-noo="${no.o}" data-not="${no.t}" data-nor="${no.r}"`
    + `${windowed ? ` data-window="1" data-row-start="${start}"` : ""}>`;
  if (ci !== null) html += `<span class="cf-badge" title="冲突块">!</span>`;
  html += `<div class="grid">`;
  html += regionRowsHtml(f, seg, idx, no, start, end);
  if (windowed && end < rows) html += spacer(rows - end);
  html += `</div></div>`;
  return html;
}

// 滚动时按视口重算窗口。总高度由上下 spacer 保持，所以 scrollTop 不会跳。
function rebuildWindow(el, f) {
  const idx = Number(el.dataset.si);
  const seg = f.segs[idx];
  if (!seg) return;
  const { rows } = segRows(f, seg, idx);
  const no = { o: Number(el.dataset.noo), t: Number(el.dataset.not), r: Number(el.dataset.nor) };
  const sc = document.querySelector(".scroller");
  const visible = sc.scrollTop - el.offsetTop;
  let start = Math.max(0, Math.floor(visible / ROW_H) - WINDOW_MARGIN);
  start = Math.min(start, Math.max(0, rows - WINDOW_ROWS));
  const end = Math.min(rows, start + WINDOW_ROWS);
  el.dataset.rowStart = String(start);
  el.innerHTML = (start > 0 ? spacer(start) : "")
    + regionRowsHtml(f, seg, idx, no, start, end)
    + (end < rows ? spacer(rows - end) : "");
}

export function attachVirtualScroll(f) {
  const sc = document.querySelector(".scroller");
  if (!sc) return;
  // 每次 render 都会重建 .scroller，所以按元素打标记，而不是用全局开关。
  if (!sc._qgScrollBound) {
    sc._qgScrollBound = true;
    let ticking = false;
    sc.addEventListener("scroll", () => {
      if (ticking) return;
      ticking = true;
      requestAnimationFrame(() => {
        ticking = false;
        const cur = currentFile();
        if (!cur) return;
        sc.querySelectorAll(".region[data-window]").forEach(el => {
          const idx = Number(el.dataset.si);
          const seg = cur.segs[idx];
          if (!seg) return;
          const { rows } = segRows(cur, seg, idx);
          const start = Number(el.dataset.rowStart);
          const firstVisible = Math.floor((sc.scrollTop - el.offsetTop) / ROW_H);
          if (firstVisible < start + WINDOW_MARGIN / 2 ||
              firstVisible > start + WINDOW_ROWS - WINDOW_MARGIN / 2) {
            rebuildWindow(el, cur);
          }
        });
      });
    }, { passive: true });
  }
  sc.querySelectorAll(".region[data-window]").forEach(el => rebuildWindow(el, f));
}

/* =====================================================================
   折叠 / 滚动锚点
   ===================================================================== */

export function captureScroll() {
  const sc = document.querySelector(".scroller");
  if (!sc) return null;
  const top = sc.getBoundingClientRect().top;
  for (const r of sc.querySelectorAll(".region[data-seg]")) {
    const b = r.getBoundingClientRect();
    if (b.bottom > top) return { seg: r.dataset.seg, off: b.top - top, top: sc.scrollTop };
  }
  return { seg: null, top: sc.scrollTop };
}

export function restoreScroll(a) {
  const sc = document.querySelector(".scroller");
  if (!sc || !a) return;
  if (a.seg !== null && a.seg !== undefined) {
    const r = sc.querySelector(`.region[data-seg="${a.seg}"]`);
    if (r) {
      sc.scrollTop += (r.getBoundingClientRect().top - sc.getBoundingClientRect().top) - a.off;
      return;
    }
  }
  sc.scrollTop = a.top || 0;
}

/* =====================================================================
   三栏渲染
   ===================================================================== */

export function renderPanes() {
  const panes = $("panes");
  if (state.index >= state.files.length) { panes.innerHTML = renderSummary(); return; }
  const f = state.files[state.index];
  if (f.status === "rejected" || f.status === "skipped") { panes.innerHTML = renderConflictState(f); return; }

  if (f.manual) {
    panes.innerHTML = `<div class="notice info">
        这个文件没法三栏合并：${esc(f.reason || "二进制或一侧删除了文件")}
      </div>
      <div style="padding:16px;display:flex;gap:8px;flex-wrap:wrap">
        <button class="primary" data-act="decide-manual" data-side="ours">整文件采用 ours（${esc(SESSION.ours)}）</button>
        <button data-act="decide-manual" data-side="theirs">整文件采用 theirs（${esc(SESSION.theirs)}）</button>
        <button class="danger" data-act="reject-file">拒绝，保留冲突</button>
      </div>`;
    return;
  }

  if (!f.segs || f.segs.length === 0) {
    panes.innerHTML = `<div class="notice info">
        这个文件没有可渲染的三栏内容（可能是权限/重命名类冲突）。请用下方按钮整文件选边或跳过。
      </div>
      <div style="padding:16px;display:flex;gap:8px;flex-wrap:wrap">
        <button class="primary" data-act="decide-manual" data-side="ours">整文件采用 ours（${esc(SESSION.ours)}）</button>
        <button data-act="decide-manual" data-side="theirs">整文件采用 theirs（${esc(SESSION.theirs)}）</button>
        <button data-act="reject-file">拒绝，保留冲突</button>
        <button data-act="skip-file">跳过这个文件</button>
      </div>`;
    return;
  }

  const un = unresolvedCount(f);
  let html = `<div class="scroller"><div class="colhead">
      <div class="h-ln">行</div><div class="h-ours">ours · ${SESSION.ours}</div>
      <div class="h-seam"></div>
      <div class="h-ln">行</div>
      <div class="h-result">合并结果 · AI 已合并（可直接改）${un ? ` · ${un} 处待解决` : ""}</div>
      <div class="h-seam"></div>
      <div class="h-ln">行</div><div class="h-theirs">theirs · ${SESSION.theirs}</div>
    </div>`;

  const pieces = buildPieces(f);
  const no = { o: 1, t: 1, r: 1 };
  pieces.forEach(seg => {
    if (seg.kind === "fold") {
      html += `<div class="region ctx" style="text-align:center;color:#8a919c;font-size:11px;padding:5px;background:#fafbfc;font-family:var(--mono);border-top:1px dashed #e1e4e8;border-bottom:1px dashed #e1e4e8">⋯ 折叠 ${seg.n} 行未变更（点「只看差异」旁的按钮展开）</div>`;
      no.o += seg.n; no.t += seg.n; no.r += seg.n;
      return;
    }
    html += renderRegion(f, seg, seg.si, no);
    const L = segLens(f, seg, seg.si);
    no.o += L.o; no.t += L.t; no.r += L.r;
  });

  html += `</div><div class="rail" id="rail"></div>`;
  panes.innerHTML = html;
  renderRail(f);
  alignRows();
  attachVirtualScroll(f);
  renderHScroll(f);
  // 逐格读 scrollWidth 会强制同步布局；大文件里这是主要卡顿来源，直接跳过。
  const cells = panes.querySelectorAll(".cell");
  if (cells.length <= maxMeasuredCells) {
    cells.forEach(c => { if (c.scrollWidth > c.clientWidth + 2) c.title = c.textContent; });
  }
}

// 大文件下逐行设置 minHeight 会触发行数次强制重排（5000 行能卡死页面），
// 超过阈值就放弃像素级对齐——三栏高度差最多一两像素，肉眼几乎看不出。
const maxAlignedRows = 600;
const maxMeasuredCells = 1500;

export function alignRows() {
  // 有窗口化的大段时不做逐行对齐：只渲染了 400 行，但每行一次强制重排依然很贵。
  if (document.querySelector(".region[data-window]")) return;
  const grids = document.querySelectorAll(".region .grid");
  let totalRows = 0;
  grids.forEach(g => { totalRows += Math.floor(g.children.length / 8); });
  if (totalRows > maxAlignedRows) return;
  grids.forEach(g => {
    const rows = Math.floor(g.children.length / 8);
    for (let k = 0; k < rows; k++) {
      const cells = [g.children[k * 8 + 1], g.children[k * 8 + 4], g.children[k * 8 + 7]];
      cells.forEach(c => { c.style.minHeight = ""; });
      const h = Math.max(...cells.map(c => c.scrollHeight));
      cells.forEach(c => { c.style.minHeight = h + "px"; });
    }
  });
}

/** 估算文件里最长一行，撑开横向滚动条；三栏共用同一个偏移，行号不动。 */
export function renderHScroll(f) {
  const bar = $("hscroll"), inner = $("hscrollInner");
  if (!bar || !inner) return;
  if (state.wrap) {
    bar.hidden = true;
    document.documentElement.style.setProperty("--hx", "0px");
    return;
  }
  let longestLine = "";
  const scan = arr => {
    if (!arr) return;
    for (const line of arr) if (line.length > longestLine.length) longestLine = line;
  };
  scan(f.ours);
  scan(f.theirs);
  if (f.resolutions) Object.values(f.resolutions).forEach(r => scan(r.lines || []));

  // 三栏各占约 1/3 宽，真正能显示多少字取决于"单个代码列"的宽度，
  // 而不是整条滚动条的宽度——这是之前滚动条不出现的根因。
  const sample = document.querySelector(".cell.ours") || document.querySelector(".cell.result");
  // clientWidth 含左右各 8px padding，文本可用宽度要减去
  const available = sample ? Math.max(60, sample.clientWidth - 16) : 280;
  const textWidth = measureTextWidth(longestLine, true);
  const maxShift = Math.max(0, Math.ceil(textWidth - available) + 8);

  const barWidth = bar.clientWidth || document.querySelector("section").clientWidth || 800;
  inner.style.width = (barWidth + maxShift) + "px";
  // 只溢出几个像素时不值得出现滚动条
  bar.hidden = maxShift <= 30;
  bar.scrollLeft = 0;
  document.documentElement.style.setProperty("--hx", "0px");
}

export function renderRail(f) {
  const rail = $("rail");
  if (!rail) return;
  const pieces = buildPieces(f);
  const rowsOf = p => p.kind === "fold" ? p.n : Math.max(...Object.values(segLens(f, p, p.si)));
  const total = pieces.reduce((a, p) => a + rowsOf(p), 0) || 1;
  let acc = 0;
  const marks = [];
  pieces.forEach(p => {
    const h = rowsOf(p), top = acc / total * 100;
    acc += h;
    if (p.kind === "ctx" || p.kind === "fold") return;
    let color = "#dc2626";
    if (p.kind === "conflict") color = f.resolutions[p.conflictIndex].origin === "unresolved" ? "#dc2626" : "#8b5cf6";
    else {
      const t = sideType(p, p.kind === "theirs" ? "theirs" : "ours");
      color = t === "added" ? "#2e9d5b" : t === "deleted" ? "#6b7280" : "#2563eb";
    }
    marks.push(`<div class="mark" title="跳到这一块" data-act="jump" data-seg="${p.si}" style="top:${top}%;height:${Math.max(0.8, h / total * 100)}%;background:${color}"></div>`);
  });
  rail.innerHTML = marks.join("");
}

/* =====================================================================
   工具栏 + 当前差异条
   ===================================================================== */

export function renderAIBar() {
  const slot = $("aibar-slot");
  if (!slot) return;
  if (AI.running) {
    const n = countBatch(buildBatch());
    slot.innerHTML = `<div class="aibar"><span class="spin"></span>
      AI 正在合并：<b>1 次请求</b> 覆盖 ${n.files} 个文件、${n.conflicts} 处冲突…
      <span style="color:#8b7bb5">（不分文件逐个调用）</span>
      <span class="sec" style="margin-left:auto;color:#6d28d9;font-variant-numeric:tabular-nums"></span></div>`;
    return;
  }
  if (AI.error) {
    slot.innerHTML = `<div class="aibar err">AI 调用失败：${esc(AI.error)}
      <button data-act="run-ai" style="margin-left:8px">重试</button></div>`;
    return;
  }
  if (AI.result) {
    const r = AI.result;
    slot.innerHTML = `<div class="aibar">
      <b>AI 已合并</b> ${r.applied} 处冲突${r.abstained ? `（${r.abstained} 处 AI 弃权，需你手动选边）` : ""}
      · 1 次请求 · ${r.files} 个文件 · ${r.conflicts} 处冲突 · ${(r.ms / 1000).toFixed(1)}s
      <span style="color:#8b7bb5">· ${esc(r.model)}${r.mode === "mock" ? "（mock）" : ""}</span>
      <button data-act="run-ai" style="margin-left:8px">重新合并未决冲突</button>
    </div>`;
    return;
  }
  if (SESSION.aiState === "running") {
    slot.innerHTML = `<div class="aibar"><span class="spin"></span>
      AI 正在后台合并（1 次请求，覆盖全部冲突文件）—— 你可以先看冲突、先手动选边，
      结果回来只会填还没决定的那些块。</div>`;
    return;
  }
  if (SESSION.aiConflicts > 0 || SESSION.aiFailed) {
    if (SESSION.aiFailed) {
      slot.innerHTML = `<div class="aibar err">AI 合并失败：${esc(SESSION.aiFailed)}
        <button data-act="run-ai" style="margin-left:8px">重试</button></div>`;
      return;
    }
    const abstained = SESSION.aiConflicts - SESSION.aiApplied;
    slot.innerHTML = `<div class="aibar">
      <b>AI 已合并</b> ${SESSION.aiApplied} 处冲突${abstained > 0 ? `（${abstained} 处 AI 弃权，需你手动选边）` : ""}
      · 1 次请求 · ${SESSION.aiConflicts} 处冲突 · ${(SESSION.aiElapsedMs / 1000).toFixed(1)}s
      <span style="color:#8b7bb5">· ${esc(SESSION.aiModel || SESSION.model)}</span>
      <button data-act="run-ai" style="margin-left:8px">重新合并未决冲突</button>
    </div>`;
    return;
  }
  const h = AI.health;
  if (h && !h.hasKey) {
    slot.innerHTML = `<div class="aibar err">未配置模型密钥：设置 CMT_API_KEY 或在 qg.hjson 的 cmt.apiKey 里填写，然后用「AI 合并」按钮重试</div>`;
    return;
  }
  slot.innerHTML = "";
}

export function renderToolbar() {
  const f = state.files[state.index];
  if (state.index >= state.files.length) {
    $("toolbar").innerHTML = `<span class="path">全部文件处理完毕</span><span class="hint">汇总见下</span>`;
    $("cbar-slot").innerHTML = "";
    return;
  }
  const conflicts = Object.keys(f.resolutions).length;
  const un = unresolvedCount(f);
  $("toolbar").innerHTML = `
    <span class="path">${esc(f.path)}</span>
    <span class="tag">${f.lang}</span>
    ${f.manual ? '<span class="chip" style="background:#fff7ed;color:#b45309">锁文件 · 不建议 AI</span>' : ""}
    <span class="hint">${conflicts ? `${conflicts} 处冲突 · ${un ? `<b style="color:#dc2626">${un} 处待解决</b>` : "全部已解决"}` : "无冲突"}</span>
    <div class="spacer"></div>
    <button class="primary" data-act="run-ai" ${AI.running ? "disabled" : ""}>${AI.running ? "AI 合并中…" : "AI 合并全部冲突"}</button>
    <button data-act="nav-unresolved" data-step="1" ${AI.running ? "" : ""}>下一个未解决 ⇥</button>
    <button data-act="bulk" data-side="ours">全部用 ours</button>
    <button data-act="bulk" data-side="theirs">全部用 theirs</button>
    <button class="${state.foldContext ? "on" : ""}" data-act="toggle-fold">${state.foldContext ? "展开未变更" : "只看差异"}</button>
    <button class="${state.wrap ? "on" : ""}" data-act="toggle-wrap">${state.wrap ? "自动换行:开" : "自动换行:关"}</button>
  `;
  $("cbar-slot").innerHTML = renderConflictBar(f);
}

export function renderConflictBar(f) {
  const segs = f.segs || [];
  const actionable = segs.map((seg, i) => ({ seg, i })).filter(x => x.seg.kind !== "ctx");
  if (!actionable.length) return "";
  let cur = actionable.find(x => x.i === state.activeSeg);
  if (!cur) {
    cur = actionable.find(x => x.seg.kind === "conflict" && f.resolutions[x.seg.conflictIndex].origin === "unresolved") || actionable[0];
    state.activeSeg = cur.i;
  }
  const seg = cur.seg;
  const ci = seg.kind === "conflict" ? seg.conflictIndex : null;
  const r = ci !== null ? (f.resolutions[ci] || { origin: "unresolved", lines: [] }) : null;
  const ov = ci === null ? overrideOf(f, cur.i) : null;
  const allConflicts = f.segs.filter(x => x.kind === "conflict").map(x => x.conflictIndex).sort((a, b) => a - b);
  const pos = actionable.findIndex(x => x.i === state.activeSeg);

  const label = ci !== null
    ? `冲突 ${allConflicts.indexOf(ci) + 1}/${allConflicts.length}`
    : `差异块 ${pos + 1}/${actionable.length}`;
  const chip = ci !== null
    ? (r.origin === "unresolved" ? `<span class="chip conflict">待决策</span>`
      : r.origin === "ai" ? `<span class="chip ai">AI 已合并</span>`
      : r.origin === "ours" ? `<span class="chip resolved">已选 ours</span>`
      : r.origin === "theirs" ? `<span class="chip resolved">已选 theirs</span>`
      : `<span class="chip resolved">已手改</span>`)
    : ov ? `<span class="chip resolved">已改回 · ${ov.origin}</span>`
    : seg.kind === "ours" ? `<span class="chip auto">自动并入 · ours</span>`
    : seg.kind === "theirs" ? `<span class="chip auto">自动并入 · theirs</span>`
    : `<span class="chip auto">双方一致</span>`;

  const act = ci !== null
    ? `<button data-act="resolve" data-ci="${ci}" data-how="ours">要左边</button>
       <button data-act="resolve" data-ci="${ci}" data-how="theirs">要右边</button>
       <button data-act="resolve" data-ci="${ci}" data-how="both">两边都要</button>
       <button data-act="run-ai" ${f.manual ? "disabled" : ""}>↻ 重新 AI</button>
       <button data-act="resolve" data-ci="${ci}" data-how="clear">✕ 不处理</button>`
    : `${ov ? `<button data-act="clear-override" data-seg="${cur.i}">恢复 AI 合并</button>` : ""}
       <button data-act="resolve-side" data-seg="${cur.i}" data-side="ours">要左边</button>
       <button data-act="resolve-side" data-seg="${cur.i}" data-side="theirs">要右边</button>`;

  return `<div class="cbar">
    <span class="stale">当前差异</span>
    <span class="chip">${label}</span>
    <button data-act="nav" data-step="-1" title="上一处（[）">◀</button>
    <button data-act="nav" data-step="1" title="下一处（]）">▶</button>
    ${chip}
    ${act}
    <span class="stale" style="margin-left:auto">冲突块：点中缝 ⟶ / ⟵ 或这里的按钮；绿色/蓝色块已自动并入（中缝 ✓），无需操作</span>
  </div>`;
}

/* =====================================================================
   抽屉：按「待解决 / 已解决」分组
   ===================================================================== */

// 用隐藏元素按实际字体测量文本宽度（比按字符数估算准，能覆盖中文和 tab）。
let _measureEl = null;
function measureTextWidth(text, mono) {
  if (!_measureEl) {
    _measureEl = document.createElement("span");
    _measureEl.style.cssText =
      "position:absolute;visibility:hidden;white-space:pre;left:-99999px;top:0;font-size:12.5px;tab-size:8";
    document.body.appendChild(_measureEl);
  }
  _measureEl.style.fontFamily = mono
    ? 'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace'
    : "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'PingFang SC', sans-serif";
  _measureEl.textContent = text;
  return _measureEl.getBoundingClientRect().width;
}

/** 侧栏宽度按最长路径自适应，并夹在 [190, 340] 之间；超出用省略号，不出现横向滚动条。 */
function fitSidebarWidth() {
  let longest = 0;
  state.files.forEach(f => {
    longest = Math.max(longest, measureTextWidth(f.path || "", true));
  });
  const cap = Math.min(420, Math.round(innerWidth * 0.38));
  const width = Math.min(cap, Math.max(190, Math.round(longest + 64)));
  document.documentElement.style.setProperty("--sidebar-w", width + "px");
}

export function renderSidebar() {
  const todo = [], done = [];
  state.files.forEach((f, i) => (mustResolve(f) ? todo : done).push({ f, i }));

  const item = ({ f, i }) => {
    const n = Object.keys(f.resolutions).length, un = unresolvedCount(f);
    const sub = f.status === "rejected" ? "已拒绝 · 已还原冲突标记"
      : f.status === "skipped" ? "已跳过 · 留待人工"
      : f.status === "accepted" ? "已接受"
      : un ? `${un} 处待解决` : (n ? "全部已解决 · 待确认" : "无冲突 · 待确认");
    const doneCls = f.status !== "pending" ? "done" : "";
    const tick = f.status !== "pending" ? `<span class="tick">✓</span>` : "";
    return `<div class="file-item ${i === state.index ? "active" : ""} ${doneCls}" data-act="go-file" data-file="${i}">
      <span class="dot ${f.status}"></span>
      <span style="min-width:0"><span class="name">${esc(f.path)}${tick}</span><br><span class="sub">${sub}</span></span>
    </div>`;
  };

  fitSidebarWidth();
  $("filelist").innerHTML = `
    <div class="grp todo">待解决 <span class="cnt">${todo.length}</span></div>
    ${todo.length ? todo.map(item).join("") : `<div style="padding:4px 8px;color:#9aa1ab;font-size:11.5px">没有待解决的冲突</div>`}
    <div class="grp">已解决 <span class="cnt">${done.length}</span></div>
    ${done.map(item).join("")}
  `;
}

/* =====================================================================
   底栏
   ===================================================================== */

export function renderActions() {
  const fab = $("fab");
  if (!fab) return;
  if (state.index >= state.files.length) { fab.style.display = "none"; return; }
  fab.style.display = "";

  const cur = currentFile();
  if (cur.manual) {
    fab.innerHTML = `
      <button class="danger" data-act="reject-file">拒绝，保留冲突</button>
      <button data-act="skip-file">跳过</button>
      <div class="hint">该文件无法三栏合并<br>请用页面上方选择整文件采用哪一侧</div>`;
    return;
  }

  const un = unresolvedCount(cur);
  fab.innerHTML = `
    <button class="primary" data-act="accept-file" ${un ? "disabled" : ""}>${un ? `还有 ${un} 处冲突未解决` : "接受这个文件 →"}</button>
    <button class="danger" data-act="reject-file">还原冲突标记</button>
    <button data-act="skip-file">跳过这个文件</button>
    <button data-act="accept-all">全部接受</button>
    <div class="hint"><kbd>Enter</kbd> 接受 · <kbd>R</kbd> 还原 · <kbd>S</kbd> 跳过<br>
      <kbd>n</kbd>/<kbd>p</kbd> 跳未解决 · <kbd>1</kbd>/<kbd>2</kbd> 选边</div>`;
}

export function renderProgress() {
  const done = state.files.filter(f => f.status !== "pending").length;
  const un = state.files.reduce((a, f) => a + unresolvedCount(f), 0);
  $("progress").textContent = `文件 ${Math.min(state.index + 1, state.files.length)}/${state.files.length} · 已处理 ${done}/${state.files.length}` +
    (un ? ` · 待解决 ${un}` : " · 冲突已全部解决");
  const barDone = $("barDone"), barTodo = $("barTodo");
  const total = state.files.length || 1;
  if (barDone) barDone.style.width = (done / total * 100) + "%";
  if (barTodo) barTodo.style.width = (un ? 30 : 0) + "%";
}

export function render() {
  const sameFile = state._lastIndex === state.index;
  const anchor = sameFile ? captureScroll() : null;
  try {
    renderSidebar(); renderToolbar(); renderAIBar(); renderPanes(); renderActions(); renderProgress();
    if (anchor) restoreScroll(anchor);
    state._lastIndex = state.index;
  } catch (err) {
    // 渲染异常时不要留白：把错误和当前文件信息显示出来
    const f = state.files[state.index];
    showFatal(err, `render 文件 ${state.index + 1}/${state.files.length} ${f ? f.path : "?"}`);
  }
}

/* =====================================================================
   决策
   ===================================================================== */

export function celebrate(kind, path) {
  const el = document.createElement("div");
  el.className = "celebrate " + kind;
  const icon = kind === "accepted" ? "✓" : kind === "rejected" ? "✕" : "⤼";
  const label = kind === "accepted" ? "已接受" : kind === "rejected" ? "已还原冲突标记" : "已跳过";
  el.innerHTML = `<span class="ic">${icon}</span><span>${label} · ${path}</span>`;
  document.body.appendChild(el);
  setTimeout(() => el.remove(), 1500);
}

export function renderConflictState(f) {
  const lines = [];
  (f.segs || []).forEach(seg => {
    if (seg.kind === "ctx") { const base = f.base || []; for (let k = seg.s; k < seg.e; k++) lines.push(base[k] ?? ""); return; }
    lines.push(`<<<<<<< ours (${SESSION.ours})`);
    (seg.oursLines || []).forEach(l => lines.push(l));
    lines.push("=======");
    (seg.theirsLines || []).forEach(l => lines.push(l));
    lines.push(`>>>>>>> theirs (${SESSION.theirs})`);
  });
  const html = lines.map(l =>
    l.startsWith("<<<<<<<") || l.startsWith(">>>>>>>") ? `<span class="mk">${esc(l)}</span>`
    : l.startsWith("=======") ? `<span class="mk eq">${esc(l)}</span>` : esc(l)).join("\n");
  return `<div class="notice"><span>该文件已复位为冲突状态，未做任何改动。</span>
      <button data-act="reopen" style="margin-left:auto">重新处理</button></div>
    <div class="conflict-view"><pre>${html}</pre></div>`;
}

export function renderSummary() {
  const rows = state.files.map(f => {
    const label = { accepted: "已接受", rejected: "已拒绝", skipped: "已跳过" }[f.status] || "未处理";
    return `<div class="srow"><div class="p">${esc(f.path)}</div>
      <div class="st ${f.status}">${label}</div>
      <div class="cmds">${f.status === "accepted" ? "将写入合并结果" : "保持冲突状态"}</div></div>`;
  }).join("");
  const left = state.files.filter(f => f.status !== "accepted").length;
  return `<div class="summary"><h2>处理完成</h2>
    <div class="sub">真实实现里，这里接着跑验证（如 go build ./...），通过后才提交合并并推送目标分支。</div>
    ${rows}
    <div class="notice ${left ? "" : "info"}" style="margin:14px 0 0">
      ${left ? `有 ${left} 个文件未接受：真实实现会把它们保持冲突状态并退出，已接受的文件不会被回滚。`
             : "全部接受：真实实现会继续跑验证命令，通过后才 commit 并推送目标分支。"}
    </div>
    <div class="actions">
      <button class="primary" data-act="finish" data-ok="true">完成</button>
      <button class="danger" data-act="finish" data-ok="false">回滚整次合并</button>
      <button data-act="reset-all">重来一遍</button>
    </div></div>`;
}
