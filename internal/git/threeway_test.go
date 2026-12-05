package git

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestConflictThreeWayBatch(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	mustGit(t, dir, "config", "user.email", "t@example.com")
	mustGit(t, dir, "config", "user.name", "Tester")

	file := filepath.Join(dir, "x.txt")
	writeFile(t, file, "base\n")
	mustGit(t, dir, "add", "-A")
	mustGit(t, dir, "commit", "-q", "-m", "base")

	mustGit(t, dir, "checkout", "-q", "-b", "theirs")
	writeFile(t, file, "theirs\n")
	mustGit(t, dir, "commit", "-q", "-am", "theirs")

	mustGit(t, dir, "checkout", "-q", "main")
	writeFile(t, file, "ours\n")
	mustGit(t, dir, "commit", "-q", "-am", "ours")

	// 制造冲突：merge 会返回非零，这里忽略返回值。
	_, _ = runGitInDir(dir, "merge", "theirs")

	base, ours, theirs, err := ConflictThreeWay(dir, "x.txt")
	if err != nil {
		t.Fatalf("ConflictThreeWay: %v", err)
	}
	if string(base) != "base\n" || string(ours) != "ours\n" || string(theirs) != "theirs\n" {
		t.Fatalf("三方内容不对: base=%q ours=%q theirs=%q", base, ours, theirs)
	}
}

func TestConflictThreeWayMissingStage(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	mustGit(t, dir, "config", "user.email", "t@example.com")
	mustGit(t, dir, "config", "user.name", "Tester")

	file := filepath.Join(dir, "gone.txt")
	writeFile(t, file, "keep\n")
	mustGit(t, dir, "add", "-A")
	mustGit(t, dir, "commit", "-q", "-m", "base")

	mustGit(t, dir, "checkout", "-q", "-b", "deleter")
	mustGit(t, dir, "rm", "-q", "gone.txt")
	mustGit(t, dir, "commit", "-q", "-m", "delete")

	mustGit(t, dir, "checkout", "-q", "main")
	writeFile(t, file, "changed\n")
	mustGit(t, dir, "commit", "-q", "-am", "modify")

	_, _ = runGitInDir(dir, "merge", "deleter")

	base, ours, theirs, err := ConflictThreeWay(dir, "gone.txt")
	if err != nil {
		t.Fatalf("ConflictThreeWay: %v", err)
	}
	if !bytes.Equal(base, []byte("keep\n")) {
		t.Errorf("base = %q", base)
	}
	if !bytes.Equal(ours, []byte("changed\n")) {
		t.Errorf("ours = %q", ours)
	}
	if theirs != nil {
		t.Errorf("被删除的一侧应为 nil，得到 %q", theirs)
	}
}
