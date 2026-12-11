package ui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/plan"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

var helpGroups = []chrome.Group{
	{Title: "General", Items: []chrome.Binding{
		{Keys: "1 – 5", Desc: "switch view"},
		{Keys: "tab", Desc: "next view"},
		{Keys: "↑↓ j k", Desc: "select; scroll a detail"},
		{Keys: "pgup pgdn", Desc: "a page up or down"},
		{Keys: "g G", Desc: "first, last"},
		{Keys: "enter →", Desc: "into the detail"},
		{Keys: "esc ←", Desc: "back"},
		{Keys: "? h", Desc: "toggle this help"},
		{Keys: "q ctrl+c", Desc: "quit"},
	}},
	{Title: "What will this do?", Items: []chrome.Binding{
		{Keys: "r", Desc: "preview git rebase <selected>"},
		{Keys: "x", Desc: "preview git reset --hard <selected>"},
		{Keys: "c", Desc: "preview git cherry-pick <selected>"},
		{Keys: "P", Desc: "preview git push --force-with-lease"},
	}},
	{Title: "Changes", Items: []chrome.Binding{
		{Keys: "s space", Desc: "stage the file, or the hunk"},
		{Keys: "u", Desc: "unstage the file, or the hunk"},
	}},
	{Title: "Reflog", Items: []chrome.Binding{
		{Keys: "b", Desc: "create a branch at the entry's commit"},
	}},
}

var helpNote = []string{
	"Previews change nothing: grove only runs git add, restore --staged, apply --cached",
	"and branch, and only when you press s, u or b. The Learn view explains what each view shows.",
}

func (m Model) hints() []string {
	h := func(k, d string) string { return chrome.Hint(k, d) }
	end := []string{h("?", "all keys"), h("q", "quit")}
	if m.plan != nil {
		return append([]string{h("↑↓", "scroll"), h("esc", "back")}, end...)
	}
	focus := m.panes[m.tab].focus
	switch m.tab {
	case tabGraph:
		if focus {
			return append([]string{h("↑↓", "scroll"), h("esc", "back"), h("r", "rebase onto"), h("x", "reset to")}, end...)
		}
		return append([]string{h("↑↓", "select"), h("enter", "detail"), h("r", "rebase onto"), h("x", "reset to"), h("c", "cherry-pick")}, end...)
	case tabChanges:
		if focus {
			return append([]string{h("↑↓", "hunk"), h("s", "stage hunk"), h("u", "unstage hunk"), h("esc", "files")}, end...)
		}
		return append([]string{h("↑↓", "select"), h("s", "stage"), h("u", "unstage"), h("enter", "hunks")}, end...)
	case tabBranches:
		return append([]string{h("↑↓", "select"), h("r", "rebase onto"), h("x", "reset to"), h("c", "cherry-pick"), h("P", "force-push")}, end...)
	case tabReflog:
		return append([]string{h("↑↓", "select"), h("enter", "detail"), h("b", "branch here")}, end...)
	}
	return append([]string{h("↑↓", "scroll"), h("tab", "next view")}, end...)
}

func (m Model) bodySize() (int, int) { return chrome.BodySize(m.w, m.h) }

// listRows is how many rows the current tab's table shows.
func (m Model) listRows() int {
	_, bh := m.bodySize()
	above := 0
	if m.tab == tabChanges || m.tab == tabReflog {
		above = 2
	}
	return widget.TableRows(bh, above)
}

func (m Model) listLen() int {
	switch m.tab {
	case tabGraph:
		return len(m.commits)
	case tabChanges:
		return len(m.files())
	case tabBranches:
		return len(m.refs)
	case tabReflog:
		return len(m.reflog)
	}
	return 0
}

// detailLines is the current tab's detail card content.
func (m Model) detailLines() []string {
	bw, _ := m.bodySize()
	w := widget.CardInner(detailWidth(bw))
	switch m.tab {
	case tabGraph:
		return m.commitLines(m.selectedCommitID(), w)
	case tabChanges:
		l, _ := m.fileLines(w)
		return l
	case tabBranches:
		return m.refLines(w)
	case tabReflog:
		return m.reflogLines(w)
	}
	return nil
}

