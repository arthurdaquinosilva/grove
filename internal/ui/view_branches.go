package ui

import (
	"fmt"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// Columns of the branches table.
const (
	bcName = iota
	bcVsHead
	bcUpstream
	bcWhen
	bcSubject
)

func (m Model) selectedRef() *git.Ref {
	if p := m.panes[tabBranches].cur.Pos; p >= 0 && p < len(m.refs) {
		return &m.refs[p]
	}
	return nil
}

func (m Model) selectedRefName() string {
	if r := m.selectedRef(); r != nil {
		return r.Name
	}
	return ""
}

func (m Model) viewBranches(w, h int) string {
	p := m.panes[tabBranches]
	return master(w, h, p.focus, m.branchTable, func(w, h int, focused bool) string {
		r := m.selectedRef()
		title := "Branch"
		if r != nil {
			title = format.Truncate(kindName(r.Kind), w)
		}
		return scrollCard(title, "", m.refLines(widget.CardInner(w)), p.scroll, w, h, focused)
	})
}

func kindName(k git.RefKind) string {
	return [...]string{"Local branch", "Remote-tracking branch", "Tag", "Ref"}[k]
}

// aheadBehind draws "↑2 ↓1", ahead in green and behind in cyan, or a
// muted "=" when both are zero.
func aheadBehind(ahead, behind int, plain bool) string {
	if ahead == 0 && behind == 0 {
		return paint("=", plain, style.S.Faint.Render)
	}
	var s string
	if ahead > 0 {
		s = paint("↑"+count(ahead), plain, style.FG(colAdd()).Render)
	}
	if behind > 0 {
		if s != "" {
			s += " "
		}
		s += paint("↓"+count(behind), plain, style.FG(colBehind()).Render)
	}
	return s
}

// count is a commit count in at most four characters: 812, 2.7k, 82k.
func count(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 9950:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	case n < 999500:
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1e6)
}

func (m Model) branchTable(w, h int) string {
	nw := 8
	for _, r := range m.refs {
		nw = max(nw, layout.Width(refLabel(r, "", true))+2)
	}
	cols := []widget.Column{
		{ID: bcName, Title: "NAME", Width: min(nw, 30)},
		{ID: bcVsHead, Title: "VS HEAD", Width: 11, Prio: 1},
		{ID: bcUpstream, Title: "UPSTREAM", Width: 18, Prio: 3},
		{ID: bcWhen, Title: "WHEN", Width: 4, Right: true, Prio: 2},
		{ID: bcSubject, Title: "LAST COMMIT", Width: 12, Flex: true},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		r := m.refs[i]
		switch c.ID {
		case bcName:
			mark := "  "
			if r.Kind == git.Branch && r.Short == m.info.Branch {
				mark = paint("● ", sel, style.FG(colHead()).Render)
			}
			return mark + refLabel(r, m.info.Branch, sel)
		case bcVsHead:
			if r.Commit == m.info.Head {
				return paint("HEAD", sel, style.S.Muted.Render)
			}
			if !r.HasAB {
				return ""
			}
			return aheadBehind(r.Ahead, r.Behind, sel)
		case bcUpstream:
			if r.Upstream == "" {
				return ""
			}
			if r.Track.Gone {
				return paint(repo.Clean(r.Upstream)+" gone", sel, style.FG(colDel()).Render)
			}
			return paint(repo.Clean(r.Upstream)+" ", sel, style.S.Muted.Render) + aheadBehind(r.Track.Ahead, r.Track.Behind, sel)
		case bcWhen:
			return paint(m.ago(r.Time), sel, style.S.Muted.Render)
		case bcSubject:
			return paint(repo.Clean(r.Subject), sel, style.S.Subtle.Render)
		}
		return ""
	}
	locals, remotes, tags := 0, 0, 0
	for _, r := range m.refs {
		switch r.Kind {
		case git.Branch:
			locals++
		case git.Remote:
			remotes++
		case git.Tag:
			tags++
		}
	}
	info := style.S.Muted.Render(fmt.Sprintf("%d local · %d remote · %d tags", locals, remotes, tags))
	t := widget.Table{Columns: cols, Rows: len(m.refs), Cell: cell, Cursor: m.panes[tabBranches].cur,
		Empty: "No branches yet: the first commit creates one."}
	return t.Render("Branches", info, w, h, !m.panes[tabBranches].focus)
}

