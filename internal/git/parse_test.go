package git

import (
	"fmt"
	"strings"
	"testing"
)

const (
	idA = "1111111111111111111111111111111111111111"
	idB = "2222222222222222222222222222222222222222"
)

func TestParseLog(t *testing.T) {
	in := idA + "\x00" + idB + "\x00Ana\x00a@x\x001700000000\x00subject one\x00" +
		idB + "\x00\x00Ben\x00b@x\x00bad\x00\x00"
	cs, err := ParseLog([]byte(in))
	if err != nil || len(cs) != 2 {
		t.Fatalf("%v %v", cs, err)
	}
	if cs[0].Parents[0] != idB || cs[0].Time.Unix() != 1700000000 || cs[1].Parents != nil || !cs[1].Time.IsZero() {
		t.Errorf("%+v", cs)
	}
	if _, err := ParseLog([]byte("nope\x00x")); err == nil {
		t.Error("garbage should not parse")
	}
}

func TestParseRefs(t *testing.T) {
	in := "refs/heads/main\x00" + idA + "\x00\x00commit\x00origin/main\x00ahead 1, behind 2\x001700000000\x003 4\x00fix it\n" +
		"refs/tags/v1\x00" + idB + "\x00" + idA + "\x00tag\x00\x00\x001700000000\x000 7\x00release\n" +
		"garbage line\n"
	rs := ParseRefs([]byte(in))
	if len(rs) != 2 {
		t.Fatalf("%+v", rs)
	}
	m := rs[0]
	if m.Kind != Branch || m.Short != "main" || m.Track != (Track{Ahead: 1, Behind: 2}) || m.Ahead != 3 || m.Behind != 4 || !m.HasAB {
		t.Errorf("main: %+v", m)
	}
	if v := rs[1]; v.Kind != Tag || v.Commit != idA || v.ID != idB {
		t.Errorf("tag: %+v", v)
	}
	if ParseTrack("gone") != (Track{Gone: true}) || ParseTrack("behind 3") != (Track{Behind: 3}) {
		t.Error("track")
	}
}

func TestParseReflog(t *testing.T) {
	in := idA + "\x00HEAD@{1700000000}\x00checkout: moving from a to b\x00subj\x00" + idB + "\x00HEAD@{1600000000}\x00commit (initial): first\x00first\x00"
	es, err := ParseReflog([]byte(in))
	if err != nil || len(es) != 2 {
		t.Fatal(es, err)
	}
	if es[0].Action != "checkout" || es[0].Message != "moving from a to b" || es[1].Index != 1 || es[1].Time.Unix() != 1600000000 {
		t.Errorf("%+v", es)
	}
}

func TestParseStatus(t *testing.T) {
	z := strings.Repeat("0", 40)
	in := strings.Join([]string{
		"# branch.oid " + idA, "# branch.head main", "# branch.upstream origin/main", "# branch.ab +2 -1",
		"1 MM N... 100644 100644 100644 " + idA + " " + idB + " a file.txt",
		"2 R. N... 100644 100644 100644 " + idA + " " + idA + " R100 new name", "old name",
		"u UU N... 100644 100644 100644 100644 " + idA + " " + idB + " " + z + " conflict.go",
		"? untracked dir/x",
		"! ignored",
	}, "\x00") + "\x00"
	st := ParseStatus([]byte(in))
	if st.OID != idA || st.Head != "main" || st.Ahead != 2 || st.Behind != 1 || len(st.Files) != 5 {
		t.Fatalf("%+v", st)
	}
	f := st.Files
	if f[0].Path != "a file.txt" || !f[0].HasStaged() || !f[0].HasUnstaged() || f[0].IDIndex != idB {
		t.Errorf("tracked: %+v", f[0])
	}
	if f[1].Path != "new name" || f[1].OldPath != "old name" || f[1].HasUnstaged() {
		t.Errorf("renamed: %+v", f[1])
	}
	if !f[2].Conflicted() || f[3].Path != "untracked dir/x" || f[4].Kind != Ignored {
		t.Errorf("others: %+v", f[2:])
	}
}

func TestParseDiffTree(t *testing.T) {
	z := strings.Repeat("0", 40)
	in := ":000000 100644 " + z + " " + idA + " A\x00new\x00:100644 100644 " + idA + " " + idB + " R087\x00old\x00renamed\x00"
	cs := ParseDiffTree([]byte(in))
	if len(cs) != 2 || cs[0].Status != 'A' || cs[1].Score != 87 || cs[1].OldPath != "old" || cs[1].Path != "renamed" {
		t.Errorf("%+v", cs)
	}
}

func TestParseLsTree(t *testing.T) {
	in := "100644 blob " + idA + "     123\tREADME.md\x00040000 tree " + idB + "       -\tinternal\x00"
	es := ParseLsTree([]byte(in))
	if len(es) != 2 || es[0].Size != 123 || es[1].Size != -1 || es[1].Type != "tree" {
		t.Errorf("%+v", es)
	}
}

