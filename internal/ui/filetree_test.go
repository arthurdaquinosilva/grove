package ui

import (
	"strings"
	"testing"
)

// openCommit opens the files of the demo commit whose subject starts so.
func openCommit(t *testing.T, subject string) Model {
	t.Helper()
	m := press(demoModel(160, 40), "1").(Model)
	for i, c := range m.commits {
		if strings.HasPrefix(c.Subject, subject) {
			m.panes[tabGraph].cur.Pos = i
			mm, cmd := m.openFiles()
			return run(mm, cmd).(Model)
		}
	}
	t.Fatalf("no commit %q", subject)
	return m
}

// ` shows a commit's files as a tree; enter folds a directory; the file
// selected stays selected across the switch.
func TestCommitFilesTree(t *testing.T) {
	m := openCommit(t, "Merge branch 'feature/auth'")
	if len(m.fileRows()) == 0 {
		t.Fatalf("no files:\n%s", view(m))
	}
	m = press(m, "down").(Model)
	ch, _ := m.selectedChange()
	if ch == nil {
		t.Fatal("no file selected")
	}
	path := ch.Path
	m = press(m, "`").(Model)
	if v := view(m); !strings.Contains(v, "▾ internal/") {
		t.Fatalf("no tree:\n%s", v)
	}
	if ch, _ := m.selectedChange(); ch == nil || ch.Path != path {
		t.Fatalf("selected %v after `, want %s", ch, path)
	}
	m = press(m, "home").(Model)
	if m.selectedFileDir() != "internal" {
		t.Fatalf("first row is %+v", m.selectedFileRow())
	}
	if v := view(m); !strings.Contains(v, "files changed in it") {
		t.Errorf("a directory's detail does not list its files:\n%s", v)
	}
	n := len(m.fileRows())
	m = press(m, "enter").(Model)
	if len(m.fileRows()) != 1 || !strings.Contains(view(m), "▸ internal/") {
		t.Fatalf("enter did not fold internal/: %d rows, was %d", len(m.fileRows()), n)
	}
	m = press(m, "enter").(Model)
	if len(m.fileRows()) != n {
		t.Fatalf("enter did not unfold: %d rows, want %d", len(m.fileRows()), n)
	}
	m = press(m, "`").(Model)
	if strings.Contains(view(m), "▾ internal/") {
		t.Error("` did not return to the list")
	}
}
