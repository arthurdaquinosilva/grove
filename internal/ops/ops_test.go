package ops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

type sandbox struct {
	t   *testing.T
	dir string
	g   *repo.Git
}

func (s *sandbox) git(args ...string) string {
	s.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", s.dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (s *sandbox) write(name, body string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(body), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// commit adds a file of its own, so picks never conflict.
func (s *sandbox) commit(name string) string {
	s.write(name+".txt", name+"\n")
	s.git("add", name+".txt")
	s.git("commit", "-q", "-m", name, "-m", "body of "+name)
	return s.git("rev-parse", "HEAD")
}

func (s *sandbox) head() string { return s.git("rev-parse", "HEAD") }

func (s *sandbox) subjects() string { return s.git("log", "--format=%s", "--reverse") }

// exec runs commands as grove would, failing the test on an error.
func (s *sandbox) exec(cs ...repo.Command) {
	s.t.Helper()
	for _, c := range cs {
		if out, err := s.g.Exec(context.Background(), c); err != nil {
			s.t.Fatalf("%s: %v\n%s", c, err, out)
		}
	}
}

// newSandbox makes a repository with commits a, b, c, d on main.
func newSandbox(t *testing.T) (*sandbox, map[string]string) {
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@a", "GIT_COMMITTER_NAME": "a",
		"GIT_COMMITTER_EMAIL": "a@a", "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1"} {
		t.Setenv(k, v)
	}
	s := &sandbox{t: t, dir: t.TempDir()}
	s.git("init", "-q")
	s.git("symbolic-ref", "HEAD", "refs/heads/main")
	ids := map[string]string{}
	for _, n := range []string{"a", "b", "c", "d"} {
		ids[n] = s.commit(n)
	}
	g, _, err := repo.Open(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	s.g = g
	return s, ids
}

func TestSquashAndFixup(t *testing.T) {
	ctx := context.Background()
	s, ids := newSandbox(t)
	tree := s.git("rev-parse", "HEAD^{tree}")
	s.write("dirty.txt", "uncommitted\n") // untracked: left alone
	s.write("a.txt", "edited\n")          // tracked and changed: autostashed and restored
	c, err := Squash(ctx, s.g, s.head(), ids["c"], false)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "a\nb\nd" {
		t.Errorf("after squashing c into b: %q", got)
	}
	if got := s.git("log", "-1", "--skip=1", "--format=%B"); got != "b\n\nbody of b\n\nc\n\nbody of c" {
		t.Errorf("squashed message %q: both messages, comments stripped", got)
	}
	if s.git("rev-parse", "HEAD^{tree}") != tree || s.git("show", ":a.txt") != "a" {
		t.Error("the squash changed the tree or the index")
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, "a.txt")); string(b) != "edited\n" {
		t.Errorf("uncommitted change not restored: %q", b)
	}

	s, ids = newSandbox(t)
	c, err = Squash(ctx, s.g, s.head(), ids["d"], true)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.git("log", "-1", "--format=%B"); got != "c\n\nbody of c" {
		t.Errorf("fixup kept %q", got)
	}
	if _, err := Squash(ctx, s.g, s.head(), ids["a"], false); err == nil {
		t.Error("squashing the root commit down")
	}
	// Squashing the second commit into the root uses --root.
	c, err = Squash(ctx, s.g, s.head(), ids["b"], true)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "a\nc" {
		t.Errorf("after fixing b into the root: %q", got)
	}
}