func (m Model) detailRows() int {
	_, bh := m.bodySize()
	return widget.CardBody(bh)
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if m.question != nil {
		q := m.question
		m.question = nil
		if k == "y" {
			return m, q.yes()
		}
		return m, nil
	}
	switch k {
	case "ctrl+c":
		return m, tea.Quit
	case "q":
		if m.plan == nil && !m.help {
			return m, tea.Quit
		}
		m.plan, m.help = nil, false
		return m, nil
	case "?", "h":
		m.help = !m.help
		return m, nil
	case "esc":
		switch {
		case m.help:
			m.help = false
		case m.plan != nil:
			m.plan = nil
		default:
			m.panes[m.tab].focus = false
		}
		return m, nil
	case "1", "2", "3", "4", "5":
		return m.switchTab(tab(k[0] - '1'))
	case "tab":
		return m.switchTab((m.tab + 1) % numTabs)
	}
	if m.help {
		return m, nil
	}
	if m.tab == tabLearn {
		var cmd tea.Cmd
		m.learn, cmd = m.learn.Update(msg)
		return m, cmd
	}
	if m.src == nil || !m.loaded {
		return m, nil
	}
	if m.plan != nil {
		return m.planKey(k)
	}
	if m.panes[m.tab].focus {
		return m.detailKey(k)
	}
	return m.listKey(k)
}

func (m Model) switchTab(t tab) (tea.Model, tea.Cmd) {
	m.tab, m.help, m.plan = t, false, nil
	var cmds []tea.Cmd
	if t == tabChanges && !m.statusBusy && m.src != nil {
		m.statusBusy = true
		cmds = append(cmds, m.loadStatus())
	}
	return m, tea.Batch(append(cmds, m.ensure())...)
}

// move is how far a key moves a selection in a list rows tall, if it is
// a movement key.
func move(k string, rows, n int) (int, bool) {
	switch k {
	case "up", "k":
		return -1, true
	case "down", "j":
		return 1, true
	case "pgup", "ctrl+u":
		return -max(1, rows-1), true
	case "pgdown", "ctrl+d", " ":
		return max(1, rows-1), true
	case "home", "g":
		return -n, true
	case "end", "G":
		return n, true
	}
	return 0, false
}

func (m Model) listKey(k string) (tea.Model, tea.Cmd) {
	p := &m.panes[m.tab]
	if !(m.tab == tabChanges && k == " ") {
		if d, ok := move(k, m.listRows(), m.listLen()); ok {
			p.cur.Move(d, m.listLen(), m.listRows())
			p.scroll, m.hunk = 0, 0
			m.moves++
			return m, m.settled()
		}
	}
	switch k {
	case "enter", "right", "l":
		if m.listLen() > 0 {
			p.focus = true
		}
		return m, m.ensure()
	}
	switch m.tab {
	case tabGraph:
		if id := m.selectedCommitID(); id != "" {
			return m.previewKey(k, plan.Target{Name: git.Short(id), Commit: id})
		}
	case tabBranches:
		if r := m.selectedRef(); r != nil {
			return m.previewKey(k, plan.Target{Name: r.Short, Commit: r.Commit})
		}
		return m.previewKey(k, plan.Target{})
	case tabChanges:
		return m.stageKey(k, nil)
	case tabReflog:
		if k == "b" {
			return m.askRescue()
		}
	}
	return m, nil
}

func (m Model) detailKey(k string) (tea.Model, tea.Cmd) {
	p := &m.panes[m.tab]
	if k == "esc" || k == "left" {
		p.focus = false
		return m, nil
	}
	if m.tab == tabChanges {
		refs, _ := m.hunks()
		switch k {
		case "up", "k", "down", "j":
			d := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1}[k]
			m.hunk = max(0, min(len(refs)-1, m.hunk+d))
			bw, _ := m.bodySize()
			_, starts := m.fileLines(widget.CardInner(detailWidth(bw)))
			if m.hunk < len(starts) {
				p.scroll = max(0, starts[m.hunk]-2)
			}
			return m, nil
		case "s", " ", "u":
			if m.hunk < len(refs) {
				h := refs[m.hunk]
				return m.stageKey(k, &h)
			}
			return m, nil
		}
	}
	if d, ok := move(k, m.detailRows(), len(m.detailLines())); ok {
		p.scroll = clampScroll(p.scroll+d, len(m.detailLines()), m.detailRows())
		return m, nil
	}
	switch m.tab {
	case tabGraph:
		if id := m.selectedCommitID(); id != "" {
			return m.previewKey(k, plan.Target{Name: git.Short(id), Commit: id})
		}
	case tabBranches:
		if r := m.selectedRef(); r != nil {
			return m.previewKey(k, plan.Target{Name: r.Short, Commit: r.Commit})
		}
	case tabReflog:
		if k == "b" {
			return m.askRescue()
		}
	}
	return m, nil
}

func (m Model) planKey(k string) (tea.Model, tea.Cmd) {
	bw, bh := m.bodySize()
	_, th := m.planLayout(bw, bh)
	rows := widget.CardBody(th)
	n := len(m.planLines(widget.CardInner(bw)))
	if m.plan.loading || m.plan.err != nil {
		return m, nil
	}
	if d, ok := move(k, rows, n); ok {
		pv := *m.plan
		pv.scroll = clampScroll(pv.scroll+d, n, rows)
		m.plan = &pv
	}
	return m, nil
}

