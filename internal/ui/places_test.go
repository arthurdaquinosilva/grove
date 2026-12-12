package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/recent"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

func TestWorktreeAddOpenRemove(t *testing.T) {
	s := newSandbox(t)
	s.commit("a", "a\n", "first")
	m := s.model()
	m = press(m, "3", "]", "]", "]", "]")
	if m.(Model).branchTab != subWorktrees || len(m.(Model).worktrees) != 1 {
		t.Fatalf("worktrees: tab %d, %+v", m.(Model).branchTab, m.(Model).worktrees)
	}
	m = press(m, "n")
	m = typeText(m, "side")
	m = press(m, "enter", "enter")
	noFailure(t, m)
	wts := m.(Model).worktrees
	if len(wts) != 2 || wts[1].Branch != "side" {
		t.Fatalf("after n: %+v", wts)
	}
	dir := wts[1].Path
	// space opens it in grove: HEAD is on side there.
	m = press(m, "down", "space")
	if !strings.HasSuffix(m.(Model).info.Root, filepath.Base(dir)) || m.(Model).info.Branch != "side" {
		t.Fatalf("opened %+v", m.(Model).info)
	}
	// Back in the main one, remove it.
	m = press(m, "3")
	for m.(Model).branchTab != subWorktrees {
		m = press(m, "]")
	}
	m = press(m, "space")
	if m.(Model).info.Branch != "main" {
		t.Fatalf("back: %+v", m.(Model).info)
	}
	m = press(m, "3")
	for m.(Model).branchTab != subWorktrees {
		m = press(m, "]")
	}
	m = press(m, "down", "d", "d")
	noFailure(t, m)
	if n := len(m.(Model).worktrees); n != 1 {
		t.Fatalf("%d worktrees after removing", n)
	}
}

func TestSubmoduleOpenAndBack(t *testing.T) {
	sub := newSandbox(t)
	sub.commit("lib.txt", "v1\n", "lib v1")
	s := newSandbox(t)
	s.commit("a", "a\n", "first")
	s.git("-c", "protocol.file.allow=always", "submodule", "add", "-q", sub.dir, "lib")
	s.git("commit", "-q", "-m", "add lib")
	var m tea.Model = s.model()
	m = press(m, "3", "[")
	subs := m.(Model).submodules
	if len(subs) != 1 || subs[0].Path != "lib" || subs[0].Head != subs[0].Recorded || subs[0].URL != sub.dir {
		t.Fatalf("submodules: %+v", subs)
	}
	if !strings.Contains(view(m), "= recorded") {
		t.Fatal("state not shown")
	}
	// Move the submodule: grove says so, u puts it back.
	sub.commit("lib.txt", "v2\n", "lib v2")
	lib := filepath.Join(s.dir, "lib")
	if out, err := exec.Command("git", "-C", lib, "-c", "protocol.file.allow=always", "pull", "-q", "origin", "main").CombinedOutput(); err != nil {
		t.Fatalf("pull in the submodule: %v %s", err, out)
	}
	m = press(m, "R")
	if !strings.Contains(view(m), "moved") {
		t.Fatal("a moved submodule is not marked")
	}
	m = press(m, "u")
	noFailure(t, m)
	if subs := m.(Model).submodules; subs[0].Head != subs[0].Recorded {
		t.Fatalf("u did not check out the recorded commit: %+v", subs[0])
	}
	// space opens it, with the superproject in the header; esc returns.
	m = press(m, "space")
	if m.(Model).info.Name != "lib" || len(m.(Model).parents) != 1 {
		t.Fatalf("opened %+v", m.(Model).info)
	}
	if top := strings.Split(view(m), "\n")[1]; !strings.Contains(top, "› lib") {
		t.Fatalf("header: %q", top)
	}
	m = press(m, "esc")
	if m.(Model).info.Root != s.dir && !samePath(m.(Model).info.Root, s.dir) || len(m.(Model).parents) != 0 {
		t.Fatalf("esc: %+v", m.(Model).info)
	}
	if m.(Model).tab != tabBranches || m.(Model).branchTab != subSubmodules {
		t.Fatal("did not come back to the submodules")
	}
}

// patchRepo has a commit "edit" that changes the second and the last
// line of a 30-line file: two hunks.
func patchRepo(t *testing.T) *sandbox {
	s := newSandbox(t)
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, "line "+string(rune('a'+i%26)))
	}
	s.commit("f.txt", strings.Join(lines, "\n")+"\n", "base")
	lines[1], lines[29] = "top changed", "end changed"
	s.commit("f.txt", strings.Join(lines, "\n")+"\n", "edit")
	s.commit("g.txt", "g\n", "after")
	return s
}

