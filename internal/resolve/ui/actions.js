// qg resolve UI · actions.js
import { $, esc, toast } from "./dom.js";
import { AI, SESSION, clone, conflictSeg, currentFile, markerLines, state, unresolvedCount } from "./state.js";
import { celebrate, render, renderActions, renderToolbar } from "./render.js";
import { api, loadState, runAI, startAIPoll } from "./api.js";

export const undoStack = [], redoStack = [];

export const MAX_UNDO = 120;

export function snapshot(label) {
  undoStack.push({
    label,
    data: clone({ files: state.files, index: state.index, activeSeg: state.activeSeg }),
  });
  if (undoStack.length > MAX_UNDO) undoStack.shift();
  redoStack.length = 0;
  state._editSession = null;
}

export function applySnapshot(data) {
  state.files = clone(data.files);
  state.index = data.index;
  state.activeSeg = data.activeSeg;
  state._editSession = null;
  render();
}

export function undo() {
  if (!undoStack.length) { toast("没有可撤销的操作"); return; }
  const entry = undoStack.pop();
  redoStack.push({ label: entry.label, data: clone({ files: state.files, index: state.index, activeSeg: state.activeSeg }) });
  applySnapshot(entry.data);
  toast(`已撤销：${entry.label} · Cmd/Ctrl+Shift+Z 重做`);
}

export function redo() {
  if (!redoStack.length) { toast("没有可重做的操作"); return; }
  const entry = redoStack.pop();
  undoStack.push({ label: entry.label, data: clone({ files: state.files, index: state.index, activeSeg: state.activeSeg }) });
  applySnapshot(entry.data);
  toast(`已重做：${entry.label}`);
}

export function toggleFloat(force) {
  const el = $("float");
  if (!el) return;
  const open = force === undefined ? !el.classList.contains("open") : force;
  el.classList.toggle("open", open);
}

/* 悬浮窗拖拽：按住标题栏移动，位置记在 state.floatPos */

export function initFloatDrag() {
  const el = $("float"), head = $("floatHead");
  let dragging = false, sx = 0, sy = 0, ox = 0, oy = 0;
  head.addEventListener("pointerdown", e => {
    // 点在按钮（关闭/其它控件）上时不要启动拖拽，也不要抢指针，
    // 否则 setPointerCapture 会把随后的事件重定向到标题栏，按钮的点击就丢了。
    if (e.target.closest("button")) return;
    dragging = true;
    sx = e.clientX; sy = e.clientY;
    const r = el.getBoundingClientRect();
    ox = r.left; oy = r.top;
    el.style.bottom = "auto";
    el.style.top = r.top + "px";
    try { head.setPointerCapture(e.pointerId); } catch (_) {}
    el.style.transition = "none";
  });
  head.addEventListener("pointermove", e => {
    if (!dragging) return;
    const x = Math.min(Math.max(0, ox + (e.clientX - sx)), innerWidth - el.offsetWidth - 4);
    const y = Math.min(Math.max(0, oy + (e.clientY - sy)), innerHeight - 60);
    el.style.left = x + "px";
    el.style.top = y + "px";
    el.style.bottom = "auto";
  });
  const endDrag = e => {
    dragging = false;
    try { head.releasePointerCapture(e.pointerId); } catch (_) {}
    el.style.transition = "";
  };
  head.addEventListener("pointerup", endDrag);
  head.addEventListener("pointercancel", endDrag);
}

/* =====================================================================
   分段行数 / 行内容
   ===================================================================== */

export function goFile(i) { state.index = i; state.activeSeg = null; render(); }

export function pickSeg(idx) {
  state.activeSeg = idx;
  document.querySelectorAll(".region.active").forEach(r => r.classList.remove("active"));
  const el = document.querySelector(`.region[data-seg="${idx}"]`);
  if (el) el.classList.add("active");
  renderToolbar();
}

export function resolve(ci, how) {
  const f = currentFile();
  const seg = conflictSeg(f, ci);
  if (!seg) return;
  const label = { ours: "选左边", theirs: "选右边", both: "两边都要", clear: "取消决策", ai: "重新 AI" }[how] || how;
  snapshot(`冲突 ${ci + 1} · ${label}`);
  if (how === "ours") f.resolutions[ci] = { lines: seg.oursLines.slice(), origin: "ours" };
  else if (how === "theirs") f.resolutions[ci] = { lines: seg.theirsLines.slice(), origin: "theirs" };
  else if (how === "both") f.resolutions[ci] = { lines: seg.oursLines.concat(seg.theirsLines), origin: "manual" };
  else if (how === "clear") f.resolutions[ci] = { lines: markerLines(seg), origin: "unresolved" };
  else {
    const preset = (f.ai && f.ai[ci]) ? f.ai[ci] : null;
    f.resolutions[ci] = { lines: (preset || seg.oursLines).slice(), origin: preset ? "ai" : "ours" };
  }
  state.activeSeg = f.segs.indexOf(seg);
  render();
}

