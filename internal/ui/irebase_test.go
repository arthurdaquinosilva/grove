package ui

import (
	"strings"
	"testing"
)

// i plans several edits at once; enter runs them as one rebase.
func TestInteractiveRebaseMode(t *testing.T) {
	s := newSandbox(t)
	for _, n := range []string{"a", "b", "c", "d"} {
		s.commit(n, n+"\n", n)
	}
	a := s.git("rev-parse", "HEAD~3")
	m := press(s.model(), "1")
	m = selectWhere(t, m, func(m Model) bool { return m.selectedCommitID() == a })
	m = press(m, "i")
	ir := m.(Model).irebase
	if ir == nil || len(ir.steps) != 4 {
		t.Fatalf("no plan: %+v\n%s", ir, view(m))
	}
	if !strings.Contains(view(m), "The to-do list git will get") {
		t.Fatalf("the mode is not shown:\n%s", view(m))
	}
	// Newest first: d, c, b, a. Drop d, fix c up into b, reword b.
	m = press(m, "home", "d", "down", "f", "down", "r")
	if m.(Model).commit == nil {
		t.Fatalf("r did not open the commit box:\n%s", view(m))
	}
	m = typeText(m, " v2")
	m = press(m, "enter")
	if got := m.(Model).irebase.steps[2]; got.Action != "reword" || !strings.Contains(got.Message, "v2") {
		t.Fatalf("b's step: %+v", got)
	}
	if s.git("rev-parse", "HEAD") != s.git("rev-parse", "main") || strings.Contains(s.git("log", "--format=%s"), "v2") {
		t.Fatal("the plan changed the repository before enter")
	}
	m = press(m, "enter")
	if m.(Model).question == nil {
		t.Fatalf("enter did not ask first:\n%s", view(m))
	}
	m = press(m, "y")
	noFailure(t, m)
	if got := s.git("log", "--format=%s", "--reverse"); !strings.HasPrefix(got, "a\nb") || !strings.Contains(got, "v2") || strings.Count(got, "\n") != 1 {
		t.Errorf("subjects after: %q", got)
	}
	if files := s.git("ls-tree", "--name-only", "HEAD"); files != "a\nb\nc" {
		t.Errorf("files after: %q", files)
	}
	if m.(Model).irebase != nil {
		t.Error("the mode is still on after running")
	}
}

// esc leaves the mode without changing anything.
func TestInteractiveRebaseCancel(t *testing.T) {
	m := press(demoModel(160, 40), "1", "down", "i")
	if m.(Model).irebase == nil {
		t.Fatalf("no plan:\n%s", view(m))
	}
	m = press(m, "d", "esc")
	if m.(Model).irebase != nil {
		t.Fatal("esc did not cancel")
	}
}

// A commit outside HEAD's history is refused, with a reason.
func TestInteractiveRebaseRefuses(t *testing.T) {
	m := press(demoModel(160, 40), "1", "down", "down", "i")
	if m.(Model).irebase != nil || !strings.Contains(view(m), "not in the current branch") {
		t.Fatalf("not refused:\n%s", view(m))
	}
}