// previewKey opens the "what will this do?" screen for r, x, c or P.
func (m Model) previewKey(k string, t plan.Target) (tea.Model, tea.Cmd) {
	var op plan.Op
	switch k {
	case "r":
		op = plan.Rebase
	case "x":
		op = plan.Reset
	case "c":
		op = plan.CherryPick
	case "P":
		op = plan.ForcePush
	default:
		return m, nil
	}
	if op != plan.ForcePush && t.Commit == "" {
		return m, nil
	}
	m.plan = &planView{op: op, loading: true}
	return m, m.loadPlan(op, t)
}

// stageKey stages or unstages the selected file, or hunk h of it.
func (m Model) stageKey(k string, h *hunkRef) (tea.Model, tea.Cmd) {
	f := m.selectedFile()
	if f == nil {
		return m, nil
	}
	src := m.src
	file := *f
	stage := k == "s" || k == " "
	if !stage && k != "u" {
		return m, nil
	}
	if h != nil {
		d := m.diffs[f.Path]
		if d == nil || d.loading {
			return m, nil
		}
		if h.staged == stage {
			return m, nil // already on that side
		}
		fd := d.unstaged
		note := "staged a hunk of " + f.Path
		if h.staged {
			fd, note = d.staged, "unstaged a hunk of "+f.Path
		}
		patch := fd.Patch(h.i)
		if patch == "" {
			m.setNote("this hunk was cut short: stage the whole file, or use git add -p", true)
			return m, nil
		}
		return m, m.act(note, func(c context.Context) error { return src.ApplyCached(c, patch, h.staged) })
	}
	if stage {
		if !file.HasUnstaged() {
			return m, nil
		}
		return m, m.act("git add "+file.Path, func(c context.Context) error { return src.Stage(c, file) })
	}
	if !file.HasStaged() {
		return m, nil
	}
	return m, m.act("git restore --staged "+file.Path, func(c context.Context) error { return src.Unstage(c, file) })
}

// askRescue asks before creating a branch at the selected reflog entry.
func (m Model) askRescue() (tea.Model, tea.Cmd) {
	e := m.selectedReflog()
	if e == nil {
		return m, nil
	}
	id, name, src := e.ID, rescueName(e.ID), m.src
	m.question = &question{
		msg: fmt.Sprintf("Create branch %s at %s?", name, git.Short(id)),
		yes: func() tea.Cmd {
			return m.act("created branch "+name, func(c context.Context) error { return src.CreateBranch(c, name, id) })
		},
	}
	return m, nil
}

// tableGeometry is where the current tab's table rows are drawn: the
// screen row of the first, and the columns the table spans.
func (m Model) tableGeometry() (firstY, x0, x1 int) {
	bw, _ := m.bodySize()
	lw := bw
	if bw >= sideBySide {
		lw, _ = split(bw)
	}
	above := 0
	if m.tab == tabChanges || m.tab == tabReflog {
		above = 2
	}
	// The card's top border and padding row, the lines above, the titles.
	return chrome.Top + 2 + above + 1, 1, 1 + lw
}

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && (msg.Y == chrome.TabRow || msg.Y == chrome.TabRow+1) {
		if i, ok := m.header().TabAt(msg.X, m.w); ok {
			return m.switchTab(tab(i))
		}
		return m, nil
	}
	if m.help || m.src == nil || !m.loaded {
		return m, nil
	}
	if m.tab == tabLearn {
		var cmd tea.Cmd
		m.learn, cmd = m.learn.Update(msg)
		return m, cmd
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		key := "down"
		if msg.Button == tea.MouseButtonWheelUp {
			key = "up"
		}
		if m.plan != nil {
			return m.planKey(key)
		}
		bw, _ := m.bodySize()
		_, _, x1 := m.tableGeometry()
		inDetail := m.panes[m.tab].focus || (bw >= sideBySide && msg.X > x1)
		if inDetail && m.tab != tabChanges {
			p := &m.panes[m.tab]
			p.scroll = clampScroll(p.scroll+map[string]int{"up": -3, "down": 3}[key], len(m.detailLines()), m.detailRows())
			return m, nil
		}
		if inDetail {
			return m, nil
		}
		return m.listKey(key)
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress || m.plan != nil || m.panes[m.tab].focus {
			return m, nil
		}
		y0, x0, x1 := m.tableGeometry()
		p := &m.panes[m.tab]
		if msg.X < x0 || msg.X >= x1 || msg.Y < y0 || msg.Y >= y0+m.listRows() {
			return m, nil
		}
		cur := p.cur
		cur.Scroll(m.listLen(), m.listRows())
		if i := cur.Offset + msg.Y - y0; i < m.listLen() {
			p.cur.Pos = i
			p.cur.Scroll(m.listLen(), m.listRows())
			p.scroll, m.hunk = 0, 0
		}
		m.moves++
		return m, m.settled()
	}
	return m, nil
}