export function resolveSide(regionIdx, side) {
  const f = currentFile();
  const seg = f.segs[regionIdx];
  snapshot(`差异块 ${regionIdx + 1} → ${side}`);
  f.overrides[regionIdx] = { lines: (side === "ours" ? seg.oursLines : seg.theirsLines).slice(), origin: side };
  render();
}

export function clearOverride(regionIdx) {
  snapshot("恢复 AI 合并");
  delete currentFile().overrides[regionIdx];
  render();
}

export function bulk(how) {
  const f = currentFile();
  snapshot(`全部冲突 → ${how}`);
  Object.keys(f.resolutions).forEach(ci => {
    const seg = conflictSeg(f, ci);
    if (!seg) return;
    f.resolutions[ci] = how === "ours"
      ? { lines: seg.oursLines.slice(), origin: "ours" }
      : { lines: seg.theirsLines.slice(), origin: "theirs" };
  });
  render();
}

// 超过这个行数不再展开全文：整篇渲染 + 布局会让主线程阻塞很久。
const maxExpandRows = 1_000_000;

export function toggleFold() {
  if (state.foldContext) {
    const f = currentFile();
    const rows = f ? Math.max(f.ours.length, f.theirs.length, f.base.length) : 0;
    if (rows > maxExpandRows) {
      toast(`文件较大（${rows} 行），保持折叠视图；冲突块仍完整显示`);
      return;
    }
  }
  state.foldContext = !state.foldContext;
  render();
  // 折叠/展开后原来的锚点可能消失，直接把当前差异块留在视口中间
  const el = document.querySelector(`.region[data-seg="${state.activeSeg}"]`);
  if (el) el.scrollIntoView({ block: "center" });
}

export function toggleWrap() { state.wrap = !state.wrap; document.body.classList.toggle("wrap", state.wrap); render(); }

/** 跳到指定块（右侧色轨点击） */

export function jumpSeg(segIdx) {
  state.activeSeg = segIdx;
  render();
  const el = document.querySelector(`.region[data-seg="${segIdx}"]`);
  if (el) el.scrollIntoView({ block: "center", behavior: "smooth" });
}

/** 只在"还没决定"的冲突之间跳；没有就退回普通跳转 */

export function navUnresolved(step) {
  const f = currentFile();
  const pending = f.segs
    .map((seg, i) => ({ seg, i }))
    .filter(x => x.seg.kind === "conflict" && f.resolutions[x.seg.conflictIndex].origin === "unresolved");
  if (!pending.length) { toast("没有待解决的冲突了"); return; }
  let pos = pending.findIndex(x => x.i === state.activeSeg);
  const next = pending[(pos === -1 ? (step > 0 ? 0 : pending.length - 1) : (pos + step + pending.length) % pending.length)];
  state.activeSeg = next.i;
  render();
  const el = document.querySelector(`.region[data-seg="${next.i}"]`);
  if (el) el.scrollIntoView({ block: "center", behavior: "smooth" });
}

export function navSeg(step) {
  const f = currentFile();
  const actionable = f.segs.map((seg, i) => i).filter(i => f.segs[i].kind !== "ctx");
  if (!actionable.length) return;
  let pos = actionable.indexOf(state.activeSeg);
  if (pos === -1) pos = 0;
  state.activeSeg = actionable[(pos + step + actionable.length) % actionable.length];
  render();
  const el = document.querySelector(`.region[data-seg="${state.activeSeg}"]`);
  if (el) el.scrollIntoView({ block: "center", behavior: "smooth" });
}

/* =====================================================================
   整文件
   ===================================================================== */

