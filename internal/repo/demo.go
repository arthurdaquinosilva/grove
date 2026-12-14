package repo

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/arthurdaquinosilva/grove/internal/git"
)

// Demo is a made-up repository for tests, screenshots and `grove --demo`:
// "lantern", a small web server with a merged feature branch, a branch in
// progress, tags, a main that has diverged from origin/main, a reflog that
// remembers a commit lost to `git reset --hard`, and a work tree with
// staged, unstaged and untracked changes. Keep it realistic: tests and
// screenshots depend on it.
type Demo struct {
	mu      sync.Mutex
	commits []*demoCommit // newest first, in topological order
	byID    map[string]*demoCommit
	refs    map[string]string // full name → commit
	head    string            // the branch HEAD names
	reflog  []git.ReflogEntry
	stashes []git.ReflogEntry
	files   []demoFile
	stamp   int
}

type demoCommit struct {
	git.Commit
	tree    string
	changes []git.Change
	body    string
}

type demoFile struct {
	st               git.FileStatus
	staged, unstaged string // diffs
	work             string // the work tree's blob id
}

// demoNow is the demo's present: commits are dated before it.
var demoNow = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)

// DemoNow is the time the demo repository was made up at, for a clock that
// makes its dates read the same in every test and screenshot.
func DemoNow() time.Time { return demoNow }

func fakeID(parts ...string) string {
	h := sha1.Sum([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])
}

// demoSpec is the history, oldest first: a key, the parents' keys, an
// author, how long before demoNow, the subject and the files it changed.
var demoSpec = []struct {
	key, parents, author string
	ago                  time.Duration
	subject              string
	files                string // "M path" separated by commas
}{
	{"init", "", "ana", 41 * 24 * time.Hour, "Initial commit", "A README.md,A go.mod,A LICENSE"},
	{"server", "init", "ana", 40 * 24 * time.Hour, "Add HTTP server skeleton", "A main.go,A internal/server/server.go"},
	{"static", "server", "ben", 37 * 24 * time.Hour, "Serve static files from ./public", "M internal/server/server.go,A public/index.html,A public/style.css"},
	{"config", "static", "ana", 33 * 24 * time.Hour, "Load configuration from lantern.toml", "A internal/config/config.go,M main.go,M go.mod"},
	{"login", "config", "chen", 30 * 24 * time.Hour, "Add login handler", "A internal/auth/login.go,M internal/server/server.go"},
	{"race", "config", "ben", 29 * 24 * time.Hour, "Fix race in cache eviction", "M internal/server/cache.go"},
	{"argon", "login", "chen", 28 * 24 * time.Hour, "Hash passwords with argon2id", "M internal/auth/login.go,M go.mod"},
	{"session", "argon", "chen", 26 * 24 * time.Hour, "Add session cookies", "A internal/auth/session.go,M internal/auth/login.go"},
	{"bump", "race", "ana", 25 * 24 * time.Hour, "Bump dependencies", "M go.mod,M go.sum"},
	{"merge", "bump session", "ana", 24 * 24 * time.Hour, "Merge branch 'feature/auth'", "A internal/auth/login.go,A internal/auth/session.go"},
	{"healthz", "merge", "ben", 20 * 24 * time.Hour, "Add /healthz endpoint", "M internal/server/server.go"},
	{"metrics", "healthz", "dana", 12 * 24 * time.Hour, "Export Prometheus metrics", "A internal/metrics/metrics.go,M main.go"},
	{"jsonlog", "healthz", "ana", 9 * 24 * time.Hour, "Log requests as JSON", "M internal/server/log.go,M main.go"},
	{"typo", "healthz", "ben", 8 * 24 * time.Hour, "Fix typo in README", "M README.md"},
	{"hist", "metrics", "dana", 6 * 24 * time.Hour, "Add a request latency histogram", "M internal/metrics/metrics.go,M internal/server/server.go"},
	{"deploy", "jsonlog", "ben", 3 * 24 * time.Hour, "Document deployment with systemd", "A DEPLOY.md,M README.md"},
	{"wip", "jsonlog", "ana", 50 * time.Hour, "WIP: try a token bucket limiter", "A internal/server/limiter.go"},
	{"limiter", "jsonlog", "ana", 26 * time.Hour, "Add a rate limiter", "A internal/server/limiter.go,M internal/server/server.go"},
	{"retry", "limiter", "ana", 3 * time.Hour, "Retry failed health checks twice", "M internal/server/server.go"},
	// Stash commits: no ref but refs/stash reaches them, so the graph
	// leaves them out, as git log --all --exclude=refs/stash does.
	{"stash1", "limiter", "ana", 20 * time.Hour, "On main: try a smaller burst", "M internal/server/limiter.go"},
	{"stash0", "retry", "ana", 70 * time.Minute, "WIP on main: Retry failed health checks twice", "M internal/server/server.go,M README.md"},
}

