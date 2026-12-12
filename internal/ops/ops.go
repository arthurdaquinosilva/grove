// Package ops builds the git commands behind grove's actions that rewrite
// history: squash, fixup, drop, reword, edit, move, amend into an older
// commit. Each becomes one `git rebase -i` whose to-do list grove writes,
// so git does the work, runs the hooks and stops on conflicts as it
// would for anyone. Building a command reads the repository; it changes
// nothing.
package ops

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

// Reader is what ops needs to read: the commits between two points.
type Reader interface {
	RevList(ctx context.Context, q repo.Query) ([]git.Commit, error)
}

// Line is one commit of the branch that a rewrite may touch, newest
// first, as Range returns them.
type Line = git.Commit

// Range is HEAD's history from target to HEAD, oldest first, target
// included, and the base to rebase onto: target's parent, or "" when
// target is a root commit (git rebase --root). It fails when target is
// not in HEAD's history, or when a merge lies in between: a to-do list of
// picks would flatten it.
func Range(ctx context.Context, r Reader, head, target string) (commits []git.Commit, base string, err error) {
	if head == "" {
		return nil, "", errors.New("there are no commits yet")
	}
	tc, err := r.RevList(ctx, repo.Query{Include: []string{target}, Max: 1})
	if err != nil || len(tc) == 0 {
		return nil, "", fmt.Errorf("cannot read %s: %v", git.Short(target), err)
	}
	q := repo.Query{Include: []string{head}}
	if len(tc[0].Parents) > 0 {
		base = tc[0].Parents[0]
		q.Exclude = tc[0].Parents
	}
	cs, err := r.RevList(ctx, q)
	if err != nil {
		return nil, "", err
	}
	found := false
	for _, c := range cs {
		if c.ID == target {
			found = true
		}
	}
	if !found {
		return nil, "", fmt.Errorf("%s is not in the current branch's history: check it out, or rewrite from a commit below HEAD", git.Short(target))
	}
	for _, c := range cs {
		if len(c.Parents) > 1 {
			return nil, "", fmt.Errorf("a merge (%s) lies between %s and HEAD: grove rewrites only a straight line of commits", git.Short(c.ID), git.Short(target))
		}
	}
	// cs is newest first, and with a straight line it is exactly the
	// first-parent chain.
	out := make([]git.Commit, len(cs))
	for i, c := range cs {
		out[len(cs)-1-i] = c
	}
	return out, base, nil
}

// Edit says what to do to commits in a rewrite.
type Edit struct {
	Action map[string]string // commit id → pick (the default), drop, squash, fixup, reword, edit
	Order  []string          // commit ids oldest first, when the order changes; nil keeps it
	After  map[string]string // commit id → an exec line to run after picking it
}

// Todo writes the to-do list for commits (oldest first) with e applied.
func Todo(commits []git.Commit, e Edit) string {
	byID := map[string]git.Commit{}
	order := make([]string, len(commits))
	for i, c := range commits {
		byID[c.ID] = c
		order[i] = c.ID
	}
	if e.Order != nil {
		order = e.Order
	}
	var b strings.Builder
	for _, id := range order {
		a := e.Action[id]
		if a == "" {
			a = "pick"
		}
		// The subject is only a comment to git; keep it to one safe line.
		subj := strings.Map(func(r rune) rune {
			if r < ' ' || r == 0x7f {
				return ' '
			}
			return r
		}, byID[id].Subject)
		fmt.Fprintf(&b, "%s %s %s\n", a, id, subj)
		if x := e.After[id]; x != "" {
			fmt.Fprintf(&b, "exec %s\n", x)
		}
	}
	return b.String()
}