export async function acceptFile() {
  const f = currentFile();
  const un = unresolvedCount(f);
  if (un) { toast(`还有 ${un} 处冲突未解决，先决定「要左边 / 要右边 / 两边都要」`); return; }
  snapshot(`接受 ${f.path}`);
  try {
    await api("/api/decision", { method: "POST", body: JSON.stringify({
      path: f.path, status: "accepted", resolutions: exportResolutions(f)
    }) });
  } catch (err) {
    toast("写入失败：" + String(err.message || err));
    return;
  }
  f.status = "accepted";
  celebrate("accepted", f.path);
  advance();
}
/** 二进制/超大文件：整份采用某一侧 */

export async function decideManual(side) {
  const f = currentFile();
  snapshot(`整文件采用 ${side} · ${f.path}`);
  try {
    await api("/api/decision", { method: "POST", body: JSON.stringify({
      path: f.path, status: "accepted", resolutions: { "0": { lines: [], origin: side } }
    }) });
  } catch (err) {
    toast("写入失败：" + String(err.message || err));
    return;
  }
  f.status = "accepted";
  celebrate("accepted", f.path);
  advance();
}

export async function rejectFile() {
  const f = currentFile();
  snapshot(`拒绝 ${f.path}`);
  try {
    await api("/api/decision", { method: "POST", body: JSON.stringify({
      path: f.path, status: "rejected", resolutions: {}
    }) });
  } catch (err) {
    toast("还原失败：" + String(err.message || err));
    return;
  }
  f.status = "rejected";
  celebrate("rejected", f.path);
  advance();
}

/** 把该文件每个冲突块的当前内容回传，服务端按它落盘 */

export function exportResolutions(f) {
  const out = {};
  Object.keys(f.resolutions).forEach(ci => {
    const r = f.resolutions[ci];
    if (!r || !Array.isArray(r.lines) || !r.lines.length) return;
    out[ci] = { lines: r.lines, origin: r.origin || "manual" };
  });
  return out;
}

export function skipFile() {
  const f = currentFile();
  snapshot(`跳过 ${f.path}`);
  f.status = "skipped";
  celebrate("skipped", f.path);
  advance();
}

export function advance() {
  const next = state.files.findIndex(f => f.status === "pending");
  state.index = next === -1 ? state.files.length : next;
  state.activeSeg = null;
  render();
  // 全部接受后进入收尾（写盘提示 → 自动关闭）
  if (state.index >= state.files.length && allAccepted()) showDone();
  const panes = $("panes");
  panes.classList.remove("advance");
  void panes.offsetWidth;
  panes.classList.add("advance");
  setTimeout(() => panes.classList.remove("advance"), 260);
  const p = $("progress");
  p.classList.remove("pulse");
  void p.offsetWidth;
  p.classList.add("pulse");
  setTimeout(() => p.classList.remove("pulse"), 360);
}

/** 完成一个文件时的大号反馈：✓/✕/⤼ 卡片 */

export function acceptAll() {
  snapshot("全部接受");
  state.files.forEach(f => {
    if (f.status !== "pending") return;
    Object.keys(f.resolutions).forEach(ci => {
      const r = f.resolutions[ci];
      if (r.origin !== "unresolved") return;
      const seg = conflictSeg(f, ci);
      const preset = (f.ai && f.ai[ci]) ? f.ai[ci] : null;
      f.resolutions[ci] = { lines: (preset || seg.oursLines).slice(), origin: preset ? "ai" : "ours" };
    });
    f.status = "accepted";
  });
  state.index = state.files.length;
  render();
}

/* =====================================================================
   拒绝后：还原成冲突标记
   ===================================================================== */

export function reopenFile() {
  snapshot(`重新处理 ${currentFile().path}`);
  currentFile().status = "pending";
  render();
}

/* =====================================================================
   汇总
   ===================================================================== */

export function finish(ok) {
  if (!ok) { toast("请在终端里执行 git merge --abort 回滚"); return; }
  const left = state.files.filter(f => f.status !== "accepted").length;
  if (left) { toast(`还有 ${left} 个文件未接受，先处理完`); return; }
  showDone();
}

/* ---------------- 收尾：全部接受 → 写盘 → 关闭 ---------------- */

export const doneTimers = [];

export function clearDoneTimers() { doneTimers.splice(0).forEach(clearTimeout); doneTimers.forEach(clearInterval); }

export function allAccepted() {
  return state.files.length > 0 && state.files.every(f => f.status === "accepted");
}

