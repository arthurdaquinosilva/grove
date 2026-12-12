package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

// Find the base commit for a fixup, as lazygit's ctrl+f: the commit your
// changes build on, found by blaming the lines they remove or change (or,
// for lines only added, the line above them). Found, it is selected in
// the Graph, ready for F (a fixup! commit) or A (amend into it).

// baseMsg reports the commits the changes build on.
type baseMsg struct {
	ids    []string
	staged bool
	err    error
	src    repo.Source
}

// blameRanges are the lines of HEAD's version of a file that a diff
// changes: each hunk's removed lines, or the line above where it only
// adds.
func blameRanges(d git.FileDiff) [][2]int {
	var out [][2]int
	for _, h := range d.Hunks {
		old := h.OldStart
		removed := false
		start, n := 0, 0
		flush := func() {
			if n > 0 {
				out = append(out, [2]int{start, n})
			}
			n = 0
		}
		for _, l := range h.Lines {
			if l == "" {
				continue
			}
			switch l[0] {
			case '-':
				removed = true
				if n == 0 {
					start = old
				}
				n++
				old++
			case ' ':
				flush()
				old++
			default:
				flush()
			}
		}
		flush()
		if !removed && h.OldStart > 0 {
			// Only additions: what they build on is the line above.
			out = append(out, [2]int{h.OldStart, 1})
		}
	}
	return out
}

// findBase starts looking for the commit the changes build on: the
// staged ones if any, otherwise all of them.
func (m Model) findBase() (Model, tea.Cmd) {
	if m.info.Head == "" {
		m.setNote("there are no commits yet", true)
		return m, nil
	}
	staged := m.staged() > 0
	var files []git.FileStatus
	for _, f := range m.allFiles() {
		if f.Kind == git.Untracked || f.Conflicted() {
			continue
		}
		if staged && f.HasStaged() || !staged && f.HasUnstaged() {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		m.setNote("no changes to tracked files: new files build on no commit", true)
		return m, nil
	}
	src := m.src
	m.setNote("blaming the changed lines …", false)
	return m, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		seen := map[string]bool{}
		var ids []string
		for _, f := range files {
			d, err := src.Diff(c, f, staged, repo.DiffOptions{Context: 1})
			if err != nil {
				return baseMsg{err: err, src: src}
			}
			path := f.Path
			if staged && f.OldPath != "" {
				path = f.OldPath // HEAD has it under its old name
			}
			got, err := src.Blame(c, path, blameRanges(d))
			if err != nil {
				return baseMsg{err: err, src: src}
			}
			for _, id := range got {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		return baseMsg{ids: ids, staged: staged, src: src}
	}
}

// applyBase selects the commit found, or says why there is none.
func (m Model) applyBase(msg baseMsg) (Model, tea.Cmd) {
	what := "the changes"
	if msg.staged {
		what = "the staged changes"
	}
	switch {
	case msg.src != m.src:
		return m, nil
	case msg.err != nil:
		m.setNote(msg.err.Error(), true)
		return m, nil
	case len(msg.ids) == 0:
		m.setNote(what+" only add lines at the top of files: no commit to build on", true)
		return m, nil
	case len(msg.ids) > 1:
		var shorts []string
		for _, id := range msg.ids {
			shorts = append(shorts, git.Short(id))
		}
		m.setNote(fmt.Sprintf("%s build on %d commits (%s): stage the changes of one at a time", what, len(msg.ids), strings.Join(shorts, ", ")), true)
		return m, nil
	}
	id := msg.ids[0]
	i, ok := m.index[id]
	if !ok {
		m.setNote(what+" build on "+git.Short(id)+", which the graph does not show (filtered, or too old)", true)
		return m, nil
	}
	m.tab = tabGraph
	m.cfiles[tabGraph] = commitFiles{}
	p := &m.panes[tabGraph]
	p.focus, p.scroll = false, 0
	p.cur.Pos = i
	p.cur.Scroll(len(m.commits), m.listRows())
	m.setNote(what+" build on "+git.Short(id)+": F makes a fixup! commit for it, A amends them into it", false)
	m.moves++
	return m, m.settled()
}
