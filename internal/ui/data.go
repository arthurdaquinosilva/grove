package ui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/plan"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

// timeout bounds every git command grove runs in the background.
const timeout = 30 * time.Second

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), timeout)
}

// repoMsg is a reading of the repository's history and refs.
type repoMsg struct {
	info       repo.Info
	stamp      string
	commits    []git.Commit
	refs       []git.Ref
	reflog     []git.ReflogEntry
	lost       map[string]bool
	stashes    []git.ReflogEntry
	remotes    []git.RemoteConfig
	worktrees  []git.Worktree
	submodules []git.Submodule
	src        repo.Source // what it was read from
	filter     repo.Filter // what the graph was read with
	err        error
}

func (m Model) reload() tea.Cmd { return m.startReload() }

// startReload reads history, refs and the reflog.
func (m Model) startReload() tea.Cmd {
	src, filter, limit := m.src, m.filter, m.limit()
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		r := repoMsg{filter: filter, src: src}
		r.stamp = src.Stamp() // before reading, so a change while reading is seen next time
		if r.info, r.err = src.Info(c); r.err != nil {
			return r
		}
		if r.commits, r.err = src.Log(c, limit, filter); r.err != nil {
			return r
		}
		if r.refs, r.err = src.Refs(c); r.err != nil {
			return r
		}
		if r.reflog, r.err = src.Reflog(c, reflogMax); r.err != nil {
			return r
		}
		ids := make([]string, len(r.reflog))
		for i, e := range r.reflog {
			ids[i] = e.ID
		}
		if r.lost, r.err = src.Unreachable(c, ids); r.err != nil {
			return r
		}
		if r.stashes, r.err = src.Stashes(c); r.err != nil {
			return r
		}
		if r.remotes, r.err = src.Remotes(c); r.err != nil {
			return r
		}
		// Neither is worth failing the whole reading for: an odd
		// worktree or .gitmodules leaves its list empty.
		r.worktrees, _ = src.Worktrees(c)
		r.submodules, _ = src.Submodules(c)
		return r
	}
}

type statusMsg struct {
	st  git.Status
	err error
	src repo.Source
}

func (m Model) loadStatus() tea.Cmd {
	src := m.src
	if src == nil {
		return nil
	}
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		st, err := src.Status(c)
		return statusMsg{st, err, src}
	}
}

// commitDetail is what the side panel shows of a commit: the object
// itself, its tree, and the files it changed.
type commitDetail struct {
	loading bool
	err     error
	obj     git.Object
	tree    []git.TreeEntry
	treeID  string
	against string // the parent changes are listed against; "" for a root commit
	changes []git.Change
}

type detailMsg struct {
	id    string
	d     *commitDetail
	stash bool
}

// loadStashDetail reads a stash entry: its commit is the work tree as it
// was, with HEAD then as its first parent.
func (m Model) loadStashDetail(id string) tea.Cmd {
	load := m.loadDetail(id)
	return func() tea.Msg {
		msg := load().(detailMsg)
		msg.stash = true
		return msg
	}
}

func (m Model) loadDetail(id string) tea.Cmd {
	src := m.src
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		d := &commitDetail{}
		if d.obj, d.err = src.Object(c, id); d.err != nil {
			return detailMsg{id: id, d: d}
		}
		var parents []string
		for _, l := range strings.Split(d.obj.Body, "\n") {
			if l == "" {
				break
			}
			k, v, _ := strings.Cut(l, " ")
			switch k {
			case "tree":
				d.treeID = v
			case "parent":
				parents = append(parents, v)
			}
		}
		if d.treeID != "" {
			d.tree, _ = src.Tree(c, d.treeID)
		}
		if len(parents) > 0 {
			d.against = parents[0]
		}
		d.changes, d.err = src.Changes(c, d.against, id)
		return detailMsg{id: id, d: d}
	}
}

