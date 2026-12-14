// Package plan works out what a history-rewriting command would do before
// it runs: the graph before and after, the commits it would create, and
// the ones no branch would reach any more, which only the reflog keeps.
//
// It asks the repository the questions git itself would (which commits a
// rebase replays, what each ref reaches) and changes nothing.
package plan

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

// Op is a command that moves a branch.
type Op int

// The commands plan understands.
const (
	Reset      Op = iota // git reset --hard <target>
	Rebase               // git rebase <target>
	CherryPick           // git cherry-pick <target>
	ForcePush            // git push --force-with-lease, to the branch's upstream
	Merge                // git merge <target> (--no-ff with Input.NoFF)
)

func (o Op) String() string {
	return [...]string{"reset --hard", "rebase", "cherry-pick", "force-push", "merge"}[o]
}

// Target is what the command is given: a ref or a commit.
type Target struct {
	Name   string // as typed on the command line: a ref's short name or an abbreviated id
	Commit string
}

// Input is the repository's state the plan starts from.
type Input struct {
	Head   string // HEAD's commit
	Branch string // the current branch, "" when detached
	Refs   []git.Ref
	Target Target // unused by ForcePush
	Dirty  int    // tracked files with uncommitted changes
	// AutoStash is set when the rebase is run with --autostash, which
	// stashes uncommitted changes first and restores them after.
	AutoStash bool
	// Base, for a rebase, is the commit marked as its base: only the
	// commits above it are replayed, as git rebase --onto <target> <base>.
	Base string
	// NoFF, for a merge, always makes a merge commit (git merge --no-ff).
	NoFF bool
	// Pull, for a merge, says the target is the upstream a pull merges.
	Pull bool
	// Git is the git command's version, zero when unknown: before 2.26,
	// rebase --onto copies every commit, even one already in place.
	Git [3]int
}

// copiesAll reports whether this git's rebase --onto copies a commit whose
// parent is already where the copies go (git before 2.26, whose rebase
// applied patches by default) instead of moving over it.
func (in Input) copiesAll() bool {
	return in.Git != [3]int{} && git.Older(in.Git, [3]int{2, 26, 0})
}

// Node is one commit of a before or after graph.
type Node struct {
	git.Commit
	Labels []string // refs pointing at it, short names
	Head   bool     // HEAD points at it
	New    bool     // the command creates it
	Lost   bool     // no ref reaches it afterwards
}

// Plan is what a command would do.
type Plan struct {
	Op      Op
	Title   string   // "Rebase main onto origin/main"
	Command string   // the command line
	Summary []string // what happens, in sentences
	Warn    []string // what could go wrong or surprise
	Before  []Node
	After   []Node
	Created int          // new commits
	Lost    []git.Commit // commits that become unreachable, newest first
	Noop    bool         // nothing would change
}

// window is how many commits each graph shows at most.
const window = 12

// NewID is the made-up id of the n-th commit a plan creates: the real one
// depends on the time it is made, so it cannot be known in advance.
func NewID(n int) string { return fmt.Sprintf("new%037d", n) }

// IsNew reports whether id is one NewID made.
func IsNew(id string) bool { return strings.HasPrefix(id, "new") }

// Make works out what op would do.
func Make(ctx context.Context, src repo.Source, op Op, in Input) (Plan, error) {
	if in.Head == "" {
		return Plan{}, fmt.Errorf("there are no commits yet")
	}
	p := Plan{Op: op}
	// A target given by id goes into the command as git's own unambiguous
	// abbreviation; so does a ref whose name git would read as an option
	// (refs/heads/--output=x can exist) or that cannot be shown as it is.
	if t := in.Target; t.Commit != "" && (strings.HasPrefix(t.Commit, t.Name) || !nameSafe(t.Name)) {
		if s, err := src.Abbrev(ctx, t.Commit); err == nil {
			in.Target.Name = s
		} else if !nameSafe(t.Name) {
			in.Target.Name = t.Commit
		}
	}
	var err error
	switch op {
	case Reset:
		err = p.reset(ctx, src, in)
	case Rebase:
		err = p.rebase(ctx, src, in)
	case CherryPick:
		err = p.cherryPick(ctx, src, in)
	case ForcePush:
		err = p.forcePush(ctx, src, in)
	case Merge:
		err = p.merge(ctx, src, in)
	}
	// A pull is one of these after a fetch: say so, and name the command
	// with its choice spelled out (git 2.33 and later refuse to guess).
	if in.Pull && err == nil {
		switch op {
		case Merge:
			p.Command = "git pull --no-rebase --no-edit"
		case Rebase:
			p.Title = fmt.Sprintf("Pull %s into %s, rebasing", in.Target.Name, in.where())
			p.Command = "git pull --rebase"
		}
	}
	return p, err
}

