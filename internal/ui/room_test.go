package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A short list of paths leaves the room to the diff beside it; the graph,
// whose messages want the room, keeps its share.
func TestListLeavesRoomToDetail(t *testing.T) {
	for _, w := range []int{120, 160, 220} {
		m := press(demoModel(w, 40), "2").(Model)
		bw, _ := m.bodySize()
		lw, dw := m.split(bw)
		if dw <= lw {
			t.Errorf("%d wide: Changes list %d, detail %d: the diff should get more", w, lw, dw)
		}
		if t2, _ := m.changesSpec(); lw < min(t2.Width(), bw*56/100-2) {
			t.Errorf("%d wide: the list (%d) is narrower than its paths need (%d)", w, lw, t2.Width())
		}
		g := press(demoModel(w, 40), "1").(Model)
		if gl, gd := g.split(bw); gl <= gd {
			t.Errorf("%d wide: graph list %d, detail %d: the graph should keep its share", w, gl, gd)
		}
	}
}

// An untracked file's diff takes the card's whole width, and its note
// ("untracked: git does not know it yet") is never cut.
func TestUntrackedFileUsesTheWidth(t *testing.T) {
	for _, w := range []int{100, 120, 160} {
		m := press(demoModel(w, 40), "2", "end")
		full := ansi.Strip(press(m, "enter").View())
		for _, got := range []string{ansi.Strip(m.View()), full} {
			if strings.Contains(got, "Three versions") && !strings.Contains(got, "untracked: git does not know it yet") {
				t.Errorf("%d wide: the untracked note is cut:\n%s", w, got)
			}
		}
		if !strings.Contains(full, "untracked: git does not know it yet") {
			t.Errorf("%d wide: the open diff lacks the note:\n%s", w, full)
		}
		for _, l := range strings.Split(full, "\n") {
			if strings.Contains(l, "+ - ask Dana about histogram buckets") && strings.Index(l, "+ -") > w/3 {
				t.Errorf("%d wide: the new file is drawn on the right half only:\n%s", w, l)
			}
		}
	}
}
