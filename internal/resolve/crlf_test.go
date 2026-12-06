package resolve

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Windows 仓库里的 CRLF 文件在解决冲突后必须保持 CRLF，
// 否则 core.autocrlf=false 时会产生"整文件被改动"的 diff。
func TestDecideKeepsCRLF(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.email", "t@example.com")
	run("config", "user.name", "Tester")
	run("config", "core.autocrlf", "false")

	file := filepath.Join(dir, "win.txt")
	if err := os.WriteFile(file, []byte("one\r\ntwo\r\nbase\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "base")

	run("checkout", "-q", "-b", "feat")
	if err := os.WriteFile(file, []byte("one\r\ntwo\r\nfeat\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("commit", "-q", "-am", "feat")

	run("checkout", "-q", "main")
	if err := os.WriteFile(file, []byte("one\r\ntwo\r\nmain\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("commit", "-q", "-am", "main")

	merge := exec.Command("git", "-C", dir, "merge", "feat")
	_ = merge.Run() // 预期冲突

	session, err := Build(dir)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	f := session.File("win.txt")
	if f == nil {
		t.Fatal("没找到冲突文件")
	}
	if !f.CRLF {
		t.Fatalf("应识别为 CRLF 文件")
	}
	if err := session.Decide("win.txt", StatusAccepted, map[string]Resolution{
		"0": {Lines: []string{"one", "two", "merged"}, Origin: OriginManual},
	}); err != nil {
		t.Fatalf("Decide: %v", err)
	}

	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "\r\n") {
		t.Errorf("写回后丢失 CRLF: %q", got)
	}
	if strings.Contains(strings.ReplaceAll(string(got), "\r\n", ""), "\n") {
		t.Errorf("写回后混入了 LF 换行: %q", got)
	}
}
