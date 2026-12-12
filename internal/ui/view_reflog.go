package ui

import (
	"fmt"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// Columns of the reflog table.
const (
	rcSel = iota
	rcLost
	rcID
	rcAction
	rcMessage
	rcWhen
)

func (m Model) selectedReflog() *git.ReflogEntry {
	if p := m.panes[tabReflog].cur.Pos; p >= 0 && p < len(m.reflog) {
		return &m.reflog[p]
	}
	return nil
}

func (m Model) viewReflog(w, h int) string {
	if m.filesOpen() {
		return m.viewFiles(w, h)
	}
	p := m.panes[tabReflog]
	return m.master(w, h, p.focus, m.reflogTable, func(w, h int, focused bool) string {
		title := "Entry"
		if e := m.selectedReflog(); e != nil {
			title = fmt.Sprintf("HEAD@{%d}", e.Index)
		}
		return scrollCard(title, "", m.reflogLines(widget.CardInner(w)), p.scroll, w, h, focused)
	})
}

// lostCount is how many distinct commits only the reflog keeps.
func (m Model) lostCount() int { return len(m.lost) }

func (m Model) reflogTable(w, h int) string {
	cols := []widget.Column{
		{ID: rcSel, Title: "", Width: 6, Prio: 3},
		{ID: rcLost, Width: 1},
		{ID: rcID, Title: "ID", Width: idw(), Prio: 4},
		{ID: rcAction, Title: "ACTION", Width: 11},
		{ID: rcMessage, Title: "MESSAGE", Width: 12, Flex: true},
		{ID: rcWhen, Title: "WHEN", Width: 4, Right: true, Prio: 1},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		e := m.reflog[i]
		switch c.ID {
		case rcSel:
			return paint(fmt.Sprintf("@{%d}", e.Index), sel, style.S.Muted.Render)
		case rcLost:
			if m.lost[e.ID] {
				return paint("×", sel, style.FG(colDel()).Render)
			}
			return ""
		case rcID:
			return paint(git.Short(e.ID), sel, style.S.Subtle.Render)
		case rcAction:
			return paint(repo.Clean(e.Action), sel, style.S.Subtle.Render)
		case rcMessage:
			msg := repo.Clean(e.Message)
			if m.lost[e.ID] {
				return paint(msg, sel, style.FG(colDel()).Render)
			}
			return paint(msg, sel, style.S.Text.Render)
		case rcWhen:
			return paint(m.ago(e.Time), sel, style.S.Muted.Render)
		}
		return ""
	}
	head := style.S.Big.Render(fmt.Sprint(len(m.reflog))) + style.S.Muted.Render(" moves of HEAD")
	if n := m.lostCount(); n > 0 {
		head += style.S.Muted.Render("   ") + style.FG(colDel()).Render("× "+plural(n, "commit", "commits")) +
			style.S.Muted.Render(" only the reflog keeps")
	}
	t := widget.Table{Columns: cols, Rows: len(m.reflog), Cell: cell, Cursor: m.panes[tabReflog].cur,
		Above: []string{head, ""}, Empty: "The reflog is empty: HEAD has not moved yet."}
	return t.Render("Reflog", style.S.Muted.Render(".git/logs/HEAD"), w, h, !m.panes[tabReflog].focus)
}

// reflogLines explains the selected entry and, for a lost commit, how to
// get it back.
func (m Model) reflogLines(w int) []string {
	e := m.selectedReflog()
	if e == nil {
		return wrap("Every time HEAD moves (a commit, checkout, reset, rebase, merge) git appends a line to .git/logs/HEAD. None yet.", w, style.S.Muted)
	}
	out := []string{style.S.Big.Render(git.Short(e.ID)) + style.S.Muted.Render("  "+m.ago(e.Time)+" ago")}
	out = append(out, wrap(repo.Clean(e.Subject), w, style.S.Text)...)
	if l := m.labels(e.ID, false); l != "" {
		out = append(out, l)
	}
	out = append(out, "")
	out = append(out, style.S.Subtle.Render(format.Truncate(repo.Clean(e.Action+": "+e.Message), w)))
	out = append(out, wrap(actionNote(e.Action), w, style.S.Muted)...)
	out = append(out, "")
	if m.lost[e.ID] {
		out = append(out, style.FG(colDel()).Render("× No branch or tag reaches this commit"))
		out = append(out, wrap("Only the reflog keeps it, until the entry expires (30 days for unreachable commits, gc.reflogExpireUnreachable) and git gc deletes the objects.", w, style.S.Muted)...)
		out = append(out, "", heading("Get it back"))
		out = append(out, style.S.Key.Render("b  ")+style.S.Subtle.Render(format.Truncate("git branch "+rescueName(e.ID)+" "+git.Short(e.ID), max(0, w-3))))
		out = append(out, wrap("A branch makes it reachable again: from then on it is as safe as any other commit.", w, style.S.Muted)...)
	} else {
		out = append(out, wrap("A branch or tag still reaches this commit, so it is safe: gc will not delete it.", w, style.S.Muted)...)
	}
	if d := m.details[e.ID]; d != nil && !d.loading && d.err == nil {
		out = append(out, "", cut(heading("Files it changed")+style.S.Muted.Render(" · "+plural(len(d.changes), "file", "files")), w))
		for _, ch := range d.changes {
			out = append(out, changeWord(ch.Status, false)+"  "+style.S.Text.Render(format.Truncate(repo.Clean(ch.Path), max(0, w-10))))
		}
	}
	return out
}

// rescueName is the branch b creates for a lost commit.
func rescueName(id string) string { return "rescue-" + git.Short(id) }

// actionNote says what moved HEAD.
func actionNote(action string) string {
	switch action {
	case "commit", "commit (initial)", "commit (merge)":
		return "A new commit: HEAD (and its branch) moved forward to it."
	case "commit (amend)":
		return "git commit --amend made a new commit to replace the old one; the old one is still here, one entry down."
	case "checkout":
		return "HEAD moved to another branch or commit. Nothing was created or lost."
	case "reset":
		return "git reset moved the branch. Commits it moved away from stay reachable only through here, unless another ref has them."
	case "merge":
		return "A merge: either a fast-forward or a new merge commit with two parents."
	case "pull":
		return "git pull: a fetch followed by a merge or rebase."
	case "cherry-pick":
		return "A change copied from another commit, committed again here."
	case "revert":
		return "A new commit undoing an earlier one."
	case "branch":
		return "A branch was created here."
	}
	if len(action) >= 6 && action[:6] == "rebase" {
		return "One step of a rebase: each commit replayed onto the new base gets a new id and its own entry here."
	}
	return "Something moved HEAD; the message is what git wrote."
}
