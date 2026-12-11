// Package git runs the git command and parses what it prints. It asks for
// machine formats (-z, --porcelain=v2, --format with NUL separators) and
// treats everything it reads as hostile: the parsers never panic, whatever
// the bytes (see the fuzz tests), and leave cleaning text for display to
// the caller.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Runner runs git in one repository.
type Runner struct {
	Dir string // any directory inside the work tree
}

// Error is a git command that failed, with what it said.
type Error struct {
	Args   []string
	Stderr string
	Err    error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if msg == "" {
		msg = e.Err.Error()
	}
	return "git " + firstArg(e.Args) + ": " + msg
}

func (e *Error) Unwrap() error { return e.Err }

func firstArg(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

// ErrNotFound means git is not installed or not on PATH.
var ErrNotFound = errors.New("the git command was not found on PATH")

// Run runs git with args, feeding it stdin when not nil, and returns what
// it printed on standard output.
//
// It never takes the index lock for reading (GIT_OPTIONAL_LOCKS=0), so
// grove refreshing in the background cannot make the user's own git
// commands fail; it never fetches objects a partial clone lacks
// (GIT_NO_LAZY_FETCH=1), so looking never goes to the network; and it
// turns off colour, pagers and path quoting.
// Everything else in the user's configuration and hooks applies, as it
// would on the command line.
func (r Runner) Run(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	full := append([]string{"-C", r.Dir, "--no-pager", "-c", "color.ui=never", "-c", "core.quotepath=off"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, ErrNotFound
		}
		return out.Bytes(), &Error{Args: args, Stderr: errb.String(), Err: err}
	}
	return out.Bytes(), nil
}

// Line runs git and returns its output's first line, trimmed.
func (r Runner) Line(ctx context.Context, args ...string) (string, error) {
	out, err := r.Run(ctx, nil, args...)
	s := string(out)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s), err
}

// IsID reports whether s looks like a full object id: 40 (SHA-1) or 64
// (SHA-256) lower-case hex digits.
func IsID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Short abbreviates an object id to seven characters.
func Short(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}

// fields splits NUL-separated output, dropping the one trailing NUL that
// -z output ends with.
func fields(b []byte) []string {
	s := string(b)
	s = strings.TrimSuffix(s, "\x00")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\x00")
}

// errFormat is returned by parsers for output that is not what they asked
// git for.
func errFormat(what string, args ...any) error {
	return fmt.Errorf("unexpected git output: "+what, args...)
}
