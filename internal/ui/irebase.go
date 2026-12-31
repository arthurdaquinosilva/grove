package ui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/ops"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// The interactive rebase mode, as lazygit's i: the commits from HEAD down
// to the one selected become a list of steps to change (pick, squash,
// fixup, drop, edit, reword) and reorder, and enter runs them all as one
// rebase. Nothing changes until then.

// irebase is the mode's state.
type irebase struct {
	steps   []ops.Step // newest first, as the Graph lists commits
	subject map[string]string
	cur     widget.Cursor
	changed bool
}

// startIrebase plans a rebase of HEAD's commits down to id.
func (m Model) startIrebase(id string) (Model, tea.Cmd) {
	if m.info.Head == "" {
		return m, nil
	}
	// HEAD's first parents down to id; then no merge may be among them.
	var chain []git.Commit
	for at := m.info.Head; ; {
		i, ok := m.index[at]
		if !ok {
			m.setNote(git.Short(id)+" is not in the current branch's history (or not among the commits grove read)", true)
			return m, nil
		}
		chain = append(chain, m.commits[i])
		if at == id {
			break
		}
		if len(m.commits[i].Parents) == 0 {
			m.setNote(git.Short(id)+" is not in the current branch's history", true)
			return m, nil
		}
		at = m.commits[i].Parents[0]
	}
	ir := &irebase{subject: map[string]string{}}
	for _, c := range chain {
		if len(c.Parents) > 1 {
			m.setNote(fmt.Sprintf("a merge (%s) lies between HEAD and %s: an interactive rebase would flatten it", git.Short(c.ID), git.Short(id)), true)
			return m, nil
		}
		ir.steps = append(ir.steps, ops.Step{ID: c.ID, Action: "pick"})
		ir.subject[c.ID] = c.Subject
	}
	ir.cur.Pos = len(ir.steps) - 1
	m.irebase = ir
	m.panes[tabGraph].focus = false
	m.setNote("plan the rebase: p s f d e r set a step, ctrl+j ctrl+k move it · enter runs · esc cancels", false)
	return m, nil
}

// irebasePasses are the keys the mode leaves to the rest of grove.
var irebasePasses = map[string]bool{"1": true, "2": true, "3": true, "4": true, "5": true, "6": true,
	"tab": true, "shift+tab": true, "?": true, "q": true, "@": true, "ctrl+z": true}

// irebaseKey handles the mode's keys; ok is false for those it leaves.
func (m Model) irebaseKey(k string) (Model, tea.Cmd, bool) {
	if irebasePasses[k] {
		return m, nil, false
	}
	ir := *m.irebase
	ir.steps = append([]ops.Step(nil), ir.steps...)
	n := len(ir.steps)
	rows := m.listRows()
	if d, ok := move(k, rows, n); ok {
		ir.cur.Move(d, n, rows)
		m.irebase = &ir
		return m, nil, true
	}
	i := ir.cur.Pos
	set := func(a string) {
		ir.steps[i].Action, ir.steps[i].Message = a, ""
		ir.changed = true
	}
	switch k {
	case "esc":
		m.irebase = nil
		m.setNote("cancelled the interactive rebase: nothing changed", false)
		return m, nil, true
	case "p":
		set("pick")
	case "s":
		set("squash")
	case "f":
		set("fixup")
	case "d":
		set("drop")
	case "e":
		set("edit")
	case "r":
		id := ir.steps[i].ID
		m.irebase = &ir
		reword := func(m Model, msg string) (Model, tea.Cmd) {
			if m.irebase == nil || strings.TrimSpace(msg) == "" {
				return m, nil
			}
			ir := *m.irebase
			ir.steps = append([]ops.Step(nil), ir.steps...)
			for j := range ir.steps {
				if ir.steps[j].ID == id {
					ir.steps[j].Action, ir.steps[j].Message = "reword", msg
				}
			}
			ir.changed = true
			m.irebase = &ir
			return m, nil
		}
		start := ir.steps[i].Message
		if start != "" {
			mm, cmd := m.writeMessage("Reword "+git.Short(id), start, reword)
			return mm, cmd, true
		}
		return m, m.loadMessage(id, func(m Model, msg string) (Model, tea.Cmd) {
			return m.writeMessage("Reword "+git.Short(id), msg, reword)
		}), true
	case "ctrl+j", "alt+down", "ctrl+k", "alt+up":
		// The list is newest first: down is older, earlier in the rebase.
		j := i + 1
		if k == "ctrl+k" || k == "alt+up" {
			j = i - 1
		}
		if j < 0 || j >= n {
			return m, nil, true
		}
		ir.steps[i], ir.steps[j] = ir.steps[j], ir.steps[i]
		ir.cur.Pos = j
		ir.cur.Scroll(n, rows)
		ir.changed = true
	case "enter":
		return m.runIrebase(ir)
	}
	m.irebase = &ir
	return m, nil, true
}

// oldestFirst is the steps in the order git takes them.
func (ir irebase) oldestFirst() []ops.Step {
	out := make([]ops.Step, len(ir.steps))
	for i, s := range ir.steps {
		out[len(ir.steps)-1-i] = s
	}
	return out
}

