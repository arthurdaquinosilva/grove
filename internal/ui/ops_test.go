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

// sandbox is a real repository for driving grove through its keys.
type sandbox struct {
	t   *testing.T
	dir string
}

func newSandbox(t *testing.T) *sandbox {
	if testing.Short() {
		t.Skip("runs git")
	}
	t.Helper()
	s := &sandbox{t, t.TempDir()}
	for _, kv := range [][2]string{{"GIT_AUTHOR_NAME", "t"}, {"GIT_AUTHOR_EMAIL", "t@t"}, {"GIT_COMMITTER_NAME", "t"},
		{"GIT_COMMITTER_EMAIL", "t@t"}, {"GIT_CONFIG_GLOBAL", os.DevNull}, {"GIT_CONFIG_NOSYSTEM", "1"}} {
		t.Setenv(kv[0], kv[1])
	}
	s.git("init", "-q")
	s.git("symbolic-ref", "HEAD", "refs/heads/main")
	return s
}

func (s *sandbox) git(args ...string) string {
	s.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", s.dir}, args...)...).CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (s *sandbox) write(name, text string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) commit(name, text, msg string) {
	s.write(name, text)
	s.git("add", name)
	s.git("commit", "-q", "-m", msg)
}

func (s *sandbox) model() tea.Model {
	s.t.Helper()
	src, _, err := repo.Open(s.dir)
	if err != nil {
		s.t.Fatal(err)
	}
	var m tea.Model = New(Options{Source: src, Interval: -1, Settle: -1})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	return run(m, m.Init())
}

// typeText types s, a key per rune.
func typeText(m tea.Model, s string) tea.Model {
	for _, r := range s {
		m = press(m, string(r))
	}
	return m
}

func noFailure(t *testing.T, m tea.Model) {
	t.Helper()
	if f := m.(Model).failure; f != nil {
		t.Fatalf("%s failed:\n%s", f.cmd, f.out)
	}
}

func TestCommitFromTheCommitBox(t *testing.T) {
	s := newSandbox(t)
	s.commit("a", "1\n", "first")
	s.write("a", "1\n2\n")
	s.write("b", "new\n")
	m := press(s.model(), "2", "c")
	if !strings.Contains(m.View(), "Nothing is staged") {
		t.Fatalf("no question:\n%s", m.View())
	}
	m = press(m, "y")
	m = typeText(m, "Second commit")
	m = press(m, "enter")
	noFailure(t, m)
	if got := s.git("log", "-1", "--format=%s"); got != "Second commit" {
		t.Errorf("last commit %q", got)
	}
	if st := s.git("status", "--porcelain"); st != "" {
		t.Errorf("left %q", st)
	}
	if !strings.Contains(m.View(), "committed Second commit") {
		t.Errorf("no note:\n%s", m.View())
	}
}

func TestStageOneLine(t *testing.T) {
	s := newSandbox(t)
	s.commit("f", "a\nb\nc\n", "first")
	s.write("f", "a\nB\nc\nd\n")
	// The diff's changed lines: -b, +B, +d. Stage +d alone.
	m := press(s.model(), "2", "enter", "down", "down", " ")
	noFailure(t, m)
	if got := s.git("show", ":f"); got != "a\nb\nc\nd" {
		t.Errorf("index has %q", got)
	}
	// Now the staged section comes first: unstage its only line.
	m = press(m, "home", "up", "up", "up", " ")
	noFailure(t, m)
	if got := s.git("diff", "--cached", "--stat"); got != "" {
		t.Errorf("still staged: %q", got)
	}
}

func TestSquashAndUndoFromTheGraph(t *testing.T) {
	s := newSandbox(t)
	s.commit("a", "1\n", "first")
	s.commit("a", "2\n", "second")
	s.commit("a", "3\n", "third")
	before := s.git("rev-parse", "HEAD")
	m := press(s.model(), "1", "f") // fixup the newest commit into its parent
	if !strings.Contains(m.View(), "?") || m.(Model).question == nil {
		t.Fatalf("no question:\n%s", m.View())
	}
	m = press(m, "y")
	noFailure(t, m)
	if got := s.git("log", "--format=%s"); got != "second\nfirst" {
		t.Fatalf("after fixup: %q", got)
	}
	if got := s.git("show", "HEAD:a"); got != "3" {
		t.Errorf("the fixup lost its change: %q", got)
	}
	// Undoing a rewrite is a hard reset: grove previews it first.
	m = press(m, "z")
	if m.(Model).plan == nil {
		t.Fatalf("no preview:\n%s", m.View())
	}
	m = press(m, "enter")
	noFailure(t, m)
	if got := s.git("rev-parse", "HEAD"); got != before {
		t.Errorf("undo left HEAD at %s, want %s\n%s\n%s", got, before, s.git("reflog", "-5"), m.View())
	}
	if got := s.git("symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Errorf("undo left HEAD on %q", got)
	}
}