var demoAuthors = map[string][2]string{
	"ana":  {"Ana Lima", "ana@lantern.dev"},
	"ben":  {"Ben Okafor", "ben@lantern.dev"},
	"chen": {"Chen Wei", "chen@lantern.dev"},
	"dana": {"Dana Kowalski", "dana@lantern.dev"},
}

// NewDemo returns the demo repository.
func NewDemo() *Demo {
	d := &Demo{byID: map[string]*demoCommit{}, refs: map[string]string{}, head: "main"}
	keys := map[string]string{}
	var oldest []*demoCommit
	for _, s := range demoSpec {
		a := demoAuthors[s.author]
		c := &demoCommit{Commit: git.Commit{ID: fakeID("commit", s.key), Author: a[0], Email: a[1],
			Time: demoNow.Add(-s.ago), Subject: s.subject}}
		for _, p := range strings.Fields(s.parents) {
			c.Parents = append(c.Parents, keys[p])
		}
		c.tree = fakeID("tree", s.key)
		for _, f := range strings.Split(s.files, ",") {
			st, path, _ := strings.Cut(f, " ")
			ch := git.Change{Status: st[0], OldMode: "100644", NewMode: "100644", Path: path,
				OldID: fakeID("blob", path, s.parents), NewID: fakeID("blob", path, s.key)}
			if st == "A" {
				ch.OldMode, ch.OldID = "000000", strings.Repeat("0", 40)
			}
			c.changes = append(c.changes, ch)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "tree %s\n", c.tree)
		for _, p := range c.Parents {
			fmt.Fprintf(&b, "parent %s\n", p)
		}
		stamp := fmt.Sprintf("%d +0000", c.Time.Unix())
		fmt.Fprintf(&b, "author %s <%s> %s\ncommitter %s <%s> %s\n\n%s\n", a[0], a[1], stamp, a[0], a[1], stamp, s.subject)
		c.body = b.String()
		keys[s.key] = c.ID
		d.byID[c.ID] = c
		oldest = append(oldest, c)
	}
	// Topological order, newest first: the spec is oldest first, and every
	// commit comes after its parents in it, so reversing it is enough.
	for i := len(oldest) - 1; i >= 0; i-- {
		d.commits = append(d.commits, oldest[i])
	}
	d.refs = map[string]string{
		"refs/heads/main":                     keys["retry"],
		"refs/heads/feature/metrics":          keys["hist"],
		"refs/heads/fix/readme-typo":          keys["typo"],
		"refs/heads/feature/auth":             keys["session"],
		"refs/remotes/origin/main":            keys["deploy"],
		"refs/remotes/origin/HEAD":            keys["deploy"],
		"refs/remotes/origin/feature/metrics": keys["metrics"],
		"refs/tags/v0.1.0":                    keys["config"],
		"refs/tags/v0.2.0":                    keys["healthz"],
	}
	// The reflog, newest first: the WIP commit was reset away and only the
	// reflog still reaches it.
	ago := func(h float64) time.Time { return demoNow.Add(-time.Duration(h * float64(time.Hour))) }
	d.reflog = []git.ReflogEntry{
		{ID: keys["retry"], Time: ago(3), Action: "commit", Message: "Retry failed health checks twice"},
		{ID: keys["limiter"], Time: ago(5), Action: "checkout", Message: "moving from feature/metrics to main"},
		{ID: keys["hist"], Time: ago(6), Action: "checkout", Message: "moving from main to feature/metrics"},
		{ID: keys["limiter"], Time: ago(26), Action: "commit", Message: "Add a rate limiter"},
		{ID: keys["jsonlog"], Time: ago(27), Action: "reset", Message: "moving to HEAD~1"},
		{ID: keys["wip"], Time: ago(50), Action: "commit", Message: "WIP: try a token bucket limiter"},
		{ID: keys["jsonlog"], Time: ago(8 * 24), Action: "checkout", Message: "moving from fix/readme-typo to main"},
		{ID: keys["typo"], Time: ago(8*24 + 1), Action: "checkout", Message: "moving from main to fix/readme-typo"},
		{ID: keys["jsonlog"], Time: ago(9 * 24), Action: "commit", Message: "Log requests as JSON"},
		{ID: keys["healthz"], Time: ago(19 * 24), Action: "pull", Message: "Fast-forward"},
		{ID: keys["merge"], Time: ago(24 * 24), Action: "merge", Message: "feature/auth: Merge made by the 'ort' strategy."},
		{ID: keys["bump"], Time: ago(25 * 24), Action: "commit", Message: "Bump dependencies"},
	}
	for i := range d.reflog {
		d.reflog[i].Index = i
		d.reflog[i].Subject = d.byID[d.reflog[i].ID].Subject
	}
	d.stashes = []git.ReflogEntry{
		{ID: keys["stash0"], Index: 0, Time: ago(70.0 / 60), Action: "WIP on main", Message: "Retry failed health checks twice"},
		{ID: keys["stash1"], Index: 1, Time: ago(20), Action: "On main", Message: "try a smaller burst"},
	}
	for i := range d.stashes {
		d.stashes[i].Subject = d.byID[d.stashes[i].ID].Subject
	}
	d.files = demoFiles()
	return d
}