// irebaseSummary says what the steps do, for the question before running.
func (ir irebase) summary() string {
	count := map[string]int{}
	for _, s := range ir.steps {
		count[s.Action]++
	}
	var parts []string
	for _, a := range []string{"squash", "fixup", "drop", "reword", "edit"} {
		if count[a] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count[a], a))
		}
	}
	if !ir.changed {
		return ""
	}
	if len(parts) == 0 {
		return "reordered"
	}
	return strings.Join(parts, ", ")
}

func (m Model) runIrebase(ir irebase) (Model, tea.Cmd, bool) {
	m.irebase = &ir
	if !ir.changed {
		m.setNote("nothing to do: every step is a pick, in the same order", true)
		return m, nil, true
	}
	steps := ir.oldestFirst()
	src, head, gitDir := m.src, m.info.Head, m.info.GitDir
	q := fmt.Sprintf("Rewrite %s (%s)? The old commits stay in the reflog: z undoes it", plural(len(steps), "commit", "commits"), ir.summary())
	mm, cmd := m.confirm(q, func(m Model) (Model, tea.Cmd) {
		m.irebase = nil
		note := "rebased " + plural(len(steps), "commit", "commits") + " (" + ir.summary() + ")"
		for _, s := range steps {
			if s.Action == "edit" {
				note += ": stopped to edit; m continues"
				break
			}
		}
		return m.rewrite("", note, func(c context.Context) ([]repo.Command, error) {
			return one(ops.Interactive(c, src, head, gitDir, steps))
		})
	})
	return mm, cmd, true
}

// actionStyle colours a step's action by what it does to the commit.
func actionStyle(a string) lipgloss.Style {
	switch a {
	case "squash", "fixup":
		return style.FG(colMod())
	case "drop":
		return style.FG(colDel())
	case "edit":
		return style.FG(colTag())
	case "reword":
		return style.FG(colAdd())
	}
	return style.S.Muted
}

func (m Model) viewIrebase(w, h int) string {
	ir := m.irebase
	list := func(w, h int) string {
		cols := []widget.Column{
			{ID: 0, Title: "STEP", Width: 7},
			{ID: 1, Title: "ID", Width: idw()},
			{ID: 2, Title: "MESSAGE", Width: 20, Flex: true},
		}
		cell := func(i int, c widget.Column, sel bool) string {
			s := ir.steps[i]
			switch c.ID {
			case 0:
				return paint(s.Action, sel, actionStyle(s.Action).Render)
			case 1:
				return paint(git.Short(s.ID), sel, style.S.Subtle.Render)
			}
			subj := repo.Clean(ir.subject[s.ID])
			if s.Action == "reword" {
				subj, _, _ = strings.Cut(repo.Clean(s.Message), "\n")
				subj = "→ " + subj
			}
			if s.Action == "drop" && !sel {
				return style.S.Faint.Render(subj)
			}
			return paint(subj, sel, style.S.Text.Render)
		}
		t := widget.Table{Columns: cols, Rows: len(ir.steps), Cell: cell, Cursor: ir.cur}
		info := style.S.Muted.Render("newest first")
		if s := ir.summary(); s != "" {
			info = style.FG(colMod()).Render(s)
		}
		return t.Render("Interactive rebase", info, w, h, true)
	}
	detail := func(w, h int, _ bool) string {
		return widget.Card("The to-do list git will get", "", m.irebaseLines(widget.CardInner(w), widget.CardBody(h)), w, h, false)
	}
	if w >= sideBySide {
		lw, dw := m.split(w)
		return layout.Row(list(lw, h), detail(dw, h, false))
	}
	return list(w, h)
}

// irebaseLines explains the mode and shows the to-do list, oldest first.
func (m Model) irebaseLines(w, rows int) []string {
	ir := m.irebase
	out := []string{style.S.Subtle.Render(format.Truncate("git replays it top to bottom, oldest first:", w)), ""}
	for _, s := range ir.oldestFirst() {
		a := s.Action
		line := actionStyle(a).Render(fmt.Sprintf("%-6s", a)) + " " + style.S.Subtle.Render(git.Short(s.ID)) + " " +
			style.S.Text.Render(format.Truncate(repo.Clean(ir.subject[s.ID]), max(0, w-8-idw())))
		out = append(out, line)
	}
	out = append(out, "")
	for _, kd := range [][2]string{
		{"p", "pick: keep it as it is"},
		{"s", "squash: into the step before, both messages"},
		{"f", "fixup: into the step before, its message"},
		{"d", "drop: leave it out"},
		{"e", "edit: stop after it to amend it"},
		{"r", "reword: a new message"},
		{"ctrl+j k", "move it down (older) or up"},
		{"enter", "run it all as one rebase"},
		{"esc", "cancel: nothing has changed"},
	} {
		out = append(out, style.S.Key.Render(fmt.Sprintf("%-9s", kd[0]))+style.S.Subtle.Render(format.Truncate(kd[1], max(0, w-9))))
	}
	return out
}

func irebaseHints() []string {
	h := func(k, d string) string { return chrome.Hint(k, d) }
	return []string{h("p s f d e r", "set step"), h("ctrl+j k", "move"), h("enter", "run"), h("esc", "cancel"), h("?", "all keys")}
}
