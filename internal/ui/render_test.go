package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/frametest"
	"github.com/arthurdaquinosilva/tuikit/style"
)

func key(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "end":
		return tea.KeyMsg{Type: tea.KeyEnd}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case "ctrl+p":
		return tea.KeyMsg{Type: tea.KeyCtrlP}
	case "ctrl+w":
		return tea.KeyMsg{Type: tea.KeyCtrlW}
	case "ctrl+r":
		return tea.KeyMsg{Type: tea.KeyCtrlR}
	case "ctrl+b":
		return tea.KeyMsg{Type: tea.KeyCtrlB}
	case "ctrl+f":
		return tea.KeyMsg{Type: tea.KeyCtrlF}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

// press sends keys and runs the commands they return, so the frame shows
// what a user would see once git answered.
func press(m tea.Model, keys ...string) tea.Model {
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(key(k))
		m = run(m, cmd)
	}
	return m
}

// run executes cmd and the commands it leads to, skipping ticks.
func run(m tea.Model, cmd tea.Cmd) tea.Model {
	for depth := 0; cmd != nil && depth < 5; depth++ {
		msg := cmd()
		switch msg := msg.(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				m = run(m, c)
			}
			return m
		case tickMsg, nil:
			return m
		default:
			m, cmd = m.Update(msg)
		}
	}
	return m
}

// view is the frame as plain text.
func view(m tea.Model) string { return ansi.Strip(m.View()) }

func clock() time.Time { return repo.DemoNow() }

// demoModel is a model that has read the demo repository.
func demoModel(w, h int) Model { return demoModelWith(w, h, Options{}) }

// demoModelWith is demoModel with some of the config file's options.
func demoModelWith(w, h int, opts Options) Model {
	opts.Version, opts.Source, opts.Now, opts.Interval, opts.Settle = "test", repo.NewDemo(), clock, -1, -1
	var m tea.Model = New(opts)
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = run(m, m.Init())
	m = run(m, m.(Model).ensure())
	return m.(Model)
}

// screens are the key sequences that reach every screen worth checking.
var screens = []struct{ name, keys string }{
	{"graph", "1"},
	{"graph-merge", "1 down down down down down down down down"},
	{"graph-detail", "1 l"},
	{"graph-files", "1 down enter"},
	{"graph-files-diff", "1 down enter down enter"},
	{"graph-files-tree", "1 down enter `"},
	{"graph-irebase", "1 down i home d"},
	{"blame", "1 down down enter b down"},
	{"blame-history", "1 down down enter b down L"},
	{"blame-changes", "2 b"},
	{"merge-preview", "3 down down M m"},
	{"changes", "2"},
	{"changes-hunks", "2 enter down"},
	{"changes-untracked", "2 end"},
	{"changes-tree", "2 `"},
	{"changes-tree-dir", "2 ` down"},
	{"branches", "3"},
	{"branches-remote", "3 down down down down down"},
	{"branches-tags", "3 ] ]"},
	{"branches-remotes", "3 ] ] ]"},
	{"branches-worktrees", "3 ] ] ] ]"},
	{"branches-submodules", "3 ["},
	{"graph-filter", "1 ctrl+s"},
	{"graph-compare", "1 end W < enter"},
	{"search", "1 /"},
	{"graph-patch", "1 down enter space enter down space"},
	{"graph-patch-menu", "1 down enter space ctrl+p"},
	{"branches-menu", "3 down d"},
	{"plan-rebase", "3 ] down r"},
	{"plan-reset", "3 ] down g h"},
	{"plan-cherry-pick", "1 down C 3 V"},
	{"plan-noop", "3 down r"},
	{"reflog", "4"},
	{"reflog-lost", "4 down down down down down"},
	{"reflog-question", "4 down down down down down b"},
	{"stash", "5"},
	{"stash-detail", "5 l"},
	{"stash-files", "5 enter"},
	{"commit-box", "2 c"},
	{"prompt", "2 s"},
	{"graph-menu", "1 down g"},
	{"learn", "6"},
	{"help", "?"},
}

// Every view must fill every terminal size exactly, in every theme.
func TestFramesFitTerminal(t *testing.T) {
	for _, cards := range style.CardStyles() {
		t.Run(cards, func(t *testing.T) {
			frametest.WithCards(t, cards)
			testFramesFitTerminal(t)
		})
	}
}

