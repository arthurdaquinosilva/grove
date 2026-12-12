package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// filterText says what the graph is narrowed to.
func filterText(f repo.Filter) string {
	var parts []string
	if f.Path != "" {
		parts = append(parts, "touching "+f.Path)
	}
	if f.Author != "" {
		parts = append(parts, "by "+f.Author)
	}
	return strings.Join(parts, ", ")
}

// filterMenu narrows the graph, as lazygit's ctrl+s: to the commits that
// touched a path (git log -- path), or by an author.
func (m Model) filterMenu() (Model, tea.Cmd) {
	path := ""
	if ch, _ := m.selectedChange(); m.filesOpen() && ch != nil {
		path = ch.Path
	} else if f := m.selectedFile(); f != nil {
		path = f.Path
	}
	author := ""
	if id := m.selectedCommitID(); id != "" {
		author = m.commits[m.index[id]].Email
	}
	if m.filter.Path != "" {
		path = m.filter.Path
	}
	if m.filter.Author != "" {
		author = m.filter.Author
	}
	stop := menuItem{MenuItem: widget.MenuItem{Key: "s", Label: "Stop filtering", Desc: "show every commit again"},
		do: func(m Model) (Model, tea.Cmd) { return m.setFilter(repo.Filter{}) }}
	if m.filter.Empty() {
		stop.Disabled = "the graph is not filtered"
	}
	return m.openMenu("Filter the graph",
		menuItem{MenuItem: widget.MenuItem{Key: "p", Label: "By path…", Desc: "commits that changed a file or directory: git log -- path"},
			do: func(m Model) (Model, tea.Cmd) {
				return m.ask("Path (file or directory)", path, func(m Model, p string) (Model, tea.Cmd) {
					f := m.filter
					f.Path = strings.TrimSpace(p)
					return m.setFilter(f)
				})
			}},
		menuItem{MenuItem: widget.MenuItem{Key: "a", Label: "By author…", Desc: "name or email contains it: git log --author"},
			do: func(m Model) (Model, tea.Cmd) {
				return m.ask("Author", author, func(m Model, a string) (Model, tea.Cmd) {
					f := m.filter
					f.Author = strings.TrimSpace(a)
					return m.setFilter(f)
				})
			}},
		stop,
	)
}

// setFilter reads the graph again through f.
func (m Model) setFilter(f repo.Filter) (Model, tea.Cmd) {
	if f == m.filter {
		return m, nil
	}
	m.filter = f
	m.panes[tabGraph].cur = widget.Cursor{}
	m.panes[tabGraph].scroll, m.panes[tabGraph].anchor = 0, -1
	m.cfiles[tabGraph] = commitFiles{}
	if f.Empty() {
		m.setNote("showing every commit", false)
	} else {
		m.setNote("graph: commits "+repo.Clean(filterText(f)), false)
	}
	m.busy = true
	return m, m.startReload()
}
