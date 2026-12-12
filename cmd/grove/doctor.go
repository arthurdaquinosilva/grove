package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/format"
)

// slowStatus is how long `git status` may take before doctor explains
// why it can be slow.
const slowStatus = 500 * time.Millisecond

// doctor checks git and the repository at dir, and explains what it
// finds: which git features grove can use, and what makes this repository
// fast or slow to read. It changes nothing.
func doctor(dir string, w io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p := func(label, format string, a ...any) {
		fmt.Fprintf(w, "%-11s%s\n", label, fmt.Sprintf(format, a...))
	}
	fmt.Fprintln(w, "grove doctor: what grove finds, and what it means")
	fmt.Fprintln(w)

	path, err := exec.LookPath("git")
	if err != nil {
		p("git", "✗ not found on PATH: install git 2.%d or newer", git.MinVersion[1])
		return 1
	}
	r := git.Runner{Dir: dir}
	line, err := r.Line(ctx, "version")
	v, ok := git.ParseVersion(line)
	switch {
	case err != nil:
		p("git", "✗ %s does not run: %v", path, err)
		return 1
	case !ok:
		p("git", "? %s says %q, which grove cannot read as a version", path, repo.Clean(line))
	case git.Older(v, git.MinVersion):
		p("git", "✗ %d.%d.%d at %s is too old: grove needs %d.%d or newer", v[0], v[1], v[2], path, git.MinVersion[0], git.MinVersion[1])
		return 1
	default:
		p("git", "%d.%d.%d at %s", v[0], v[1], v[2], path)
	}
	for _, f := range []struct {
		need  [3]int
		have  string
		lacks string
	}{
		{[3]int{2, 41, 0}, "ahead/behind for every branch in one command (%(ahead-behind))",
			"ahead/behind counted one branch at a time, for the first 100 (%(ahead-behind) needs 2.41)"},
		{[3]int{2, 40, 0}, "cherry-pick previews say in advance if a pick conflicts (merge-tree --merge-base)",
			"cherry-pick previews cannot tell in advance if a pick conflicts (needs 2.40)"},
		{[3]int{2, 44, 0}, "looking at a partial clone never fetches from the network (GIT_NO_LAZY_FETCH)",
			"in a partial clone, git may fetch missing objects while grove reads (GIT_NO_LAZY_FETCH needs 2.44)"},
	} {
		if ok && !git.Older(v, f.need) {
			p("", "✓ %s", f.have)
		} else {
			p("", "· %s", f.lacks)
		}
	}
	fmt.Fprintln(w)

	t0 := time.Now()
	src, info, err := repo.Open(dir)
	opened := time.Since(t0)
	switch {
	case errors.Is(err, repo.ErrNotRepo):
		abs, _ := filepath.Abs(dir)
		p("Repository", "✗ %s is not inside a git work tree (a bare repository is not one either)", repo.Clean(abs))
		return 1
	case err != nil:
		p("Repository", "✗ %v", err)
		return 1
	}
	r = git.Runner{Dir: info.Root}
	cfg := func(key string) string { s, _ := r.Line(ctx, "config", "--get", key); return s }

	p("Repository", "%s", repo.Clean(info.Root))
	if gd := repo.Clean(info.GitDir); gd != repo.Clean(filepath.Join(info.Root, ".git")) {
		p("", "git directory %s (a worktree or a separate git dir)", gd)
	}
	switch {
	case info.Head == "":
		p("HEAD", "on %s, which has no commits yet", repo.Clean(info.Branch))
	case info.Branch == "":
		p("HEAD", "detached at %s: new commits belong to no branch until you make one", git.Short(info.Head))
	default:
		p("HEAD", "on %s at %s", repo.Clean(info.Branch), git.Short(info.Head))
	}
	if info.State != "" {
		p("", "a %s is in progress", info.State)
	}

	format_, _ := r.Line(ctx, "rev-parse", "--show-object-format")
	if format_ == "" {
		format_ = "sha1"
	}
	objects := countObjects(ctx, r)
	packed := "none packed"
	if objects["packs"] > 0 {
		packed = fmt.Sprintf("%d in %s (%s)", objects["in-pack"], plural(objects["packs"], "pack", "packs"),
			format.Bytes(uint64(objects["size-pack"])*1024))
	}
	p("Objects", "%s ids; %d loose (%s), %s", format_, objects["count"], format.Bytes(uint64(objects["size"])*1024), packed)
	switch {
	case objects["count"] > 10000:
		p("", "· many loose objects, each its own file, slow every command: git gc, or git maintenance start")
	case objects["packs"] > 50:
		p("", "· %d packs: git searches each one's index for every object it reads; git gc or git maintenance start", objects["packs"])
	}
	graph, _ := r.Line(ctx, "rev-parse", "--git-path", "objects/info/commit-graph")
	chain, _ := r.Line(ctx, "rev-parse", "--git-path", "objects/info/commit-graphs/commit-graph-chain")
	if exists(info.Root, graph) || exists(info.Root, chain) {
		p("", "✓ a commit-graph file: git walks history without opening each commit")
	} else {
		p("", "· no commit-graph file: git commit-graph write --reachable makes the graph and merge-base faster")
	}

	if info.Shallow {
		p("History", "shallow: commits before the cut are missing, so ahead/behind and previews can be wrong near it")
	}
	if remotes := promisors(ctx, r); len(remotes) > 0 {
		var parts []string
		for _, name := range remotes {
			f := cfg("remote." + name + ".partialclonefilter")
			if f == "" {
				f = "no filter recorded"
			}
			parts = append(parts, repo.Clean(name)+" ("+repo.Clean(f)+")")
		}
		if ok && !git.Older(v, [3]int{2, 44, 0}) {
			p("History", "a partial clone from %s: grove treats objects it lacks as missing, never fetches them", strings.Join(parts, ", "))
		} else {
			p("History", "a partial clone from %s: reading an object it lacks makes this git fetch it", strings.Join(parts, ", "))
		}
	}

	out, _ := r.Run(ctx, nil, "ls-files", "-z")
	files := strings.Count(string(out), "\x00")
	subs := 0
	if b, err := os.ReadFile(filepath.Join(info.Root, ".gitmodules")); err == nil {
		subs = strings.Count(string(b), "[submodule ")
	}
	wt, _ := r.Run(ctx, nil, "worktree", "list", "--porcelain")
	trees := strings.Count(string(wt), "worktree ")
	desc := plural(files, "file", "files") + " in the index"
	if subs > 0 {
		desc += ", " + plural(subs, "submodule", "submodules")
	}
	if trees > 1 {
		desc += fmt.Sprintf(", %d worktrees share this repository", trees)
	}
	p("Work tree", "%s", desc)

	t1 := time.Now()
	_, statusErr := src.Status(ctx)
	took := time.Since(t1)
	fsm, uc := cfg("core.fsmonitor"), cfg("core.untrackedCache")
	switch {
	case statusErr != nil:
		p("Status", "✗ git status failed: %v", statusErr)
	default:
		p("Status", "git status took %s", round(took))
	}
	on := func(s string) bool { return s != "" && s != "false" }
	if on(fsm) {
		p("", "✓ core.fsmonitor is on: git asks a file watcher what changed instead of checking every file")
	} else {
		p("", "· core.fsmonitor is off: every status checks the modification time of all %s", plural(files, "file", "files"))
	}
	if on(uc) {
		p("", "✓ core.untrackedCache is on: unchanged directories are not searched again for new files")
	} else {
		p("", "· core.untrackedCache is off: every status searches every directory for new files")
	}
	if took > slowStatus && (!on(fsm) || !on(uc)) {
		p("", "  status is slow here: git config core.fsmonitor true and git config core.untrackedCache true")
		p("", "  usually help most (the Learn view explains why)")
	}

	t2 := time.Now()
	commits, logErr := src.Log(ctx, 3000, repo.Filter{})
	tookLog := time.Since(t2)
	t3 := time.Now()
	refs, refErr := src.Refs(ctx)
	tookRefs := time.Since(t3)
	switch {
	case logErr != nil:
		p("Reading", "✗ git log failed: %v", logErr)
	case refErr != nil:
		p("Reading", "✗ git for-each-ref failed: %v", refErr)
	default:
		p("Reading", "opened in %s, %s in %s, %s in %s", round(opened),
			plural(len(commits), "commit", "commits"), round(tookLog), plural(len(refs), "ref", "refs"), round(tookRefs))
	}
	if logErr != nil || refErr != nil || statusErr != nil {
		return 1
	}
	return 0
}

// countObjects reads `git count-objects -v`: counts, and sizes in KiB.
func countObjects(ctx context.Context, r git.Runner) map[string]int {
	m := map[string]int{}
	out, _ := r.Run(ctx, nil, "count-objects", "-v")
	for _, l := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(l, ": ")
		if n, err := strconv.Atoi(strings.TrimSpace(v)); ok && err == nil {
			m[k] = n
		}
	}
	return m
}

// promisors are the remotes a partial clone may fetch missing objects from.
func promisors(ctx context.Context, r git.Runner) []string {
	out, _ := r.Run(ctx, nil, "config", "--get-regexp", `^remote\..*\.promisor$`)
	var names []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		k, v, ok := strings.Cut(l, " ")
		if ok && v == "true" {
			names = append(names, strings.TrimSuffix(strings.TrimPrefix(k, "remote."), ".promisor"))
		}
	}
	return names
}

// exists reports whether path, relative to root unless absolute, exists.
func exists(root, path string) bool {
	if path == "" {
		return false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	_, err := os.Stat(path)
	return err == nil
}

func round(d time.Duration) time.Duration {
	if d > time.Second {
		return d.Round(10 * time.Millisecond)
	}
	return d.Round(100 * time.Microsecond)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
