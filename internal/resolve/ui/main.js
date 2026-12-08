// qg resolve UI · main.js（入口：事件绑定 + 启动）
import { $, hideFatal, showFatal, toast } from "./dom.js";
import { acceptAll, acceptFile, applySidebarState, bulk, clearOverride, closeNow, decideManual, finish, goFile, jumpSeg, navSeg, navUnresolved, pickSeg, redo, rejectFile, reopenFile, resetAll, resolve, resolveSide, skipFile, snapshot, stayHere, toggleFold, toggleSidebar, toggleWrap, undo } from "./actions.js";
import { SESSION, currentFile, state } from "./state.js";
import { renderActions, renderToolbar } from "./render.js";
import { loadState, runAI, startAIPoll } from "./api.js";

document.addEventListener("keydown", e => {
  const mod = e.metaKey || e.ctrlKey;
  if (mod && e.key.toLowerCase() === "z") {
    e.preventDefault();
    if (e.target.isContentEditable) e.target.blur();
    e.shiftKey ? redo() : undo();
    return;
  }
  if (mod && e.key.toLowerCase() === "y") { e.preventDefault(); redo(); return; }
  if (e.target.isContentEditable) { if (e.key === "Enter") { e.preventDefault(); e.target.blur(); } return; }
  if (state.index >= state.files.length) return;
  if (e.key === "Enter") { e.preventDefault(); acceptFile(); }
  else if (e.key.toLowerCase() === "r") rejectFile();
  else if (e.key.toLowerCase() === "s") skipFile();
  else if (e.key.toLowerCase() === "a") acceptAll();
  else if (e.key === "]") navSeg(1);
  else if (e.key === "[") navSeg(-1);
  else if (mod && !e.shiftKey && e.key.toLowerCase() === "b") { e.preventDefault(); toggleSidebar(); return; }
  else if (e.key.toLowerCase() === "n") navUnresolved(1);
  else if (e.key.toLowerCase() === "p") navUnresolved(-1);
  else if (e.key === "1" || e.key === "2") {
    const f = currentFile();
    if (f && state.activeSeg !== null) {
      const seg = f.segs[state.activeSeg];
      if (seg && seg.kind === "conflict") resolve(seg.conflictIndex, e.key === "1" ? "ours" : "theirs");
    }
  }
  else if (e.key === "ArrowRight") goFile(Math.min(state.index + 1, state.files.length - 1));
  else if (e.key === "ArrowLeft") goFile(Math.max(state.index - 1, 0));
});

/* =========================================================================
   事件委托：所有按钮用 data-act 标记，点击时统一分发。
   这样渲染函数不再拼接 onclick 字符串，新增按钮不用改事件绑定代码。
   ========================================================================= */

export const ACTIONS = {
  "resolve":        el => resolve(Number(el.dataset.ci), el.dataset.how),
  "resolve-side":   el => resolveSide(Number(el.dataset.seg), el.dataset.side),
  "clear-override": el => clearOverride(Number(el.dataset.seg)),
  "pick":           el => pickSeg(Number(el.dataset.seg)),
  "bulk":           el => bulk(el.dataset.side),
  "accept-file":    () => acceptFile(),
  "reject-file":    () => rejectFile(),
  "skip-file":      () => skipFile(),
  "accept-all":     () => acceptAll(),
  "decide-manual":  el => decideManual(el.dataset.side),
  "reopen":         () => reopenFile(),
  "go-file":        el => goFile(Number(el.dataset.file)),
  "nav":            el => navSeg(Number(el.dataset.step)),
  "nav-unresolved": el => navUnresolved(Number(el.dataset.step)),
  "jump":           el => jumpSeg(Number(el.dataset.seg)),
  "toggle-fold":    () => toggleFold(),
  "toggle-sidebar": () => toggleSidebar(),
  "reload-page": () => location.reload(),
  "dismiss-fatal": () => hideFatal(),
  "toggle-wrap":    () => toggleWrap(),
  "run-ai":         () => runAI(),
  "reset-all":      () => resetAll(),
  "finish":         el => finish(el.dataset.ok === "true"),
  "stay-here":      () => stayHere(),
  "close-now":      () => closeNow(),
};

document.addEventListener("click", e => {
  const el = e.target && e.target.closest ? e.target.closest("[data-act]") : null;
  if (!el) return;
  const fn = ACTIONS[el.dataset.act];
  if (!fn) return;
  // 阻止冒泡：避免点中缝按钮时又触发外层“选中区块”
  e.stopPropagation();
  fn(el);
});

/* 结果区编辑（事件委托，跨渲染存活） */
$("panes").addEventListener("input", e => {
  const cell = e.target && e.target.closest ? e.target.closest(".cell.result") : null;
  if (!cell) return;
  const region = cell.closest(".region[data-ci]");
  if (!region) return;
  const f = currentFile();
  const ci = Number(region.dataset.ci);
  const session = `${state.index}:${ci}`;
  if (state._editSession !== session) {
    state._editSession = session;
    snapshot(`手改 冲突 ${ci + 1}`);
  }
  const lines = [...region.querySelectorAll(".cell.result")].map(c => c.textContent);
  while (lines.length && lines[lines.length - 1] === "") lines.pop();
  f.resolutions[ci] = { lines, origin: "manual" };
  region.classList.remove("unresolved"); region.classList.add("resolved");
  renderToolbar();
  renderActions();
});

/* 代码区横向滚动：三栏共用 --hx，行号不参与平移 */
const hbar = document.getElementById("hscroll");
if (hbar) {
  hbar.addEventListener("scroll", () => {
    document.documentElement.style.setProperty("--hx", hbar.scrollLeft + "px");
  }, { passive: true });
}

// Shift+滚轮 / 触控板横向滑动，在代码区也走同一条横向滚动条
const paneArea = document.getElementById("panes");
if (paneArea && hbar) {
  paneArea.addEventListener("wheel", e => {
    if (hbar.hidden) return;
    const horizontal = Math.abs(e.deltaX) > Math.abs(e.deltaY);
    if (!e.shiftKey && !horizontal) return;
    e.preventDefault();
    hbar.scrollLeft += e.shiftKey ? e.deltaY : e.deltaX;
  }, { passive: false });
}

/* 全局错误兜底：任何渲染/运行期异常都显性展示 */
window.addEventListener("error", e => showFatal(e.error || e.message, "error"));
window.addEventListener("unhandledrejection", e => showFatal(e.reason, "promise"));

/* =====================================================================
   启动
   ===================================================================== */
try {
  state.sidebarCollapsed = localStorage.getItem("qg.sidebarCollapsed") === "1";
} catch (_) {}
applySidebarState();

loadState().then(() => {
  const pending = state.files.filter(f => f.status === "pending").length;
  if (!pending) return;
  if (!SESSION.model) { toast("未配置模型：请手动决定每处冲突（点中缝 ⟶ / ⟵）"); return; }
  if (SESSION.aiState === "running") startAIPoll();
}).catch(err => {
  document.body.innerHTML = '<div style="padding:40px;font-family:-apple-system,sans-serif">加载冲突现场失败：' + err.message + '</div>';
});