func testFramesFitTerminal(t *testing.T) {
	for _, theme := range style.Names() {
		frametest.WithTheme(t, theme, termenv.TrueColor)
		for _, sz := range frametest.Sizes {
			base := demoModel(sz[0], sz[1])
			for _, s := range screens {
				m := press(base, strings.Fields(s.keys)...)
				name := fmt.Sprintf("%s/%dx%d/%s", theme, sz[0], sz[1], s.name)
				frame := m.View()
				frametest.Check(t, name, frame, sz[0], sz[1])
				if theme == "mono" {
					frametest.NoColour(t, name, frame)
				}
			}
		}
	}
}

// Outside a repository, and while reading, every tab still fills the
// terminal and says what is going on.
func TestNotRepoAndLoading(t *testing.T) {
	for _, sz := range frametest.Sizes {
		var m tea.Model = New(Options{Version: "test"})
		m, _ = m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		for _, k := range []string{"1", "2", "3", "4", "5", "?"} {
			frame := press(m, k).View()
			frametest.Check(t, fmt.Sprintf("norepo/%dx%d/%s", sz[0], sz[1], k), frame, sz[0], sz[1])
		}
		if f := press(m, "1").View(); !strings.Contains(f, "Not a repository") || !strings.Contains(f, "grove --demo") {
			t.Errorf("no explanation outside a repository:\n%s", f)
		}
		var l tea.Model = New(Options{Source: repo.NewDemo(), Interval: -1})
		l, _ = l.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		frametest.Check(t, fmt.Sprintf("loading/%dx%d", sz[0], sz[1]), l.View(), sz[0], sz[1])
	}
}

func TestHeaderShowsWhereHeadIs(t *testing.T) {
	m := demoModel(120, 30)
	top := ansi.Strip(strings.Split(m.View(), "\n")[1])
	for _, want := range []string{"lantern", "main @ " + m.info.Head[:7], "6 changed"} {
		if !strings.Contains(top, want) {
			t.Errorf("header %q lacks %q", top, want)
		}
	}
	m.info.Branch = ""
	if top := ansi.Strip(strings.Split(m.View(), "\n")[1]); !strings.Contains(top, "detached @") {
		t.Errorf("detached header: %q", top)
	}
}

