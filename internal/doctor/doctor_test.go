package doctor

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func initRepo(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.email", "t@example.com")
	runGit(t, dir, "config", "user.name", "Tester")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-q", "-m", "init")
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestRunWithoutConfig(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	items := Run(Options{Dir: dir, SkipNetwork: true})
	got := map[string]Item{}
	for _, it := range items {
		got[it.Name] = it
	}

	if it := got["git"]; it.Level == LevelFail {
		t.Errorf("git 检查失败: %+v", it)
	}
	if it := got["仓库"]; it.Level != LevelOK {
		t.Errorf("仓库检查 = %+v", it)
	}
	if it := got["qg.hjson"]; it.Level != LevelWarn {
		t.Errorf("缺配置应为警告: %+v", it)
	}
	if HasFailure(items) {
		t.Errorf("缺 qg.hjson 不应算致命失败")
	}
}

func TestRunWithConfigAndNetwork(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/models" {
			t.Errorf("路径 = %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	initRepo(t, dir)
	cfg := `{ cmt: { apiKey: "sk-test", apiUrl: "` + srv.URL + `/v1", model: "m1" } }`
	if err := os.WriteFile(filepath.Join(dir, "qg.hjson"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	// 故意不把 qg.hjson 加进 .gitignore：应提示可能泄露。
	items := Run(Options{Dir: dir})
	got := map[string]Item{}
	for _, it := range items {
		got[it.Name] = it
	}
	if it := got["模型连通性"]; it.Level != LevelOK {
		t.Errorf("连通性检查 = %+v", it)
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if it := got["qg.hjson"]; it.Level != LevelWarn || it.Hint == "" {
		t.Errorf("未忽略的 qg.hjson 应给出警告: %+v", it)
	}
}

func TestRunWithIgnoredConfig(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("qg.hjson\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".gitignore")
	runGit(t, dir, "commit", "-q", "-m", "ignore")
	cfg := `{ cmt: { apiKey: "sk-test", apiUrl: "http://127.0.0.1:1/v1", model: "m1" } }`
	if err := os.WriteFile(filepath.Join(dir, "qg.hjson"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	items := Run(Options{Dir: dir, SkipNetwork: true})
	for _, it := range items {
		if it.Name == "qg.hjson" {
			if it.Level != LevelOK {
				t.Errorf("已忽略的配置应为 OK: %+v", it)
			}
			if it.Hint != "" {
				t.Errorf("已忽略时不应有泄露提示: %s", it.Hint)
			}
		}
	}
}
