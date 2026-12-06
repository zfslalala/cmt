//go:build !windows

package fsx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinkCreatesSymlink(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	if err := os.WriteFile(src, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "dst.txt")

	mode, err := Link(src, dst)
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	if mode != ModeSymlink {
		t.Errorf("mode = %q，期望 symlink", mode)
	}
	if info, err := os.Lstat(dst); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("dst 不是符号链接: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "hello" {
		t.Errorf("读到的内容 = %q, err=%v", got, err)
	}
}

func TestReplaceFileOverwritesExisting(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, "temp.txt")
	if err := os.WriteFile(temp, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ReplaceFile(temp, dst); err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "new" {
		t.Errorf("替换后内容 = %q, err=%v", got, err)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Errorf("临时文件应已被移走")
	}
}
