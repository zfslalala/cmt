# QG - Quick Git

一条命令完成常见 Git 操作，可选接入大模型：自动生成 commit message、在浏览器里三栏解决合并冲突。

- 单二进制、零运行时依赖（Go 1.21+ 编译）
- 纯 Git 操作不需要任何配置；AI 功能才需要 `qg.hjson`
- 支持所有 OpenAI 协议兼容服务，以及 Anthropic Messages API

## 命令速查

| 命令 | 作用 |
|---|---|
| `qg cmt` | 生成 commit message 并提交（`-v` 详细、`-e` 编辑、`-p` 提交并推送） |
| `qg p <备注>` | 暂存全部修改、提交、推送 |
| `qg gmt <目标分支>` | 把当前分支合并到目标分支并推送；**冲突时自动打开三栏界面**（`-b` 推送后触发构建） |
| `qg resolve` | 已在冲突状态时打开同一个界面（`--no-ai` 纯手动、`--no-open` 不自动开浏览器、`--model` 换模型） |
| `qg wt <分支>` | 创建分支 + 工作树（`--from` 起点、`-i` IDEA、`-w` WorkBuddy、`-d` DSH、`-q` Qoder、`-c` Codex） |
| `qg rm [分支]` | 删除分支、工作树及 DSH 工作区（`-o` 连远程、`--force` 强制） |
| `qg kb` | 知识库挂载与状态（`kb attach [路径]` / `kb status`） |
| `qg from` | 查看当前分支的来源与切出时间 |
| `qg doctor` | 检查 git / 配置 / 模型连通性 / 知识库 / 残留工作树 |

`qg <命令> --help` 查看单个命令的全部参数。

## 安装

### macOS / Linux

```bash
# 源码编译（需要 Go 1.21+）
git clone https://github.com/zfslalala/cmt.git && cd cmt
make install PREFIX=$HOME/.local     # 或 make build 后手动拷贝 bin/qg

# 验证
qg --help
```

### Windows

下载 Releases 里的 `qg-windows-amd64.zip`，改名为 `qg.exe` 放进 PATH；或用源码 `go build -o qg.exe ./cmd`。

Windows 上的兼容处理：

- 知识库挂载会自动降级：目录用 junction（`mklink /J`，无需管理员），文件用硬链接或复制；
- 解决冲突写回时保持原文件换行（CRLF/LF），不会整文件变 LF；
- 中文显示异常时先执行 `chcp 65001`。

## 常用场景

### 提交

```bash
qg cmt -p                 # 生成 message → 提交 → 推送
qg cmt -e                 # 提交前编辑 message
qg p "fix: 修复登录"        # 不想用 AI，直接带备注提交并推送
```

### 分支同步与冲突解决

```bash
qg gmt test               # 当前分支合到 test：拉取 → 合并 → 冲突进界面 → 提交合并 → 推送 → 切回
qg gmt test -b            # 推送后触发 qg.hjson 里配置的构建
```

有冲突时会打开本地页面（`127.0.0.1` 随机端口 + 一次性 token）：

- 三栏：左 ours、中 合并结果（可直接改）、右 theirs；
- 页面先打开，AI 在后台跑一次请求；结果只回填"还没被决定"的冲突块；
- **没有配置模型就跳过 AI**，终端提示后在界面里手动选边；
- 每个文件接受 = 写盘 + `git add`；全部接受后由 `qg gmt` 自动提交合并、推送、切回；
- 有文件被拒绝或未接受时整次回滚（`git merge --abort`），不留半成品合并提交。

如果冲突是手动 `git merge` / `git pull` / `git rebase` 留下的：

```bash
qg resolve                # 打开同一界面，只做写盘 + git add，commit/push 由你决定
qg resolve --no-ai        # 纯手动
```

### 工作树

```bash
qg wt feature/login                 # 基于当前 HEAD 建分支 + 同级工作树
qg wt feature/login --from release  # 从线上 release 切出
qg wt feature/login -i              # 创建后用 IDEA 打开（-w WorkBuddy / -d DSH / -q Qoder / -c Codex）
```

起点优先级：`--from` > `qg.hjson` 的 `wt.base` > 当前 HEAD。工作树建好会自动挂载知识库。

### 删除分支 / 工作树

```bash
qg rm                    # 删除当前分支及其工作树
qg rm feature/login      # 删除指定分支
qg rm feature/login -o   # 同时删除远程 origin 上的同名分支
qg rm feature/login --force   # 脏工作树/未合并分支也删
```

### 知识库

知识库放在仓库外（默认同级 `_ai-kb`，其次 `~/.ai-kb`），投影成 Codex / DSH / Qoder 都能读的入口（`AGENTS.md`、`.dsh`、`.agents/skills`、`.qoder/skills`），挂载物写入 `info/exclude` 对 git 不可见。

```bash
qg kb attach             # 挂载当前工作树
qg kb attach ../feature-login
qg kb status             # 只读，列出各工作树挂载状态
```

特性分支的 `AGENTS.md` 是 qg 生成文件，不要直接编辑：共享内容写基座，分支内容写 `AGENTS.local.md`，再执行 `qg kb attach` 刷新。

### 环境自检

```bash
qg doctor                # git 版本 / 仓库 / qg.hjson / 模型连通性 / 知识库 / 残留工作树
qg doctor --no-network   # 离线
qg doctor --dir ../repo  # 检查指定目录
```

`qg.hjson` 存在但**没被 git 忽略**时会警告（密钥可能被提交）；有 `✗` 项时退出码为 1。