func (in Input) where() string {
	if in.Branch == "" {
		return "HEAD"
	}
	return in.Branch
}

// others are the commits every ref but the excluded ones points at.
func others(refs []git.Ref, except ...string) []string {
	var out []string
	for _, r := range refs {
		skip := r.Kind == git.Other
		for _, e := range except {
			if r.Name == e {
				skip = true
			}
		}
		if !skip {
			out = append(out, r.Commit)
		}
	}
	return out
}

// labels maps commits to the short names of the refs pointing at them.
func labels(refs []git.Ref) map[string][]string {
	m := map[string][]string{}
	for _, r := range refs {
		if r.Kind != git.Other && !strings.HasSuffix(r.Name, "/HEAD") {
			m[r.Commit] = append(m[r.Commit], r.Short)
		}
	}
	return m
}

// graph is the commits reachable from tips down to base, as nodes
// labelled from refs, at most window of them plus base.
func graph(ctx context.Context, src repo.Source, tips []string, base string, refs map[string][]string, head string) ([]Node, error) {
	q := repo.Query{Include: tips, Max: window}
	if base != "" {
		q.Exclude = []string{base}
	}
	cs, err := src.RevList(ctx, q)
	if err != nil {
		return nil, err
	}
	if base != "" {
		b, err := src.RevList(ctx, repo.Query{Include: []string{base}, Max: 1})
		if err != nil {
			return nil, err
		}
		cs = append(cs, b...)
	}
	nodes := make([]Node, len(cs))
	for i, c := range cs {
		nodes[i] = Node{Commit: c, Labels: append([]string(nil), refs[c.ID]...), Head: c.ID == head}
	}
	return nodes, nil
}

// move relabels nodes: the label leaves wherever it is and goes to id.
func move(nodes []Node, label, id string, head bool) {
	for i := range nodes {
		var keep []string
		for _, l := range nodes[i].Labels {
			if l != label {
				keep = append(keep, l)
			}
		}
		nodes[i].Labels = keep
		if head {
			nodes[i].Head = false
		}
		if nodes[i].ID == id {
			if label != "" {
				nodes[i].Labels = append([]string{label}, nodes[i].Labels...)
			}
			nodes[i].Head = nodes[i].Head || head
		}
	}
}

func clone(nodes []Node) []Node {
	out := make([]Node, len(nodes))
	for i, n := range nodes {
		n.Labels = append([]string(nil), n.Labels...)
		out[i] = n
	}
	return out
}

func markLost(nodes []Node, lost []git.Commit) {
	set := map[string]bool{}
	for _, c := range lost {
		set[c.ID] = true
	}
	for i := range nodes {
		nodes[i].Lost = set[nodes[i].ID]
	}
}

func commits(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return fmt.Sprintf("%d commits", n)
}

const reflogNote = "Only the reflog still reaches them, for 30 days by default (gc.reflogExpireUnreachable); grove's Reflog view finds them."

