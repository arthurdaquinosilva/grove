package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

func (m Model) selectedStash() *git.ReflogEntry {
	if p := m.panes[tabStash].cur.Pos; p >= 0 && p < len(m.stashes) {
		return &m.stashes[p]
	}
	return nil
}

func stashName(e git.ReflogEntry) string { return fmt.Sprintf("stash@{%d}", e.Index) }

// stashText is what a stash entry says: "On main: try a smaller burst".
func stashText(e git.ReflogEntry) string {
	if e.Message == "" {
		return e.Action
	}
	return e.Action + ": " + e.Message
}

func (m Model) viewStash(w, h int) string {
	if m.filesOpen() {
		return m.viewFiles(w, h)
	}
	p := m.panes[tabStash]
	return m.master(w, h, p.focus, m.stashTable, func(w, h int, focused bool) string {
		title := "Stash"
		if e := m.selectedStash(); e != nil {
			title = stashName(*e)
		}
		return scrollCard(title, "", m.stashLines(widget.CardInner(w)), p.scroll, w, h, focused)
	})
}

func (m Model) stashTable(w, h int) string {
	cols := []widget.Column{
		{ID: 0, Title: "ENTRY", Width: 10},
		{ID: 1, Title: "MESSAGE", Width: 12, Flex: true},
		{ID: 2, Title: "WHEN", Width: 4, Right: true, Prio: 1},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		e := m.stashes[i]
		switch c.ID {
		case 0:
			return paint(stashName(e), sel, style.S.Muted.Render)
		case 1:
			return paint(repo.Clean(stashText(e)), sel, style.S.Text.Render)
		case 2:
			return paint(m.ago(e.Time), sel, style.S.Muted.Render)
		}
		return ""
	}
	t := widget.Table{Columns: cols, Rows: len(m.stashes), Cell: cell, Cursor: m.panes[tabStash].cur,
		Empty: "The stash is empty: s in Changes puts the uncommitted changes here."}
	return t.Render("Stash", style.S.Muted.Render(plural(len(m.stashes), "entry", "entries")), w, h, !m.panes[tabStash].focus)
}

// stashLines explains the selected stash entry: what it holds and how a
// stash is stored.
func (m Model) stashLines(w int) []string {
	e := m.selectedStash()
	if e == nil {
		return wrap("git stash puts uncommitted changes aside and cleans the work tree, so you can switch to something else; apply or pop brings them back. Nothing is stashed now.", w, style.S.Muted)
	}
	out := []string{style.S.Big.Render(stashName(*e)) + style.S.Muted.Render("  "+m.ago(e.Time)+" ago")}
	out = append(out, wrap(repo.Clean(stashText(*e)), w, style.S.Text)...)
	out = append(out, "", style.S.Muted.Render("commit ")+short(e.ID))
	d := m.stashDetails[e.ID]
	switch {
	case d == nil || d.loading:
		out = append(out, style.S.Muted.Render("reading the stash …"))
	case d.err != nil:
		out = append(out, style.FG(colDel()).Render(format.Truncate(d.err.Error(), w)))
	default:
		out = append(out, "", cut(heading("Files it holds")+style.S.Muted.Render(" · "+plural(len(d.changes), "file", "files")), w))
		for _, ch := range d.changes {
			out = append(out, changeWord(ch.Status, false)+"  "+style.S.Text.Render(format.Truncate(repo.Clean(ch.Path), max(0, w-10))))
		}
	}
	out = append(out, "", heading("Keys"))
	for _, kd := range [][2]string{{"space", "apply: bring the changes back, keep the entry"}, {"g", "pop: apply, then drop the entry"},
		{"d", "drop: delete the entry"}, {"n", "new branch from where it was made, with the changes"}, {"r", "rename"}} {
		out = append(out, style.S.Key.Render(layout.Fit(kd[0], 6))+style.S.Subtle.Render(format.Truncate(kd[1], max(0, w-6))))
	}
	out = append(out, "", heading("How a stash is stored"))
	out = append(out, wrap("A stash entry is a commit: its tree is the work tree as it was, its first parent the commit HEAD was on, and a second parent holds the index. refs/stash points at the newest, and its reflog lists the rest: stash@{1} is refs/stash's previous value.", w, style.S.Muted)...)
	return out
}

func (m Model) stashKey(k string) (Model, tea.Cmd) {
	e := m.selectedStash()
	if e == nil {
		return m, nil
	}
	name := stashName(*e)
	// The entry by its commit, not stash@{n}: n shifts if the stash
	// changes meanwhile.
	switch k {
	case " ":
		return m.run("applied "+name, gitCmd("stash", "apply", name))
	case "g":
		return m.run("popped "+name, gitCmd("stash", "pop", name))
	case "d":
		return m.confirm(fmt.Sprintf("Drop %s %q? It stays in the object store until gc", name, cut(repo.Clean(stashText(*e)), 40)), func(m Model) (Model, tea.Cmd) {
			return m.run("dropped "+name, gitCmd("stash", "drop", name))
		})
	case "n":
		return m.ask("New branch from "+name, "", func(m Model, b string) (Model, tea.Cmd) {
			if b = strings.TrimSpace(b); b == "" {
				return m, nil
			}
			return m.run("created "+b+" from "+name, gitCmd("stash", "branch", b, name))
		})
	case "r":
		id := e.ID
		return m.ask("Rename "+name, e.Message, func(m Model, msg string) (Model, tea.Cmd) {
			if msg = strings.TrimSpace(msg); msg == "" {
				return m, nil
			}
			// git has no rename: drop the entry, store its commit again.
			return m.run("renamed "+name, gitCmd("stash", "drop", name), gitCmd("stash", "store", "-m", msg, id))
		})
	}
	return m, nil
}

func (m Model) reflogKey(k string) (Model, tea.Cmd) {
	e := m.selectedReflog()
	if e == nil {
		return m, nil
	}
	short := git.Short(e.ID)
	switch k {
	case " ":
		if e.ID == m.info.Head {
			return m, nil
		}
		return m.confirm(fmt.Sprintf("Check out %s? HEAD will be detached", short), func(m Model) (Model, tea.Cmd) {
			return m.run("checked out "+short+": HEAD is detached", gitCmd("checkout", e.ID))
		})
	case "n":
		return m.newBranch(e.ID, short, rescueName(e.ID))
	case "b":
		// A branch where the commit is, without moving HEAD: enough to keep
		// a lost commit safe.
		name, id := rescueName(e.ID), e.ID
		return m.confirm("Create branch "+name+" at "+short+"?", func(m Model) (Model, tea.Cmd) {
			return m.run("created branch "+name, gitCmd("branch", name, id))
		})
	case "g":
		return m.resetMenu(short, e.ID)
	case "C":
		for _, x := range m.copied {
			if x == e.ID {
				return m, nil
			}
		}
		m.copied = append(m.copied, e.ID)
		m.setNote(fmt.Sprintf("%s copied: V in the Graph pastes them onto HEAD", plural(len(m.copied), "commit", "commits")), false)
		return m, nil
	case "y":
		return m.copyText("the commit id", e.ID)
	}
	return m, nil
}
