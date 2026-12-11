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
	"io"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

// Runner runs git in one repository.
type Runner struct {
	Dir string // any directory inside the work tree
	// Trace, when set, is told about every command once it ends (--debug).
	Trace func(Call)
}

// Call is one git command a Runner ran, for Trace.
type Call struct {
	Args      []string
	Took      time.Duration
	Bytes     int  // read from its standard output
	Truncated bool // RunLimit stopped reading
	Err       error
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
func (r Runner) Run(ctx context.Context, stdin []byte, args ...string) (out []byte, err error) {
	if r.Trace != nil {
		start := time.Now()
		defer func() { r.Trace(Call{Args: args, Took: time.Since(start), Bytes: len(out), Err: err}) }()
	}
	cmd := r.command(ctx, args)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var outb, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &outb, &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, ErrNotFound
		}
		return outb.Bytes(), &Error{Args: args, Stderr: errb.String(), Err: err}
	}
	return outb.Bytes(), nil
}

// command is git with args, in r's repository, with grove's environment.
func (r Runner) command(ctx context.Context, args []string) *exec.Cmd {
	full := append([]string{"-C", r.Dir, "--no-pager", "-c", "color.ui=never", "-c", "core.quotepath=off"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	return cmd
}

// RunLimit is Run that reads at most limit bytes of output, then stops
// git: truncated says there was more. A diff of a huge generated file
// should not be read into memory whole just to show its first screen.
func (r Runner) RunLimit(ctx context.Context, limit int, args ...string) (out []byte, truncated bool, err error) {
	if r.Trace != nil {
		start := time.Now()
		defer func() {
			r.Trace(Call{Args: args, Took: time.Since(start), Bytes: len(out), Truncated: truncated, Err: err})
		}()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := r.command(ctx, args)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, false, ErrNotFound
		}
		return nil, false, err
	}
	out, _ = io.ReadAll(io.LimitReader(pipe, int64(limit)+1))
	if len(out) > limit {
		out, truncated = out[:limit], true
		cancel() // git is killed; its exit status means nothing now
		_ = cmd.Wait()
		return out, true, nil
	}
	if err := cmd.Wait(); err != nil {
		return out, false, &Error{Args: args, Stderr: errb.String(), Err: err}
	}
	return out, false, nil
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

// MinVersion is the oldest git grove works with: `git restore`, which
// unstaging uses, arrived in 2.23. Newer features are used when present:
// %(ahead-behind) (2.41), merge-tree --merge-base (2.40) and
// GIT_NO_LAZY_FETCH (2.44).
var MinVersion = [3]int{2, 23, 0}

// ParseVersion reads `git version`: "git version 2.54.0 (Apple Git-157)",
// "git version 2.39.5", "git version 2.45.0.windows.1".
func ParseVersion(s string) ([3]int, bool) {
	var v [3]int
	f := strings.Fields(s)
	if len(f) < 3 || f[0] != "git" || f[1] != "version" {
		return v, false
	}
	parts := strings.Split(f[2], ".")
	if len(parts) < 2 {
		return v, false
	}
	for i := 0; i < 3 && i < len(parts); i++ {
		n := 0
		for _, c := range parts[i] {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
			if n > 1e6 {
				return v, false
			}
		}
		v[i] = n
	}
	return v, true
}

// Older reports whether version a comes before b.
func Older(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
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

// abbrev is how many characters Short keeps: git's own abbreviation
// length for the repository, which grows with it (SetAbbrev).
var abbrev atomic.Int32

func init() { abbrev.Store(7) }

// SetAbbrev sets how long Short makes ids: the length `git rev-parse
// --short` gives in the repository being shown, between 4 and 64.
func SetAbbrev(n int) {
	if n >= 4 && n <= 64 {
		abbrev.Store(int32(n))
	}
}

// Short abbreviates an object id the way git does in this repository. It
// may still be ambiguous for an unlucky id: commands use exact ones from
// `git rev-parse --short` instead.
func Short(id string) string {
	if n := int(abbrev.Load()); len(id) > n {
		return id[:n]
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
