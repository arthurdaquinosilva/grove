package ui

import (
	"strings"
	"testing"
)

// In the dots graph, selecting a commit dims those unrelated to it: not
// what it builds on, and not built on it. With lines, nothing is dimmed.
func TestRelatedCommits(t *testing.T) {
	m := press(demoModelWith(160, 40, Options{Dots: true}), "1").(Model)
	for i, c := range m.commits {
		if strings.HasPrefix(c.Subject, "Hash passwords") {
			m.panes[tabGraph].cur.Pos = i
		}
	}
	rel := m.related()
	want := map[string]bool{
		"Hash passwords with argon2id":     true, // itself
		"Add login handler":                true, // its parent
		"Add session cookies":              true, // its child
		"Merge branch 'feature/auth'":      true, // merges it
		"Retry failed health checks twice": true, // built on the merge
		"Initial commit":                   true,
		"Bump dependencies":                false, // main, beside the branch
		"Fix race in cache eviction":       false,
	}
	for i, c := range m.commits {
		if w, ok := want[c.Subject]; ok && rel[i] != w {
			t.Errorf("%q: related %v, want %v", c.Subject, rel[i], w)
		}
	}
	m.lines = true
	if m.related() != nil {
		t.Error("the graph with lines dims commits")
	}
}