func TestDropMoveReword(t *testing.T) {
	ctx := context.Background()
	s, ids := newSandbox(t)
	c, err := Drop(ctx, s.g, s.head(), ids["b"])
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "a\nc\nd" {
		t.Errorf("after drop: %q", got)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "b.txt")); err == nil {
		t.Error("b.txt survived the drop")
	}

	s, ids = newSandbox(t)
	c, err = Move(ctx, s.g, s.head(), ids["b"], true)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "a\nc\nb\nd" {
		t.Errorf("after moving b up: %q", got)
	}
	newC := s.git("rev-parse", "HEAD~2")
	c, err = Move(ctx, s.g, s.head(), newC, false)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "c\na\nb\nd" {
		t.Errorf("after moving c down past the root: %q", got)
	}
	if _, err := Move(ctx, s.g, s.head(), s.head(), true); err == nil {
		t.Error("moving HEAD up")
	}

	s, ids = newSandbox(t)
	c, err = Reword(ctx, s.g, s.head(), ids["b"], "B, reworded\n\nwith a new body\n")
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "a\nB, reworded\nc\nd" {
		t.Errorf("after reword: %q", got)
	}
	c, err = Reword(ctx, s.g, s.head(), s.head(), "D\n")
	if err != nil || c.Args[0] != "commit" {
		t.Fatalf("reword HEAD: %v %v", c, err)
	}
	s.write("staged.txt", "s\n")
	s.git("add", "staged.txt")
	s.exec(c)
	if got := s.git("log", "-1", "--format=%s"); got != "D" {
		t.Errorf("HEAD reworded to %q", got)
	}
	if s.git("diff", "--cached", "--name-only") != "staged.txt" {
		t.Error("rewording HEAD committed the staged change too")
	}
}

func TestAmendIntoAndAutosquash(t *testing.T) {
	ctx := context.Background()
	s, ids := newSandbox(t)
	s.write("b.txt", "b, amended\n")
	s.git("add", "b.txt")
	s.write("c.txt", "unstaged change\n")
	cs, err := AmendInto(ctx, s.g, s.head(), ids["b"])
	if err != nil {
		t.Fatal(err)
	}
	s.exec(cs...)
	if got := s.subjects(); got != "a\nb\nc\nd" {
		t.Errorf("after amending into b: %q", got)
	}
	if got := s.git("show", "HEAD~2:b.txt"); got != "b, amended" {
		t.Errorf("b now holds %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, "c.txt")); string(b) != "unstaged change\n" {
		t.Errorf("the unstaged change was lost: %q", b)
	}

	s, ids = newSandbox(t)
	s.write("a.txt", "fix for a\n")
	s.git("commit", "-q", "-a", "--fixup="+ids["a"])
	s.commit("e")
	c, err := Autosquash(ctx, s.g, s.head(), ids["a"])
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "a\nb\nc\nd\ne" {
		t.Errorf("after autosquash: %q", got)
	}
}

func TestEditAndResetAuthor(t *testing.T) {
	ctx := context.Background()
	s, ids := newSandbox(t)
	c, err := EditAt(ctx, s.g, s.head(), ids["b"])
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if s.head() != ids["b"] {
		t.Errorf("stopped at %s, want b", s.head())
	}
	if _, err := os.Stat(filepath.Join(s.dir, ".git", "rebase-merge")); err != nil {
		t.Error("no rebase in progress")
	}
	s.exec(repo.Command{Args: []string{"rebase", "--continue"}})
	if got := s.subjects(); got != "a\nb\nc\nd" {
		t.Errorf("after continuing: %q", got)
	}

	t.Setenv("GIT_AUTHOR_NAME", "someone else")
	t.Setenv("GIT_AUTHOR_EMAIL", "else@x")
	head := s.head()
	c, err = ResetAuthor(ctx, s.g, head, s.git("rev-parse", "HEAD~2"))
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.git("log", "--format=%an", "--reverse"); got != "a\nsomeone else\na\na" {
		t.Errorf("authors %q", got)
	}
}

func TestRangeRefuses(t *testing.T) {
	ctx := context.Background()
	s, ids := newSandbox(t)
	s.git("checkout", "-q", "-b", "side", ids["b"])
	side := s.commit("side")
	s.git("checkout", "-q", "main")
	if _, _, err := Range(ctx, s.g, s.head(), side); err == nil || !strings.Contains(err.Error(), "not in the current branch") {
		t.Errorf("a commit on another branch: %v", err)
	}
	s.git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	if _, _, err := Range(ctx, s.g, s.head(), ids["c"]); err == nil || !strings.Contains(err.Error(), "merge") {
		t.Errorf("across a merge: %v", err)
	}
	// Above the merge is fine.
	s.commit("e")
	if cs, base, err := Range(ctx, s.g, s.head(), s.head()); err != nil || len(cs) != 1 || base == "" {
		t.Errorf("HEAD alone: %v %q %v", cs, base, err)
	}
}

// A subject is only a comment in the to-do list: a newline in it must not
// smuggle in an exec line.
func TestTodoIsOneLinePerCommit(t *testing.T) {
	cs := []git.Commit{{ID: "aaaa", Subject: "x\nexec rm -rf ~"}, {ID: "bbbb", Subject: "fine"}}
	got := Todo(cs, Edit{Action: map[string]string{"bbbb": "drop"}, After: map[string]string{"aaaa": "git log"}})
	want := "pick aaaa x exec rm -rf ~\nexec git log\ndrop bbbb fine\n"
	if got != want {
		t.Errorf("%q\nwant %q", got, want)
	}
}

// patchSandbox has a commit "edit" that changes two far-apart lines of
// big.txt (two hunks), with a commit after it.
func patchSandbox(t *testing.T) (*sandbox, string, git.FileDiff) {
	s, _ := newSandbox(t)
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, "line "+string(rune('a'+i%26)))
	}
	s.write("big.txt", strings.Join(lines, "\n")+"\n")
	s.git("add", "big.txt")
	s.git("commit", "-q", "-m", "big")
	lines[1], lines[27] = "changed near the top", "changed near the end"
	lines = append(lines[:10], append([]string{"inserted"}, lines[10:]...)...)
	s.write("big.txt", strings.Join(lines, "\n")+"\n")
	s.git("commit", "-q", "-am", "edit")
	edit := s.head()
	s.commit("after")
	chs, err := s.g.Changes(context.Background(), edit+"^", edit)
	if err != nil || len(chs) != 1 {
		t.Fatalf("changes: %v %v", chs, err)
	}
	d, err := s.g.ChangeDiff(context.Background(), edit+"^", edit, chs[0], repo.DiffOptions{})
	if err != nil || len(d.Hunks) < 2 {
		t.Fatalf("diff: %d hunks, %v", len(d.Hunks), err)
	}
	return s, edit, d
}

