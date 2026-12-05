package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// setupSyncRepo 造一个带裸远程的仓库：main 与 test 改同一行，合并必然冲突。
func setupSyncRepo(t *testing.T) (origin, repo string) {
	t.Helper()
	parent := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(parent); err == nil {
		parent = resolved
	}

	origin = filepath.Join(parent, "origin.git")
	mustGit(t, parent, "init", "-q", "--bare", origin)

	repo = filepath.Join(parent, "repo")
	mustGit(t, parent, "clone", "-q", origin, repo)
	mustGit(t, repo, "config", "user.email", "t@t")
	mustGit(t, repo, "config", "user.name", "t")
	mustGit(t, repo, "checkout", "-q", "-b", "main")

	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
			t.Fatalf("写入 %s: %v", name, err)
		}
	}

	write("a.txt", "one\ncommon\n")
	mustGit(t, repo, "add", ".")
	mustGit(t, repo, "commit", "-qm", "base")
	mustGit(t, repo, "push", "-q", "-u", "origin", "main")

	mustGit(t, repo, "checkout", "-q", "-b", "test")
	write("a.txt", "one-test\ncommon\n")
	mustGit(t, repo, "commit", "-qam", "test")
	mustGit(t, repo, "push", "-q", "-u", "origin", "test")

	mustGit(t, repo, "checkout", "-q", "main")
	write("a.txt", "one-main\ncommon\n")
	mustGit(t, repo, "commit", "-qam", "main")
	mustGit(t, repo, "push", "-q", "origin", "main")
	return origin, repo
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v 失败: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestSyncWithHookResolvesConflictAndPushes(t *testing.T) {
	origin, repo := setupSyncRepo(t)
	chdir(t, repo)

	called := false
	err := SyncBranchFromCurrentWith("test", SyncOptions{
		OnConflict: func(cc ConflictContext) error {
			called = true
			if cc.TargetBranch != "test" || cc.SourceBranch != "main" || cc.Dir != "" {
				t.Fatalf("冲突上下文不对: %+v", cc)
			}
			// 模拟界面"接受"：写入合并结果并暂存
			if err := WriteWorkingFile(cc.Dir, "a.txt", []byte("one-resolved\ncommon\n")); err != nil {
				return err
			}
			return StageFile(cc.Dir, "a.txt")
		},
	})
	if err != nil {
		t.Fatalf("同步应成功，实际: %v", err)
	}
	if !called {
		t.Fatal("OnConflict 没有被调用")
	}

	if branch, _ := CurrentBranch(); branch != "main" {
		t.Fatalf("结束时应切回 main，实际 %q", branch)
	}

	// 目标分支上应有一个合并提交，且已推送
	if out := mustGit(t, repo, "log", "--oneline", "-1", "test"); !strings.Contains(out, "Merge") {
		t.Fatalf("test 上应有合并提交，实际: %s", out)
	}
	if out := mustGit(t, origin, "log", "--oneline", "-1", "test"); !strings.Contains(out, "Merge") {
		t.Fatalf("远程 test 应收到合并提交，实际: %s", out)
	}
}

func TestSyncWithHookErrorAborts(t *testing.T) {
	_, repo := setupSyncRepo(t)
	chdir(t, repo)

	err := SyncBranchFromCurrentWith("test", SyncOptions{
		OnConflict: func(cc ConflictContext) error {
			return os.ErrDeadlineExceeded
		},
	})
	if err == nil {
		t.Fatal("钩子返回错误时应失败")
	}

	var conflictErr *MergeConflictError
	if !asMergeConflict(err, &conflictErr) {
		t.Fatalf("应返回 *MergeConflictError，实际 %T: %v", err, err)
	}
	if MergeInProgress("") {
		t.Fatal("放弃后应回滚合并现场")
	}
}

// asMergeConflict 是 errors.As 的薄封装，避免测试里再引入 errors。
func asMergeConflict(err error, target **MergeConflictError) bool {
	for err != nil {
		if e, ok := err.(*MergeConflictError); ok {
			*target = e
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}
