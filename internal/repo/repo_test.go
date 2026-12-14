package repo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/grove/internal/git"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(cmd.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t",
		"GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Open(dir); err != ErrNotRepo {
		t.Fatalf("empty dir: got %v, want ErrNotRepo", err)
	}
	run(t, dir, "init", "-q")
	run(t, dir, "symbolic-ref", "HEAD", "refs/heads/trunk")
	g, info, err := Open(dir)
	if err != nil || info.Branch != "trunk" || info.Head != "" {
		t.Fatalf("before first commit: %+v, %v", info, err)
	}
	// An empty repository has no history, refs or reflog, and no error.
	ctx := context.Background()
	if cs, err := g.Log(ctx, 10, Filter{}); err != nil || len(cs) != 0 {
		t.Errorf("empty log: %v %v", cs, err)
	}
	if rs, err := g.Refs(ctx); err != nil || len(rs) != 0 {
		t.Errorf("empty refs: %v %v", rs, err)
	}
	if rl, err := g.Reflog(ctx, 10); err != nil || len(rl) != 0 {
		t.Errorf("empty reflog: %v %v", rl, err)
	}
	write(t, dir, "a", "a\n")
	if st, err := g.Status(ctx); err != nil || len(st.Files) != 1 || st.Files[0].Kind != git.Untracked {
		t.Errorf("status before first commit: %+v %v", st, err)
	}
	if err := g.Stage(ctx, git.FileStatus{Path: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := g.Unstage(ctx, git.FileStatus{Path: "a"}); err != nil {
		t.Errorf("unstage before the first commit: %v", err)
	}
	run(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
	if _, info, _ = Open(dir); !git.IsID(info.Head) {
		t.Fatalf("after commit: no head in %+v", info)
	}
	run(t, dir, "checkout", "-q", "--detach")
	if _, info, _ = Open(filepath.Join(dir)); info.Branch != "" {
		t.Fatalf("detached: branch %q", info.Branch)
	}
}

// history makes a repository with a merge, a tag, a rename, a branch, a
// commit lost to reset --hard, and a work tree with every kind of change.
func history(t *testing.T) (string, *Git) {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	run(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	write(t, dir, "README.md", "hello\n")
	write(t, dir, "old name.txt", "x\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "first")
	run(t, dir, "tag", "-a", "v1", "-m", "v1")
	run(t, dir, "checkout", "-q", "-b", "side")
	write(t, dir, "side.txt", "side\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "side work")
	run(t, dir, "checkout", "-q", "main")
	run(t, dir, "mv", "old name.txt", "new name.txt")
	run(t, dir, "commit", "-q", "-m", "rename\x1b[31m in red")
	run(t, dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	write(t, dir, "lost.txt", "lost\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "doomed")
	run(t, dir, "reset", "-q", "--hard", "HEAD~1")
	// Work tree: staged, unstaged, untracked, a hostile path.
	write(t, dir, "README.md", "hello\nworld\n")
	run(t, dir, "add", "README.md")
	write(t, dir, "README.md", "hello\nworld\nagain\n")
	write(t, dir, "new\tfile ✓.txt", "n\n")
	g, _, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, g
}

func TestGitSource(t *testing.T) {
	dir, g := history(t)
	ctx := context.Background()
	cs, err := g.Log(ctx, 100, Filter{})
	if err != nil || len(cs) != 4 {
		t.Fatalf("log: %d commits, %v", len(cs), err)
	}
	if len(cs[0].Parents) != 2 || cs[0].Subject != "merge side" {
		t.Errorf("newest should be the merge: %+v", cs[0])
	}
	refs, err := g.Refs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]git.RefKind{}
	for _, r := range refs {
		kinds[r.Short] = r.Kind
		if r.Short == "v1" && (r.Type != "tag" || r.Commit == r.ID) {
			t.Errorf("annotated tag not peeled: %+v", r)
		}
		if r.Short == "side" && (!r.HasAB || r.Ahead != 0 || r.Behind != 2) {
			t.Errorf("side vs HEAD: %+v", r)
		}
	}
	if kinds["main"] != git.Branch || kinds["v1"] != git.Tag {
		t.Errorf("refs: %v", kinds)
	}
	rl, err := g.Reflog(ctx, 0)
	if err != nil || len(rl) < 5 || rl[0].Action != "reset" || rl[1].Subject != "doomed" {
		t.Fatalf("reflog: %+v %v", rl, err)
	}
	lost, err := g.Unreachable(ctx, []string{rl[0].ID, rl[1].ID})
	if err != nil || !lost[rl[1].ID] || lost[rl[0].ID] {
		t.Errorf("unreachable: %v %v", lost, err)
	}
	// The rename commit: diff-tree sees a rename, with blob ids.
	ch, err := g.Changes(ctx, cs[1].Parents[0], cs[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	var renamed bool
	for _, cs2 := range cs {
		if strings.HasPrefix(cs2.Subject, "rename") {
			ch, _ = g.Changes(ctx, cs2.Parents[0], cs2.ID)
			renamed = len(ch) == 1 && ch[0].Status == 'R' && ch[0].OldPath == "old name.txt" && ch[0].Path == "new name.txt"
			if !strings.Contains(cs2.Subject, "\x1b") || strings.Contains(Clean(cs2.Subject), "\x1b") {
				t.Errorf("subject should arrive raw and Clean should strip escapes: %q", cs2.Subject)
			}
		}
	}
	if !renamed {
		t.Errorf("rename not seen: %+v", ch)
	}
	root := cs[len(cs)-1]
	if ch, _ := g.Changes(ctx, "", root.ID); len(ch) != 2 || ch[0].Status != 'A' {
		t.Errorf("root changes: %+v", ch)
	}
	obj, err := g.Object(ctx, cs[0].ID)
	if err != nil || obj.Type != "commit" || !strings.HasPrefix(obj.Body, "tree ") || obj.Size != int64(len(obj.Body)) {
		t.Errorf("object: %+v %v", obj, err)
	}
	tree, err := g.Tree(ctx, strings.Fields(obj.Body)[1])
	if err != nil || len(tree) != 3 || tree[0].Name != "README.md" || tree[0].Size != 6 {
		t.Errorf("tree: %+v %v", tree, err)
	}
	// Status, diffs, hashing, staging by hunk.
	st, err := g.Status(ctx)
	if err != nil || st.Head != "main" || len(st.Files) != 2 {
		t.Fatalf("status: %+v %v", st, err)
	}
	readme, untracked := st.Files[0], st.Files[1]
	if readme.Staged != 'M' || readme.Unstaged != 'M' || untracked.Path != "new\tfile ✓.txt" {
		t.Errorf("status files: %+v", st.Files)
	}
	staged, _ := g.Diff(ctx, readme, true, DiffOptions{})
	unstaged, _ := g.Diff(ctx, readme, false, DiffOptions{})
	if len(staged.Hunks) != 1 || staged.Hunks[0].Added() != 1 || len(unstaged.Hunks) != 1 {
		t.Errorf("diffs: %+v / %+v", staged, unstaged)
	}
	if d, err := g.Diff(ctx, untracked, false, DiffOptions{}); err != nil || len(d.Hunks) != 1 || d.Hunks[0].Added() != 1 {
		t.Errorf("untracked diff: %+v %v", d, err)
	}
	work, _ := g.HashWork(ctx, readme.Path)
	if want := run(t, dir, "hash-object", "README.md"); work != want {
		t.Errorf("hash: %s, want %s", work, want)
	}
	if err := g.ApplyCached(ctx, unstaged.Patch(0), false); err != nil {
		t.Fatalf("stage hunk: %v", err)
	}
	if st, _ = g.Status(ctx); st.Files[0].Unstaged != '.' {
		t.Errorf("after staging the hunk: %+v", st.Files[0])
	}
	staged, _ = g.Diff(ctx, st.Files[0], true, DiffOptions{})
	if err := g.ApplyCached(ctx, staged.Patch(0), true); err != nil {
		t.Fatalf("unstage hunk: %v", err)
	}
	if st, _ = g.Status(ctx); st.Files[0].Staged != '.' {
		t.Errorf("after unstaging the hunk: %+v", st.Files[0])
	}
	if err := g.Stage(ctx, untracked); err != nil {
		t.Fatal(err)
	}
	if st, _ = g.Status(ctx); st.Files[1].Staged != 'A' {
		t.Errorf("after staging the untracked file: %+v", st.Files[1])
	}
	if err := g.CreateBranch(ctx, "rescue", rl[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := g.CreateBranch(ctx, "--bad", rl[1].ID); err == nil {
		t.Error("a branch name starting with - should be refused")
	}
	if lost, _ = g.Unreachable(ctx, []string{rl[1].ID}); lost[rl[1].ID] {
		t.Error("the rescued commit is still unreachable")
	}
	picks, exact, err := g.RebasePicks(ctx, "v1", "main")
	if err != nil || len(picks) != 2 || !exact {
		t.Errorf("rebase picks (no merges): %+v %v", picks, err)
	}
	if mb, err := g.MergeBase(ctx, "side", "main"); err != nil || !git.IsID(mb) {
		t.Errorf("merge-base: %q %v", mb, err)
	}
}

// Stamp changes when a ref moves, and not otherwise.
func TestStamp(t *testing.T) {
	dir, g := history(t)
	a, b := g.Stamp(), g.Stamp()
	if a != b {
		t.Fatal("stamp changed by itself")
	}
	run(t, dir, "branch", "another")
	if g.Stamp() == a {
		t.Error("stamp did not change after a new branch")
	}
}

func TestClean(t *testing.T) {
	if got := Clean("a\x1b[31mb\x07c\u009bd \u00e9\u202eevil\u200b"); got != "a[31mbcd \u00e9evil" {
		t.Errorf("Clean = %q", got)
	}
	if got := Clean("bad\xffbyte"); got != "bad�byte" {
		t.Errorf("Clean = %q", got)
	}
}

// Pick predicts what git cherry-pick would do: apply cleanly, stop in
// conflict, or stop because the change is already there.
func TestPick(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	run(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	write(t, dir, "f.txt", "one\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "base")
	run(t, dir, "checkout", "-q", "-b", "other")
	write(t, dir, "f.txt", "theirs\n")
	run(t, dir, "commit", "-q", "-am", "theirs")
	clash := run(t, dir, "rev-parse", "HEAD")
	write(t, dir, "g.txt", "new\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "clean")
	clean := run(t, dir, "rev-parse", "HEAD")
	run(t, dir, "checkout", "-q", "main")
	write(t, dir, "f.txt", "ours\n")
	write(t, dir, "g.txt", "new\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "ours, and g already")
	g, _, _ := Open(dir)
	ctx := context.Background()
	if v, _ := git.ParseVersion(run(t, dir, "version")); git.Older(v, [3]int{2, 40, 0}) {
		if _, err := g.Pick(ctx, "main", clash); err == nil {
			t.Error("git before 2.40 cannot pick in advance: Pick should say so")
		}
		t.Skip("git merge-tree --merge-base needs 2.40")
	}
	if p, err := g.Pick(ctx, "main", clash); err != nil || len(p.Conflicts) != 1 || p.Conflicts[0] != "f.txt" {
		t.Errorf("conflicting pick: %+v %v", p, err)
	}
	if p, err := g.Pick(ctx, "main", clean); err != nil || !p.Empty {
		t.Errorf("already applied pick: %+v %v", p, err)
	}
	if st, _ := g.Status(ctx); len(st.Files) != 0 {
		t.Errorf("Pick touched the work tree or index: %+v", st.Files)
	}
}

func TestAbbrev(t *testing.T) {
	dir, g := history(t)
	ctx := context.Background()
	head := run(t, dir, "rev-parse", "HEAD")
	run(t, dir, "config", "core.abbrev", "12")
	s, err := g.Abbrev(ctx, head)
	if err != nil || len(s) != 12 || !strings.HasPrefix(head, s) {
		t.Errorf("abbrev with core.abbrev=12: %q %v", s, err)
	}
	if info, _ := g.Info(ctx); info.Abbrev != 12 {
		t.Errorf("info.Abbrev = %d", info.Abbrev)
	}
}

// A huge diff is cut at DiffMax: its last hunk is shown but not applied.
func TestHugeDiffIsCut(t *testing.T) {
	dir, g := history(t)
	var b strings.Builder
	for b.Len() < 3*DiffMax {
		b.WriteString("a line of a generated file that nobody should read whole\n")
	}
	write(t, dir, "huge.txt", b.String())
	ctx := context.Background()
	d, err := g.Diff(ctx, git.FileStatus{Path: "huge.txt", Kind: git.Untracked}, false, DiffOptions{})
	if err != nil || !d.Truncated || len(d.Hunks) != 1 || d.Patch(0) != "" {
		t.Fatalf("huge untracked diff: truncated %v, %d hunks, %v", d.Truncated, len(d.Hunks), err)
	}
	if n := len(d.Hunks[0].Lines); n == 0 || n > DiffMax/40 {
		t.Errorf("%d lines kept", n)
	}
}

// A git older than MinVersion is refused with a message saying so.
func TestOldGitRefused(t *testing.T) {
	v, _ := git.ParseVersion(run(t, t.TempDir(), "version"))
	_, _, err := Open(t.TempDir())
	var old *OldGitError
	if git.Older(v, git.MinVersion) != errors.As(err, &old) {
		t.Errorf("git %v: Open said %v", v, err)
	}
}

// identity makes commits grove runs work without the user's config.
func identity(t *testing.T) {
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t",
		"GIT_COMMITTER_EMAIL": "t@t", "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1"} {
		t.Setenv(k, v)
	}
}

func TestExec(t *testing.T) {
	identity(t)
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	run(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	for _, f := range []string{"a", "b"} {
		write(t, dir, f, f+"\n")
		run(t, dir, "add", f)
		run(t, dir, "commit", "-q", "-m", f)
	}
	g, _, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// A message is given to git's editor; nothing waits on a terminal.
	write(t, dir, "new.txt", "new\n")
	run(t, dir, "add", "new.txt")
	if out, err := g.Exec(ctx, Command{Args: []string{"commit"}, Message: "From grove\n\nwith a body\n"}); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	if got := run(t, dir, "log", "-1", "--format=%B"); got != "From grove\n\nwith a body" {
		t.Errorf("message %q", got)
	}
	// A to-do list replaces git's: drop the newest commit.
	before := run(t, dir, "rev-parse", "HEAD~1")
	todo := "pick " + before + "\n"
	if out, err := g.Exec(ctx, Command{Args: []string{"rebase", "-i", "HEAD~2"}, Todo: todo}); err != nil {
		t.Fatalf("rebase: %v\n%s", err, out)
	}
	if got := run(t, dir, "rev-parse", "HEAD"); got != before {
		t.Errorf("HEAD %s, want %s", got, before)
	}
	// A failure carries git's message.
	_, err = g.Exec(ctx, Command{Args: []string{"checkout", "no-such-branch"}})
	if err == nil || !strings.Contains(err.Error(), "no-such-branch") {
		t.Errorf("checkout of a missing branch: %v", err)
	}
	// No editor opens: a commit without a message fails rather than waits.
	run(t, dir, "commit", "-q", "--allow-empty", "-m", "x")
	if _, err := g.Exec(ctx, Command{Args: []string{"commit", "--amend", "--allow-empty"}}); err != nil {
		t.Errorf("amend keeps the message with the editor switched off: %v", err)
	}
	// Work tree files, but nothing outside it.
	if err := g.WriteFile("w.txt", []byte("w\n")); err != nil {
		t.Fatal(err)
	}
	if b, err := g.ReadFile("w.txt"); err != nil || string(b) != "w\n" {
		t.Errorf("read back %q %v", b, err)
	}
	if _, err := g.ReadFile("../outside"); err == nil {
		t.Error("read outside the work tree")
	}
}

func TestShellArg(t *testing.T) {
	c := Command{Args: []string{"commit", "-m", "it's done", "--", "a b.txt", "HEAD~1", "@{u}"}}
	if got := c.String(); got != `git commit -m 'it'\''s done' -- 'a b.txt' HEAD~1 @{u}` {
		t.Errorf("%s", got)
	}
}

// Staging chosen lines, and unstaging them again, through git apply.
func TestPatchLines(t *testing.T) {
	identity(t)
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, dir, "f.txt", "one\ntwo\nthree\nfour\nfive\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "f")
	write(t, dir, "f.txt", "one\nTWO\nthree\nfour and more\nfive\nsix\n")
	g, _, _ := Open(dir)
	ctx := context.Background()
	f := git.FileStatus{Path: "f.txt", Kind: git.Tracked, Staged: '.', Unstaged: 'M'}
	d, err := g.Diff(ctx, f, false, DiffOptions{})
	if err != nil || len(d.Hunks) != 1 {
		t.Fatalf("%d hunks, %v", len(d.Hunks), err)
	}
	// Stage only "two" → "TWO" (its - and + lines) and the added "six".
	sel := map[int]bool{}
	for j, l := range d.Hunks[0].Lines {
		if l == "-two" || l == "+TWO" || l == "+six" {
			sel[j] = true
		}
	}
	apply := func(patch string, reverse bool) {
		t.Helper()
		args := []string{"apply", "--cached", "--recount", "--whitespace=nowarn"}
		if reverse {
			args = append(args, "--reverse")
		}
		if out, err := g.Exec(ctx, Command{Args: append(args, "-"), Stdin: patch}); err != nil {
			t.Fatalf("%v\n%s\n%s", err, out, patch)
		}
	}
	apply(d.PatchLines(0, sel, false), false)
	if got := run(t, dir, "show", ":f.txt"); got != "one\nTWO\nthree\nfour\nfive\nsix" {
		t.Errorf("index after staging lines:\n%s", got)
	}
	// Now unstage just "six" from the staged diff.
	f.Staged, f.Unstaged = 'M', 'M'
	sd, _ := g.Diff(ctx, f, true, DiffOptions{})
	sel = map[int]bool{}
	for j, l := range sd.Hunks[0].Lines {
		if l == "+six" {
			sel[j] = true
		}
	}
	apply(sd.PatchLines(0, sel, true), true)
	if got := run(t, dir, "show", ":f.txt"); got != "one\nTWO\nthree\nfour\nfive" {
		t.Errorf("index after unstaging a line:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "f.txt")); string(b) != "one\nTWO\nthree\nfour and more\nfive\nsix\n" {
		t.Errorf("the work tree changed: %q", b)
	}
	if d.PatchLines(0, map[int]bool{}, false) != "" {
		t.Error("a patch with no chosen change")
	}
}

// The graph filter is git log's own: by path, with parents rewritten so
// the graph stays connected, and by author, as a plain string in any case.
func TestLogFilter(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	commit := func(file, author, msg string) {
		write(t, dir, file, msg+"\n")
		run(t, dir, "add", file)
		run(t, dir, "-c", "user.name=x", "commit", "-q", "--author", author, "-m", msg)
	}
	commit("a", "Ana <ana@x.io>", "one")
	commit("b", "Ben <ben@x.io>", "two")
	commit("a", "Ben <ben@x.io>", "three")
	commit("dir/c", "Ana <ana@x.io>", "four")
	g, _, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	subjects := func(cs []git.Commit) string {
		var s []string
		for _, c := range cs {
			s = append(s, c.Subject)
		}
		return strings.Join(s, ",")
	}
	cs, err := g.Log(ctx, 0, Filter{Path: "a"})
	if err != nil || subjects(cs) != "three,one" {
		t.Fatalf("path a: %s %v", subjects(cs), err)
	}
	if len(cs[0].Parents) != 1 || cs[0].Parents[0] != cs[1].ID {
		t.Fatalf("parents not rewritten: %v", cs[0].Parents)
	}
	if cs, _ := g.Log(ctx, 0, Filter{Path: "dir"}); subjects(cs) != "four" {
		t.Fatalf("directory: %s", subjects(cs))
	}
	if cs, _ := g.Log(ctx, 0, Filter{Author: "BEN@"}); subjects(cs) != "three,two" {
		t.Fatalf("author: %s", subjects(cs))
	}
	// A regex character is taken literally.
	if cs, _ := g.Log(ctx, 0, Filter{Author: "a.a"}); len(cs) != 0 {
		t.Fatalf("author a.a matched %s", subjects(cs))
	}
	if cs, _ := g.Log(ctx, 0, Filter{Author: "ana", Path: "a"}); subjects(cs) != "one" {
		t.Fatalf("both: %s", subjects(cs))
	}
}

func TestDiffOptions(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, dir, "f", "a\nb\nc\nd\ne\nf\ng\nh\ni\n")
	run(t, dir, "add", "f")
	run(t, dir, "commit", "-q", "-m", "one")
	write(t, dir, "f", "a\nb\nc\nd\nE\nf\ng\nh\ni  \n")
	g, _, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	f := git.FileStatus{Path: "f", Kind: git.Tracked, Staged: '.', Unstaged: 'M'}
	d, _ := g.Diff(ctx, f, false, DiffOptions{})
	if len(d.Hunks) != 1 || d.Hunks[0].Removed() != 2 {
		t.Fatalf("default: %+v", d.Hunks)
	}
	if d, _ := g.Diff(ctx, f, false, DiffOptions{IgnoreSpace: true}); len(d.Hunks) != 1 || d.Hunks[0].Removed() != 1 {
		t.Fatalf("-w: %+v", d.Hunks)
	}
	if d, _ := g.Diff(ctx, f, false, DiffOptions{Context: 1}); len(d.Hunks) != 2 {
		t.Fatalf("-U1: %d hunks", len(d.Hunks))
	}
}

// Merge names the files merging would conflict on, without touching the
// work tree or index; Config reads a value, "" when unset.
func TestMergeAndConfig(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	run(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	write(t, dir, "f.txt", "one\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "base")
	run(t, dir, "checkout", "-q", "-b", "other")
	write(t, dir, "f.txt", "theirs\n")
	write(t, dir, "h.txt", "theirs only\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "theirs")
	run(t, dir, "checkout", "-q", "-b", "side", "main")
	write(t, dir, "g.txt", "side\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "side")
	run(t, dir, "checkout", "-q", "main")
	write(t, dir, "f.txt", "ours\n")
	run(t, dir, "commit", "-q", "-am", "ours")
	run(t, dir, "config", "pull.rebase", "true")
	g, _, _ := Open(dir)
	ctx := context.Background()
	if v, err := g.Config(ctx, "pull.rebase"); err != nil || v != "true" {
		t.Errorf("pull.rebase: %q %v", v, err)
	}
	if v, err := g.Config(ctx, "grove.unset"); err != nil || v != "" {
		t.Errorf("an unset key: %q %v", v, err)
	}
	if v, _ := git.ParseVersion(run(t, dir, "version")); git.Older(v, [3]int{2, 38, 0}) {
		if _, err := g.Merge(ctx, "main", "other"); err == nil {
			t.Error("git before 2.38 cannot merge in advance: Merge should say so")
		}
		t.Skip("git merge-tree --write-tree needs 2.38")
	}
	if p, err := g.Merge(ctx, "main", "other"); err != nil || len(p.Conflicts) != 1 || p.Conflicts[0] != "f.txt" {
		t.Errorf("conflicting merge: %+v %v", p, err)
	}
	if p, err := g.Merge(ctx, "main", "side"); err != nil || len(p.Conflicts) != 0 || p.Empty {
		t.Errorf("clean merge: %+v %v", p, err)
	}
	if st, _ := g.Status(ctx); len(st.Files) != 0 {
		t.Errorf("Merge touched the work tree or index: %+v", st.Files)
	}
}
