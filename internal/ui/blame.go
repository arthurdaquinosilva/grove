package ui

import (
	"fmt"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// blameView is a file with the commit that last changed each line (b on
// a file): enter shows that commit in the graph, L the line's history,
// [ the file as it was before that commit.
type blameView struct {
	rev, path string // rev "" for the work tree
	loading   bool
	err       error
	b         git.Blame
	cur       widget.Cursor
	prev      *blameView // what [ came from; esc goes back to it
	hist      *lineHist
}

// lineHist is the history of one line (L): every commit that changed it.
type lineHist struct {
	line    int // in the blamed file
	loading bool
	err     error
	changes []git.LineChange
	cur     widget.Cursor
	scroll  int
}

type blameMsg struct {
	rev, path string
	b         git.Blame
	err       error
}

type lineLogMsg struct {
	line    int
	changes []git.LineChange
	err     error
}

// openBlame blames path as it is in commit rev, or in the work tree.
func (m Model) openBlame(rev, path string) (Model, tea.Cmd) {
	m.blame = &blameView{rev: rev, path: path, loading: true, prev: m.blame}
	return m, m.loadBlame(rev, path)
}

func (m Model) loadBlame(rev, path string) tea.Cmd {
	src := m.src
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		b, err := src.BlameFile(c, rev, path)
		return blameMsg{rev: rev, path: path, b: b, err: err}
	}
}

func (m Model) applyBlame(msg blameMsg) Model {
	if bv := m.blame; bv != nil && bv.loading && bv.rev == msg.rev && bv.path == msg.path {
		v := *bv
		v.loading, v.b, v.err = false, msg.b, msg.err
		m.blame = &v
	}
	return m
}

func (m Model) applyLineLog(msg lineLogMsg) Model {
	if bv := m.blame; bv != nil && bv.hist != nil && bv.hist.loading && bv.hist.line == msg.line {
		v, h := *bv, *bv.hist
		h.loading, h.changes, h.err = false, msg.changes, msg.err
		v.hist = &h
		m.blame = &v
	}
	return m
}

// selectedBlame is the line the blame's cursor is on, and its commit.
func (bv *blameView) selected() (git.BlameLine, *git.BlameCommit, bool) {
	if bv.cur.Pos < 0 || bv.cur.Pos >= len(bv.b.Lines) {
		return git.BlameLine{}, nil, false
	}
	l := bv.b.Lines[bv.cur.Pos]
	return l, bv.b.Commits[l.Commit], true
}

// blamePasses are the keys the blame leaves to the rest of grove.
var blamePasses = map[string]bool{"1": true, "2": true, "3": true, "4": true, "5": true, "6": true,
	"tab": true, "shift+tab": true, "?": true, "q": true, "@": true, ":": true, "!": true}

// blameKey handles the blame's keys; ok is false for those it leaves.
func (m Model) blameKey(k string) (Model, tea.Cmd, bool) {
	if blamePasses[k] {
		if k != "?" && k != "@" {
			m.blame = nil
		}
		return m, nil, false
	}
	v := *m.blame
	rows := m.blameRows()
	if h := v.hist; h != nil {
		hh := *h
		switch {
		case k == "esc" || k == "L":
			v.hist = nil
		case k == "enter":
			if hh.cur.Pos < len(hh.changes) {
				mm, cmd := m.showInGraph(hh.changes[hh.cur.Pos].ID)
				return mm, cmd, true
			}
		case k == "y":
			if hh.cur.Pos < len(hh.changes) {
				mm, cmd := m.copyText("the commit id", hh.changes[hh.cur.Pos].ID)
				return mm, cmd, true
			}
		default:
			if d, ok := move(k, rows, len(hh.changes)); ok {
				hh.cur.Move(d, len(hh.changes), rows)
				hh.scroll = 0
			}
		}
		if v.hist != nil {
			v.hist = &hh
		}
		m.blame = &v
		return m, nil, true
	}
	if d, ok := move(k, rows, len(v.b.Lines)); ok {
		v.cur.Move(d, len(v.b.Lines), rows)
		m.blame = &v
		return m, nil, true
	}
	l, c, ok := v.selected()
	switch k {
	case "esc", "h", "left":
		m.blame = v.prev
		return m, nil, true
	case "enter":
		if !ok {
			return m, nil, true
		}
		if l.Commit == git.Uncommitted {
			m.setNote("this line is not committed yet: it is only in the work tree", false)
			return m, nil, true
		}
		mm, cmd := m.showInGraph(l.Commit)
		return mm, cmd, true
	case "L":
		if !ok {
			return m, nil, true
		}
		if l.Commit == git.Uncommitted {
			m.setNote("this line is not committed yet: it has no history", false)
			return m, nil, true
		}
		path := v.path
		if c != nil && c.Path != "" {
			path = c.Path
		}
		v.hist = &lineHist{line: l.Line, loading: true}
		m.blame = &v
		src, rev, n, line := m.src, l.Commit, l.OrigLine, l.Line
		return m, func() tea.Msg {
			cx, cancel := ctx()
			defer cancel()
			changes, err := src.LineLog(cx, rev, path, n)
			return lineLogMsg{line: line, changes: changes, err: err}
		}, true
	case "[":
		switch {
		case !ok || l.Commit == git.Uncommitted:
			m.setNote("[ goes back past the selected line's commit: this line is not committed", false)
		case c == nil || c.Previous == "":
			m.setNote(git.Short(l.Commit)+" added "+repo.Clean(v.path)+": nothing came before it", false)
		default:
			mm, cmd := m.openBlame(c.Previous, c.PrevPath)
			mm.blame.prev = &v
			return mm, cmd, true
		}
		return m, nil, true
	case "y":
		if ok && l.Commit != git.Uncommitted {
			mm, cmd := m.copyText("the commit id", l.Commit)
			return mm, cmd, true
		}
		return m, nil, true
	}
	return m, nil, true
}

