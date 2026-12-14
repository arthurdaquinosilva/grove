package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/grove/internal/git"
)

// Command is a git command that changes the repository. grove shows it,
// logs it and runs it exactly as given.
type Command struct {
	Args  []string
	Stdin string
	// Todo, when set, is the interactive rebase's to-do list: git's own
	// list is replaced by it (GIT_SEQUENCE_EDITOR copies it over).
	Todo string
	// Message, when set, answers every commit message git asks for during
	// the command (GIT_EDITOR copies it over): a reword, a squash.
	Message string
	// Env adds variables, such as GIT_COMMITTER_DATE.
	Env []string
	// Files are written to <git dir>/grove/<name> before the command
	// runs, and kept: a patch, a message, that the exec steps of a rebase
	// read, maybe after it stopped and went on. FilePath says where.
	Files map[string]string
}

// FilePath is where Command.Files puts name for the repository whose git
// directory is gitDir.
func FilePath(gitDir, name string) string { return filepath.Join(gitDir, "grove", name) }

// String is the command as a person would type it, without the to-do
// list or message grove supplies.
func (c Command) String() string {
	var b strings.Builder
	b.WriteString("git")
	for _, a := range c.Args {
		b.WriteString(" " + ShellArg(a))
	}
	return b.String()
}

// ShellArg quotes s for a POSIX shell unless it is only letters, digits
// and ._/@+-=,:%^~{}.
func ShellArg(s string) string {
	plain := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._/@+-=,:%^~{}", r)) {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ErrDemo is what the demo repository answers to any change: it is made
// up, so nothing runs.
var ErrDemo = errors.New("the demo repository is made up: nothing runs")

// execTimeout bounds a command that changes the repository. A push or
// fetch over a slow link can take a while; hooks too.
const execTimeout = 10 * time.Minute

// Exec implements Source. Unlike reading, it lets git fetch objects a
// partial clone lacks (a checkout needs them) and takes locks as usual.
// It never waits on a terminal: git runs in its own session, without a
// controlling terminal, so neither git nor ssh can ask for a password
// (GIT_TERMINAL_PROMPT=0), and editors are switched off unless the
// command supplies the text. A command that needs the terminal runs
// through Terminal instead.
func (g *Git) Exec(ctx context.Context, c Command) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, execTimeout)
	defer cancel()
	cmd, cleanup, err := g.command(ctx, c)
	if err != nil {
		return "", err
	}
	defer cleanup()
	detach(cmd)
	cmd.Stdin = strings.NewReader(c.Stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	start := time.Now()
	err = cmd.Run()
	if g.r.Trace != nil {
		g.r.Trace(git.Call{Args: c.Args, Took: time.Since(start), Bytes: out.Len(), Err: err})
	}
	if errors.Is(err, exec.ErrNotFound) {
		return "", git.ErrNotFound
	}
	if err != nil {
		return out.String(), &git.Error{Args: c.Args, Stderr: out.String(), Err: err}
	}
	return out.String(), nil
}

// Terminal implements Source: the command to run with the terminal
// handed over, for an editor, a password or a hook that asks something.
// The caller runs it, then calls the returned cleanup.
func (g *Git) Terminal(c Command) (*exec.Cmd, func(), error) {
	cmd, cleanup, err := g.command(context.Background(), c)
	if err != nil {
		return nil, nil, err
	}
	// The user's own editor and prompts: undo what command switched off.
	env := cmd.Env[:0:0]
	for _, e := range cmd.Env {
		if c.Message == "" && strings.HasPrefix(e, "GIT_EDITOR=") || strings.HasPrefix(e, "GIT_TERMINAL_PROMPT=") {
			continue
		}
		env = append(env, e)
	}
	cmd.Env = env
	return cmd, cleanup, nil
}

// command builds the git command for c, writing its to-do list and
// message to temporary files that cleanup removes.
func (g *Git) command(ctx context.Context, c Command) (*exec.Cmd, func(), error) {
	args := append([]string{"-C", g.r.Dir, "-c", "color.ui=never"}, c.Args...)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true")
	cmd.Env = append(cmd.Env, c.Env...)
	if len(c.Files) > 0 {
		if err := os.MkdirAll(filepath.Join(g.gitDir, "grove"), 0o700); err != nil {
			return nil, nil, err
		}
		for name, body := range c.Files {
			if name != filepath.Base(name) || name == "." || name == ".." {
				return nil, nil, fmt.Errorf("bad file name %q", name)
			}
			if err := os.WriteFile(FilePath(g.gitDir, name), []byte(body), 0o600); err != nil {
				return nil, nil, err
			}
		}
	}
	var dir string
	cleanup := func() {
		if dir != "" {
			os.RemoveAll(dir)
		}
	}
	if c.Todo != "" || c.Message != "" {
		var err error
		if dir, err = os.MkdirTemp("", "grove-"); err != nil {
			return nil, nil, err
		}
		write := func(name, body string) (string, error) {
			p := filepath.Join(dir, name)
			return p, os.WriteFile(p, []byte(body), 0o600)
		}
		if c.Todo != "" {
			p, err := write("todo", c.Todo)
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			// git runs the editor through the shell with the file to edit
			// as its argument: cp puts grove's list in its place.
			cmd.Env = append(cmd.Env, "GIT_SEQUENCE_EDITOR=cp "+ShellArg(p))
		}
		if c.Message != "" {
			p, err := write("message", c.Message)
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			cmd.Env = append(cmd.Env, "GIT_EDITOR=cp "+ShellArg(p))
		}
	}
	return cmd, cleanup, nil
}

