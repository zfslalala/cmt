// Package doctor 汇总 qg 运行环境的自检项：git 版本、仓库、配置、模型连通性、
// 知识库挂载与残留工作树。只读，不修改任何状态。
package doctor

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zfslalala/cmt/internal/git"
	"github.com/zfslalala/cmt/internal/kb"
	"github.com/zfslalala/cmt/internal/projectconfig"
	"github.com/zfslalala/cmt/pkg/config"
)

// Level 是检查结果的严重程度。
type Level int

const (
	// LevelOK 正常。
	LevelOK Level = iota
	// LevelWarn 能用，但建议处理。
	LevelWarn
	// LevelFail 不可用。
	LevelFail
)

// Item 是单项检查结果。
type Item struct {
	Name   string
	Level  Level
	Detail string
	Hint   string
}

// Options 控制自检的行为。
type Options struct {
	// Dir 是自检的目标目录，空表示当前目录。
	Dir string
	// SkipNetwork 为 true 时不请求模型服务。
	SkipNetwork bool
	// Timeout 是网络检查超时，零值用 5 秒。
	Timeout time.Duration
}

const minGitMajor, minGitMinor = 2, 20

// Run 执行全部检查并返回结果；失败项不会中断后续检查。
func Run(opts Options) []Item {
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	var items []Item
	items = append(items, checkGit(dir))
	items = append(items, checkRepo(dir))

	root, inRepo := repoRoot(dir)
	cfgPath := ""
	if inRepo {
		cfgPath = filepath.Join(root, "qg.hjson")
	}
	cfg, cfgItem := checkConfig(dir, root, inRepo, cfgPath)
	items = append(items, cfgItem)

	if !opts.SkipNetwork {
		items = append(items, checkNetwork(cfg, timeout))
	}

	if inRepo {
		items = append(items, checkKnowledgeBase(root))
		items = append(items, checkWorktrees(root))
	}
	return items
}

// HasFailure 判断结果里是否有致命项。
func HasFailure(items []Item) bool {
	for _, it := range items {
		if it.Level == LevelFail {
			return true
		}
	}
	return false
}

func checkGit(dir string) Item {
	version, err := git.Version(dir)
	if err != nil {
		return Item{Name: "git", Level: LevelFail, Detail: "未找到可用的 git", Hint: "安装 git 后重试"}
	}
	major, minor, ok := parseVersion(version)
	if !ok {
		return Item{Name: "git", Level: LevelWarn, Detail: version, Hint: "无法解析版本，建议 2.20 及以上"}
	}
	if major < minGitMajor || (major == minGitMajor && minor < minGitMinor) {
		return Item{
			Name: "git", Level: LevelWarn, Detail: version,
			Hint: fmt.Sprintf("建议升级到 %d.%d 及以上（worktree 与冲突解析依赖较新的 git）", minGitMajor, minGitMinor),
		}
	}
	return Item{Name: "git", Level: LevelOK, Detail: version}
}

func checkRepo(dir string) Item {
	if !git.IsGitRepoIn(dir) {
		return Item{Name: "仓库", Level: LevelFail, Detail: "当前目录不在 Git 仓库内", Hint: "在仓库根目录或任意子目录执行 qg"}
	}
	root, err := git.RepoRootIn(dir)
	if err != nil {
		return Item{Name: "仓库", Level: LevelWarn, Detail: "无法定位仓库根目录"}
	}
	branch, _ := git.CurrentBranchIn(dir)
	return Item{Name: "仓库", Level: LevelOK, Detail: fmt.Sprintf("%s（分支 %s）", root, branch)}
}

func checkConfig(dir, root string, inRepo bool, cfgPath string) (*projectconfig.Config, Item) {
	if !inRepo {
		return nil, Item{Name: "qg.hjson", Level: LevelWarn, Detail: "跳过（当前目录不在 Git 仓库内）"}
	}
	cfg, err := projectconfig.LoadIn(dir)
	if err != nil {
		return nil, Item{Name: "qg.hjson", Level: LevelWarn, Detail: "解析失败: " + err.Error(), Hint: "检查 hjson 语法"}
	}
	if cfg == nil {
		return nil, Item{
			Name: "qg.hjson", Level: LevelWarn,
			Detail: "未找到（AI 合并与 qg cmt 不可用，其余功能正常）",
			Hint:   "需要 AI 时在仓库根创建 qg.hjson，写入 cmt.apiKey / cmt.model",
		}
	}

	llm := cfg.LLMConfig()
	keyState := "未配置 cmt.apiKey"
	level := LevelWarn
	if strings.TrimSpace(llm.APIKey) != "" {
		keyState = "已配置 cmt.apiKey（不显示）"
		level = LevelOK
	}

	// 配置文件可能被误提交：存在但没被 git 忽略时要提醒。
	hint := ""
	if inRepo {
		if _, statErr := os.Stat(cfgPath); statErr == nil {
			st, statusErr := git.StatusPath(root, "qg.hjson")
			if statusErr == nil && !st.Ignored {
				level = LevelWarn
				hint = "qg.hjson 未被 git 忽略，里面的 apiKey 可能被提交；请加入 .gitignore"
			}
		}
	}

	return cfg, Item{
		Name: "qg.hjson", Level: level,
		Detail: fmt.Sprintf("%s · %s · 模型 %s", keyState, llm.APIBase, llm.Model),
		Hint:   hint,
	}
}