// fileDiff is what the Changes view shows of one path: its three
// versions and the two diffs between them.
type fileDiff struct {
	loading          bool // nothing to show yet
	stale            bool // shown while a fresh reading is on its way
	reloading        bool
	err              error
	status           git.FileStatus // the status it was read for
	staged, unstaged git.FileDiff
	work             string         // blob id the work tree's version would get
	lines            []string       // a conflicted file's lines, as the work tree has them
	conflicts        []git.Conflict // and the conflicts in them
	baseWorked       bool           // their bases were worked out from the index, not read from the file
	eol              bool           // whether the file ends with a newline
}

type diffMsg struct {
	path string
	d    *fileDiff
	src  repo.Source
}

func (m Model) loadDiff(f git.FileStatus) tea.Cmd {
	src, opt := m.src, m.diffOpt
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		d := &fileDiff{status: f}
		if f.Conflicted() {
			b, err := src.ReadFile(f.Path)
			if err != nil {
				d.err = err
				return diffMsg{f.Path, d, src}
			}
			text := string(b)
			d.eol = strings.HasSuffix(text, "\n")
			d.lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
			d.conflicts = git.ParseConflicts(d.lines)
			d.baseWorked = fillBases(c, src, f.Path, d.conflicts)
			return diffMsg{f.Path, d, src}
		}
		if f.HasStaged() {
			if d.staged, d.err = src.Diff(c, f, true, opt); d.err != nil {
				return diffMsg{f.Path, d, src}
			}
		}
		if f.HasUnstaged() {
			if d.unstaged, d.err = src.Diff(c, f, false, opt); d.err != nil {
				return diffMsg{f.Path, d, src}
			}
		}
		d.work, _ = src.HashWork(c, f.Path)
		return diffMsg{f.Path, d, src}
	}
}

// planView is the "what will this do?" screen.
type planView struct {
	op      plan.Op
	p       plan.Plan
	err     error
	loading bool
	scroll  int
	run     []repo.Command // what enter runs; none for a preview only
	note    string         // what to say once it ran
	base    string         // a rebase's marked base (B)
	noff    bool           // a merge with --no-ff
	pull    bool           // a pull's merge or rebase
}

type planMsg struct {
	op  plan.Op
	p   plan.Plan
	err error
}

func (m Model) loadPlan(op plan.Op, t plan.Target) tea.Cmd {
	src := m.src
	in := plan.Input{Head: m.info.Head, Branch: m.info.Branch, Refs: m.allRefs(), Target: t, Git: m.info.Git}
	if m.plan != nil && op == plan.Rebase {
		in.Base = m.plan.base
	}
	if m.plan != nil {
		in.NoFF, in.Pull = m.plan.noff, m.plan.pull
	}
	if m.plan != nil {
		for _, c := range m.plan.run {
			for _, a := range c.Args {
				in.AutoStash = in.AutoStash || a == "--autostash"
			}
		}
	}
	if m.status != nil {
		for _, f := range m.status.Files {
			if f.Kind != git.Untracked && f.Kind != git.Ignored {
				in.Dirty++
			}
		}
	}
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		p, err := plan.Make(c, src, op, in)
		return planMsg{op, p, err}
	}
}

// allRefs is every ref, the ones pointing at HEAD's remote included.
func (m Model) allRefs() []git.Ref { return m.refs }

// fillBases gives the conflicts the file wrote without their base (git's
// default merge.conflictStyle) the base's side, worked out from the
// index. Each is matched by its two sides, so conflicts already resolved
// by hand do not shift the others. It reports whether it filled any.
func fillBases(c context.Context, src repo.Source, path string, cs []git.Conflict) bool {
	missing := false
	for _, x := range cs {
		missing = missing || !x.HasBase
	}
	if !missing {
		return false
	}
	worked, err := src.ConflictBases(c, path)
	if err != nil {
		return false
	}
	filled := false
	for i := range cs {
		if cs[i].HasBase {
			continue
		}
		for _, w := range worked {
			if w.HasBase && slices.Equal(w.Ours, cs[i].Ours) && slices.Equal(w.Theirs, cs[i].Theirs) {
				cs[i].Base, cs[i].HasBase, filled = w.Base, true, true
				break
			}
		}
	}
	return filled
}
