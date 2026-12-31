package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// step is what a choice, an answer or a confirmation does next.
type step func(Model) (Model, tea.Cmd)

// menuItem is a choice in a menu and what choosing it does.
type menuItem struct {
	widget.MenuItem
	do step
}

// menuState is an open menu: a card of choices in place of the detail.
type menuState struct {
	title string
	items []menuItem
	sel   int
}

// promptState asks for a line of text in the footer.
type promptState struct {
	label string
	in    textinput.Model
	done  func(Model, string) (Model, tea.Cmd)
}

// question is a pending confirmation, asked in the footer.
type question struct {
	msg string
	yes step
}

// commitBox is the commit message being written: a summary line and a
// body, in a card in place of the detail.
type commitBox struct {
	title   string // "Commit", "Amend", "Reword a1b2c3d"
	summary textinput.Model
	body    textarea.Model
	inBody  bool
	finish  func(Model, string) (Model, tea.Cmd) // given the whole message
}

// failure is a command that failed, with everything git said: shown in a
// card until dismissed.
type failure struct {
	cmd    string
	out    string
	scroll int
	retry  *repo.Command // the command again, to run in the terminal when it needed a password
}

// logEntry is one command grove ran that changed the repository.
type logEntry struct {
	at   time.Time
	cmd  string
	todo string // the to-do list grove wrote for an interactive rebase
	out  string
	err  error
}

// logMaxEntries is how many commands the command log keeps.
const logMaxEntries = 200

// opMsg reports commands grove ran.
type opMsg struct {
	note    string
	entries []logEntry
	err     error
	failed  *repo.Command // the command that failed
	then    step          // runs after the reload, when every command succeeded
}

// needsTerminal reports whether git's output says it wanted to ask the
// user something it could not without a terminal.
func needsTerminal(out string) bool {
	for _, s := range []string{"terminal prompts disabled", "could not read Username", "could not read Password",
		"Permission denied (publickey", "Host key verification failed", "passphrase", "askpass"} {
		if strings.Contains(out, s) {
			return true
		}
	}
	return false
}

// openMenu shows a menu of choices; enter or an item's key chooses.
func (m Model) openMenu(title string, items ...menuItem) (Model, tea.Cmd) {
	m.menu = &menuState{title: title, items: items}
	for i, it := range items {
		if it.Disabled == "" {
			m.menu.sel = i
			break
		}
	}
	return m, nil
}

func (m Model) menuKey(k string) (Model, tea.Cmd) {
	mn := *m.menu
	choose := func(i int) (Model, tea.Cmd) {
		it := mn.items[i]
		if it.Disabled != "" {
			m.setNote(it.Disabled, true)
			return m, nil
		}
		m.menu = nil
		if it.do == nil {
			return m, nil
		}
		return it.do(m)
	}
	switch k {
	case "esc", "q":
		m.menu = nil
		return m, nil
	case "up", "k":
		mn.sel = max(0, mn.sel-1)
	case "down", "j":
		mn.sel = min(len(mn.items)-1, mn.sel+1)
	case "enter", " ":
		return choose(mn.sel)
	default:
		for i, it := range mn.items {
			if it.Key != "" && it.Key == k {
				return choose(i)
			}
		}
	}
	m.menu = &mn
	return m, nil
}

// ask prompts for a line of text in the footer, starting from value.
func (m Model) ask(label, value string, done func(Model, string) (Model, tea.Cmd)) (Model, tea.Cmd) {
	in := textinput.New()
	in.Prompt = ""
	in.SetValue(value)
	in.CursorEnd()
	in.CharLimit = 1000
	in.Focus()
	m.prompt = &promptState{label: label, in: in, done: done}
	return m, m.blink(&m.prompt.in.Cursor)
}

func (m Model) promptKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	p := *m.prompt
	switch msg.String() {
	case "esc":
		m.prompt = nil
		return m, nil
	case "enter":
		m.prompt = nil
		return p.done(m, p.in.Value())
	}
	var cmd tea.Cmd
	p.in, cmd = p.in.Update(msg)
	m.prompt = &p
	return m, cmd
}

// confirm asks a yes-or-no question in the footer.
func (m Model) confirm(msg string, yes step) (Model, tea.Cmd) {
	m.question = &question{msg: msg, yes: yes}
	return m, nil
}

