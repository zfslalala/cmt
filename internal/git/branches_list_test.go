package git

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestLocalBranches(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	mustGit(t, dir, "config", "user.email", "t@example.com")
	mustGit(t, dir, "config", "user.name", "Tester")
	writeFile(t, filepath.Join(dir, "a.txt"), "x\n")
	mustGit(t, dir, "add", "-A")
	mustGit(t, dir, "commit", "-q", "-m", "init")
	mustGit(t, dir, "branch", "feat/one")
	mustGit(t, dir, "branch", "release/1.0")

	got, err := LocalBranches(dir)
	if err != nil {
		t.Fatalf("LocalBranches: %v", err)
	}
	want := []string{"feat/one", "main", "release/1.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("LocalBranches = %v, want %v", got, want)
	}
}

func TestRemoteBranchesStripsRemoteAndHEAD(t *testing.T) {
	dir := t.TempDir()
	origin := filepath.Join(t.TempDir(), "origin.git")
	mustGit(t, filepath.Join(dir), "init", "-q", "--bare", "-b", "main", origin)
	mustGit(t, dir, "init", "-q", "-b", "main")
	mustGit(t, dir, "config", "user.email", "t@example.com")
	mustGit(t, dir, "config", "user.name", "Tester")
	writeFile(t, filepath.Join(dir, "a.txt"), "x\n")
	mustGit(t, dir, "add", "-A")
	mustGit(t, dir, "commit", "-q", "-m", "init")
	mustGit(t, dir, "remote", "add", "origin", origin)
	mustGit(t, dir, "push", "-q", "-u", "origin", "main")
	mustGit(t, dir, "branch", "release/1.0")
	mustGit(t, dir, "push", "-q", "origin", "release/1.0")

	got, err := RemoteBranches(dir, "origin")
	if err != nil {
		t.Fatalf("RemoteBranches: %v", err)
	}
	want := []string{"main", "release/1.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RemoteBranches = %v, want %v", got, want)
	}
}