func (p *Plan) reset(ctx context.Context, src repo.Source, in Input) error {
	t := in.Target
	who := in.where()
	p.Title = fmt.Sprintf("Reset %s to %s", who, t.Name)
	p.Command = "git reset --hard " + shellArg(t.Name)
	if t.Commit == in.Head {
		p.Noop = true
		p.Summary = []string{fmt.Sprintf("%s already points at %s: nothing would change.", who, git.Short(t.Commit))}
	}
	base, err := src.MergeBase(ctx, in.Head, t.Commit)
	if err != nil {
		return err
	}
	var except []string
	if in.Branch != "" {
		except = []string{"refs/heads/" + in.Branch}
	}
	if p.Lost, err = src.RevList(ctx, repo.Query{Include: []string{in.Head}, Exclude: append(others(in.Refs, except...), t.Commit)}); err != nil {
		return err
	}
	refs := labels(in.Refs)
	if p.Before, err = graph(ctx, src, []string{in.Head, t.Commit}, base, refs, in.Head); err != nil {
		return err
	}
	p.After = clone(p.Before)
	label := in.Branch
	move(p.After, label, t.Commit, true)
	markLost(p.After, p.Lost)
	if !p.Noop {
		p.Summary = append(p.Summary, fmt.Sprintf("%s moves from %s to %s, and the index and work tree are made to match it.",
			who, git.Short(in.Head), git.Short(t.Commit)))
		switch {
		case base == in.Head:
			p.Summary = append(p.Summary, fmt.Sprintf("%s is ahead of %s, so this only moves forward: nothing is lost.", t.Name, who))
		case len(p.Lost) > 0:
			p.Summary = append(p.Summary, fmt.Sprintf("%s no branch or tag reaches any more. %s", capital(commits(len(p.Lost))), reflogNote))
		default:
			p.Summary = append(p.Summary, "Every commit it leaves behind is still on another branch or tag: nothing is lost.")
		}
	}
	if in.Dirty > 0 {
		p.Warn = append(p.Warn, fmt.Sprintf("--hard throws away the uncommitted changes in %s. They were never committed, so the reflog cannot bring them back; `git stash` first keeps them.", files(in.Dirty)))
	}
	return nil
}

func (p *Plan) rebase(ctx context.Context, src repo.Source, in Input) error {
	if in.Base != "" {
		return p.rebaseOnto(ctx, src, in)
	}
	t := in.Target
	who := in.where()
	p.Title = fmt.Sprintf("Rebase %s onto %s", who, t.Name)
	p.Command = "git rebase " + shellArg(t.Name)
	if in.AutoStash {
		p.Command = "git rebase --autostash " + shellArg(t.Name)
	}
	base, err := src.MergeBase(ctx, in.Head, t.Commit)
	if err != nil {
		return err
	}
	refs := labels(in.Refs)
	if p.Before, err = graph(ctx, src, []string{in.Head, t.Commit}, base, refs, in.Head); err != nil {
		return err
	}
	// git says "up to date" only if the history since the target is
	// linear (is_linear_history in builtin/rebase.c): with a merge in it,
	// the rebase replays the commits and drops the merge.
	linear := true
	if base == t.Commit && base != in.Head {
		since, err := src.RevList(ctx, repo.Query{Include: []string{in.Head}, Exclude: []string{t.Commit}})
		if err != nil {
			return err
		}
		for _, c := range since {
			linear = linear && len(c.Parents) <= 1
		}
	}
	switch {
	case base == "":
		return fmt.Errorf("%s and %s share no history", who, t.Name)
	case base == t.Commit && linear:
		p.Noop = true
		p.After = clone(p.Before)
		p.Summary = []string{fmt.Sprintf("%s already contains %s: there is nothing to replay, so git says \"Current branch is up to date\".", who, t.Name)}
		return nil
	case base == in.Head:
		p.After = clone(p.Before)
		move(p.After, in.Branch, t.Commit, true)
		p.Summary = []string{fmt.Sprintf("%s has nothing %s lacks, so %s simply moves forward to %s (a fast-forward). No commit is copied or lost.",
			who, t.Name, who, git.Short(t.Commit))}
		return nil
	}
	picks, exact, err := src.RebasePicks(ctx, t.Commit, in.Head)
	if err != nil {
		return err
	}
	if !exact {
		p.Warn = append(p.Warn, fmt.Sprintf("grove did not compare these commits' changes with the %s ones (too many to diff quickly, or a partial clone without the files): git may skip some whose change %s already has.", t.Name, t.Name))
	}
	news, tip, kept := replay(picks, t.Commit, true)
	var except []string
	if in.Branch != "" {
		except = []string{"refs/heads/" + in.Branch}
	}
	if p.Lost, err = src.RevList(ctx, repo.Query{Include: []string{in.Head}, Exclude: append(others(in.Refs, except...), kept)}); err != nil {
		return err
	}
	p.Created = len(news)
	p.After = append(news, clone(p.Before)...)
	move(p.After, in.Branch, tip, true)
	markLost(p.After, p.Lost)
	p.Summary = []string{
		fmt.Sprintf("git replays %s from %s on top of %s, oldest first. Each copy has the same changes and message but a new parent, so a new id: a commit's id is the hash of everything in it, parents included.",
			commits(len(picks)), who, t.Name),
		fmt.Sprintf("%s then points at the last copy. The originals stay in the object store, but %s. %s", who, unreached(len(p.Lost)), reflogNote),
	}
	picked := map[string]bool{}
	for _, c := range picks {
		picked[c.ID] = true
	}
	skipped := 0
	for _, c := range p.Lost {
		if !picked[c.ID] {
			skipped++
		}
	}
	if skipped > 0 {
		verb := "are"
		if skipped == 1 {
			verb = "is"
		}
		p.Summary = append(p.Summary, fmt.Sprintf("%s %s not replayed: merge commits are dropped, and so are commits whose change %s already has (git compares patch-ids).",
			capital(commits(skipped)), verb, t.Name))
	}
	switch {
	case in.Dirty > 0 && in.AutoStash:
		p.Summary = append(p.Summary, fmt.Sprintf("The uncommitted changes in %s are stashed first and applied again after (--autostash); if they conflict with the new base, git keeps them in the stash.", files(in.Dirty)))
	case in.Dirty > 0:
		p.Warn = append(p.Warn, fmt.Sprintf("git refuses to start a rebase with uncommitted changes in %s: commit or stash them first (or set rebase.autoStash).", files(in.Dirty)))
	}
	if pushed := upstreamHas(in, p.Lost); pushed != "" {
		p.Warn = append(p.Warn, fmt.Sprintf("%s already has some of these commits: after the rebase, pushing needs --force-with-lease, which rewrites the remote's history for everyone.", pushed))
	}
	return nil
}

