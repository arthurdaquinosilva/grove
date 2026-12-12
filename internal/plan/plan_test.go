package plan

import (
	"context"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

func demoInput(t *testing.T, target string) (*repo.Demo, Input) {
	t.Helper()
	d := repo.NewDemo()
	ctx := context.Background()
	info, _ := d.Info(ctx)
	refs, _ := d.Refs(ctx)
	in := Input{Head: info.Head, Branch: info.Branch, Refs: refs}
	for _, r := range refs {
		if r.Short == target {
			in.Target = Target{Name: r.Short, Commit: r.Commit}
		}
	}
	if target != "" && in.Target.Commit == "" {
		t.Fatalf("no ref %q", target)
	}
	return d, in
}

func subjects(cs []git.Commit) string {
	var s []string
	for _, c := range cs {
		s = append(s, c.Subject)
	}
	return strings.Join(s, " | ")
}

func TestReset(t *testing.T) {
	d, in := demoInput(t, "origin/main")
	in.Dirty = 3
	p, err := Make(context.Background(), d, Reset, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := subjects(p.Lost); got != "Retry failed health checks twice | Add a rate limiter" {
		t.Errorf("lost: %s", got)
	}
	if p.Command != "git reset --hard origin/main" || len(p.Warn) != 1 {
		t.Errorf("command %q, warnings %q", p.Command, p.Warn)
	}
	for _, n := range p.After {
		if n.Subject == "Document deployment with systemd" && (!n.Head || n.Labels[0] != "main") {
			t.Errorf("after: main and HEAD should be on the deploy commit: %+v", n)
		}
		if n.Subject == "Add a rate limiter" && !n.Lost {
			t.Errorf("after: the limiter commit should be lost")
		}
	}
}

func TestRebase(t *testing.T) {
	d, in := demoInput(t, "origin/main")
	p, err := Make(context.Background(), d, Rebase, in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Created != 2 || len(p.Lost) != 2 {
		t.Fatalf("created %d, lost %d", p.Created, len(p.Lost))
	}
	// The newest copy is first, carries main and HEAD, and sits on the
	// previous copy, which sits on origin/main.
	a, b := p.After[0], p.After[1]
	if !a.New || !a.Head || a.Labels[0] != "main" || a.Subject != "Retry failed health checks twice" || a.Parents[0] != b.ID {
		t.Errorf("first after node: %+v", a)
	}
	if b.Parents[0] != in.Target.Commit {
		t.Errorf("first copy's parent is %s, not origin/main", b.Parents[0])
	}
	if len(p.Warn) != 0 {
		t.Errorf("warnings: %q", p.Warn)
	}
}

func TestRebaseUpToDateAndFastForward(t *testing.T) {
	d, in := demoInput(t, "v0.2.0")
	p, _ := Make(context.Background(), d, Rebase, in)
	if !p.Noop {
		t.Errorf("main contains v0.2.0: %+v", p.Summary)
	}
	d, in = demoInput(t, "fix/readme-typo")
	in.Head = in.Target.Commit // pretend HEAD is behind main
	in.Target = Target{Name: "main", Commit: mustRef(t, in, "main")}
	in.Head, _ = d.MergeBase(context.Background(), in.Head, in.Target.Commit)
	p, _ = Make(context.Background(), d, Rebase, in)
	if p.Created != 0 || len(p.Lost) != 0 || !strings.Contains(p.Summary[0], "fast-forward") {
		t.Errorf("fast-forward: %+v", p)
	}
}

func mustRef(t *testing.T, in Input, name string) string {
	for _, r := range in.Refs {
		if r.Short == name {
			return r.Commit
		}
	}
	t.Fatalf("no %s", name)
	return ""
}

func TestCherryPick(t *testing.T) {
	d, in := demoInput(t, "feature/metrics")
	p, err := Make(context.Background(), d, CherryPick, in)
	if err != nil || p.Created != 1 || len(p.Lost) != 0 || p.After[0].Parents[0] != in.Head {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestForcePush(t *testing.T) {
	d, in := demoInput(t, "")
	p, err := Make(context.Background(), d, ForcePush, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := subjects(p.Lost); got != "Document deployment with systemd" {
		t.Errorf("lost on the remote: %s", got)
	}
	in.Branch = "fix/readme-typo"
	if _, err := Make(context.Background(), d, ForcePush, in); err == nil {
		t.Error("a branch without upstream should not plan a push")
	}
}

// Commands are meant to be pasted: a ref name git would read as an option
// becomes an id, and shell metacharacters are quoted.
func TestCommandsAreSafeToPaste(t *testing.T) {
	for in, want := range map[string]string{
		"feature/x":      "feature/x",
		"a;rm -rf ~":     `'a;rm -rf ~'`,
		"it's$(x)":       `'it'\''s$(x)'`,
		"v1.0+build@ok=": "v1.0+build@ok=",
	} {
		if got := shellArg(in); got != want {
			t.Errorf("shellArg(%q) = %s, want %s", in, got, want)
		}
	}
	for _, name := range []string{"--output=x", "-f", "a\x1b[2Jb", ""} {
		if nameSafe(name) {
			t.Errorf("%q passes as safe", name)
		}
	}
}