// rebase is `git rebase -i` onto base ("" for --root) with the to-do list
// todo. It stashes and restores uncommitted changes around the rewrite
// (--autostash), keeps empty commits, and ignores rebase.autoSquash, so
// the list runs exactly as written.
func rebase(base, todo, message string) repo.Command {
	args := []string{"rebase", "-i", "--autostash", "--keep-empty", "--no-autosquash"}
	if base == "" {
		args = append(args, "--root")
	} else {
		args = append(args, base)
	}
	return repo.Command{Args: args, Todo: todo, Message: message}
}

// errAtRoot is the answer to squashing or moving the very first commit
// down: there is nothing below it.
var errAtRoot = errors.New("this is the first commit: there is no commit below it")

// below returns the commits from the parent of target to HEAD and the base
// under them, for actions that involve the commit below target.
func below(ctx context.Context, r Reader, head, target string) ([]git.Commit, string, error) {
	cs, _, err := Range(ctx, r, head, target)
	if err != nil {
		return nil, "", err
	}
	if len(cs[0].Parents) == 0 {
		return nil, "", errAtRoot
	}
	return Range(ctx, r, head, cs[0].Parents[0])
}

// Squash melds target into the commit below it, keeping both messages
// (git's own combined message, with its comments stripped): lazygit's
// squash down. fixup keeps only the lower commit's message.
func Squash(ctx context.Context, r Reader, head, target string, fixup bool) (repo.Command, error) {
	cs, base, err := below(ctx, r, head, target)
	if err != nil {
		return repo.Command{}, err
	}
	a := "squash"
	if fixup {
		a = "fixup"
	}
	return rebase(base, Todo(cs, Edit{Action: map[string]string{target: a}}), ""), nil
}

// Drop removes target from the branch.
func Drop(ctx context.Context, r Reader, head, target string) (repo.Command, error) {
	cs, base, err := Range(ctx, r, head, target)
	if err != nil {
		return repo.Command{}, err
	}
	if len(cs) == 1 && base == "" {
		return repo.Command{}, errors.New("this is the branch's only commit: git cannot rebase to nothing (delete the branch instead)")
	}
	return rebase(base, Todo(cs, Edit{Action: map[string]string{target: "drop"}}), ""), nil
}

// EditAt stops the rebase at target, for amending it by hand; git
// rebase --continue goes on.
func EditAt(ctx context.Context, r Reader, head, target string) (repo.Command, error) {
	cs, base, err := Range(ctx, r, head, target)
	if err != nil {
		return repo.Command{}, err
	}
	return rebase(base, Todo(cs, Edit{Action: map[string]string{target: "edit"}}), ""), nil
}

// Reword gives target a new message. HEAD is amended; an older commit is
// reworded by a rebase. With message "", git opens the user's editor, so
// the command must run in the terminal.
func Reword(ctx context.Context, r Reader, head, target, message string) (repo.Command, error) {
	if target == head {
		return repo.Command{Args: []string{"commit", "--amend", "--only", "--allow-empty"}, Message: message}, nil
	}
	cs, base, err := Range(ctx, r, head, target)
	if err != nil {
		return repo.Command{}, err
	}
	return rebase(base, Todo(cs, Edit{Action: map[string]string{target: "reword"}}), message), nil
}

// Move swaps target with the commit above it (up) or below it (down).
func Move(ctx context.Context, r Reader, head, target string, up bool) (repo.Command, error) {
	var cs []git.Commit
	var base string
	var err error
	if up {
		if target == head {
			return repo.Command{}, errors.New("this is the newest commit: there is nothing above it")
		}
		cs, base, err = Range(ctx, r, head, target)
	} else {
		cs, base, err = below(ctx, r, head, target)
	}
	if err != nil {
		return repo.Command{}, err
	}
	order := make([]string, len(cs))
	at := -1
	for i, c := range cs {
		order[i] = c.ID
		if c.ID == target {
			at = i
		}
	}
	other := at + 1
	if !up {
		other = at - 1
	}
	if other < 0 || other >= len(order) {
		return repo.Command{}, errors.New("nothing to swap with")
	}
	order[at], order[other] = order[other], order[at]
	return rebase(base, Todo(cs, Edit{Order: order}), ""), nil
}

