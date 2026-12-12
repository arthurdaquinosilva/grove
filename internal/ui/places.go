package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/recent"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// Worktrees and submodules: the other places a repository's work lives,
// as lazygit lists them. Both open in grove (space): a worktree in place
// of this one, a submodule on top of it, until esc goes back.

// parentRepo is a repository grove came from into a submodule.
type parentRepo struct {
	src  repo.Source
	name string
	tab  tab
}

func (m Model) selectedWorktree() *git.Worktree {
	if m.branchTab != subWorktrees {
		return nil
	}
	if p := m.panes[tabBranches].cur.Pos; p >= 0 && p < len(m.worktrees) {
		return &m.worktrees[p]
	}
	return nil
}

func (m Model) selectedSubmodule() *git.Submodule {
	if m.branchTab != subSubmodules {
		return nil
	}
	if p := m.panes[tabBranches].cur.Pos; p >= 0 && p < len(m.submodules) {
		return &m.submodules[p]
	}
	return nil
}

// here reports whether w is the work tree grove shows.
func (m Model) here(w git.Worktree) bool { return samePath(w.Path, m.info.Root) }

// samePath reports whether a and b name the same directory, through
// symbolic links (macOS's /tmp is /private/tmp).
func samePath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

func (m Model) worktreeTable(w, h int) string {
	cols := []widget.Column{
		{ID: 0, Title: "BRANCH", Width: 18},
		{ID: 1, Title: "AT", Width: idw(), Prio: 2},
		{ID: 2, Title: "PATH", Width: 16, Flex: true},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		wt := m.worktrees[i]
		switch c.ID {
		case 0:
			mark := "  "
			if m.here(wt) {
				mark = paint("● ", sel, style.FG(colHead()).Render)
			}
			switch {
			case wt.Bare:
				return mark + paint("(bare)", sel, style.S.Muted.Render)
			case wt.Branch == "":
				return mark + paint("(detached)", sel, style.FG(colTag()).Render)
			}
			return mark + paint(repo.Clean(wt.Branch), sel, style.FG(colHead()).Render)
		case 1:
			if wt.Head == "" {
				return ""
			}
			return paint(git.Short(wt.Head), sel, style.S.Subtle.Render)
		case 2:
			p := repo.Clean(wt.Path)
			switch {
			case wt.Prunable:
				return paint(p+" (gone)", sel, style.FG(colDel()).Render)
			case wt.Locked:
				return paint(p+" (locked)", sel, style.FG(colMod()).Render)
			}
			return paint(p, sel, style.S.Subtle.Render)
		}
		return ""
	}
	t := widget.Table{Columns: cols, Rows: len(m.worktrees), Cell: cell, Cursor: m.panes[tabBranches].cur,
		Empty: "Only the main work tree: n adds another (git worktree add)."}
	return t.Render("Branches", m.subTabs(w), w, h, !m.panes[tabBranches].focus)
}

func (m Model) worktreeLines(w int) []string {
	wt := m.selectedWorktree()
	if wt == nil {
		return wrap("A worktree is another checkout of this repository, in its own directory, on its own branch: two branches open at once, sharing one .git. n adds one.", w, style.S.Muted)
	}
	name := wt.Branch
	if name == "" {
		name = "detached"
	}
	out := []string{style.S.Big.Render(format.Truncate(repo.Clean(name), w)), ""}
	const kw = 8
	out = append(out, kv("path", style.S.Subtle.Render(format.Truncate(repo.Clean(wt.Path), max(0, w-kw))), kw))
	if wt.Head != "" {
		subj := ""
		if i, ok := m.index[wt.Head]; ok {
			subj = m.commits[i].Subject
		}
		out = append(out, kv("HEAD", short(wt.Head)+" "+style.S.Text.Render(format.Truncate(repo.Clean(subj), max(0, w-kw-idw()-1))), kw))
	}
	switch {
	case m.here(*wt):
		out = append(out, kv("", style.FG(colHead()).Render("grove is showing this one"), kw))
	case wt.Prunable:
		out = append(out, kv("gone", style.FG(colDel()).Render(format.Truncate(repo.Clean(wt.Reason), max(0, w-kw))), kw))
	case wt.Locked:
		reason := wt.Reason
		if reason == "" {
			reason = "locked: git worktree remove and prune leave it alone"
		}
		out = append(out, kv("locked", style.FG(colMod()).Render(format.Truncate(repo.Clean(reason), max(0, w-kw))), kw))
	}
	if len(m.worktrees) > 0 && m.worktrees[0].Path == wt.Path {
		out = append(out, wrap("The main work tree: the one the repository was cloned or created in. It cannot be removed.", w, style.S.Muted)...)
	}
	out = append(out, "", heading("Keys"))
	for _, kd := range [][2]string{{"space", "open it in grove"}, {"n", "new worktree (git worktree add)"}, {"d", "remove it…"}, {"y", "copy its path"}} {
		out = append(out, style.S.Key.Render(layout.Fit(kd[0], 6))+style.S.Subtle.Render(format.Truncate(kd[1], max(0, w-6))))
	}
	out = append(out, "", heading("What a worktree is"))
	out = append(out, wrap("A second (or third…) work tree and index for the same repository: commits, branches and the stash are shared, HEAD and the index are not. "+
		"Its .git is a file pointing to .git/worktrees/<name> in the main one. git refuses to check out a branch in two worktrees at once.", w, style.S.Muted)...)
	return out
}

