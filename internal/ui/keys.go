package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/repo"

	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// The keys follow lazygit's, view by view, so they carry over. What grove
// adds: anything that rewrites history or loses work shows "What will
// this do?" or asks first, and every command it runs is in the command
// log (@).
var helpGroups = []chrome.Group{
	{Title: "Everywhere", Items: []chrome.Binding{
		{Keys: "1 – 6  tab", Desc: "switch view"},
		{Keys: "↑↓ j k", Desc: "select; scroll a detail"},
		{Keys: ", .  pgup pgdn", Desc: "a page up or down"},
		{Keys: "< >  home end", Desc: "first, last"},
		{Keys: "enter", Desc: "a commit's files, then a file's diff"},
		{Keys: "→ l", Desc: "into the detail"},
		{Keys: "esc ← h", Desc: "back"},
		{Keys: "/  n N", Desc: "search; next, previous match"},
		{Keys: "[ ]", Desc: "previous, next sub-tab (Branches)"},
		{Keys: "P  p  f", Desc: "push, pull, fetch"},
		{Keys: "z  Z", Desc: "undo, redo (through the reflog)"},
		{Keys: "m", Desc: "continue, abort or skip a rebase or merge"},
		{Keys: "R", Desc: "refresh"},
		{Keys: "ctrl+w", Desc: "diffs: ignore whitespace, or not"},
		{Keys: "{ }", Desc: "diffs: less, more context"},
		{Keys: "@", Desc: "command log: everything grove ran"},
		{Keys: "ctrl+r", Desc: "switch to a recent repository"},
		{Keys: ":", Desc: "run a shell command"},
		{Keys: "!", Desc: "your commands, from the config file"},
		{Keys: "ctrl+z", Desc: "suspend grove"},
		{Keys: "?", Desc: "toggle this help"},
		{Keys: "q ctrl+c", Desc: "quit"},
	}},
	{Title: "Changes", Items: []chrome.Binding{
		{Keys: "space", Desc: "stage or unstage the file"},
		{Keys: "a", Desc: "stage or unstage everything"},
		{Keys: "enter", Desc: "stage by hunk or line; resolve conflicts"},
		{Keys: "c  w", Desc: "commit; commit without hooks"},
		{Keys: "C", Desc: "commit in your editor"},
		{Keys: "A", Desc: "amend the last commit"},
		{Keys: "x", Desc: "discard the file's changes"},
		{Keys: "D", Desc: "discard or reset everything…"},
		{Keys: "s  S", Desc: "stash all; stash options…"},
		{Keys: "i", Desc: "ignore the file"},
		{Keys: "b", Desc: "blame the file: the commit behind each line"},
		{Keys: "e  o", Desc: "edit, open the file"},
		{Keys: "y", Desc: "copy the path"},
		{Keys: "M", Desc: "merge conflict options…"},
		{Keys: "ctrl+b", Desc: "show only staged, unstaged… files"},
		{Keys: "`", Desc: "the files as a tree, or a list"},
		{Keys: "ctrl+f", Desc: "find the commit to fix up"},
	}},
	{Title: "Changes detail", Items: []chrome.Binding{
		{Keys: "↑↓", Desc: "select a line (or a hunk)"},
		{Keys: "space", Desc: "stage or unstage the line or hunk"},
		{Keys: "v", Desc: "select a range of lines"},
		{Keys: "a", Desc: "select by hunk, or by line"},
		{Keys: "← →", Desc: "a conflict: previous, next"},
		{Keys: "o t b", Desc: "a conflict: keep ours, theirs, both"},
	}},
	{Title: "Graph (commits)", Items: []chrome.Binding{
		{Keys: "space", Desc: "check out the commit"},
		{Keys: "r  R", Desc: "reword; reword in your editor"},
		{Keys: "s  f", Desc: "squash, fixup into the commit below"},
		{Keys: "d  e", Desc: "drop; stop here to edit"},
		{Keys: "ctrl+j ctrl+k", Desc: "move down, up"},
		{Keys: "A", Desc: "amend the staged changes into it"},
		{Keys: "F  S", Desc: "create a fixup! commit; autosquash"},
		{Keys: "a", Desc: "author: reset, set, add a co-author…"},
		{Keys: "t", Desc: "revert"},
		{Keys: "C  V", Desc: "copy for cherry-pick; paste"},
		{Keys: "g", Desc: "reset to it (soft, mixed, hard)…"},
		{Keys: "n  T", Desc: "new branch, tag at it"},
		{Keys: "b", Desc: "bisect…"},
		{Keys: "y  o", Desc: "copy…; open in the browser"},
		{Keys: "ctrl+s", Desc: "filter by path, author, or text added or removed…"},
		{Keys: "space a", Desc: "in its files: pick for a patch"},
		{Keys: "`", Desc: "in its files: a tree, or a list"},
		{Keys: "b", Desc: "in its files: blame the file; L a line's history"},
		{Keys: "ctrl+p", Desc: "the patch picked: remove, move, apply…"},
		{Keys: "W", Desc: "compare others with it"},
		{Keys: "B", Desc: "mark as a rebase's base: r moves only what is above"},
		{Keys: "i", Desc: "interactive rebase down to it: plan steps, then run"},
	}},
	{Title: "Branches", Items: []chrome.Binding{
		{Keys: "space", Desc: "check out"},
		{Keys: "n  c", Desc: "new branch; check out by name"},
		{Keys: "-  F", Desc: "previous branch; force check out"},
		{Keys: "d  R", Desc: "delete…; rename"},
		{Keys: "M  r", Desc: "merge into, rebase onto the current"},
		{Keys: "f  u", Desc: "fast-forward; upstream…"},
		{Keys: "T  P", Desc: "new tag; push the tag (Tags)"},
		{Keys: "g", Desc: "reset to it…"},
		{Keys: "o  y", Desc: "pull request; copy the name"},
		{Keys: "w  s", Desc: "a worktree for the branch; sort…"},
		{Keys: "n d e f", Desc: "Remotes: add, remove, edit, fetch"},
		{Keys: "space n d", Desc: "Worktrees: open in grove, add, remove"},
		{Keys: "space u U", Desc: "Submodules: open, update one, update all"},
		{Keys: "n e d", Desc: "Submodules: add, change URL, remove"},
	}},
	{Title: "Reflog and Stash", Items: []chrome.Binding{
		{Keys: "space", Desc: "Reflog: check out; Stash: apply"},
		{Keys: "n", Desc: "new branch from it"},
		{Keys: "b", Desc: "Reflog: a branch at it, to rescue it"},
		{Keys: "g", Desc: "Reflog: reset to it…; Stash: pop"},
		{Keys: "C", Desc: "Reflog: copy for cherry-pick"},
		{Keys: "d  r", Desc: "Stash: drop; rename"},
	}},
}

