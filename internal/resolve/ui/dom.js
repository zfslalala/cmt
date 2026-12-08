// qg resolve UI · dom.js
export const $ = id => document.getElementById(id);

export const esc = s => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

export function toast(msg) {
  const t = $("toast");
  t.textContent = msg;
  t.classList.add("show");
  clearTimeout(t._h);
  t._h = setTimeout(() => t.classList.remove("show"), 2200);
}

/** 把渲染/运行期错误显示出来，避免页面空白无法排查。 */
export function showFatal(err, context) {
  const box = document.getElementById("fatal");
  const pre = document.getElementById("fatalText");
  if (!box || !pre) return;
  const detail = err && err.stack ? err.stack : String(err);
  pre.textContent = `[${context}] ${detail}\n\nURL: ${location.pathname}\nUA: ${navigator.userAgent}`;
  box.hidden = false;
}

export function hideFatal() {
  const box = document.getElementById("fatal");
  if (box) box.hidden = true;
}
