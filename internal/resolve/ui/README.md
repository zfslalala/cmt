# qg resolve 界面

合并冲突的三栏解决界面。纯静态资源，通过 `go:embed ui` 打进 `qg` 二进制，
运行时由 `internal/resolve/server.go` 在 `127.0.0.1` 随机端口上提供，带一次性 token。

```
ui/
├── index.html   结构（~60 行静态骨架，内容全部由模块渲染）
├── app.css      样式（token → 基础 → 布局 → 组件 → 状态 → 动画）
├── dom.js       最小工具：$ / esc / toast
├── state.js     全局状态、三方分段计算、纯函数（buildBatch 等）
├── render.js    纯渲染（不依赖 actions，按钮只输出 data-act）
├── api.js       HTTP 调用、载入会话、AI 后台轮询
├── actions.js   决策与副作用（写盘请求、撤销栈、收尾）
├── main.js      入口：事件委托、键盘、拖拽、启动
└── README.md    本文件
```

依赖方向是单向的：`dom ← state ← render ← api ← actions ← main`；
**渲染层不允许 import actions**（按钮用 `data-act`，由 main 统一分发）。

## 数据契约（Go → 页面）

`GET /api/state`（需要 `X-QG-Token` 头）返回：

```jsonc
{
  "repo": "/abs/path", "oursBranch": "main", "theirsBranch": "feat",
  "model": "deepseek-v4.1-flash-high", "dirLabel": ".",
  // 后台 AI 状态：idle | running | done | failed
  "aiState": "done", "aiApplied": 5, "aiConflicts": 7,
  "aiElapsedMs": 20051, "aiModel": "...", "aiFailed": "",
  "files": [{
    "path": "app/main.go", "lang": "Go",
    "manual": false, "reason": "",            // 二进制/超大文件只能整份选边
    "base": ["..."], "ours": ["..."], "theirs": ["..."],   // 整份三方内容
    "segs": [{                                 // 三方分段（base 行号）
      "kind": "ctx|ours|theirs|both-equal|conflict",
      "s": 12, "e": 16,
      "oursLines": ["..."], "theirsLines": ["..."],
      "conflictIndex": 0                       // 仅 kind=conflict 出现，且 0 也会出现
    }],
    "resolutions": { "0": { "lines": ["..."], "origin": "ai|ours|theirs|manual|unresolved" } },
    "status": "pending|accepted|rejected"
  }]
}
```

决策接口：

- `POST /api/decision` `{path, status:"accepted"|"rejected", resolutions:{ci:{lines,origin}}}`
  → 接受 = 写盘 + `git add`；拒绝 = 还原冲突标记。返回 `{ok, done, files:[{path,status}]}`。
- `POST /api/resolve` → 手动重跑一次 AI（页面上「重新合并未决冲突」）。
- `POST /api/finish` → 页面要求结束会话。

## 样式约定

- 颜色/圆角/阴影统一在 `:root` 里定义，组件只引用变量，**不要写死十六进制**。
- 分层顺序固定：`token → 基础布局 → 组件 → 状态（冲突/已解决）→ 保底（@supports / prefers-*）`。
- **同一个选择器只允许定义一次**。改样式时请改原处，不要追加"覆盖层"——
  历史上追加覆盖层导致过定位被覆盖、整页布局崩掉的事故。
- 不使用毛玻璃/backdrop-filter；顶栏、侧边栏、右下角操作组、完成卡片都是纯色。

## 布局

- 冲突文件列表是**常驻左侧栏**，宽度按最长路径自适应（190~420px 或窗口 38%），超长路径**换行显示**而不是省略号，不出现横向滚动条；
  点标题栏的 `‹` 可收起成 34px 窄条（只剩展开按钮），状态记在 `localStorage`，快捷键 `Cmd/Ctrl+B`；
- 界面不使用 backdrop-filter / 液态玻璃等开销大的效果，顶栏与卡片都是纯色。

## 渲染策略

- 冲突块整段渲染（通常很小）；**其余大段（>800 行）走虚拟滚动**：
  `render.js` 只渲染视口附近 400 行，上下用 `.wspacer` 撑起高度，滚动时按 `scrollTop` 重算窗口。
- 虚拟滚动下跳过逐行对齐（`alignRows`）和 tooltip 测量——这两处每行都会触发强制重排，是 5000 行页面卡死的根因。
- 自动换行（`wrap`）时行高不固定，虚拟滚动自动关闭，大文件保持折叠。

## 已知技术债

- 已无内联事件：全部按钮用 `data-act`，由 `main.js` 的委托统一处理。
- 渲染层与 actions 解耦，新增按钮只需加 `data-act` + 在 `ACTIONS` 表登记。

## 本地迭代

```bash
make build && ./bin/qg resolve    # 在任意有冲突的仓库里
# 或者
make install PREFIX=$HOME/.local && qg resolve
```

改完 `ui/` 下的文件后必须重新 `make install`（或 `make build`）——资源是编译进二进制的，
不是从磁盘实时读取的。

自测建议：

```bash
make check-ui     # 语法 / import-export 一致性 / 循环依赖 / 内联事件
make build && ./bin/qg gmt <目标分支>      # 制造冲突并打开页面确认
```
