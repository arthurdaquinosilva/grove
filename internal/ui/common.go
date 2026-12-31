package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/graph"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// sideBySide is the narrowest body that shows a list and its detail next
// to each other; narrower, the detail opens over the list.
const sideBySide = 100

// split divides a body w wide into the list and the detail. The list
// takes 56% at most, but no more than its rows need (Table.Width), down to
// 30%: a short list of paths leaves the room to the diff beside it, where
// lines are long. A list that needs the room, as the graph's messages do,
// keeps its 56%.
func (m Model) split(w int) (list, detail int) {
	list = layout.Split(w-layout.GapX, 0.56, 0.44)[0]
	if want := m.listWant(); want > 0 {
		least := max(listLeast, (w-layout.GapX)*3/10)
		list = min(list, max(want, least))
	}
	return list, w - layout.GapX - list
}

// listLeast is the narrowest a list beside its detail gets.
const listLeast = 40

// listWant is how wide the current list needs to be to show its rows in
// full, or 0 when it should keep its usual share: lists whose last column
// is a message or subject read better the wider they are.
func (m Model) listWant() int {
	switch {
	case m.blame != nil || m.plan != nil:
		// Drawn over the tab's own list: blame's text wants the room.
		return 0
	case m.filesOpen():
		return m.filesTable().Width()
	case m.tab == tabChanges:
		t, _ := m.changesSpec()
		return t.Width()
	}
	return 0
}

// master lays out a list card and its detail card: side by side when
// there is room, otherwise one at a time, the detail when it has focus.
// A menu, the commit box, a failure or the command log takes the detail's
// place, focused.
func (m Model) master(w, h int, focus bool, list func(w, h int) string, detail func(w, h int, focused bool) string) string {
	if _, open := m.side(1, 1); open {
		focus = true
		detail = func(w, h int, _ bool) string { s, _ := m.side(w, h); return s }
	} else if m.fullDetail() {
		return detail(w, h, true)
	}
	if w >= sideBySide {
		lw, dw := m.split(w)
		return layout.Row(list(lw, h), detail(dw, h, focus))
	}
	if focus {
		return detail(w, h, true)
	}
	return list(w, h)
}

// fullDetail reports whether the detail takes the whole body: an open
// diff does, as git-split-diffs uses the whole terminal, so the old and
// new versions fit side by side.
func (m Model) fullDetail() bool {
	if _, open := m.side(1, 1); open {
		return false
	}
	if m.filesOpen() {
		return m.cfiles[m.tab].focus
	}
	return m.tab == tabChanges && m.panes[tabChanges].focus
}

// detailW is the width of the current tab's detail card.
func (m Model) detailW() int {
	bw, _ := m.bodySize()
	if m.fullDetail() {
		return bw
	}
	return m.detailWidth(bw)
}

// detailWidth is the width of the detail card in a body w wide.
func (m Model) detailWidth(w int) int {
	if w >= sideBySide {
		_, dw := m.split(w)
		return dw
	}
	return w
}

// scrollCard draws lines in a card, from line scroll on, with the lines
// in view in the info when they do not all fit.
func scrollCard(title, info string, lines []string, scroll, w, h int, focused bool) string {
	rows := widget.CardBody(h)
	scroll = clampScroll(scroll, len(lines), rows)
	if len(lines) > rows && rows > 0 {
		if info != "" {
			info += style.S.Faint.Render("  ·  ")
		}
		info += style.S.Muted.Render(fmt.Sprintf("%d–%d of %d", scroll+1, min(scroll+rows, len(lines)), len(lines)))
	}
	end := min(len(lines), scroll+max(0, rows))
	return widget.Card(title, info, lines[min(scroll, end):end], w, h, focused)
}

func clampScroll(scroll, n, rows int) int {
	return max(0, min(scroll, n-rows))
}

// ago is how long before now t was, short: "3h", "12d".
func (m Model) ago(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return age(m.now().Sub(t))
}

// age is a duration in its largest whole unit: "40s", "5m", "3h", "12d",
// "8mo", "3y".
func age(d time.Duration) string {
	day := 24 * time.Hour
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < day:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 60*day:
		return fmt.Sprintf("%dd", int(d/day))
	case d < 730*day:
		return fmt.Sprintf("%dmo", int(d/(30*day)))
	}
	return fmt.Sprintf("%dy", int(d/(365*day)))
}

