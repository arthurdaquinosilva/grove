package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/style"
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
	if f.Text != "" {
		parts = append(parts, "adding or removing "+strconv.Quote(f.Text))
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
	text := m.filter.Text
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
		menuItem{MenuItem: widget.MenuItem{Key: "t", Label: "By text added or removed…", Desc: "when did this appear, or vanish? git log -S"},
			do: func(m Model) (Model, tea.Cmd) {
				return m.ask("Text (exactly, case and all)", text, func(m Model, s string) (Model, tea.Cmd) {
					f := m.filter
					f.Text = s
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

// diffOption changes how diffs are read: ctrl+w ignores whitespace (or
// stops), { and } show fewer or more lines around each change.
func (m Model) diffOption(k string) (Model, tea.Cmd) {
	if m.patch != nil {
		m.setNote("a patch is being picked from these diffs: use it or reset it first (ctrl+p)", true)
		return m, nil
	}
	o := m.diffOpt
	ctx := o.Context
	if ctx == 0 {
		ctx = 3
	}
	switch k {
	case "ctrl+w":
		o.IgnoreSpace = !o.IgnoreSpace
	case "{":
		ctx = max(1, ctx-1)
	case "}":
		ctx = min(50, ctx+1)
	}
	if ctx != 3 {
		o.Context = ctx
	} else {
		o.Context = 0
	}
	m.diffOpt = o
	m.diffs, m.changeDiffs = map[string]*fileDiff{}, map[string]*changeDiff{}
	note := fmt.Sprintf("diffs: %d lines of context", ctx)
	if o.IgnoreSpace {
		note += ", whitespace ignored (staging by hunk or line is off)"
	}
	m.setNote(note, false)
	return m, tea.Batch(m.ensure(), m.ensureChangeDiff())
}

// diffOptInfo says, on a diff's card, how the diff is not git's default.
func (m Model) diffOptInfo() string {
	var parts []string
	if m.diffOpt.IgnoreSpace {
		parts = append(parts, "-w")
	}
	if m.diffOpt.Context > 0 {
		parts = append(parts, fmt.Sprintf("-U%d", m.diffOpt.Context))
	}
	if len(parts) == 0 {
		return ""
	}
	return style.FG(colMod()).Render(strings.Join(parts, " "))
}

// joinInfo puts two card infos side by side, either may be empty.
func joinInfo(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + style.S.Faint.Render(" · ") + b
}

// fileFilter narrows the Changes list, as lazygit's ctrl+b. Conflicts
// always show.
type fileFilter int

const (
	filterNone fileFilter = iota
	filterStaged
	filterUnstaged
	filterTracked
	filterUntracked
)

var fileFilterNames = map[fileFilter]string{filterStaged: "staged", filterUnstaged: "unstaged",
	filterTracked: "tracked", filterUntracked: "untracked"}

func (ff fileFilter) keeps(f git.FileStatus) bool {
	switch ff {
	case filterStaged:
		return f.HasStaged()
	case filterUnstaged:
		return f.HasUnstaged()
	case filterTracked:
		return f.Kind != git.Untracked
	case filterUntracked:
		return f.Kind == git.Untracked
	}
	return true
}

func (m Model) fileFilterMenu() (Model, tea.Cmd) {
	set := func(ff fileFilter) step {
		return func(m Model) (Model, tea.Cmd) {
			m.fileFilter = ff
			m.panes[tabChanges].cur = widget.Cursor{}
			m.panes[tabChanges].scroll = 0
			m.moves++
			return m, m.settled()
		}
	}
	item := func(key, label, desc string, ff fileFilter) menuItem {
		it := menuItem{widget.MenuItem{Key: key, Label: label, Desc: desc}, set(ff)}
		if m.fileFilter == ff {
			it.Disabled = "showing these now"
		}
		return it
	}
	return m.openMenu("Show files",
		item("s", "Staged only", "files with changes in the index", filterStaged),
		item("u", "Unstaged only", "files with changes in the work tree, untracked ones too", filterUnstaged),
		item("t", "Tracked only", "files git already has: no untracked ones", filterTracked),
		item("n", "Untracked only", "new files git does not have yet", filterUntracked),
		item("a", "All", "no filter", filterNone),
	)
}
