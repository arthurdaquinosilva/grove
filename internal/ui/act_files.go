package ui

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// paths is a file's path, and the one it was renamed from.
func paths(f git.FileStatus) []string {
	if f.OldPath != "" {
		return []string{f.Path, f.OldPath}
	}
	return []string{f.Path}
}

func withPaths(args []string, ps ...string) repo.Command {
	return gitCmd(append(append(args, "--"), ps...)...)
}

// stageCmd and unstageCmd are what space runs on a file.
func stageCmd(f git.FileStatus) repo.Command { return withPaths([]string{"add", "--all"}, paths(f)...) }

func (m Model) unstageCmd(f git.FileStatus) repo.Command {
	if m.info.Head == "" { // no HEAD to restore from: take it out of the index
		return withPaths([]string{"rm", "--cached", "-r", "-q"}, paths(f)...)
	}
	return withPaths([]string{"restore", "--staged"}, paths(f)...)
}

// do runs f as one logged step (for what is not a git command, such as
// editing .gitignore), then reads the repository again.
func (m Model) do(note, what string, f func(context.Context) error) (Model, tea.Cmd) {
	at := m.now()
	return m, func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		err := f(c)
		e := logEntry{at: at, cmd: what, err: err}
		if err != nil {
			e.out = err.Error()
			return opMsg{entries: []logEntry{e}, err: err}
		}
		return opMsg{note: note, entries: []logEntry{e}}
	}
}

func (m Model) filesKey(k string) (Model, tea.Cmd) {
	// Keys that do not need a selected file.
	switch k {
	case "a":
		_, u, n, _ := m.counts()
		if u+n > 0 {
			return m.run("staged everything", gitCmd("add", "--all"))
		}
		if m.staged() == 0 {
			return m, nil
		}
		if m.info.Head == "" {
			return m.run("unstaged everything", gitCmd("rm", "--cached", "-r", "-q", "."))
		}
		return m.run("unstaged everything", gitCmd("reset", "-q"))
	case "c", "w":
		return m.startCommit(k == "w")
	case "C":
		if m.staged() == 0 {
			m.setNote("nothing staged: stage changes (space, a) before committing", true)
			return m, nil
		}
		return m.runInTerminal("committed", gitCmd("commit"))
	case "A":
		if m.info.Head == "" {
			m.setNote("there is no commit to amend yet", true)
			return m, nil
		}
		what := "with the staged changes"
		if m.staged() == 0 {
			what = "(nothing staged: only its date changes)"
		}
		return m.confirm("Amend the last commit "+what+"? Its id changes", func(m Model) (Model, tea.Cmd) {
			return m.run("amended the last commit", gitCmd("commit", "--amend", "--no-edit", "--allow-empty"))
		})
	case "D":
		return m.resetOptions()
	case "s":
		return m.stashPrompt("Stash all changes", nil)
	case "S":
		return m.stashMenu()
	case "r":
		m.statusBusy = true
		return m, m.loadStatus()
	}
	f := m.selectedFile()
	if f == nil {
		return m, nil
	}
	file := *f
	path := repo.Clean(file.Path)
	switch k {
	case " ":
		switch {
		case file.Conflicted():
			p := &m.panes[tabChanges]
			p.focus, m.conflict = true, 0
			return m, m.ensure()
		case file.HasUnstaged() || file.Kind == git.Untracked:
			return m.run("staged "+path, stageCmd(file))
		case file.HasStaged():
			return m.run("unstaged "+path, m.unstageCmd(file))
		}
	case "x":
		return m.discardMenu(file)
	case "b":
		if file.Kind == git.Untracked {
			m.setNote(repo.Clean(file.Path)+" is untracked: no commit has it yet, so there is nothing to blame", false)
			return m, nil
		}
		return m.openBlame("", file.Path)
	case "i":
		pattern := "/" + file.Path
		tracked := file.Kind != git.Untracked
		note := ""
		if tracked {
			note = " (it is tracked: ignoring does not untrack it; git rm --cached does)"
		}
		src := m.src
		return m.openMenu("Ignore "+path,
			menuItem{widget.MenuItem{Key: "i", Label: "Add to .gitignore", Desc: "shared with everyone who clones" + note},
				func(m Model) (Model, tea.Cmd) {
					return m.do("ignored "+path, "echo "+repo.ShellArg(pattern)+" >> .gitignore", func(c context.Context) error { return src.Ignore(c, pattern, false) })
				}},
			menuItem{widget.MenuItem{Key: "e", Label: "Add to .git/info/exclude", Desc: "only in this clone" + note},
				func(m Model) (Model, tea.Cmd) {
					return m.do("ignored "+path+" here", "echo "+repo.ShellArg(pattern)+" >> .git/info/exclude", func(c context.Context) error { return src.Ignore(c, pattern, true) })
				}},
		)
	case "e":
		return m.edit(file.Path, 0)
	case "o":
		return m.open(m.info.Root + "/" + file.Path)
	case "y":
		return m.copyText("the path", file.Path)
	case "M":
		if !file.Conflicted() {
			m.setNote(path+" is not in conflict", true)
			return m, nil
		}
		return m.conflictMenu(file)
	}
	return m, nil
}

