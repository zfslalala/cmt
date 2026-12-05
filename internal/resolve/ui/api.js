// qg resolve UI · api.js
import { toast } from "./dom.js";
import { AI, SESSION, conflictSeg, state, toPageFile, unresolvedCount } from "./state.js";
import { focusFirstConflict, render, renderAIBar, renderToolbar } from "./render.js";

let aiPollTimer = null;

export async function api(path, options) {
  const res = await fetch(path, Object.assign({
    headers: { "Content-Type": "application/json", "X-QG-Token": new URLSearchParams(location.search).get("t") || "" }
  }, options || {}));
  const data = await res.json().catch(() => ({}));
  if (!res.ok || data.ok === false) throw new Error(data.message || data.reason || ("HTTP " + res.status));
  return data;
}

/** 打开页面/切文件后，把第一个未解决的冲突滚进视野并选中 */

export async function loadState() {
  const data = await api("/api/state");
  SESSION.repo = data.repo || "";
  SESSION.ours = data.oursBranch || "ours";
  SESSION.theirs = data.theirsBranch || "theirs";
  SESSION.model = data.model || "";
  SESSION.dirLabel = data.dirLabel || "";
  SESSION.aiState = data.aiState || "";
  SESSION.aiApplied = data.aiApplied || 0;
  SESSION.aiConflicts = data.aiConflicts || 0;
  SESSION.aiElapsedMs = data.aiElapsedMs || 0;
  SESSION.aiModel = data.aiModel || "";
  SESSION.aiFailed = data.aiFailed || "";
  const to = document.getElementById("tagOurs"), tt = document.getElementById("tagTheirs");
  if (to) to.textContent = "ours · " + SESSION.ours;
  if (tt) tt.textContent = "theirs · " + SESSION.theirs;
  state.files = (data.files || []).map(toPageFile);
  state.index = 0;
  state.activeSeg = null;
  state._lastIndex = -1;
  render();
  focusFirstConflict();
}

state.files = [];

/* =====================================================================
   工具
   ===================================================================== */


export async function runAI() {
  if (AI.running) return;
  const pending = state.files.filter(f => f.status === "pending" && unresolvedCount(f) > 0).length;
  if (!pending) { toast("没有待解决的冲突了"); return; }

  AI.running = true; AI.error = null; AI.result = null;
  renderToolbar(); renderAIBar();

  const t0 = Date.now();
  const tick = setInterval(() => {
    const el = document.querySelector(".aibar .sec");
    if (el) el.textContent = ((Date.now() - t0) / 1000).toFixed(0) + "s";
  }, 500);

  try {
    const data = await api("/api/resolve", { method: "POST", body: "{}" });
    AI.result = {
      model: data.model, files: data.files, conflicts: data.conflicts,
      ms: data.elapsedMs, applied: data.applied, abstained: Math.max(0, data.conflicts - data.applied), calls: 1
    };
    toast(data.applied
      ? `AI 已合并 ${data.applied} 处冲突（1 次请求，${(data.elapsedMs / 1000).toFixed(1)}s）`
      : "AI 没有给出可用结果，请手动选边");
    await loadState();
  } catch (err) {
    AI.error = String(err.message || err);
  } finally {
    clearInterval(tick);
    AI.running = false;
    render();
  }
}

export function startAIPoll() {
  if (aiPollTimer) return;
  aiPollTimer = setInterval(async () => {
    let data;
    try {
      data = await api("/api/state");
    } catch (_) {
      return;
    }
    let changed = false;
    (data.files || []).forEach((sf, fi) => {
      const lf = state.files[fi];
      if (!lf) return;
      Object.entries(sf.resolutions || {}).forEach(([ci, r]) => {
        const local = lf.resolutions[ci];
        if (!local) return;
        if (local.origin === "unresolved" && r && r.origin && r.origin !== "unresolved") {
          lf.resolutions[ci] = { lines: r.lines || [], origin: r.origin };
          changed = true;
        }
      });
    });
    SESSION.aiState = data.aiState || "";
    SESSION.aiApplied = data.aiApplied || 0;
    SESSION.aiConflicts = data.aiConflicts || 0;
    SESSION.aiElapsedMs = data.aiElapsedMs || 0;
    SESSION.aiModel = data.aiModel || SESSION.model;
    SESSION.aiFailed = data.aiFailed || "";
    if (changed) render();
    renderAIBar();
    if (SESSION.aiState !== "running") {
      clearInterval(aiPollTimer);
      aiPollTimer = null;
      if (changed) toast(`AI 已合并 ${SESSION.aiApplied} 处冲突，可继续确认`);
    }
  }, 1000);
}


/* ---------------- 撤销 / 重做 ---------------- */