### shell 补全（推荐）

```bash
# zsh（macOS 默认）
qg completion zsh > "${fpath[1]}/_qg"

# bash
qg completion bash > /usr/local/etc/bash_completion.d/qg

# fish
qg completion fish > ~/.config/fish/completions/qg.fish
```

装好后按 Tab 可补全命令、参数和分支名：`qg gmt <TAB>`、`qg rm <TAB>`、`qg wt --from <TAB>`。

## 配置

### `qg.hjson`

放在仓库根（或知识库项目基座），**已被 `.gitignore` 忽略**。查找顺序：当前工作树根 → 知识库项目基座。

```hjson
{
  cmt: {
    apiKey: your-api-key                  // 必填，AI 功能用
    apiUrl: https://api.openai.com/v1     // 可选
    model: gpt-4o-mini                    // 可选
    reasoningEffort: minimal              // 可选：推理强度（high/medium/minimal），见下
    // maxTokens: 8000                    // 可选：输出上限；不写则不下发，由服务端决定
  }

  builds: {                               // qg gmt -b 时按目标分支执行
    test: { curl: ["curl -X POST 'https://jenkins.example.com/job/test/build?token=xxx'"] }
  }

  wt: { base: release }                   // qg wt 不带 --from 时的默认起点
}
```

- `apiUrl` 含 `anthropic` 时走 Anthropic Messages API，其余按 OpenAI 协议调用；
- 默认**不下发 `max_tokens`**：推理型模型如果被显式上限截断，content 会整段为空。需要限制输出时再配 `cmt.maxTokens`；
- `cmt.reasoningEffort` 控制模型"思考多久"：推理型模型（如 deepSeek 推理版）默认会先长时间推理、最后才输出结果；设成 `minimal` 后，冲突合并的首字延迟从 ~38s 降到 ~10s（代价是思考更浅，复杂冲突准确率可能略降）。留空 = 服务端默认；
- 冲突合并使用**一次整批请求**（所有冲突文件打包），结果回来只回填还没决定的块；`QG_AI_REASONING=minimal` 可临时压低推理强度；
- 没有 `qg.hjson` 或缺 `cmt.apiKey`：`qg cmt` 报错，其它命令不受影响（冲突界面照常可用，只是不调 AI）。

### 环境变量

| 变量 | 作用 |
|---|---|
| `AI_KB_ROOT` | 知识库根目录，默认仓库同级 `_ai-kb`，其次 `~/.ai-kb` |
| `DSH_HOME` | DSH 配置目录，默认 `~/.dsh` |
| `CODEX_HOME` | Codex 配置目录，默认 `~/.codex` |
| `AGENTS_HOME` | 跨 agent 共享配置目录，默认 `~/.agents` |
| `QG_DSH_BRIDGE` | `qg wt -d` 读取的 DSH 桥接文件，默认 `~/.qg/dsh-bridge.json` |
| `QG_QODER_CLI` / `QG_CODEX_CLI` | 指定 Qoder / Codex CLI 路径 |
| `QG_AI_PARALLEL=1` | 冲突合并改成每文件一个请求并发（默认整批一次） |

## 常见问题

**`qg wt` 提示目录或分支已存在** — qg 不覆盖已有对象：换分支名、删掉目标目录，或对已有分支手动 `git worktree add`。

**`qg wt -i/-w/-d/-q/-c` 打不开 IDE** — 工作树已经创建成功，只是启动器没找到。按提示安装对应应用/CLI（或用 `QG_QODER_CLI`、`QG_CODEX_CLI` 指定路径），也可手动打开输出的路径。

**`qg gmt` 冲突后界面没弹出来** — 终端会打印「界面地址」（带一次性 token），复制到浏览器打开即可；浏览器打不开时界面服务仍在运行，处理完照常收尾。

**`qg from` 显示来源未知** — reflog 默认只保留 90 天，更早创建或被清理的分支无法推断。

**Windows 下知识库挂载降级** — 输出里会提示 junction/hardlink/copy；基座更新后重新执行 `qg kb attach`。

## 开发

```bash
make build      # 生成 bin/qg
make test       # go test ./...
make check-ui   # 校验内嵌界面：语法 / 导入导出 / 循环依赖 / 内联事件
make install PREFIX=$HOME/.local
```

目录：

| 路径 | 内容 |
|---|---|
| `cmd/cmt/` | 命令层，一命令一文件 |
| `internal/git/` | Git 操作封装（分支、工作树、冲突三方内容） |
| `internal/resolve/` | 冲突解析、AI 合并、本地 HTTP 服务与内嵌界面 |
| `internal/conflictui/` | "打开冲突界面并等待决策"的完整流程 |
| `internal/kb/` | 知识库挂载（符号链接 / junction / 硬链接） |
| `internal/fsx/` | 跨平台文件操作（链接、原子替换） |
| `internal/doctor/` | `qg doctor` 的环境检查 |
| `internal/llm/` | 大模型客户端（OpenAI 兼容 / Anthropic） |

冲突界面资源在 `internal/resolve/ui/`（`index.html` + `app.css` + 6 个 ES 模块），用 `go:embed` 打进二进制，**改完要重新 `make build`**。

## 支持的模型服务

OpenAI、Azure OpenAI、Anthropic、DeepSeek、智谱 GLM、通义千问、文心一言、MiniMax，以及其它兼容 OpenAI `/chat/completions` 的服务。

## License

MIT
