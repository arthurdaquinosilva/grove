package ui

import (
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"strings"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/graph"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// Columns of the graph table.
const (
	gcGraph = iota
	gcMessage
	gcAuthor
	gcWhen
	gcID
)

// graphMax is the widest the graph column gets: lanes beyond it are cut.
const graphMax = 24

// gline is a line of the Graph list: a commit's own, or one joining lanes
// above or below it, which the selection skips.
type gline struct {
	commit int
	cells  []graph.Cell
	own    bool
}

// dotted is a row drawn as dots alone: the commit's dot in its lane, and
// none of the lines between commits. The terminal draws box-drawing lines
// edge to edge but a dot from the font, smaller, so a dot on a line shows
// a gap above and below it; dots alone have nothing to meet.
func dotted(r graph.Row) graph.Row {
	cells := make([]graph.Cell, len(r.Cells))
	for i, c := range r.Cells {
		if c.Node {
			cells[i] = c
		} else {
			cells[i] = graph.Cell{Lane: -1}
		}
	}
	r.Above, r.Cells, r.Below = nil, cells, nil
	return r
}

// graphLines lists the lines of the graph and, for each commit, its own;
// with lines false, the dots alone.
func graphLines(rows []graph.Row, lines bool) ([]gline, []int) {
	out := make([]gline, 0, len(rows))
	lineOf := make([]int, len(rows))
	for i, r := range rows {
		if !lines {
			r = dotted(r)
		}
		if r.Above != nil {
			out = append(out, gline{commit: i, cells: r.Above})
		}
		lineOf[i] = len(out)
		out = append(out, gline{commit: i, cells: r.Cells, own: true})
		if r.Below != nil {
			out = append(out, gline{commit: i, cells: r.Below})
		}
	}
	return out, lineOf
}

// graphCursor is the Graph list's cursor in lines: the selected commit's
// own line, and the stored offset, which counts lines.
func (m Model) graphCursor(cur widget.Cursor) widget.Cursor {
	if len(m.lineOf) == 0 {
		return widget.Cursor{}
	}
	pos := max(0, min(len(m.lineOf)-1, cur.Pos))
	own := m.lineOf[pos]
	first, last := own, own
	if first > 0 && m.glines[first-1].commit == pos {
		first--
	}
	if last+1 < len(m.glines) && m.glines[last+1].commit == pos {
		last++
	}
	// Show the lines joining the commit's lanes where there is room; its
	// own line always.
	c := widget.Cursor{Pos: last, Offset: cur.Offset}
	n, rows := len(m.glines), m.listRows()
	c.Scroll(n, rows)
	c.Pos = first
	c.Scroll(n, rows)
	c.Pos = own
	c.Scroll(n, rows)
	return c
}

// graphCount says which commits the lines first to last show, counted
// from 1: a line joining lanes counts for nothing.
func (m Model) graphCount(first, last int) (from, to, total int) {
	from, to = m.glines[first].commit+1, m.glines[last].commit+1
	if f := m.glines[first]; !f.own && m.lineOf[f.commit] < first {
		from++ // the line below a commit out of view
	}
	if l := m.glines[last]; !l.own && m.lineOf[l.commit] > last {
		to-- // the line above a commit out of view
	}
	return from, to, len(m.commits)
}

func (m Model) selectedCommitID() string {
	p := m.panes[tabGraph].cur.Pos
	if p >= 0 && p < len(m.commits) {
		return m.commits[p].ID
	}
	return ""
}

func (m Model) viewGraph(w, h int) string {
	if m.filesOpen() {
		return m.viewFiles(w, h)
	}
	if m.irebase != nil {
		return m.viewIrebase(w, h)
	}
	p := m.panes[tabGraph]
	return m.master(w, h, p.focus, m.graphTable, func(w, h int, focused bool) string {
		id := m.selectedCommitID()
		lines := m.commitLines(id, widget.CardInner(w))
		return scrollCard("Commit "+git.Short(id), "", lines, p.scroll, w, h, focused)
	})
}

func (m Model) graphTable(w, h int) string {
	gw := min(graphMax, max(2, graph.Width(m.rows)))
	cols := []widget.Column{
		{ID: gcGraph, Width: gw},
		{ID: gcMessage, Title: "MESSAGE", Width: 20, Flex: true},
		{ID: gcAuthor, Title: "AUTHOR", Width: 14, Prio: 2},
		{ID: gcWhen, Title: "WHEN", Width: 4, Right: true, Prio: 1},
		{ID: gcID, Title: "ID", Width: idw(), Prio: 3},
	}
	related := m.related()
	dim := func(i int) bool { return related != nil && !related[i] }
	cell := func(l int, c widget.Column, sel bool) string {
		gl := m.glines[l]
		cm := m.commits[gl.commit]
		if !gl.own {
			if c.ID == gcGraph {
				return layout.Fit(graphCells(gl.cells, c.Width, false, false, nil), c.Width)
			}
			return ""
		}
		switch c.ID {
		case gcGraph:
			var node func(graph.Cell) (string, lipgloss.Color)
			if dim(gl.commit) {
				node = func(graph.Cell) (string, lipgloss.Color) { return "●", style.C.Muted }
			}
			return layout.Fit(graphCells(gl.cells, c.Width, cm.ID == m.info.Head, sel, node), c.Width)
		case gcMessage:
			subject := repo.Clean(cm.Subject)
			labels := m.labels(cm.ID, sel)
			if labels != "" {
				labels += " "
			}
			if m.patch != nil && cm.ID == m.patch.commit {
				labels = paint("◐ patch", sel, style.FG(colMod()).Bold(true).Render) + " " + labels
			}
			if cm.ID == m.base {
				labels = paint("◆ base", sel, style.FG(colMod()).Bold(true).Render) + " " + labels
			}
			if cm.ID == m.compare {
				labels = paint("⇔ compare", sel, style.FG(colMod()).Bold(true).Render) + " " + labels
			}
			if sel {
				return labels + subject
			}
			if dim(gl.commit) {
				return labels + style.S.Muted.Render(subject)
			}
			return labels + style.S.Text.Render(subject)
		case gcAuthor:
			return paint(repo.Clean(cm.Author), sel, style.S.Muted.Render)
		case gcWhen:
			return paint(m.ago(cm.Time), sel, style.S.Muted.Render)
		case gcID:
			return paint(git.Short(cm.ID), sel, style.S.Subtle.Render)
		}
		return ""
	}
	info := ""
	if len(m.commits) == m.limit() {
		info = style.S.Muted.Render(fmt.Sprintf("newest %d, more as you scroll", len(m.commits)))
	}
	if m.info.Shallow {
		info = style.FG(colTag()).Render("shallow clone")
	}
	empty := "No commits yet: the first git commit will appear here."
	if m.compare != "" {
		info = style.FG(colMod()).Render("⇔ ") + style.S.Subtle.Render("against "+git.Short(m.compare))
	}
	if !m.filter.Empty() {
		info = style.FG(colMod()).Render("▼ ") + style.S.Subtle.Render(cut(repo.Clean(filterText(m.filter)), max(0, w/2)))
		empty = "No commit matches the filter: ctrl+s changes it, esc removes it."
	}
	t := widget.Table{Columns: cols, Rows: len(m.glines), Cell: cell, Cursor: m.graphCursor(m.panes[tabGraph].cur), Empty: empty,
		Count: m.graphCount}
	return t.Render("Graph", info, w, h, !m.panes[tabGraph].focus)
}

// paint styles s unless it is in the selected row, which paints its own.
func paint(s string, sel bool, st func(...string) string) string {
	if sel {
		return s
	}
	return st(s)
}

// related marks, for the dots graph, the commits related to the selected
// one: those it builds on (its ancestors) and those built on it (its
// descendants). The others are drawn dimmed, which shows the branch
// structure the dots alone leave out. nil when nothing is dimmed: with
// the graph's lines, or no commit selected.
func (m Model) related() []bool {
	if m.lines || len(m.commits) == 0 {
		return nil
	}
	sel, ok := m.index[m.selectedCommitID()]
	if !ok {
		return nil
	}
	// Commits come children first, so ancestors lie below the selection
	// and descendants above it: one pass each way.
	anc := make([]bool, len(m.commits))
	anc[sel] = true
	for i := sel; i < len(m.commits); i++ {
		if anc[i] {
			for _, p := range m.commits[i].Parents {
				if j, ok := m.index[p]; ok {
					anc[j] = true
				}
			}
		}
	}
	out := anc
	desc := make([]bool, len(m.commits))
	desc[sel] = true
	for i := sel - 1; i >= 0; i-- {
		for _, p := range m.commits[i].Parents {
			if j, ok := m.index[p]; ok && desc[j] {
				desc[i], out[i] = true, true
				break
			}
		}
	}
	return out
}

// commitLines is the side panel for a commit: the object as git stores
// it, its tree, and the files it changed.
func (m Model) commitLines(id string, w int) []string {
	i, ok := m.index[id]
	d := m.details[id]
	if id == "" {
		return []string{style.S.Muted.Render("No commit selected.")}
	}
	var out []string
	var c git.Commit
	if ok {
		c = m.commits[i]
	}
	head := style.S.Big.Render(git.Short(id))
	if d != nil && d.obj.Type != "" {
		head += style.S.Muted.Render(fmt.Sprintf("  %s object · %s", d.obj.Type, format.Bytes(uint64(d.obj.Size))))
	}
	out = append(out, head)
	if ok {
		out = append(out, wrap(repo.Clean(c.Subject), w, style.S.Text)...)
		out = append(out, style.S.Muted.Render(format.Truncate(repo.Clean(c.Author)+" · "+m.ago(c.Time)+" ago", w)))
		if l := m.labels(id, false); l != "" {
			out = append(out, l)
		}
	}
	switch {
	case d == nil || d.loading:
		return append(out, "", style.S.Muted.Render("reading git cat-file -p "+git.Short(id)+" …"))
	case d.err != nil && d.obj.Type == "":
		return append(out, "", style.FG(colDel()).Render(format.Truncate(d.err.Error(), w)))
	}

	// The object, line by line: header fields, then the message.
	out = append(out, "", heading("The commit object"))
	hdr, msg, _ := strings.Cut(d.obj.Body, "\n\n")
	const kw = 10
	for _, l := range strings.Split(hdr, "\n") {
		k, v, _ := strings.Cut(l, " ")
		v = repo.Clean(v)
		switch k {
		case "tree":
			out = append(out, cut(kv(k, style.S.Subtle.Render(git.Short(v))+style.S.Muted.Render("  the project's top directory"), kw), w))
		case "parent":
			note := ""
			if pi, ok := m.index[v]; ok {
				note = "  " + repo.Clean(m.commits[pi].Subject)
			}
			out = append(out, kv(k, style.S.Subtle.Render(git.Short(v))+style.S.Muted.Render(format.Truncate(note, max(0, w-kw-idw()))), kw))
		case "author", "committer":
			out = append(out, kv(k, style.S.Subtle.Render(format.Truncate(identity(v), w-kw)), kw))
		case "gpgsig", "mergetag", "encoding":
			out = append(out, kv(k, style.S.Muted.Render("…"), kw))
		case "":
		default:
			if !strings.HasPrefix(l, " ") { // continuation lines of a signature
				out = append(out, kv(k, style.S.Muted.Render(format.Truncate(v, w-kw)), kw))
			}
		}
	}
	if body := paragraphs(msg); len(body) > 1 {
		for _, para := range body[1:] { // after the subject
			if para == "" {
				out = append(out, "")
				continue
			}
			out = append(out, wrap(repo.Clean(para), w, style.S.Subtle)...)
		}
	}
	parents := len(c.Parents)
	var why string
	switch {
	case parents == 0:
		why = "A root commit: it has no parent. "
	case parents > 1:
		why = fmt.Sprintf("A merge: %d parents, the first is the branch it was made on. ", parents)
	}
	out = append(out, "")
	out = append(out, wrap(why+"These lines are the whole commit. Its id is the SHA-1 of them, so changing any of it, a parent included, makes a different commit.", w, style.S.Muted)...)

	if len(d.tree) > 0 {
		out = append(out, "", cut(heading("Tree "+git.Short(d.treeID))+style.S.Muted.Render(" · "+plural(len(d.tree), "entry", "entries")), w))
		for i, e := range d.tree {
			if i == treeMax {
				out = append(out, style.S.Muted.Render(fmt.Sprintf("… and %d more", len(d.tree)-treeMax)))
				break
			}
			size := ""
			if e.Size >= 0 {
				size = format.Bytes(uint64(e.Size))
			}
			name := repo.Clean(e.Name)
			if e.Type == "tree" {
				name += "/"
			}
			line := style.S.Muted.Render(layout.Fit(e.Type, 6)) + short(e.ID) + "  " +
				style.S.Text.Render(layout.Fit(name, max(4, w-6-idw()-2-10))) + style.S.Muted.Render(layout.FitLeft(size, 10))
			out = append(out, line)
		}
	}

	what := "Added"
	if d.against != "" {
		what = "Changed against " + git.Short(d.against)
		if parents > 1 {
			what += " (first parent)"
		}
	}
	out = append(out, "", cut(heading(what)+style.S.Muted.Render(" · "+plural(len(d.changes), "file", "files")), w))
	for i, ch := range d.changes {
		if i == changesMax {
			out = append(out, style.S.Muted.Render(fmt.Sprintf("… and %d more", len(d.changes)-changesMax)))
			break
		}
		path := repo.Clean(ch.Path)
		if ch.OldPath != "" {
			path = repo.Clean(ch.OldPath) + " → " + path
		}
		ids := short(ch.OldID) + style.S.Faint.Render(" → ") + short(ch.NewID)
		out = append(out, layout.Fit(changeWord(ch.Status, false), 10)+ids+"  "+style.S.Text.Render(format.Truncate(path, max(4, w-10-2*idw()-3-2))))
	}
	if len(d.changes) > 0 {
		out = append(out, "")
		out = append(out, wrap("Each side is a blob: the file's bytes, named by their hash. ∅ means the file did not exist on that side.", w, style.S.Muted)...)
	}
	return out
}

// The most tree entries and changed files the commit detail lists.
const (
	treeMax    = 30
	changesMax = 300
)

// paragraphs splits a commit message into paragraphs, joining the lines
// its author wrapped, so it can be wrapped again to the card's width.
// Lines that look laid out by hand (indented, or a list item) stay lines,
// and "" stands for one blank line between paragraphs.
func paragraphs(msg string) []string {
	var out []string
	joinable := false
	for _, l := range strings.Split(strings.TrimRight(msg, "\n"), "\n") {
		l = strings.TrimRight(l, " \t")
		handMade := l != "" && (strings.ContainsAny(l[:1], " \t*-+>|#") || len(l) > 1 && l[0] >= '0' && l[0] <= '9' && strings.ContainsAny(l[1:2], ".)"))
		switch {
		case l == "":
			joinable = false
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
		case joinable && !handMade:
			out[len(out)-1] += " " + l
		default:
			out = append(out, l)
			joinable = !handMade
		}
	}
	return out
}

// identity shortens "Name <email> 1700000000 +0100" to "Name <email>".
func identity(v string) string {
	if i := strings.LastIndex(v, ">"); i >= 0 {
		return v[:i+1]
	}
	return v
}