// toEdit opens the files of the commit "edit" and focuses f.txt's diff.
func toEdit(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	m = press(m, "1", "down", "enter", "enter")
	if !m.(Model).cfiles[tabGraph].focus {
		t.Fatal("the diff is not focused")
	}
	return m
}

func TestPatchRemoveFromCommit(t *testing.T) {
	s := patchRepo(t)
	m := toEdit(t, s.model())
	// The first changed line is the top's removal, then its addition.
	m = press(m, "space", "down", "space")
	if p := m.(Model).patch; p == nil || p.files["f.txt"].lines() != 2 {
		t.Fatalf("patch: %+v", m.(Model).patch)
	}
	if !strings.Contains(view(m), "●") {
		t.Fatal("the picked lines are not marked")
	}
	m = press(m, "ctrl+p", "d")
	noFailure(t, m)
	if m.(Model).patch != nil {
		t.Fatal("the patch stayed after it was used")
	}
	if got := s.git("log", "--format=%s"); got != "after\nedit\nbase" {
		t.Fatalf("history: %q", got)
	}
	edit := s.git("show", "HEAD~1:f.txt")
	if strings.Contains(edit, "top changed") || !strings.Contains(edit, "end changed") {
		t.Fatalf("edit now:\n%s", edit)
	}
	if st := s.git("status", "--porcelain"); st != "" {
		t.Fatalf("status: %q", st)
	}
}

func TestPatchToNewCommitAndWorkTree(t *testing.T) {
	s := patchRepo(t)
	m := toEdit(t, s.model())
	// a picks the hunk the cursor is in: the top one.
	m = press(m, "a", "ctrl+p", "n")
	if m.(Model).commit == nil {
		t.Fatal("no commit box for the new commit")
	}
	m = press(m, "enter")
	noFailure(t, m)
	if got := s.git("log", "--format=%s"); got != "after\nedit (part)\nedit\nbase" {
		t.Fatalf("history: %q", got)
	}
	if s.git("show", "HEAD~2:f.txt") == s.git("show", "HEAD~1:f.txt") {
		t.Fatal("the new commit changes nothing")
	}
	// A whole file picked from the list, applied in reverse to the work
	// tree: g.txt goes.
	m = press(m, "esc", "esc", "esc", "1", "<", "enter", "space", "ctrl+p", "r")
	noFailure(t, m)
	if st := s.git("status", "--porcelain"); st != "D g.txt" && st != " D g.txt" {
		t.Fatalf("status after the reverse apply: %q", st)
	}
}