func demoFiles() []demoFile {
	z := strings.Repeat("0", 40)
	f := func(path string, staged, unstaged byte, kind git.FileKind) git.FileStatus {
		return git.FileStatus{Path: path, Staged: staged, Unstaged: unstaged, Kind: kind, ModeHead: "100644", ModeIndex: "100644",
			ModeWork: "100644", IDHead: fakeID("blob", path, "head"), IDIndex: fakeID("blob", path, "index")}
	}
	limiter := f("internal/server/limiter.go", 'M', 'M', git.Tracked)
	readme := f("README.md", '.', 'M', git.Tracked)
	readme.IDIndex = readme.IDHead
	test := f("internal/server/limiter_test.go", 'A', '.', git.Tracked)
	test.ModeHead, test.IDHead = "000000", z
	deploy := f("docs/deploy.md", 'R', '.', git.Renamed)
	deploy.OldPath = "DEPLOY.md"
	deploy.IDIndex = deploy.IDHead
	css := f("public/old.css", '.', 'D', git.Tracked)
	css.ModeWork = "000000"
	css.IDIndex = css.IDHead
	notes := git.FileStatus{Path: "notes.txt", Staged: '?', Unstaged: '?', Kind: git.Untracked}
	return []demoFile{
		{st: limiter, work: fakeID("blob", limiter.Path, "work"),
			staged: `diff --git a/internal/server/limiter.go b/internal/server/limiter.go
index 3f2a9c1..8c1d0e4 100644
--- a/internal/server/limiter.go
+++ b/internal/server/limiter.go
@@ -12,7 +12,9 @@ type Limiter struct {
 	mu     sync.Mutex
 	tokens float64
-	rate   float64
+	rate   float64 // tokens added per second
+	burst  float64 // the most tokens the bucket holds
+	last   time.Time
 }

 func New(rate float64) *Limiter {
`,
			unstaged: `diff --git a/internal/server/limiter.go b/internal/server/limiter.go
index 8c1d0e4..b71e2f0 100644
--- a/internal/server/limiter.go
+++ b/internal/server/limiter.go
@@ -24,6 +24,14 @@ func New(rate float64) *Limiter {
 	return &Limiter{rate: rate, burst: rate}
 }

+// Allow reports whether one more request may go now.
+func (l *Limiter) Allow(now time.Time) bool {
+	l.mu.Lock()
+	defer l.mu.Unlock()
+	l.tokens = min(l.burst, l.tokens+now.Sub(l.last).Seconds()*l.rate)
+	l.last = now
+	return l.take()
+}
 func (l *Limiter) take() bool {
 	if l.tokens < 1 {
 		return false
@@ -40,5 +48,4 @@ func (l *Limiter) take() bool {
 	l.tokens--
 	return true
 }
-
-// TODO: refill
`},
		{st: readme, work: fakeID("blob", readme.Path, "work"),
			unstaged: `diff --git a/README.md b/README.md
index 51c0e7a..2d94b3f 100644
--- a/README.md
+++ b/README.md
@@ -1,6 +1,8 @@
 # lantern

-A small web server.
+A small web server with sessions, metrics and a rate limiter.
+
+See docs/deploy.md to run it under systemd.

 ## Building

`},
		{st: test, work: test.IDIndex,
			staged: `diff --git a/internal/server/limiter_test.go b/internal/server/limiter_test.go
new file mode 100644
index 0000000..9e4c2a7
--- /dev/null
+++ b/internal/server/limiter_test.go
@@ -0,0 +1,12 @@
+package server
+
+import "testing"
+
+func TestLimiterBurst(t *testing.T) {
+	l := New(2)
+	for i := 0; i < 2; i++ {
+		if !l.take() {
+			t.Fatalf("request %d refused", i)
+		}
+	}
+}
`},
		{st: deploy, work: deploy.IDIndex,
			staged: `diff --git a/DEPLOY.md b/docs/deploy.md
similarity index 100%
rename from DEPLOY.md
rename to docs/deploy.md
`},
		{st: css, unstaged: `diff --git a/public/old.css b/public/old.css
deleted file mode 100644
index 77ab01c..0000000
--- a/public/old.css
+++ /dev/null
@@ -1,3 +0,0 @@
-body {
-	font-family: Georgia, serif;
-}
`},
		{st: notes, work: fakeID("blob", "notes.txt", "work"), unstaged: `diff --git a/notes.txt b/notes.txt
new file mode 100644
index 0000000..4b1f3a2
--- /dev/null
+++ b/notes.txt
@@ -0,0 +1,3 @@
+- limiter: per-IP buckets?
+- ask Dana about histogram buckets
+- release v0.3.0 after the limiter lands
`},
	}
}

