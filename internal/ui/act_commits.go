package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/ops"
	"github.com/arthurdaquinosilva/grove/internal/plan"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// builtMsg carries commands worked out in the background (a rewrite reads
// the history it rewrites) to what runs them.
type builtMsg struct {
	cmds []repo.Command
	err  error
	then func(Model, []repo.Command) (Model, tea.Cmd)
}

// build works out commands off the UI thread, then hands them to then.
func (m Model) build(f func(context.Context) ([]repo.Command, error), then func(Model, []repo.Command) (Model, tea.Cmd)) tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		cmds, err := f(c)
		return builtMsg{cmds: cmds, err: err, then: then}
	}
}

func one(c repo.Command, err error) ([]repo.Command, error) {
	if err != nil {
		return nil, err
	}
	return []repo.Command{c}, nil
}

// rewrite runs a history rewrite built by f, asking first with question
// when it is not "".
func (m Model) rewrite(question, note string, f func(context.Context) ([]repo.Command, error)) (Model, tea.Cmd) {
	go_ := func(m Model) (Model, tea.Cmd) {
		return m, m.build(f, func(m Model, cmds []repo.Command) (Model, tea.Cmd) { return m.run(note, cmds...) })
	}
	if question == "" {
		return go_(m)
	}
	return m.confirm(question, go_)
}

// staged is how many paths have staged changes.
func (m Model) staged() int {
	s, _, _, _ := m.counts()
	return s
}

// message is a commit's whole message, from its object.
func message(body string) string {
	if _, msg, ok := strings.Cut(body, "\n\n"); ok {
		return msg
	}
	return ""
}

