#!/usr/bin/env bash
# 校验 internal/resolve/ui 的前端资源结构。
#
# 检查项：
#   1. 每个 ES 模块语法合法（node --check，按 module 解析）
#   2. import 的名字在目标模块里确实被 export
#   3. 模块依赖图没有环
#   4. 没有残留的内联事件（onclick / onpointerdown）
#   5. index.html 引用的入口脚本存在
#
# 用法：scripts/check-ui.sh   （在仓库根目录或任意目录执行均可）
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ui="$root/internal/resolve/ui"

if [ ! -d "$ui" ]; then
  echo "找不到界面目录: $ui" >&2
  exit 1
fi

if ! command -v node >/dev/null 2>&1; then
  echo "需要 node（仅用于前端资源校验）" >&2
  exit 1
fi

fail=0
note() { printf '%s\n' "$*"; }
bad()  { printf '❌ %s\n' "$*"; fail=1; }

# ---------- 1. 语法 ----------
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
for f in "$ui"/*.js; do
  base="$(basename "$f" .js)"
  cp "$f" "$tmp/$base.mjs"
  if ! node --check "$tmp/$base.mjs" 2>/dev/null; then
    bad "语法错误: $f"
  fi
done
note "✓ 语法检查完成"

# ---------- 2/3. import/export 一致性与环 ----------
node - "$ui" <<'NODE'
const fs = require("fs");
const path = require("path");
const dir = process.argv[2];
const files = fs.readdirSync(dir).filter(f => f.endsWith(".js"));
const exportsOf = {}, importsOf = {}, edges = {};
for (const f of files) {
  const txt = fs.readFileSync(path.join(dir, f), "utf8");
  exportsOf[f] = new Set();
  const re = /^export\s+(?:async\s+)?function\s+([A-Za-z_$][\w$]*)|^export\s+(?:const|let|var)\s+([A-Za-z_$][\w$]*)/gm;
  let m;
  while ((m = re.exec(txt))) exportsOf[f].add(m[1] || m[2]);
  importsOf[f] = [];
  const ire = /import\s*\{([^}]+)\}\s*from\s*"\.\/([\w]+)\.js"/g;
  while ((m = ire.exec(txt))) {
    importsOf[f].push([m[2] + ".js", m[1].split(",").map(s => s.trim()).filter(Boolean)]);
  }
  edges[f] = importsOf[f].map(([mod]) => mod);
}
let bad = false;
for (const [f, list] of Object.entries(importsOf)) {
  for (const [mod, names] of list) {
    if (!exportsOf[mod]) { console.log(`❌ ${f} 引用了不存在的模块 ${mod}`); bad = true; continue; }
    for (const n of names) {
      if (!exportsOf[mod].has(n)) { console.log(`❌ ${f} 从 ${mod} 导入 ${n}，但该模块没有导出`); bad = true; }
    }
  }
}
const visiting = new Set(), done = new Set();
function dfs(node, stack) {
  if (done.has(node)) return;
  if (visiting.has(node)) { console.log("❌ 模块循环依赖: " + stack.concat(node).join(" → ")); bad = true; return; }
  visiting.add(node);
  for (const nxt of edges[node] || []) dfs(nxt, stack.concat(node));
  visiting.delete(node);
  done.add(node);
}
for (const f of files) dfs(f, []);
if (!bad) console.log("✓ 模块导入导出一致、无循环依赖");
process.exit(bad ? 1 : 0);
NODE
[ $? -ne 0 ] && fail=1

# ---------- 4. 内联事件 ----------
if grep -rnE 'on(click|pointerdown|pointerup|input|change)=' "$ui"/*.js "$ui"/index.html >/dev/null 2>&1; then
  bad "发现内联事件处理器（应改成 data-act + 事件委托）"
  grep -rnE 'on(click|pointerdown|pointerup|input|change)=' "$ui"/*.js "$ui"/index.html | head -5
else
  note "✓ 无内联事件处理器"
fi

# ---------- 5. 入口脚本存在 ----------
if ! grep -q 'src="main.js"' "$ui"/index.html; then
  bad "index.html 没有引用 main.js"
fi
if [ ! -f "$ui/main.js" ]; then
  bad "缺少入口模块 main.js"
fi

if [ "$fail" -eq 0 ]; then
  note "全部检查通过"
fi
exit "$fail"
