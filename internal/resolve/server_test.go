package resolve

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// setupSession 造一个真实冲突仓库并构造会话。
func setupSession(t *testing.T) *Session {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v 失败: %v\n%s", args, err, out)
		}
	}
	write := func(name, content string) {
		if err := os.WriteFile(dir+"/"+name, []byte(content), 0o644); err != nil {
			t.Fatalf("写入 %s: %v", name, err)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	write("a.txt", "one\ntwo\n")
	run("add", ".")
	run("commit", "-qm", "base")
	run("checkout", "-q", "-b", "feat")
	write("a.txt", "one-feat\ntwo\n")
	run("commit", "-qam", "feat")
	run("checkout", "-q", "main")
	write("a.txt", "one-main\ntwo\n")
	run("commit", "-qam", "main")
	cmd := exec.Command("git", "merge", "feat")
	cmd.Dir = dir
	_ = cmd.Run()

	session, err := Build(dir)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return session
}

func TestBuildSession(t *testing.T) {
	s := setupSession(t)

	if s.Ours != "main" || s.Theirs != "feat" {
		t.Fatalf("分支 = ours:%q theirs:%q", s.Ours, s.Theirs)
	}
	if len(s.Files) != 1 || s.Files[0].Path != "a.txt" {
		t.Fatalf("文件 = %+v", s.Files)
	}
	f := s.Files[0]
	if len(f.Segs) == 0 {
		t.Fatal("应有三方分段")
	}
	if got := s.ConflictCount(); got != 1 {
		t.Fatalf("冲突块 = %d", got)
	}
	if f.Unresolved() != 1 {
		t.Fatalf("未解决冲突 = %d", f.Unresolved())
	}
}

func TestDecideWritesAndStages(t *testing.T) {
	s := setupSession(t)
	f := s.Files[0]

	// 先记一个冲突块为已解决（模拟界面上选 ours）
	for ci := range f.Resolutions {
		f.Resolutions[ci] = Resolution{Lines: []string{"one-merged"}, Origin: OriginOurs}
	}

	if err := s.Decide(f.Path, StatusAccepted, nil); err != nil {
		t.Fatalf("Decide: %v", err)
	}

	data, err := os.ReadFile(s.Dir + "/a.txt")
	if err != nil {
		t.Fatalf("读取结果: %v", err)
	}
	if got := string(data); got != "one-merged\ntwo\n" {
		t.Fatalf("写入内容 = %q", got)
	}

	staged, err := exec.Command("git", "-C", s.Dir, "diff", "--cached", "--name-only").Output()
	if err != nil {
		t.Fatalf("git diff --cached: %v", err)
	}
	if !strings.Contains(string(staged), "a.txt") {
		t.Fatalf("a.txt 应已暂存，实际: %q", staged)
	}
}

func TestDecideRejectsWhenUnresolved(t *testing.T) {
	s := setupSession(t)
	f := s.Files[0]
	if err := s.Decide(f.Path, StatusAccepted, nil); err == nil {
		t.Fatal("还有未解决冲突时应拒绝接受")
	}
}

func TestDecideRejectedRestoresMarkers(t *testing.T) {
	s := setupSession(t)
	f := s.Files[0]
	if err := s.Decide(f.Path, StatusRejected, nil); err != nil {
		t.Fatalf("Decide rejected: %v", err)
	}
	data, err := os.ReadFile(s.Dir + "/a.txt")
	if err != nil {
		t.Fatalf("读取: %v", err)
	}
	if !strings.Contains(string(data), "<<<<<<<") {
		t.Fatalf("拒绝后应保留冲突标记，实际: %s", data)
	}
}

// TestServerDecisionFlow 走一遍 HTTP 接口：拿状态 → 提交决策 → 会话结束。
func TestServerDecisionFlow(t *testing.T) {
	s := setupSession(t)
	f := s.Files[0]
	for ci := range f.Resolutions {
		f.Resolutions[ci] = Resolution{Lines: []string{"one-merged"}, Origin: OriginAI}
	}

	srv, err := NewServer(s, nil, AIConfig{})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()
	srv.Start()

	base := strings.SplitN(srv.URL(), "/?", 2)[0]
	token := srv.token // 同包，可直接读

	req, _ := http.NewRequest(http.MethodPost, base+"/api/decision",
		bytes.NewReader([]byte(`{"path":"a.txt","status":"accepted","resolutions":{}}`)))
	req.Header.Set("X-QG-Token", token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST decision: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		t.Fatalf("决策失败 %d: %s", resp.StatusCode, buf.String())
	}

	select {
	case <-srv.session.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("全部决策后会话应结束")
	}

	var payload map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&payload)
}

// TestManualFileDecision 二进制/超大文件走「整文件采用某一侧」。
func TestManualFileDecision(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name string, content []byte) {
		if err := os.WriteFile(dir+"/"+name, content, 0o644); err != nil {
			t.Fatalf("写入 %s: %v", name, err)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	// 二进制内容：含 NUL，会被判定为 manual
	write("bin.dat", append([]byte{0x00, 0x01, 0x02}, []byte("base")...))
	run("add", ".")
	run("commit", "-qm", "base")
	run("checkout", "-q", "-b", "feat")
	write("bin.dat", append([]byte{0x00, 0x01, 0x02}, []byte("feat")...))
	run("commit", "-qam", "feat")
	run("checkout", "-q", "main")
	write("bin.dat", append([]byte{0x00, 0x01, 0x02}, []byte("main")...))
	run("commit", "-qam", "main")
	cmd := exec.Command("git", "merge", "feat")
	cmd.Dir = dir
	_ = cmd.Run()

	session, err := Build(dir)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(session.Files) != 1 || !session.Files[0].Manual {
		t.Fatalf("二进制冲突应标记为 manual: %+v", session.Files)
	}

	if err := session.Decide("bin.dat", StatusAccepted, map[string]Resolution{
		"0": {Origin: OriginOurs},
	}); err != nil {
		t.Fatalf("整文件采用 ours 失败: %v", err)
	}

	data, err := os.ReadFile(dir + "/bin.dat")
	if err != nil {
		t.Fatalf("读取: %v", err)
	}
	if !bytes.HasSuffix(data, []byte("main")) {
		t.Fatalf("应采用 ours（main）版本，实际: %q", data)
	}
}
