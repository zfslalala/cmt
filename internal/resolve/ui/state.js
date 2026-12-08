// qg resolve UI · state.js
export const state = { index: 0, files: [], foldContext: true, wrap: false, activeSeg: null, _lastIndex: -1 };

export function toPageFile(f) {
  return {
    path: f.path,
    lang: f.lang || "",
    manual: !!f.manual,
    reason: f.reason || "",
    base: f.base || [],
    ours: f.ours || [],
    theirs: f.theirs || [],
    segs: (f.segs || []).map(sg => ({
      kind: sg.kind,
      s: sg.s,
      e: sg.e,
      oursLines: sg.oursLines || [],
      theirsLines: sg.theirsLines || [],
      conflictIndex: sg.kind === "conflict" ? sg.conflictIndex : null
    })),
    resolutions: Object.fromEntries(Object.entries(f.resolutions || {}).map(([k, v]) => [k, {
      lines: (v && v.lines) || [],
      origin: (v && v.origin) || "unresolved"
    }])),
    overrides: {},
    status: f.status || "pending"
  };
}

export const SESSION = {
  repo: "", ours: "ours", theirs: "theirs", model: "", dirLabel: "",
  aiState: "", aiApplied: 0, aiConflicts: 0, aiElapsedMs: 0, aiModel: "", aiFailed: ""
};


export const AI = { running: false, result: null, error: null, health: null };

export function currentFile() { return state.files[state.index]; }

/* ---------------- AI：一次请求解完所有文件的全部冲突 ---------------- */


/** AI 在后台跑时每秒拉一次状态；结果回来只填"仍待决策"的冲突块 */

export const clone = v => (typeof structuredClone === "function" ? structuredClone(v) : JSON.parse(JSON.stringify(v)));

export function unresolvedCount(f) { return Object.values(f.resolutions || {}).filter(r => r.origin === "unresolved").length; }

export function mustResolve(f) { return f.status === "pending" && unresolvedCount(f) > 0; }

export function overrideOf(f, idx) { return (f.overrides && f.overrides[idx]) ? f.overrides[idx] : null; }

/** 未决策的冲突在中间栏显示成冲突标记本身（IDEA 的做法），一眼可见“AI 没合这里” */

export function markerLines(seg) {
  return ["<<<<<<< ours (" + SESSION.ours + ")", ...seg.oursLines, "=======", ...seg.theirsLines, ">>>>>>> theirs (" + SESSION.theirs + ")"];
}

export function segRows(f, seg, idx) {
  const r = seg.kind === "conflict" ? f.resolutions[seg.conflictIndex] : null;
  const ov = overrideOf(f, idx);
  let oursL, theirsL, resultL;
  if (seg.kind === "ctx") { oursL = f.base.slice(seg.s, seg.e); theirsL = oursL.slice(); resultL = oursL.slice(); }
  else if (seg.kind === "ours") { oursL = seg.oursLines; theirsL = f.base.slice(seg.s, seg.e); resultL = ov ? ov.lines.slice() : seg.oursLines.slice(); }
  else if (seg.kind === "theirs") { theirsL = seg.theirsLines; oursL = f.base.slice(seg.s, seg.e); resultL = ov ? ov.lines.slice() : seg.theirsLines.slice(); }
  else if (seg.kind === "both-equal") { oursL = seg.oursLines; theirsL = seg.theirsLines; resultL = ov ? ov.lines.slice() : seg.oursLines.slice(); }
  else {
    oursL = seg.oursLines; theirsL = seg.theirsLines;
    const resolved = r && Array.isArray(r.lines) && r.lines.length > 0 && r.origin !== "unresolved";
    resultL = resolved ? r.lines.slice() : [
      "<<<<<<< ours (" + SESSION.ours + ")",
      ...seg.oursLines,
      "=======",
      ...seg.theirsLines,
      ">>>>>>> theirs (" + SESSION.theirs + ")"
    ];
  }
  return { oursL, theirsL, resultL, rows: Math.max(oursL.length, theirsL.length, resultL.length) };
}