// ReadFile implements Source.
func (g *Git) ReadFile(path string) ([]byte, error) {
	p, err := g.inTree(path)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// WriteFile implements Source, keeping the file's mode.
func (g *Git) WriteFile(path string, data []byte) error {
	p, err := g.inTree(path)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	return os.WriteFile(p, data, mode)
}

// inTree is path, relative to the work tree, as an absolute path; it
// refuses one that leaves the work tree.
func (g *Git) inTree(path string) (string, error) {
	p := filepath.Join(g.r.Dir, path)
	rel, err := filepath.Rel(g.r.Dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(path) {
		return "", errors.New("path outside the work tree: " + path)
	}
	return p, nil
}

// Exec implements Source: nothing runs in the demo.
//
// The demo stages and unstages files and hunks and creates branches, so
// those can be tried in --demo; anything else returns ErrDemo.
func (d *Demo) Exec(ctx context.Context, c Command) (string, error) {
	a := c.Args
	pathsAfter := func(n int) []string {
		if len(a) > n && a[n] == "--" {
			return a[n+1:]
		}
		return nil
	}
	file := func(ps []string) (git.FileStatus, bool) {
		if len(ps) == 0 {
			return git.FileStatus{}, false
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if df := d.file(ps[0]); df != nil {
			return df.st, true
		}
		return git.FileStatus{}, false
	}
	switch {
	case len(a) > 2 && a[0] == "add" && a[1] == "--all":
		if f, ok := file(pathsAfter(2)); ok {
			return "", d.Stage(ctx, f)
		}
	case len(a) > 2 && a[0] == "restore" && a[1] == "--staged":
		if f, ok := file(pathsAfter(2)); ok {
			return "", d.Unstage(ctx, f)
		}
	case len(a) > 1 && a[0] == "apply" && a[1] == "--cached" && a[len(a)-1] == "-":
		reverse := false
		for _, x := range a {
			reverse = reverse || x == "--reverse"
		}
		if d.ApplyCached(ctx, c.Stdin, reverse) == nil {
			return "", nil
		}
	case len(a) == 3 && a[0] == "branch" && !strings.HasPrefix(a[1], "-"):
		return "", d.CreateBranch(ctx, a[1], a[2])
	}
	return "", ErrDemo
}

// Terminal implements Source.
func (d *Demo) Terminal(Command) (*exec.Cmd, func(), error) { return nil, nil, ErrDemo }

// ReadFile implements Source.
func (d *Demo) ReadFile(string) ([]byte, error) { return nil, ErrDemo }

// WriteFile implements Source.
func (d *Demo) WriteFile(string, []byte) error { return ErrDemo }

// Stashes implements Source.
func (g *Git) Stashes(ctx context.Context) ([]git.ReflogEntry, error) {
	if _, err := g.r.Line(ctx, "rev-parse", "--verify", "--quiet", "refs/stash"); err != nil {
		return nil, nil // no stash
	}
	out, err := g.r.Run(ctx, nil, "log", "-g", "-z", "--date=unix", "--format="+git.ReflogFormat, "refs/stash", "--")
	if err != nil {
		return nil, err
	}
	return git.ParseReflog(out)
}

// Remotes implements Source.
func (g *Git) Remotes(ctx context.Context) ([]git.RemoteConfig, error) {
	out, err := g.r.Run(ctx, nil, "config", "-z", "--get-regexp", `^remote\..*\.(url|pushurl)$`)
	if err != nil && exitCode(err) != 1 { // 1: no remotes
		return nil, err
	}
	return git.ParseRemotes(out), nil
}

// Ignore implements Source.
func (g *Git) Ignore(ctx context.Context, pattern string, local bool) error {
	path := filepath.Join(g.r.Dir, ".gitignore")
	if local {
		p, err := g.r.Line(ctx, "rev-parse", "--git-path", "info/exclude")
		if err != nil {
			return err
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(g.r.Dir, p)
		}
		path = p
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
	}
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	text := string(old)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return os.WriteFile(path, []byte(text+pattern+"\n"), 0o644)
}

// Stashes implements Source.
func (d *Demo) Stashes(context.Context) ([]git.ReflogEntry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]git.ReflogEntry(nil), d.stashes...), nil
}

// Remotes implements Source.
func (d *Demo) Remotes(context.Context) ([]git.RemoteConfig, error) {
	return []git.RemoteConfig{{Name: "origin", FetchURL: "git@github.com:lantern-dev/lantern.git", PushURL: "git@github.com:lantern-dev/lantern.git"}}, nil
}

// Ignore implements Source.
func (d *Demo) Ignore(context.Context, string, bool) error { return ErrDemo }

// Editor implements Source.
func (g *Git) Editor(ctx context.Context) (string, error) {
	return g.r.Line(ctx, "var", "GIT_EDITOR")
}

// Editor implements Source.
func (d *Demo) Editor(context.Context) (string, error) { return "", ErrDemo }

// Worktrees implements Source: the main work tree, and a second one
// where the README typo fix was made.
func (d *Demo) Worktrees(context.Context) ([]git.Worktree, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return []git.Worktree{
		{Path: "/home/ana/src/lantern", Head: d.refs["refs/heads/"+d.head], Branch: d.head},
		{Path: "/home/ana/src/lantern-typo", Head: d.refs["refs/heads/fix/readme-typo"], Branch: "fix/readme-typo"},
	}, nil
}

// Submodules implements Source: the protocol definitions, shared with
// the other lantern services, one commit behind what is checked out.
func (d *Demo) Submodules(context.Context) ([]git.Submodule, error) {
	return []git.Submodule{{Name: "proto", Path: "proto", URL: "git@github.com:lantern-dev/proto.git",
		Recorded: fakeID("proto", "v3"), Head: fakeID("proto", "v4")}}, nil
}

// Open implements Source: the demo has nothing else to open.
func (d *Demo) Open(string) (Source, Info, error) { return nil, Info{}, ErrDemo }

// Blame implements Source: the newest commit that touched path.
func (d *Demo) Blame(_ context.Context, path string, ranges [][2]int) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	head := d.reach([]string{d.refs["refs/heads/"+d.head]})
	for _, c := range d.commits {
		if !head[c.ID] {
			continue
		}
		for _, ch := range c.changes {
			if ch.Path == path {
				return []string{c.ID}, nil
			}
		}
	}
	return nil, nil
}

