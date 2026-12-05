#!/usr/bin/env bash
# 在当前仓库里造两个冲突分支，用来体验 qg gmt -r / qg resolve。
#
#   demo/conflict-a   目标分支（内容口径 A）
#   demo/conflict-b   源分支（内容口径 B）
#
# 两个分支都从 main 切出、改同样的两行，合并必然冲突。
# 随时可重跑：先删旧分支再重建。
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
BASE="${1:-main}"

git checkout -q "$BASE"
git branch -D demo/conflict-a demo/conflict-b 2>/dev/null || true

mkdir -p demo

git checkout -q -b demo/conflict-a
cat > demo/conflict-sample.md <<'EOF'
# 演示文件：合并冲突

## 部署方式

- 环境：生产
- 实例数：2
- 回滚策略：手动

## 联系方式

- 负责人：运维组
EOF
cat > demo/conflict-config.json <<'EOF'
{
  "env": "prod",
  "replicas": 2,
  "retry": 0,
  "timeoutSeconds": 30
}
EOF
git add demo && git commit -qm "test: 冲突演示（目标分支口径）"

git checkout -q "$BASE"
git checkout -q -b demo/conflict-b
mkdir -p demo
cat > demo/conflict-sample.md <<'EOF'
# 演示文件：合并冲突

## 部署方式

- 环境：预发
- 实例数：4
- 回滚策略：自动回滚

## 联系方式

- 负责人：开发组
EOF
cat > demo/conflict-config.json <<'EOF'
{
  "env": "staging",
  "replicas": 4,
  "retry": 3,
  "timeoutSeconds": 60
}
EOF
git add demo && git commit -qm "test: 冲突演示（源分支口径）"

git checkout -q "$BASE"
echo "已创建：demo/conflict-a（目标） / demo/conflict-b（源），两处冲突"
echo
echo "体验完整 gmt 流程（会把 demo/conflict-a 推到 origin）："
echo "    git checkout demo/conflict-b && qg gmt demo/conflict-a -r"
echo
echo "不想推送，只试界面："
echo "    git checkout demo/conflict-a && git merge demo/conflict-b && qg resolve"