// commitsKey handles the Graph's keys, as lazygit's commits panel.
func (m Model) commitsKey(k string) (Model, tea.Cmd) {
	id := m.selectedCommitID()
	if id == "" {
		return m, nil
	}
	c := m.commits[m.index[id]]
	short := git.Short(id)
	subj := cut(repo.Clean(c.Subject), 40)
	head, src := m.info.Head, m.src
	switch k {
	case "i":
		return m.startIrebase(id)
	case " ":
		if id == head {
			return m, nil
		}
		return m.confirm(fmt.Sprintf("Check out %s? HEAD will be detached", short), func(m Model) (Model, tea.Cmd) {
			return m.run("checked out "+short+": HEAD is detached", gitCmd("checkout", id))
		})
	case "r", "R":
		inEditor := k == "R"
		return m, m.loadMessage(id, func(m Model, msg string) (Model, tea.Cmd) {
			if inEditor {
				return m, m.build(func(c context.Context) ([]repo.Command, error) {
					return one(ops.Reword(c, src, head, id, ""))
				}, func(m Model, cmds []repo.Command) (Model, tea.Cmd) {
					return m.runInTerminal("reworded "+short, cmds[0])
				})
			}
			return m.writeMessage("Reword "+short, msg, func(m Model, msg string) (Model, tea.Cmd) {
				return m.rewrite("", "reworded "+short, func(c context.Context) ([]repo.Command, error) {
					return one(ops.Reword(c, src, head, id, msg))
				})
			})
		})
	case "s", "f":
		fix := k == "f"
		verb := map[bool]string{false: "Squash", true: "Fixup"}[fix]
		what := "keeping both messages"
		if fix {
			what = "keeping only the lower one's message"
		}
		return m.rewrite(fmt.Sprintf("%s %q into the commit below, %s?", verb, subj, what), map[bool]string{false: "squashed ", true: "fixed up "}[fix]+short+" into its parent",
			func(c context.Context) ([]repo.Command, error) { return one(ops.Squash(c, src, head, id, fix)) })
	case "d":
		return m.rewrite(fmt.Sprintf("Drop %q? Its change leaves the branch (z undoes)", subj), "dropped "+short,
			func(c context.Context) ([]repo.Command, error) { return one(ops.Drop(c, src, head, id)) })
	case "e":
		return m.rewrite("", "stopped at "+short+": change it, commit --amend (A in Changes), then m to continue",
			func(c context.Context) ([]repo.Command, error) { return one(ops.EditAt(c, src, head, id)) })
	case "ctrl+j", "ctrl+k", "alt+down", "alt+up":
		up := k == "ctrl+k" || k == "alt+up"
		return m, m.build(func(c context.Context) ([]repo.Command, error) { return one(ops.Move(c, src, head, id, up)) },
			func(m Model, cmds []repo.Command) (Model, tea.Cmd) {
				return m.runThen("moved "+short, func(m Model) (Model, tea.Cmd) {
					d := 1
					if up {
						d = -1
					}
					p := &m.panes[tabGraph]
					m.moveList(tabGraph, &p.cur, d)
					return m, nil
				}, cmds...)
			})
	case "A":
		if m.staged() == 0 {
			m.setNote("nothing staged to amend into "+short+": stage changes in Changes first", true)
			return m, nil
		}
		return m.rewrite(fmt.Sprintf("Amend the staged changes into %q?", subj), "amended "+short,
			func(c context.Context) ([]repo.Command, error) { return ops.AmendInto(c, src, head, id) })
	case "F":
		if m.staged() == 0 {
			m.setNote("nothing staged for a fixup! commit", true)
			return m, nil
		}
		return m.run("created fixup! "+short+": S on it squashes it in", gitCmd("commit", "--fixup="+id))
	case "S":
		return m.rewrite(fmt.Sprintf("Squash every fixup! commit above %s into its commit?", short), "autosquashed",
			func(c context.Context) ([]repo.Command, error) { return one(ops.Autosquash(c, src, head, id)) })
	case "a":
		return m.openMenu("Author of "+short,
			menuItem{widget.MenuItem{Key: "r", Label: "Make you the author", Desc: "git commit --amend --reset-author: your name, email and now"},
				func(m Model) (Model, tea.Cmd) {
					return m.rewrite("", "reset the author of "+short,
						func(c context.Context) ([]repo.Command, error) { return one(ops.ResetAuthor(c, src, head, id)) })
				}},
			menuItem{widget.MenuItem{Key: "s", Label: "Set the author…", Desc: "git commit --amend --author=\"Name <email>\""},
				func(m Model) (Model, tea.Cmd) {
					return m.ask("Author (Name <email>)", c.Author+" <"+c.Email+">", func(m Model, author string) (Model, tea.Cmd) {
						return m.rewrite("", "set the author of "+short,
							func(cx context.Context) ([]repo.Command, error) { return one(ops.SetAuthor(cx, src, head, id, author)) })
					})
				}},
			menuItem{widget.MenuItem{Key: "c", Label: "Add a co-author…", Desc: "a Co-authored-by trailer in the message, as GitHub reads it"},
				func(m Model) (Model, tea.Cmd) {
					return m.ask("Co-author (Name <email>)", "", func(m Model, who string) (Model, tea.Cmd) {
						who = strings.TrimSpace(who)
						if !strings.Contains(who, "<") || strings.ContainsAny(who, "\n\r") {
							m.setNote(`a co-author is "Name <email>"`, true)
							return m, nil
						}
						return m, m.loadMessage(id, func(m Model, msg string) (Model, tea.Cmd) {
							msg = ops.AddTrailer(msg, "Co-authored-by", who)
							return m.rewrite("", "added a co-author to "+short,
								func(cx context.Context) ([]repo.Command, error) { return one(ops.Reword(cx, src, head, id, msg)) })
						})
					})
				}},
		)
	case "t":
		if len(c.Parents) > 1 {
			var items []menuItem
			for i, p := range c.Parents {
				n := fmt.Sprint(i + 1)
				items = append(items, menuItem{widget.MenuItem{Key: n, Label: "Against parent " + n + " (" + git.Short(p) + ")",
					Desc: "git revert -m " + n + ": undo what the merge brought in from the other side"},
					func(m Model) (Model, tea.Cmd) {
						return m.run("reverted "+short, gitCmd("revert", "--no-edit", "-m", n, id))
					}})
			}
			return m.openMenu("Revert merge "+short, items...)
		}
		return m.confirm(fmt.Sprintf("Revert %q with a new commit?", subj), func(m Model) (Model, tea.Cmd) {
			return m.run("reverted "+short, gitCmd("revert", "--no-edit", id))
		})
	case "C":
		for i, x := range m.copied {
			if x == id {
				m.copied = append(m.copied[:i], m.copied[i+1:]...)
				m.setNote(fmt.Sprintf("%s copied: V pastes them onto HEAD", plural(len(m.copied), "commit", "commits")), false)
				return m, nil
			}
		}
		m.copied = append(m.copied, id)
		m.setNote(fmt.Sprintf("%s copied: V pastes them onto HEAD, esc clears", plural(len(m.copied), "commit", "commits")), false)
		return m, nil
	case "V":
		return m.paste()
	case "ctrl+r":
		m.copied = nil
		m.setNote("cleared the copied commits", false)
		return m, nil
	case "g":
		return m.resetMenu(short, id)
	case "n":
		return m.newBranch(id, short, "")
	case "T":
		return m.newTag(id, short)
	case "y":
		return m.copyCommitMenu(c)
	case "o":
		web, err := m.remoteWeb()
		if err != nil {
			m.setNote(err.Error(), true)
			return m, nil
		}
		return m.open(web + "/commit/" + id)
	case "b":
		return m.bisectMenu(id)
	}
	return m, nil
}