// helpFor is the help for the current view, as lazygit's ?: the keys
// that work everywhere, then the view's own.
func (m Model) helpFor() []chrome.Group {
	if m.helpAll {
		return helpGroups
	}
	want := map[tab][]string{
		tabGraph:    {"Graph (commits)"},
		tabChanges:  {"Changes", "Changes detail"},
		tabBranches: {"Branches"},
		tabReflog:   {"Reflog and Stash"},
		tabStash:    {"Reflog and Stash"},
	}[m.tab]
	if want == nil {
		return helpGroups
	}
	out := []chrome.Group{helpGroups[0]}
	for _, g := range helpGroups[1:] {
		for _, t := range want {
			if g.Title == t {
				out = append(out, g)
			}
		}
	}
	return out
}

var helpNote = []string{
	"Anything that rewrites history or discards work shows what it will do, or asks, first. Every",
	"command grove runs is in the command log (@), and z undoes it through the reflog.",
}

func (m Model) hints() []string {
	hs := m.baseHints()
	if m.searching() != nil && m.plan == nil && m.menu == nil && m.failure == nil && !m.showLog && m.commit == nil {
		hs = append([]string{chrome.Hint("n N", "next match"), chrome.Hint("esc", "end search")}, hs...)
	}
	return hs
}

func (m Model) baseHints() []string {
	h := func(k, d string) string { return chrome.Hint(k, d) }
	end := []string{h("?", "all keys"), h("q", "quit")}
	if m.plan != nil {
		if len(m.plan.run) > 0 && !m.plan.loading && m.plan.err == nil && !m.plan.p.Noop {
			return append([]string{h("enter", "run it"), h("↑↓", "scroll"), h("esc", "cancel")}, end...)
		}
		return append([]string{h("↑↓", "scroll"), h("esc", "back")}, end...)
	}
	if m.showLog {
		return append([]string{h("↑↓", "scroll"), h("esc", "close")}, end...)
	}
	if m.irebase != nil && m.tab == tabGraph && m.failure == nil && m.menu == nil && !m.filesOpen() {
		return irebaseHints()
	}
	if m.blame != nil && m.failure == nil && m.menu == nil {
		return m.blameHints()
	}
	if m.failure != nil {
		hs := []string{h("↑↓", "scroll"), h("esc", "close")}
		if m.failure.retry != nil {
			hs = append(hs, h("t", "run in the terminal"))
		}
		return append(hs, end...)
	}
	if m.menu != nil {
		return append([]string{h("↑↓", "select"), h("enter", "choose"), h("esc", "cancel")}, end...)
	}
	if m.filesOpen() {
		return m.filesHints()
	}
	if c := m.commit; c != nil {
		if c.inBody {
			return []string{h("ctrl+s", "commit"), h("tab", "summary"), h("esc", "cancel")}
		}
		return []string{h("enter", "commit"), h("tab", "description"), h("esc", "cancel")}
	}
	focus := m.panes[m.tab].focus
	switch m.tab {
	case tabGraph:
		return append([]string{h("space", "checkout"), h("r", "reword"), h("s", "squash"), h("d", "drop"), h("g", "reset"), h("C", "copy")}, end...)
	case tabChanges:
		if focus {
			if f := m.selectedFile(); f != nil && f.Conflicted() {
				return append([]string{h("← →", "conflict"), h("o", "ours"), h("t", "theirs"), h("b", "both"), h("esc", "files")}, end...)
			}
			unit := "line"
			if !m.lineMode {
				unit = "hunk"
			}
			return append([]string{h("↑↓", unit), h("space", "stage "+unit), h("a", "by line/hunk"), h("v", "range"), h("esc", "files")}, end...)
		}
		return append([]string{h("space", "stage"), h("c", "commit"), h("a", "all"), h("x", "discard"), h("s", "stash"), h("enter", "lines")}, end...)
	case tabBranches:
		switch m.branchTab {
		case subRemotes:
			return append([]string{h("n", "add"), h("d", "remove"), h("e", "edit url"), h("f", "fetch"), h("[ ]", "tabs")}, end...)
		case subWorktrees:
			return append([]string{h("space", "open"), h("n", "new"), h("d", "remove"), h("[ ]", "tabs")}, end...)
		case subSubmodules:
			return append([]string{h("space", "open"), h("u", "update"), h("n", "add"), h("d", "remove"), h("[ ]", "tabs")}, end...)
		case subTags:
			return append([]string{h("space", "checkout"), h("n", "new"), h("d", "delete"), h("P", "push tag"), h("[ ]", "tabs")}, end...)
		}
		return append([]string{h("space", "checkout"), h("n", "new"), h("M", "merge"), h("r", "rebase"), h("d", "delete"), h("[ ]", "tabs")}, end...)
	case tabReflog:
		return append([]string{h("space", "checkout"), h("n", "branch here"), h("g", "reset to"), h("C", "copy")}, end...)
	case tabStash:
		return append([]string{h("space", "apply"), h("g", "pop"), h("d", "drop"), h("n", "branch"), h("r", "rename")}, end...)
	}
	return append([]string{h("↑↓", "scroll"), h("tab", "next view")}, end...)
}

