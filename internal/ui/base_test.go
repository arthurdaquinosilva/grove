package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// selectWhere presses down until ok, or fails.
func selectWhere(t *testing.T, m tea.Model, ok func(Model) bool) tea.Model {
	t.Helper()
	for i := 0; i < 50; i++ {
		if ok(m.(Model)) {
			return m
		}
		m = press(m, "down")
	}
	t.Fatal("not found")
	return m
}

// B marks a base; r on a branch then replays only the commits above it,
// as git rebase --onto, previewed first.
func TestRebaseAboveMarkedBase(t *testing.T) {
	s := newSandbox(t)
	s.commit("root", "1\n", "root")
	s.git("branch", "feature")
	s.commit("m", "1\n", "main work")
	s.git("checkout", "-q", "feature")
	s.commit("f1", "1\n", "f1")
	f1 := s.git("rev-parse", "HEAD")
	s.commit("f2", "1\n", "f2")
	s.commit("f3", "1\n", "f3")

	m := press(s.model(), "1")
	m = selectWhere(t, m, func(m Model) bool { return m.selectedCommitID() == f1 })
	m = press(m, "B")
	if m.(Model).base != f1 || !strings.Contains(view(m), "◆ base") {
		t.Fatalf("B did not mark f1:\n%s", view(m))
	}
	m = press(m, "3")
	m = selectWhere(t, m, func(m Model) bool { return m.selectedRefName() == "refs/heads/main" })
	m = press(m, "r")
	pv := m.(Model).plan
	if pv == nil || pv.err != nil {
		t.Fatalf("no preview: %+v", pv)
	}
	if pv.p.Created != 2 || !strings.Contains(pv.p.Command, "--onto") {
		t.Fatalf("preview: %d new commits, command %q", pv.p.Created, pv.p.Command)
	}
	m = press(m, "enter")
	noFailure(t, m)
	if got := s.git("log", "--format=%s", "main..feature"); got != "f3\nf2" {
		t.Errorf("feature above main: %q", got)
	}
	if files := s.git("ls-tree", "--name-only", "HEAD"); strings.Contains(files, "f1") || !strings.Contains(files, "m") {
		t.Errorf("files at HEAD: %q", files)
	}
	if m.(Model).base != "" {
		t.Error("the base is still marked after the rebase")
	}
}
