package plan

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

// The previews promise to say what git will do. This test holds them to
// it: it makes random repositories, previews an operation, runs the real
// git command, and compares the commits git created and left unreachable
// with what the preview said. Set GROVE_VERIFY=n for more repositories.

type sandbox struct {
	t   *testing.T
	dir string
}

func (s sandbox) git(args ...string) (string, error) { return s.gitEnv(nil, args...) }

// gitEnv is git with more environment variables.
func (s sandbox) gitEnv(env []string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", s.dir}, args...)...)
	cmd.Env = append(cmd.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t",
		"GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_EDITOR=true")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (s sandbox) must(args ...string) string {
	s.t.Helper()
	out, err := s.git(args...)
	if err != nil {
		s.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func (s sandbox) write(name, body string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(body), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// randomRepo builds a history from seed: commits that each add their own
// file (so replays never conflict), branches, merges, tags, and pairs of
// commits making the same change on two branches (which rebase skips).
// It returns the local repository; origin is a bare clone it pushes to.
func randomRepo(t *testing.T, seed int64) (sandbox, sandbox) {
	r := rand.New(rand.NewSource(seed))
	root := t.TempDir()
	origin := sandbox{t, filepath.Join(root, "origin.git")}
	s := sandbox{t, filepath.Join(root, "work")}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s.must("init", "-q")
	s.must("symbolic-ref", "HEAD", "refs/heads/main")
	s.must("commit", "-q", "--allow-empty", "-m", "root")
	branches := []string{"main"}
	n := 0
	commit := func() {
		n++
		s.write(fmt.Sprintf("f%d.txt", n), fmt.Sprintf("commit %d\n", n))
		s.must("add", ".")
		s.must("commit", "-q", "-m", fmt.Sprintf("c%d", n))
	}
	for i := 0; i < 8+r.Intn(14); i++ {
		switch op := r.Intn(10); {
		case op < 5:
			commit()
		case op < 7:
			b := fmt.Sprintf("b%d", i)
			s.must("checkout", "-q", "-b", b)
			branches = append(branches, b)
		case op == 7:
			s.must("checkout", "-q", branches[r.Intn(len(branches))])
		case op == 8 && len(branches) > 1:
			other := branches[r.Intn(len(branches))]
			s.git("merge", "-q", "--no-ff", "-m", "merge "+other, other) // may be "already up to date"
		default:
			// The same change on this branch and another.
			n++
			name, body := fmt.Sprintf("dup%d.txt", n), fmt.Sprintf("same %d\n", n)
			s.write(name, body)
			s.must("add", ".")
			s.must("commit", "-q", "-m", "dup "+name)
			here := s.must("rev-parse", "--abbrev-ref", "HEAD")
			s.must("checkout", "-q", branches[r.Intn(len(branches))])
			if _, err := os.Stat(filepath.Join(s.dir, name)); err != nil {
				s.write(name, body)
				s.must("add", ".")
				s.must("commit", "-q", "-m", "dup again "+name)
			}
			s.must("checkout", "-q", here)
		}
		if r.Intn(6) == 0 {
			s.git("tag", fmt.Sprintf("t%d", i))
		}
	}
	// Publish every branch, then let some move on locally, so upstreams
	// are behind, ahead or diverged.
	s.must("init", "-q", "--bare", origin.dir)
	s.must("remote", "add", "origin", origin.dir)
	s.must("push", "-q", "--all", "-u", "origin")
	for _, b := range branches {
		if r.Intn(2) == 0 {
			s.must("checkout", "-q", b)
			commit()
		}
	}
	s.must("checkout", "-q", branches[r.Intn(len(branches))])
	if r.Intn(3) == 0 { // the remote moved on too
		s.git("reset", "-q", "--hard", "HEAD~1") // fails harmlessly on the root commit
	}
	return s, origin
}

// unreachable is what git itself says no ref or HEAD reaches any more of
// the commits old reached.
func unreachable(s sandbox, old string) []string {
	out := s.must("rev-list", old, "--not", "--all")
	return sortedFields(out)
}

func sortedFields(s string) []string {
	f := strings.Fields(s)
	sort.Strings(f)
	return f
}

func ids(cs []git.Commit) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.ID)
	}
	sort.Strings(out)
	return out
}

func input(t *testing.T, s sandbox, target string) (*repo.Git, Input) {
	t.Helper()
	g, info, err := repo.Open(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := g.Refs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	in := Input{Head: info.Head, Branch: info.Branch, Refs: refs, Git: info.Git}
	if target != "" {
		in.Target = Target{Name: target, Commit: s.must("rev-parse", target+"^{commit}")}
	}
	return g, in
}

func TestPreviewsMatchGit(t *testing.T) {
	if testing.Short() {
		t.Skip("makes many repositories")
	}
	n := 6
	if v, err := strconv.Atoi(os.Getenv("GROVE_VERIFY")); err == nil {
		n = v
	}
	ctx := context.Background()
	checked := map[string]int{}
	// onto stands for a rebase with a marked base: git rebase --onto.
	const onto = Op(-1)
	for seed := int64(1); seed <= int64(n); seed++ {
		for _, op := range []Op{Reset, Rebase, CherryPick, ForcePush, Merge, onto} {
			s, origin := randomRepo(t, seed*10+int64(op)+5)
			if op != onto {
				s, origin = randomRepo(t, seed*10+int64(op))
			}
			r := rand.New(rand.NewSource(seed))
			refs := strings.Fields(s.must("for-each-ref", "--format=%(refname:short)", "refs/heads", "refs/tags", "refs/remotes"))
			target := refs[r.Intn(len(refs))]
			if op == ForcePush {
				target = ""
			}
			g, in := input(t, s, target)
			opName := "rebase --onto"
			if op != onto {
				opName = op.String()
			}
			if op == Merge && r.Intn(2) == 0 {
				in.NoFF = true
				opName = "merge --no-ff"
			}
			if op == onto {
				// The base: a commit of HEAD's history, at random.
				hist := strings.Fields(s.must("rev-list", "HEAD"))
				in.Base = hist[r.Intn(len(hist))]
			}
			name := fmt.Sprintf("seed %d %s %s on %s", seed, opName, target, in.Branch)
			if op == onto {
				name += " above " + git.Short(in.Base)
				op = Rebase
			}
			p, err := Make(ctx, g, op, in)
			if err != nil {
				continue // a preview that refuses (no upstream, no shared history) runs nothing
			}
			old := in.Head
			switch op {
			case Reset:
				s.must("reset", "-q", "--hard", target)
			case Rebase:
				args := []string{"rebase", target}
				if in.Base != "" {
					args = []string{"rebase", "--onto", target, in.Base}
				}
				// A later committer date gives every copy a new id: a copy
				// made within the second of its original would otherwise
				// have the same id, hiding whether git copied it at all.
				if out, err := s.gitEnv([]string{"GIT_COMMITTER_DATE=2090-01-01T00:00:00+0000"}, args...); err != nil {
					s.git("rebase", "--abort")
					t.Fatalf("%s: rebase failed, though replays cannot conflict: %s", name, out)
				}
			case Merge:
				args := []string{"merge", "--no-edit", target}
				if in.NoFF {
					args = []string{"merge", "--no-ff", "--no-edit", target}
				}
				if out, err := s.git(args...); err != nil {
					s.git("merge", "--abort")
					if len(p.Warn) == 0 {
						t.Errorf("%s: git stopped (%s) but the preview did not warn", name, out)
					}
					continue
				}
			case CherryPick:
				if out, err := s.git("cherry-pick", target); err != nil {
					s.git("cherry-pick", "--abort")
					if !p.Noop && len(p.Warn) == 0 {
						t.Errorf("%s: git refused (%s) but the preview did not warn", name, out)
					}
					continue
				}
			case ForcePush:
				up := s.must("rev-parse", "@{upstream}")
				s.must("push", "-q", "--force-with-lease", "origin", in.Branch)
				lost := sortedFields(origin.must("rev-list", up, "--not", "--all"))
				if got := ids(p.Lost); fmt.Sprint(got) != fmt.Sprint(lost) {
					t.Errorf("%s: the remote lost %v, the preview said %v", name, lost, got)
				}
				checked[opName]++
				continue
			}
			checked[opName]++
			head := s.must("rev-parse", "HEAD")
			if want := unreachable(s, old); fmt.Sprint(ids(p.Lost)) != fmt.Sprint(want) {
				t.Errorf("%s: git left %v unreachable, the preview said %v", name, want, ids(p.Lost))
			}
			if p.Noop && head != old {
				t.Errorf("%s: the preview said nothing would change, but HEAD moved", name)
			}
			// New commits: those HEAD reaches that existed nowhere before.
			// A cherry-pick's new commit is HEAD itself; it can even have
			// the original's id, when picking a child of HEAD within the
			// second it was made rebuilds the same bytes.
			created := 0
			switch op {
			case Rebase:
				created = len(strings.Fields(s.must("rev-list", head, "--not", old, in.Target.Commit)))
			case CherryPick:
				created = len(strings.Fields(s.must("rev-list", head, "--not", old)))
			case Merge:
				created = len(strings.Fields(s.must("rev-list", head, "--not", old, in.Target.Commit)))
			}
			if created != p.Created {
				t.Errorf("%s: git created %d commits, the preview said %d", name, created, p.Created)
			}
			// The preview's after graph puts the branch and HEAD on the
			// commit git moved them to (for a new commit, on a new node).
			for _, nd := range p.After {
				if nd.Head && !nd.New && nd.ID != head {
					t.Errorf("%s: after graph has HEAD on %s, git put it on %s", name, git.Short(nd.ID), git.Short(head))
				}
			}
		}
	}
	t.Logf("checked against git: %v", checked)
	for _, op := range []string{"reset --hard", "rebase", "cherry-pick", "force-push", "rebase --onto", "merge", "merge --no-ff"} {
		if checked[op] == 0 {
			t.Errorf("no %s was checked: widen the random repositories", op)
		}
	}
}

// A ref can be named like an option (refs/heads/--output=x) or hold shell
// metacharacters. The preview's command must still be safe to paste, and
// working it out must not pass the name to git either.
func TestHostileRefNames(t *testing.T) {
	s := sandbox{t: t, dir: t.TempDir()}
	s.must("init", "-q")
	s.must("symbolic-ref", "HEAD", "refs/heads/main")
	s.must("commit", "-q", "--allow-empty", "-m", "one")
	s.must("commit", "-q", "--allow-empty", "-m", "two")
	s.must("update-ref", "refs/heads/--output=pwned", "HEAD~1")
	s.must("update-ref", "refs/heads/x;touch${IFS}gotcha", "HEAD~1")
	g, info, err := repo.Open(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	refs, _ := g.Refs(ctx)
	id := s.must("rev-parse", "HEAD~1")
	short := s.must("rev-parse", "--short", id)
	for name, want := range map[string]string{
		"--output=pwned":      "git reset --hard " + short,
		"x;touch${IFS}gotcha": "git reset --hard 'x;touch${IFS}gotcha'",
	} {
		in := Input{Head: info.Head, Branch: info.Branch, Refs: refs, Target: Target{Name: name, Commit: id}}
		p, err := Make(ctx, g, Reset, in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p.Command != want {
			t.Errorf("%s: command %q, want %q", name, p.Command, want)
		}
		for _, f := range []string{"pwned", "gotcha"} {
			if _, err := os.Stat(filepath.Join(s.dir, f)); err == nil {
				t.Errorf("%s: a file %s was written", name, f)
			}
		}
	}
}