// rebaseOnto is git rebase --onto <target> <base>: the commits above base
// (base..HEAD, merges left out) are replayed on the target, and the branch
// moves to the last copy. Those the target already has, itself or as the
// same change, become empty and are dropped.
func (p *Plan) rebaseOnto(ctx context.Context, src repo.Source, in Input) error {
	t := in.Target
	who := in.where()
	b := git.Short(in.Base)
	if s, err := src.Abbrev(ctx, in.Base); err == nil {
		b = s
	}
	p.Title = fmt.Sprintf("Rebase %s's commits above %s onto %s", who, git.Short(in.Base), t.Name)
	p.Command = "git rebase --onto " + shellArg(t.Name) + " " + b
	if in.AutoStash {
		p.Command = "git rebase --autostash --onto " + shellArg(t.Name) + " " + b
	}
	if mb, err := src.MergeBase(ctx, in.Base, in.Head); err != nil {
		return err
	} else if mb != in.Base {
		return fmt.Errorf("the commit marked as the base, %s, is not in %s's history: mark one of its commits (B in the Graph)", git.Short(in.Base), who)
	}
	// The graph reaches down to the base, or to where the target and HEAD
	// meet if that is lower.
	bottom, err := src.MergeBase(ctx, in.Head, t.Commit)
	if err != nil {
		return err
	}
	if bottom != "" {
		if mb, err := src.MergeBase(ctx, in.Base, bottom); err == nil && mb == in.Base {
			bottom = in.Base
		}
	}
	refs := labels(in.Refs)
	if p.Before, err = graph(ctx, src, []string{in.Head, t.Commit}, bottom, refs, in.Head); err != nil {
		return err
	}
	// git says "up to date" when the base is the target and the history
	// above it is linear: there is nothing to move.
	if in.Base == t.Commit {
		since, err := src.RevList(ctx, repo.Query{Include: []string{in.Head}, Exclude: []string{t.Commit}})
		if err != nil {
			return err
		}
		linear := true
		for _, c := range since {
			linear = linear && len(c.Parents) <= 1
		}
		if linear {
			p.Noop = true
			p.After = clone(p.Before)
			p.Summary = []string{fmt.Sprintf("The base is %s itself: the commits above it are on it already, so git says \"Current branch is up to date\".", t.Name)}
			return nil
		}
	}
	above, _, err := src.RebasePicks(ctx, in.Base, in.Head)
	if err != nil {
		return err
	}
	picks, exact, err := lacking(ctx, src, above, t.Commit, in.Base, in.Head)
	if err != nil {
		return err
	}
	if !exact {
		p.Warn = append(p.Warn, fmt.Sprintf("grove did not compare these commits' changes with the %s ones (too many to diff quickly, or a partial clone without the files): git may drop some whose change %s already has.", t.Name, t.Name))
	}
	news, tip, kept := replay(picks, t.Commit, !in.copiesAll())
	var except []string
	if in.Branch != "" {
		except = []string{"refs/heads/" + in.Branch}
	}
	if p.Lost, err = src.RevList(ctx, repo.Query{Include: []string{in.Head}, Exclude: append(others(in.Refs, except...), kept)}); err != nil {
		return err
	}
	p.Created = len(news)
	p.After = append(news, clone(p.Before)...)
	move(p.After, in.Branch, tip, true)
	markLost(p.After, p.Lost)
	if len(picks) == 0 {
		p.Summary = []string{fmt.Sprintf("Nothing above %s needs replaying (%s has every change in it), so %s simply moves to %s.", git.Short(in.Base), t.Name, who, git.Short(t.Commit))}
	} else {
		p.Summary = []string{fmt.Sprintf("git replays the %s above %s (the base you marked) on top of %s, oldest first. Each copy has the same changes and message but a new parent, so a new id.",
			commits(len(picks)), git.Short(in.Base), t.Name)}
	}
	if dropped := len(above) - len(picks); dropped > 0 {
		verb := "are"
		if dropped == 1 {
			verb = "is"
		}
		p.Summary = append(p.Summary, fmt.Sprintf("%s above the base %s dropped: %s already has them, as commits or as the same change, so replaying them would change nothing.",
			capital(commits(dropped)), verb, t.Name))
	}
	if len(p.Lost) > 0 {
		at := git.Short(tip)
		if len(news) > 0 {
			at = "the last copy"
		}
		p.Summary = append(p.Summary, fmt.Sprintf("%s then points at %s, and the base and the commits below it that %s lacks are left behind. The originals stay in the object store, but %s. %s",
			who, at, t.Name, unreached(len(p.Lost)), reflogNote))
	}
	switch {
	case in.Dirty > 0 && in.AutoStash:
		p.Summary = append(p.Summary, fmt.Sprintf("The uncommitted changes in %s are stashed first and applied again after (--autostash); if they conflict with the new base, git keeps them in the stash.", files(in.Dirty)))
	case in.Dirty > 0:
		p.Warn = append(p.Warn, fmt.Sprintf("git refuses to start a rebase with uncommitted changes in %s: commit or stash them first (or set rebase.autoStash).", files(in.Dirty)))
	}
	if pushed := upstreamHas(in, p.Lost); pushed != "" {
		p.Warn = append(p.Warn, fmt.Sprintf("%s already has some of these commits: after the rebase, pushing needs --force-with-lease, which rewrites the remote's history for everyone.", pushed))
	}
	return nil
}