// Info implements Source.
func (d *Demo) Info(context.Context) (Info, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return Info{Root: "/home/ana/src/lantern", GitDir: "/home/ana/src/lantern/.git", Name: "lantern",
		Branch: d.head, Head: d.refs["refs/heads/"+d.head], Abbrev: 7}, nil
}

// Stamp implements Source: it changes when the demo's index does.
func (d *Demo) Stamp() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return fmt.Sprint(d.stamp)
}

func (d *Demo) tips() []string {
	tips := []string{d.refs["refs/heads/"+d.head]}
	for _, id := range d.refs {
		tips = append(tips, id)
	}
	return tips
}

// reach is every commit reachable from ids.
func (d *Demo) reach(ids []string) map[string]bool {
	seen := map[string]bool{}
	stack := append([]string(nil), ids...)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		c, ok := d.byID[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		stack = append(stack, c.Parents...)
	}
	return seen
}

// Log implements Source.
func (d *Demo) Log(ctx context.Context, max int, f Filter) ([]git.Commit, error) {
	all, err := d.RevList(ctx, Query{Include: d.tips()})
	if err != nil || f.Empty() {
		if max > 0 && len(all) > max {
			all = all[:max]
		}
		return all, err
	}
	return filterLog(all, max, func(c git.Commit) bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		if f.Author != "" && !strings.Contains(strings.ToLower(c.Author+" "+c.Email), strings.ToLower(f.Author)) {
			return false
		}
		if f.Text != "" {
			found := false
			for _, ch := range d.byID[c.ID].changes {
				for _, l := range strings.Split(demoDiff(ch, c.Subject), "\n") {
					if (strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-")) && !strings.HasPrefix(l, "+++") &&
						!strings.HasPrefix(l, "---") && strings.Contains(l, f.Text) {
						found = true
					}
				}
			}
			if !found {
				return false
			}
		}
		if f.Path == "" {
			return true
		}
		for _, ch := range d.byID[c.ID].changes {
			if ch.Path == f.Path || strings.HasPrefix(ch.Path, strings.TrimSuffix(f.Path, "/")+"/") {
				return true
			}
		}
		return false
	}), nil
}