// writeMessage opens the commit box, starting from message.
func (m Model) writeMessage(title, message string, finish func(Model, string) (Model, tea.Cmd)) (Model, tea.Cmd) {
	sum := textinput.New()
	sum.Prompt = ""
	sum.Placeholder = "What the change does, in a line"
	sum.CharLimit = 0
	body := textarea.New()
	body.Placeholder = "Why, in more detail (optional)"
	body.ShowLineNumbers = false
	body.Prompt = ""
	body.CharLimit = 0
	first, rest, _ := strings.Cut(strings.TrimRight(message, "\n"), "\n")
	sum.SetValue(first)
	sum.CursorEnd()
	body.SetValue(strings.TrimLeft(rest, "\n"))
	sum.Focus()
	m.commit = &commitBox{title: title, summary: sum, body: body, finish: finish}
	return m, m.blink(&m.commit.summary.Cursor, &m.commit.body.Cursor)
}

func (m Model) commitKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	c := *m.commit
	switch msg.String() {
	case "esc":
		m.commit = nil
		return m, nil
	case "tab", "shift+tab":
		c.inBody = !c.inBody
		if c.inBody {
			c.summary.Blur()
			c.body.Focus()
		} else {
			c.body.Blur()
			c.summary.Focus()
		}
		m.commit = &c
		return m, nil
	case "enter":
		if !c.inBody {
			return m.finishCommit()
		}
	case "ctrl+s", "alt+enter":
		return m.finishCommit()
	}
	var cmd tea.Cmd
	if c.inBody {
		c.body, cmd = c.body.Update(msg)
	} else {
		c.summary, cmd = c.summary.Update(msg)
	}
	m.commit = &c
	return m, cmd
}

func (m Model) finishCommit() (Model, tea.Cmd) {
	c := *m.commit
	summary := strings.TrimSpace(c.summary.Value())
	if summary == "" {
		m.setNote("write a summary first: git refuses an empty message", true)
		return m, nil
	}
	msg := summary + "\n"
	if body := strings.TrimSpace(c.body.Value()); body != "" {
		msg += "\n" + body + "\n"
	}
	m.commit = nil
	return c.finish(m, msg)
}

// busy says, and notes, when a command is already running: grove runs one
// at a time, as git itself would refuse a second one on the same index.
func (m *Model) busyNow() bool {
	if m.running != "" {
		m.setNote("wait: "+m.running+" is still running", true)
		return true
	}
	return false
}

// run runs cmds one after another, stopping at the first that fails, then
// reads the repository again. note says what happened when all succeed.
func (m Model) run(note string, cmds ...repo.Command) (Model, tea.Cmd) {
	return m.runThen(note, nil, cmds...)
}

// runThen is run that continues with then once they all succeed.
func (m Model) runThen(note string, then step, cmds ...repo.Command) (Model, tea.Cmd) {
	if len(cmds) == 0 || m.busyNow() {
		return m, nil
	}
	src := m.src
	m.running = cmds[0].String()
	clock := m.clock
	return m, func() tea.Msg {
		var es []logEntry
		for _, c := range cmds {
			out, err := src.Exec(context.Background(), c)
			es = append(es, logEntry{at: clock(), cmd: c.String(), todo: c.Todo, out: out, err: err})
			if err != nil {
				c := c
				return opMsg{entries: es, err: err, failed: &c}
			}
		}
		return opMsg{note: note, entries: es, then: then}
	}
}

// runInTerminal hands the terminal to c (an editor, a password prompt),
// then reads the repository again.
func (m Model) runInTerminal(note string, c repo.Command) (Model, tea.Cmd) {
	if m.busyNow() {
		return m, nil
	}
	cmd, cleanup, err := m.src.Terminal(c)
	if err != nil {
		return m.applyOp(opMsg{entries: []logEntry{{at: m.now(), cmd: c.String(), err: err}}, err: err})
	}
	m.running = c.String()
	at := m.now()
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		cleanup()
		e := logEntry{at: at, cmd: c.String(), out: "(ran in the terminal)", err: err}
		if err != nil {
			return opMsg{entries: []logEntry{e}, err: err}
		}
		return opMsg{note: note, entries: []logEntry{e}}
	})
}