func (m Model) bodySize() (int, int) { return chrome.BodySize(m.w, m.h) }

// above is how many lines a tab's list card shows above its table.
func (m Model) above() int {
	if m.tab == tabChanges || m.tab == tabReflog {
		return 2
	}
	return 0
}

// listRows is how many rows the current tab's table shows.
func (m Model) listRows() int {
	_, bh := m.bodySize()
	return widget.TableRows(bh, m.above())
}

// scrollList keeps the selection of tab's list in view. The Graph list
// has more lines than commits (the lines joining lanes): its offset
// counts lines, its selection commits.
func (m Model) scrollList(t tab, cur *widget.Cursor) {
	if t != tabGraph {
		cur.Scroll(m.listLen(), m.listRows())
		return
	}
	cur.Pos = max(0, min(len(m.commits)-1, cur.Pos))
	cur.Offset = m.graphCursor(*cur).Offset
}

// moveList moves the selection of tab's list by d.
func (m Model) moveList(t tab, cur *widget.Cursor, d int) {
	n := m.listLen()
	if t == tabGraph {
		n = len(m.commits)
	}
	cur.Pos = max(0, min(n-1, cur.Pos+d))
	m.scrollList(t, cur)
}

// helpKey scrolls the help, or switches it between this view's keys and
// every view's.
func (m Model) helpKey(k string) Model {
	if k == "a" {
		m.helpAll, m.helpOff = !m.helpAll, 0
		return m
	}
	_, bh := chrome.BodySize(m.w, m.h)
	if d, ok := move(k, widget.CardBody(bh), m.helpLen()); ok {
		m.helpOff = m.clampHelp(m.helpOff + d)
	}
	return m
}

