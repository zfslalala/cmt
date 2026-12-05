#!/usr/bin/env bash
# 造一个可反复重建的合并冲突场景，用来体验 qg resolve / qg gmt --resolve。
#
# 用法：scripts/demo-conflict.sh [目标目录]
# 默认生成到 ~/Documents/my_project/_demo/qg-resolve-demo
#
# 场景包含 4 个冲突文件，覆盖不同语言与文件类型：
#   app/main.go         Go
#   web/app.js          JavaScript
#   docs/guide.md       中文 Markdown
#   package-lock.json   锁文件（同样会送模型）
set -euo pipefail

# 先算好脚本所在仓库（后面会 cd 到演示目录，相对路径会失效）
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CMT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

FORCE=0
TARGET=""
for arg in "$@"; do
  case "$arg" in
    --force) FORCE=1 ;;
    -*) echo "未知参数：$arg"; exit 1 ;;
    *) TARGET="$arg" ;;
  esac
done
TARGET="${TARGET:-$HOME/Documents/my_project/_demo/qg-resolve-demo}"

if [ -e "$TARGET" ]; then
  if [ "$FORCE" -ne 1 ]; then
    echo "目录已存在：$TARGET"
    echo "确认要重建就加 --force 重跑，或先手动删除。"
    exit 1
  fi
  rm -rf "$TARGET"
fi

mkdir -p "$(dirname "$TARGET")"
mkdir -p "$TARGET"
cd "$TARGET"

git init -q --bare origin.git
git clone -q origin.git repo 2>/dev/null
cd repo
git config user.email "demo@example.com"
git config user.name "qg demo"
git checkout -q -b main
mkdir -p app web docs

# ---------- 基线 ----------
cat > app/main.go <<'EOF'
package main

import "fmt"

func main() {
	fmt.Println(greeting("world"))
}

func greeting(name string) string {
	return "hello, " + name
}
EOF

cat > web/app.js <<'EOF'
export function render(items) {
  return items.map((it) => `<li>${it}</li>`).join("");
}

export function title() {
  return "Demo App";
}
EOF

cat > docs/guide.md <<'EOF'
# 使用说明

## 安装

先安装依赖，再运行。

## 运行

`npm start` 启动。
EOF

cat > package-lock.json <<'EOF'
{
  "name": "demo",
  "version": "1.0.0",
  "lockfileVersion": 3,
  "packages": {
    "node_modules/left-pad": { "version": "1.3.0" }
  }
}
EOF

git add .
git commit -qm "chore: baseline"

# ---------- 目标分支 test：按"测试环境"的口径改 ----------
git checkout -q -b test
cat > app/main.go <<'EOF'
package main

import "fmt"

func main() {
	fmt.Println(greeting("test"))
}

// greeting 在测试环境里带上环境前缀，方便定位日志。
func greeting(name string) string {
	return "[test] hello, " + name
}
EOF

cat > web/app.js <<'EOF'
export function render(items) {
  return items.map((it) => `<li data-env="test">${it}</li>`).join("");
}

export function title() {
  return "Demo App (test)";
}
EOF

cat > docs/guide.md <<'EOF'
# 使用说明（测试环境）

## 安装

先安装依赖，再运行；测试环境用 `npm ci` 保证锁文件一致。

## 运行

`npm run start:test` 启动测试环境。
EOF

cat > package-lock.json <<'EOF'
{
  "name": "demo",
  "version": "1.0.1",
  "lockfileVersion": 3,
  "packages": {
    "node_modules/left-pad": { "version": "1.3.1" }
  }
}
EOF

git add .
git commit -qm "test: 测试环境口径"
git push -q -u origin test

# ---------- 源分支 main：按"主线"的口径改同一批文件 ----------
git checkout -q main
cat > app/main.go <<'EOF'
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println(greeting(os.Args[1:]))
}

// greeting 支持多个名字，主线的产线日志不带环境前缀。
func greeting(names []string) string {
	out := "hello"
	for _, n := range names {
		out += ", " + n
	}
	return out
}
EOF

cat > web/app.js <<'EOF'
export function render(items) {
  return items.map((it, i) => `<li id="row-${i}">${it}</li>`).join("");
}

export function title() {
  return "Demo App";
}

export function footer() {
  return `共 ${arguments.length} 项`;
}
EOF

cat > docs/guide.md <<'EOF'
# 使用说明

## 安装

推荐用 `npm ci` 安装，避免锁文件漂移。

## 运行

`npm start` 启动；生产环境请设置 `NODE_ENV=production`。

## 常见问题

- 端口被占用：改 `PORT` 环境变量。
EOF

cat > package-lock.json <<'EOF'
{
  "name": "demo",
  "version": "1.1.0",
  "lockfileVersion": 3,
  "packages": {
    "node_modules/left-pad": { "version": "1.3.2" }
  }
}
EOF

git add .
git commit -qm "feat: 主线口径"
git push -q origin main

cat > README.md <<'EOF'
# qg 合并冲突演示

用 `qg` 体验「冲突 → AI 合并 → 浏览器逐块确认」。

## 直接体验（推荐）

```bash
cd repo
git checkout main
qg gmt test --resolve
```

`qg gmt` 会把当前分支 `main` 合并进 `test` 并推送。因为两边的 4 个文件
（`app/main.go`、`web/app.js`、`docs/guide.md`、`package-lock.json`）
改的是同一批行，所以必然冲突。加 `--resolve` 后会：

1. 保留冲突现场，**一次请求**把这些冲突全发给模型；
2. 打开浏览器，三栏展示 ours / 合并结果 / theirs；
3. 你逐块确认（中缝 ⟵ ⟶ 或顶部按钮），每个文件「接受」= 写盘 + `git add`；
4. 全部接受后自动提交合并、推送 `test`、切回 `main`。

不想用 AI，只看界面手动选边：

```bash
git merge test        # 手动制造冲突
qg resolve --no-ai    # 打开三栏界面
```

## 对比：不带 --resolve

```bash
git checkout main
qg gmt test           # 冲突 → 回滚 → 打印手动处理步骤（历史行为）
```

## 重置场景

```bash
cd ..
rm -rf qg-resolve-demo
/path/to/cmt/scripts/demo-conflict.sh
```
EOF

git add README.md
git commit -qm "docs: 演示说明"

# ---------- 模型配置：指向本仓库（脚本所在仓库）的 qg.hjson ----------
# 演示仓库本身不该带密钥，所以只做符号链接，并写进 git exclude 保持工作区干净。
if [ -f "$CMT_ROOT/qg.hjson" ]; then
  ln -sf "$CMT_ROOT/qg.hjson" qg.hjson
  echo "qg.hjson" >> .git/info/exclude
  echo "已链接模型配置：$CMT_ROOT/qg.hjson"
else
  echo "⚠ 未找到 $CMT_ROOT/qg.hjson，界面将只能手动选边（qg resolve --no-ai）"
fi

echo
echo "场景已生成（演示仓库，不是本仓库）：$TARGET/repo"
echo
echo "⚠️  请在【演示仓库】里执行，别在当前仓库里跑："
echo "    cd \"$TARGET/repo\" && git checkout main && qg gmt test --resolve"
echo
echo "    （在 qg 自己的仓库里跑 qg gmt <别的分支> 通常不会冲突，只会有一次普通合并）"