func TestTabClicks(t *testing.T) {
	m := demoModel(120, 36)
	for i, sp := range m.header().Layout(120) {
		got, _ := m.Update(tea.MouseMsg{X: sp.X, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		if got.(Model).tab != tab(i) {
			t.Errorf("clicking %q selected tab %d", sp.Label, got.(Model).tab)
		}
	}
}

// A click on a row selects the commit drawn there, in every list.
func TestRowClick(t *testing.T) {
	for _, cards := range style.CardStyles() {
		t.Run(cards, func(t *testing.T) {
			frametest.WithCards(t, cards)
			testRowClick(t)
		})
	}
}

func testRowClick(t *testing.T) {
	for _, tb := range []string{"1", "2", "3", "4"} {
		m := press(demoModel(160, 40), tb).(Model)
		first, _, _ := m.tableGeometry()
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		for i := 0; i < 3; i++ {
			got, _ := m.Update(tea.MouseMsg{X: 10, Y: first + i, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			gm := got.(Model)
			if gm.panes[gm.tab].cur.Pos != i {
				t.Errorf("tab %s row %d: selected %d; line there: %q", tb, i, gm.panes[gm.tab].cur.Pos, lines[first+i])
			}
		}
	}
}

func TestGraphDetailShowsTheObject(t *testing.T) {
	style.Set("mono")
	defer style.Set("dark")
	frame := press(demoModelWith(160, 48, Options{}), "1", "down", "down", "down", "down", "down", "down", "down", "down").View()
	for _, want := range []string{"Merge branch 'feature/auth'", "The commit object", "tree", "parent", "A merge: 2 parents", "Tree ", "README.md", "(first parent)", "├─╮"} {
		if !strings.Contains(frame, want) {
			t.Errorf("graph lacks %q:\n%s", want, frame)
		}
	}
}

func TestRebasePreview(t *testing.T) {
	style.Set("mono")
	defer style.Set("dark")
	frame := press(toRef(t, demoModel(160, 48), "origin/main"), "r").View()
	for _, want := range []string{"Rebase main onto origin/main", "git rebase --autostash origin/main", "Before", "After", "+ 2 new commits",
		"× 2 unreachable", "No longer reachable", "new ", "enter runs it"} {
		if !strings.Contains(frame, want) {
			t.Errorf("preview lacks %q:\n%s", want, frame)
		}
	}
	m := press(toRef(t, demoModel(160, 48), "origin/main"), "r", "esc").(Model)
	if m.plan != nil {
		t.Error("esc should close the preview")
	}
}

// toRef selects the ref named short in Branches.
func toRef(t *testing.T, m tea.Model, short string) tea.Model {
	t.Helper()
	m = press(m, "3")
	for tab := 0; tab < numSub; tab++ {
		for i := 0; i < m.(Model).branchLen(); i++ {
			if r := m.(Model).selectedRef(); r != nil && r.Short == short {
				return m
			}
			m = press(m, "down")
		}
		m = press(m, "]", "home")
	}
	t.Fatalf("no ref %s", short)
	return m
}

func TestReflogMarksLostCommits(t *testing.T) {
	style.Set("mono")
	defer style.Set("dark")
	m := press(demoModel(160, 48), "4", "down", "down", "down", "down", "down")
	frame := m.View()
	for _, want := range []string{"× 1 commit only the reflog keeps", "No branch or tag reaches this commit", "git branch rescue-"} {
		if !strings.Contains(frame, want) {
			t.Errorf("reflog lacks %q:\n%s", want, frame)
		}
	}
	m = press(m, "b")
	if !strings.Contains(m.View(), "Create branch rescue-") {
		t.Fatalf("no question:\n%s", m.View())
	}
	m = press(m, "y")
	if mm := m.(Model); len(mm.lost) != 0 {
		t.Errorf("after the rescue branch, still lost: %v", mm.lost)
	}
	if !strings.Contains(m.View(), "created branch rescue-") {
		t.Errorf("no note after creating the branch")
	}
}

func TestStaging(t *testing.T) {
	m := press(demoModel(160, 48), "2", "down") // README.md: unstaged only
	if f := m.(Model).selectedFile(); f.Path != "README.md" || f.HasStaged() {
		t.Fatalf("selected %+v", f)
	}
	m = press(m, " ")
	if f := m.(Model).selectedFile(); f.Path != "README.md" || !f.HasStaged() || f.HasUnstaged() {
		t.Fatalf("after space: %+v", f)
	}
	m = press(m, " ")
	if f := m.(Model).selectedFile(); f.HasStaged() || !f.HasUnstaged() {
		t.Fatalf("after space again: %+v", f)
	}
	// limiter.go has a staged hunk and two unstaged ones: stage the
	// second unstaged hunk alone, by hunk (a).
	m = press(m, "up", "enter", "a", "down", " ")
	f := m.(Model).selectedFile()
	d := m.(Model).diffs[f.Path]
	if d == nil || d.loading {
		m = run(m, m.(Model).ensure())
		d = m.(Model).diffs[f.Path]
	}
	if len(d.staged.Hunks) != 2 || len(d.unstaged.Hunks) != 1 {
		t.Errorf("after staging a hunk: %d staged, %d unstaged", len(d.staged.Hunks), len(d.unstaged.Hunks))
	}
}

// Text from a repository may carry escape sequences: none reaches the
// screen.
func TestHostileTextIsCleaned(t *testing.T) {
	m := demoModel(160, 48)
	m.commits[0].Subject = "evil \x1b]0;pwned\x07 \x1b[2J subject\u202e"
	m.commits[0].Author = "\x1b[31mred"
	for _, k := range []string{"1", "4"} {
		frame := press(m, k).View()
		for _, bad := range []string{"\x1b]0", "\x1b[2J", "\x07", "\u202e"} {
			if strings.Contains(frame, bad) {
				t.Errorf("tab %s: %q reached the screen", k, bad)
			}
		}
	}
}

// A terminal can report any size: below chrome's minimum grove says it is
// too small, but nothing may panic on the way.
func TestTinyTerminals(t *testing.T) {
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {3, 2}, {10, 5}, {40, 10}, {69, 19}} {
		m := demoModel(120, 36)
		for _, s := range screens {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%dx%d %s: panic: %v", sz[0], sz[1], s.name, r)
					}
				}()
				tm, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
				tm = press(tm, strings.Fields(s.keys)...)
				_ = tm.View()
				_ = press(tm, "down", "up", "enter", "down").View()
			}()
		}
	}
}

