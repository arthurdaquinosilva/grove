package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// blameRepo makes a repository where a.txt grows over three commits, is
// renamed to b.txt, and has an uncommitted change.
func blameRepo(t *testing.T) (dir string, sh func(...string) string) {
	t.Helper()
	dir = t.TempDir()
	sh = func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ana", "GIT_AUTHOR_EMAIL=ana@x", "GIT_COMMITTER_NAME=Ana",
			"GIT_COMMITTER_EMAIL=ana@x", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sh("init", "-q")
	write("a.txt", "one\ntwo\n")
	sh("add", ".")
	sh("commit", "-qm", "first")
	write("a.txt", "one\nTWO\nthree\n")
	sh("commit", "-qam", "second")
	sh("mv", "a.txt", "b.txt")
	sh("commit", "-qm", "rename")
	write("b.txt", "one\nTWO\nthree\n\tfour, tabbed\n")
	return dir, sh
}

func TestParseBlame(t *testing.T) {
	dir, sh := blameRepo(t)
	first, second := sh("rev-parse", "HEAD~2"), sh("rev-parse", "HEAD~1")
	out, err := exec.Command("git", "-C", dir, "blame", "--porcelain", "--", "b.txt").Output()
	if err != nil {
		t.Fatal(err)
	}
	b := ParseBlame(out)
	want := []struct {
		commit, text string
		orig         int
	}{{first, "one", 1}, {second, "TWO", 2}, {second, "three", 3}, {Uncommitted, "\tfour, tabbed", 4}}
	if len(b.Lines) != len(want) {
		t.Fatalf("%d lines: %+v", len(b.Lines), b.Lines)
	}
	for i, w := range want {
		l := b.Lines[i]
		if l.Commit != w.commit || l.Text != w.text || l.Line != i+1 || l.OrigLine != w.orig {
			t.Errorf("line %d: %+v, want %+v", i+1, l, w)
		}
	}
	c := b.Commits[second]
	if c == nil || c.Summary != "second" || c.Author != "Ana" || c.Email != "ana@x" || c.Path != "a.txt" ||
		c.Previous != first || c.PrevPath != "a.txt" || c.Time.IsZero() {
		t.Errorf("second: %+v", c)
	}
	if c := b.Commits[first]; c == nil || c.Previous != "" {
		t.Errorf("first: %+v", c)
	}
}

func TestParseLineLog(t *testing.T) {
	dir, sh := blameRepo(t)
	out, err := exec.Command("git", "-C", dir, "log", "-L2,2:b.txt", "--format="+LineLogFormat, "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	h := ParseLineLog(out)
	if len(h) != 2 || h[0].ID != sh("rev-parse", "HEAD~1") || h[1].ID != sh("rev-parse", "HEAD~2") {
		t.Fatalf("history: %+v", h)
	}
	if h[0].Subject != "second" || h[0].Author != "Ana" || len(h[0].Parents) != 1 || len(h[0].Diff.Hunks) != 1 {
		t.Errorf("newest: %+v", h[0])
	}
	if d := h[0].Diff.Hunks[0]; !strings.Contains(strings.Join(d.Lines, "\n"), "+TWO") {
		t.Errorf("its change: %q", d.Lines)
	}
}