// showInGraph closes the blame and selects commit id in the Graph.
func (m Model) showInGraph(id string) (Model, tea.Cmd) {
	i, ok := m.index[id]
	if !ok {
		m.setNote(git.Short(id)+" is not among the commits the graph shows (filtered, or older than it reads)", true)
		return m, nil
	}
	m.blame = nil
	m.tab = tabGraph
	m.cfiles[tabGraph] = commitFiles{}
	p := &m.panes[tabGraph]
	p.focus, p.scroll = false, 0
	p.cur.Pos = i
	m.scrollList(tabGraph, &p.cur)
	m.moves++
	return m, m.settled()
}

// blameRows is how many lines the blame's list shows.
func (m Model) blameRows() int {
	_, bh := m.bodySize()
	return widget.TableRows(bh, 0)
}

func (bv *blameView) title() string {
	where := "the work tree"
	if bv.rev != "" {
		where = git.Short(bv.rev)
	}
	return "Blame " + repo.Clean(bv.path) + " · " + where
}

func (m Model) viewBlame(w, h int) string {
	bv := m.blame
	if bv.loading || bv.err != nil {
		lines := []string{"", style.S.Muted.Render("reading git blame " + repo.Clean(bv.path) + " …")}
		if bv.err != nil {
			lines = append([]string{""}, wrap(repo.Clean(bv.err.Error()), widget.CardInner(w), style.FG(colDel()))...)
		}
		return widget.Card(bv.title(), "", lines, w, h, true)
	}
	return m.master(w, h, false, m.blameTable, func(w, h int, _ bool) string {
		if bv.hist != nil {
			return m.lineHistCard(w, h)
		}
		return widget.Card("Line", "", m.blameLines(widget.CardInner(w)), w, h, false)
	})
}

func (m Model) blameTable(w, h int) string {
	bv := m.blame
	if bv.hist != nil {
		return m.lineHistTable(w, h)
	}
	lw := len(strconv.Itoa(len(bv.b.Lines)))
	// Each commit a lane colour, in the order the file first shows them,
	// so neighbouring runs differ.
	hue := map[string]int{}
	for _, l := range bv.b.Lines {
		if _, ok := hue[l.Commit]; !ok {
			hue[l.Commit] = len(hue)
		}
	}
	cols := []widget.Column{
		{ID: 0, Title: "LINE", Width: max(4, lw), Right: true},
		{ID: 1, Title: "COMMIT", Width: idw()},
		{ID: 2, Title: "WHEN", Width: 4, Right: true, Prio: 1},
		{ID: 3, Title: "TEXT", Width: 12, Flex: true},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		l := bv.b.Lines[i]
		// A commit's id only where its run of lines starts: the runs are
		// what blame is about.
		first := i == 0 || bv.b.Lines[i-1].Commit != l.Commit
		switch c.ID {
		case 0:
			return paint(strconv.Itoa(l.Line), sel, style.S.Muted.Render)
		case 1:
			if !first && !sel {
				return ""
			}
			if l.Commit == git.Uncommitted {
				return paint("not yet", sel, style.FG(colMod()).Render)
			}
			return paint(git.Short(l.Commit), sel, style.FG(laneColor(hue[l.Commit])).Render)
		case 2:
			if !first && !sel {
				return ""
			}
			if bc := bv.b.Commits[l.Commit]; bc != nil && l.Commit != git.Uncommitted {
				return paint(m.ago(bc.Time), sel, style.S.Muted.Render)
			}
		case 3:
			return paint(repo.Clean(expandTabs(l.Text)), sel, style.S.Text.Render)
		}
		return ""
	}
	t := widget.Table{Columns: cols, Rows: len(bv.b.Lines), Cell: cell, Cursor: bv.cur, Empty: "The file is empty."}
	return t.Render(bv.title(), style.S.Muted.Render(plural(len(bv.b.Commits), "commit", "commits")), w, h, false)
}

