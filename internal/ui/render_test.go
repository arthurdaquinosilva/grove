package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/frametest"
	"github.com/arthurdaquinosilva/tuikit/style"
)

func press(m tea.Model, key string) tea.Model {
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	return m
}

var cases = map[string]Options{
	"branch":   {Version: "test", InRepo: true, Repo: repo.Info{Name: "grove", Branch: "main", Head: "1a2b3c4"}},
	"detached": {Version: "test", InRepo: true, Repo: repo.Info{Name: "grove", Head: "1a2b3c4"}},
	"norepo":   {Version: "test"},
}

// Every view must fill every terminal size exactly, in every theme.
func TestFramesFitTerminal(t *testing.T) {
	for _, theme := range style.Names() {
		frametest.WithTheme(t, theme, termenv.TrueColor)
		for name, opts := range cases {
			for _, sz := range frametest.Sizes {
				var m tea.Model = New(opts)
				m, _ = m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
				for _, key := range []string{"1", "2", "3", "4", "5", "?"} {
					frame := press(m, key).View()
					frametest.Check(t, fmt.Sprintf("%s/%s/%dx%d/%s", theme, name, sz[0], sz[1], key), frame, sz[0], sz[1])
					if theme == "mono" {
						frametest.NoColour(t, key, frame)
					}
				}
			}
		}
	}
}

func TestHeaderShowsWhereHeadIs(t *testing.T) {
	for name, want := range map[string]string{"branch": "main @ 1a2b3c4", "detached": "detached @ 1a2b3c4", "norepo": "not a repository"} {
		var m tea.Model = New(cases[name])
		m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		if top := ansi.Strip(strings.Split(m.View(), "\n")[1]); !strings.Contains(top, want) {
			t.Errorf("%s: header %q lacks %q", name, top, want)
		}
	}
}

func TestTabClicks(t *testing.T) {
	m := New(Options{})
	m.w = 120
	for i, sp := range m.header().Layout(120) {
		got, _ := m.Update(tea.MouseMsg{X: sp.X, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		if got.(Model).tab != tab(i) {
			t.Errorf("clicking %q selected tab %d", sp.Label, got.(Model).tab)
		}
	}
}