// helpLen is how many lines the help has at this size.
func (m Model) helpLen() int {
	bw, _ := chrome.BodySize(m.w, m.h)
	return len(chrome.HelpLines(m.helpFor(), helpNote, bw))
}

func (m Model) clampHelp(off int) int {
	_, bh := chrome.BodySize(m.w, m.h)
	return clampScroll(off, m.helpLen(), widget.CardBody(bh))
}

func (m Model) listLen() int {
	switch m.tab {
	case tabGraph:
		return len(m.commits)
	case tabChanges:
		return len(m.changeRows())
	case tabBranches:
		return m.branchLen()
	case tabReflog:
		return len(m.reflog)
	case tabStash:
		return len(m.stashes)
	}
	return 0
}

// detailLines is the current tab's detail card content.
func (m Model) detailLines() []string {
	w := widget.CardInner(m.detailW())
	if m.filesOpen() {
		return m.changeDiffLines(w)
	}
	switch m.tab {
	case tabGraph:
		return m.commitLines(m.selectedCommitID(), w)
	case tabChanges:
		if dir := m.selectedDir(); dir != "" {
			return m.dirLines(dir, w)
		}
		l, _, _, _ := m.fileLines(w)
		return l
	case tabBranches:
		return m.branchDetail(w)
	case tabReflog:
		return m.reflogLines(w)
	case tabStash:
		return m.stashLines(w)
	}
	return nil
}

