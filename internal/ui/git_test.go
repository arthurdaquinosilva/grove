package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/repo"
)

// More edits to a file that is already modified leave its status line as
// it was: the diff must still follow the work tree.
func TestDiffFollowsTheWorkTree(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(cmd.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	file := filepath.Join(dir, "f.txt")
	write := func(s string) {
		if err := os.WriteFile(file, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	git("symbolic-ref", "HEAD", "refs/heads/main")
	write("one\n")
	git("add", ".")
	git("commit", "-q", "-m", "first")
	write("one\ntwo\n")
	src, _, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = New(Options{Source: src, Interval: -1})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m = run(m, m.Init())
	m = press(m, "2")
	if f := m.View(); !strings.Contains(f, "+two") {
		t.Fatalf("no diff:\n%s", f)
	}
	write("one\ntwo\nthree\n")
	_, cmd := m.Update(tickMsg{})
	m = run(m, cmd)
	m = run(m, m.(Model).ensure())
	if f := m.View(); !strings.Contains(f, "+three") {
		t.Errorf("the diff did not follow the work tree:\n%s", f)
	}
}
