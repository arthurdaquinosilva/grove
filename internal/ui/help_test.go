package ui

import (
	"strings"
	"testing"
)

// The help scrolls to its last line, and a shows every view's keys.
func TestHelpScrolls(t *testing.T) {
	m := press(demoModel(120, 24), "1", "?").(Model)
	if !strings.Contains(view(m), "Graph (commits)") || strings.Contains(view(m), "Reflog and Stash") {
		t.Fatalf("the Graph's help is not the Graph's:\n%s", view(m))
	}
	m = press(m, "a").(Model)
	if !m.helpAll {
		t.Fatal("a did not switch to every view's keys")
	}
	n := m.helpLen()
	if !strings.Contains(view(m), " of ") {
		t.Fatalf("all the keys fit in 120x24 (%d lines): the test needs a smaller screen", n)
	}
	m = press(m, "end").(Model)
	v := view(m)
	if !strings.Contains(v, "q ctrl+c") && !strings.Contains(v, "command grove runs") {
		t.Errorf("end does not reach the help's last lines:\n%s", v)
	}
	m = press(m, "home", "a").(Model)
	if m.helpOff != 0 || m.helpAll {
		t.Errorf("home and a: offset %d, all %v", m.helpOff, m.helpAll)
	}
	m = press(m, "esc", "?").(Model)
	if !m.help || m.helpOff != 0 {
		t.Errorf("? opens the help at its top: help %v, offset %d", m.help, m.helpOff)
	}
}