// pick chooses the changed lines of d that contain text.
func pick(d git.FileDiff, text string) map[int]map[int]bool {
	sel := map[int]map[int]bool{}
	for i, h := range d.Hunks {
		for j, l := range h.Lines {
			if (l[0] == '+' || l[0] == '-') && strings.Contains(l, text) {
				if sel[i] == nil {
					sel[i] = map[int]bool{}
				}
				sel[i][j] = true
			}
		}
	}
	return sel
}

func TestRemovePatch(t *testing.T) {
	ctx := context.Background()
	for _, split := range []bool{false, true} {
		s, edit, d := patchSandbox(t)
		// The change near the top: its removal and its addition.
		sel := pick(d, "line c")
		for i, l := range pick(d, "near the top") {
			for j := range l {
				sel[i][j] = true
			}
		}
		patch, err := d.Select(sel, true)
		if err != nil || patch == "" {
			t.Fatalf("select: %q %v", patch, err)
		}
		gitDir := s.git("rev-parse", "--absolute-git-dir")
		msg := ""
		files := map[string]string{"patch": patch}
		if split {
			msg = repo.FilePath(gitDir, "message")
			files["message"] = "the top line\n"
		}
		c, err := RemovePatch(ctx, s.g, s.head(), edit, repo.FilePath(gitDir, "patch"), msg)
		if err != nil {
			t.Fatal(err)
		}
		c.Files = files
		before := s.git("show", "HEAD:big.txt")
		s.exec(c)
		edited := s.git("show", "HEAD~1:big.txt")
		if split {
			edited = s.git("show", "HEAD~2:big.txt")
			if got := s.subjects(); !strings.HasSuffix(got, "big\nedit\nthe top line\nafter") {
				t.Errorf("split: %q", got)
			}
			if s.git("show", "HEAD:big.txt") != before {
				t.Error("splitting changed the end result")
			}
			if s.git("show", "HEAD~1:big.txt") != before {
				t.Error("the new commit does not restore the patch")
			}
		} else if got := s.subjects(); !strings.HasSuffix(got, "big\nedit\nafter") {
			t.Errorf("subjects: %q", got)
		}
		if strings.Contains(edited, "near the top") || !strings.Contains(edited, "near the end") || !strings.Contains(edited, "inserted") {
			t.Errorf("edit after taking the patch out (split %v):\n%s", split, edited)
		}
		if st := s.git("status", "--porcelain"); st != "" {
			t.Errorf("left the work tree changed: %q", st)
		}
	}
}