func TestBranchCheckoutAndUndo(t *testing.T) {
	s := newSandbox(t)
	s.commit("a", "1\n", "first")
	s.git("branch", "other")
	s.commit("a", "2\n", "second")
	m := press(s.model(), "3", "down", " ")
	noFailure(t, m)
	if got := s.git("symbolic-ref", "--short", "HEAD"); got != "other" {
		t.Fatalf("on %q", got)
	}
	m = press(m, "z")
	if m.(Model).question != nil {
		m = press(m, "y")
	}
	noFailure(t, m)
	if got := s.git("symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Errorf("undo left HEAD on %q", got)
	}
	m = press(m, "Z")
	if m.(Model).question != nil {
		m = press(m, "y")
	}
	noFailure(t, m)
	if got := s.git("symbolic-ref", "--short", "HEAD"); got != "other" {
		t.Errorf("redo left HEAD on %q\n%s", got, s.git("reflog", "-5"))
	}
}

func TestStashRoundTrip(t *testing.T) {
	s := newSandbox(t)
	s.commit("a", "1\n", "first")
	s.write("a", "changed\n")
	m := press(s.model(), "2", "s")
	m = typeText(m, "keep this")
	m = press(m, "enter")
	noFailure(t, m)
	if got := s.git("stash", "list"); !strings.Contains(got, "keep this") {
		t.Fatalf("stash list %q", got)
	}
	m = press(m, "5", "g")
	noFailure(t, m)
	if got := s.git("stash", "list"); got != "" {
		t.Errorf("pop left %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, "a")); string(b) != "changed\n" {
		t.Errorf("a is %q", b)
	}
}

func TestResolveAConflict(t *testing.T) {
	s := newSandbox(t)
	s.commit("f", "base\n", "first")
	s.git("checkout", "-q", "-b", "other")
	s.commit("f", "theirs\n", "theirs")
	s.git("checkout", "-q", "main")
	s.commit("f", "ours\n", "ours")
	if out, err := exec.Command("git", "-C", s.dir, "merge", "other").CombinedOutput(); err == nil {
		t.Fatalf("merge did not conflict:\n%s", out)
	}
	m := press(s.model(), "2", "enter")
	if !strings.Contains(m.View(), "Conflict 1 of 1") {
		t.Fatalf("no conflict:\n%s", m.View())
	}
	m = press(m, "b")
	noFailure(t, m)
	if b, _ := os.ReadFile(filepath.Join(s.dir, "f")); string(b) != "ours\ntheirs\n" {
		t.Errorf("f is %q", b)
	}
	if got := s.git("diff", "--name-only", "--diff-filter=U"); got != "" {
		t.Errorf("still unmerged: %q", got)
	}
	m = press(m, "esc", "m") // continue the merge
	if m.(Model).menu == nil {
		t.Fatalf("no merge menu:\n%s", m.View())
	}
	m = press(m, "c")
	noFailure(t, m)
	if got := s.git("rev-list", "--parents", "-1", "HEAD"); len(strings.Fields(got)) != 3 {
		t.Errorf("HEAD is not a merge: %q", got)
	}
}

// As in lazygit: enter on a commit lists its files, enter on a file shows
// its diff, esc steps back.
func TestCommitFilesAndDiff(t *testing.T) {
	s := newSandbox(t)
	s.commit("a.txt", "one\n", "first")
	s.write("a.txt", "one\ntwo\n")
	s.write("b.txt", "bee\n")
	s.git("add", ".")
	s.git("commit", "-q", "-m", "second")
	m := press(s.model(), "1", "enter")
	f := m.(Model).cfiles[tabGraph]
	if !f.open || f.focus {
		t.Fatalf("enter did not open the files: %+v", f)
	}
	frame := m.View()
	for _, want := range []string{"Files", "a.txt", "b.txt", "+two"} {
		if !strings.Contains(frame, want) {
			t.Errorf("files view lacks %q:\n%s", want, frame)
		}
	}
	m = press(m, "down")
	if !strings.Contains(m.View(), "+bee") {
		t.Errorf("no diff of b.txt:\n%s", m.View())
	}
	m = press(m, "enter")
	if !m.(Model).cfiles[tabGraph].focus {
		t.Error("enter on a file should focus its diff")
	}
	m = press(m, "esc")
	if f := m.(Model).cfiles[tabGraph]; !f.open || f.focus {
		t.Errorf("first esc: %+v", f)
	}
	m = press(m, "esc")
	if m.(Model).cfiles[tabGraph].open {
		t.Error("second esc should go back to the commits")
	}
	// The root commit's files, against nothing.
	m = press(m, "down", "enter")
	if !strings.Contains(m.View(), "+one") {
		t.Errorf("no diff in the root commit:\n%s", m.View())
	}
}
