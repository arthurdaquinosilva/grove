package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// commitFiles is lazygit's commit files panel: enter on a commit (or a
// reflog entry, or a stash) lists the files it changed in place of the
// list, with the selected file's diff beside it; enter on a file focuses
// the diff, esc steps back.
type commitFiles struct {
	open   bool
	id     string // the commit
	stash  bool   // a stash entry: its detail is in stashDetails
	from   string // compared against this commit (W), not the parent
	label  string // "a1b2c3d Add a rate limiter", "stash@{0}"
	cur    widget.Cursor
	focus  bool // the diff is focused
	scroll int
	pick   [2]int // the changed line (hunk, line) the patch cursor is on
}

// changeDiff is one file's diff within a commit, as it loads.
type changeDiff struct {
	loading bool
	err     error
	d       git.FileDiff
}

type changeDiffMsg struct {
	key string
	d   *changeDiff
}

func (m Model) filesOpen() bool { return m.tab < numTabs && m.cfiles[m.tab].open }

// openFiles opens the files of the selected commit, entry or stash.
func (m Model) openFiles() (tea.Model, tea.Cmd) {
	var f commitFiles
	switch m.tab {
	case tabGraph:
		id := m.selectedCommitID()
		if id == "" {
			return m, nil
		}
		f = commitFiles{id: id, label: git.Short(id)}
		if c, ok := m.index[id]; ok {
			f.label += " " + m.commits[c].Subject
		}
		if m.compare != "" && m.compare != id {
			f.from = m.compare
			f.label = git.Short(m.compare) + " → " + git.Short(id)
		}
	case tabReflog:
		e := m.selectedReflog()
		if e == nil {
			return m, nil
		}
		f = commitFiles{id: e.ID, label: fmt.Sprintf("HEAD@{%d} %s %s", e.Index, git.Short(e.ID), e.Subject)}
	case tabStash:
		e := m.selectedStash()
		if e == nil {
			return m, nil
		}
		f = commitFiles{id: e.ID, stash: true, label: stashName(*e) + " " + stashText(*e)}
	default:
		return m, nil
	}
	f.open = true
	m.cfiles[m.tab] = f
	m.panes[m.tab].focus = false
	return m, tea.Batch(m.ensure(), m.ensureChangeDiff())
}

// filesDetail is the commit whose files are open, and its changes.
func (m Model) filesDetail() (*commitDetail, []git.Change) {
	f := m.cfiles[m.tab]
	d := m.details[f.id]
	switch {
	case f.stash:
		d = m.stashDetails[f.id]
	case f.from != "":
		d = m.details[compareKey(f.from, f.id)]
	}
	if d == nil || d.loading {
		return d, nil
	}
	return d, d.changes
}

// fileRows are the rows of the files list: one per file, or the tree (`).
func (m Model) fileRows() []changeRow {
	_, chs := m.filesDetail()
	if !m.tree {
		rows := make([]changeRow, len(chs))
		for i, ch := range chs {
			rows[i] = changeRow{file: i, name: ch.Path}
		}
		return rows
	}
	paths := make([]string, len(chs))
	for i, ch := range chs {
		paths[i] = ch.Path
	}
	return treeOf(paths, nil, m.fcollapsed)
}

// selectedFileRow is the files list's row under the cursor.
func (m Model) selectedFileRow() *changeRow {
	rows := m.fileRows()
	if p := m.cfiles[m.tab].cur.Pos; p >= 0 && p < len(rows) {
		return &rows[p]
	}
	return nil
}

// selectedFileDir is the directory under the cursor in the files' tree.
func (m Model) selectedFileDir() string {
	if r := m.selectedFileRow(); r != nil {
		return r.dir
	}
	return ""
}

func (m Model) selectedChange() (*git.Change, string) {
	d, chs := m.filesDetail()
	r := m.selectedFileRow()
	if d == nil || r == nil || r.file < 0 || r.file >= len(chs) {
		return nil, ""
	}
	ch := chs[r.file]
	return &ch, d.against + ".." + m.cfiles[m.tab].id + ":" + ch.OldPath + ":" + ch.Path
}

// ensureChangeDiff loads the selected file's diff if it is not loaded.
func (m Model) ensureChangeDiff() tea.Cmd {
	if !m.filesOpen() {
		return nil
	}
	ch, key := m.selectedChange()
	if ch == nil || m.changeDiffs[key] != nil {
		return nil
	}
	d, _ := m.filesDetail()
	m.changeDiffs[key] = &changeDiff{loading: true}
	src, from, to, c, opt := m.src, d.against, m.cfiles[m.tab].id, *ch, m.diffOpt
	return func() tea.Msg {
		cx, cancel := ctx()
		defer cancel()
		fd, err := src.ChangeDiff(cx, from, to, c, opt)
		return changeDiffMsg{key, &changeDiff{d: fd, err: err}}
	}
}

