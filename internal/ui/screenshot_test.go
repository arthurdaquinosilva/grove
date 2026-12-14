package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/arthurdaquinosilva/tuikit/ansisvg"
	"github.com/arthurdaquinosilva/tuikit/style"
)

// TestScreenshots writes docs/*.svg from the demo repository when
// GROVE_SCREENSHOTS names a directory (make screenshots).
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("GROVE_SCREENSHOTS")
	if dir == "" {
		t.Skip("set GROVE_SCREENSHOTS=dir to write screenshots")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	style.Set("dark")
	shots := []struct{ file, title, keys string }{
		{"graph", "grove: the graph, and a commit as git stores it", "1 down down down down down down down down"},
		{"related", "grove: a commit's history bright, the rest dimmed", "1" + strings.Repeat(" down", 12)},
		{"changes", "grove: HEAD, the index and the work tree", "2 enter"},
		{"branches", "grove: branches, ahead and behind", "3 down down"},
		{"rebase", "grove: what would git rebase do?", "3 ] down r"},
		{"reflog", "grove: the reflog, and a lost commit", "4 down down down down down"},
		{"stash", "grove: the stash", "5"},
		{"diff", "grove: a commit's file, old and new side by side", "1 down enter down enter"},
		{"menu", "grove: reset, with what each kind does", "1 down g"},
		{"blame", "grove: blame: the commit behind each line", "1" + strings.Repeat(" down", 9) + " enter b down down down"},
		{"patch", "grove: lines picked from a commit for a custom patch", "1 down enter down enter space down space down"},
		{"tree", "grove: the changed files as a tree", "2 `"},
		{"worktrees", "grove: worktrees", "3 ] ] ] ]"},
		{"learn", "grove: learn", "6"},
	}
	base := demoModel(150, 42)
	dots := demoModelWith(150, 42, Options{Dots: true}) // the highlight is the dots graph's
	for _, sh := range shots {
		from := base
		if sh.file == "related" {
			from = dots
		}
		m := press(from, strings.Fields(sh.keys)...)
		svg := ansisvg.Render(m.View(), ansisvg.Options{Title: sh.title})
		path := filepath.Join(dir, sh.file+".svg")
		if err := os.WriteFile(path, []byte(svg), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Log("wrote", path)
	}
}