// patchMax is the most commits lacking compares changes with.
const patchMax = 2000

// lacking is those of above (oldest first) that a rebase onto target
// keeps: git drops a commit the target has, and one that becomes empty
// there because the target has the same change. The target's commits that
// base lacks are the ones that could have it. exact is false when there
// were too many of them to compare.
func lacking(ctx context.Context, src repo.Source, above []git.Commit, target, base, head string) ([]git.Commit, bool, error) {
	notIn, err := src.RevList(ctx, repo.Query{Include: []string{head}, Exclude: []string{target}})
	if err != nil {
		return nil, false, err
	}
	fresh := map[string]bool{}
	for _, c := range notIn {
		fresh[c.ID] = true
	}
	theirs, err := src.PatchIDs(ctx, repo.Query{Include: []string{target}, Exclude: []string{base}, Max: patchMax + 1})
	if err != nil {
		return nil, false, err
	}
	exact := len(theirs) <= patchMax
	has := map[string]bool{}
	var ours map[string]string
	if exact {
		for _, id := range theirs {
			has[id] = true
		}
		if ours, err = src.PatchIDs(ctx, repo.Query{Include: []string{head}, Exclude: []string{base}}); err != nil {
			return nil, false, err
		}
	}
	var out []git.Commit
	for _, c := range above {
		if pid, ok := ours[c.ID]; fresh[c.ID] && !(ok && has[pid]) {
			out = append(out, c)
		}
	}
	return out, exact, nil
}