func (m Model) filesRows() int {
	_, bh := m.bodySize()
	return widget.TableRows(bh, 0)
}

func (m Model) viewFiles(w, h int) string {
	f := m.cfiles[m.tab]
	list := func(w, h int) string {
		return m.filesTable().Render("Files", style.S.Muted.Render(cut(repo.Clean(f.label), max(0, w/2))), w, h, !f.focus)
	}
	diff := func(w, h int, focused bool) string {
		title := "Diff"
		if f.from != "" {
			title = "Compare"
		}
		if ch, _ := m.selectedChange(); ch != nil {
			title = format.Truncate(repo.Clean(ch.Path), max(0, w-8))
		}
		if dir := m.selectedFileDir(); dir != "" {
			return scrollCard(format.Truncate(repo.Clean(dir)+"/", max(0, w-8)), "", m.fileDirLines(dir, widget.CardInner(w)), f.scroll, w, h, focused)
		}
		return scrollCard(title, m.diffOptInfo(), m.changeDiffLines(widget.CardInner(w)), f.scroll, w, h, focused)
	}
	if _, open := m.side(1, 1); open {
		return m.master(w, h, true, list, diff)
	}
	if f.focus {
		return diff(w, h, true)
	}
	if w >= sideBySide {
		lw, dw := m.split(w)
		return layout.Row(list(lw, h), diff(dw, h, false))
	}
	return list(w, h)
}

// filesTable is the list of a commit's (or a comparison's) files.
func (m Model) filesTable() widget.Table {
	f := m.cfiles[m.tab]
	_, chs := m.filesDetail()
	rows := m.fileRows()
	mw := 0
	if m.patch != nil && m.patch.commit == f.id && m.canPatch() {
		mw = 2
	}
	cols := []widget.Column{
		{ID: 0, Title: "", Width: 8 + mw},
		{ID: 1, Title: "PATH", Width: 12, Flex: true},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		r := rows[i]
		if r.file < 0 {
			if c.ID == 0 {
				return ""
			}
			fold := "▾ "
			if m.fcollapsed[r.dir] {
				fold = "▸ "
			}
			return strings.Repeat("  ", r.depth) + paint(fold+repo.Clean(r.name)+"/", sel, style.S.Subtle.Render)
		}
		ch := chs[r.file]
		if c.ID == 0 {
			return m.patchMark(ch.Path, sel) + changeWord(ch.Status, sel)
		}
		path := repo.Clean(ch.Path)
		if ch.OldPath != "" {
			path = repo.Clean(ch.OldPath) + " → " + path
		}
		if m.tree {
			path = strings.Repeat("  ", r.depth) + "  " + repo.Clean(r.name)
			if ch.OldPath != "" {
				path += " ← " + repo.Clean(ch.OldPath)
			}
		}
		return paint(path, sel, style.S.Text.Render)
	}
	empty := "No files changed."
	if f.from != "" {
		empty = "No files differ: both commits have the same tree."
	}
	if d, _ := m.filesDetail(); d == nil || d.loading {
		empty = "reading the commit …"
	} else if d.err != nil {
		empty = d.err.Error()
	}
	return widget.Table{Columns: cols, Rows: len(rows), Cell: cell, Cursor: f.cur, Empty: empty}
}

// changeDiffLines draws the selected file's diff within the commit.
func (m Model) changeDiffLines(w int) []string {
	l, _ := m.changeDiffRows(w)
	return l
}