func (m Model) detailRows() int {
	_, bh := m.bodySize()
	return widget.CardBody(bh)
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	switch {
	case m.prompt != nil:
		return m.promptKey(msg)
	case m.commit != nil:
		return m.commitKey(msg)
	case m.question != nil:
		q := m.question
		m.question = nil
		if k == "y" {
			return q.yes(m)
		}
		return m, nil
	case m.failure != nil:
		if k == "t" && m.failure.retry != nil {
			c := *m.failure.retry
			m.failure = nil
			return m.runInTerminal("ran "+c.String(), c)
		}
		return m.failureKey(k)
	case m.menu != nil:
		return m.menuKey(k)
	case m.showLog:
		if k == "esc" || k == "@" || k == "q" {
			m.showLog = false
			return m, nil
		}
		if d, ok := move(k, m.detailRows(), len(m.logLines(80))); ok {
			m.logScroll = clampScroll(m.logScroll+d, len(m.logLines(widget.CardInner(m.detailWidth(m.bodyW())))), m.detailRows())
		}
		return m, nil
	}
	if m.irebase != nil && m.tab == tabGraph && !m.help && m.plan == nil && !m.filesOpen() {
		if mm, cmd, ok := m.irebaseKey(k); ok {
			return mm, cmd
		}
	}
	if m.blame != nil && !m.help && m.plan == nil {
		mm, cmd, ok := m.blameKey(k)
		if ok {
			return mm, cmd
		}
		m = mm
	}
	switch k {
	case "q":
		if m.plan == nil && !m.help {
			return m, tea.Quit
		}
		m.plan, m.help = nil, false
		return m, nil
	case "?":
		m.help, m.helpOff, m.helpAll = !m.help, 0, false
		return m, nil
	case "esc":
		p := &m.panes[m.tab]
		switch {
		case m.help:
			m.help = false
		case m.plan != nil:
			m.plan = nil
		case m.searching() != nil:
			m.search = nil
			m.note = ""
		case m.filesEsc():
		case p.anchor >= 0:
			p.anchor = -1
		case len(m.copied) > 0 && !p.focus && m.tab == tabGraph:
			m.copied = nil
			m.setNote("cleared the commits copied for cherry-picking", false)
		case m.base != "" && !p.focus && m.tab == tabGraph:
			m.base = ""
			m.setNote("cleared the rebase base", false)
		case m.compare != "" && !p.focus && m.tab == tabGraph:
			m.compare = ""
			m.setNote("stopped comparing", false)
		case !m.filter.Empty() && !p.focus && m.tab == tabGraph:
			return m.setFilter(repo.Filter{})
		case !p.focus && len(m.parents) > 0:
			return m.back()
		default:
			p.focus = false
		}
		return m, nil
	case "1", "2", "3", "4", "5", "6":
		return m.switchTab(tab(k[0] - '1'))
	case "tab":
		return m.switchTab((m.tab + 1) % numTabs)
	case "shift+tab":
		return m.switchTab((m.tab + numTabs - 1) % numTabs)
	case "ctrl+z":
		return m, tea.Suspend
	}
	if m.help {
		return m.helpKey(k), nil
	}
	if m.tab == tabLearn {
		var cmd tea.Cmd
		m.learn, cmd = m.learn.Update(msg)
		return m, cmd
	}
	if m.src == nil && k == "ctrl+r" {
		return m.recentMenu()
	}
	if m.src == nil || !m.loaded {
		return m, nil
	}
	if m.plan != nil {
		return m.planKey(k)
	}
	if mm, cmd, ok := m.universalKey(k); ok {
		return mm, cmd
	}
	if mm, cmd, ok := m.searchKey(k); ok {
		return mm, cmd
	}
	if m.filesOpen() {
		return m.commitFilesKey(k)
	}
	if m.panes[m.tab].focus {
		return m.detailKey(msg)
	}
	return m.listKey(k)
}

