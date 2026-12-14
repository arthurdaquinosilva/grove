package ui

import (
	"strings"
	"testing"
)

// The graph reads logMax commits at a time: moving near the end of those
// read reads logMax more, until there are no more.
func TestMoreHistory(t *testing.T) {
	defer func(n int) { logMax = n }(logMax)
	logMax = 5
	m := demoModel(120, 20)
	if m.tab != tabGraph || len(m.commits) != 5 || !strings.Contains(view(m), "newest 5, more as you scroll") {
		t.Fatalf("%d commits first:\n%s", len(m.commits), view(m))
	}
	for _, want := range []int{10, 15, 18, 18} {
		m = press(m, "end").(Model)
		if len(m.commits) != want {
			t.Fatalf("after end: %d commits, want %d", len(m.commits), want)
		}
	}
	if m.selectedCommitID() != m.commits[len(m.commits)-1].ID && len(m.commits) == 18 {
		// end selects the last commit read; once all are read, the oldest.
		m = press(m, "end").(Model)
	}
	if got := m.commits[len(m.commits)-1].Subject; got != "Initial commit" {
		t.Errorf("the oldest read: %q", got)
	}
	if strings.Contains(view(m), "more as you scroll") {
		t.Error("still says there is more")
	}
}
