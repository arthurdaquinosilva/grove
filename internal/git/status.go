package git

import (
	"strconv"
	"strings"
)

// Status is `git status`: the branch, and every path whose HEAD, index and
// work tree versions differ.
type Status struct {
	OID      string // HEAD's commit, "" before the first commit
	Head     string // the branch, "" when detached
	Upstream string
	Ahead    int
	Behind   int
	HasAB    bool
	Files    []FileStatus
}

// FileStatus is one path in `git status --porcelain=v2`.
type FileStatus struct {
	Path    string
	OldPath string // where a renamed or copied path came from (in HEAD)
	// Staged and Unstaged are the two columns of `git status -s`: how the
	// index differs from HEAD, and the work tree from the index. '.' means
	// no difference, and both are '?' for an untracked path.
	Staged, Unstaged byte
	Kind             FileKind
	// Modes and blob ids of the HEAD and index versions; the work tree's
	// mode. An id is all zeros where that version does not exist.
	ModeHead, ModeIndex, ModeWork string
	IDHead, IDIndex               string
	Submodule                     bool
}

// FileKind says which kind of status line a path came from.
type FileKind int

// The kinds of FileStatus.
const (
	Tracked   FileKind = iota // changed
	Renamed                   // renamed or copied
	Unmerged                  // a merge conflict
	Untracked                 //
	Ignored                   //
)

// ParseStatus reads `git status --porcelain=v2 -z --branch`. Entries that do
// not parse are skipped.
func ParseStatus(b []byte) Status {
	var st Status
	f := fields(b)
	for i := 0; i < len(f); i++ {
		rec := f[i]
		if len(rec) < 2 {
			continue
		}
		switch rec[0] {
		case '#':
			header(&st, rec)
		case '1':
			p := strings.SplitN(rec, " ", 9)
			if len(p) != 9 || len(p[1]) != 2 {
				continue
			}
			st.Files = append(st.Files, FileStatus{
				Kind: Tracked, Staged: p[1][0], Unstaged: p[1][1], Submodule: p[2] != "N...",
				ModeHead: p[3], ModeIndex: p[4], ModeWork: p[5], IDHead: p[6], IDIndex: p[7], Path: p[8],
			})
		case '2':
			p := strings.SplitN(rec, " ", 10)
			if len(p) != 10 || len(p[1]) != 2 || i+1 >= len(f) {
				continue
			}
			i++
			st.Files = append(st.Files, FileStatus{
				Kind: Renamed, Staged: p[1][0], Unstaged: p[1][1], Submodule: p[2] != "N...",
				ModeHead: p[3], ModeIndex: p[4], ModeWork: p[5], IDHead: p[6], IDIndex: p[7], Path: p[9], OldPath: f[i],
			})
		case 'u':
			p := strings.SplitN(rec, " ", 11)
			if len(p) != 11 || len(p[1]) != 2 {
				continue
			}
			// Stage 2 is ours, which is what HEAD holds.
			st.Files = append(st.Files, FileStatus{
				Kind: Unmerged, Staged: p[1][0], Unstaged: p[1][1], Submodule: p[2] != "N...",
				ModeHead: p[4], ModeWork: p[6], IDHead: p[8], Path: p[10],
			})
		case '?', '!':
			if rec[1] != ' ' {
				continue
			}
			k := Untracked
			if rec[0] == '!' {
				k = Ignored
			}
			st.Files = append(st.Files, FileStatus{Kind: k, Staged: rec[0], Unstaged: rec[0], Path: rec[2:]})
		}
	}
	return st
}

func header(st *Status, rec string) {
	key, val, _ := strings.Cut(strings.TrimPrefix(rec, "# "), " ")
	switch key {
	case "branch.oid":
		if IsID(val) {
			st.OID = val
		}
	case "branch.head":
		if val != "(detached)" {
			st.Head = val
		}
	case "branch.upstream":
		st.Upstream = val
	case "branch.ab":
		a, b, ok := strings.Cut(val, " ")
		ah, err1 := strconv.Atoi(strings.TrimPrefix(a, "+"))
		bh, err2 := strconv.Atoi(strings.TrimPrefix(b, "-"))
		if ok && err1 == nil && err2 == nil {
			st.Ahead, st.Behind, st.HasAB = ah, bh, true
		}
	}
}

// Conflicted reports whether a path is in a merge conflict.
func (f FileStatus) Conflicted() bool { return f.Kind == Unmerged }

// HasStaged reports whether the index differs from HEAD for this path.
func (f FileStatus) HasStaged() bool {
	return (f.Kind == Tracked || f.Kind == Renamed) && f.Staged != '.'
}

// HasUnstaged reports whether the work tree differs from the index for this
// path, untracked paths included.
func (f FileStatus) HasUnstaged() bool {
	return f.Kind == Untracked || f.Kind == Unmerged || (f.Kind == Tracked || f.Kind == Renamed) && f.Unstaged != '.'
}