// replay is what a rebase makes of picks on onto: the copies, newest
// first; the commit the branch ends on; and the last commit it keeps as it
// is. git does not copy a pick whose parent is already where the copies
// go: it moves over it, so the commit keeps its id, until the first that
// needs a new parent; with ff false, as older gits' rebase --onto, it
// copies every pick.
func replay(picks []git.Commit, onto string, ff bool) (news []Node, tip, kept string) {
	tip, kept = onto, onto
	for _, c := range picks {
		if ff && len(news) == 0 && len(c.Parents) == 1 && c.Parents[0] == tip {
			tip, kept = c.ID, c.ID
			continue
		}
		n := Node{Commit: c, New: true}
		n.ID, n.Parents = NewID(len(news)+1), []string{tip}
		tip = n.ID
		news = append([]Node{n}, news...)
	}
	return news, tip, kept
}

// upstreamHas names the current branch's upstream if it reaches any of
// cs: those commits were pushed.
func upstreamHas(in Input, cs []git.Commit) string {
	for _, r := range in.Refs {
		if r.Kind == git.Branch && r.Short == in.Branch && r.Upstream != "" {
			for _, u := range in.Refs {
				if u.Kind == git.Remote && u.Short == r.Upstream {
					if u.Commit != r.Commit {
						for _, c := range cs {
							if c.ID == u.Commit {
								return r.Upstream
							}
						}
					}
				}
			}
		}
	}
	return ""
}

func unreached(n int) string {
	if n == 1 {
		return "no branch reaches the original any more"
	}
	return fmt.Sprintf("no branch reaches those %d any more", n)
}

func (p *Plan) cherryPick(ctx context.Context, src repo.Source, in Input) error {
	t := in.Target
	who := in.where()
	p.Title = fmt.Sprintf("Cherry-pick %s onto %s", t.Name, who)
	p.Command = "git cherry-pick " + shellArg(t.Name)
	base, err := src.MergeBase(ctx, in.Head, t.Commit)
	if err != nil {
		return err
	}
	refs := labels(in.Refs)
	if p.Before, err = graph(ctx, src, []string{in.Head, t.Commit}, base, refs, in.Head); err != nil {
		return err
	}
	if base == t.Commit {
		p.Noop = true
		p.After = clone(p.Before)
		p.Summary = []string{fmt.Sprintf("%s is already part of %s: picking it again would make an empty commit, which git stops at.", git.Short(t.Commit), who)}
		return nil
	}
	tc, err := src.RevList(ctx, repo.Query{Include: []string{t.Commit}, Max: 1})
	if err != nil || len(tc) == 0 {
		return fmt.Errorf("cannot read %s: %v", t.Name, err)
	}
	if len(tc[0].Parents) == 1 {
		pick, err := src.Pick(ctx, in.Head, t.Commit)
		switch {
		case err != nil:
			p.Warn = append(p.Warn, "This git cannot work out a pick in advance (git merge-tree --merge-base needs 2.40): it may stop with conflicts, or because the change is already here.")
		case pick.Empty:
			p.Noop = true
			p.After = clone(p.Before)
			p.Summary = []string{fmt.Sprintf("%s already has the change %s makes: the pick would be empty, and git stops instead of making an empty commit (git cherry-pick --skip moves on).",
				who, git.Short(t.Commit))}
			return nil
		case len(pick.Conflicts) > 0:
			p.Warn = append(p.Warn, fmt.Sprintf("git would stop with conflicts in %s: the change touches lines %s changed differently. You would edit them, git add, and git cherry-pick --continue (or --abort).",
				list(pick.Conflicts, 3), who))
		}
	}
	n := Node{Commit: tc[0], New: true}
	n.ID, n.Parents = NewID(1), []string{in.Head}
	p.Created = 1
	p.After = append([]Node{n}, clone(p.Before)...)
	move(p.After, in.Branch, n.ID, true)
	p.Summary = []string{
		fmt.Sprintf("git takes the change %s made (its diff against its parent) and commits it again on %s, with the same message and author.", git.Short(t.Commit), who),
		"The copy has a new id because its parent differs. Nothing is lost: " + t.Name + " keeps the original.",
	}
	if len(tc[0].Parents) > 1 {
		p.Warn = append(p.Warn, "This is a merge commit: git needs -m 1 to know which parent's side to take the change against.")
	}
	if in.Dirty > 0 {
		p.Warn = append(p.Warn, fmt.Sprintf("Uncommitted changes in %s: git stops if the pick touches the same files.", files(in.Dirty)))
	}
	return nil
}