// cut shortens a styled line to w cells, with an ellipsis.
func cut(s string, w int) string {
	if layout.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, max(0, w), "…")
}

// heading is a section title inside a card.
func heading(s string) string { return style.S.Title.Render(s) }

// kv is a key and a value on one line, the key muted and padded.
func kv(k string, v string, kw int) string {
	return style.S.Muted.Render(layout.Fit(k, kw)) + v
}

// idw is how wide an abbreviated id is in this repository.
func idw() int { return len(git.Short(strings.Repeat("0", 64))) }

// short is an abbreviated id, subtle.
func short(id string) string {
	if strings.Trim(id, "0") == "" {
		return style.S.Faint.Render(layout.Fit("∅", idw()))
	}
	return style.S.Subtle.Render(git.Short(id))
}

// refLabel draws a ref's name in the colour of its kind. The current
// branch is bold; tags carry a ◇ so mono tells them apart.
func refLabel(r git.Ref, current string, plain bool) string {
	name := repo.Clean(r.Short)
	var st lipgloss.Style
	switch {
	case r.Kind == git.Branch && r.Short == current:
		st = style.FG(colHead()).Bold(true)
	case r.Kind == git.Branch:
		st = style.FG(colLocal())
	case r.Kind == git.Remote:
		st = style.FG(colRemote())
	case r.Kind == git.Tag:
		name = "◇ " + name
		st = style.FG(colTag())
	default:
		st = style.S.Muted
	}
	if plain {
		return name
	}
	return st.Render(name)
}

// labels draws the refs pointing at a commit, HEAD first when detached.
func (m Model) labels(id string, plain bool) string {
	var parts []string
	if m.info.Branch == "" && id == m.info.Head {
		h := "HEAD"
		if !plain {
			h = style.FG(colTag()).Bold(true).Render(h)
		}
		parts = append(parts, h)
	}
	for _, r := range m.refsAt[id] {
		parts = append(parts, refLabel(r, m.info.Branch, plain))
	}
	return strings.Join(parts, " ")
}

// graphCells draws a line of the graph, at most w cells wide. The node is
// ◉ for the commit HEAD is on, and the graph_dot setting for the others.
func (m Model) graphCells(cells []graph.Cell, w int, head bool, plain bool, node func(graph.Cell) (string, lipgloss.Color)) string {
	var b strings.Builder
	n := len(cells)
	cut := n > w
	if cut {
		n = max(0, w-1)
	}
	for k := 0; k < n; k++ {
		c := cells[k]
		ch := string(c.Rune())
		col := colGraphLine()
		if c.Node {
			col = laneColor(c.Lane)
			ch = m.dot
			if head {
				ch = "◉"
			}
			if node != nil {
				if s, cc := node(c); s != "" {
					ch, col = s, cc
				}
			}
		}
		if plain || ch == " " {
			b.WriteString(ch)
		} else {
			b.WriteString(style.FG(col).Render(ch))
		}
	}
	if cut {
		b.WriteString(style.S.Faint.Render("…"))
	}
	return b.String()
}

// changeWord says what happened to a file, coloured by meaning, padded to
// the width of the longest word.
func changeWord(c byte, plain bool) string {
	var word string
	var col lipgloss.Color
	switch c {
	case 'A':
		word, col = "added", colAdd()
	case 'M':
		word, col = "modified", colMod()
	case 'D':
		word, col = "deleted", colDel()
	case 'R':
		word, col = "renamed", colMod()
	case 'C':
		word, col = "copied", colAdd()
	case 'T':
		word, col = "type", colMod()
	case 'U':
		word, col = "conflict", colDel()
	case '?':
		word, col = "new", colAdd()
	case '.', ' ', 0:
		if plain {
			return "·"
		}
		return style.S.Faint.Render("·")
	default:
		word, col = string(c), style.C.Muted
	}
	if plain {
		return word
	}
	return style.FG(col).Render(word)
}

// plural is "1 file" or "3 files".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