// AmendInto folds the staged changes into target: HEAD is amended; for an
// older commit grove makes a fixup! commit and lets git autosquash it.
func AmendInto(ctx context.Context, r Reader, head, target string) ([]repo.Command, error) {
	if target == head {
		return []repo.Command{{Args: []string{"commit", "--amend", "--no-edit", "--allow-empty"}}}, nil
	}
	_, base, err := Range(ctx, r, head, target)
	if err != nil {
		return nil, err
	}
	args := []string{"rebase", "-i", "--autostash", "--keep-empty", "--autosquash"}
	if base == "" {
		args = append(args, "--root")
	} else {
		args = append(args, base)
	}
	return []repo.Command{
		{Args: []string{"commit", "--fixup=" + target}},
		// The sequence editor stays switched off: git's own list, with the
		// fixup moved under target, runs as it is.
		{Args: args},
	}, nil
}

// ResetAuthor makes the current user target's author.
func ResetAuthor(ctx context.Context, r Reader, head, target string) (repo.Command, error) {
	return amendAuthor(ctx, r, head, target, "--reset-author")
}

// SetAuthor makes author ("Name <email>") target's author.
func SetAuthor(ctx context.Context, r Reader, head, target, author string) (repo.Command, error) {
	if strings.ContainsAny(author, "\n\r") || !strings.Contains(author, "<") || !strings.HasSuffix(strings.TrimSpace(author), ">") {
		return repo.Command{}, errors.New(`an author is "Name <email>"`)
	}
	return amendAuthor(ctx, r, head, target, "--author="+strings.TrimSpace(author))
}

// amendAuthor amends target with an author option: HEAD directly, an
// older commit from an exec step after picking it.
func amendAuthor(ctx context.Context, r Reader, head, target, opt string) (repo.Command, error) {
	amend := []string{"commit", "--amend", "--only", "--allow-empty", "--no-edit", opt}
	if target == head {
		return repo.Command{Args: amend}, nil
	}
	cs, base, err := Range(ctx, r, head, target)
	if err != nil {
		return repo.Command{}, err
	}
	quoted := make([]string, len(amend))
	for i, a := range amend {
		quoted[i] = repo.ShellArg(a)
	}
	return rebase(base, Todo(cs, Edit{After: map[string]string{target: "git " + strings.Join(quoted, " ")}}), ""), nil
}

// AddTrailer is message with "key: value" added to its trailers, the
// block of "Key: value" lines that ends it, or as a new block.
func AddTrailer(message, key, value string) string {
	msg := strings.TrimRight(message, "\n")
	line := key + ": " + value
	paras := strings.Split(msg, "\n\n")
	last := paras[len(paras)-1]
	trailers := len(paras) > 1
	for _, l := range strings.Split(last, "\n") {
		k, _, ok := strings.Cut(l, ": ")
		if !ok || k == "" || strings.ContainsAny(k, " \t") {
			trailers = false
		}
		if l == line {
			return msg + "\n" // already there
		}
	}
	if trailers {
		return msg + "\n" + line + "\n"
	}
	return msg + "\n\n" + line + "\n"
}

// Autosquash squashes every fixup! and squash! commit above target into
// the commit it names.
func Autosquash(ctx context.Context, r Reader, head, target string) (repo.Command, error) {
	_, base, err := Range(ctx, r, head, target)
	if err != nil {
		return repo.Command{}, err
	}
	args := []string{"rebase", "-i", "--autostash", "--keep-empty", "--autosquash"}
	if base == "" {
		args = append(args, "--root")
	} else {
		args = append(args, base)
	}
	return repo.Command{Args: args}, nil
}

