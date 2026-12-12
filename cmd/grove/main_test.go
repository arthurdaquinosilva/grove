package main

import (
	"bytes"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/grove/internal/git"
)

func TestParseArgs(t *testing.T) {
	for _, tc := range []struct {
		args []string
		ok   bool
		want func(config) bool
		err  string // on stderr
	}{
		{nil, true, func(c config) bool { return c.dir == "." && !c.demo && !c.doctor }, ""},
		{[]string{"../pulse"}, true, func(c config) bool { return c.dir == "../pulse" }, ""},
		{[]string{"--demo", "--theme", "light"}, true, func(c config) bool { return c.demo && c.theme == "light" }, ""},
		{[]string{"--debug", "/tmp/g.log", "x"}, true, func(c config) bool { return c.debug == "/tmp/g.log" && c.dir == "x" }, ""},
		{[]string{"doctor"}, true, func(c config) bool { return c.doctor && c.dir == "." }, ""},
		{[]string{"doctor", "x"}, true, func(c config) bool { return c.doctor && c.dir == "x" }, ""},
		{[]string{"doctor", "x", "y"}, false, nil, "at most one path"},
		{[]string{"doctor", "--demo"}, false, nil, "flag provided but not defined"},
		{[]string{"a", "b"}, false, nil, `unexpected argument "b"`},
		{[]string{"--demo", "x"}, false, nil, "not a path"},
		{[]string{"--nope"}, false, nil, "flag provided but not defined"},
	} {
		var stderr bytes.Buffer
		c, err := parseArgs(tc.args, &stderr)
		switch {
		case tc.ok && (err != nil || !tc.want(c)):
			t.Errorf("%v: %+v, %v (%s)", tc.args, c, err, stderr.String())
		case !tc.ok && (err == nil || !strings.Contains(stderr.String(), tc.err)):
			t.Errorf("%v: err %v, stderr %q; want %q", tc.args, err, stderr.String(), tc.err)
		}
	}
}

func TestRunExitStatus(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		status int
		out    string
	}{
		{[]string{"--version"}, 0, "grove dev"},
		{[]string{"--help"}, 0, ""},
		{[]string{"doctor", "--help"}, 0, ""},
		{[]string{"--nope"}, 2, ""},
		{[]string{"--theme", "neon", "--demo"}, 2, ""},
		{[]string{"doctor", t.TempDir()}, 1, "is not inside a git work tree"},
	} {
		var stdout, stderr bytes.Buffer
		if got := run(tc.args, &stdout, &stderr); got != tc.status || !strings.Contains(stdout.String(), tc.out) {
			t.Errorf("%v: status %d, stdout %q; want %d and %q", tc.args, got, stdout.String(), tc.status, tc.out)
		}
	}
}

// doctor describes a real repository: where HEAD is, what is in progress,
// and how long git took.
func TestDoctor(t *testing.T) {
	dir := t.TempDir()
	g := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	g("init", "-q")
	g("symbolic-ref", "HEAD", "refs/heads/main")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g("add", "a.txt")
	g("commit", "-q", "-m", "one")
	g("checkout", "-q", "--detach")

	var out bytes.Buffer
	if status := doctor(dir, &out); status != 0 {
		t.Fatalf("status %d:\n%s", status, out.String())
	}
	for _, want := range []string{"Repository", "detached at", "1 file in the index", "git status took", "1 commit in", "core.fsmonitor"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor does not say %q:\n%s", want, out.String())
		}
	}
	for _, l := range strings.Split(out.String(), "\n") {
		if w := len([]rune(l)); w > 120 {
			t.Errorf("a %d-character line: %q", w, l)
		}
	}
}

// The debug log quotes what the repository chose, so a branch or path
// cannot put control characters, or reorder the line, in the log.
func TestTracer(t *testing.T) {
	var b bytes.Buffer
	tr := tracer(log.New(&b, "", 0))
	tr(git.Call{Args: []string{"log", "--format=%H", "evil\x1b[2Jname", "a b", "\u202eright", "plain/path.go"}, Took: 1500 * time.Microsecond, Bytes: 10})
	tr(git.Call{Args: []string{"diff"}, Truncated: true, Err: errors.New("boom\x07")})
	got := b.String()
	for _, want := range []string{`"evil\x1b[2Jname"`, `"a b"`, `"\u202eright"`, " plain/path.go ", "--format=%H", "10 bytes in 1.5ms", "(cut short): boom\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("log lacks %q:\n%s", want, got)
		}
	}
	if strings.ContainsAny(got, "\x1b\x07\u202e") {
		t.Errorf("raw control characters in the log: %q", got)
	}
}

// Every flag is in the man page.
func TestManPageHasEveryFlag(t *testing.T) {
	man, err := os.ReadFile("../../docs/grove.1")
	if err != nil {
		t.Fatal(err)
	}
	var help bytes.Buffer
	parseArgs([]string{"--help"}, &help)
	n := 0
	for _, l := range strings.Split(help.String(), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || !strings.HasPrefix(f[0], "-") || !strings.HasPrefix(l, "  -") {
			continue
		}
		n++
		name := strings.TrimLeft(f[0], "-")
		if !bytes.Contains(man, []byte(`\-\-`+name)) {
			t.Errorf("docs/grove.1 does not describe --%s", name)
		}
	}
	if n < 4 {
		t.Errorf("found %d flags in the usage: %q", n, help.String())
	}
	if !bytes.Contains(man, []byte("grove doctor")) {
		t.Error("docs/grove.1 does not describe grove doctor")
	}
}

// --init-config writes a commented config once; a bad config stops grove
// with the line that is wrong.
func TestConfigFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grove", "config.toml")
	var out, errs bytes.Buffer
	if got := run([]string{"--config", path, "--init-config"}, &out, &errs); got != 0 || !strings.Contains(out.String(), path) {
		t.Fatalf("exit %d: %s %s", got, out.String(), errs.String())
	}
	if got := run([]string{"--config", path, "--init-config"}, &out, &errs); got == 0 {
		t.Error("--init-config overwrote the file")
	}
	if err := os.WriteFile(path, []byte("theme = \"dark\"\ncontext = 99\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	errs.Reset()
	if got := run([]string{"--config", path, "--version"}, &out, &errs); got != 0 {
		t.Errorf("--version read the config: exit %d", got)
	}
	if got := run([]string{"--config", path, "--demo"}, &out, &errs); got != 2 || !strings.Contains(errs.String(), "line 2") {
		t.Errorf("a bad config: exit %d, %q", got, errs.String())
	}
}

// TestMain keeps the tests away from the user's own config file.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "grove-config")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_CONFIG_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
