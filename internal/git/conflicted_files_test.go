package git

import (
	"path/filepath"
	"testing"
)

// 整批 cat-file 后，多个冲突文件的三方内容都要按文件归位。
func TestConflictedFilesBatchMultiple(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	mustGit(t, dir, "config", "user.email", "t@example.com")
	mustGit(t, dir, "config", "user.name", "Tester")

	files := []string{"a.txt", "b.txt", "c.txt"}
	for _, f := range files {
		writeFile(t, filepath.Join(dir, f), "base-"+f+"\n")
	}
	mustGit(t, dir, "add", "-A")
	mustGit(t, dir, "commit", "-q", "-m", "base")

	mustGit(t, dir, "checkout", "-q", "-b", "feat")
	for _, f := range files {
		writeFile(t, filepath.Join(dir, f), "feat-"+f+"\n")
	}
	mustGit(t, dir, "commit", "-q", "-am", "feat")

	mustGit(t, dir, "checkout", "-q", "main")
	for _, f := range files {
		writeFile(t, filepath.Join(dir, f), "main-"+f+"\n")
	}
	mustGit(t, dir, "commit", "-q", "-am", "main")

	_, _ = runGitInDir(dir, "merge", "feat")

	got, err := ConflictedFiles(dir)
	if err != nil {
		t.Fatalf("ConflictedFiles: %v", err)
	}
	if len(got) != len(files) {
		t.Fatalf("冲突文件数 = %d，期望 %d", len(got), len(files))
	}
	byPath := map[string]ConflictFile{}
	for _, cf := range got {
		byPath[cf.Path] = cf
	}
	for _, f := range files {
		cf, ok := byPath[f]
		if !ok {
			t.Fatalf("缺少 %s", f)
		}
		if string(cf.BaseContent) != "base-"+f+"\n" || string(cf.OursContent) != "main-"+f+"\n" || string(cf.TheirsContent) != "feat-"+f+"\n" {
			t.Errorf("%s 三方内容错位: base=%q ours=%q theirs=%q",
				f, cf.BaseContent, cf.OursContent, cf.TheirsContent)
		}
	}
}
