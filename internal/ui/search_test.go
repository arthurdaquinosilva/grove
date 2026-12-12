package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

func selectedSubject(m tea.Model) string {
	mm := m.(Model)
	id := mm.selectedCommitID()
	return mm.commits[mm.index[id]].Subject
}

func TestSearchTheGraph(t *testing.T) {
	var m tea.Model = demoModel(120, 40)
	m = press(m, "/")
	m = typeText(m, "health")
	m = press(m, "enter")
	if got := selectedSubject(m); got != "Retry failed health checks twice" {
		t.Fatalf("first match: %q", got)
	}
	first := m.(Model).panes[tabGraph].cur.Pos
	m = press(m, "n")
	if m.(Model).panes[tabGraph].cur.Pos <= first {
		t.Fatalf("n did not move down: %d", m.(Model).panes[tabGraph].cur.Pos)
	}
	m = press(m, "N")
	if m.(Model).panes[tabGraph].cur.Pos != first {
		t.Fatalf("N did not come back: %d", m.(Model).panes[tabGraph].cur.Pos)
	}
	// N from the first match wraps to the last.
	m = press(m, "N")
	if m.(Model).panes[tabGraph].cur.Pos <= first {
		t.Fatalf("N did not wrap: %d", m.(Model).panes[tabGraph].cur.Pos)
	}
	// esc ends the search: n is a new branch again.
	m = press(m, "esc")
	if m.(Model).search != nil {
		t.Fatal("esc kept the search")
	}
	m = press(m, "n")
	if m.(Model).prompt == nil {
		t.Fatal("n after the search did not ask for a branch name")
	}
}

func TestSearchNoMatchAndOtherLists(t *testing.T) {
	var m tea.Model = demoModel(120, 40)
	m = press(m, "3", "/")
	m = typeText(m, "metrics")
	m = press(m, "enter")
	if got := m.(Model).selectedRefName(); got != "refs/heads/feature/metrics" {
		t.Fatalf("branch match: %q", got)
	}
	m = press(m, "/")
	m = typeText(m, "zzz-nothing")
	m = press(m, "enter")
	if !m.(Model).noteErr {
		t.Fatal("no note for a search without a match")
	}
	// A commit's files, then its diff.
	m = press(m, "esc", "1", "enter", "/")
	m = typeText(m, "go")
	m = press(m, "enter")
	if m.(Model).search == nil || !m.(Model).search.files {
		t.Fatal("search did not apply to the commit's files")
	}
}

func TestFilterTheGraph(t *testing.T) {
	var m tea.Model = demoModel(120, 40)
	all := len(m.(Model).commits)
	m = press(m, "ctrl+s", "a")
	mm := m.(Model)
	p := *mm.prompt
	p.in.SetValue("")
	mm.prompt = &p
	m = typeText(mm, "dana")
	m = press(m, "enter")
	got := m.(Model).commits
	if len(got) == 0 || len(got) >= all {
		t.Fatalf("author filter kept %d of %d", len(got), all)
	}
	ids := map[string]bool{}
	for _, c := range got {
		ids[c.ID] = true
		if !strings.Contains(strings.ToLower(c.Author+c.Email), "dana") {
			t.Fatalf("kept %s by %s", c.Subject, c.Author)
		}
	}
	for _, c := range got {
		for _, p := range c.Parents {
			if !ids[p] {
				t.Fatalf("%s has a parent the filter dropped", c.Subject)
			}
		}
	}
	if !strings.Contains(view(m), "by dana") {
		t.Fatal("the graph does not say it is filtered")
	}
	m = press(m, "esc")
	if len(m.(Model).commits) != all {
		t.Fatalf("esc left %d of %d", len(m.(Model).commits), all)
	}
}

func TestCompareTwoCommits(t *testing.T) {
	var m tea.Model = demoModel(120, 40)
	m = press(m, "end", "W")
	base := m.(Model).compare
	if base == "" || !strings.Contains(view(m), "⇔ compare") {
		t.Fatal("W did not mark the commit")
	}
	m = press(m, "<", "enter")
	f := m.(Model).cfiles[tabGraph]
	if !f.open || f.from != base {
		t.Fatalf("enter did not compare: %+v", f)
	}
	_, chs := m.(Model).filesDetail()
	if len(chs) < 3 {
		t.Fatalf("compare listed %d files", len(chs))
	}
	if !strings.Contains(view(m), git.Short(base)+" → ") {
		t.Fatal("the files card does not say what it compares")
	}
	m = press(m, "esc", "esc")
	if m.(Model).compare != "" {
		t.Fatal("esc did not stop comparing")
	}
}

func TestDiffOptions(t *testing.T) {
	var m tea.Model = demoModel(120, 40)
	m = press(m, "1", "down", "enter", "enter", "}", "}")
	if got := m.(Model).diffOpt.Context; got != 5 {
		t.Fatalf("context %d", got)
	}
	m = press(m, "ctrl+w")
	if !m.(Model).diffOpt.IgnoreSpace || !strings.Contains(view(m), "-w -U5") {
		t.Fatal("whitespace option not shown")
	}
	m = press(m, "{", "{", "ctrl+w")
	if m.(Model).diffOpt != (repo.DiffOptions{}) {
		t.Fatalf("back to git's defaults: %+v", m.(Model).diffOpt)
	}
}

func TestFilterChanges(t *testing.T) {
	var m tea.Model = demoModel(120, 40)
	m = press(m, "2")
	all := len(m.(Model).files())
	for _, c := range []struct {
		key  string
		keep func(git.FileStatus) bool
	}{
		{"s", git.FileStatus.HasStaged},
		{"u", git.FileStatus.HasUnstaged},
		{"n", func(f git.FileStatus) bool { return f.Kind == git.Untracked }},
		{"t", func(f git.FileStatus) bool { return f.Kind != git.Untracked }},
	} {
		m = press(m, "ctrl+b", c.key)
		fs := m.(Model).files()
		if len(fs) == 0 || len(fs) >= all {
			t.Fatalf("%s kept %d of %d", c.key, len(fs), all)
		}
		for _, f := range fs {
			if !c.keep(f) && !f.Conflicted() {
				t.Fatalf("%s kept %s", c.key, f.Path)
			}
		}
	}
	if !strings.Contains(view(m), "▼ tracked") {
		t.Fatal("the filter is not shown")
	}
	m = press(m, "ctrl+b", "a")
	if len(m.(Model).files()) != all {
		t.Fatal("a did not show every file")
	}
}

func TestSortBranches(t *testing.T) {
	var m tea.Model = demoModel(120, 40)
	m = press(m, "3", "s", "d")
	refs := m.(Model).branchRefs()
	if refs[0].Short != "main" {
		t.Fatalf("current branch not first: %s", refs[0].Short)
	}
	for i := 2; i < len(refs); i++ {
		if refs[i].Time.After(refs[i-1].Time) {
			t.Fatalf("not newest first: %s before %s", refs[i-1].Short, refs[i].Short)
		}
	}
	m = press(m, "s", "n")
	if m.(Model).recentFirst {
		t.Fatal("still by date")
	}
}

func TestBlameRanges(t *testing.T) {
	d := git.ParseDiff([]byte("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -3,4 +3,4 @@\n c\n-x\n-y\n+X\n c\n-z\n@@ -20,1 +20,3 @@\n c\n+n\n+m\n@@ -0,0 +1 @@\n+top\n"))
	if got := fmt.Sprint(blameRanges(d)); got != "[[4 2] [7 1] [20 1]]" {
		t.Fatalf("%s", got)
	}
}