func (m Model) worktreesKey(k string) (Model, tea.Cmd) {
	if k == "n" {
		return m.newWorktree()
	}
	wt := m.selectedWorktree()
	if wt == nil {
		return m, nil
	}
	path := wt.Path
	switch k {
	case " ":
		switch {
		case m.here(*wt):
			m.setNote("grove is already showing this worktree", false)
			return m, nil
		case wt.Prunable:
			m.setNote("its directory is gone: d prunes it", true)
			return m, nil
		case wt.Bare:
			m.setNote("a bare repository has no work tree to show", true)
			return m, nil
		}
		return m.openRepo(path, false)
	case "y":
		return m.copyText("the path", path)
	case "d":
		if len(m.worktrees) > 0 && m.worktrees[0].Path == path {
			m.setNote("the main work tree cannot be removed", true)
			return m, nil
		}
		if m.here(*wt) {
			m.setNote("grove is showing this worktree: open another first (space)", true)
			return m, nil
		}
		p := repo.Clean(path)
		items := []menuItem{
			{widget.MenuItem{Key: "d", Label: "Remove", Desc: "git worktree remove: refuses if it has uncommitted changes"},
				func(m Model) (Model, tea.Cmd) {
					return m.run("removed the worktree "+p, gitCmd("worktree", "remove", path))
				}},
			{widget.MenuItem{Key: "f", Label: "Force remove", Desc: "git worktree remove --force: its uncommitted changes are lost", Danger: true},
				func(m Model) (Model, tea.Cmd) {
					return m.run("removed the worktree "+p, gitCmd("worktree", "remove", "--force", path))
				}},
		}
		if wt.Prunable {
			items = []menuItem{{widget.MenuItem{Key: "p", Label: "Prune", Desc: "git worktree prune: forget worktrees whose directory is gone"},
				func(m Model) (Model, tea.Cmd) {
					return m.run("pruned worktrees that are gone", gitCmd("worktree", "prune"))
				}}}
		}
		return m.openMenu("Remove the worktree "+p, items...)
	}
	return m, nil
}

// newWorktree asks for a branch, then a directory, and adds a worktree
// there: on the branch if it exists, otherwise on a new one from HEAD.
func (m Model) newWorktree() (Model, tea.Cmd) {
	return m.ask("Worktree branch (existing, or new from HEAD)", "", func(m Model, branch string) (Model, tea.Cmd) {
		return m.worktreeFor(branch)
	})
}

// worktreeFor asks for a directory and adds a worktree there for branch.
func (m Model) worktreeFor(branch string) (Model, tea.Cmd) {
	branch = strings.TrimSpace(branch)
	if branch == "" || strings.HasPrefix(branch, "-") {
		return m, nil
	}
	def := filepath.Join(filepath.Dir(m.info.Root), filepath.Base(m.info.Root)+"-"+strings.ReplaceAll(branch, "/", "-"))
	return m.ask("Worktree directory for "+repo.Clean(branch), def, func(m Model, dir string) (Model, tea.Cmd) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return m, nil
		}
		exists := false
		for _, r := range m.refs {
			if r.Kind == git.Branch && r.Short == branch {
				exists = true
			}
		}
		c := gitCmd("worktree", "add", "--", dir, branch)
		if !exists {
			c = gitCmd("worktree", "add", "-b", branch, "--", dir)
		}
		return m.run("added a worktree for "+repo.Clean(branch)+" in "+repo.Clean(dir), c)
	})
}

