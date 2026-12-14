package ui

import (
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/grove/internal/git"
)

// b blames a file (the work tree's version from Changes, a commit's from
// its files); enter shows a line's commit in the graph, L its history, [
// the file before that commit, esc steps back.
func TestBlame(t *testing.T) {
	s := newSandbox(t)
	s.commit("a.txt", "one\ntwo\n", "first")
	s.commit("a.txt", "one\nTWO\nthree\n", "second")
	s.write("a.txt", "one\nTWO\nthree\nfour\n")
	first, second := s.git("rev-parse", "HEAD~1"), s.git("rev-parse", "HEAD")

	m := press(s.model(), "2", "b")
	bv := m.(Model).blame
	if bv == nil || bv.loading || bv.err != nil {
		t.Fatalf("no blame: %+v\n%s", bv, view(m))
	}
	if got := len(bv.b.Lines); got != 4 {
		t.Fatalf("%d lines", got)
	}
	want := []string{first, second, second, git.Uncommitted}
	for i, l := range bv.b.Lines {
		if l.Commit != want[i] {
			t.Errorf("line %d: %s, want %s", i+1, git.Short(l.Commit), git.Short(want[i]))
		}
	}
	v := view(m)
	for _, w := range []string{"Blame a.txt · the work tree", "not yet", git.Short(first), "TWO"} {
		if !strings.Contains(v, w) {
			t.Errorf("the blame lacks %q:\n%s", w, v)
		}
	}

	// The history of line 2: second changed it, first added it.
	m = press(m, "down", "L")
	h := m.(Model).blame.hist
	if h == nil || h.loading || h.err != nil || len(h.changes) != 2 || h.changes[0].ID != second || h.changes[1].ID != first {
		t.Fatalf("history: %+v\n%s", h, view(m))
	}
	if !strings.Contains(view(m), "History of line 2") {
		t.Errorf("no history card:\n%s", view(m))
	}
	m = press(m, "esc")
	if m.(Model).blame.hist != nil {
		t.Fatal("esc did not leave the history")
	}

	// [ blames the file as it was before second: line 2 is "two", by first.
	m = press(m, "[")
	bv = m.(Model).blame
	if bv.rev != first || len(bv.b.Lines) != 2 || bv.b.Lines[1].Text != "two" {
		t.Fatalf("before second: rev %s, %+v", git.Short(bv.rev), bv.b.Lines)
	}
	m = press(m, "esc")
	if bv = m.(Model).blame; bv == nil || bv.rev != "" {
		t.Fatalf("esc did not go back to the work tree's blame: %+v", bv)
	}

	// enter on line 2 shows second in the graph.
	m = press(m, "enter")
	mm := m.(Model)
	if mm.blame != nil || mm.tab != tabGraph || mm.selectedCommitID() != second {
		t.Fatalf("enter: blame %v, tab %d, selected %s", mm.blame != nil, mm.tab, git.Short(mm.selectedCommitID()))
	}

	// From a commit's files: b blames the commit's version.
	m = press(m, "enter", "b")
	bv = m.(Model).blame
	if bv == nil || bv.rev != second || bv.path != "a.txt" || len(bv.b.Lines) != 3 {
		t.Fatalf("commit blame: %+v", bv)
	}
	noFailure(t, m)
}

// ctrl+s t narrows the graph to the commits that added or removed a text
// (git log -S): not those that only kept it.
func TestFilterByText(t *testing.T) {
	s := newSandbox(t)
	s.commit("a.txt", "hay\n", "no needle yet")
	s.commit("a.txt", "hay\nneedle\n", "add the needle")
	s.commit("b.txt", "other\n", "elsewhere, the needle stays")
	s.commit("a.txt", "hay\n", "remove the needle")
	m := press(s.model(), "1", "ctrl+s", "t")
	m = typeText(m, "needle")
	m = press(m, "enter")
	var got []string
	for _, c := range m.(Model).commits {
		got = append(got, c.Subject)
	}
	if strings.Join(got, ",") != "remove the needle,add the needle" {
		t.Errorf("filtered to %q", got)
	}
	if !strings.Contains(view(m), `adding or removing "needle"`) {
		t.Errorf("the graph does not say what it is filtered by:\n%s", view(m))
	}
}