// loadMessage reads a commit's message, then continues with it.
func (m Model) loadMessage(id string, then func(Model, string) (Model, tea.Cmd)) tea.Cmd {
	if d := m.details[id]; d != nil && !d.loading && d.err == nil {
		msg := message(d.obj.Body)
		return func() tea.Msg { return messageMsg{msg: msg, then: then} }
	}
	src := m.src
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		o, err := src.Object(c, id)
		return messageMsg{msg: message(o.Body), err: err, then: then}
	}
}

type messageMsg struct {
	msg  string
	err  error
	then func(Model, string) (Model, tea.Cmd)
}

// paste cherry-picks the copied commits onto HEAD, oldest first: one is
// previewed, several asked about.
func (m Model) paste() (Model, tea.Cmd) {
	if len(m.copied) == 0 {
		m.setNote("nothing copied: C on a commit copies it", true)
		return m, nil
	}
	ids := append([]string(nil), m.copied...)
	// The graph lists newest first: a higher index is older.
	sort.SliceStable(ids, func(i, j int) bool { return m.index[ids[i]] > m.index[ids[j]] })
	clear := func(m Model) (Model, tea.Cmd) { m.copied = nil; return m, nil }
	if len(ids) == 1 {
		id := ids[0]
		m.plan = &planView{op: plan.CherryPick, loading: true, note: "cherry-picked " + git.Short(id),
			run: []repo.Command{gitCmd("cherry-pick", id)}}
		m.copied = nil
		return m, m.loadPlan(plan.CherryPick, plan.Target{Name: git.Short(id), Commit: id})
	}
	return m.confirm(fmt.Sprintf("Cherry-pick %d commits onto HEAD, oldest first?", len(ids)), func(m Model) (Model, tea.Cmd) {
		return m.runThen(fmt.Sprintf("cherry-picked %d commits", len(ids)), clear, gitCmd(append([]string{"cherry-pick"}, ids...)...))
	})
}

// resetMenu offers soft, mixed and hard resets of the current branch (or
// detached HEAD) to name, lazygit's g. The hard one is previewed.
func (m Model) resetMenu(name, id string) (Model, tea.Cmd) {
	r := rev(name, id)
	who := m.info.Branch
	if who == "" {
		who = "HEAD"
	}
	return m.openMenu(fmt.Sprintf("Reset %s to %s", repo.Clean(who), repo.Clean(name)),
		menuItem{widget.MenuItem{Key: "s", Label: "Soft reset", Desc: "git reset --soft: move " + who + ", keep the changes staged"},
			func(m Model) (Model, tea.Cmd) { return m.run("reset (soft) to "+name, gitCmd("reset", "--soft", r)) }},
		menuItem{widget.MenuItem{Key: "m", Label: "Mixed reset", Desc: "git reset --mixed: move " + who + ", keep the changes, unstaged"},
			func(m Model) (Model, tea.Cmd) { return m.run("reset (mixed) to "+name, gitCmd("reset", "--mixed", r)) }},
		menuItem{widget.MenuItem{Key: "h", Label: "Hard reset", Danger: true, Desc: "git reset --hard: discard the changes too; shows what it loses first"},
			func(m Model) (Model, tea.Cmd) {
				return m.previewRun(plan.Reset, plan.Target{Name: r, Commit: id}, "reset (hard) to "+name, gitCmd("reset", "--hard", r))
			}},
	)
}

// newBranch asks for a name and creates a branch at id, checking it out.
func (m Model) newBranch(id, where, suggest string) (Model, tea.Cmd) {
	return m.ask("New branch at "+where, suggest, func(m Model, name string) (Model, tea.Cmd) {
		name = strings.TrimSpace(name)
		if name == "" {
			return m, nil
		}
		return m.run("created and checked out "+name, gitCmd("checkout", "-b", name, id))
	})
}