func (p *Plan) forcePush(ctx context.Context, src repo.Source, in Input) error {
	if in.Branch == "" {
		return fmt.Errorf("HEAD is detached: there is no branch to push")
	}
	var up git.Ref
	var upName string
	for _, r := range in.Refs {
		if r.Kind == git.Branch && r.Short == in.Branch {
			upName = r.Upstream
		}
	}
	for _, r := range in.Refs {
		if r.Kind == git.Remote && r.Short == upName {
			up = r
		}
	}
	if up.Name == "" {
		return fmt.Errorf("%s has no upstream: push it once with git push -u", in.Branch)
	}
	remote, _, _ := strings.Cut(up.Short, "/")
	p.Title = fmt.Sprintf("Force-push %s to %s", in.Branch, up.Short)
	p.Command = "git push --force-with-lease"
	base, err := src.MergeBase(ctx, in.Head, up.Commit)
	if err != nil {
		return err
	}
	// The remote keeps what its other branches reach.
	var keep []string
	for _, r := range in.Refs {
		if r.Kind == git.Remote && r.Name != up.Name && strings.HasPrefix(r.Short, remote+"/") && !strings.HasSuffix(r.Name, "/HEAD") {
			keep = append(keep, r.Commit)
		}
	}
	if p.Lost, err = src.RevList(ctx, repo.Query{Include: []string{up.Commit}, Exclude: append(keep, in.Head)}); err != nil {
		return err
	}
	refs := labels(in.Refs)
	if p.Before, err = graph(ctx, src, []string{in.Head, up.Commit}, base, refs, in.Head); err != nil {
		return err
	}
	p.After = clone(p.Before)
	move(p.After, up.Short, in.Head, false)
	markLost(p.After, p.Lost)
	switch {
	case up.Commit == in.Head:
		p.Noop = true
		p.Summary = []string{fmt.Sprintf("%s already has %s: nothing to push.", up.Short, git.Short(in.Head))}
	case len(p.Lost) == 0:
		p.Summary = []string{fmt.Sprintf("%s only adds commits to %s, so a plain git push does it: no force needed.", in.Branch, up.Short)}
	default:
		p.Summary = []string{
			fmt.Sprintf("%s on %s moves from %s to %s.", strings.TrimPrefix(up.Short, remote+"/"), remote, git.Short(up.Commit), git.Short(in.Head)),
			fmt.Sprintf("%s that only %s has will be gone from it. Anyone who already pulled keeps a copy, and their next pull will try to merge it back.", capital(commits(len(p.Lost))), remote),
			"--force-with-lease refuses if the remote moved since your last fetch, so you cannot erase work you have not seen; plain --force would.",
		}
	}
	return nil
}

// list names up to max items, then how many more.
func list(items []string, max int) string {
	if len(items) <= max {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:max], ", ") + fmt.Sprintf(" and %d more", len(items)-max)
}