// Select keeps a hunk's line numbers right when a chosen change above it
// adds lines: git apply must not need to search.
func TestSelectAcrossHunks(t *testing.T) {
	s, edit, d := patchSandbox(t)
	sel := pick(d, "inserted")
	for i, l := range pick(d, "near the end") {
		if sel[i] == nil {
			sel[i] = map[int]bool{}
		}
		for j := range l {
			sel[i][j] = true
		}
	}
	for i, l := range pick(d, "line c") {
		if sel[i] == nil {
			sel[i] = map[int]bool{}
		}
		for j := range l {
			sel[i][j] = true
		}
	}
	// Forward on the parent, and in reverse on the commit itself.
	for _, reverse := range []bool{false, true} {
		patch, err := d.Select(sel, reverse)
		if err != nil {
			t.Fatal(err)
		}
		at, args := edit+"^", []string{"apply", "--check", "-v"}
		if reverse {
			at, args = edit, append(args, "--reverse")
		}
		s.git("checkout", "-q", at)
		p := filepath.Join(t.TempDir(), "p")
		os.WriteFile(p, []byte(patch), 0o644)
		out, err := exec.Command("git", append(append([]string{"-C", s.dir}, args...), p)...).CombinedOutput()
		if err != nil || strings.Contains(string(out), "offset") {
			t.Fatalf("reverse %v: apply --check: %v\n%s\n%s", reverse, err, out, patch)
		}
	}
}

// Any choice of lines makes a patch that applies, forward on the parent
// and in reverse on the commit.
func TestSelectRandomChoices(t *testing.T) {
	s, edit, d := patchSandbox(t)
	var changed [][2]int
	for i, h := range d.Hunks {
		for j, l := range h.Lines {
			if l[0] == '+' || l[0] == '-' {
				changed = append(changed, [2]int{i, j})
			}
		}
	}
	dir := t.TempDir()
	for n := 1; n < 1<<len(changed) && n < 400; n++ {
		sel := map[int]map[int]bool{}
		for k, c := range changed {
			if n&(1<<k) != 0 {
				if sel[c[0]] == nil {
					sel[c[0]] = map[int]bool{}
				}
				sel[c[0]][c[1]] = true
			}
		}
		for _, reverse := range []bool{false, true} {
			patch, err := d.Select(sel, reverse)
			if err != nil || patch == "" {
				t.Fatalf("choice %b: %q %v", n, patch, err)
			}
			p := filepath.Join(dir, "p")
			os.WriteFile(p, []byte(patch), 0o644)
			args := []string{"-C", s.dir, "apply", "--check", "--cached"}
			// --cached checks against a tree read into a scratch index.
			at := edit + "^"
			if reverse {
				at, args = edit, append(args, "--reverse")
			}
			idx := filepath.Join(dir, "index")
			os.Remove(idx)
			env := append(os.Environ(), "GIT_INDEX_FILE="+idx)
			rt := exec.Command("git", "-C", s.dir, "read-tree", at)
			rt.Env = env
			if out, err := rt.CombinedOutput(); err != nil {
				t.Fatalf("read-tree: %v %s", err, out)
			}
			c := exec.Command("git", append(args, p)...)
			c.Env = env
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("choice %b reverse %v: %v\n%s\n%s", n, reverse, err, out, patch)
			}
		}
	}
}

