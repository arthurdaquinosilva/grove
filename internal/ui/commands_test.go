package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/config"
	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
)

func configModel(opts Options) tea.Model {
	opts.Version, opts.Source, opts.Now, opts.Interval, opts.Settle = "test", repo.NewDemo(), clock, -1, -1
	var m tea.Model = New(opts)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	m = run(m, m.Init())
	return run(m, m.(Model).ensure())
}

// ! lists the config file's commands with the selection filled in; one
// that needs what is not selected is shown but cannot run.
func TestCommandsMenu(t *testing.T) {
	m := configModel(Options{Commands: []config.Command{{Key: "l", Line: "git show {short} # on {branch}"}, {Key: "v", Line: "vim {file}"}}})
	m = press(m, "1", "!")
	mm := m.(Model)
	if mm.menu == nil {
		t.Fatalf("no menu:\n%s", view(m))
	}
	short := git.Short(mm.info.Head)
	v := view(m)
	if !strings.Contains(v, "git show "+short+" # on main") {
		t.Errorf("the command is not filled in:\n%s", v)
	}
	if !strings.Contains(v, "select a file first") {
		t.Errorf("{file} with no file selected is not refused:\n%s", v)
	}
	if s, err := mm.expand("x {commit} {unknown} {root}"); err != nil || !strings.Contains(s, mm.info.Head) || !strings.Contains(s, "{unknown}") {
		t.Errorf("expand: %q %v", s, err)
	}
	// A value that needs quoting is quoted.
	mm.info.Branch = "it's; rm -rf"
	if s, _ := mm.expand("echo {branch}"); s == "echo it's; rm -rf" {
		t.Errorf("not quoted: %q", s)
	}
	m = configModel(Options{})
	m = press(m, "!")
	if m.(Model).menu != nil || !strings.Contains(view(m), "command.<key>") {
		t.Errorf("no commands: no hint\n%s", view(m))
	}
}

// The config file's view, tree and diff options apply at startup.
func TestConfigDefaults(t *testing.T) {
	m := configModel(Options{Tab: 1, Tree: true, DiffOpt: repo.DiffOptions{IgnoreSpace: true, Context: 7}}).(Model)
	if m.tab != tabChanges || !m.tree || !m.diffOpt.IgnoreSpace || m.diffOpt.Context != 7 {
		t.Errorf("tab %d tree %v diff %+v", m.tab, m.tree, m.diffOpt)
	}
}
