package repo

import (
	"os/exec"
	"testing"
)

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(cmd.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(dir); err != ErrNotRepo {
		t.Fatalf("empty dir: got %v, want ErrNotRepo", err)
	}
	run(t, dir, "init", "-q", "-b", "trunk")
	info, err := Open(dir)
	if err != nil || info.Branch != "trunk" || info.Head != "" {
		t.Fatalf("before first commit: %+v, %v", info, err)
	}
	run(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
	if info, _ = Open(dir); info.Head == "" {
		t.Fatalf("after commit: no head in %+v", info)
	}
	run(t, dir, "checkout", "-q", "--detach")
	if info, _ = Open(dir); info.Branch != "" {
		t.Fatalf("detached: branch %q", info.Branch)
	}
}

func TestClean(t *testing.T) {
	if got := Clean("a\x1b[31mb\x07c\u009bd é"); got != "a[31mbcd é" {
		t.Errorf("Clean = %q", got)
	}
}