// universalKey handles the keys that work in every view.
func (m Model) universalKey(k string) (Model, tea.Cmd, bool) {
	var cmd tea.Cmd
	switch k {
	case "R":
		m.statusBusy, m.busy = true, true
		m.details, m.diffs, m.stashDetails = map[string]*commitDetail{}, map[string]*fileDiff{}, map[string]*commitDetail{}
		m.setNote("refreshed", false)
		return m, tea.Batch(m.loadStatus(), m.startReload()), true
	case "@":
		m.showLog, m.logScroll = true, 0
		return m, nil, true
	case ":":
		m, cmd = m.ask("Shell command", "", func(m Model, line string) (Model, tea.Cmd) { return m.shell(line) })
		return m, cmd, true
	case "!":
		m, cmd = m.commandsMenu()
		return m, cmd, true
	case "P":
		m, cmd = m.push()
		return m, cmd, true
	case "p":
		m, cmd = m.pull()
		return m, cmd, true
	case "z":
		m, cmd = m.undo()
		return m, cmd, true
	case "Z":
		m, cmd = m.redoKey()
		return m, cmd, true
	case "m":
		if m.info.State != "" {
			m, cmd = m.inProgressMenu()
			return m, cmd, true
		}
	case "ctrl+r":
		if m.tab == tabGraph && len(m.copied) > 0 {
			return m, nil, false // clears the commits copied, as in lazygit
		}
		m, cmd = m.recentMenu()
		return m, cmd, true
	case "ctrl+w", "{", "}":
		m, cmd = m.diffOption(k)
		return m, cmd, true
	case "[", "]":
		if m.tab == tabBranches {
			d := 1
			if k == "[" {
				d = numSub - 1
			}
			m.setBranchTab((m.branchTab + d) % numSub)
			m.moves++
			return m, m.settled(), true
		}
	case "f":
		// Fetch, except where f means something else (fixup, fast-forward).
		if m.tab == tabChanges && !m.panes[m.tab].focus || m.tab == tabStash || m.tab == tabReflog {
			m, cmd = m.fetch("")
			return m, cmd, true
		}
	}
	return m, nil, false
}

func (m Model) switchTab(t tab) (tea.Model, tea.Cmd) {
	m.tab, m.help, m.plan, m.menu, m.search = t, false, nil, nil, nil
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
	case "pgup", ",", "ctrl+u":
		return -max(1, rows-1), true
	case "pgdown", ".", "ctrl+d":
		return max(1, rows-1), true
	case "home", "<":
		return -n, true
	case "end", ">":
		return n, true
	}
	return 0, false
}

func (m Model) listKey(k string) (tea.Model, tea.Cmd) {
	p := &m.panes[m.tab]
	if d, ok := move(k, m.listRows(), m.listLen()); ok {
		m.moveList(m.tab, &p.cur, d)
		p.scroll, m.hunk, m.line, m.conflict = 0, 0, 0, 0
		m.moves++
		return m, m.settled()
	}
	if k == "enter" && (m.tab == tabGraph || m.tab == tabReflog || m.tab == tabStash) {
		return m.openFiles()
	}
	if m.tab == tabChanges {
		if k == "`" {
			m.tree = !m.tree
			m.panes[tabChanges].cur = widget.Cursor{}
			m.moves++
			return m, m.settled()
		}
		if dir := m.selectedDir(); dir != "" {
			if mm, cmd, ok := m.dirKey(k, dir); ok {
				return mm, cmd
			}
		}
	}
	switch k {
	case "enter", "right", "l":
		if m.listLen() > 0 {
			p.focus = true
			m.line, m.hunk, m.conflict = 0, 0, 0
			m.lineMode = true
		}
		return m, m.ensure()
	case "ctrl+s":
		if m.tab == tabGraph {
			return m.filterMenu()
		}
	case "ctrl+b":
		if m.tab == tabChanges {
			return m.fileFilterMenu()
		}
	case "ctrl+f":
		if m.tab == tabChanges {
			return m.findBase()
		}
	case "ctrl+p":
		if m.tab == tabGraph {
			return m.patchMenu()
		}
	case "W":
		if m.tab == tabGraph {
			return m.markCompare()
		}
	case "B":
		if m.tab == tabGraph {
			return m.markBase()
		}
	case "v":
		if m.tab == tabGraph {
			if p.anchor >= 0 {
				p.anchor = -1
			} else {
				p.anchor = p.cur.Pos
			}
			return m, nil
		}
	}
	var mm Model
	var cmd tea.Cmd
	switch m.tab {
	case tabGraph:
		mm, cmd = m.commitsKey(k)
	case tabChanges:
		mm, cmd = m.filesKey(k)
	case tabBranches:
		mm, cmd = m.branchesKey(k)
	case tabReflog:
		mm, cmd = m.reflogKey(k)
	case tabStash:
		mm, cmd = m.stashKey(k)
	default:
		return m, nil
	}
	return mm, cmd
}