export function segLens(f, seg, idx) {
  const ov = overrideOf(f, idx);
  if (seg.kind === "ctx") { const n = seg.e - seg.s; return { o: n, t: n, r: n }; }
  if (seg.kind === "ours") return { o: seg.oursLines.length, t: seg.e - seg.s, r: ov ? ov.lines.length : seg.oursLines.length };
  if (seg.kind === "theirs") return { o: seg.e - seg.s, t: seg.theirsLines.length, r: ov ? ov.lines.length : seg.theirsLines.length };
  if (seg.kind === "both-equal") return { o: seg.oursLines.length, t: seg.theirsLines.length, r: ov ? ov.lines.length : seg.oursLines.length };
  return { o: seg.oursLines.length, t: seg.theirsLines.length, r: f.resolutions[seg.conflictIndex].lines.length };
}

export function regionClass(f, seg) {
  if (seg.kind === "conflict") return "conflict " + (f.resolutions[seg.conflictIndex].origin === "unresolved" ? "unresolved" : "resolved");
  if (seg.kind === "ours") return "auto-ours";
  if (seg.kind === "theirs") return "auto-theirs";
  if (seg.kind === "both-equal") return "auto-both";
  return "ctx";
}

/* =====================================================================
   单块渲染：8 列 + 中缝箭头
   ===================================================================== */
/**
 * 某一侧在这个分段里属于哪种改动（IDEA 的图例口径）：
 *   added    新增行（base 本来没有内容）
 *   modified 修改行
 *   deleted  删除行
 *   null     这一侧没动
 */

export function sideType(seg, side) {
  if (seg.kind === "ctx") return null;
  const oursChanged = seg.kind === "ours" || seg.kind === "conflict" || seg.kind === "both-equal";
  const theirsChanged = seg.kind === "theirs" || seg.kind === "conflict" || seg.kind === "both-equal";
  const changed = side === "ours" ? oursChanged : theirsChanged;
  if (!changed) return null;
  const baseLen = seg.e - seg.s;
  const lines = side === "ours" ? seg.oursLines : seg.theirsLines;
  if (baseLen === 0 && lines.length > 0) return "added";
  if (baseLen > 0 && lines.length === 0) return "deleted";
  return "modified";
}

export function buildPieces(f) {
  const pieces = [];
  (f.segs || []).forEach((seg, si) => {
    if (!state.foldContext || seg.kind !== "ctx" || (seg.e - seg.s) <= 6) { pieces.push({ ...seg, si }); return; }
    pieces.push({ ...seg, si, e: seg.s + 2 });
    pieces.push({ kind: "fold", n: seg.e - seg.s - 4, si });
    pieces.push({ ...seg, si, s: seg.e - 2 });
  });
  return pieces;
}

export function conflictSeg(f, ci) {
  const n = Number(ci);
  return f.segs.find(s => s.kind === "conflict" && s.conflictIndex === n);
}

export function buildBatch() {
  const batch = { files: [] };
  state.files.forEach((f, fi) => {
    if (f.status !== "pending") return;
    const conflicts = Object.keys(f.resolutions)
      .filter(ci => f.resolutions[ci].origin === "unresolved")
      .map(ci => {
        const seg = conflictSeg(f, Number(ci));
        return {
          id: `${fi}#${ci}`,
          base: f.base.slice(seg.s, seg.e),
          ours: seg.oursLines.slice(),
          theirs: seg.theirsLines.slice()
        };
      });
    if (conflicts.length) batch.files.push({ path: f.path, language: f.lang, conflicts });
  });
  return batch;
}

export function countBatch(batch) {
  return {
    files: batch.files.length,
    conflicts: batch.files.reduce((a, f) => a + f.conflicts.length, 0)
  };
}