// blameLines explains the selected line's commit.
func (m Model) blameLines(w int) []string {
	bv := m.blame
	l, c, ok := bv.selected()
	if !ok {
		return nil
	}
	out := []string{style.S.Muted.Render(fmt.Sprintf("line %d", l.Line))}
	if l.Commit == git.Uncommitted {
		out = append(out, "", style.FG(colMod()).Render("Not committed yet"))
		return append(append(out, ""), wrap("The work tree changed this line since the last commit. git blame without a commit shows the work tree's version; b on a commit's file shows that version instead.", w, style.S.Muted)...)
	}
	out = append(out, "", style.S.Big.Render(git.Short(l.Commit))+style.S.Muted.Render("  commit"))
	if c != nil {
		out = append(out, wrap(repo.Clean(c.Summary), w, style.S.Text)...)
		out = append(out, style.S.Muted.Render(repo.Clean(c.Author)+" · "+m.ago(c.Time)+" ago"))
		if c.Path != "" && c.Path != bv.path {
			out = append(out, style.S.Muted.Render("then called ")+style.S.Text.Render(repo.Clean(c.Path)))
		}
		if l.OrigLine != l.Line {
			out = append(out, style.S.Muted.Render(fmt.Sprintf("line %d in that commit", l.OrigLine)))
		}
		if c.Boundary {
			out = append(out, "", style.FG(colTag()).Render("the oldest commit blame looked at"))
		}
	}
	out = append(out, "")
	out = append(out, wrap("This is the last commit that changed the line. A commit that only moved it, or changed its whitespace, may hide an older one: [ blames the file as it was before this commit.", w, style.S.Muted)...)
	out = append(out, "",
		style.S.Subtle.Render("enter ")+style.S.Muted.Render("the commit in the graph"),
		style.S.Subtle.Render("L     ")+style.S.Muted.Render("every commit that changed this line"),
		style.S.Subtle.Render("[     ")+style.S.Muted.Render("the file before this commit"),
		style.S.Subtle.Render("y     ")+style.S.Muted.Render("copy the commit id"))
	return out
}

func (m Model) lineHistTable(w, h int) string {
	hh := m.blame.hist
	title := fmt.Sprintf("History of line %d", hh.line)
	if hh.loading || hh.err != nil {
		lines := []string{"", style.S.Muted.Render("reading git log -L …")}
		if hh.err != nil {
			lines = append([]string{""}, wrap(repo.Clean(hh.err.Error()), widget.CardInner(w), style.FG(colDel()))...)
		}
		return widget.Card(title, "", lines, w, h, true)
	}
	cols := []widget.Column{
		{ID: 0, Title: "COMMIT", Width: idw()},
		{ID: 1, Title: "MESSAGE", Width: 12, Flex: true},
		{ID: 2, Title: "AUTHOR", Width: 12, Prio: 2},
		{ID: 3, Title: "WHEN", Width: 4, Right: true, Prio: 1},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		ch := hh.changes[i]
		switch c.ID {
		case 0:
			return paint(git.Short(ch.ID), sel, style.S.Subtle.Render)
		case 1:
			return paint(repo.Clean(ch.Subject), sel, style.S.Text.Render)
		case 2:
			return paint(repo.Clean(ch.Author), sel, style.S.Muted.Render)
		case 3:
			return paint(m.ago(ch.Time), sel, style.S.Muted.Render)
		}
		return ""
	}
	t := widget.Table{Columns: cols, Rows: len(hh.changes), Cell: cell, Cursor: hh.cur, Empty: "No commit changed this line."}
	return t.Render(title, style.S.Muted.Render(plural(len(hh.changes), "commit", "commits")), w, h, false)
}

// lineHistCard is the selected commit's change to the line.
func (m Model) lineHistCard(w, h int) string {
	hh := m.blame.hist
	if hh.loading || hh.err != nil || hh.cur.Pos >= len(hh.changes) {
		return widget.Card("Change", "", nil, w, h, false)
	}
	ch := hh.changes[hh.cur.Pos]
	iw := widget.CardInner(w)
	out := wrap(repo.Clean(ch.Subject), iw, style.S.Text)
	out = append(out, style.S.Muted.Render(repo.Clean(ch.Author)+" · "+m.ago(ch.Time)+" ago"), "")
	path := ""
	if len(ch.Diff.Header) > 0 {
		path = m.blame.path
	}
	rows, _ := renderPick(path, ch.Diff, iw, [2]int{-1, -1}, nil)
	out = append(out, rows...)
	out = append(out, "", style.S.Subtle.Render("enter ")+style.S.Muted.Render("the commit in the graph"),
		style.S.Subtle.Render("esc   ")+style.S.Muted.Render("back to the blame"))
	return scrollCard(git.Short(ch.ID), "", out, hh.scroll, w, h, false)
}

// blameHints are the footer's keys while a blame is open.
func (m Model) blameHints() []string {
	h := func(k, d string) string { return chrome.Hint(k, d) }
	if m.blame.hist != nil {
		return []string{h("↑↓", "commit"), h("enter", "in the graph"), h("esc", "back")}
	}
	return []string{h("↑↓", "line"), h("enter", "commit in the graph"), h("L", "line history"), h("[", "before this commit"), h("esc", "close"), h("?", "all keys")}
}

// expandTabs turns tabs into spaces, to a tab stop of 4, so a line keeps
// its indentation in a table cell.
func expandTabs(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '\t' {
			out = append(out, ' ')
			for len(out)%4 != 0 {
				out = append(out, ' ')
			}
			continue
		}
		out = append(out, r)
	}
	return string(out)
}
