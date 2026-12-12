package git

import (
	"strconv"
	"strings"
	"time"
)

// Commit is one commit as the graph needs it.
type Commit struct {
	ID      string
	Parents []string
	Author  string
	Email   string
	Time    time.Time // author time
	Subject string
}

// LogFormat is the --format ParseLog reads, used with -z.
const LogFormat = "%H%x00%P%x00%an%x00%ae%x00%at%x00%s"

const logFields = 6

// ParseLog reads `git log -z --format=LogFormat`.
func ParseLog(b []byte) ([]Commit, error) {
	f := fields(b)
	if len(f)%logFields != 0 {
		return nil, errFormat("log has %d fields, not a multiple of %d", len(f), logFields)
	}
	out := make([]Commit, 0, len(f)/logFields)
	for i := 0; i < len(f); i += logFields {
		r := f[i : i+logFields]
		id := strings.TrimLeft(r[0], "\n") // -z separates records with NUL, but be lenient
		if !IsID(id) {
			return nil, errFormat("log record %d has id %q", i/logFields, id)
		}
		c := Commit{ID: id, Author: r[2], Email: r[3], Time: unix(r[4]), Subject: r[5]}
		for _, p := range strings.Fields(r[1]) {
			if IsID(p) {
				c.Parents = append(c.Parents, p)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func unix(s string) time.Time {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// RefKind says what a ref is.
type RefKind int

// The kinds of ref grove shows.
const (
	Branch RefKind = iota // refs/heads/
	Remote                // refs/remotes/
	Tag                   // refs/tags/
	Other                 // anything else: notes, stash, …
)

// Ref is a branch, remote-tracking branch or tag.
type Ref struct {
	Name     string  // full: refs/heads/main
	Short    string  // main, origin/main, v1.0
	Kind     RefKind //
	ID       string  // the object it names (a tag object, for annotated tags)
	Commit   string  // the commit it ends at: ID, or what an annotated tag points to
	Type     string  // the type of ID's object: commit, tag…
	Upstream string  // short name of the branch it tracks, if any
	Track    Track   // against Upstream
	Ahead    int     // commits reachable from it but not from HEAD
	Behind   int     // commits reachable from HEAD but not from it
	HasAB    bool    // Ahead and Behind are known
	Time     time.Time
	Subject  string // of the commit
}

// RefFormat is the --format ParseRefs reads. %(ahead-behind:HEAD) needs
// git 2.41; RefFormatOld leaves it out.
const (
	RefFormat    = "%(refname)%00%(objectname)%00%(*objectname)%00%(objecttype)%00%(upstream:short)%00%(upstream:track,nobracket)%00%(creatordate:unix)%00%(ahead-behind:HEAD)%00%(contents:subject)"
	RefFormatOld = "%(refname)%00%(objectname)%00%(*objectname)%00%(objecttype)%00%(upstream:short)%00%(upstream:track,nobracket)%00%(creatordate:unix)%00%00%(contents:subject)"
)

const refFields = 9

// ParseRefs reads `git for-each-ref --format=RefFormat`. Lines that do not
// parse are skipped.
func ParseRefs(b []byte) []Ref {
	var out []Ref
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.SplitN(line, "\x00", refFields)
		if len(f) != refFields || !strings.HasPrefix(f[0], "refs/") || !IsID(f[1]) {
			continue
		}
		r := Ref{Name: f[0], ID: f[1], Commit: f[1], Type: f[3], Upstream: f[4], Track: ParseTrack(f[5]), Time: unix(f[6]), Subject: f[8]}
		if IsID(f[2]) {
			r.Commit = f[2]
		}
		if a, b, ok := strings.Cut(f[7], " "); ok {
			ah, err1 := strconv.Atoi(a)
			bh, err2 := strconv.Atoi(b)
			if err1 == nil && err2 == nil && ah >= 0 && bh >= 0 {
				r.Ahead, r.Behind, r.HasAB = ah, bh, true
			}
		}
		r.Kind, r.Short = Classify(r.Name)
		out = append(out, r)
	}
	return out
}

// Classify says what kind a full ref name is, and shortens it.
func Classify(name string) (RefKind, string) {
	for _, p := range []struct {
		prefix string
		kind   RefKind
	}{{"refs/heads/", Branch}, {"refs/remotes/", Remote}, {"refs/tags/", Tag}} {
		if s, ok := strings.CutPrefix(name, p.prefix); ok {
			return p.kind, s
		}
	}
	return Other, strings.TrimPrefix(name, "refs/")
}

// Track is how a branch compares with its upstream.
type Track struct {
	Ahead, Behind int
	Gone          bool // the upstream was deleted
}

// ParseTrack reads %(upstream:track,nobracket): "ahead 1, behind 2",
// "behind 3", "gone" or "".
func ParseTrack(s string) Track {
	var t Track
	if s == "gone" {
		t.Gone = true
		return t
	}
	for _, part := range strings.Split(s, ",") {
		word, num, ok := strings.Cut(strings.TrimSpace(part), " ")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(num)
		if err != nil || n < 0 {
			continue
		}
		switch word {
		case "ahead":
			t.Ahead = n
		case "behind":
			t.Behind = n
		}
	}
	return t
}

// ReflogEntry is one place a ref (HEAD) has been.
type ReflogEntry struct {
	ID      string    // the commit it pointed to
	Index   int       // n in HEAD@{n}: 0 is now
	Time    time.Time // when it moved there
	Action  string    // what moved it: commit, checkout, reset, rebase (finish)…
	Message string    // the rest: "moving from main to x"
	Subject string    // the commit's subject
}

// ReflogFormat is the --format ParseReflog reads, with `log -g -z
// --date=unix`.
const ReflogFormat = "%H%x00%gd%x00%gs%x00%s"

// ParseReflog reads `git log -g -z --date=unix --format=ReflogFormat`.
func ParseReflog(b []byte) ([]ReflogEntry, error) {
	f := fields(b)
	if len(f)%4 != 0 {
		return nil, errFormat("reflog has %d fields, not a multiple of 4", len(f))
	}
	out := make([]ReflogEntry, 0, len(f)/4)
	for i := 0; i < len(f); i += 4 {
		id := strings.TrimLeft(f[i], "\n")
		if !IsID(id) {
			return nil, errFormat("reflog record %d has id %q", i/4, id)
		}
		e := ReflogEntry{ID: id, Index: i / 4, Subject: f[i+3]}
		if open := strings.LastIndex(f[i+1], "@{"); open >= 0 && strings.HasSuffix(f[i+1], "}") {
			e.Time = unix(f[i+1][open+2 : len(f[i+1])-1])
		}
		e.Action, e.Message = SplitReflogSubject(f[i+2])
		out = append(out, e)
	}
	return out, nil
}

// SplitReflogSubject splits "checkout: moving from a to b" into the action
// and the message.
func SplitReflogSubject(s string) (action, msg string) {
	if a, m, ok := strings.Cut(s, ": "); ok {
		return a, m
	}
	return s, ""
}

// TreeEntry is one line of a tree object.
type TreeEntry struct {
	Mode string // 100644 file, 100755 executable, 120000 symlink, 040000 tree, 160000 submodule
	Type string // blob, tree or commit (a submodule)
	ID   string
	Size int64 // of a blob; -1 for anything else
	Name string
}

// ParseLsTree reads `git ls-tree -z -l`.
func ParseLsTree(b []byte) []TreeEntry {
	var out []TreeEntry
	for _, rec := range fields(b) {
		meta, name, ok := strings.Cut(rec, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 4 || !IsID(f[2]) {
			continue
		}
		size, err := strconv.ParseInt(f[3], 10, 64)
		if err != nil {
			size = -1
		}
		out = append(out, TreeEntry{Mode: f[0], Type: f[1], ID: f[2], Size: size, Name: name})
	}
	return out
}

// Change is one file a commit changed, with the blobs before and after.
type Change struct {
	Status           byte // A added, D deleted, M modified, R renamed, C copied, T type changed
	Score            int  // similarity of a rename or copy, in percent
	OldMode, NewMode string
	OldID, NewID     string // all zeros on the side where the file does not exist
	Path             string
	OldPath          string // where a renamed or copied file came from
}

// ParseDiffTree reads `git diff-tree -r -z --no-commit-id` (and `diff
// --raw -z`). Records that do not parse end the list.
func ParseDiffTree(b []byte) []Change {
	f := fields(b)
	var out []Change
	for i := 0; i < len(f); {
		meta := f[i]
		i++
		if !strings.HasPrefix(meta, ":") {
			break
		}
		m := strings.Fields(meta[1:])
		if len(m) != 5 || m[4] == "" {
			break
		}
		c := Change{OldMode: m[0], NewMode: m[1], OldID: m[2], NewID: m[3], Status: m[4][0]}
		c.Score, _ = strconv.Atoi(m[4][1:])
		if i >= len(f) {
			break
		}
		c.Path = f[i]
		i++
		if c.Status == 'R' || c.Status == 'C' {
			if i >= len(f) {
				break
			}
			c.OldPath, c.Path = c.Path, f[i]
			i++
		}
		out = append(out, c)
	}
	return out
}

// Object is one object as `git cat-file` shows it.
type Object struct {
	ID   string
	Type string // commit, tree, blob or tag
	Size int64  // of its content, before compression
	Body string // `git cat-file -p`
}

// ParseBatchCheck reads one line of `git cat-file --batch-check`: "<id>
// <type> <size>".
func ParseBatchCheck(line string) (Object, bool) {
	f := strings.Fields(line)
	if len(f) != 3 || !IsID(f[0]) {
		return Object{}, false
	}
	n, err := strconv.ParseInt(f[2], 10, 64)
	if err != nil || n < 0 {
		return Object{}, false
	}
	return Object{ID: f[0], Type: f[1], Size: n}, true
}

// ParseMergeTree reads `git merge-tree --write-tree -z --name-only
// --no-messages`: the resulting tree, then the paths left in conflict.
func ParseMergeTree(b []byte) (tree string, conflicts []string) {
	f := fields(b)
	if len(f) == 0 || !IsID(f[0]) {
		return "", nil
	}
	for _, p := range f[1:] {
		if p == "" {
			break
		}
		conflicts = append(conflicts, p)
	}
	return f[0], conflicts
}

// RemoteConfig is a configured remote.
type RemoteConfig struct {
	Name     string
	FetchURL string
	PushURL  string // as FetchURL unless remote.<name>.pushurl is set
}

// ParseRemotes reads `git config -z --get-regexp '^remote\..*\.(url|pushurl)$'`:
// "remote.<name>.url\n<value>\0" records. A remote's name may itself
// contain dots, so the key is split at its last one.
func ParseRemotes(b []byte) []RemoteConfig {
	var out []RemoteConfig
	at := map[string]int{}
	for _, rec := range strings.Split(string(b), "\x00") {
		key, val, ok := strings.Cut(rec, "\n")
		if !ok || !strings.HasPrefix(key, "remote.") {
			continue
		}
		dot := strings.LastIndexByte(key, '.')
		if dot <= len("remote.") {
			continue
		}
		name, field := key[len("remote."):dot], key[dot+1:]
		i, seen := at[name]
		if !seen {
			i = len(out)
			at[name] = i
			out = append(out, RemoteConfig{Name: name})
		}
		switch field {
		case "url":
			if out[i].FetchURL == "" {
				out[i].FetchURL = val
			}
		case "pushurl":
			if out[i].PushURL == "" {
				out[i].PushURL = val
			}
		}
	}
	for i := range out {
		if out[i].PushURL == "" {
			out[i].PushURL = out[i].FetchURL
		}
	}
	return out
}