func TestRecentRepositories(t *testing.T) {
	a, b := newSandbox(t), newSandbox(t)
	a.commit("a", "a\n", "in a")
	b.commit("b", "b\n", "in b")
	file := filepath.Join(t.TempDir(), "recent")
	recent.Add(file, b.dir)
	src, info, err := repo.Open(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	recent.Add(file, info.Root)
	var m tea.Model = New(Options{Source: src, Interval: -1, Settle: -1, RecentFile: file})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = run(m, m.(Model).Init())
	m = press(m, "ctrl+r")
	if mn := m.(Model).menu; mn == nil || len(mn.items) != 1 {
		t.Fatalf("menu: %+v", m.(Model).menu)
	}
	m = press(m, "1")
	if m.(Model).info.Name != filepath.Base(b.dir) || m.(Model).commits[0].Subject != "in b" {
		t.Fatalf("opened %+v", m.(Model).info)
	}
	if got := recent.Load(file); len(got) != 2 || !samePath(got[0], b.dir) {
		t.Fatalf("list: %v", got)
	}
	// Outside a repository, ctrl+r still opens one.
	m = New(Options{Interval: -1, Settle: -1, RecentFile: file})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if !strings.Contains(view(m), "ctrl+r") {
		t.Fatal("the not-a-repository card does not offer ctrl+r")
	}
	m = press(m, "ctrl+r")
	if !strings.Contains(view(m), "Recent repositories") {
		t.Fatal("no menu outside a repository")
	}
	m = press(m, "2")
	if m.(Model).src == nil || m.(Model).commits[0].Subject != "in a" {
		t.Fatal("did not open the repository")
	}
}

func TestCoAuthorAndSetAuthor(t *testing.T) {
	s := newSandbox(t)
	s.commit("a", "a\n", "first")
	s.commit("b", "b\n", "second")
	m := s.model()
	m = press(m, "1", "down", "a", "c")
	m = typeText(m, "Ana Lima <ana@x.io>")
	m = press(m, "enter")
	noFailure(t, m)
	if got := s.git("log", "-1", "--skip=1", "--format=%B"); got != "first\n\nCo-authored-by: Ana Lima <ana@x.io>" {
		t.Fatalf("message: %q", got)
	}
	m = press(m, "1", "<", "a", "s")
	mm := m.(Model)
	p := *mm.prompt
	p.in.SetValue("")
	mm.prompt = &p
	m = typeText(mm, "Ben <ben@x.io>")
	m = press(m, "enter")
	noFailure(t, m)
	if got := s.git("log", "--format=%an"); got != "Ben\nt" {
		t.Fatalf("authors: %q", got)
	}
}

func TestChangesTree(t *testing.T) {
	s := newSandbox(t)
	s.commit("top.txt", "x\n", "first")
	for _, p := range []string{"src/a.go", "src/b.go", "src/deep/c.go"} {
		if err := os.MkdirAll(filepath.Join(s.dir, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		s.write(p, p+"\n")
	}
	s.write("top.txt", "changed\n")
	m := s.model()
	m = press(m, "2", "`")
	var got []string
	for _, r := range m.(Model).changeRows() {
		got = append(got, strings.Repeat(".", r.depth)+r.name)
	}
	if strings.Join(got, " ") != "src .deep ..c.go .a.go .b.go top.txt" {
		t.Fatalf("rows: %v", got)
	}
	if !strings.Contains(view(m), "▾ src/") {
		t.Fatal("the tree is not drawn")
	}
	// space on src/ stages everything in it.
	m = press(m, "space")
	noFailure(t, m)
	if st := s.git("status", "--porcelain"); st != "A  src/a.go\nA  src/b.go\nA  src/deep/c.go\n M top.txt" {
		t.Fatalf("status: %q", st)
	}
	if m.(Model).selectedDir() != "src" {
		t.Fatalf("the selection left src/: %q", m.(Model).selectedDir())
	}
	// enter folds it; space unstages it all.
	m = press(m, "enter")
	if n := len(m.(Model).changeRows()); n != 2 {
		t.Fatalf("%d rows folded", n)
	}
	m = press(m, "space")
	noFailure(t, m)
	if st := s.git("status", "--porcelain", "--untracked-files=all"); !strings.Contains(st, "?? src/a.go") {
		t.Fatalf("status after unstaging: %q", st)
	}
	m = press(m, "`")
	if m.(Model).tree || len(m.(Model).changeRows()) != 4 {
		t.Fatal("` did not go back to the list")
	}
}

func TestFindBaseCommit(t *testing.T) {
	s := newSandbox(t)
	s.commit("a.txt", "one\ntwo\nthree\n", "add a")
	s.commit("b.txt", "uno\ndos\n", "add b")
	s.commit("c.txt", "x\n", "add c")
	// A change to a line "add a" wrote: its base is "add a".
	s.write("a.txt", "one\nTWO\nthree\n")
	m := s.model()
	m = press(m, "2", "ctrl+f")
	mm := m.(Model)
	if mm.tab != tabGraph || mm.commits[mm.panes[tabGraph].cur.Pos].Subject != "add a" {
		t.Fatalf("tab %d, selected %q; note %q", mm.tab, mm.commits[mm.panes[tabGraph].cur.Pos].Subject, mm.note)
	}
	// Lines only added after a line of "add b", staged: its base is "add b".
	s.git("checkout", "--", "a.txt")
	s.write("b.txt", "uno\ndos\ntres\n")
	s.git("add", "b.txt")
	m = press(m, "R", "2", "ctrl+f")
	mm = m.(Model)
	if mm.commits[mm.panes[tabGraph].cur.Pos].Subject != "add b" {
		t.Fatalf("selected %q; note %q", mm.commits[mm.panes[tabGraph].cur.Pos].Subject, mm.note)
	}
	// Changes on two commits' lines: no single base.
	s.write("a.txt", "ONE\ntwo\nthree\n")
	s.git("add", "a.txt")
	m = press(m, "R", "2", "ctrl+f")
	if mm := m.(Model); mm.tab != tabChanges || !mm.noteErr || !strings.Contains(mm.note, "2 commits") {
		t.Fatalf("two bases: tab %d, note %q", mm.tab, mm.note)
	}
}
