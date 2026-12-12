package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/grove/internal/repo"
)

// Search, as lazygit's: / asks for text, the selection jumps to the first
// row (or detail line) that contains it, ignoring case, and n and N go to
// the next and previous one until esc clears it. A search belongs to the
// list or detail it was made in.
type searchState struct {
	query  string
	tab    tab
	detail bool // in the detail (or a commit's diff), not the list
	files  bool // in a commit's files
	sub    int  // the Branches sub-tab
}

// searchWhere is where a search made now would look.
func (m Model) searchWhere() searchState {
	s := searchState{tab: m.tab, sub: m.branchTab}
	if m.filesOpen() {
		s.files = true
		s.detail = m.cfiles[m.tab].focus
	} else {
		s.detail = m.panes[m.tab].focus
	}
	return s
}

// searching is the search that applies where the keys go now, or nil.
func (m Model) searching() *searchState {
	s := m.search
	if s == nil {
		return nil
	}
	w := m.searchWhere()
	w.query = s.query
	if w != *s {
		return nil
	}
	return s
}

// searchTexts is the plain text of every row searched: the list's rows,
// or the detail's lines.
func (m Model) searchTexts(s searchState) []string {
	if s.detail {
		lines := m.detailLines()
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = ansi.Strip(l)
		}
		return out
	}
	var out []string
	if s.files {
		_, chs := m.filesDetail()
		for _, r := range m.fileRows() {
			if r.file < 0 {
				out = append(out, r.dir+"/")
			} else {
				out = append(out, chs[r.file].OldPath+" "+chs[r.file].Path)
			}
		}
		return out
	}
	switch m.tab {
	case tabGraph:
		for _, c := range m.commits {
			t := c.ID + " " + c.Subject + " " + c.Author + " " + c.Email
			for _, r := range m.refsAt[c.ID] {
				t += " " + r.Short
			}
			out = append(out, t)
		}
	case tabChanges:
		files := m.files()
		for _, r := range m.changeRows() {
			if r.file < 0 {
				out = append(out, r.dir+"/")
			} else {
				out = append(out, files[r.file].OldPath+" "+files[r.file].Path)
			}
		}
	case tabBranches:
		switch m.branchTab {
		case subRemotes:
			for _, r := range m.remotes {
				out = append(out, r.Name+" "+r.FetchURL+" "+r.PushURL)
			}
			return out
		case subWorktrees:
			for _, w := range m.worktrees {
				out = append(out, w.Branch+" "+w.Path+" "+w.Head)
			}
			return out
		case subSubmodules:
			for _, s := range m.submodules {
				out = append(out, s.Name+" "+s.Path+" "+s.URL)
			}
			return out
		}
		for _, r := range m.branchRefs() {
			out = append(out, r.Short+" "+r.Upstream+" "+r.Subject+" "+r.Commit)
		}
	case tabReflog:
		for _, e := range m.reflog {
			out = append(out, fmt.Sprintf("HEAD@{%d} %s %s %s %s", e.Index, e.ID, e.Action, e.Message, e.Subject))
		}
	case tabStash:
		for _, e := range m.stashes {
			out = append(out, stashName(e)+" "+stashText(e)+" "+e.ID)
		}
	}
	return out
}

// searchMatches lists the rows that contain the query.
func (m Model) searchMatches(s searchState) []int {
	q := strings.ToLower(s.query)
	var out []int
	for i, t := range m.searchTexts(s) {
		if strings.Contains(strings.ToLower(repo.Clean(t)), q) {
			out = append(out, i)
		}
	}
	return out
}

// searchPos is where the selection is now in what s searches.
func (m Model) searchPos(s searchState) int {
	switch {
	case s.files && s.detail:
		return m.cfiles[m.tab].scroll
	case s.files:
		return m.cfiles[m.tab].cur.Pos
	case s.detail:
		return m.panes[m.tab].scroll
	}
	return m.panes[m.tab].cur.Pos
}

// startSearch asks for the text to search for.
func (m Model) startSearch() (Model, tea.Cmd) {
	where := m.searchWhere()
	if where.detail && m.tab == tabChanges && !where.files {
		m.setNote("search the file list: esc, then /", true)
		return m, nil
	}
	label := "Search"
	if where.detail {
		label = "Search the detail"
	}
	return m.ask(label, "", func(m Model, q string) (Model, tea.Cmd) {
		if strings.TrimSpace(q) == "" {
			m.search = nil
			return m, nil
		}
		s := where
		s.query = q
		m.search = &s
		// The first match at or after the selection.
		return m.searchJump(0)
	})
}

// searchJump moves to the next match (dir 1), the previous one (-1), or
// the first at or after the selection (0), wrapping around.
func (m Model) searchJump(dir int) (Model, tea.Cmd) {
	s := m.searching()
	if s == nil {
		return m, nil
	}
	ms := m.searchMatches(*s)
	if len(ms) == 0 {
		m.setNote("no match for "+repo.Clean(s.query), true)
		return m, nil
	}
	pos := m.searchPos(*s)
	at := -1
	switch dir {
	case 0:
		for i, r := range ms {
			if r >= pos {
				at = i
				break
			}
		}
		if at < 0 {
			at = 0
		}
	case 1:
		at = 0
		for i, r := range ms {
			if r > pos {
				at = i
				break
			}
		}
	default:
		at = len(ms) - 1
		for i := len(ms) - 1; i >= 0; i-- {
			if ms[i] < pos {
				at = i
				break
			}
		}
	}
	row := ms[at]
	m.setNote(fmt.Sprintf("%s: match %d of %d · n N next, previous · esc clears", repo.Clean(s.query), at+1, len(ms)), false)
	switch {
	case s.files && s.detail:
		f := m.cfiles[m.tab]
		f.scroll = clampScroll(row, len(m.detailLines()), m.detailRows())
		m.cfiles[m.tab] = f
		return m, nil
	case s.files:
		f := m.cfiles[m.tab]
		f.cur.Pos, f.scroll = row, 0
		f.cur.Scroll(len(m.fileRows()), m.filesRows())
		m.cfiles[m.tab] = f
		return m, m.ensureChangeDiff()
	case s.detail:
		p := &m.panes[m.tab]
		p.scroll = clampScroll(row, len(m.detailLines()), m.detailRows())
		return m, nil
	}
	p := &m.panes[m.tab]
	p.cur.Pos = row
	m.scrollList(m.tab, &p.cur)
	p.scroll, m.hunk, m.line, m.conflict = 0, 0, 0, 0
	m.moves++
	return m, m.settled()
}

// searchKey handles /, n and N; it reports whether it took the key.
func (m Model) searchKey(k string) (Model, tea.Cmd, bool) {
	switch k {
	case "/":
		mm, cmd := m.startSearch()
		return mm, cmd, true
	case "n", "N":
		if m.searching() == nil {
			return m, nil, false
		}
		d := 1
		if k == "N" {
			d = -1
		}
		mm, cmd := m.searchJump(d)
		return mm, cmd, true
	}
	return m, nil, false
}