// startCommit opens the commit box; with nothing staged it offers to
// stage everything first, as lazygit does.
func (m Model) startCommit(noVerify bool) (Model, tea.Cmd) {
	if _, _, _, c := m.counts(); c > 0 {
		m.setNote("resolve the conflicts first: git refuses to commit with unmerged paths", true)
		return m, nil
	}
	title := "Commit"
	if noVerify {
		title = "Commit without hooks"
	}
	commit := func(m Model, stageAll bool) (Model, tea.Cmd) {
		return m.writeMessage(title, "", func(m Model, msg string) (Model, tea.Cmd) {
			args := []string{"commit", "-m", strings.TrimRight(msg, "\n")}
			if noVerify {
				args = append(args, "--no-verify")
			}
			var cmds []repo.Command
			if stageAll {
				cmds = append(cmds, gitCmd("add", "--all"))
			}
			subj, _, _ := strings.Cut(msg, "\n")
			return m.run("committed "+cut(subj, 50), append(cmds, gitCmd(args...))...)
		})
	}
	if m.staged() == 0 {
		if len(m.allFiles()) == 0 {
			m.setNote("nothing to commit", true)
			return m, nil
		}
		return m.confirm("Nothing is staged. Stage everything and commit?", func(m Model) (Model, tea.Cmd) { return commit(m, true) })
	}
	return commit(m, false)
}

// discardMenu offers to throw away a file's changes: lazygit's x.
func (m Model) discardMenu(f git.FileStatus) (Model, tea.Cmd) {
	path := repo.Clean(f.Path)
	var items []menuItem
	switch {
	case f.Kind == git.Untracked:
		items = append(items, menuItem{widget.MenuItem{Key: "x", Label: "Delete " + path, Danger: true, Desc: "git clean -f: git never had it, so nothing can bring it back"},
			func(m Model) (Model, tea.Cmd) {
				return m.run("deleted "+path, withPaths([]string{"clean", "-f", "-q"}, f.Path))
			}})
	case f.Conflicted():
		return m.conflictMenu(f)
	default:
		var all []repo.Command
		switch {
		case f.Staged == 'A' && f.OldPath == "":
			all = []repo.Command{withPaths([]string{"rm", "-f", "-q"}, f.Path)} // new in the index: take it out entirely
		case f.OldPath != "":
			all = []repo.Command{withPaths([]string{"restore", "--staged"}, f.Path, f.OldPath), withPaths([]string{"restore"}, f.OldPath),
				withPaths([]string{"clean", "-f", "-q"}, f.Path)}
		case m.info.Head == "":
			all = []repo.Command{withPaths([]string{"rm", "-f", "-q", "--cached"}, f.Path)}
		default:
			all = []repo.Command{withPaths([]string{"restore", "--source=HEAD", "--staged", "--worktree"}, f.Path)}
		}
		items = append(items, menuItem{widget.MenuItem{Key: "x", Label: "Discard all changes", Danger: true,
			Desc: "back to HEAD's version, staged and unstaged changes alike: " + all[len(all)-1].String()},
			func(m Model) (Model, tea.Cmd) { return m.run("discarded the changes to "+path, all...) }})
		if f.HasStaged() && f.HasUnstaged() {
			items = append(items, menuItem{widget.MenuItem{Key: "u", Label: "Discard unstaged changes", Danger: true,
				Desc: "back to the staged version: git restore"},
				func(m Model) (Model, tea.Cmd) {
					return m.run("discarded the unstaged changes to "+path, withPaths([]string{"restore"}, f.Path))
				}})
		}
	}
	return m.openMenu("Discard "+path, items...)
}

