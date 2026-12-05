package cmt

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zfslalala/cmt/internal/git"
)

// setupRepoWithRemote 建一个带裸远程的临时仓库，并已把初始提交推送到 origin/main。
// 返回远程仓库路径与本地仓库路径。
func setupRepoWithRemote(t *testing.T) (origin, repo string) {
	t.Helper()

	parent := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(parent); err == nil {
		parent = resolved
	}

	origin = filepath.Join(parent, "origin.git")
	runGit(t, parent, "init", "-q", "--bare", origin)

	repo = filepath.Join(parent, "demo")
	runGit(t, parent, "clone", "-q", origin, repo)
	runGit(t, repo, "config", "user.email", "t@t")
	runGit(t, repo, "config", "user.name", "t")
	runGit(t, repo, "checkout", "-q", "-b", "main")

	writeFile(t, filepath.Join(repo, "a.txt"), "a\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-q", "-m", "chore: init")
	runGit(t, repo, "push", "-q", "-u", "origin", "main")

	return origin, repo
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写文件 %s 失败: %v", path, err)
	}
}

// gitOutput 在 dir 下执行 git 命令并返回 trim 后的 stdout。
func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v 失败: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCommitLocalChangesIfAnyCommitsAndPushes(t *testing.T) {
	origin, repo := setupRepoWithRemote(t)
	chdir(t, repo)

	writeFile(t, filepath.Join(repo, "b.txt"), "b\n")

	if err := commitLocalChangesIfAny("main", strings.NewReader("feat: 合并前自动提交本地变更\n\n")); err != nil {
		t.Fatalf("commitLocalChangesIfAny() error = %v", err)
	}

	hasChanges, err := git.HasUncommittedChanges()
	if err != nil {
		t.Fatalf("检查工作区失败: %v", err)
	}
	if hasChanges {
		t.Fatal("提交后工作区应干净")
	}

	if got := gitOutput(t, repo, "log", "-1", "--format=%s"); got != "feat: 合并前自动提交本地变更" {
		t.Fatalf("本地最新提交 = %q，want %q", got, "feat: 合并前自动提交本地变更")
	}
	if got := gitOutput(t, origin, "log", "-1", "--format=%s", "main"); got != "feat: 合并前自动提交本地变更" {
		t.Fatalf("远程 main 未收到推送，最新提交 = %q", got)
	}
}

func TestCommitLocalChangesIfAnyCancelsOnEmptyInput(t *testing.T) {
	_, repo := setupRepoWithRemote(t)
	chdir(t, repo)

	writeFile(t, filepath.Join(repo, "b.txt"), "b\n")

	err := commitLocalChangesIfAny("main", strings.NewReader("\n"))
	if err == nil {
		t.Fatal("未输入提交内容时应取消合并")
	}
	if !strings.Contains(err.Error(), "已取消") {
		t.Fatalf("报错应说明已取消，实际: %v", err)
	}

	hasChanges, statusErr := git.HasUncommittedChanges()
	if statusErr != nil {
		t.Fatalf("检查工作区失败: %v", statusErr)
	}
	if !hasChanges {
		t.Fatal("取消后本地变更应原样保留")
	}
	if got := gitOutput(t, repo, "log", "-1", "--format=%s"); got != "chore: init" {
		t.Fatalf("取消时不应产生新提交，最新提交 = %q", got)
	}
}

func TestCommitLocalChangesIfAnySkipsCleanWorktree(t *testing.T) {
	_, repo := setupRepoWithRemote(t)
	chdir(t, repo)

	if err := commitLocalChangesIfAny("main", strings.NewReader("feat: 不该被使用\n\n")); err != nil {
		t.Fatalf("工作区干净时应直接返回，实际 error = %v", err)
	}
	if got := gitOutput(t, repo, "log", "-1", "--format=%s"); got != "chore: init" {
		t.Fatalf("工作区干净时不应提交，最新提交 = %q", got)
	}
}

// TestRunGMTCommitsPushesThenMerges 覆盖完整流程：
// 脏工作区 → 输入提交内容 → 提交并推送当前分支 → 合并进目标分支 → 切回当前分支。
func TestRunGMTCommitsPushesThenMerges(t *testing.T) {
	origin, repo := setupRepoWithRemote(t)

	runGit(t, repo, "checkout", "-q", "-b", "test")
	runGit(t, repo, "push", "-q", "-u", "origin", "test")
	runGit(t, repo, "checkout", "-q", "main")
	chdir(t, repo)

	writeFile(t, filepath.Join(repo, "b.txt"), "b\n")

	stdin, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatalf("创建临时 stdin 失败: %v", err)
	}
	if _, err := stdin.WriteString("feat: 合并前自动提交\n\n"); err != nil {
		t.Fatalf("写入临时 stdin 失败: %v", err)
	}
	if _, err := stdin.Seek(0, 0); err != nil {
		t.Fatalf("重置临时 stdin 失败: %v", err)
	}
	oldStdin := os.Stdin
	os.Stdin = stdin
	t.Cleanup(func() { os.Stdin = oldStdin })

	if err := runGMT(newGMTCommand(), []string{"test"}, gmtOptions{}); err != nil {
		t.Fatalf("runGMT() error = %v", err)
	}

	if got := gitOutput(t, repo, "branch", "--show-current"); got != "main" {
		t.Fatalf("合并后应切回当前分支 main，实际 = %q", got)
	}
	if got := gitOutput(t, repo, "log", "-1", "--format=%s", "test"); got != "feat: 合并前自动提交" {
		t.Fatalf("目标分支 test 未包含提交内容，最新提交 = %q", got)
	}
	if got := gitOutput(t, origin, "log", "-1", "--format=%s", "test"); got != "feat: 合并前自动提交" {
		t.Fatalf("远程 test 未被推送，最新提交 = %q", got)
	}
	if got := gitOutput(t, origin, "log", "-1", "--format=%s", "main"); got != "feat: 合并前自动提交" {
		t.Fatalf("远程 main 未收到当前分支推送，最新提交 = %q", got)
	}
}