// RemovePatch takes a patch (a diff from target's parent to target, or
// part of it, in the file patchFile) out of target: after git picks
// target, it applies the patch in reverse and amends. With msgFile set,
// the patch then becomes a commit of its own right after target, with
// the message in msgFile. The files must stay until the rebase ends: it
// may stop on a conflict and go on later.
func RemovePatch(ctx context.Context, r Reader, head, target, patchFile, msgFile string) (repo.Command, error) {
	cs, base, err := Range(ctx, r, head, target)
	if err != nil {
		return repo.Command{}, err
	}
	p := repo.ShellArg(patchFile)
	x := "git apply --reverse --index " + p + " && git commit --amend --no-edit --allow-empty"
	if msgFile != "" {
		x += " && git apply --index " + p + " && git commit --file=" + repo.ShellArg(msgFile)
	}
	return rebase(base, Todo(cs, Edit{After: map[string]string{target: x}}), ""), nil
}

// Step is one commit's line in an interactive rebase that grove plans.
type Step struct {
	ID      string
	Action  string // pick, squash, fixup, drop, edit or reword
	Message string // for reword: the new message
}

// Interactive runs steps as one rebase: lazygit's interactive rebase
// mode. steps, oldest first, are the commits from the oldest one to HEAD,
// each once, in any order. A reword is a pick followed by an amend with
// its message, which goes in a file under gitDir (Command.Files), so that
// several rewords in one rebase each get their own.
func Interactive(ctx context.Context, r Reader, head, gitDir string, steps []Step) (repo.Command, error) {
	if len(steps) == 0 {
		return repo.Command{}, errors.New("no commits to rebase")
	}
	oldest := steps[0].ID
	ids := map[string]bool{}
	for _, s := range steps {
		ids[s.ID] = true
	}
	// The oldest in history, which need not be the first step.
	for _, s := range steps {
		cs, _, err := Range(ctx, r, head, s.ID)
		if err != nil {
			return repo.Command{}, err
		}
		if len(cs) > len(steps) {
			return repo.Command{}, fmt.Errorf("%s is not among the commits being rebased", git.Short(cs[0].ID))
		}
		if len(cs) == len(steps) {
			oldest = s.ID
		}
	}
	cs, base, err := Range(ctx, r, head, oldest)
	if err != nil {
		return repo.Command{}, err
	}
	if len(cs) != len(steps) || len(ids) != len(steps) {
		return repo.Command{}, errors.New("the steps must be the commits from the oldest one to HEAD, each once")
	}
	for _, c := range cs {
		if !ids[c.ID] {
			return repo.Command{}, fmt.Errorf("%s is missing from the steps", git.Short(c.ID))
		}
	}
	e := Edit{Action: map[string]string{}, After: map[string]string{}}
	files := map[string]string{}
	kept := false
	for i, s := range steps {
		e.Order = append(e.Order, s.ID)
		switch s.Action {
		case "", "pick", "edit":
			e.Action[s.ID] = s.Action
		case "squash", "fixup":
			if !kept {
				return repo.Command{}, fmt.Errorf("%s cannot be squashed: no commit before it in the list is kept", git.Short(s.ID))
			}
			e.Action[s.ID] = s.Action
		case "drop":
			e.Action[s.ID] = "drop"
		case "reword":
			if strings.TrimSpace(s.Message) == "" {
				return repo.Command{}, fmt.Errorf("%s has no new message", git.Short(s.ID))
			}
			name := fmt.Sprintf("reword-%d", i)
			files[name] = s.Message
			e.After[s.ID] = "git commit --amend --only --allow-empty --cleanup=strip --file=" + repo.ShellArg(repo.FilePath(gitDir, name))
		default:
			return repo.Command{}, fmt.Errorf("unknown action %q", s.Action)
		}
		kept = kept || s.Action != "drop"
	}
	if !kept && base == "" {
		return repo.Command{}, errors.New("every commit would be dropped, the first one included: git cannot rebase to nothing (delete the branch instead)")
	}
	c := rebase(base, Todo(cs, e), "")
	c.Files = files
	return c, nil
}
