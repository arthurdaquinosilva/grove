package git

import (
	"strings"
)

// Worktree is one of a repository's work trees, as `git worktree list
// --porcelain` describes it.
type Worktree struct {
	Path     string
	Head     string // the commit checked out; "" in a bare repository
	Branch   string // short name of the branch checked out, "" when detached
	Bare     bool
	Detached bool
	Locked   bool
	Reason   string // why it is locked, or prunable
	Prunable bool   // its directory is gone: git worktree prune removes it
}

// ParseWorktrees reads `git worktree list --porcelain`: a record per work
// tree, attribute lines separated by blank lines; with -z (git 2.36),
// NULs instead of newlines. The first record is the main work tree.
func ParseWorktrees(b []byte) []Worktree {
	s := string(b)
	sep := "\n"
	if strings.Contains(s, "\x00") {
		sep = "\x00"
	}
	var out []Worktree
	var cur *Worktree
	for _, l := range strings.Split(s, sep) {
		if l == "" {
			cur = nil
			continue
		}
		k, v, _ := strings.Cut(l, " ")
		if k == "worktree" {
			out = append(out, Worktree{Path: v})
			cur = &out[len(out)-1]
			continue
		}
		if cur == nil {
			continue
		}
		switch k {
		case "HEAD":
			if IsID(v) {
				cur.Head = v
			}
		case "branch":
			cur.Branch = strings.TrimPrefix(v, "refs/heads/")
		case "bare":
			cur.Bare = true
		case "detached":
			cur.Detached = true
		case "locked":
			cur.Locked, cur.Reason = true, v
		case "prunable":
			cur.Prunable, cur.Reason = true, v
		}
	}
	return out
}

// Submodule is a repository nested in the work tree, as the index
// records it (a gitlink) and .gitmodules describes it.
type Submodule struct {
	Name     string // its name in .gitmodules: usually its path
	Path     string
	URL      string
	Recorded string // the commit the superproject's index records
	Head     string // the commit checked out in it, "" when it is not initialised
}

// Gitlink is an index entry for a submodule.
type Gitlink struct{ Path, ID string }

// ParseGitlinks reads `git ls-files -s -z` and keeps the submodules:
// "<mode> <id> <stage>\t<path>\0" records with mode 160000.
func ParseGitlinks(b []byte) []Gitlink {
	var out []Gitlink
	seen := map[string]bool{}
	for _, rec := range strings.Split(string(b), "\x00") {
		meta, path, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || f[0] != "160000" || !IsID(f[1]) || path == "" || seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, Gitlink{Path: path, ID: f[1]})
	}
	return out
}

// ParseSubmoduleConfig reads `git config -z --file .gitmodules
// --get-regexp '^submodule\.'`: "submodule.<name>.<key>\n<value>\0"
// records. Names may contain dots, so the key is split at its last one.
// It returns name → path and name → url, and the names in file order.
func ParseSubmoduleConfig(b []byte) (names []string, path, url map[string]string) {
	path, url = map[string]string{}, map[string]string{}
	seen := map[string]bool{}
	for _, rec := range strings.Split(string(b), "\x00") {
		key, val, ok := strings.Cut(rec, "\n")
		if !ok || !strings.HasPrefix(key, "submodule.") {
			continue
		}
		dot := strings.LastIndexByte(key, '.')
		if dot <= len("submodule.") {
			continue
		}
		name, field := key[len("submodule."):dot], key[dot+1:]
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
		switch field {
		case "path":
			path[name] = val
		case "url":
			url[name] = val
		}
	}
	return names, path, url
}

// ParseBlameCommits reads `git blame --porcelain` and returns the commits
// it names, in the order they first appear. Each group of lines starts
// with a header "<id> <orig line> <final line> [<lines>]".
func ParseBlameCommits(b []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "\t") {
			continue // a line of the file: anything at all
		}
		f := strings.Fields(l)
		if len(f) < 3 || len(f) > 4 || !IsID(f[0]) || seen[f[0]] {
			continue
		}
		numeric := true
		for _, n := range f[1:] {
			for _, r := range n {
				numeric = numeric && r >= '0' && r <= '9'
			}
		}
		if numeric {
			seen[f[0]] = true
			out = append(out, f[0])
		}
	}
	return out
}

// ParsePatchIDs reads git patch-id's output, "<patch-id> <commit>" a line,
// into commit → patch-id.
func ParsePatchIDs(out []byte) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && len(f[0]) >= 40 && len(f[1]) >= 40 {
			m[f[1]] = f[0]
		}
	}
	return m
}