// newTag asks for a name and a message (none makes a lightweight tag).
func (m Model) newTag(id, where string) (Model, tea.Cmd) {
	return m.ask("New tag at "+where, "", func(m Model, name string) (Model, tea.Cmd) {
		name = strings.TrimSpace(name)
		if name == "" {
			return m, nil
		}
		return m.ask("Message for "+name+" (empty: a lightweight tag)", "", func(m Model, msg string) (Model, tea.Cmd) {
			if strings.TrimSpace(msg) == "" {
				return m.run("tagged "+where+" "+name, gitCmd("tag", "--", name, id))
			}
			return m.run("tagged "+where+" "+name, gitCmd("tag", "-a", "-m", msg, "--", name, id))
		})
	})
}

func (m Model) copyCommitMenu(c git.Commit) (Model, tea.Cmd) {
	id := c.ID
	items := []menuItem{
		{widget.MenuItem{Key: "c", Label: "Commit id", Desc: id}, func(m Model) (Model, tea.Cmd) { return m.copyText("the commit id", id) }},
		{widget.MenuItem{Key: "s", Label: "Subject", Desc: cut(repo.Clean(c.Subject), 60)}, func(m Model) (Model, tea.Cmd) { return m.copyText("the subject", c.Subject) }},
		{widget.MenuItem{Key: "m", Label: "Whole message"}, func(m Model) (Model, tea.Cmd) {
			return m, m.loadMessage(id, func(m Model, msg string) (Model, tea.Cmd) { return m.copyText("the message", msg) })
		}},
		{widget.MenuItem{Key: "a", Label: "Author", Desc: repo.Clean(c.Author + " <" + c.Email + ">")}, func(m Model) (Model, tea.Cmd) {
			return m.copyText("the author", c.Author+" <"+c.Email+">")
		}},
	}
	if web, err := m.remoteWeb(); err == nil {
		u := web + "/commit/" + id
		items = append(items, menuItem{widget.MenuItem{Key: "u", Label: "Web address", Desc: u}, func(m Model) (Model, tea.Cmd) { return m.copyText("the address", u) }})
	}
	return m.openMenu("Copy "+git.Short(id), items...)
}

// bisectMenu marks commits good and bad for git bisect, lazygit's b.
func (m Model) bisectMenu(id string) (Model, tea.Cmd) {
	if m.info.State != "bisecting" {
		if id == "" {
			return m, nil
		}
		short := git.Short(id)
		return m.openMenu("Bisect: find the commit that broke something",
			menuItem{widget.MenuItem{Key: "b", Label: "Start: " + short + " is bad", Desc: "git bisect start, git bisect bad " + short + "; then mark an older good one"},
				func(m Model) (Model, tea.Cmd) {
					return m.run("", gitCmd("bisect", "start"), gitCmd("bisect", "bad", id))
				}},
			menuItem{widget.MenuItem{Key: "g", Label: "Start: " + short + " is good", Desc: "git bisect start, git bisect good " + short + "; then mark a newer bad one"},
				func(m Model) (Model, tea.Cmd) {
					return m.run("", gitCmd("bisect", "start"), gitCmd("bisect", "good", id))
				}},
		)
	}
	items := []menuItem{}
	if id != "" {
		short := git.Short(id)
		items = append(items,
			menuItem{widget.MenuItem{Key: "b", Label: short + " is bad", Desc: "git bisect bad: the problem is here; git checks out the next commit to try"},
				func(m Model) (Model, tea.Cmd) { return m.run("", gitCmd("bisect", "bad", id)) }},
			menuItem{widget.MenuItem{Key: "g", Label: short + " is good", Desc: "git bisect good: the problem is not here yet"},
				func(m Model) (Model, tea.Cmd) { return m.run("", gitCmd("bisect", "good", id)) }},
			menuItem{widget.MenuItem{Key: "s", Label: "Skip " + short, Desc: "git bisect skip: this one cannot be tested"},
				func(m Model) (Model, tea.Cmd) { return m.run("", gitCmd("bisect", "skip", id)) }},
		)
	}
	items = append(items, menuItem{widget.MenuItem{Key: "r", Label: "Stop bisecting", Desc: "git bisect reset: back to where it started"},
		func(m Model) (Model, tea.Cmd) { return m.run("stopped bisecting", gitCmd("bisect", "reset")) }})
	return m.openMenu("Bisecting", items...)
}