// changeDiffRows is changeDiffLines and the row of the line the patch
// cursor is on, or -1.
func (m Model) changeDiffRows(w int) ([]string, int) {
	ch, key := m.selectedChange()
	if ch == nil {
		return wrap("Select a file to see what the commit changed in it.", w, style.S.Muted), -1
	}
	d := m.changeDiffs[key]
	switch {
	case d == nil || d.loading:
		return []string{style.S.Muted.Render("reading git diff …")}, -1
	case d.err != nil:
		return wrap(d.err.Error(), w, style.FG(colDel())), -1
	}
	var out []string
	old, now := short(ch.OldID), short(ch.NewID)
	if strings.Trim(ch.OldID, "0") == "" {
		old = style.S.Faint.Render("none")
	}
	if strings.Trim(ch.NewID, "0") == "" {
		now = style.S.Faint.Render("none")
	}
	out = append(out, changeWord(ch.Status, false)+style.S.Muted.Render("  blob ")+old+style.S.Muted.Render(" → ")+now)
	for _, l := range d.d.Header {
		if strings.HasPrefix(l, "rename ") || strings.HasPrefix(l, "similarity") || strings.Contains(l, " mode ") {
			out = append(out, style.S.Muted.Render(format.Truncate(repo.Clean(l), w)))
		}
	}
	if d.d.Binary {
		out = append(out, style.S.Muted.Render("binary file: no line diff"))
	}
	if d.d.Truncated {
		out = append(out, style.FG(colMod()).Render(cut(fmt.Sprintf("! cut at %s", format.Bytes(repo.DiffMax)), w)))
	}
	if len(d.d.Hunks) == 0 && !d.d.Binary && ch.Status != 'R' {
		out = append(out, style.S.Muted.Render("no line changes (a mode change, or an empty file)"))
	}
	f := m.cfiles[m.tab]
	if !m.canPatch() {
		return append(out, renderDiff(ch.Path, d.d, w)...), -1
	}
	// Picking lines for a patch: the cursor on a changed line while the
	// diff is focused, a mark on each line the patch has.
	cur := [2]int{-1, -1}
	if f.focus {
		cur = f.pick
	}
	var marks map[int]map[int]bool
	if p := m.patch; p != nil && p.commit == f.id {
		if pf := p.files[ch.Path]; pf != nil {
			marks = pf.sel
		}
	}
	rows, at := renderPick(ch.Path, d.d, w, cur, marks)
	if at >= 0 {
		at += len(out)
	}
	return append(out, rows...), at
}

// commitFilesKey handles keys while a commit's files are open.
func (m Model) commitFilesKey(k string) (tea.Model, tea.Cmd) {
	f := m.cfiles[m.tab]
	rows := m.fileRows()
	if f.focus {
		if mm, cmd, ok := m.pickKey(k); ok {
			return mm, cmd
		}
		if k == "ctrl+p" {
			return m.patchMenu()
		}
		lines := m.changeDiffLines(widget.CardInner(m.detailW()))
		switch k {
		case "left", "h":
			f.focus = false
		default:
			if d, ok := move(k, m.detailRows(), len(lines)); ok {
				f.scroll = clampScroll(f.scroll+d, len(lines), m.detailRows())
			}
		}
		m.cfiles[m.tab] = f
		return m, nil
	}
	if d, ok := move(k, m.filesRows(), len(rows)); ok {
		f.cur.Move(d, len(rows), m.filesRows())
		f.scroll = 0
		m.cfiles[m.tab] = f
		return m, m.ensureChangeDiff()
	}
	if k == "`" {
		return m.toggleFileTree(), m.ensureChangeDiff()
	}
	if dir := m.selectedFileDir(); dir != "" {
		return m.fileDirKey(k, dir)
	}
	ch, _ := m.selectedChange()
	switch k {
	case "enter", "right", "l":
		if ch != nil {
			f.focus = true
			m.cfiles[m.tab] = f
			m.showPick()
			return m, nil
		}
	case " ":
		if m.canPatch() {
			return m.withPatch(func(m Model, pf *patchFile) Model {
				toggleLines(pf, changed(pf.d))
				return m
			})
		}
	case "ctrl+p":
		return m.patchMenu()
	case "left", "h":
		f.open = false
	case "ctrl+s":
		if m.tab == tabGraph {
			return m.filterMenu()
		}
	case "y":
		if ch != nil {
			return m.copyText("the path", ch.Path)
		}
	case "b":
		if ch == nil || ch.Status == 'D' {
			m.setNote("b blames a file as the commit has it: this one it deletes", false)
			return m, nil
		}
		return m.openBlame(f.id, ch.Path)
	case "e", "o":
		if ch == nil || ch.Status == 'D' {
			return m, nil
		}
		if k == "e" {
			return m.edit(ch.Path, 0)
		}
		return m.open(m.info.Root + "/" + ch.Path)
	case "c":
		if ch == nil || ch.Status == 'D' {
			return m, nil
		}
		path, id, short := ch.Path, f.id, git.Short(f.id)
		return m.confirm(fmt.Sprintf("Check out %s as it is in %s? Its uncommitted changes are lost", repo.Clean(path), short), func(m Model) (Model, tea.Cmd) {
			return m.run("checked out "+repo.Clean(path)+" from "+short, gitCmd("checkout", id, "--", path))
		})
	}
	m.cfiles[m.tab] = f
	return m, nil
}

