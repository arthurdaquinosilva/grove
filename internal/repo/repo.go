// Package repo is where grove's data comes from: Source reads a
// repository, either a real one through the git command (Git) or the
// made-up Demo behind tests, screenshots and --demo. Reading git is kept
// apart from deciding what to show, which lives in the ui and plan
// packages.
package repo

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"unicode"

	"github.com/arthurdaquinosilva/grove/internal/git"
)

// Info names a repository and where HEAD points.
type Info struct {
	Root    string // the work tree's top directory
	GitDir  string // its .git directory
	Name    string // the root's base name, safe to draw
	Branch  string // the current branch, or "" when HEAD is detached
	Head    string // HEAD's full commit id, or "" before the first commit
	State   string // an operation in progress: "rebasing", "merging"…, or ""
	Shallow bool   // history was cut by a shallow clone
	Abbrev  int    // how many characters git abbreviates ids to here
	Git     [3]int // the git command's version; zero when unknown (the Demo)
}

// ErrNotRepo means dir is not inside a git work tree.
var ErrNotRepo = errors.New("not a git repository")

// Query selects commits for RevList: those reachable from Include but not
// from Exclude, newest first in topological order.
type Query struct {
	Include, Exclude []string
	Max              int // 0 for no limit
}

// DiffOptions change how a diff is drawn: as lazygit's ctrl+w and { }.
type DiffOptions struct {
	IgnoreSpace bool // git diff --ignore-all-space
	Context     int  // lines of context around a change; 0 for git's own (3)
}

// args are o as git diff options.
func (o DiffOptions) args() []string {
	var a []string
	if o.IgnoreSpace {
		a = append(a, "--ignore-all-space")
	}
	if o.Context > 0 {
		a = append(a, fmt.Sprintf("--unified=%d", o.Context))
	}
	return a
}

// Filter narrows the graph to the commits that touched Path or whose
// author name or email contains Author (any case); zero lets all through.
type Filter struct {
	Path, Author string
	Text         string // commits whose change adds or removes it (git log -S)
}

// Empty reports whether f lets every commit through.
func (f Filter) Empty() bool { return f.Path == "" && f.Author == "" && f.Text == "" }

// Pick is the outcome of applying one commit's change on top of another.
type Pick struct {
	Empty     bool     // the change is already there: git would stop with an empty commit
	Conflicts []string // paths git would stop in conflict on
}