// Cards cut lines that are too long, so frametest cannot see text laid out
// wider than its card: check the details fit theirs.
func TestDetailTextFits(t *testing.T) {
	for _, sz := range frametest.Sizes {
		m := demoModel(sz[0], sz[1])
		for _, l := range strings.Split(learnText(m.learn.Width), "\n") {
			if w := ansi.StringWidth(strings.TrimRight(ansi.Strip(l), " ")); w > m.learn.Width {
				t.Fatalf("%dx%d: learn line is %d wide, the viewport %d: %q", sz[0], sz[1], w, m.learn.Width, ansi.Strip(l))
			}
		}
		for _, s := range screens[:len(screens)-2] {
			mm := press(m, strings.Fields(s.keys)...).(Model)
			if mm.plan != nil {
				continue
			}
			w := mm.detailW() - 6
			for _, l := range mm.detailLines() {
				if lw := ansi.StringWidth(ansi.Strip(l)); lw > w {
					t.Errorf("%dx%d %s: detail line is %d wide, the card %d: %q", sz[0], sz[1], s.name, lw, w, ansi.Strip(l))
				}
			}
		}
	}
}

// TestDumpFrames prints every screen when TUIKIT_DUMP is set (make frames).
func TestDumpFrames(t *testing.T) {
	if os.Getenv(frametest.DumpEnv) == "" {
		t.Skip("set " + frametest.DumpEnv + "=1 to print frames")
	}
	style.Set("mono")
	defer style.Set("dark")
	for _, sz := range [][2]int{{70, 20}, {120, 36}, {160, 48}} {
		base := demoModel(sz[0], sz[1])
		for _, s := range screens {
			m := press(base, strings.Fields(s.keys)...)
			fmt.Printf("\n===== %s %dx%d\n%s\n", s.name, sz[0], sz[1], m.View())
		}
	}
}

// TestLiveFrames renders every screen from the repository GROVE_LIVE
// names (make live-frames): real repositories find what the demo cannot.
func TestLiveFrames(t *testing.T) {
	dir := os.Getenv("GROVE_LIVE")
	if dir == "" {
		t.Skip("set GROVE_LIVE=<path to a repository>")
	}
	src, _, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, sz := range frametest.Sizes {
		var m tea.Model = New(Options{Version: "live", Source: src, Interval: -1})
		m, _ = m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		start := time.Now()
		m = run(m, m.Init())
		m = run(m, m.(Model).ensure())
		if sz[0] == 70 {
			t.Logf("read %s in %v: %d commits, %d refs, %d reflog entries", dir, time.Since(start), len(m.(Model).commits), len(m.(Model).refs), len(m.(Model).reflog))
		}
		for _, s := range screens {
			fm := press(m, strings.Fields(s.keys)...)
			frame := fm.View()
			frametest.Check(t, fmt.Sprintf("live/%dx%d/%s", sz[0], sz[1], s.name), frame, sz[0], sz[1])
			if os.Getenv(frametest.DumpEnv) != "" && sz[0] == 160 {
				fmt.Printf("\n===== %s %dx%d\n%s\n", s.name, sz[0], sz[1], frame)
			}
		}
	}
}