const sampleDiff = `diff --git a/f b/f
index 1..2 100644
--- a/f
+++ b/f
@@ -1,3 +1,4 @@ func x
 a
-b
+B
+c

@@ -10 +11,0 @@
-gone
\ No newline at end of file
`

func TestParseDiff(t *testing.T) {
	d := ParseDiff([]byte(sampleDiff))
	if len(d.Header) != 4 || len(d.Hunks) != 2 {
		t.Fatalf("%+v", d)
	}
	h := d.Hunks[0]
	if h.OldStart != 1 || h.OldLines != 3 || h.NewLines != 4 || h.Added() != 2 || h.Removed() != 1 || len(h.Lines) != 5 {
		t.Errorf("hunk 0: %+v", h)
	}
	if h := d.Hunks[1]; h.OldLines != 1 || h.NewLines != 0 || len(h.Lines) != 2 {
		t.Errorf("hunk 1: %+v", h)
	}
	if p := d.Patch(1); !strings.HasPrefix(p, "diff --git") || strings.Contains(p, "+B") || !strings.HasSuffix(p, "of file\n") {
		t.Errorf("patch:\n%s", p)
	}
	if d.Patch(5) != "" {
		t.Error("patch out of range")
	}
	if b := ParseDiff([]byte("diff --git a/x b/x\nBinary files a/x and b/x differ\n")); !b.Binary {
		t.Error("binary")
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string][3]int{
		"git version 2.54.0 (Apple Git-157)": {2, 54, 0},
		"git version 2.39.5":                 {2, 39, 5},
		"git version 2.45.0.windows.1":       {2, 45, 0},
		"git version 2.47.0-rc1":             {2, 47, 0},
	} {
		if got, ok := ParseVersion(in); !ok || got != want {
			t.Errorf("%q: %v %v", in, got, ok)
		}
	}
	if _, ok := ParseVersion("hub version 2.14"); ok {
		t.Error("not git")
	}
	if !Older([3]int{2, 22, 9}, MinVersion) || Older([3]int{2, 23, 0}, MinVersion) {
		t.Error("Older")
	}
}

func TestParseMergeTree(t *testing.T) {
	tree, cs := ParseMergeTree([]byte(idA + "\x00a.txt\x00b c.txt\x00\x00"))
	if tree != idA || len(cs) != 2 || cs[1] != "b c.txt" {
		t.Errorf("%s %q", tree, cs)
	}
	if tree, cs := ParseMergeTree([]byte(idB + "\x00")); tree != idB || cs != nil {
		t.Errorf("clean: %s %q", tree, cs)
	}
}

