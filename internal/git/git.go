package git

import (
	"fmt"
	"os/exec"
	"strings"
)

// IsGitRepo 检查当前是否在 Git 仓库中
func IsGitRepo() bool {
	output, err := runGit("rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(output) == "true"
}

// RepoRoot 获取当前 git 仓库的根目录
func RepoRoot() (string, error) {
	output, err := runGit("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(output), nil
}

// CurrentBranch 获取当前分支名
func CurrentBranch() (string, error) {
	output, err := runGit("branch", "--show-current")
	if err != nil {
		return "", err
	}

	branch := strings.TrimSpace(output)
	if branch == "" {
		return "", fmt.Errorf("当前处于 detached HEAD 状态，无法确定当前分支")
	}

	return branch, nil
}

// HasUncommittedChanges 检查工作区或暂存区是否有未提交变更
func HasUncommittedChanges() (bool, error) {
	return hasUncommittedChangesInDir("")
}

// AddAll 从仓库根执行 git add .，暂存整个仓库的变更。
// （若在子目录执行 git add .，只会暂存该子目录下的变更）
func AddAll() error {
	root, err := RepoRoot()
	if err != nil {
		return err
	}
	_, err = runGitInDir(root, "add", ".")
	return err
}

// Commit 执行 git commit
func Commit(message string) error {
	_, err := runGit("commit", "-m", message)
	return err
}

// Push 执行 git push；若当前分支尚未设置 upstream，则自动使用 -u 推送并绑定
func Push() error {
	branch, err := CurrentBranch()
	if err != nil {
		return err
	}

	hasUpstream, err := branchHasUpstream()
	if err != nil {
		return err
	}

	if hasUpstream {
		_, err = runGit("push")
		return err
	}

	_, err = runGit("push", "-u", defaultRemote, branch)
	return err
}

// branchHasUpstream 检查当前分支是否配置了 upstream
func branchHasUpstream() (bool, error) {
	branch, err := CurrentBranch()
	if err != nil {
		return false, err
	}
	return branchHasUpstreamInDir("", branch)
}

// branchHasUpstreamInDir 检查指定目录中当前分支是否配置了 upstream
func branchHasUpstreamInDir(dir, branch string) (bool, error) {
	output, err := runGitInDir(dir, "for-each-ref", "--format=%(upstream)", "refs/heads/"+branch)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(output) != "", nil
}

func hasUncommittedChangesInDir(dir string) (bool, error) {
	output, err := runGitInDir(dir, "status", "--porcelain")
	if err != nil {
		return false, err
	}

	return strings.TrimSpace(output) != "", nil
}

func runGit(args ...string) (string, error) {
	return runGitInDir("", args...)
}

// runGitInDirInput 与 runGitInDir 相同，但把 input 写进子进程的标准输入。
// 用于 cat-file --batch 这类一次读取多个对象的命令。
func runGitInDirInput(dir, input string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = strings.NewReader(input)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s 失败: %w, output: %s", strings.Join(args, " "), err, string(output))
	}
	return string(output), nil
}

func runGitInDir(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s 失败: %w, output: %s", strings.Join(args, " "), err, string(output))
	}

	return string(output), nil
}

// Version 返回 git 的版本号字符串（如 "2.45.2"），不需要位于仓库内。
func Version(dir string) (string, error) {
	out, err := runGitInDir(dir, "version")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(out)
	for _, f := range fields {
		if f[0] >= '0' && f[0] <= '9' {
			return f, nil
		}
	}
	return strings.TrimSpace(out), nil
}

// PathStatus 描述某个路径相对仓库的状态：是否被跟踪、是否被忽略。
type PathStatus struct {
	Tracked bool
	Ignored bool
	Exists  bool
}

// StatusPath 用 git status --porcelain --ignored 判断单个路径的状态，
// 用来提醒用户 qg.hjson 是否可能被误提交。
func StatusPath(dir, path string) (PathStatus, error) {
	out, err := runGitInDir(dir, "status", "--porcelain", "--ignored=matching", "--", path)
	if err != nil {
		return PathStatus{}, err
	}
	st := PathStatus{}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "!!") {
			st.Ignored = true
			st.Exists = true
			continue
		}
		st.Exists = true
		if strings.HasPrefix(line, "??") {
			continue
		}
		st.Tracked = true
	}
	return st, nil
}

// IsGitRepoIn 检查指定目录是否位于 Git 工作树内。
func IsGitRepoIn(dir string) bool {
	out, err := runGitInDir(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}
