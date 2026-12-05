package git

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// setupConflictRepo 造一个真实冲突：main 和 feat 改同一行。
func setupConflictRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v 失败: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("init", "-q", "-b", "main")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")

	write := func(name, content string) {
		if err := os.WriteFile(dir+"/"+name, []byte(content), 0o644); err != nil {
			t.Fatalf("写入 %s: %v", name, err)
		}
	}

	write("a.txt", "one\ntwo\nthree\n")
	run("add", ".")
	run("commit", "-qm", "base")
	run("checkout", "-q", "-b", "feat")
	write("a.txt", "one-from-feat\ntwo\nthree\n")
	run("commit", "-qam", "feat")
	run("checkout", "-q", "main")
	write("a.txt", "one-from-main\ntwo\nthree\n")
	run("commit", "-qam", "main")

	cmd := exec.Command("git", "merge", "feat")
	cmd.Dir = dir
	if err := cmd.Run(); err == nil {
		t.Fatal("merge 应该产生冲突")
	}
	return dir
}

func TestConflictedFilesAndStages(t *testing.T) {
	dir := setupConflictRepo(t)

	if !MergeInProgress(dir) {
		t.Fatal("应处于 merge 进行中")
	}

	files, err := ConflictedFiles(dir)
	if err != nil {
		t.Fatalf("ConflictedFiles: %v", err)
	}
	if len(files) != 1 || files[0].Path != "a.txt" {
		t.Fatalf("冲突文件 = %+v", files)
	}
	if files[0].Manual {
		t.Fatalf("文本冲突不应标记为人工专办: %+v", files[0])
	}

	base, ours, theirs, err := ConflictThreeWay(dir, "a.txt")
	if err != nil {
		t.Fatalf("ConflictThreeWay: %v", err)
	}
	if got := strings.TrimSpace(string(base)); got != "one\ntwo\nthree" {
		t.Errorf("base = %q", got)
	}
	if got := strings.TrimSpace(string(ours)); got != "one-from-main\ntwo\nthree" {
		t.Errorf("ours = %q", got)
	}
	if got := strings.TrimSpace(string(theirs)); got != "one-from-feat\ntwo\nthree" {
		t.Errorf("theirs = %q", got)
	}

	branch, err := MergeHeadBranch(dir)
	if err != nil || branch != "feat" {
		t.Errorf("MergeHeadBranch = %q, %v", branch, err)
	}
}

func TestWriteStageRestore(t *testing.T) {
	dir := setupConflictRepo(t)

	if err := WriteWorkingFile(dir, "a.txt", []byte("merged\ntwo\nthree\n")); err != nil {
		t.Fatalf("WriteWorkingFile: %v", err)
	}
	if err := StageFile(dir, "a.txt"); err != nil {
		t.Fatalf("StageFile: %v", err)
	}

	// 暂存后不应再有未合并条目
	unmerged, err := runGitInDir(dir, "ls-files", "-u")
	if err != nil {
		t.Fatalf("ls-files: %v", err)
	}
	if strings.TrimSpace(unmerged) != "" {
		t.Fatalf("仍有未合并条目: %q", unmerged)
	}

	// 还原冲突标记
	if err := RestoreConflictMarkers(dir, "a.txt"); err != nil {
		t.Fatalf("RestoreConflictMarkers: %v", err)
	}
	data, err := os.ReadFile(dir + "/a.txt")
	if err != nil {
		t.Fatalf("读取: %v", err)
	}
	if !strings.Contains(string(data), "<<<<<<<") {
		t.Fatalf("还原后应包含冲突标记，实际: %s", data)
	}

	if err := AbortMergeIn(dir); err != nil {
		t.Fatalf("AbortMergeIn: %v", err)
	}
	if MergeInProgress(dir) {
		t.Fatal("abort 后不应还有 merge 进行中")
	}
}