// touching lists the commits rev reaches that changed path, newest first,
// with each one's change to it.
func (d *Demo) touching(rev, path string) ([]*demoCommit, []git.Change) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if rev == "" {
		rev = d.refs["refs/heads/"+d.head]
	}
	seen := d.reach([]string{rev})
	var cs []*demoCommit
	var chs []git.Change
	for _, c := range d.commits {
		if !seen[c.ID] {
			continue
		}
		for _, ch := range c.changes {
			if ch.Path == path {
				cs, chs = append(cs, c), append(chs, ch)
				break
			}
		}
	}
	return cs, chs
}

// BlameFile implements Source: the demo keeps no file contents, so the
// file is the lines its made-up diffs added, each from its commit.
func (d *Demo) BlameFile(_ context.Context, rev, path string) (git.Blame, error) {
	cs, chs := d.touching(rev, path)
	b := git.Blame{Commits: map[string]*git.BlameCommit{}}
	for i := len(cs) - 1; i >= 0; i-- {
		c := cs[i]
		bc := &git.BlameCommit{ID: c.ID, Author: c.Author, Email: c.Email, Time: c.Time, Summary: c.Subject, Path: path}
		if i+1 < len(cs) {
			bc.Previous, bc.PrevPath = cs[i+1].ID, path
		}
		b.Commits[c.ID] = bc
		n := 0
		for _, h := range git.ParseDiff([]byte(demoDiff(chs[i], c.Subject))).Hunks {
			for _, l := range h.Lines {
				if strings.HasPrefix(l, "+") {
					n++
					b.Lines = append(b.Lines, git.BlameLine{Commit: c.ID, Line: len(b.Lines) + 1, OrigLine: n, Text: l[1:]})
				}
			}
		}
	}
	if len(b.Lines) == 0 {
		return b, fmt.Errorf("%s is not in this commit", path)
	}
	return b, nil
}

// LineLog implements Source: every commit that changed path.
func (d *Demo) LineLog(_ context.Context, rev, path string, _ int) ([]git.LineChange, error) {
	cs, chs := d.touching(rev, path)
	out := make([]git.LineChange, len(cs))
	for i, c := range cs {
		out[i] = git.LineChange{Commit: c.Commit, Diff: git.ParseDiff([]byte(demoDiff(chs[i], c.Subject)))}
	}
	return out, nil
}