// refLines is the detail of the selected ref, with the previews it
// offers.
func (m Model) refLines(w int) []string {
	r := m.selectedRef()
	if r == nil {
		return wrap("A branch is a name for a commit. There are none yet: git commit creates the first.", w, style.S.Muted)
	}
	cur := m.info.Branch
	who := cur
	if who == "" {
		who = "HEAD"
	}
	out := []string{style.S.Big.Render(format.Truncate(repo.Clean(r.Short), w))}
	out = append(out, style.S.Muted.Render(format.Truncate(r.Name, w)), "")
	const kw = 11
	out = append(out, kv("points at", short(r.Commit)+" "+style.S.Text.Render(format.Truncate(repo.Clean(r.Subject), max(0, w-kw-idw()-1))), kw))
	if r.Type == "tag" {
		out = append(out, kv("tag object", short(r.ID)+style.S.Muted.Render(" an annotated tag: its own object"), kw))
	}
	switch {
	case r.Commit == m.info.Head:
		out = append(out, kv("vs HEAD", style.S.Muted.Render("this is where HEAD is"), kw))
	case r.HasAB:
		out = append(out, kv("vs HEAD", aheadBehind(r.Ahead, r.Behind, false)+style.S.Muted.Render(fmt.Sprintf("  %d only here, %d only in %s", r.Ahead, r.Behind, who)), kw))
	}
	if r.Upstream != "" {
		t := "tracks " + repo.Clean(r.Upstream)
		if r.Track.Gone {
			t += style.FG(colDel()).Render(" (deleted on the remote)")
		} else {
			t += "  " + aheadBehind(r.Track.Ahead, r.Track.Behind, false)
		}
		out = append(out, kv("upstream", style.S.Subtle.Render(t), kw))
	}
	out = append(out, kv("updated", style.S.Muted.Render(m.ago(r.Time)+" ago"), kw))

	out = append(out, "", heading("What will this do?"))
	out = append(out, wrap("Each key shows the graph before and after, and which commits no branch would reach any more, without running anything.", w, style.S.Muted)...)
	out = append(out, "")
	name := repo.Clean(r.Short)
	opt := func(key, what string) {
		out = append(out, style.S.Key.Render(layout.Fit(key, 3))+style.S.Subtle.Render(format.Truncate(what, max(0, w-3))))
	}
	if r.Commit != m.info.Head {
		opt("r", "git rebase "+name)
		opt("x", "git reset --hard "+name)
		opt("c", "git cherry-pick "+name)
	}
	if cur != "" {
		opt("P", "git push --force-with-lease  ("+cur+")")
	}
	out = append(out, "", heading("What a "+map[git.RefKind]string{git.Branch: "branch", git.Remote: "remote-tracking branch", git.Tag: "tag", git.Other: "ref"}[r.Kind]+" is"))
	out = append(out, wrap(refNote(r.Kind), w, style.S.Muted)...)
	return out
}

func refNote(k git.RefKind) string {
	switch k {
	case git.Branch:
		return "A file in .git/refs/heads (or a line in .git/packed-refs) holding one commit id. Committing on it rewrites that id; nothing else is stored, which is why branches are free."
	case git.Remote:
		return "Your copy of a branch on a remote, as of the last git fetch. You never commit to it: fetch moves it. \"Ahead\" and \"behind\" compare against it, not against the remote itself."
	case git.Tag:
		return "A name for a commit that is not meant to move. A lightweight tag is just a ref; an annotated one points at a tag object with its own message, author and date."
	}
	return "A name for an object under .git/refs."
}