export function showDone() {
  if (document.getElementById("done")) return;
  clearDoneTimers();

  const rows = state.files.map(f => `
    <div class="done-row" data-path="${esc(f.path)}">
      <span class="nm">${esc(f.path)}</span>
      <span class="st">等待写入…</span>
    </div>`).join("");

  const wrap = document.createElement("div");
  wrap.className = "done";
  wrap.id = "done";
  wrap.innerHTML = `
    <div class="done-card glass">
      <div class="done-check">✓</div>
      <h1>冲突都解决了</h1>
      <div class="sub">${state.files.length} 个文件已写入合并结果并暂存（git add）</div>
      <div class="done-rows">${rows}</div>
      <div class="done-note">
        已写入文件并 <b>git add</b>。<br>
        <b>没有 commit、没有 push，也没有编译/测试</b> —— 剩下的交给你：
        <div style="margin-top:6px;font-family:var(--mono);font-size:11.5px;color:#374151">
          git status            # 确认哪些文件已解决<br>
          git diff --cached     # 过一眼合并结果<br>
          git commit            # 沿用 MERGE_MSG<br>
          git push origin test  # 推目标分支
        </div>
      </div>
      <div class="done-actions">
        <button class="primary" data-act="close-now">立即关闭</button>
        <button data-act="stay-here">留在这个页面</button>
      </div>
      <div class="countdown" id="countdownText">正在写入合并结果…</div>
      <div class="done-hint" id="closeHint"></div>
    </div>`;
  document.body.appendChild(wrap);

  // 逐行“写入”动画（模拟）
  const nodes = [...wrap.querySelectorAll(".done-row")];
  let i = 0;
  const step = () => {
    if (i >= nodes.length) { startCountdown(3); return; }
    nodes[i].classList.add("writing");
    nodes[i].querySelector(".st").textContent = "写入中…";
    doneTimers.push(setTimeout(() => {
      nodes[i].classList.remove("writing");
      nodes[i].classList.add("written");
      nodes[i].querySelector(".st").textContent = "✓ 已写入";
      i++;
      step();
    }, 220));
  };
  step();
}

export function startCountdown(sec) {
  let n = sec;
  const el = () => document.getElementById("countdownText");
  const paint = () => { const t = el(); if (t) t.textContent = `页面将在 ${n} 秒后自动关闭…`; };
  paint();
  const timer = setInterval(() => {
    n--;
    if (n <= 0) {
      clearInterval(timer);
      if (el()) el().textContent = "正在关闭…";
      attemptClose();
      return;
    }
    paint();
  }, 1000);
  doneTimers.push(timer);
}

export function attemptClose() {
  try { window.close(); } catch (_) {}
  doneTimers.push(setTimeout(() => {
    if (window.closed) return;
    // 浏览器只允许脚本关闭“由脚本打开的”标签页，所以这里通常会失败：
    // 退化成“结束页”，让人一眼知道不用再管这个页面。
    showClosedScreen();
  }, 450));
}

/** 关不掉时的结束页：清空界面，只留一句“可以关了” */

export function showClosedScreen() {
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);
  document.body.innerHTML = `
    <div style="position:fixed;inset:0;display:grid;place-items:center;background:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC',sans-serif;text-align:center;color:#1c2128">
      <div>
        <div style="width:56px;height:56px;border-radius:50%;background:#16a34a;color:#fff;display:grid;place-items:center;font-size:26px;margin:0 auto 16px;box-shadow:0 10px 24px rgba(22,163,74,.3)">✓</div>
        <div style="font-size:17px;font-weight:600;margin-bottom:6px">冲突都解决了，合并结果已写入</div>
        <div style="color:#6b7280;font-size:12.5px;line-height:1.8">
          浏览器不允许脚本关闭这个标签页。<br>
          请按 <kbd style="font-family:ui-monospace,monospace;border:1px solid #e1e4e8;border-bottom-width:2px;border-radius:4px;padding:1px 5px;background:#fff">${mac ? "⌘W" : "Ctrl+W"}</kbd> 关闭，或直接切走。
        </div>
      </div>
    </div>`;
}

export function closeNow() {
  api("/api/finish", { method: "POST", body: "{}" }).catch(() => {});
  attemptClose();
}

export function stayHere() {
  clearDoneTimers();
  const t = document.getElementById("countdownText");
  if (t) t.textContent = "已取消自动关闭，处理完后可手动关闭页面。";
}

export function resetAll() {
  clearDoneTimers();
  const d = document.getElementById("done");
  if (d) d.remove();
  undoStack.length = 0; redoStack.length = 0;
  loadState().then(() => { if (SESSION.model) runAI(); });
}


/* =====================================================================
   键盘
   ===================================================================== */