func (m Model) detailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	p := &m.panes[m.tab]
	if k == "esc" || k == "left" && m.tab != tabChanges || k == "h" {
		p.focus = false
		p.anchor = -1
		return m, nil
	}
	if m.tab == tabChanges {
		return m.stagingKey(k)
	}
	if d, ok := move(k, m.detailRows(), len(m.detailLines())); ok {
		p.scroll = clampScroll(p.scroll+d, len(m.detailLines()), m.detailRows())
		return m, nil
	}
	return m.listKey(k)
}

func (m Model) planKey(k string) (tea.Model, tea.Cmd) {
	bw, bh := m.bodySize()
	_, th := m.planLayout(bw, bh)
	rows := widget.CardBody(th)
	if m.plan.loading || m.plan.err != nil {
		return m, nil
	}
	if k == "enter" && len(m.plan.run) > 0 && !m.plan.p.Noop {
		pv := m.plan
		m.plan = nil
		if pv.base != "" {
			m.base = "" // the base has served
		}
		return m.run(pv.note, pv.run...)
	}
	n := len(m.planLines(widget.CardInner(bw)))
	if d, ok := move(k, rows, n); ok {
		pv := *m.plan
		pv.scroll = clampScroll(pv.scroll+d, n, rows)
		m.plan = &pv
	}
	return m, nil
}

// tableGeometry is where the current tab's table rows are drawn: the
// screen row of the first, and the columns the table spans.
func (m Model) tableGeometry() (firstY, x0, x1 int) {
	bw, _ := m.bodySize()
	lw := bw
	if bw >= sideBySide {
		lw, _ = m.split(bw)
	}
	// The card's top, the lines above, the titles.
	return chrome.Top + widget.CardTop + m.above() + 1, 1, 1 + lw
}

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && (msg.Y == chrome.TabRow || msg.Y == chrome.TabRow+1) {
		if i, ok := m.header().TabAt(msg.X, m.w); ok {
			return m.switchTab(tab(i))
		}
		return m, nil
	}
	if m.help && (msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown) {
		d := 3
		if msg.Button == tea.MouseButtonWheelUp {
			d = -3
		}
		m.helpOff = m.clampHelp(m.helpOff + d)
		return m, nil
	}
	if m.help || m.src == nil || !m.loaded || m.prompt != nil || m.commit != nil || m.question != nil {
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
		switch {
		case m.plan != nil:
			return m.planKey(key)
		case m.menu != nil:
			return m.menuKey(key)
		case m.failure != nil:
			return m.failureKey(key)
		}
		if m.filesOpen() {
			f := m.cfiles[m.tab]
			_, _, x1 := m.tableGeometry()
			if f.focus || (m.bodyWidth() >= sideBySide && msg.X > x1) {
				lines := m.changeDiffLines(widget.CardInner(m.detailW()))
				f.scroll = clampScroll(f.scroll+map[string]int{"up": -3, "down": 3}[key], len(lines), m.detailRows())
				m.cfiles[m.tab] = f
				return m, nil
			}
			return m.commitFilesKey(key)
		}
		bw, _ := m.bodySize()
		_, _, x1 := m.tableGeometry()
		inDetail := m.panes[m.tab].focus || (bw >= sideBySide && msg.X > x1)
		if inDetail {
			p := &m.panes[m.tab]
			p.scroll = clampScroll(p.scroll+map[string]int{"up": -3, "down": 3}[key], len(m.detailLines()), m.detailRows())
			return m, nil
		}
		return m.listKey(key)
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress || m.plan != nil || m.menu != nil || m.failure != nil || m.showLog {
			return m, nil
		}
		if m.filesOpen() {
			return m.filesClick(msg.X, msg.Y)
		}
		return m.click(msg.X, msg.Y)
	}
	return m, nil
}