// The parsers read whatever git prints, and repositories are hostile: no
// input may make them panic.
func TestParseRemotes(t *testing.T) {
	in := "remote.origin.url\ngit@github.com:a/b.git\x00remote.my.fork.url\nhttps://x/y\x00remote.my.fork.pushurl\nssh://push\x00junk\x00"
	got := ParseRemotes([]byte(in))
	want := []RemoteConfig{{"origin", "git@github.com:a/b.git", "git@github.com:a/b.git"}, {"my.fork", "https://x/y", "ssh://push"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v\nwant %v", got, want)
	}
}

func FuzzParsers(f *testing.F) {
	f.Add([]byte(sampleDiff))
	f.Add([]byte("1 MM N... 100644 100644 100644 a b c\x002 R. x\x00"))
	f.Add([]byte(":100644 100644 a b R1\x00x\x00"))
	f.Add([]byte("worktree /a\nHEAD " + idA + "\nbranch refs/heads/x\n\nworktree /b\nbare\n"))
	f.Add([]byte("160000 " + idA + " 0\tsub\x00submodule.a.b.path\nsub\x00"))
	f.Add([]byte("refs/heads/x\x00" + idA + "\x00\x00commit\x00\x00ahead -1\x00\x00-1 2\x00s"))
	f.Add([]byte(idA + " 1 1 1\nauthor A\nprevious " + idA + " p\n\tx\n"))
	f.Add([]byte("\x1e\x00" + idA + "\x00\x00a\x00e\x001\x00s\x00\ndiff --git a/x b/x\n@@ -1 +1 @@\n-a\n+b\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		ParseLog(b)
		ParseRefs(b)
		ParseReflog(b)
		ParseStatus(b)
		ParseDiffTree(b)
		ParseLsTree(b)
		ParseBatchCheck(string(b))
		d := ParseDiff(b)
		for i := range d.Hunks {
			d.Patch(i)
			d.PatchLines(i, map[int]bool{0: true, 1: true, 3: true}, false)
			d.PatchLines(i, map[int]bool{2: true}, true)
		}
		d.Select(map[int]map[int]bool{0: {0: true, 2: true}, 1: {1: true}}, false)
		d.Select(map[int]map[int]bool{0: {1: true}, 1: {0: true, 2: true}}, true)
		ParseTrack(string(b))
		ParseMergeTree(b)
		ParseVersion(string(b))
		ParseRemotes(b)
		ParseWorktrees(b)
		ParseGitlinks(b)
		ParseSubmoduleConfig(b)
		ParseBlameCommits(b)
		ParseBlame(b)
		ParseLineLog(b)
		ParsePatchIDs(b)
		lines := strings.Split(string(b), "\n")
		for _, c := range ParseConflicts(lines) {
			Resolve(lines, c, "both")
		}
	})
}

func TestParseConflicts(t *testing.T) {
	text := "a\n<<<<<<< HEAD\nours 1\nours 2\n||||||| base\nbase\n=======\ntheirs\n>>>>>>> feature\nb\n<<<<<<< HEAD\nx\n=======\n>>>>>>> other\n<<<<<<< broken\nno end\n"
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	cs := ParseConflicts(lines)
	if len(cs) != 2 {
		t.Fatalf("%d conflicts: %+v", len(cs), cs)
	}
	c := cs[0]
	if fmt.Sprintf("%v %v %v %s %s", c.Ours, c.Base, c.Theirs, c.OursLabel, c.TheirsLabel) != "[ours 1 ours 2] [base] [theirs] HEAD feature" {
		t.Errorf("%+v", c)
	}
	if len(cs[1].Theirs) != 0 || cs[1].TheirsLabel != "other" {
		t.Errorf("%+v", cs[1])
	}
	got := strings.Join(Resolve(lines, c, "both"), "\n")
	if !strings.HasPrefix(got, "a\nours 1\nours 2\ntheirs\nb\n<<<<<<< HEAD") {
		t.Errorf("both:\n%s", got)
	}
	if got := Resolve(lines, cs[1], "theirs"); len(got) != len(lines)-4 {
		t.Errorf("theirs: %d lines", len(got))
	}
	if ParseConflicts([]string{"<<<<<<<< not a marker", "=======", ">>>>>>>"}) != nil {
		t.Error("an 8-character marker")
	}
}

func TestParsePlaces(t *testing.T) {
	wt := ParseWorktrees([]byte("worktree /r\nHEAD " + idA + "\nbranch refs/heads/main\n\nworktree /r-fix\nHEAD " + idA +
		"\ndetached\nlocked on a usb disk\n\nworktree /gone\nHEAD " + idA + "\nbranch refs/heads/x/y\nprunable gitdir file points to non-existent location\n\n"))
	if len(wt) != 3 || wt[0].Branch != "main" || wt[0].Head != idA || !wt[1].Detached || !wt[1].Locked || wt[1].Reason != "on a usb disk" ||
		wt[2].Branch != "x/y" || !wt[2].Prunable {
		t.Errorf("%+v", wt)
	}
	z := ParseWorktrees([]byte("worktree /a b\x00bare\x00\x00worktree /c\nd\x00HEAD " + idA + "\x00detached\x00\x00"))
	if len(z) != 2 || z[0].Path != "/a b" || !z[0].Bare || z[1].Path != "/c\nd" {
		t.Errorf("-z: %+v", z)
	}
	gl := ParseGitlinks([]byte("100644 " + idA + " 0\tfile\x00160000 " + idA + " 0\tlib/sub\x00160000 " + idA + " 1\tlib/sub\x00"))
	if len(gl) != 1 || gl[0].Path != "lib/sub" || gl[0].ID != idA {
		t.Errorf("gitlinks: %+v", gl)
	}
	names, path, url := ParseSubmoduleConfig([]byte("submodule.lib/sub.path\nlib/sub\x00submodule.lib/sub.url\nhttps://x/sub.git\x00submodule.v1.0.path\nv1\x00"))
	if fmt.Sprint(names) != "[lib/sub v1.0]" || path["lib/sub"] != "lib/sub" || url["lib/sub"] != "https://x/sub.git" || path["v1.0"] != "v1" {
		t.Errorf("config: %v %v %v", names, path, url)
	}
}

func TestParseBlameCommits(t *testing.T) {
	idB := strings.Repeat("b", 40)
	out := idA + " 3 3 2\nauthor A\nfilename f\n\tline three\n" + idA + " 4 4\n\tline four\n" + idB + " 9 5 1\nauthor B\nsummary 1 2 3\nfilename f\n\tline five\n" +
		"\t" + strings.Repeat("c", 40) + " 1 2\n"
	if got := fmt.Sprint(ParseBlameCommits([]byte(out))); got != fmt.Sprint([]string{idA, idB}) {
		t.Errorf("%s", got)
	}
}