// shell hands the terminal to a shell command (:), as lazygit does.
func (m Model) shell(line string) (Model, tea.Cmd) {
	if strings.TrimSpace(line) == "" {
		return m, nil
	}
	cmd, err := shellCommand(m.info.Root, line)
	if err != nil {
		m.setNote(err.Error(), true)
		return m, nil
	}
	at := m.now()
	m.running = line
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		e := logEntry{at: at, cmd: line, out: "(ran in the terminal)", err: err}
		return opMsg{entries: []logEntry{e}, err: err}
	})
}

// applyOp takes in the result of commands grove ran.
func (m Model) applyOp(msg opMsg) (Model, tea.Cmd) {
	m.running = ""
	m.log = append(m.log, msg.entries...)
	if len(m.log) > logMaxEntries {
		m.log = m.log[len(m.log)-logMaxEntries:]
	}
	switch {
	case errors.Is(msg.err, repo.ErrDemo):
		last := msg.entries[len(msg.entries)-1].cmd
		m.setNote("demo: grove would run "+last, false)
		return m, nil
	case msg.err != nil:
		last := msg.entries[len(msg.entries)-1]
		out := strings.TrimSpace(last.out)
		if out == "" {
			out = msg.err.Error()
		}
		m.failure = &failure{cmd: last.cmd, out: out}
		if msg.failed != nil && needsTerminal(out) {
			c := *msg.failed
			m.failure.retry = &c
			m.failure.out += "\n\ngit needed to ask you something (a password, a passphrase, a host key) and grove gives it no terminal while it runs. Press t to run the command in the terminal."
		}
		m.setNote(last.cmd+" failed", true)
	case msg.note != "":
		m.setNote(msg.note, false)
	case len(msg.entries) > 0:
		// No note of its own (bisect): say what git said.
		for _, l := range strings.Split(msg.entries[len(msg.entries)-1].out, "\n") {
			if l = strings.TrimSpace(repo.Clean(l)); l != "" {
				m.setNote(l, false)
				break
			}
		}
	}
	m.diffs = map[string]*fileDiff{}
	m.details = map[string]*commitDetail{}
	m.stashDetails = map[string]*commitDetail{}
	m.statusBusy, m.busy = true, true
	cmds := []tea.Cmd{m.loadStatus(), m.startReload()}
	if msg.err == nil && msg.then != nil {
		var cmd tea.Cmd
		m, cmd = msg.then(m)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func (m Model) failureKey(k string) (Model, tea.Cmd) {
	f := *m.failure
	lines := m.failureLines(widget.CardInner(m.detailWidth(m.bodyW())))
	if d, ok := move(k, m.detailRows(), len(lines)); ok {
		f.scroll = clampScroll(f.scroll+d, len(lines), m.detailRows())
		m.failure = &f
		return m, nil
	}
	if k == "esc" || k == "enter" || k == "q" {
		m.failure = nil
	}
	return m, nil
}

func (m Model) bodyW() int { w, _ := m.bodySize(); return w }

// side replaces the detail card with whatever is open over it: a menu,
// the commit box, a failure or the command log.
func (m Model) side(w, h int) (string, bool) {
	inner := widget.CardInner(w)
	switch {
	case m.failure != nil:
		return scrollCard("git failed", style.S.Key.Render("esc")+style.S.Muted.Render(" close"),
			m.failureLines(inner), m.failure.scroll, w, h, true), true
	case m.menu != nil:
		items := make([]widget.MenuItem, len(m.menu.items))
		for i, it := range m.menu.items {
			items[i] = it.MenuItem
		}
		return widget.Menu(m.menu.title, style.S.Muted.Render("esc cancel"), items, m.menu.sel, w, h), true
	case m.commit != nil:
		return m.commitCard(w, h), true
	case m.showLog:
		return scrollCard("Command log", style.S.Muted.Render(plural(len(m.log), "command", "commands")),
			m.logLines(inner), m.logScroll, w, h, true), true
	}
	return "", false
}

func (m Model) failureLines(w int) []string {
	f := m.failure
	out := []string{style.S.Key.Render(cut(f.cmd, w)), ""}
	for _, l := range strings.Split(f.out, "\n") {
		out = append(out, wrap(repo.Clean(l), w, style.S.Subtle)...)
	}
	return out
}

func (m Model) logLines(w int) []string {
	if len(m.log) == 0 {
		return wrap("Nothing yet. Every command grove runs that changes the repository is listed here, newest first, with what git said.", w, style.S.Muted)
	}
	var out []string
	for i := len(m.log) - 1; i >= 0; i-- {
		e := m.log[i]
		mark := style.FG(colAdd()).Render("✓ ")
		if e.err != nil {
			mark = style.FG(colDel()).Render("✗ ")
		}
		out = append(out, mark+style.S.Muted.Render(e.at.Format("15:04:05")+"  ")+style.S.Key.Render(cut(repo.Clean(e.cmd), max(0, w-12))))
		if e.todo != "" {
			out = append(out, "    "+style.S.Subtle.Render("to-do list grove wrote:"))
			for _, l := range strings.Split(strings.TrimSpace(e.todo), "\n") {
				out = append(out, "      "+style.S.Text.Render(cut(repo.Clean(l), max(0, w-6))))
			}
		}
		for _, l := range strings.Split(strings.TrimSpace(e.out), "\n") {
			if l = strings.TrimSpace(repo.Clean(l)); l != "" {
				out = append(out, "    "+style.S.Muted.Render(cut(l, max(0, w-4))))
			}
		}
		out = append(out, "")
	}
	return out
}

func (m Model) commitCard(w, h int) string {
	c := m.commit
	inner := widget.CardInner(w)
	themeInput(&c.summary)
	themeArea(&c.body)
	// The textarea keeps a pointer to its own style, which goes stale
	// when the model is copied: Focus and Blur point it home again.
	if c.inBody {
		c.body.Focus()
	} else {
		c.body.Blur()
	}
	c.summary.Width = max(1, inner-1)
	c.body.SetWidth(max(1, inner))
	c.body.SetHeight(max(1, widget.CardBody(h)-7))
	label := func(s string, on bool) string {
		if on {
			return style.S.Title.Render(s)
		}
		return style.S.Muted.Render(s)
	}
	n := len([]rune(strings.TrimSpace(c.summary.Value())))
	count := style.S.Muted.Render(fmt.Sprintf("%d", n))
	if n > 72 {
		count = style.FG(colMod()).Render(fmt.Sprintf("%d: git log cuts summaries past 72", n))
	}
	lines := []string{
		layout.Spread(label("Summary", !c.inBody), count, inner),
		c.summary.View(),
		"",
		label("Description", c.inBody),
	}
	lines = append(lines, strings.Split(c.body.View(), "\n")...)
	return widget.Card(c.title, "", lines, w, h, true)
}

// footer is the footer row: a prompt or question when one is open.
func (m Model) footer() string {
	switch {
	case m.prompt != nil:
		in := m.prompt.in
		themeInput(&in)
		return chrome.Prompt(m.prompt.label, in.View(), m.w)
	case m.question != nil:
		return chrome.Question(m.question.msg, m.w)
	}
	return chrome.Footer(m.hints(), m.noteText(), m.w)
}

// themeInput and themeArea give the bubbles inputs the theme's styles, at
// draw time so that a theme change reaches them; their defaults are fixed
// colours, which mono must not show.
func themeInput(in *textinput.Model) {
	in.TextStyle, in.PlaceholderStyle, in.PromptStyle = style.S.Text, style.S.Faint, style.S.Key
	in.Cursor.Style, in.Cursor.TextStyle = lipgloss.NewStyle().Reverse(true), style.S.Text
}

func themeArea(a *textarea.Model) {
	for _, s := range []*textarea.Style{&a.FocusedStyle, &a.BlurredStyle} {
		s.Base, s.CursorLine, s.Text = lipgloss.NewStyle(), style.S.Text, style.S.Text
		s.Placeholder, s.EndOfBuffer, s.Prompt = style.S.Faint, style.S.Faint, style.S.Faint
		s.LineNumber, s.CursorLineNumber = style.S.Faint, style.S.Muted
	}
	a.Cursor.Style, a.Cursor.TextStyle = lipgloss.NewStyle().Reverse(true), style.S.Text
}

// blink starts the cursors blinking; without timers (Settle < 0: tests
// and screenshots) they stay still, since a blink is a timer.
func (m Model) blink(cs ...*cursor.Model) tea.Cmd {
	if m.settle >= 0 {
		return textinput.Blink
	}
	for _, c := range cs {
		c.SetMode(cursor.CursorStatic)
	}
	return nil
}
