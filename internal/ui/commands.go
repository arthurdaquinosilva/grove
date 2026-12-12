package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/config"
	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// commandsMenu is the ! menu: the commands in the config file, each on
// its own key, with the selection's commit, branch or file filled in.
func (m Model) commandsMenu() (Model, tea.Cmd) {
	if len(m.commands) == 0 {
		m.setNote("no commands of your own yet: add command.<key> = \"…\" to "+config.Path()+" (grove --init-config writes one to start from)", false)
		return m, nil
	}
	items := make([]menuItem, 0, len(m.commands)+1)
	for _, c := range m.commands {
		line, err := m.expand(c.Line)
		it := widget.MenuItem{Key: c.Key, Label: repo.Clean(c.Line), Desc: repo.Clean(line)}
		if err != nil {
			it.Desc, it.Disabled = "", err.Error()
		}
		items = append(items, menuItem{it, func(m Model) (Model, tea.Cmd) { return m.shell(line) }})
	}
	items = append(items, menuItem{widget.MenuItem{Key: "esc", Label: "Cancel"}, nil})
	return m.openMenu("Your commands", items...)
}

// expand fills in a command's words: {commit}, {short}, {branch}, {file}
// and {root}, shell-quoted. A word with nothing selected for it is an
// error that says what to select.
func (m Model) expand(line string) (string, error) {
	var missing []string
	value := func(word string) string {
		var v string
		switch word {
		case "commit", "short":
			v = m.contextCommit()
			if word == "short" && v != "" {
				v = git.Short(v)
			}
		case "branch":
			v = m.contextBranch()
		case "file":
			v = m.contextFile()
		case "root":
			v = m.info.Root
		default:
			return "{" + word + "}"
		}
		if v == "" {
			missing = append(missing, word)
			return ""
		}
		return repo.ShellArg(v)
	}
	var b strings.Builder
	for rest := line; ; {
		i := strings.Index(rest, "{")
		j := strings.Index(rest[max(i, 0):], "}")
		if i < 0 || j < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		b.WriteString(value(rest[i+1 : i+j]))
		rest = rest[i+j+1:]
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("select a %s first", missing[0])
	}
	return b.String(), nil
}

// contextCommit is the commit the selection is on: the Graph's, a reflog
// entry's or a stash's, or HEAD's elsewhere.
func (m Model) contextCommit() string {
	switch m.tab {
	case tabGraph:
		return m.selectedCommitID()
	case tabReflog:
		if e := m.selectedReflog(); e != nil {
			return e.ID
		}
	case tabStash:
		if e := m.selectedStash(); e != nil {
			return e.ID
		}
	case tabBranches:
		if r := m.selectedRef(); r != nil {
			return r.Commit
		}
	}
	return m.info.Head
}

// contextBranch is the branch selected in Branches, or the current one.
func (m Model) contextBranch() string {
	if m.tab == tabBranches {
		if r := m.selectedRef(); r != nil && (r.Kind == git.Branch || r.Kind == git.Remote) {
			return r.Short
		}
	}
	return m.info.Branch
}

// contextFile is the file selected in Changes or in a commit's files.
func (m Model) contextFile() string {
	if m.filesOpen() {
		if ch, _ := m.selectedChange(); ch != nil {
			return ch.Path
		}
		return ""
	}
	if m.tab == tabChanges {
		if f := m.selectedFile(); f != nil {
			return f.Path
		}
	}
	return ""
}