func checkNetwork(cfg *projectconfig.Config, timeout time.Duration) Item {
	if cfg == nil {
		return Item{Name: "模型连通性", Level: LevelWarn, Detail: "跳过（没有配置）", Hint: "创建 qg.hjson 后可检查"}
	}
	llm := cfg.LLMConfig()
	if strings.TrimSpace(llm.APIKey) == "" {
		return Item{Name: "模型连通性", Level: LevelWarn, Detail: "跳过（没有 apiKey）", Hint: "在 qg.hjson 的 cmt.apiKey 里填写"}
	}

	url := strings.TrimRight(llm.APIBase, "/") + "/models"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return Item{Name: "模型连通性", Level: LevelFail, Detail: "请求构造失败: " + err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+llm.APIKey)

	client := &http.Client{Timeout: timeout}
	started := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return Item{
			Name: "模型连通性", Level: LevelFail,
			Detail: fmt.Sprintf("无法连接 %s: %v", url, err),
			Hint:   "检查网络/代理/API 地址；离线时可加 --no-network 跳过",
		}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return Item{
			Name: "模型连通性", Level: LevelFail,
			Detail: fmt.Sprintf("%s 返回 %d", url, resp.StatusCode),
			Hint:   "apiKey 无效或没有权限",
		}
	}
	if resp.StatusCode >= 400 {
		return Item{
			Name: "模型连通性", Level: LevelWarn,
			Detail: fmt.Sprintf("%s 返回 %d（%dms）", url, resp.StatusCode, elapsed),
			Hint:   "部分服务不提供 /models，可忽略；合并功能仍可用",
		}
	}
	return Item{Name: "模型连通性", Level: LevelOK, Detail: fmt.Sprintf("%s · %dms", url, elapsed)}
}

func checkKnowledgeBase(root string) Item {
	items, project, err := kb.Status(root)
	if err != nil {
		return Item{Name: "知识库", Level: LevelWarn, Detail: "无法检查: " + err.Error()}
	}
	mounted, prunable := 0, 0
	for _, it := range items {
		if it.Prunable {
			prunable++
			continue
		}
		if it.Mounted {
			mounted++
		}
	}
	detail := fmt.Sprintf("项目 %s · %d/%d 个工作树已挂载", project, mounted, len(items))
	if mounted == 0 {
		return Item{Name: "知识库", Level: LevelWarn, Detail: detail, Hint: "在仓库根执行 qg kb attach"}
	}
	if prunable > 0 {
		return Item{
			Name: "知识库", Level: LevelWarn, Detail: detail,
			Hint: fmt.Sprintf("%d 个工作树目录已丢失（git worktree prune 清理）", prunable),
		}
	}
	return Item{Name: "知识库", Level: LevelOK, Detail: detail}
}

func checkWorktrees(root string) Item {
	wts, err := git.WorktreesIn(root)
	if err != nil {
		return Item{Name: "工作树", Level: LevelWarn, Detail: "无法列出: " + err.Error()}
	}
	var stale []string
	for _, wt := range wts {
		if wt.Prunable {
			stale = append(stale, wt.Path)
			continue
		}
		if _, statErr := os.Stat(wt.Path); statErr != nil {
			stale = append(stale, wt.Path)
		}
	}
	if len(stale) > 0 {
		return Item{
			Name: "工作树", Level: LevelWarn,
			Detail: fmt.Sprintf("%d/%d 个路径已丢失", len(stale), len(wts)),
			Hint:   "执行 git worktree prune 清理遗留记录",
		}
	}
	return Item{Name: "工作树", Level: LevelOK, Detail: fmt.Sprintf("共 %d 个，路径均存在", len(wts))}
}

func repoRoot(dir string) (string, bool) {
	root, err := git.RepoRootIn(dir)
	if err != nil {
		return "", false
	}
	return root, true
}

func parseVersion(v string) (major, minor int, ok bool) {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(parts[0], "%d", &major); err != nil {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &minor); err != nil {
		return 0, 0, false
	}
	return major, minor, true
}

// APIBase 暴露给调用方打印用（避免测试里重复拼默认值）。
func APIBase(cfg *projectconfig.Config) string {
	if cfg == nil {
		return config.Default().APIBase
	}
	return cfg.LLMConfig().APIBase
}
