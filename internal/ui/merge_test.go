package ui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/plan"
)

// M then m previews a merge: the files it would conflict on, or the
// merge commit it makes; enter runs it.
func TestMergePreview(t *testing.T) {
	s := newSandbox(t)
	s.commit("a.txt", "base\n", "base")
	s.git("checkout", "-q", "-b", "clash")
	s.commit("a.txt", "theirs\n", "theirs")
	s.git("checkout", "-q", "-b", "clean", "main")
	s.commit("b.txt", "new\n", "clean")
	s.git("checkout", "-q", "main")
	s.commit("a.txt", "ours\n", "ours")

	branch := func(m Model, name string) func(Model) bool {
		return func(m Model) bool { return m.selectedRefName() == "refs/heads/"+name }
	}
	m := selectWhere(t, press(s.model(), "3"), branch(Model{}, "clash"))
	m = press(m, "M", "m")
	pv := m.(Model).plan
	if pv == nil || pv.loading || pv.err != nil || pv.p.Op != plan.Merge {
		t.Fatalf("no merge preview: %+v\n%s", pv, view(m))
	}
	// git 2.38 can tell in advance; older ones say they cannot.
	if v, _ := git.ParseVersion(s.git("version")); !git.Older(v, [3]int{2, 38, 0}) && !strings.Contains(strings.Join(pv.p.Warn, " "), "a.txt") {
		t.Errorf("no conflict warning for a.txt: %q", pv.p.Warn)
	}
	m = press(m, "esc")

	m = selectWhere(t, m, branch(Model{}, "clean"))
	m = press(m, "M", "m")
	old := false
	if v, _ := git.ParseVersion(s.git("version")); git.Older(v, [3]int{2, 38, 0}) {
		old = true // it warns that it cannot tell in advance
	}
	if pv = m.(Model).plan; pv == nil || pv.p.Created != 1 || len(pv.p.Warn) != 0 && !old {
		t.Fatalf("clean merge preview: %+v", pv)
	}
	m = press(m, "enter")
	noFailure(t, m)
	if parents := strings.Fields(s.git("log", "-1", "--format=%P")); len(parents) != 2 {
		t.Errorf("no merge commit: parents %v", parents)
	}
}

// p on a branch that diverged from its upstream previews the pull: a merge,
// or a rebase with pull.rebase.
func TestPullPreview(t *testing.T) {
	for _, rebase := range []bool{false, true} {
		s := newSandbox(t)
		s.commit("a.txt", "base\n", "base")
		bare := filepath.Join(t.TempDir(), "r.git")
		if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		if out, err := exec.Command("git", "-C", bare, "symbolic-ref", "HEAD", "refs/heads/main").CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		s.git("remote", "add", "origin", bare)
		s.git("push", "-q", "-u", "origin", "main")
		other := &sandbox{t, filepath.Join(t.TempDir(), "other")}
		if out, err := exec.Command("git", "clone", "-q", bare, other.dir).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		other.commit("theirs.txt", "x\n", "theirs")
		other.git("push", "-q", "origin", "HEAD:main")
		s.commit("ours.txt", "y\n", "ours")
		s.git("fetch", "-q")
		if rebase {
			s.git("config", "pull.rebase", "true")
		}
		m := press(s.model(), "p")
		pv := m.(Model).plan
		want := plan.Merge
		if rebase {
			want = plan.Rebase
		}
		if pv == nil || pv.loading || pv.err != nil || pv.p.Op != want {
			t.Fatalf("rebase %v: preview %+v\n%s", rebase, pv, view(m))
		}
		m = press(m, "enter")
		noFailure(t, m)
		parents := strings.Fields(s.git("log", "-1", "--format=%P"))
		if rebase && (len(parents) != 1 || s.git("log", "-1", "--format=%s") != "ours") || !rebase && len(parents) != 2 {
			t.Errorf("rebase %v: HEAD's parents %v", rebase, parents)
		}
	}
}

// A conflict's base, which git's default markers leave out, is worked out
// from the index and drawn between ours and theirs.
func TestConflictBase(t *testing.T) {
	s := newSandbox(t)
	s.commit("f.txt", "one\nbase line\nthree\n", "base")
	s.git("checkout", "-q", "-b", "theirs")
	s.commit("f.txt", "one\ntheir line\nthree\n", "theirs")
	s.git("checkout", "-q", "main")
	s.commit("f.txt", "one\nour line\nthree\n", "ours")
	if out, err := exec.Command("git", "-C", s.dir, "merge", "theirs").CombinedOutput(); err == nil {
		t.Fatalf("the merge did not conflict: %s", out)
	}
	m := press(s.model(), "2", "enter")
	d := m.(Model).diffs["f.txt"]
	if d == nil || len(d.conflicts) != 1 {
		t.Fatalf("conflicts: %+v", d)
	}
	c := d.conflicts[0]
	if !c.HasBase || !d.baseWorked || strings.Join(c.Base, "|") != "base line" ||
		strings.Join(c.Ours, "|") != "our line" || strings.Join(c.Theirs, "|") != "their line" {
		t.Fatalf("conflict: %+v, worked out %v", c, d.baseWorked)
	}
	v := view(m)
	for _, w := range []string{"base line", "our line", "their line", "git merge-file --diff3"} {
		if !strings.Contains(v, w) {
			t.Errorf("the view lacks %q:\n%s", w, v)
		}
	}
	// The three sides on one row, ours │ base │ theirs.
	row := false
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "our line") && strings.Contains(l, "base line") && strings.Contains(l, "their line") {
			row = true
		}
	}
	if !row {
		t.Errorf("the sides are not in columns:\n%s", v)
	}
	// Keeping theirs resolves it as before.
	m = press(m, "t")
	noFailure(t, m)
	if b := s.git("show", ":f.txt"); b != "one\ntheir line\nthree" {
		t.Errorf("staged after t: %q", b)
	}
}
