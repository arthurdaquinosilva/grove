package git

import (
	"strconv"
	"strings"
	"time"
)

// Blame is a file as `git blame` gives it: each line with the commit that
// last changed it.
type Blame struct {
	Lines   []BlameLine
	Commits map[string]*BlameCommit
}

// BlameLine is one line of a blamed file.
type BlameLine struct {
	Commit   string // the commit that last changed it; Uncommitted for the work tree's own
	Line     int    // its number in the file, from 1
	OrigLine int    // its number in Commit's version of the file
	Text     string
}

// BlameCommit is what blame says of a commit.
type BlameCommit struct {
	ID       string
	Author   string
	Email    string
	Time     time.Time // author time
	Summary  string
	Path     string // the file's path in this commit
	Previous string // the commit before it that had the file; "" for the one that added it
	PrevPath string // the file's path in Previous
	Boundary bool   // the oldest commit blame looked at, not necessarily the first to write the line
}

// Uncommitted is the id blame gives lines changed in the work tree.
const Uncommitted = "0000000000000000000000000000000000000000"

// ParseBlame reads `git blame --porcelain`: for each line a header
// "<id> <orig line> <final line> [<lines in group>]", the commit's details
// the first time it appears ("author …", "summary …", "previous <id>
// <path>", "filename <path>"…), then a tab and the line itself.
func ParseBlame(b []byte) Blame {
	out := Blame{Commits: map[string]*BlameCommit{}}
	var cur *BlameCommit
	var line BlameLine
	have := false
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "\t") {
			if have {
				line.Text = l[1:]
				out.Lines = append(out.Lines, line)
				have = false
			}
			continue
		}
		if f := strings.Fields(l); len(f) >= 3 && len(f) <= 4 && (IsID(f[0]) || f[0] == Uncommitted) {
			orig, err1 := strconv.Atoi(f[1])
			final, err2 := strconv.Atoi(f[2])
			if err1 == nil && err2 == nil && orig > 0 && final > 0 {
				c := out.Commits[f[0]]
				if c == nil {
					c = &BlameCommit{ID: f[0]}
					out.Commits[f[0]] = c
				}
				cur, line, have = c, BlameLine{Commit: f[0], Line: final, OrigLine: orig}, true
				continue
			}
		}
		if cur == nil {
			continue
		}
		key, val, _ := strings.Cut(l, " ")
		switch key {
		case "author":
			cur.Author = val
		case "author-mail":
			cur.Email = strings.TrimSuffix(strings.TrimPrefix(val, "<"), ">")
		case "author-time":
			if n, err := strconv.ParseInt(val, 10, 64); err == nil {
				cur.Time = time.Unix(n, 0)
			}
		case "summary":
			cur.Summary = val
		case "filename":
			cur.Path = val
		case "previous":
			id, path, _ := strings.Cut(val, " ")
			if IsID(id) {
				cur.Previous, cur.PrevPath = id, path
			}
		case "boundary":
			cur.Boundary = true
		}
	}
	return out
}

// LineChange is one commit in the history of some lines: `git log -L`.
type LineChange struct {
	Commit
	Diff FileDiff // the change to those lines
}

// LineLogFormat is the --format ParseLineLog reads: each commit starts with
// a record separator and a NUL (two NULs alone also follow an empty field,
// a root commit's parents), then the fields of LogFormat and a NUL, then
// its patch.
const LineLogFormat = "%x1e%x00" + LogFormat + "%x00"

// ParseLineLog reads `git log -L… --format=LineLogFormat`.
func ParseLineLog(b []byte) []LineChange {
	var out []LineChange
	for _, rec := range strings.Split(string(b), "\x1e\x00")[1:] {
		f := strings.SplitN(rec, "\x00", logFields+1)
		if len(f) < logFields || !IsID(f[0]) {
			continue
		}
		c := Commit{ID: f[0], Author: f[2], Email: f[3], Subject: f[5]}
		if f[1] != "" {
			c.Parents = strings.Fields(f[1])
		}
		if n, err := strconv.ParseInt(f[4], 10, 64); err == nil {
			c.Time = time.Unix(n, 0)
		}
		ch := LineChange{Commit: c}
		if len(f) > logFields {
			ch.Diff = ParseDiff([]byte(strings.TrimLeft(f[logFields], "\n")))
		}
		out = append(out, ch)
	}
	return out
}
