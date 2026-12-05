package conflictui

import (
	"context"
	"testing"

	"github.com/zfslalala/cmt/internal/resolve"
)

// 没有 qg.hjson 时不应构造客户端：界面要能照常打开，让用户手动选边。
func TestClientWithoutConfig(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	client, cfg := Client(Options{})
	if client != nil {
		t.Fatalf("没有配置时不应返回客户端")
	}
	if !cfg.FullFiles {
		t.Errorf("FullFiles 应为 true")
	}
}

// 统计"未接受"的文件数：跳过 / 拒绝 / 待处理都算未解决。
func TestUnresolvedFiles(t *testing.T) {
	s := &resolve.Session{Files: []*resolve.FileState{
		{Path: "a", Status: resolve.StatusAccepted},
		{Path: "b", Status: resolve.StatusPending},
		{Path: "c", Status: resolve.StatusRejected},
	}}
	if got := UnresolvedFiles(s); got != 2 {
		t.Errorf("UnresolvedFiles = %d, want 2", got)
	}
}

// 没有冲突现场时直接报错，不启动服务。
func TestRunWithoutConflict(t *testing.T) {
	dir := t.TempDir()
	if err := Run(context.Background(), dir, Options{NoAI: true, NoOpen: true}); err == nil {
		t.Fatal("没有冲突时应当报错")
	}
}