func TestParagraphs(t *testing.T) {
	msg := "Subject\n\nA paragraph wrapped\nby its author.\n\n* item one\n  continued by hand\n* item two\n\n\nLast.\n"
	got := strings.Join(paragraphs(msg), "|")
	want := "Subject||A paragraph wrapped by its author.||* item one|  continued by hand|* item two||Last."
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Repositories with many objects abbreviate ids to more characters: every
// view must still fit.
func TestLongAbbreviations(t *testing.T) {
	defer git.SetAbbrev(7)
	for _, sz := range frametest.Sizes {
		base := demoModel(sz[0], sz[1])
		git.SetAbbrev(12) // after reading the demo, which says 7
		if idw() != 12 {
			t.Fatal("abbreviation not set")
		}
		for _, s := range screens {
			m := press(base, strings.Fields(s.keys)...).(Model)
			frametest.Check(t, fmt.Sprintf("abbrev12/%dx%d/%s", sz[0], sz[1], s.name), m.View(), sz[0], sz[1])
			if m.plan != nil || s.name == "learn" || s.name == "help" {
				continue
			}
			w := m.detailW() - 6
			for _, l := range m.detailLines() {
				if lw := ansi.StringWidth(ansi.Strip(l)); lw > w {
					t.Errorf("%dx%d %s: detail line is %d wide, the card %d: %q", sz[0], sz[1], s.name, lw, w, ansi.Strip(l))
				}
			}
		}
	}
}

// Holding a key moves the selection many times: only where it comes to
// rest is read.
func TestDetailWaitsForTheSelectionToSettle(t *testing.T) {
	var m tea.Model = New(Options{Source: repo.NewDemo(), Now: clock, Interval: -1})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	m = run(m, m.Init())
	var cmds []tea.Cmd
	for i := 0; i < 5; i++ {
		var cmd tea.Cmd
		m, cmd = m.Update(key("down"))
		cmds = append(cmds, cmd)
	}
	for _, cmd := range cmds {
		m = run(m, cmd) // each a settle tick: only the last finds the selection where it left it
	}
	mm := m.(Model)
	for i := 1; i < 5; i++ { // passed over
		if mm.details[mm.commits[i].ID] != nil {
			t.Errorf("commit %d was read on the way past", i)
		}
	}
	if mm.details[mm.selectedCommitID()] == nil {
		t.Error("the selected commit was not read")
	}
}

// Clicks work as in lazygit: a file, the selected file again (its diff),
// then a line of the diff.
func TestClickFileThenDiffLine(t *testing.T) {
	for _, cards := range style.CardStyles() {
		t.Run(cards, func(t *testing.T) {
			frametest.WithCards(t, cards)
			testClickFileThenDiffLine(t)
		})
	}
}

func testClickFileThenDiffLine(t *testing.T) {
	style.Set("mono")
	defer style.Set("dark")
	click := func(m tea.Model, x, y int) tea.Model {
		m, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		return run(m, cmd)
	}
	find := func(m tea.Model, text string, right bool) (int, int) {
		for y, l := range strings.Split(ansi.Strip(m.View()), "\n") {
			x := strings.Index(l, text)
			if right {
				x = strings.LastIndex(l, text)
			}
			if x >= 0 && (!right || len([]rune(l[:x])) > 80) {
				return len([]rune(l[:x])), y
			}
		}
		t.Fatalf("no %q on screen:\n%s", text, m.View())
		return 0, 0
	}
	m := press(demoModel(160, 48), "2")
	x, y := find(m, "README.md", false)
	m = click(m, x, y)
	if f := m.(Model).selectedFile(); f == nil || f.Path != "README.md" || m.(Model).panes[tabChanges].focus {
		t.Fatalf("first click: %+v", f)
	}
	m = click(m, x, y)
	if !m.(Model).panes[tabChanges].focus {
		t.Fatal("a click on the selected file should open its diff")
	}
	// Click the second changed line of the diff.
	refs := m.(Model).lineRefs()
	if len(refs) < 2 {
		t.Fatalf("%d changed lines", len(refs))
	}
	lx, ly := find(m, "See docs/deploy.md", true)
	m = click(m, lx, ly)
	mm := m.(Model)
	if !mm.lineMode || mm.line >= len(refs) {
		t.Fatalf("line %d of %d", mm.line, len(refs))
	}
	r := refs[mm.line]
	if l := mm.diffs["README.md"].unstaged.Hunks[r.hunk].Lines[r.idx]; l != "+See docs/deploy.md to run it under systemd." {
		t.Errorf("selected %q, want the clicked + line", l)
	}
	// The diff takes the whole width; esc brings the list back.
	m = press(m, "esc")
	x, y = find(m, "notes.txt", false)
	m = click(m, x, y)
	if f := m.(Model).selectedFile(); f == nil || f.Path != "notes.txt" || m.(Model).panes[tabChanges].focus {
		t.Errorf("click on another file: %+v", f)
	}
}