// resetOptions is lazygit's D: discarding or resetting everything.
func (m Model) resetOptions() (Model, tea.Cmd) {
	items := []menuItem{
		{widget.MenuItem{Key: "x", Label: "Discard everything", Danger: true, Desc: "git reset --hard, git clean -fd: tracked changes and untracked files"},
			func(m Model) (Model, tea.Cmd) {
				return m.confirm("Discard every change and delete every untracked file?", func(m Model) (Model, tea.Cmd) {
					return m.run("discarded everything", gitCmd("reset", "--hard", "-q"), gitCmd("clean", "-f", "-d", "-q"))
				})
			}},
		{widget.MenuItem{Key: "u", Label: "Discard unstaged changes", Danger: true, Desc: "git checkout -- .: the work tree back to the index"},
			func(m Model) (Model, tea.Cmd) {
				return m.run("discarded the unstaged changes", gitCmd("checkout", "--", "."))
			}},
		{widget.MenuItem{Key: "c", Label: "Delete untracked files", Danger: true, Desc: "git clean -fd: files git never had"},
			func(m Model) (Model, tea.Cmd) {
				return m.confirm("Delete every untracked file? git cannot bring them back", func(m Model) (Model, tea.Cmd) {
					return m.run("deleted the untracked files", gitCmd("clean", "-f", "-d", "-q"))
				})
			}},
		{widget.MenuItem{Key: "r", Label: "Unstage everything", Desc: "git reset: keep the changes in the work tree"},
			func(m Model) (Model, tea.Cmd) { return m.run("unstaged everything", gitCmd("reset", "-q")) }},
		{widget.MenuItem{Key: "s", Label: "Undo the last commit, keep its changes staged", Desc: "git reset --soft HEAD~1"},
			func(m Model) (Model, tea.Cmd) {
				return m.run("undid the last commit (soft)", gitCmd("reset", "--soft", "HEAD~1"))
			}},
	}
	if m.info.Head == "" {
		for i := range items {
			if items[i].Key != "c" {
				items[i].Disabled = "there are no commits yet"
			}
		}
	}
	return m.openMenu("Discard or reset", items...)
}

// stashPrompt asks for a message, then stashes with extra flags.
func (m Model) stashPrompt(label string, flags []string) (Model, tea.Cmd) {
	if len(m.allFiles()) == 0 {
		m.setNote("nothing to stash", true)
		return m, nil
	}
	return m.ask(label+" (message, optional)", "", func(m Model, msg string) (Model, tea.Cmd) {
		args := append([]string{"stash", "push"}, flags...)
		if msg = strings.TrimSpace(msg); msg != "" {
			args = append(args, "-m", msg)
		}
		return m.run("stashed: 5 lists the stash", gitCmd(args...))
	})
}

func (m Model) stashMenu() (Model, tea.Cmd) {
	return m.openMenu("Stash",
		menuItem{widget.MenuItem{Key: "a", Label: "Stash all changes", Desc: "git stash push: tracked files, staged or not"},
			func(m Model) (Model, tea.Cmd) { return m.stashPrompt("Stash all changes", nil) }},
		menuItem{widget.MenuItem{Key: "u", Label: "Stash all changes and untracked files", Desc: "git stash push --include-untracked"},
			func(m Model) (Model, tea.Cmd) {
				return m.stashPrompt("Stash with untracked files", []string{"--include-untracked"})
			}},
		menuItem{widget.MenuItem{Key: "s", Label: "Stash staged changes", Desc: "git stash push --staged (git 2.35 or newer)"},
			func(m Model) (Model, tea.Cmd) { return m.stashPrompt("Stash staged changes", []string{"--staged"}) }},
		menuItem{widget.MenuItem{Key: "k", Label: "Stash unstaged changes, keep the staged", Desc: "git stash push --keep-index"},
			func(m Model) (Model, tea.Cmd) {
				return m.stashPrompt("Stash, keeping the index", []string{"--keep-index"})
			}},
	)
}

// conflictMenu resolves a conflicted file whole: lazygit's M.
func (m Model) conflictMenu(f git.FileStatus) (Model, tea.Cmd) {
	path := repo.Clean(f.Path)
	return m.openMenu("Resolve "+path,
		menuItem{widget.MenuItem{Key: "o", Label: "Keep ours", Desc: "git checkout --ours, then git add: the version from HEAD"},
			func(m Model) (Model, tea.Cmd) {
				return m.run("kept ours in "+path, withPaths([]string{"checkout", "--ours"}, f.Path), stageCmd(f))
			}},
		menuItem{widget.MenuItem{Key: "t", Label: "Keep theirs", Desc: "git checkout --theirs, then git add: the version being merged in"},
			func(m Model) (Model, tea.Cmd) {
				return m.run("kept theirs in "+path, withPaths([]string{"checkout", "--theirs"}, f.Path), stageCmd(f))
			}},
		menuItem{widget.MenuItem{Key: "r", Label: "Mark resolved", Desc: "git add: as the work tree has it now"},
			func(m Model) (Model, tea.Cmd) { return m.run("marked "+path+" resolved", stageCmd(f)) }},
		menuItem{widget.MenuItem{Key: "m", Label: "Open the merge tool", Desc: "git mergetool: the tool your configuration names"},
			func(m Model) (Model, tea.Cmd) {
				return m.runInTerminal("ran the merge tool on "+path, withPaths([]string{"mergetool"}, f.Path))
			}},
		menuItem{widget.MenuItem{Key: "e", Label: "Edit it", Desc: "in your editor, at the first conflict"},
			func(m Model) (Model, tea.Cmd) { return m.edit(f.Path, 0) }},
	)
}