func (m Model) submoduleTable(w, h int) string {
	cols := []widget.Column{
		{ID: 0, Title: "PATH", Width: 16},
		{ID: 1, Title: "STATE", Width: 14, Prio: 1},
		{ID: 2, Title: "URL", Width: 16, Flex: true},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		s := m.submodules[i]
		switch c.ID {
		case 0:
			return paint(repo.Clean(s.Path), sel, style.S.Text.Render)
		case 1:
			return submoduleState(s, sel)
		case 2:
			return paint(repo.Clean(s.URL), sel, style.S.Subtle.Render)
		}
		return ""
	}
	t := widget.Table{Columns: cols, Rows: len(m.submodules), Cell: cell, Cursor: m.panes[tabBranches].cur,
		Empty: "No submodules: n adds one (git submodule add)."}
	return t.Render("Branches", m.subTabs(w), w, h, !m.panes[tabBranches].focus)
}

// submoduleState says whether a submodule is cloned, and on the commit
// the superproject records.
func submoduleState(s git.Submodule, plain bool) string {
	switch {
	case s.Head == "":
		return paint("not cloned", plain, style.S.Muted.Render)
	case s.Head != s.Recorded:
		return paint("● moved", plain, style.FG(colMod()).Render)
	}
	return paint("= recorded", plain, style.S.Faint.Render)
}

func (m Model) submoduleLines(w int) []string {
	s := m.selectedSubmodule()
	if s == nil {
		return wrap("A submodule is another repository inside this one, pinned at a commit: the superproject records which (a gitlink in its tree), not the files. n adds one.", w, style.S.Muted)
	}
	out := []string{style.S.Big.Render(format.Truncate(repo.Clean(s.Path), w)), ""}
	const kw = 10
	if s.Name != s.Path {
		out = append(out, kv("name", style.S.Subtle.Render(format.Truncate(repo.Clean(s.Name), max(0, w-kw))), kw))
	}
	out = append(out, kv("url", style.S.Subtle.Render(format.Truncate(repo.Clean(s.URL), max(0, w-kw))), kw))
	note := func(s string) string { return style.S.Muted.Render(format.Truncate("  "+s, max(0, w-kw-idw()))) }
	out = append(out, kv("recorded", short(s.Recorded)+note("in this repository's index"), kw))
	if s.Head != "" {
		out = append(out, kv("checked", short(s.Head)+note("checked out in the submodule"), kw))
	}
	out = append(out, "")
	switch {
	case s.Head == "":
		out = append(out, wrap("Not cloned here yet: u clones it and checks out the recorded commit (git submodule update --init).", w, style.S.Subtle)...)
	case s.Head != s.Recorded:
		out = append(out, wrap("The submodule has another commit checked out than the one recorded. Stage its path in Changes to record the new one, or u to go back to the recorded one.", w, style.FG(colMod()))...)
	default:
		out = append(out, wrap("Checked out at the recorded commit.", w, style.S.Muted)...)
	}
	out = append(out, "", heading("Keys"))
	for _, kd := range [][2]string{{"space", "open it in grove (esc comes back)"}, {"u", "update: clone if needed, check out the recorded commit"},
		{"U", "update every submodule, recursively"}, {"n", "add a submodule"}, {"e", "change its URL"}, {"d", "remove it…"}, {"y", "copy its path"}} {
		out = append(out, style.S.Key.Render(layout.Fit(kd[0], 6))+style.S.Subtle.Render(format.Truncate(kd[1], max(0, w-6))))
	}
	out = append(out, "", heading("What a submodule is"))
	out = append(out, wrap("A tree entry of mode 160000 holding a commit id, and a line in .gitmodules saying where to clone it from. "+
		"Its own .git lives in .git/modules/<name>. Committing in it does not change this repository until you stage the new commit here.", w, style.S.Muted)...)
	return out
}