// filesEsc steps back one level: from the diff to the files, from the
// files to the list. It reports whether it did anything.
func (m *Model) filesEsc() bool {
	if !m.filesOpen() {
		return false
	}
	f := m.cfiles[m.tab]
	if f.focus {
		f.focus = false
	} else {
		f.open = false
	}
	m.cfiles[m.tab] = f
	return true
}

// filesClick: a click on a file selects it, on the selected file focuses
// its diff, and in the diff focuses it.
func (m Model) filesClick(x, y int) (tea.Model, tea.Cmd) {
	f := m.cfiles[m.tab]
	wide := m.bodyWidth() >= sideBySide
	_, x0, x1 := m.tableGeometry()
	if (wide && x >= x1) || f.focus {
		if _, key := m.selectedChange(); key != "" {
			f.focus = true
		}
		m.cfiles[m.tab] = f
		return m, nil
	}
	y0 := chrome.Top + widget.CardTop + 1 // the card's top and titles
	rows := m.fileRows()
	if x < x0 || x >= x1 || y < y0 || y >= y0+m.filesRows() {
		return m, nil
	}
	cur := f.cur
	cur.Scroll(len(rows), m.filesRows())
	i := cur.Offset + y - y0
	if i >= len(rows) {
		return m, nil
	}
	if i == f.cur.Pos {
		if rows[i].file < 0 {
			return m.fileDirKey("enter", rows[i].dir)
		}
		f.focus = true
		m.cfiles[m.tab] = f
		return m, nil
	}
	f.cur.Pos, f.focus, f.scroll = i, false, 0
	f.cur.Scroll(len(rows), m.filesRows())
	m.cfiles[m.tab] = f
	return m, m.ensureChangeDiff()
}

func (m Model) bodyWidth() int {
	bw, _ := m.bodySize()
	return bw
}

func (m Model) filesHints() []string {
	h := func(k, d string) string { return chrome.Hint(k, d) }
	end := []string{h("?", "all keys"), h("q", "quit")}
	if m.cfiles[m.tab].focus {
		if m.canPatch() {
			return append([]string{h("↑↓", "line"), h("space", "pick line"), h("a", "pick hunk"), h("ctrl+p", "patch"), h("esc", "files")}, end...)
		}
		return append([]string{h("↑↓", "scroll"), h("esc", "files")}, end...)
	}
	if m.canPatch() {
		return append([]string{h("↑↓", "file"), h("enter", "diff"), h("space", "pick file"), h("ctrl+p", "patch"), h("c", "check out"), h("esc", "back")}, end...)
	}
	return append([]string{h("↑↓", "file"), h("enter", "diff"), h("c", "check out file"), h("e", "edit"), h("esc", "back")}, end...)
}

// compareKey is where a comparison's detail is kept in details.
func compareKey(from, to string) string { return "compare:" + from + ".." + to }

// loadCompare lists the files that differ between two commits, as git
// diff from to does.
func (m Model) loadCompare(from, to string) tea.Cmd {
	src := m.src
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		d := &commitDetail{against: from}
		d.changes, d.err = src.Changes(c, from, to)
		return detailMsg{id: compareKey(from, to), d: d}
	}
}

// markCompare is lazygit's diffing mode (W): the commit marked is what
// enter compares others against, until W on it again or esc.
// markBase marks the selected commit as the base of the next rebase, as
// lazygit's B: rebasing onto a branch (r in Branches) then replays only the
// commits above it, git rebase --onto <branch> <base>.
func (m Model) markBase() (Model, tea.Cmd) {
	id := m.selectedCommitID()
	switch {
	case id == "":
		return m, nil
	case m.base == id:
		m.base = ""
		m.setNote("cleared the rebase base", false)
	default:
		m.base = id
		m.setNote("rebase base: "+git.Short(id)+" · r on a branch (Branches) moves only the commits above it onto it · B or esc clears", false)
	}
	return m, nil
}

func (m Model) markCompare() (Model, tea.Cmd) {
	id := m.selectedCommitID()
	switch {
	case id == "":
		return m, nil
	case m.compare == id:
		m.compare = ""
		m.setNote("stopped comparing", false)
	default:
		m.compare = id
		m.setNote("comparing against "+git.Short(id)+": enter on another commit lists what differs · W or esc stops", false)
	}
	return m, nil
}