func files(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// SortRefs orders refs for display: the current branch, local branches,
// remote-tracking branches, then tags, each by name.
func SortRefs(refs []git.Ref, current string) {
	rank := func(r git.Ref) int {
		switch {
		case r.Kind == git.Branch && r.Short == current:
			return 0
		case r.Kind == git.Branch:
			return 1
		case r.Kind == git.Remote:
			return 2
		case r.Kind == git.Tag:
			return 3
		}
		return 4
	}
	sort.SliceStable(refs, func(i, j int) bool {
		if a, b := rank(refs[i]), rank(refs[j]); a != b {
			return a < b
		}
		return refs[i].Short < refs[j].Short
	})
}

// nameSafe reports whether a ref name can go into a command as it is:
// git would not read it as an option, and it shows as it is.
func nameSafe(name string) bool {
	return name != "" && !strings.HasPrefix(name, "-") && repo.Clean(name) == name
}

// shellArg quotes s for a POSIX shell when it holds anything but letters,
// digits and ._/@+-=,:%. Ref names may contain ; $ ( ) | & ` and quotes,
// and the command is meant to be pasted.
func shellArg(s string) string {
	plain := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._/@+-=,:%", r)) {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (p *Plan) merge(ctx context.Context, src repo.Source, in Input) error {
	t := in.Target
	who := in.where()
	p.Title = fmt.Sprintf("Merge %s into %s", t.Name, who)
	p.Command = "git merge --no-edit " + shellArg(t.Name)
	if in.NoFF {
		p.Command = "git merge --no-ff --no-edit " + shellArg(t.Name)
	}
	if in.Pull {
		p.Title = fmt.Sprintf("Pull %s into %s", t.Name, who)
	}
	base, err := src.MergeBase(ctx, in.Head, t.Commit)
	if err != nil {
		return err
	}
	refs := labels(in.Refs)
	if p.Before, err = graph(ctx, src, []string{in.Head, t.Commit}, base, refs, in.Head); err != nil {
		return err
	}
	switch {
	case base == t.Commit:
		p.Noop = true
		p.After = clone(p.Before)
		p.Summary = []string{fmt.Sprintf("%s already has every commit of %s: git says \"Already up to date\" and changes nothing.", who, t.Name)}
		return nil
	case base == in.Head && !in.NoFF:
		// Fast-forward: the branch moves up to the target; no commit.
		p.After = clone(p.Before)
		move(p.After, in.Branch, t.Commit, true)
		p.Summary = []string{
			fmt.Sprintf("%s is behind %s and has nothing of its own: git fast-forwards, moving %s up to %s. No new commit; nothing is rewritten.", who, t.Name, who, git.Short(t.Commit)),
			"git merge --no-ff would record a merge commit even so, to keep the branch visible in the history.",
		}
		if in.Dirty > 0 {
			p.Warn = append(p.Warn, fmt.Sprintf("Uncommitted changes in %s: git stops if the commits it moves over touch the same files.", files(in.Dirty)))
		}
		return nil
	}
	res, err := src.Merge(ctx, in.Head, t.Commit)
	switch {
	case err != nil:
		p.Warn = append(p.Warn, "This git cannot work out a merge in advance (git merge-tree --write-tree needs 2.38): it may stop with conflicts.")
	case len(res.Conflicts) > 0:
		p.Warn = append(p.Warn, fmt.Sprintf("git would stop with conflicts in %s: both sides changed the same lines. You would edit them (Changes shows each conflict), git add, and commit; or abort with m.",
			list(res.Conflicts, 3)))
	}
	n := Node{Commit: git.Commit{Subject: "Merge " + t.Name + " into " + who, Author: "you"}, New: true}
	n.ID, n.Parents = NewID(1), []string{in.Head, t.Commit}
	p.Created = 1
	p.After = append([]Node{n}, clone(p.Before)...)
	move(p.After, in.Branch, n.ID, true)
	p.Summary = []string{
		fmt.Sprintf("Both %s and %s have commits the other lacks: git makes a merge commit with two parents, %s's last commit and %s's, holding both sides' changes.",
			who, t.Name, who, t.Name),
		"Nothing is rewritten: every commit keeps its id, and " + t.Name + " stays where it is.",
	}
	if in.Pull {
		p.Summary = append(p.Summary, "This is what grove last fetched: git pull fetches first, and merges anything newer too.")
	}
	if in.Dirty > 0 {
		p.Warn = append(p.Warn, fmt.Sprintf("Uncommitted changes in %s: git stops if the merge touches the same files.", files(in.Dirty)))
	}
	return nil
}
