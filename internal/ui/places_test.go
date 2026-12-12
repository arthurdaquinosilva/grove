package ui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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
