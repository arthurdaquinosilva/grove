package ui

import (
	"fmt"
	"strings"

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
	refs := m.branchRefs()
	if p := m.panes[tabBranches].cur.Pos; p >= 0 && p < len(refs) {
		return &refs[p]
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
	return m.master(w, h, p.focus, m.branchTable, func(w, h int, focused bool) string {
		title := "Branch"
		if r := m.selectedRef(); r != nil {
			title = format.Truncate(kindName(r.Kind), w)
		} else {
			title = map[int]string{subRemotes: "Remote", subWorktrees: "Worktree", subSubmodules: "Submodule"}[m.branchTab]
		}
		return scrollCard(title, "", m.branchDetail(widget.CardInner(w)), p.scroll, w, h, focused)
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

// subTabs draws the sub-tab names, the current one bold: the card's info
// in a card w wide. When they do not all fit, the current one alone, with
// where it is among them.
func (m Model) subTabs(w int) string {
	var parts []string
	for i, n := range subNames {
		if i == m.branchTab {
			parts = append(parts, style.S.Title.Render(n))
		} else {
			parts = append(parts, style.S.Muted.Render(n))
		}
	}
	full := strings.Join(parts, style.S.Faint.Render(" · ")) + style.S.Faint.Render("  [ ]")
	// The title "Branches" and the card's corners take about 16 cells.
	if layout.Width(full) <= w-16 {
		return full
	}
	return style.S.Faint.Render("[ ") + style.S.Title.Render(subNames[m.branchTab]) + style.S.Faint.Render(fmt.Sprintf(" ]  %d/%d", m.branchTab+1, numSub))
}

// branchDetail is the detail of the selected ref or remote.
func (m Model) branchDetail(w int) []string {
	switch m.branchTab {
	case subRemotes:
		return m.remoteLines(w)
	case subWorktrees:
		return m.worktreeLines(w)
	case subSubmodules:
		return m.submoduleLines(w)
	}
	return m.refLines(w)
}

func (m Model) remoteTable(w, h int) string {
	cols := []widget.Column{
		{ID: 0, Title: "NAME", Width: 12},
		{ID: 1, Title: "BRANCHES", Width: 8, Right: true, Prio: 1},
		{ID: 2, Title: "URL", Width: 16, Flex: true},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		r := m.remotes[i]
		switch c.ID {
		case 0:
			return paint(repo.Clean(r.Name), sel, style.FG(colRemote()).Render)
		case 1:
			return paint(fmt.Sprint(len(m.remoteBranches(r.Name))), sel, style.S.Muted.Render)
		case 2:
			return paint(repo.Clean(r.FetchURL), sel, style.S.Subtle.Render)
		}
		return ""
	}
	t := widget.Table{Columns: cols, Rows: len(m.remotes), Cell: cell, Cursor: m.panes[tabBranches].cur,
		Empty: "No remotes: n adds one (git remote add)."}
	return t.Render("Branches", m.subTabs(w), w, h, !m.panes[tabBranches].focus)
}

// remoteBranches are the remote-tracking branches of remote.
func (m Model) remoteBranches(remote string) []git.Ref {
	var out []git.Ref
	for _, r := range m.refs {
		if r.Kind == git.Remote {
			if rem, _ := m.splitRemote(r.Short); rem == remote {
				out = append(out, r)
			}
		}
	}
	return out
}

func (m Model) remoteLines(w int) []string {
	r := m.selectedRemote()
	if r == nil {
		return wrap("A remote is another copy of the repository, by name: git fetch copies its branches here as remote-tracking branches, git push sends yours there. n adds one.", w, style.S.Muted)
	}
	const kw = 7
	out := []string{style.S.Big.Render(format.Truncate(repo.Clean(r.Name), w)), ""}
	out = append(out, kv("fetch", style.S.Subtle.Render(format.Truncate(repo.Clean(r.FetchURL), max(0, w-kw))), kw))
	if r.PushURL != r.FetchURL {
		out = append(out, kv("push", style.S.Subtle.Render(format.Truncate(repo.Clean(r.PushURL), max(0, w-kw))), kw))
	}
	bs := m.remoteBranches(r.Name)
	out = append(out, "", cut(heading("Remote-tracking branches")+style.S.Muted.Render(fmt.Sprintf(" · %d", len(bs))), w))
	out = append(out, wrap("As of the last fetch: f fetches again.", w, style.S.Muted)...)
	for _, b := range bs {
		out = append(out, refLabel(b, "", false)+style.S.Muted.Render("  "+m.ago(b.Time)))
	}
	out = append(out, "", heading("Keys"))
	for _, kd := range [][2]string{{"f", "git fetch " + r.Name}, {"e", "change its URL"}, {"R", "rename it"}, {"d", "remove it"}, {"o", "open its web page"}} {
		out = append(out, style.S.Key.Render(layout.Fit(kd[0], 3))+style.S.Subtle.Render(format.Truncate(repo.Clean(kd[1]), max(0, w-3))))
	}
	return out
}

func (m Model) branchTable(w, h int) string {
	switch m.branchTab {
	case subRemotes:
		return m.remoteTable(w, h)
	case subWorktrees:
		return m.worktreeTable(w, h)
	case subSubmodules:
		return m.submoduleTable(w, h)
	}
	refs := m.branchRefs()
	nw := 8
	for _, r := range refs {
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
		r := refs[i]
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
	empty := map[int]string{subLocal: "No branches yet: the first commit creates one.",
		subRemote: "No remote-tracking branches: git fetch makes them (f).", subTags: "No tags: n tags HEAD."}[m.branchTab]
	t := widget.Table{Columns: cols, Rows: len(refs), Cell: cell, Cursor: m.panes[tabBranches].cur, Empty: empty}
	return t.Render("Branches", m.subTabs(w), w, h, !m.panes[tabBranches].focus)
}

// refLines is the detail of the selected ref, with the previews it
// offers.
func (m Model) refLines(w int) []string {
	r := m.selectedRef()
	if r == nil {
		return wrap("A branch is a name for a commit. There are none yet: git commit creates the first.", w, style.S.Muted)
	}
	who := m.info.Branch
	if who == "" {
		who = "HEAD"
	}
	out := []string{style.S.Big.Render(format.Truncate(repo.Clean(r.Short), w))}
	out = append(out, style.S.Muted.Render(format.Truncate(r.Name, w)), "")
	const kw = 11
	out = append(out, kv("points at", short(r.Commit)+" "+style.S.Text.Render(format.Truncate(repo.Clean(r.Subject), max(0, w-kw-idw()-1))), kw))
	if r.Type == "tag" {
		out = append(out, kv("tag object", short(r.ID), kw))
		out = append(out, wrap("An annotated tag: a tag object of its own, with a message, author and date.", w, style.S.Muted)...)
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

	out = append(out, "", heading("Keys"))
	keys := map[git.RefKind][][2]string{
		git.Branch: {{"space", "check it out"}, {"M", "merge it into " + who}, {"r", "rebase " + who + " onto it (previewed)"},
			{"g", "reset " + who + " to it"}, {"n", "new branch from it"}, {"R", "rename"}, {"d", "delete"}, {"u", "set its upstream"},
			{"f", "fast-forward it to its upstream"}, {"o", "open a pull request"}},
		git.Remote: {{"space", "check it out as a local branch"}, {"M", "merge it into " + who}, {"r", "rebase " + who + " onto it (previewed)"},
			{"g", "reset " + who + " to it"}, {"n", "new branch from it"}, {"d", "delete it on the remote"}},
		git.Tag: {{"space", "check it out (detached)"}, {"P", "push it"}, {"g", "reset " + who + " to it"}, {"n", "new tag at HEAD"}, {"d", "delete"}},
	}[r.Kind]
	for _, kd := range keys {
		out = append(out, style.S.Key.Render(layout.Fit(kd[0], 6))+style.S.Subtle.Render(format.Truncate(repo.Clean(kd[1]), max(0, w-6))))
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
