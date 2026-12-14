package ui

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/plan"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// The Branches sub-tabs, as lazygit's branches panel: local branches,
// remote-tracking branches, tags, and the remotes themselves.
const (
	subLocal = iota
	subRemote
	subTags
	subRemotes
	subWorktrees
	subSubmodules
	numSub
)

var subNames = [numSub]string{"Local", "Remote", "Tags", "Remotes", "Worktrees", "Submodules"}

// branchRefs are the refs the current sub-tab lists.
func (m Model) branchRefs() []git.Ref {
	kind, ok := map[int]git.RefKind{subLocal: git.Branch, subRemote: git.Remote, subTags: git.Tag}[m.branchTab]
	if !ok {
		return nil
	}
	var out []git.Ref
	for _, r := range m.refs {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	if m.recentFirst {
		// Newest first; the current branch stays on top.
		sort.SliceStable(out, func(i, j int) bool {
			ci, cj := out[i].Kind == git.Branch && out[i].Short == m.info.Branch, out[j].Kind == git.Branch && out[j].Short == m.info.Branch
			if ci != cj {
				return ci
			}
			return out[i].Time.After(out[j].Time)
		})
	}
	return out
}

// sortMenu orders branches and tags by name or by date (s).
func (m Model) sortMenu() (Model, tea.Cmd) {
	set := func(recentFirst bool) step {
		return func(m Model) (Model, tea.Cmd) {
			name := m.selectedRefName()
			m.recentFirst = recentFirst
			for i, r := range m.branchRefs() {
				if r.Name == name {
					m.panes[tabBranches].cur.Pos = i
				}
			}
			return m, nil
		}
	}
	byName := menuItem{widget.MenuItem{Key: "n", Label: "By name", Desc: "alphabetical, the current branch first"}, set(false)}
	byDate := menuItem{widget.MenuItem{Key: "d", Label: "By date", Desc: "the newest commit (or tag) first"}, set(true)}
	if m.recentFirst {
		byDate.Disabled = "sorted by date now"
	} else {
		byName.Disabled = "sorted by name now"
	}
	return m.openMenu("Sort", byName, byDate)
}

func (m Model) branchLen() int {
	switch m.branchTab {
	case subRemotes:
		return len(m.remotes)
	case subWorktrees:
		return len(m.worktrees)
	case subSubmodules:
		return len(m.submodules)
	}
	return len(m.branchRefs())
}

func (m *Model) setBranchTab(t int) {
	m.branchCurs[m.branchTab] = m.panes[tabBranches].cur
	m.branchTab = t
	m.panes[tabBranches].cur = m.branchCurs[t]
	m.panes[tabBranches].focus, m.panes[tabBranches].scroll = false, 0
	m.panes[tabBranches].cur.Pos = min(m.panes[tabBranches].cur.Pos, max(0, m.branchLen()-1))
}

func (m Model) selectedRemote() *git.RemoteConfig {
	if m.branchTab != subRemotes {
		return nil
	}
	if p := m.panes[tabBranches].cur.Pos; p >= 0 && p < len(m.remotes) {
		return &m.remotes[p]
	}
	return nil
}

// splitRemote splits a remote-tracking branch's short name, origin/x/y,
// at the remote it belongs to, which may itself contain a slash.
func (m Model) splitRemote(short string) (remote, branch string) {
	best := ""
	for _, r := range m.remotes {
		if strings.HasPrefix(short, r.Name+"/") && len(r.Name) > len(best) {
			best = r.Name
		}
	}
	if best == "" {
		best, branch, _ = strings.Cut(short, "/")
		return best, branch
	}
	return best, short[len(best)+1:]
}

func (m Model) branchesKey(k string) (Model, tea.Cmd) {
	switch m.branchTab {
	case subRemotes:
		return m.remotesKey(k)
	case subWorktrees:
		return m.worktreesKey(k)
	case subSubmodules:
		return m.submodulesKey(k)
	}
	if k == "c" && m.branchTab == subLocal {
		return m.ask("Check out branch", "", func(m Model, name string) (Model, tea.Cmd) {
			if name = strings.TrimSpace(name); name == "" || strings.HasPrefix(name, "-") {
				return m, nil
			}
			return m.run("checked out "+name, gitCmd("checkout", name))
		})
	}
	if k == "-" {
		return m.run("checked out the previous branch", gitCmd("checkout", "-"))
	}
	if k == "s" {
		return m.sortMenu()
	}
	if k == "n" && m.branchTab == subTags {
		return m.newTag(m.info.Head, "HEAD")
	}
	r := m.selectedRef()
	if r == nil {
		return m, nil
	}
	name := repo.Clean(r.Short)
	target := rev(r.Short, r.Commit)
	switch k {
	case "w":
		if r.Kind != git.Branch {
			m.setNote("a worktree is made for a local branch: check this one out as a local branch first", true)
			return m, nil
		}
		if r.Short == m.info.Branch {
			m.setNote(name+" is checked out here: git checks a branch out in one worktree at a time", true)
			return m, nil
		}
		return m.worktreeFor(r.Short)
	case "g":
		return m.resetMenu(r.Short, r.Commit)
	case "y":
		return m.copyText("the name", r.Short)
	case "r":
		if r.Commit == m.info.Head {
			m.setNote("HEAD is already on "+name+": nothing to rebase", true)
			return m, nil
		}
		t := plan.Target{Name: r.Short, Commit: r.Commit}
		if m.base != "" {
			m.plan = &planView{op: plan.Rebase, loading: true, base: m.base, note: "rebased the commits above " + git.Short(m.base) + " onto " + name,
				run: []repo.Command{gitCmd("rebase", "--autostash", "--onto", target, m.base)}}
			return m, m.loadPlan(plan.Rebase, t)
		}
		return m.previewRun(plan.Rebase, t, "rebased onto "+name, gitCmd("rebase", "--autostash", target))
	case "M":
		if r.Kind == git.Branch && r.Short == m.info.Branch {
			m.setNote("cannot merge a branch into itself", true)
			return m, nil
		}
		into := m.info.Branch
		if into == "" {
			into = "HEAD"
		}
		t := plan.Target{Name: r.Short, Commit: r.Commit}
		return m.openMenu("Merge "+name+" into "+repo.Clean(into),
			menuItem{widget.MenuItem{Key: "m", Label: "Merge…", Desc: "git merge: fast-forward if it can, otherwise a merge commit"},
				func(m Model) (Model, tea.Cmd) {
					return m.previewRun(plan.Merge, t, "merged "+name, gitCmd("merge", "--no-edit", target))
				}},
			menuItem{widget.MenuItem{Key: "n", Label: "Merge with a merge commit…", Desc: "git merge --no-ff: always record the merge"},
				func(m Model) (Model, tea.Cmd) {
					m, cmd := m.previewRun(plan.Merge, t, "merged "+name, gitCmd("merge", "--no-ff", "--no-edit", target))
					m.plan.noff = true
					return m, cmd
				}},
			menuItem{widget.MenuItem{Key: "s", Label: "Squash merge", Desc: "git merge --squash: stage its changes as one, to commit yourself"},
				func(m Model) (Model, tea.Cmd) {
					return m.run("staged "+name+" squashed: commit it (c in Changes)", gitCmd("merge", "--squash", target))
				}},
		)
	case "n":
		suggest := ""
		if r.Kind == git.Remote {
			_, suggest = m.splitRemote(r.Short)
		}
		return m.newBranch(target, name, suggest)
	case "T":
		return m.newTag(r.Commit, name)
	}
	switch m.branchTab {
	case subLocal:
		return m.localKey(k, *r, name, target)
	case subRemote:
		return m.remoteBranchKey(k, *r, name)
	case subTags:
		return m.tagKey(k, *r, name)
	}
	return m, nil
}

func (m Model) localKey(k string, r git.Ref, name, target string) (Model, tea.Cmd) {
	current := r.Short == m.info.Branch
	safe := rev(r.Short, "") != ""
	switch k {
	case " ":
		if current {
			return m, nil
		}
		if !safe {
			m.setNote("this name could be read as an option: rename it (R) first", true)
			return m, nil
		}
		return m.run("checked out "+name, gitCmd("checkout", r.Short))
	case "F":
		if current || !safe {
			return m, nil
		}
		return m.confirm("Force check out "+name+"? Uncommitted changes to files it differs in are lost", func(m Model) (Model, tea.Cmd) {
			return m.run("checked out "+name, gitCmd("checkout", "--force", r.Short))
		})
	case "d":
		if current {
			m.setNote("cannot delete the branch HEAD is on: check out another first", true)
			return m, nil
		}
		items := []menuItem{
			{widget.MenuItem{Key: "d", Label: "Delete " + name, Desc: "git branch -d: refuses if its commits are not merged anywhere"},
				func(m Model) (Model, tea.Cmd) { return m.run("deleted "+name, gitCmd("branch", "-d", "--", r.Short)) }},
			{widget.MenuItem{Key: "D", Label: "Force delete " + name, Danger: true, Desc: "git branch -D: its unmerged commits are left to the reflog"},
				func(m Model) (Model, tea.Cmd) { return m.run("deleted "+name, gitCmd("branch", "-D", "--", r.Short)) }},
		}
		if r.Upstream != "" && !r.Track.Gone {
			remote, branch := m.splitRemote(r.Upstream)
			items = append(items, menuItem{widget.MenuItem{Key: "r", Label: "Delete " + repo.Clean(r.Upstream) + " on the remote", Danger: true,
				Desc: "git push " + remote + " --delete " + branch + ": for everyone"},
				func(m Model) (Model, tea.Cmd) {
					return m.confirm("Delete "+repo.Clean(r.Upstream)+" on "+remote+" for everyone?", func(m Model) (Model, tea.Cmd) {
						return m.run("deleted "+repo.Clean(r.Upstream), gitCmd("push", remote, "--delete", "refs/heads/"+branch))
					})
				}})
		}
		return m.openMenu("Delete "+name, items...)
	case "R":
		return m.ask("Rename "+name+" to", r.Short, func(m Model, to string) (Model, tea.Cmd) {
			if to = strings.TrimSpace(to); to == "" || to == r.Short {
				return m, nil
			}
			return m.run("renamed "+name+" to "+to, gitCmd("branch", "-m", "--", r.Short, to))
		})
	case "f":
		if r.Upstream == "" {
			m.setNote(name+" has no upstream to fast-forward to", true)
			return m, nil
		}
		if current {
			return m.run("fast-forwarded "+name, gitCmd("merge", "--ff-only", "@{upstream}"))
		}
		remote, branch := m.splitRemote(r.Upstream)
		return m.run("fast-forwarded "+name, gitCmd("fetch", remote, "refs/heads/"+branch+":refs/heads/"+r.Short))
	case "u":
		return m.upstreamMenu(r, name)
	case "o":
		return m.pullRequest(r.Short)
	}
	return m, nil
}

func (m Model) upstreamMenu(r git.Ref, name string) (Model, tea.Cmd) {
	var items []menuItem
	if remote := m.defaultRemote(); remote != "" {
		want := remote + "/" + r.Short
		for _, x := range m.refs {
			if x.Kind == git.Remote && x.Short == want && x.Short != r.Upstream {
				items = append(items, menuItem{widget.MenuItem{Key: "o", Label: "Track " + repo.Clean(want), Desc: "git branch --set-upstream-to " + want},
					func(m Model) (Model, tea.Cmd) {
						return m.run(name+" tracks "+want, gitCmd("branch", "--set-upstream-to="+want, "--", r.Short))
					}})
			}
		}
	}
	items = append(items, menuItem{widget.MenuItem{Key: "s", Label: "Track another branch…", Desc: "git branch --set-upstream-to <remote>/<branch>"},
		func(m Model) (Model, tea.Cmd) {
			return m.ask("Upstream of "+name, m.defaultRemote()+"/"+r.Short, func(m Model, up string) (Model, tea.Cmd) {
				if up = strings.TrimSpace(up); up == "" {
					return m, nil
				}
				return m.run(name+" tracks "+up, gitCmd("branch", "--set-upstream-to="+up, "--", r.Short))
			})
		}})
	if r.Upstream != "" {
		items = append(items, menuItem{widget.MenuItem{Key: "u", Label: "Stop tracking " + repo.Clean(r.Upstream), Desc: "git branch --unset-upstream"},
			func(m Model) (Model, tea.Cmd) {
				return m.run(name+" tracks nothing now", gitCmd("branch", "--unset-upstream", "--", r.Short))
			}})
	}
	return m.openMenu("Upstream of "+name, items...)
}

// pullRequest opens the page that starts a pull (or merge) request for
// branch on the remote's host.
func (m Model) pullRequest(branch string) (Model, tea.Cmd) {
	web, err := m.remoteWeb()
	if err != nil {
		m.setNote(err.Error(), true)
		return m, nil
	}
	if strings.Contains(web, "gitlab") {
		return m.open(web + "/-/merge_requests/new?merge_request%5Bsource_branch%5D=" + url.QueryEscape(branch))
	}
	if strings.Contains(web, "bitbucket") {
		return m.open(web + "/pull-requests/new?source=" + url.QueryEscape(branch))
	}
	return m.open(web + "/compare/" + url.PathEscape(branch) + "?expand=1")
}

func (m Model) remoteBranchKey(k string, r git.Ref, name string) (Model, tea.Cmd) {
	remote, branch := m.splitRemote(r.Short)
	switch k {
	case " ":
		for _, x := range m.refs {
			if x.Kind == git.Branch && x.Short == branch {
				return m.run("checked out "+branch, gitCmd("checkout", branch))
			}
		}
		return m.ask("Check out "+name+" as local branch", branch, func(m Model, local string) (Model, tea.Cmd) {
			if local = strings.TrimSpace(local); local == "" {
				return m, nil
			}
			return m.run("checked out "+local+", tracking "+name, gitCmd("checkout", "-b", local, "--track", "refs/remotes/"+r.Short))
		})
	case "d":
		return m.confirm(fmt.Sprintf("Delete %s on %s for everyone?", repo.Clean(branch), remote), func(m Model) (Model, tea.Cmd) {
			return m.run("deleted "+name, gitCmd("push", remote, "--delete", "refs/heads/"+branch))
		})
	case "f":
		return m.fetch(remote)
	case "o":
		return m.pullRequest(branch)
	}
	return m, nil
}

func (m Model) tagKey(k string, r git.Ref, name string) (Model, tea.Cmd) {
	remote := m.defaultRemote()
	switch k {
	case " ":
		return m.confirm("Check out tag "+name+"? HEAD will be detached", func(m Model) (Model, tea.Cmd) {
			return m.run("checked out "+name+": HEAD is detached", gitCmd("checkout", r.Name))
		})
	case "d":
		items := []menuItem{{widget.MenuItem{Key: "d", Label: "Delete " + name + " here", Desc: "git tag -d"},
			func(m Model) (Model, tea.Cmd) { return m.run("deleted tag "+name, gitCmd("tag", "-d", "--", r.Short)) }}}
		if remote != "" {
			items = append(items, menuItem{widget.MenuItem{Key: "r", Label: "Delete " + name + " on " + remote, Danger: true, Desc: "git push " + remote + " --delete: for everyone"},
				func(m Model) (Model, tea.Cmd) {
					return m.confirm("Delete tag "+name+" on "+remote+" for everyone?", func(m Model) (Model, tea.Cmd) {
						return m.run("deleted tag "+name+" on "+remote, gitCmd("push", remote, "--delete", r.Name))
					})
				}})
		}
		return m.openMenu("Delete tag "+name, items...)
	case "P":
		if remote == "" {
			m.setNote("no remote to push the tag to", true)
			return m, nil
		}
		return m.run("pushed tag "+name+" to "+remote, gitCmd("push", remote, r.Name))
	}
	return m, nil
}

func (m Model) remotesKey(k string) (Model, tea.Cmd) {
	if k == "n" {
		return m.ask("New remote's name", "", func(m Model, name string) (Model, tea.Cmd) {
			if name = strings.TrimSpace(name); name == "" {
				return m, nil
			}
			return m.ask("URL of "+name, "", func(m Model, u string) (Model, tea.Cmd) {
				if u = strings.TrimSpace(u); u == "" {
					return m, nil
				}
				return m.run("added remote "+name, gitCmd("remote", "add", "--", name, u))
			})
		})
	}
	r := m.selectedRemote()
	if r == nil {
		return m, nil
	}
	name := repo.Clean(r.Name)
	switch k {
	case "d":
		return m.confirm("Remove remote "+name+" and its remote-tracking branches?", func(m Model) (Model, tea.Cmd) {
			return m.run("removed remote "+name, gitCmd("remote", "remove", r.Name))
		})
	case "e":
		return m.ask("URL of "+name, r.FetchURL, func(m Model, u string) (Model, tea.Cmd) {
			if u = strings.TrimSpace(u); u == "" || u == r.FetchURL {
				return m, nil
			}
			return m.run("changed the URL of "+name, gitCmd("remote", "set-url", "--", r.Name, u))
		})
	case "R":
		return m.ask("Rename remote "+name+" to", r.Name, func(m Model, to string) (Model, tea.Cmd) {
			if to = strings.TrimSpace(to); to == "" || to == r.Name {
				return m, nil
			}
			return m.run("renamed remote "+name+" to "+to, gitCmd("remote", "rename", r.Name, to))
		})
	case "f":
		return m.fetch(r.Name)
	case "y":
		return m.copyText("the URL", r.FetchURL)
	case "o":
		web, err := webURL(r.FetchURL)
		if err != nil {
			m.setNote(err.Error(), true)
			return m, nil
		}
		return m.open(web)
	}
	return m, nil
}