// Source reads a repository. Every method may be called from any
// goroutine. Ids are full object ids; paths are relative to the root.
type Source interface {
	Info(ctx context.Context) (Info, error)
	// Stamp changes whenever refs, HEAD, the reflog or the index may have
	// changed: cheap to call often.
	Stamp() string

	// Log lists up to max commits reachable from any ref or HEAD, children
	// before parents; only those f lets through, with their parents
	// rewritten to the nearest ones it lets through, as git log does.
	Log(ctx context.Context, max int, f Filter) ([]git.Commit, error)
	Refs(ctx context.Context) ([]git.Ref, error)
	Reflog(ctx context.Context, max int) ([]git.ReflogEntry, error)
	// Unreachable returns which of ids no ref or HEAD reaches: those only
	// the reflog keeps.
	Unreachable(ctx context.Context, ids []string) (map[string]bool, error)
	RevList(ctx context.Context, q Query) ([]git.Commit, error)
	MergeBase(ctx context.Context, a, b string) (string, error)
	// RebasePicks lists, oldest first, the commits `git rebase upstream`
	// would replay from head: those not in upstream, without merges and
	// without changes upstream already has. exact is false when it could
	// not compare changes (too long a history, or missing blobs) and may
	// list some git would skip.
	RebasePicks(ctx context.Context, upstream, head string) (picks []git.Commit, exact bool, err error)
	// PatchIDs gives the commits q lists, merges left out, their patch-ids
	// (git patch-id --stable): commits making the same change share one.
	// A commit that changes nothing has none.
	PatchIDs(ctx context.Context, q Query) (map[string]string, error)

	// Pick works out what cherry-picking commit onto onto would give,
	// without touching the work tree or index (it may write objects).
	Pick(ctx context.Context, onto, commit string) (Pick, error)
	// Merge works out what merging theirs into ours would give, in the
	// object store alone: the files that would conflict.
	Merge(ctx context.Context, ours, theirs string) (Pick, error)
	// ConflictBases is a conflicted file's conflicts with the merge base's
	// side of each (as merge.conflictStyle=diff3 writes them), worked out
	// from the versions the index holds, without touching the work tree.
	ConflictBases(ctx context.Context, path string) ([]git.Conflict, error)
	// Config is a git config value, "" when unset.
	Config(ctx context.Context, key string) (string, error)

	// Abbrev is the shortest unambiguous abbreviation of id, at least as
	// long as git's usual one here: safe to put in a command.
	Abbrev(ctx context.Context, id string) (string, error)

	Object(ctx context.Context, id string) (git.Object, error)
	Tree(ctx context.Context, id string) ([]git.TreeEntry, error)
	// Changes lists the files that differ between two commits; from "" is
	// the empty tree, for a root commit.
	Changes(ctx context.Context, from, to string) ([]git.Change, error)
	// ChangeDiff is the diff of one change between from and to, as
	// Changes listed it; from "" means to is a root commit.
	ChangeDiff(ctx context.Context, from, to string, ch git.Change, o DiffOptions) (git.FileDiff, error)

	Status(ctx context.Context) (git.Status, error)
	// Diff is a path's staged (HEAD to index) or unstaged (index to work
	// tree) diff; for an untracked path, the whole file as added.
	Diff(ctx context.Context, f git.FileStatus, staged bool, o DiffOptions) (git.FileDiff, error)
	// HashWork is the blob id the work tree's version of path would get if
	// it were added, or "" when there is none.
	HashWork(ctx context.Context, path string) (string, error)
	Stage(ctx context.Context, f git.FileStatus) error
	Unstage(ctx context.Context, f git.FileStatus) error
	// ApplyCached applies a patch to the index alone; reverse undoes it.
	ApplyCached(ctx context.Context, patch string, reverse bool) error
	// CreateBranch makes a new branch at id.
	CreateBranch(ctx context.Context, name, id string) error

	// Stashes lists the stash, newest first: stash@{0} has Index 0.
	Stashes(ctx context.Context) ([]git.ReflogEntry, error)
	// Remotes lists the configured remotes.
	Remotes(ctx context.Context) ([]git.RemoteConfig, error)
	// Worktrees lists the repository's work trees, the main one first.
	Worktrees(ctx context.Context) ([]git.Worktree, error)
	// Submodules lists the submodules the index records.
	Submodules(ctx context.Context) ([]git.Submodule, error)
	// Blame lists the commits that last changed the given lines of path
	// in HEAD: ranges of (first line, count), from 1.
	Blame(ctx context.Context, path string, ranges [][2]int) ([]string, error)
	// BlameFile is every line of path as it is in commit rev, or in the
	// work tree when rev is "", with the commit that last changed it.
	BlameFile(ctx context.Context, rev, path string) (git.Blame, error)
	// LineLog is the history of line n of path as it is in commit rev,
	// newest first: every commit that changed it, and how (git log -L).
	LineLog(ctx context.Context, rev, path string, n int) ([]git.LineChange, error)
	// Open reads another repository: a worktree or a submodule (dir
	// relative to the root, or absolute).
	Open(dir string) (Source, Info, error)
	// Editor is the editor git would open: GIT_EDITOR, core.editor,
	// VISUAL, EDITOR, then vi.
	Editor(ctx context.Context) (string, error)
	// Ignore adds pattern to .gitignore, or with local to
	// .git/info/exclude, which is not shared.
	Ignore(ctx context.Context, pattern string, local bool) error

	// Exec runs a command that changes the repository and returns what it
	// printed (standard output and error together).
	Exec(ctx context.Context, c Command) (string, error)
	// Terminal is c as a process to run with the terminal handed to it,
	// for an editor or a password; cleanup removes its temporary files.
	Terminal(c Command) (cmd *exec.Cmd, cleanup func(), err error)
	// Read returns a file of the work tree (conflict resolution, editing).
	ReadFile(path string) ([]byte, error)
	// WriteFile replaces a file of the work tree.
	WriteFile(path string, data []byte) error
}

// Clean makes text from a repository (paths, commit messages, author
// names) safe to draw: it drops control characters, so the text cannot
// move the cursor or recolour the screen, and the invisible characters
// that reorder or hide text (bidirectional overrides, zero-width
// characters). Bytes that are not UTF-8 become U+FFFD.
func Clean(s string) string {
	clean := true
	for _, r := range s {
		if drop(r) || r == unicode.ReplacementChar {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	return strings.Map(func(r rune) rune {
		if drop(r) {
			return -1
		}
		return r
	}, s)
}

func drop(r rune) bool {
	switch {
	case r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0:
		return true
	case r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0xfeff, r == 0x061c:
		return true
	}
	return false
}

var (
	_ Source = (*Git)(nil)
	_ Source = (*Demo)(nil)
)
