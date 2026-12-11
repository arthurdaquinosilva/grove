// Package repo finds the repository grove is looking at. It asks the git
// command, so grove sees exactly what git sees.
package repo

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
)

// Info names a repository and where HEAD points.
type Info struct {
	Root   string // the work tree's top directory
	Name   string // its base name, safe to draw
	Branch string // the current branch, or "" when HEAD is detached
	Head   string // HEAD's abbreviated commit id, or "" before the first commit
}

// ErrNotRepo means dir is not inside a git work tree.
var ErrNotRepo = errors.New("not a git repository")

// Open describes the repository containing dir.
func Open(dir string) (Info, error) {
	root, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return Info{}, ErrNotRepo
	}
	info := Info{Root: root, Name: Clean(filepath.Base(root))}
	info.Branch, _ = git(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	info.Head, _ = git(dir, "rev-parse", "--short", "HEAD")
	return info, nil
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

// Clean removes control characters, so text from a repository (paths,
// commit messages, author names) cannot move the cursor or recolour the
// screen when drawn.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}