// click acts as lazygit does: a click on a row selects it, a click on the
// selected row opens its detail, and a click in the detail focuses it, on
// the clicked line of a diff.
func (m Model) click(x, y int) (tea.Model, tea.Cmd) {
	bw, _ := m.bodySize()
	y0, x0, x1 := m.tableGeometry()
	p := &m.panes[m.tab]
	wide := bw >= sideBySide
	if (wide && x >= x1 && !m.fullDetail()) || ((!wide || m.fullDetail()) && p.focus) {
		return m.clickDetail(x, y)
	}
	if !wide && p.focus || x < x0 || x >= x1 || y < y0 || y >= y0+m.listRows() {
		return m, nil
	}
	cur := p.cur
	m.scrollList(m.tab, &cur)
	i := cur.Offset + y - y0
	if m.tab == tabGraph {
		// A click on a line joining lanes selects nothing.
		if i >= len(m.glines) || !m.glines[i].own {
			return m, nil
		}
		i = m.glines[i].commit
	}
	if i >= m.listLen() {
		return m, nil
	}
	if i == p.cur.Pos {
		if p.focus {
			return m, nil
		}
		return m.listKey("enter")
	}
	p.focus, p.anchor = false, -1
	p.cur.Pos = i
	m.scrollList(m.tab, &p.cur)
	p.scroll, m.hunk, m.line, m.conflict = 0, 0, 0, 0
	m.moves++
	return m, m.settled()
}

// clickDetail focuses the detail and, in a diff in Changes, selects the
// clicked line (or conflict).
func (m Model) clickDetail(x, y int) (tea.Model, tea.Cmd) {
	p := &m.panes[m.tab]
	var cmd tea.Cmd
	if !p.focus {
		var tm tea.Model
		tm, cmd = m.listKey("enter")
		m = tm.(Model)
		p = &m.panes[m.tab]
	}
	if !p.focus || m.tab != tabChanges {
		return m, cmd
	}
	// The card's top comes before its first line.
	row := clampScroll(p.scroll, len(m.detailLines()), m.detailRows()) + y - (chrome.Top + widget.CardTop)
	if row < 0 {
		return m, cmd
	}
	bw, _ := m.bodySize()
	_, hunkRows, rows, hits := m.fileLines(widget.CardInner(m.detailW()))
	if f := m.selectedFile(); f != nil && f.Conflicted() {
		for i, r := range rows {
			if row >= r {
				m.conflict = i
			}
		}
		return m, cmd
	}
	if hit, ok := hits.rows[row]; ok {
		// The detail's text starts after the card's border and padding.
		_, x0, x1 := m.tableGeometry()
		if bw >= sideBySide && !m.fullDetail() {
			x0 = x1
		}
		i := hit[0]
		if hits.split && x-(x0+layout.GapX+2) > hits.left {
			i = hit[1]
		}
		if i < 0 { // an empty side: the line on the other one
			i = max(hit[0], hit[1])
		}
		if i >= 0 {
			m.lineMode, m.line, p.anchor = true, i, -1
			return m, cmd
		}
	}
	if !m.lineMode {
		for i, r := range hunkRows {
			if row >= r {
				m.hunk = i
			}
		}
	}
	return m, cmd
}
