package repo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/arthurdaquinosilva/grove/internal/git"
)

// Git is a Source backed by the git command.
type Git struct {
	r         git.Runner
	gitDir    string
	commonDir string // where refs live: gitDir, or the main one's for a linked worktree

	once  sync.Once
	oldAB bool // this git lacks %(ahead-behind:…)

	version [3]int // git's, zero when `git version` could not be read
}

// OldGitError says the installed git is too old for grove.
type OldGitError struct{ Have, Need [3]int }

func (e *OldGitError) Error() string {
	return fmt.Sprintf("git %d.%d.%d is too old: grove needs %d.%d or newer", e.Have[0], e.Have[1], e.Have[2], e.Need[0], e.Need[1])
}

// Open finds the repository containing dir.
func Open(dir string) (*Git, Info, error) { return OpenTraced(dir, nil) }

// OpenTraced is Open that tells trace about every git command it runs,
// then and later (grove --debug).
func OpenTraced(dir string, trace func(git.Call)) (*Git, Info, error) {
	ctx := context.Background()
	r := git.Runner{Dir: dir, Trace: trace}
	var version [3]int
	if line, err := r.Line(ctx, "version"); err != nil {
		if errors.Is(err, git.ErrNotFound) {
			return nil, Info{}, err
		}
	} else if v, ok := git.ParseVersion(line); ok {
		if git.Older(v, git.MinVersion) {
			return nil, Info{}, &OldGitError{Have: v, Need: git.MinVersion}
		}
		version = v
	}
	out, err := r.Run(ctx, nil, "rev-parse", "--show-toplevel", "--absolute-git-dir", "--git-common-dir")
	if err != nil {
		if errors.Is(err, git.ErrNotFound) {
			return nil, Info{}, err
		}
		return nil, Info{}, ErrNotRepo
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 3 {
		return nil, Info{}, ErrNotRepo // a bare repository, or inside .git
	}
	// --git-common-dir is relative to where git ran unless absolute
	// (--path-format=absolute needs git 2.31).
	common := lines[2]
	if !filepath.IsAbs(common) {
		if abs, err := filepath.Abs(filepath.Join(dir, common)); err == nil {
			common = abs
		}
	}
	g := &Git{r: git.Runner{Dir: lines[0], Trace: trace}, gitDir: lines[1], commonDir: common, version: version}
	info, err := g.Info(ctx)
	return g, info, err
}

// Info implements Source.
func (g *Git) Info(ctx context.Context) (Info, error) {
	root := g.r.Dir
	info := Info{Root: root, GitDir: g.gitDir, Name: Clean(filepath.Base(root)), Git: g.version}
	info.Branch, _ = g.r.Line(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	info.Head, _ = g.r.Line(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if !git.IsID(info.Head) {
		info.Head = ""
	}
	info.State = g.state()
	if s, _ := g.r.Line(ctx, "rev-parse", "--is-shallow-repository"); s == "true" {
		info.Shallow = true
	}
	info.Abbrev = 7
	if info.Head != "" {
		if s, err := g.Abbrev(ctx, info.Head); err == nil {
			info.Abbrev = len(s)
		}
	}
	return info, nil
}

// state names the operation in progress, from the files git leaves in
// .git while one runs.
func (g *Git) state() string {
	for _, s := range []struct{ file, name string }{
		{"rebase-merge", "rebasing"}, {"rebase-apply", "rebasing"}, {"MERGE_HEAD", "merging"},
		{"CHERRY_PICK_HEAD", "cherry-picking"}, {"REVERT_HEAD", "reverting"}, {"BISECT_LOG", "bisecting"},
	} {
		if _, err := os.Stat(filepath.Join(g.gitDir, s.file)); err == nil {
			return s.name
		}
	}
	return ""
}

// Stamp implements Source: the sizes and times of the files git rewrites
// when HEAD, a ref, the reflog or the index changes. It reads no objects,
// so it is cheap even in a huge repository.
func (g *Git) Stamp() string {
	var b strings.Builder
	stat := func(dir string, files ...string) {
		for _, f := range files {
			if fi, err := os.Stat(filepath.Join(dir, f)); err == nil {
				fmt.Fprintf(&b, "%s:%d:%d;", f, fi.Size(), fi.ModTime().UnixNano())
			}
		}
	}
	// This work tree's own files, then the shared ones: in a linked
	// worktree, refs, packed-refs and the stash live in the main .git.
	stat(g.gitDir, "HEAD", "index", "logs/HEAD", "FETCH_HEAD", "ORIG_HEAD", "MERGE_HEAD", "rebase-merge", "rebase-apply",
		"CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG")
	common := g.commonDir
	if common == "" {
		common = g.gitDir
	}
	stat(common, "packed-refs", "logs/refs/stash", "worktrees")
	if common != g.gitDir {
		stat(common, "FETCH_HEAD")
	}
	n := 0
	_ = filepath.WalkDir(filepath.Join(common, "refs"), func(_ string, d fs.DirEntry, err error) error {
		if err != nil || n > 5000 {
			return filepath.SkipDir
		}
		n++
		if fi, err := d.Info(); err == nil && !d.IsDir() {
			fmt.Fprintf(&b, "%d:%d;", fi.Size(), fi.ModTime().UnixNano())
		}
		return nil
	})
	return b.String()
}

// Log implements Source. The stash is left out: its commits are an odd
// shape (the index and work tree as two parents) and not history.
func (g *Git) Log(ctx context.Context, max int, f Filter) ([]git.Commit, error) {
	args := []string{"log", "-z", "--format=" + git.LogFormat, "--topo-order", "--exclude=refs/stash", "--all"}
	if max > 0 {
		args = append(args, fmt.Sprintf("--max-count=%d", max))
	}
	if !f.Empty() {
		// --parents rewrites each commit's parents to the nearest ones
		// shown, so the graph stays connected.
		args = append(args, "--parents")
	}
	if f.Author != "" {
		args = append(args, "--fixed-strings", "--regexp-ignore-case", "--author="+f.Author)
	}
	if f.Text != "" {
		// -S, the pickaxe: commits that change how many times the text
		// appears, so that add or remove it (moving it is not either).
		args = append(args, "-S"+f.Text, "--no-ext-diff", "--no-textconv")
	}
	if f.Path != "" {
		args = append(args, "--", f.Path)
	}
	out, err := g.r.Run(ctx, nil, args...)
	if err != nil {
		if g.empty(ctx) {
			return nil, nil
		}
		return nil, err
	}
	return git.ParseLog(out)
}

// empty reports whether the repository has no commits yet.
func (g *Git) empty(ctx context.Context) bool {
	out, err := g.r.Run(ctx, nil, "rev-list", "-n", "1", "--all")
	return err == nil && len(strings.TrimSpace(string(out))) == 0
}

// Refs implements Source.
func (g *Git) Refs(ctx context.Context) ([]git.Ref, error) {
	format := git.RefFormat
	g.once.Do(func() {
		// ahead-behind needs git 2.41 and a commit at HEAD.
		if _, err := g.r.Run(ctx, nil, "for-each-ref", "--count=1", "--format=%(ahead-behind:HEAD)"); err != nil {
			g.oldAB = true
		}
	})
	if g.oldAB {
		format = git.RefFormatOld
	}
	out, err := g.r.Run(ctx, nil, "for-each-ref", "--format="+format)
	if err != nil && format == git.RefFormat {
		// HEAD may have become unborn since: try once without.
		out, err = g.r.Run(ctx, nil, "for-each-ref", "--format="+git.RefFormatOld)
	}
	if err != nil {
		return nil, err
	}
	refs := git.ParseRefs(out)
	if g.oldAB {
		g.countAB(ctx, refs)
	}
	return refs, nil
}

// abMax is how many branches countAB compares with HEAD one at a time.
const abMax = 100

// countAB fills in ahead and behind for git before 2.41, which lacks
// %(ahead-behind): one rev-list per branch, so only for the first abMax
// branches (tags would be too many).
func (g *Git) countAB(ctx context.Context, refs []git.Ref) {
	n := 0
	for i := range refs {
		r := &refs[i]
		if (r.Kind != git.Branch && r.Kind != git.Remote) || n >= abMax {
			continue
		}
		n++
		line, err := g.r.Line(ctx, "rev-list", "--left-right", "--count", r.Commit+"...HEAD", "--")
		if err != nil {
			return // no HEAD yet
		}
		a, b, ok := strings.Cut(line, "\t")
		ah, err1 := strconv.Atoi(a)
		bh, err2 := strconv.Atoi(b)
		if ok && err1 == nil && err2 == nil {
			r.Ahead, r.Behind, r.HasAB = ah, bh, true
		}
	}
}

// Reflog implements Source.
func (g *Git) Reflog(ctx context.Context, max int) ([]git.ReflogEntry, error) {
	args := []string{"log", "-g", "-z", "--date=unix", "--format=" + git.ReflogFormat}
	if max > 0 {
		args = append(args, fmt.Sprintf("--max-count=%d", max))
	}
	out, err := g.r.Run(ctx, nil, append(args, "HEAD", "--")...)
	if err != nil {
		if g.empty(ctx) {
			return nil, nil
		}
		return nil, err
	}
	return git.ParseReflog(out)
}

// Unreachable implements Source with `git rev-list --stdin --not --all`:
// it walks from ids and stops at commits a ref or HEAD reaches, so it is
// fast however long the history.
func (g *Git) Unreachable(ctx context.Context, ids []string) (map[string]bool, error) {
	want := map[string]bool{}
	var in strings.Builder
	for _, id := range ids {
		if git.IsID(id) && !want[id] {
			want[id] = true
			in.WriteString(id + "\n")
		}
	}
	if len(want) == 0 {
		return map[string]bool{}, nil
	}
	tips, err := g.tips(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range tips {
		in.WriteString("^" + t + "\n")
	}
	out, err := g.r.Run(ctx, []byte(in.String()), "rev-list", "--ignore-missing", "--stdin")
	if err != nil {
		return nil, err
	}
	lost := map[string]bool{}
	for _, l := range strings.Fields(string(out)) {
		if want[l] {
			lost[l] = true
		}
	}
	return lost, nil
}

// tips are the objects every ref and HEAD point at: what --all means.
// They are given to rev-list --stdin as ^<id> lines, because git before
// 2.42 refuses options such as --all and --not in its standard input.
func (g *Git) tips(ctx context.Context) ([]string, error) {
	out, err := g.r.Run(ctx, nil, "for-each-ref", "--format=%(objectname)")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var tips []string
	add := func(id string) {
		if git.IsID(id) && !seen[id] {
			seen[id] = true
			tips = append(tips, id)
		}
	}
	for _, id := range strings.Fields(string(out)) {
		add(id)
	}
	if head, err := g.r.Line(ctx, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		add(head)
	}
	return tips, nil
}

// RevList implements Source.
func (g *Git) RevList(ctx context.Context, q Query) ([]git.Commit, error) {
	var in strings.Builder
	for _, id := range q.Include {
		in.WriteString(id + "\n")
	}
	for _, id := range q.Exclude {
		in.WriteString("^" + id + "\n")
	}
	args := []string{"log", "-z", "--format=" + git.LogFormat, "--topo-order", "--ignore-missing", "--stdin"}
	if q.Max > 0 {
		args = append(args, fmt.Sprintf("--max-count=%d", q.Max))
	}
	out, err := g.r.Run(ctx, []byte(in.String()), args...)
	if err != nil {
		return nil, err
	}
	return git.ParseLog(out)
}

// MergeBase implements Source.
func (g *Git) MergeBase(ctx context.Context, a, b string) (string, error) {
	id, err := g.r.Line(ctx, "merge-base", a, b)
	var ee *git.Error
	if errors.As(err, &ee) {
		var xe *exec.ExitError
		if errors.As(ee.Err, &xe) && xe.ExitCode() == 1 {
			return "", nil // unrelated histories
		}
	}
	return id, err
}

// cherryMax is the most commits on the upstream side RebasePicks compares
// patch-ids with: each needs a diff, which takes long in a big history.
const cherryMax = 2000

// RebasePicks implements Source. It leaves out commits whose change the
// upstream already has, as rebase does, unless the upstream has more than
// cherryMax commits of its own or lacks blobs (a partial clone): then it
// reports exact false.
func (g *Git) RebasePicks(ctx context.Context, upstream, head string) ([]git.Commit, bool, error) {
	args := []string{"log", "-z", "--format=" + git.LogFormat, "--topo-order", "--reverse", "--right-only", "--no-merges"}
	exact := false
	if n, err := g.r.Line(ctx, "rev-list", "--count", head+".."+upstream, "--"); err == nil {
		if c, err := strconv.Atoi(n); err == nil && c <= cherryMax {
			exact = true
		}
	}
	rng := []string{upstream + "..." + head, "--"}
	if exact {
		out, err := g.r.Run(ctx, nil, append(append(append([]string(nil), args...), "--cherry-pick"), rng...)...)
		if err == nil {
			cs, err := git.ParseLog(out)
			return cs, true, err
		}
	}
	out, err := g.r.Run(ctx, nil, append(args, rng...)...)
	if err != nil {
		return nil, false, err
	}
	cs, err := git.ParseLog(out)
	return cs, false, err
}

// PatchIDs implements Source: git log -p piped through git patch-id.
func (g *Git) PatchIDs(ctx context.Context, q Query) (map[string]string, error) {
	var in strings.Builder
	for _, id := range q.Include {
		in.WriteString(id + "\n")
	}
	for _, id := range q.Exclude {
		in.WriteString("^" + id + "\n")
	}
	args := []string{"log", "--no-merges", "--ignore-missing", "--stdin", "-p", "--no-ext-diff", "--no-textconv", "--format=commit %H"}
	if q.Max > 0 {
		args = append(args, fmt.Sprintf("--max-count=%d", q.Max))
	}
	patches, err := g.r.Run(ctx, []byte(in.String()), args...)
	if err != nil {
		return nil, err
	}
	out, err := g.r.Run(ctx, patches, "patch-id", "--stable")
	if err != nil {
		return nil, err
	}
	return git.ParsePatchIDs(out), nil
}

// Pick implements Source with `git merge-tree --merge-base=<commit>^`
// (git 2.40), the three-way merge cherry-pick does, computed in the object
// store alone. It writes the result's tree objects, which gc removes.
func (g *Git) Pick(ctx context.Context, onto, commit string) (Pick, error) {
	out, err := g.r.Run(ctx, nil, "merge-tree", "--write-tree", "-z", "--name-only", "--no-messages",
		"--merge-base="+commit+"^", onto, commit)
	if err != nil && exitCode(err) != 1 { // 1 means conflicts
		return Pick{}, err
	}
	tree, conflicts := git.ParseMergeTree(out)
	if tree == "" {
		return Pick{}, fmt.Errorf("git merge-tree printed no tree")
	}
	if len(conflicts) > 0 {
		return Pick{Conflicts: conflicts}, nil
	}
	ontoTree, err := g.r.Line(ctx, "rev-parse", onto+"^{tree}")
	return Pick{Empty: tree == ontoTree}, err
}

// Abbrev implements Source.
func (g *Git) Abbrev(ctx context.Context, id string) (string, error) {
	s, err := g.r.Line(ctx, "rev-parse", "--short", id+"^{object}")
	if err != nil || len(s) < 4 {
		return "", fmt.Errorf("cannot abbreviate %s: %v", id, err)
	}
	return s, nil
}

// Object implements Source.
func (g *Git) Object(ctx context.Context, id string) (git.Object, error) {
	if !git.IsID(id) {
		return git.Object{}, fmt.Errorf("not an object id: %q", id)
	}
	line, err := g.r.Run(ctx, []byte(id+"\n"), "cat-file", "--batch-check")
	if err != nil {
		return git.Object{}, err
	}
	o, ok := git.ParseBatchCheck(strings.TrimSpace(string(line)))
	if !ok {
		return git.Object{}, fmt.Errorf("object %s not found", git.Short(id))
	}
	if o.Type == "blob" && o.Size > 1<<20 {
		return o, nil // too big to show
	}
	body, err := g.r.Run(ctx, nil, "cat-file", "-p", id)
	o.Body = string(body)
	return o, err
}

// Tree implements Source.
func (g *Git) Tree(ctx context.Context, id string) ([]git.TreeEntry, error) {
	out, err := g.r.Run(ctx, nil, "ls-tree", "-z", "-l", id)
	if err != nil {
		return nil, err
	}
	return git.ParseLsTree(out), nil
}

// Changes implements Source. Rename detection reads blobs, which a
// partial clone may lack; without them the files are listed without it.
func (g *Git) Changes(ctx context.Context, from, to string) ([]git.Change, error) {
	revs := []string{from, to}
	if from == "" {
		revs = []string{"--root", to}
	}
	base := []string{"diff-tree", "-r", "-z", "--no-commit-id"}
	out, err := g.r.Run(ctx, nil, append(append(base, "-M"), revs...)...)
	if err != nil {
		out, err = g.r.Run(ctx, nil, append(append(base, "--no-renames"), revs...)...)
	}
	if err != nil {
		return nil, err
	}
	return git.ParseDiffTree(out), nil
}

// ChangeDiff implements Source.
func (g *Git) ChangeDiff(ctx context.Context, from, to string, ch git.Change, o DiffOptions) (git.FileDiff, error) {
	args := []string{"diff-tree", "-p", "--no-color", "--no-ext-diff", "--no-commit-id", "--src-prefix=a/", "--dst-prefix=b/"}
	args = append(args, o.args()...)
	if ch.OldPath != "" {
		args = append(args, "-M")
	}
	if from == "" {
		args = append(args, "--root", to)
	} else {
		args = append(args, from, to)
	}
	args = append(args, "--", ch.Path)
	if ch.OldPath != "" {
		args = append(args, ch.OldPath)
	}
	out, cut, err := g.r.RunLimit(ctx, DiffMax, args...)
	return parseDiff(out, cut), err
}

// Status implements Source.
func (g *Git) Status(ctx context.Context) (git.Status, error) {
	out, err := g.r.Run(ctx, nil, "status", "--porcelain=v2", "-z", "--branch", "--untracked-files=all")
	if err != nil {
		return git.Status{}, err
	}
	return git.ParseStatus(out), nil
}

var diffArgs = []string{"diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "-M"}

// Diff implements Source.
func (g *Git) Diff(ctx context.Context, f git.FileStatus, staged bool, o DiffOptions) (git.FileDiff, error) {
	base := append(append([]string(nil), diffArgs...), o.args()...)
	if f.Kind == git.Untracked {
		if staged {
			return git.FileDiff{}, nil
		}
		out, cut, err := g.r.RunLimit(ctx, DiffMax, append(base, "--no-index", "--", os.DevNull, f.Path)...)
		if exitCode(err) == 1 { // --no-index exits 1 when the files differ
			err = nil
		}
		return parseDiff(out, cut), err
	}
	args := base
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--", f.Path)
	if staged && f.OldPath != "" {
		args = append(args, f.OldPath)
	}
	out, cut, err := g.r.RunLimit(ctx, DiffMax, args...)
	return parseDiff(out, cut), err
}

// DiffMax is the most of one file's diff grove reads.
const DiffMax = 1 << 20

func parseDiff(out []byte, cut bool) git.FileDiff {
	d := git.ParseDiff(out)
	d.Truncated = cut
	return d
}

func exitCode(err error) int {
	var ee *git.Error
	var xe *exec.ExitError
	if errors.As(err, &ee) && errors.As(ee.Err, &xe) {
		return xe.ExitCode()
	}
	return -1
}

// HashWork implements Source.
func (g *Git) HashWork(ctx context.Context, path string) (string, error) {
	if _, err := os.Lstat(filepath.Join(g.r.Dir, path)); err != nil {
		return "", nil
	}
	id, err := g.r.Line(ctx, "hash-object", "--", path)
	if !git.IsID(id) {
		return "", err
	}
	return id, nil
}

// Stage implements Source.
func (g *Git) Stage(ctx context.Context, f git.FileStatus) error {
	_, err := g.r.Run(ctx, nil, "add", "--all", "--", f.Path)
	return err
}

// Unstage implements Source. Before the first commit there is no HEAD to
// restore from, so the path leaves the index instead.
func (g *Git) Unstage(ctx context.Context, f git.FileStatus) error {
	paths := []string{f.Path}
	if f.OldPath != "" {
		paths = append(paths, f.OldPath)
	}
	if _, err := g.r.Line(ctx, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		_, err := g.r.Run(ctx, nil, append([]string{"rm", "--cached", "-q", "-r", "--"}, paths...)...)
		return err
	}
	_, err := g.r.Run(ctx, nil, append([]string{"restore", "--staged", "--"}, paths...)...)
	return err
}

// ApplyCached implements Source.
func (g *Git) ApplyCached(ctx context.Context, patch string, reverse bool) error {
	args := []string{"apply", "--cached", "--whitespace=nowarn"}
	if reverse {
		args = append(args, "--reverse")
	}
	_, err := g.r.Run(ctx, []byte(patch), append(args, "-")...)
	return err
}

// CreateBranch implements Source.
func (g *Git) CreateBranch(ctx context.Context, name, id string) error {
	if _, err := g.r.Run(ctx, nil, "check-ref-format", "--branch", name); err != nil || strings.HasPrefix(name, "-") {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	_, err := g.r.Run(ctx, nil, "branch", name, id)
	return err
}

// Worktrees implements Source.
func (g *Git) Worktrees(ctx context.Context) ([]git.Worktree, error) {
	out, err := g.r.Run(ctx, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	return git.ParseWorktrees(out), nil
}

// Submodules implements Source: the gitlinks in the index, named and
// located by .gitmodules, with what each has checked out.
func (g *Git) Submodules(ctx context.Context) ([]git.Submodule, error) {
	out, err := g.r.Run(ctx, nil, "ls-files", "-s", "-z")
	if err != nil {
		return nil, err
	}
	links := git.ParseGitlinks(out)
	if len(links) == 0 {
		return nil, nil
	}
	// No .gitmodules, or no submodule in it, makes git config fail.
	cfg, _ := g.r.Run(ctx, nil, "config", "-z", "--file", filepath.Join(g.r.Dir, ".gitmodules"), "--get-regexp", `^submodule\.`)
	names, paths, urls := git.ParseSubmoduleConfig(cfg)
	nameOf := map[string]string{}
	for _, n := range names {
		nameOf[paths[n]] = n
	}
	subs := make([]git.Submodule, 0, len(links))
	for _, l := range links {
		s := git.Submodule{Name: nameOf[l.Path], Path: l.Path, Recorded: l.ID}
		if s.Name == "" {
			s.Name = l.Path
		}
		s.URL = urls[s.Name]
		dir := filepath.Join(g.r.Dir, filepath.FromSlash(l.Path))
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			r := git.Runner{Dir: dir, Trace: g.r.Trace}
			s.Head, _ = r.Line(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
		}
		subs = append(subs, s)
	}
	return subs, nil
}

// Open implements Source: another repository on this machine (a
// worktree, a submodule), read the same way.
func (g *Git) Open(dir string) (Source, Info, error) {
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(g.r.Dir, filepath.FromSlash(dir))
	}
	s, info, err := OpenTraced(dir, g.r.Trace)
	if err != nil {
		return nil, Info{}, err
	}
	return s, info, nil
}

// Blame implements Source.
func (g *Git) Blame(ctx context.Context, path string, ranges [][2]int) ([]string, error) {
	if len(ranges) == 0 {
		return nil, nil
	}
	args := []string{"blame", "--porcelain"}
	for _, r := range ranges {
		args = append(args, fmt.Sprintf("-L%d,+%d", r[0], max(1, r[1])))
	}
	out, err := g.r.Run(ctx, nil, append(args, "HEAD", "--", path)...)
	if err != nil {
		return nil, err
	}
	return git.ParseBlameCommits(out), nil
}

// BlameMax is the most of git blame's output grove reads: enough for a
// file of about 200,000 lines.
const BlameMax = 64 << 20

// BlameFile implements Source.
func (g *Git) BlameFile(ctx context.Context, rev, path string) (git.Blame, error) {
	args := []string{"blame", "--porcelain"}
	if rev != "" {
		args = append(args, rev)
	}
	out, cut, err := g.r.RunLimit(ctx, BlameMax, append(args, "--", path)...)
	if err != nil {
		return git.Blame{}, err
	}
	if cut {
		return git.Blame{}, fmt.Errorf("%s is too big to blame here (git blame printed more than %d MiB)", path, BlameMax>>20)
	}
	return git.ParseBlame(out), nil
}

// LineLog implements Source.
func (g *Git) LineLog(ctx context.Context, rev, path string, n int) ([]git.LineChange, error) {
	if rev == "" {
		rev = "HEAD"
	}
	out, _, err := g.r.RunLimit(ctx, DiffMax, "log", fmt.Sprintf("-L%d,%d:%s", n, n, path), "--no-ext-diff", "--no-textconv",
		"--format="+git.LineLogFormat, rev, "--")
	if err != nil {
		return nil, err
	}
	return git.ParseLineLog(out), nil
}

// Merge implements Source with `git merge-tree --write-tree` (git 2.38),
// the merge git merge would do, computed in the object store alone. It
// writes the result's tree objects, which gc removes.
func (g *Git) Merge(ctx context.Context, ours, theirs string) (Pick, error) {
	out, err := g.r.Run(ctx, nil, "merge-tree", "--write-tree", "-z", "--name-only", "--no-messages", ours, theirs)
	if err != nil && exitCode(err) != 1 { // 1 means conflicts
		return Pick{}, err
	}
	tree, conflicts := git.ParseMergeTree(out)
	if tree == "" {
		return Pick{}, fmt.Errorf("git merge-tree printed no tree")
	}
	if len(conflicts) > 0 {
		return Pick{Conflicts: conflicts}, nil
	}
	oursTree, err := g.r.Line(ctx, "rev-parse", ours+"^{tree}")
	return Pick{Empty: tree == oursTree}, err
}

// Config implements Source.
func (g *Git) Config(ctx context.Context, key string) (string, error) {
	s, err := g.r.Line(ctx, "config", "--get", key)
	if err != nil && exitCode(err) == 1 { // unset
		return "", nil
	}
	return s, err
}

// ConflictBases implements Source: git merge-file --diff3 on the index's
// three versions of path, the base (stage 1), ours (2) and theirs (3), in
// a temporary directory. A side the index lacks (both added the file, say)
// is empty.
func (g *Git) ConflictBases(ctx context.Context, path string) ([]git.Conflict, error) {
	dir, err := os.MkdirTemp("", "grove-merge-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var names []string
	for _, stage := range []string{"2", "1", "3"} {
		b, err := g.r.Run(ctx, nil, "cat-file", "blob", ":"+stage+":"+path)
		if err != nil {
			b = nil // this side does not have the file
		}
		name := filepath.Join(dir, "stage"+stage)
		if err := os.WriteFile(name, b, 0o600); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	// merge-file exits with the number of conflicts; only a negative
	// status (255 and above, or a signal) is a failure.
	out, err := g.r.Run(ctx, nil, append([]string{"merge-file", "-p", "--diff3", "-L", "ours", "-L", "base", "-L", "theirs"}, names...)...)
	if err != nil {
		if c := exitCode(err); c <= 0 || c >= 127 {
			return nil, err
		}
	}
	return git.ParseConflicts(strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")), nil
}