// filterLog keeps the commits keep lets through, newest first, with each
// one's parents rewritten to the nearest kept ancestors, as git log
// --parents does with a filter.
func filterLog(all []git.Commit, max int, keep func(git.Commit) bool) []git.Commit {
	byID := map[string]git.Commit{}
	for _, c := range all {
		byID[c.ID] = c
	}
	kept := map[string]bool{}
	for _, c := range all {
		kept[c.ID] = keep(c)
	}
	memo := map[string][]string{}
	var nearest func(id string) []string
	nearest = func(id string) []string {
		if r, ok := memo[id]; ok {
			return r
		}
		memo[id] = nil
		var out []string
		seen := map[string]bool{}
		for _, p := range byID[id].Parents {
			for _, q := range func() []string {
				if kept[p] {
					return []string{p}
				}
				return nearest(p)
			}() {
				if !seen[q] {
					seen[q] = true
					out = append(out, q)
				}
			}
		}
		memo[id] = out
		return out
	}
	var out []git.Commit
	for _, c := range all {
		if !kept[c.ID] {
			continue
		}
		c.Parents = nearest(c.ID)
		out = append(out, c)
		if max > 0 && len(out) == max {
			break
		}
	}
	return out
}

// Refs implements Source.
func (d *Demo) Refs(context.Context) ([]git.Ref, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	head := d.reach([]string{d.refs["refs/heads/"+d.head]})
	var out []git.Ref
	for name, id := range d.refs {
		r := git.Ref{Name: name, ID: id, Commit: id, Type: "commit", Time: d.byID[id].Time, Subject: d.byID[id].Subject, HasAB: true}
		r.Kind, r.Short = git.Classify(name)
		if r.Kind == git.Tag {
			r.ID, r.Type = fakeID("tag", name), "tag"
		}
		mine := d.reach([]string{id})
		for c := range mine {
			if !head[c] {
				r.Ahead++
			}
		}
		for c := range head {
			if !mine[c] {
				r.Behind++
			}
		}
		if r.Kind == git.Branch {
			if up, ok := d.refs["refs/remotes/origin/"+r.Short]; ok {
				r.Upstream = "origin/" + r.Short
				theirs := d.reach([]string{up})
				for c := range mine {
					if !theirs[c] {
						r.Track.Ahead++
					}
				}
				for c := range theirs {
					if !mine[c] {
						r.Track.Behind++
					}
				}
			}
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Reflog implements Source.
func (d *Demo) Reflog(_ context.Context, max int) ([]git.ReflogEntry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := append([]git.ReflogEntry(nil), d.reflog...)
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	return out, nil
}

// Unreachable implements Source.
func (d *Demo) Unreachable(_ context.Context, ids []string) (map[string]bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	reach := d.reach(d.tips())
	lost := map[string]bool{}
	for _, id := range ids {
		if _, ok := d.byID[id]; ok && !reach[id] {
			lost[id] = true
		}
	}
	return lost, nil
}

// RevList implements Source.
func (d *Demo) RevList(_ context.Context, q Query) ([]git.Commit, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	in, ex := d.reach(q.Include), d.reach(q.Exclude)
	var out []git.Commit
	for _, c := range d.commits {
		if in[c.ID] && !ex[c.ID] {
			out = append(out, c.Commit)
			if q.Max > 0 && len(out) == q.Max {
				break
			}
		}
	}
	return out, nil
}

// MergeBase implements Source: the newest common ancestor.
func (d *Demo) MergeBase(_ context.Context, a, b string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ra, rb := d.reach([]string{a}), d.reach([]string{b})
	for _, c := range d.commits {
		if ra[c.ID] && rb[c.ID] {
			return c.ID, nil
		}
	}
	return "", nil
}

// RebasePicks implements Source.
func (d *Demo) RebasePicks(ctx context.Context, upstream, head string) ([]git.Commit, bool, error) {
	cs, _ := d.RevList(ctx, Query{Include: []string{head}, Exclude: []string{upstream}})
	var out []git.Commit
	for i := len(cs) - 1; i >= 0; i-- {
		if len(cs[i].Parents) <= 1 {
			out = append(out, cs[i])
		}
	}
	return out, true, nil
}

// PatchIDs implements Source: the demo's commits each make their own
// change, so each has its own id.
func (d *Demo) PatchIDs(ctx context.Context, q Query) (map[string]string, error) {
	cs, err := d.RevList(ctx, q)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, c := range cs {
		if len(c.Parents) <= 1 {
			out[c.ID] = "patch-" + c.ID
		}
	}
	return out, nil
}

// Pick implements Source: the demo's commits each change their own files,
// so a pick is empty only when onto already contains the commit.
func (d *Demo) Pick(_ context.Context, onto, commit string) (Pick, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return Pick{Empty: d.reach([]string{onto})[commit]}, nil
}

// Merge implements Source: the demo's branches change different files.
func (d *Demo) Merge(context.Context, string, string) (Pick, error) { return Pick{}, nil }

// ConflictBases implements Source: the demo has no conflicts.
func (d *Demo) ConflictBases(context.Context, string) ([]git.Conflict, error) { return nil, nil }

// Config implements Source: the demo has no configuration.
func (d *Demo) Config(context.Context, string) (string, error) { return "", nil }

// Abbrev implements Source.
func (d *Demo) Abbrev(_ context.Context, id string) (string, error) {
	if len(id) < 7 {
		return id, nil
	}
	return id[:7], nil
}

// Object implements Source.
func (d *Demo) Object(_ context.Context, id string) (git.Object, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.byID[id]; ok {
		return git.Object{ID: id, Type: "commit", Size: int64(len(c.body)), Body: c.body}, nil
	}
	return git.Object{}, fmt.Errorf("object %s not found", git.Short(id))
}

// Tree implements Source: the root tree of a commit lists the project's
// top level, whose ids change with the commits that touch them.
func (d *Demo) Tree(_ context.Context, id string) ([]git.TreeEntry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var c *demoCommit
	for _, x := range d.commits {
		if x.tree == id {
			c = x
		}
	}
	if c == nil {
		return nil, fmt.Errorf("tree %s not found", git.Short(id))
	}
	// Every file and directory any ancestor added, versioned by the newest
	// ancestor that touched it.
	reach := d.reach([]string{c.ID})
	top := map[string]string{}
	dirs := map[string]bool{}
	for i := len(d.commits) - 1; i >= 0; i-- {
		x := d.commits[i]
		if !reach[x.ID] {
			continue
		}
		for _, ch := range x.changes {
			name, _, dir := strings.Cut(ch.Path, "/")
			top[name] = fakeID("entry", name, x.ID)
			dirs[name] = dir
		}
	}
	var out []git.TreeEntry
	for name, eid := range top {
		e := git.TreeEntry{Mode: "100644", Type: "blob", ID: eid, Name: name, Size: int64(200 + 37*len(name)*len(name))}
		if dirs[name] {
			e.Mode, e.Type, e.Size = "040000", "tree", -1
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Changes implements Source: a commit against its first parent, or for
// any other from, every file the commits between them touched.
func (d *Demo) Changes(_ context.Context, from, to string) ([]git.Change, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.byID[to]
	if !ok {
		return nil, fmt.Errorf("commit %s not found", git.Short(to))
	}
	if from == "" || len(c.Parents) > 0 && c.Parents[0] == from {
		return c.changes, nil
	}
	if _, ok := d.byID[from]; !ok {
		return nil, fmt.Errorf("commit %s not found", git.Short(from))
	}
	// Either side's own commits: what one has and the other lacks.
	a, b := d.reach([]string{from}), d.reach([]string{to})
	byPath := map[string]git.Change{}
	for i := len(d.commits) - 1; i >= 0; i-- {
		x := d.commits[i]
		if a[x.ID] == b[x.ID] {
			continue
		}
		for _, ch := range x.changes {
			if prev, ok := byPath[ch.Path]; ok {
				ch.OldID, ch.OldMode = prev.OldID, prev.OldMode
				if prev.Status == 'A' {
					ch.Status = 'A'
				}
			}
			byPath[ch.Path] = ch
		}
	}
	out := make([]git.Change, 0, len(byPath))
	for _, ch := range byPath {
		out = append(out, ch)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// ChangeDiff implements Source: the demo keeps no file contents, so it
// makes up a small diff that fits the change and the commit's subject.
func (d *Demo) ChangeDiff(_ context.Context, _, to string, ch git.Change, _ DiffOptions) (git.FileDiff, error) {
	d.mu.Lock()
	c, ok := d.byID[to]
	d.mu.Unlock()
	if !ok {
		return git.FileDiff{}, fmt.Errorf("commit %s not found", git.Short(to))
	}
	return git.ParseDiff([]byte(demoDiff(ch, c.Subject))), nil
}

func demoDiff(ch git.Change, subject string) string {
	old, path := ch.Path, ch.Path
	if ch.OldPath != "" {
		old = ch.OldPath
	}
	comment := "// "
	switch {
	case strings.HasSuffix(path, ".md"), strings.HasSuffix(path, ".txt"):
		comment = ""
	case strings.HasSuffix(path, ".css"):
		comment = "/* "
	case strings.HasSuffix(path, ".mod"), strings.HasSuffix(path, ".yml"), path == "LICENSE":
		comment = "# "
	}
	head := fmt.Sprintf("diff --git a/%s b/%s\n", old, path)
	switch ch.Status {
	case 'A':
		return head + "new file mode 100644\n--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1,3 @@\n+" + comment + subject + "\n+\n+" + comment + "(new in this commit)\n"
	case 'D':
		return head + "deleted file mode 100644\n--- a/" + old + "\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-" + comment + "no longer needed\n-\n"
	case 'R':
		return head + fmt.Sprintf("similarity index %d%%\nrename from %s\nrename to %s\n", ch.Score, old, path)
	}
	return head + "--- a/" + old + "\n+++ b/" + path + "\n@@ -8,6 +8,7 @@\n \n " + comment + "…\n-" + comment + "TODO: " + strings.ToLower(subject) + "\n+" + comment + subject + "\n+" + comment + "(changed in this commit)\n \n"
}

// Status implements Source.
func (d *Demo) Status(context.Context) (git.Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := git.Status{OID: d.refs["refs/heads/main"], Head: d.head, Upstream: "origin/main", Ahead: 2, Behind: 1, HasAB: true}
	for _, f := range d.files {
		st.Files = append(st.Files, f.st)
	}
	return st, nil
}

func (d *Demo) file(path string) *demoFile {
	for i := range d.files {
		if d.files[i].st.Path == path {
			return &d.files[i]
		}
	}
	return nil
}

// Diff implements Source.
func (d *Demo) Diff(_ context.Context, f git.FileStatus, staged bool, _ DiffOptions) (git.FileDiff, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	df := d.file(f.Path)
	if df == nil {
		return git.FileDiff{}, nil
	}
	if staged {
		return git.ParseDiff([]byte(df.staged)), nil
	}
	return git.ParseDiff([]byte(df.unstaged)), nil
}

// HashWork implements Source.
func (d *Demo) HashWork(_ context.Context, path string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if df := d.file(path); df != nil {
		return df.work, nil
	}
	return "", nil
}

// Stage implements Source: the whole unstaged diff joins the staged one.
func (d *Demo) Stage(_ context.Context, f git.FileStatus) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	df := d.file(f.Path)
	if df == nil || !df.st.HasUnstaged() {
		return nil
	}
	switch {
	case df.st.Kind == git.Untracked:
		df.st = git.FileStatus{Path: f.Path, Kind: git.Tracked, Staged: 'A', Unstaged: '.', ModeHead: "000000",
			ModeIndex: "100644", ModeWork: "100644", IDHead: strings.Repeat("0", 40), IDIndex: df.work}
	case df.st.Unstaged == 'D':
		df.st.Staged, df.st.ModeIndex, df.st.IDIndex = 'D', "000000", strings.Repeat("0", 40)
	default:
		if df.st.Staged == '.' {
			df.st.Staged = 'M'
		}
		df.st.IDIndex = df.work
	}
	df.st.Unstaged = '.'
	df.staged = joinDiffs(df.staged, df.unstaged)
	df.unstaged = ""
	d.stamp++
	return nil
}

// Unstage implements Source.
func (d *Demo) Unstage(_ context.Context, f git.FileStatus) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	df := d.file(f.Path)
	if df == nil || !df.st.HasStaged() {
		return nil
	}
	switch {
	case df.st.Staged == 'A' && df.st.Unstaged == '.':
		df.st = git.FileStatus{Path: f.Path, Kind: git.Untracked, Staged: '?', Unstaged: '?'}
	case df.st.Kind == git.Renamed:
		return fmt.Errorf("the demo cannot split a rename") // keeps the demo simple
	default:
		df.st.Unstaged = df.st.Staged
		if df.st.Staged == 'D' {
			df.st.ModeIndex = df.st.ModeHead
		}
		df.st.Staged = '.'
		df.st.IDIndex = df.st.IDHead
	}
	df.unstaged = joinDiffs(df.staged, df.unstaged)
	df.staged = ""
	d.stamp++
	return nil
}

// joinDiffs puts the hunks of b after a's, under a's header.
func joinDiffs(a, b string) string {
	if a == "" {
		return b
	}
	if i := strings.Index(b, "\n@@ "); i >= 0 {
		return a + b[i+1:]
	}
	return a
}

// ApplyCached implements Source: the demo moves the hunk between the
// file's staged and unstaged diffs.
func (d *Demo) ApplyCached(_ context.Context, patch string, reverse bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := git.ParseDiff([]byte(patch))
	if len(p.Hunks) != 1 {
		return fmt.Errorf("patch has %d hunks", len(p.Hunks))
	}
	for i := range d.files {
		df := &d.files[i]
		from, to := &df.unstaged, &df.staged
		if reverse {
			from, to = to, from
		}
		fd := git.ParseDiff([]byte(*from))
		for j, h := range fd.Hunks {
			if h.Header != p.Hunks[0].Header {
				continue
			}
			rest := fd
			rest.Hunks = append(append([]git.Hunk(nil), fd.Hunks[:j]...), fd.Hunks[j+1:]...)
			*to = joinDiffs(*to, fd.Patch(j))
			*from = render(rest)
			sync := func(diff string) byte {
				if diff == "" {
					return '.'
				}
				return 'M'
			}
			df.st.Staged, df.st.Unstaged = sync(df.staged), sync(df.unstaged)
			d.stamp++
			return nil
		}
	}
	return fmt.Errorf("patch does not apply")
}

func render(d git.FileDiff) string {
	if len(d.Hunks) == 0 {
		return ""
	}
	var b strings.Builder
	for _, l := range d.Header {
		b.WriteString(l + "\n")
	}
	for _, h := range d.Hunks {
		b.WriteString(h.Header + "\n")
		for _, l := range h.Lines {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// CreateBranch implements Source.
func (d *Demo) CreateBranch(_ context.Context, name, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.byID[id]; !ok {
		return fmt.Errorf("commit %s not found", git.Short(id))
	}
	if _, ok := d.refs["refs/heads/"+name]; ok {
		return fmt.Errorf("a branch named %q already exists", name)
	}
	d.refs["refs/heads/"+name] = id
	d.stamp++
	return nil
}