func TestSetAuthor(t *testing.T) {
	ctx := context.Background()
	s, ids := newSandbox(t)
	tree := s.git("rev-parse", "HEAD^{tree}")
	for _, which := range []string{"b", "HEAD"} {
		target := ids[which]
		if which == "HEAD" {
			target = s.head() // after the first rewrite
		}
		c, err := SetAuthor(ctx, s.g, s.head(), target, "Zoë O'Brien <zoe@x.io>")
		if err != nil {
			t.Fatal(err)
		}
		s.exec(c)
	}
	if got := s.git("log", "--format=%an <%ae>|%s"); got != "Zoë O'Brien <zoe@x.io>|d\na <a@a>|c\nZoë O'Brien <zoe@x.io>|b\na <a@a>|a" {
		t.Errorf("authors:\n%s", got)
	}
	if s.git("rev-parse", "HEAD^{tree}") != tree {
		t.Error("the tree changed")
	}
	if _, err := SetAuthor(ctx, s.g, s.head(), ids["a"], "no email"); err == nil {
		t.Error("an author without an email")
	}
}

func TestAddTrailer(t *testing.T) {
	for _, c := range [][2]string{
		{"Subject", "Subject\n\nCo-authored-by: A <a@a>\n"},
		{"Subject\n\nBody text.\n", "Subject\n\nBody text.\n\nCo-authored-by: A <a@a>\n"},
		{"Subject\n\nSigned-off-by: B <b@b>", "Subject\n\nSigned-off-by: B <b@b>\nCo-authored-by: A <a@a>\n"},
		{"Subject\n\nCo-authored-by: A <a@a>\n", "Subject\n\nCo-authored-by: A <a@a>\n"},
		{"Subject\n\nNot a trailer: but prose follows here\nmore prose", "Subject\n\nNot a trailer: but prose follows here\nmore prose\n\nCo-authored-by: A <a@a>\n"},
	} {
		if got := AddTrailer(c[0], "Co-authored-by", "A <a@a>"); got != c[1] {
			t.Errorf("%q:\ngot  %q\nwant %q", c[0], got, c[1])
		}
	}
}

// Several edits in one rebase: a reorder, two rewords with their own
// messages, a fixup into a moved commit, and a drop.
func TestInteractive(t *testing.T) {
	ctx := context.Background()
	s, ids := newSandbox(t)
	gitDir := s.git("rev-parse", "--absolute-git-dir")
	steps := []Step{
		{ID: ids["b"], Action: "reword", Message: "B, reworded\n\nwith a body"},
		{ID: ids["d"], Action: "pick"},
		{ID: ids["c"], Action: "fixup"},
		{ID: ids["a"], Action: "reword", Message: "A, reworded"},
	}
	// a is the oldest in history though not first in the list; b's parent
	// is a, so moving a above b needs the rebase to start below a.
	c, err := Interactive(ctx, s.g, s.head(), gitDir, steps)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "B, reworded\nd\nA, reworded" {
		t.Errorf("subjects: %q", got)
	}
	if got := s.git("log", "-1", "--skip=2", "--format=%B"); got != "B, reworded\n\nwith a body" {
		t.Errorf("b's message: %q", got)
	}
	if got := s.git("show", "--format=", "--name-only", "HEAD~1"); got != "c.txt\nd.txt" {
		t.Errorf("d with c fixed up into it changes %q", got)
	}

	s, ids = newSandbox(t)
	c, err = Interactive(ctx, s.g, s.head(), gitDir, []Step{{ID: ids["c"], Action: "pick"}, {ID: ids["d"], Action: "drop"}})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(c)
	if got := s.subjects(); got != "a\nb\nc" {
		t.Errorf("after dropping d: %q", got)
	}

	for name, bad := range map[string][]Step{
		"squash first":  {{ID: ids["b"], Action: "squash"}, {ID: ids["c"]}},
		"a gap":         {{ID: ids["a"]}, {ID: ids["c"]}},
		"twice":         {{ID: ids["b"]}, {ID: ids["b"]}, {ID: ids["c"]}},
		"no message":    {{ID: ids["c"], Action: "reword"}},
		"unknown":       {{ID: ids["c"], Action: "explode"}},
		"all from root": {{ID: ids["a"], Action: "drop"}, {ID: ids["b"], Action: "drop"}, {ID: ids["c"], Action: "drop"}},
	} {
		if _, err := Interactive(ctx, s.g, s.head(), gitDir, bad); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
