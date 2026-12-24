package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/frametest"
	"github.com/arthurdaquinosilva/tuikit/style"
)

// The selection steps through every commit, never onto a line joining
// lanes, and stays in view in a short window, down and back up.
func TestGraphLinesSelection(t *testing.T) {
	m := press(demoModelWith(120, 20, Options{}), "1").(Model)
	if len(m.glines) <= len(m.commits) {
		t.Fatalf("the demo graph has no lines joining lanes: %d lines, %d commits", len(m.glines), len(m.commits))
	}
	check := func(i int) {
		t.Helper()
		if got := m.panes[tabGraph].cur.Pos; got != i {
			t.Fatalf("selected %d, want %d", got, i)
		}
		c := m.graphCursor(m.panes[tabGraph].cur)
		if own := m.lineOf[i]; own < c.Offset || own >= c.Offset+m.listRows() {
			t.Fatalf("commit %d: its line %d is outside lines %d–%d", i, own, c.Offset, c.Offset+m.listRows()-1)
		}
		if s := repo.Clean(m.commits[i].Subject)[:8]; !strings.Contains(view(m), s) {
			t.Fatalf("commit %d (%s) is selected but not in view:\n%s", i, s, view(m))
		}
	}
	for i := range m.commits {
		check(i)
		m = press(m, "down").(Model)
	}
	for i := len(m.commits) - 1; i >= 0; i-- {
		check(i)
		m = press(m, "up").(Model)
	}
	m = press(m, "end").(Model)
	check(len(m.commits) - 1)
	m = press(m, "home").(Model)
	check(0)
}

// A click on a line joining lanes selects nothing; on a commit's line,
// that commit.
func TestGraphLinesClick(t *testing.T) {
	for _, cards := range style.CardStyles() {
		t.Run(cards, func(t *testing.T) {
			frametest.WithCards(t, cards)
			testGraphLinesClick(t)
		})
	}
}

func testGraphLinesClick(t *testing.T) {
	m := press(demoModelWith(160, 40, Options{}), "1").(Model)
	first, _, _ := m.tableGeometry()
	join, own := -1, -1
	for l, gl := range m.glines {
		if !gl.own && join < 0 {
			join = l
		}
		if gl.own && join >= 0 && own < 0 {
			own = l
		}
	}
	if join < 0 || own < 0 || own >= m.listRows() {
		t.Fatalf("no line joining lanes in view: join %d, own %d", join, own)
	}
	click := func(l int) Model {
		got, _ := m.Update(tea.MouseMsg{X: 10, Y: first + l, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		return got.(Model)
	}
	if got := click(join).panes[tabGraph].cur.Pos; got != 0 {
		t.Errorf("a click on a joining line selected %d", got)
	}
	if got, want := click(own).panes[tabGraph].cur.Pos, m.glines[own].commit; got != want {
		t.Errorf("a click on commit %d's line selected %d", want, got)
	}
}

// The Graph's "1–10 of 18" counts commits, not lines.
func TestGraphCountsCommits(t *testing.T) {
	m := press(demoModelWith(120, 20, Options{}), "1").(Model)
	for i := range m.commits {
		c := m.graphCursor(m.panes[tabGraph].cur)
		last := min(len(m.glines), c.Offset+m.listRows()) - 1
		from, to, total := m.graphCount(c.Offset, last)
		if total != len(m.commits) {
			t.Fatalf("total %d, want %d commits", total, len(m.commits))
		}
		var want []int
		for l := c.Offset; l <= last; l++ {
			if m.glines[l].own {
				want = append(want, m.glines[l].commit+1)
			}
		}
		if from != want[0] || to != want[len(want)-1] {
			t.Fatalf("commit %d: %d–%d, want %d–%d", i, from, to, want[0], want[len(want)-1])
		}
		m = press(m, "down").(Model)
	}
	if v := view(m); !strings.Contains(v, fmt.Sprintf("of %d", len(m.commits))) {
		t.Errorf("the info does not count commits:\n%s", v)
	}
}

// With graph = "dots" the graph is dots alone: a line per commit, each dot
// in its lane, and no line drawn anywhere in the graph column.
func TestGraphDots(t *testing.T) {
	m := press(demoModelWith(120, 40, Options{Dots: true}), "1").(Model)
	if len(m.glines) != len(m.commits) {
		t.Fatalf("%d lines for %d commits", len(m.glines), len(m.commits))
	}
	cols := map[int]bool{}
	for _, gl := range m.glines {
		for x, c := range gl.cells {
			switch {
			case c.Node:
				cols[x] = true
			case c.Dirs != 0:
				t.Fatalf("commit %d: a line at %d", gl.commit, x)
			}
		}
	}
	if len(cols) < 3 {
		t.Errorf("the dots are in %d lanes; the demo has more", len(cols))
	}
	for _, l := range strings.Split(view(m), "\n") {
		if strings.ContainsAny(l, "├┤╭╮╰╯─") && strings.Contains(l, "●") {
			t.Errorf("a line beside a dot: %q", l)
		}
	}
}

// graph_dot changes the graph's dots, dimmed ones included, and nothing
// else: HEAD stays ◉, and every line keeps its place.
func TestGraphDotSetting(t *testing.T) {
	const dot = "\uE1CF"
	for _, dots := range []bool{false, true} {
		table := func(o Options) string {
			o.Dots = dots
			m := press(demoModelWith(120, 40, o), "1").(Model)
			return ansi.Strip(m.graphTable(100, 30))
		}
		plain, set := table(Options{}), table(Options{Dot: dot})
		if !strings.Contains(plain, "●") || !strings.Contains(plain, "◉") {
			t.Fatalf("the graph lacks a dot:\n%s", plain)
		}
		if want := strings.ReplaceAll(plain, "●", dot); set != want {
			t.Errorf("got:\n%s\nwant:\n%s", set, want)
		}
	}
}