func (m Model) submodulesKey(k string) (Model, tea.Cmd) {
	switch k {
	case "n":
		return m.ask("Submodule URL", "", func(m Model, url string) (Model, tea.Cmd) {
			url = strings.TrimSpace(url)
			if url == "" {
				return m, nil
			}
			name := strings.TrimSuffix(filepath.Base(strings.TrimRight(url, "/")), ".git")
			return m.ask("Submodule path", name, func(m Model, path string) (Model, tea.Cmd) {
				path = strings.TrimSpace(path)
				if path == "" {
					return m, nil
				}
				return m.run("added the submodule "+repo.Clean(path), gitCmd("submodule", "add", "--", url, path))
			})
		})
	case "U":
		return m.run("updated every submodule", gitCmd("submodule", "update", "--init", "--recursive"))
	}
	s := m.selectedSubmodule()
	if s == nil {
		return m, nil
	}
	path, name := s.Path, s.Name
	p := repo.Clean(path)
	switch k {
	case " ":
		if s.Head == "" {
			m.setNote(p+" is not cloned yet: u clones it", true)
			return m, nil
		}
		return m.openRepo(path, true)
	case "u":
		return m.run("updated "+p, gitCmd("submodule", "update", "--init", "--", path))
	case "y":
		return m.copyText("the path", path)
	case "e":
		return m.ask("URL of "+p, s.URL, func(m Model, url string) (Model, tea.Cmd) {
			url = strings.TrimSpace(url)
			if url == "" {
				return m, nil
			}
			return m.run("changed the URL of "+p,
				gitCmd("config", "--file", ".gitmodules", "submodule."+name+".url", url),
				gitCmd("submodule", "sync", "--", path))
		})
	case "d":
		return m.confirm("Remove the submodule "+p+"? Its directory goes, and the removal is staged", func(m Model) (Model, tea.Cmd) {
			return m.run("removed the submodule "+p+": commit to record it",
				gitCmd("submodule", "deinit", "--force", "--", path),
				gitCmd("rm", "--force", "--", path))
		})
	}
	return m, nil
}

// openRepo shows another repository: a worktree in place of this one, a
// submodule (sub) on top of it, until esc.
func (m Model) openRepo(dir string, sub bool) (Model, tea.Cmd) {
	if m.busyNow() {
		return m, nil
	}
	var src repo.Source
	var info repo.Info
	var err error
	if m.src == nil { // started outside a repository
		src, info, err = repo.Open(dir)
	} else {
		src, info, err = m.src.Open(dir)
	}
	switch {
	case errors.Is(err, repo.ErrDemo):
		m.setNote("demo: grove would open "+repo.Clean(dir), false)
		return m, nil
	case err != nil:
		m.setNote(fmt.Sprintf("cannot open %s: %v", repo.Clean(dir), err), true)
		return m, nil
	}
	parents := m.parents
	if sub {
		parents = append(append([]parentRepo(nil), parents...), parentRepo{src: m.src, name: m.info.Name, tab: m.tab})
	}
	n, cmd := m.useSource(src, parents, tabGraph)
	n.setNote("opened "+repo.Clean(info.Root), false)
	_ = recent.Add(m.recent, info.Root)
	return n, cmd
}

// recentMenu switches to a repository grove opened before (ctrl+r).
func (m Model) recentMenu() (Model, tea.Cmd) {
	var items []menuItem
	for _, p := range recent.Load(m.recent) {
		if m.src != nil && samePath(p, m.info.Root) {
			continue
		}
		key := ""
		if len(items) < 9 {
			key = fmt.Sprint(len(items) + 1)
		}
		path := p
		items = append(items, menuItem{widget.MenuItem{Key: key, Label: repo.Clean(filepath.Base(p)), Desc: repo.Clean(p)},
			func(m Model) (Model, tea.Cmd) { return m.openRepo(path, false) }})
	}
	if len(items) == 0 {
		m.setNote("no other repository yet: grove lists each one it opens", false)
		return m, nil
	}
	return m.openMenu("Recent repositories", items...)
}

// back returns from a submodule to the repository it is in.
func (m Model) back() (Model, tea.Cmd) {
	if len(m.parents) == 0 || m.busyNow() {
		return m, nil
	}
	p := m.parents[len(m.parents)-1]
	n, cmd := m.useSource(p.src, m.parents[:len(m.parents)-1], p.tab)
	n.setNote("back in "+p.name, false)
	return n, cmd
}

// useSource starts over on src, keeping the size, the settings and the
// command log.
func (m Model) useSource(src repo.Source, parents []parentRepo, t tab) (Model, tea.Cmd) {
	n := New(Options{Version: m.version, Source: src, Now: m.clock, Interval: m.interval, Settle: m.settle, RecentFile: m.recent})
	n.log, n.parents, n.tab = m.log, parents, t
	if t == tabBranches {
		n.setBranchTab(subSubmodules)
	}
	nm, cmd := n.Update(tea.WindowSizeMsg{Width: m.w, Height: m.h})
	n = nm.(Model)
	// The tick that watches for changes is already running: start only
	// the reads.
	n.busy, n.statusBusy = true, true
	return n, tea.Batch(cmd, n.startReload(), n.loadStatus())
}
