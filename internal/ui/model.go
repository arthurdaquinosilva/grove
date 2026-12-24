// Package ui is grove's terminal interface, built on tuikit.
package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/grove/internal/config"
	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/graph"
	"github.com/arthurdaquinosilva/grove/internal/plan"
	"github.com/arthurdaquinosilva/grove/internal/recent"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// The logo: "grove" drawn two rows tall with half blocks, in the greens of
// a wood.
var logo = chrome.Logo{
	Rows: [2][]string{
		{"█▀▀", "█▀█", "█▀█", "█ █", "█▀▀"},
		{"█▄█", "█▀▄", "█▄█", "▀▄▀", "██▄"},
	},
	Colors: func() []lipgloss.Color { return []lipgloss.Color{style.C.Green, style.C.Teal, style.C.Cyan} },
}

type tab int

const (
	tabGraph tab = iota
	tabChanges
	tabBranches
	tabReflog
	tabStash
	tabLearn
	numTabs
)

var tabs = []chrome.Tab{
	{Name: "Graph"},
	{Name: "Changes", Short: "Chg"},
	{Name: "Branches", Short: "Br"},
	{Name: "Reflog", Short: "Ref"},
	{Name: "Stash", Short: "St"},
	{Name: "Learn"},
}

// Options configure the UI.
type Options struct {
	Version string
	Source  repo.Source // nil when grove was not started inside a repository
	Now     func() time.Time
	// Interval between checks for changes made outside grove; 2 s when
	// zero, never when negative (tests).
	Interval time.Duration
	// RecentFile is where the repositories grove opened are listed, for
	// ctrl+r; "" keeps no list (tests).
	RecentFile string
	// Settle is how long the selection must rest before its detail is
	// read, so holding a key does not start a git command per row; 80 ms
	// when zero, none when negative (tests).
	Settle time.Duration
	// From the config file: the view to open on (0, the Graph, when
	// unset), files as a tree, the diff options, and the ! menu.
	Tab      int
	Tree     bool
	Dots     bool   // the graph as dots alone, without the lines joining lanes (graph = "dots")
	Dot      string // the character a commit is drawn as in the graph (graph_dot); "" for ●
	DiffOpt  repo.DiffOptions
	Commands []config.Command
}

// logMax is how many commits the graph reads at a time: plenty to browse,
// and quick even in a huge repository. Scrolling near the end reads
// logMax more (a variable for tests).
var logMax = 3000

// reflogMax is how many reflog entries the Reflog view reads.
const reflogMax = 1000

// pane is one tab's list and the detail beside it.
type pane struct {
	cur    widget.Cursor
	focus  bool // keys go to the detail card
	scroll int  // the detail card's first line
	anchor int  // the other end of a range selection (v), or -1
}

// Model is the Bubble Tea model.
type Model struct {
	w, h     int
	tab      tab
	help     bool
	helpOff  int  // how far the help is scrolled
	helpAll  bool // the help lists every view's keys, not only this one's
	version  string
	clock    func() time.Time
	interval time.Duration
	settle   time.Duration
	recent   string // Options.RecentFile
	moves    int    // counts selection moves, to know when one has settled

	src     repo.Source
	info    repo.Info
	loaded  bool
	loadErr error
	stamp   string
	busy    bool // a reload is running

	commits    []git.Commit
	rows       []graph.Row
	glines     []gline              // the Graph list's lines: commits and the lines joining lanes
	lineOf     []int                // commit → its own line in glines
	index      map[string]int       // commit id → position in commits
	refsAt     map[string][]git.Ref // commit id → refs pointing at it
	refs       []git.Ref            // in display order
	reflog     []git.ReflogEntry
	lost       map[string]bool // commits only the reflog reaches
	stashes    []git.ReflogEntry
	remotes    []git.RemoteConfig
	worktrees  []git.Worktree
	submodules []git.Submodule
	parents    []parentRepo // the repositories grove came from into a submodule

	status     *git.Status
	statusErr  error
	statusBusy bool

	panes   [numTabs]pane
	details map[string]*commitDetail
	diffs   map[string]*fileDiff // by path
	hunk    int                  // the selected hunk in the Changes detail

	plan     *planView
	question *question
	menu     *menuState
	prompt   *promptState
	commit   *commitBox
	failure  *failure
	learn    viewport.Model

	branchTab    int // the Branches sub-tab: local, remote, tags, remotes
	branchCurs   [numSub]widget.Cursor
	stashDetails map[string]*commitDetail
	cfiles       [numTabs]commitFiles   // a commit's files, open in place of a list
	changeDiffs  map[string]*changeDiff // a file's diff within a commit
	copied       []string               // commits copied for cherry-picking (C), oldest first when pasted
	line         int                    // the selected line in the Changes detail, for line staging
	lineMode     bool                   // the Changes detail selects lines, not hunks
	conflict     int                    // the selected conflict in a conflicted file
	search       *searchState           // the last search (/), while it lasts
	filter       repo.Filter            // what the graph is narrowed to (ctrl+s)
	compare      string                 // the commit marked with W, to diff others against
	base         string                 // the commit marked with B: a rebase replays only the commits above it
	irebase      *irebase               // the interactive rebase being planned (i)
	blame        *blameView             // a file's blame (b on a file), over the current view
	logLimit     int                    // how many commits the graph reads; 0 for logMax
	commands     []config.Command       // the config file's own commands, in the ! menu
	lines        bool                   // draw the graph's lines, not the dots alone (all but graph = "dots")
	dot          string                 // the character a commit is drawn as in the graph
	patch        *customPatch           // lines picked from a commit (space in its diff), for ctrl+p
	diffOpt      repo.DiffOptions       // whitespace and context (ctrl+w, { })
	fileFilter   fileFilter             // which changed files the Changes list shows (ctrl+b)
	recentFirst  bool                   // branches and tags sorted by date, not name (s)
	tree         bool                   // the Changes list as a tree (`)
	collapsed    map[string]bool        // directories folded in the tree
	fcollapsed   map[string]bool        // directories folded in a commit's files
	running      string                 // the command running now
	log          []logEntry
	showLog      bool
	logScroll    int

	note      string
	noteErr   bool
	noteUntil time.Time
}

// New returns the initial model.
func New(opts Options) Model {
	m := Model{
		version: opts.Version, clock: opts.Now, interval: opts.Interval, src: opts.Source, recent: opts.RecentFile,
		details: map[string]*commitDetail{}, diffs: map[string]*fileDiff{}, learn: viewport.New(0, 0),
		lost: map[string]bool{}, stashDetails: map[string]*commitDetail{}, changeDiffs: map[string]*changeDiff{},
	}
	for i := range m.panes {
		m.panes[i].anchor = -1
	}
	if m.clock == nil {
		m.clock = time.Now
	}
	if m.interval == 0 {
		m.interval = 2 * time.Second
	}
	m.settle = opts.Settle
	if m.settle == 0 {
		m.settle = 80 * time.Millisecond
	}
	if opts.Tab > 0 && opts.Tab < int(numTabs) {
		m.tab = tab(opts.Tab)
	}
	m.tree, m.diffOpt, m.commands, m.lines = opts.Tree, opts.DiffOpt, opts.Commands, !opts.Dots
	if m.dot = opts.Dot; m.dot == "" {
		m.dot = "●"
	}
	return m
}

func (m Model) now() time.Time { return m.clock() }

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	if m.src == nil {
		return nil
	}
	return tea.Batch(m.reload(), m.loadStatus(), m.tick())
}

type tickMsg struct{}

// settledMsg says the selection has not moved since move n.
type settledMsg struct{ n int }

// settled reads the selection's detail once it has rested: m.moves must
// already count the move that called it.
func (m Model) settled() tea.Cmd {
	if m.settle < 0 {
		return m.ensure()
	}
	n := m.moves
	return tea.Tick(m.settle, func(time.Time) tea.Msg { return settledMsg{n} })
}

func (m Model) tick() tea.Cmd {
	if m.interval < 0 {
		return nil
	}
	return tea.Tick(m.interval, func(time.Time) tea.Msg { return tickMsg{} })
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		bw, bh := chrome.BodySize(m.w, m.h)
		m.learn.Width, m.learn.Height = widget.CardInner(bw), widget.CardBody(bh)
		m.learn.SetContent(learnText(m.learn.Width))
		return m, m.ensure()
	case tickMsg:
		var cmds []tea.Cmd
		changed := m.src != nil && m.src.Stamp() != m.stamp
		if changed && !m.busy {
			cmds = append(cmds, m.startReload())
			m.busy = true
		}
		if (changed || m.tab == tabChanges) && !m.statusBusy && m.src != nil {
			m.statusBusy = true
			cmds = append(cmds, m.loadStatus())
		}
		return m, tea.Batch(append(cmds, m.tick())...)
	case settledMsg:
		if msg.n == m.moves {
			return m, m.ensure()
		}
		return m, nil
	case repoMsg:
		if msg.src != m.src {
			return m, nil // from a repository grove has left
		}
		m.busy = false
		if msg.filter != m.filter {
			// Read before the filter changed: read again.
			m.busy = true
			return m, m.startReload()
		}
		m.apply(msg)
		return m, m.ensure()
	case statusMsg:
		if msg.src != m.src {
			return m, nil
		}
		m.statusBusy = false
		m.applyStatus(msg)
		return m, m.ensure()
	case detailMsg:
		if msg.stash {
			m.stashDetails[msg.id] = msg.d
		} else {
			m.details[msg.id] = msg.d
		}
		return m, m.ensureChangeDiff()
	case changeDiffMsg:
		m.changeDiffs[msg.key] = msg.d
		return m, nil
	case blameMsg:
		return m.applyBlame(msg), nil
	case lineLogMsg:
		return m.applyLineLog(msg), nil
	case opMsg:
		return m.applyOp(msg)
	case builtMsg:
		if msg.err != nil {
			m.setNote(msg.err.Error(), true)
			return m, nil
		}
		return msg.then(m, msg.cmds)
	case messageMsg:
		if msg.err != nil {
			m.setNote(msg.err.Error(), true)
			return m, nil
		}
		return msg.then(m, msg.msg)
	case diffMsg:
		if msg.src != m.src {
			return m, nil
		}
		m.diffs[msg.path] = msg.d
		m.clampHunk()
		return m, nil
	case baseMsg:
		return m.applyBase(msg)
	case pullModeMsg:
		return m.applyPullMode(msg)
	case planMsg:
		if m.plan != nil && m.plan.op == msg.op {
			m.plan.p, m.plan.err, m.plan.loading = msg.p, msg.err, false
		}
		return m, nil
	case tea.KeyMsg:
		return withMore(m.handleKey(msg))
	case tea.MouseMsg:
		return withMore(m.handleMouse(msg))
	}
	return m, nil
}

// limit is how many commits the graph reads.
func (m Model) limit() int {
	if m.logLimit > 0 {
		return m.logLimit
	}
	return logMax
}

// withMore reads logMax more commits when the Graph's selection has come
// near the end of those read, and there may be more: history is read a
// part at a time, as you scroll into it.
func withMore(tm tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m, ok := tm.(Model)
	if !ok || m.tab != tabGraph || m.busy || !m.loaded || len(m.commits) < m.limit() {
		return tm, cmd
	}
	if m.panes[tabGraph].cur.Pos < len(m.commits)-m.listRows() {
		return tm, cmd
	}
	m.logLimit = m.limit() + logMax
	m.busy = true
	m.setNote(fmt.Sprintf("reading %d more commits …", logMax), false)
	return m, tea.Batch(cmd, m.startReload())
}

func (m *Model) setNote(s string, isErr bool) {
	m.note, m.noteErr, m.noteUntil = s, isErr, m.now().Add(6*time.Second)
}

// apply takes in a fresh reading of the repository.
func (m *Model) apply(r repoMsg) {
	m.loaded = true
	m.loadErr = r.err
	if r.err != nil {
		return
	}
	selected := m.selectedCommitID()
	selRef := m.selectedRefName()
	m.info, m.stamp = r.info, r.stamp
	git.SetAbbrev(r.info.Abbrev)
	m.commits, m.reflog, m.lost = r.commits, r.reflog, r.lost
	m.stashes, m.remotes = r.stashes, r.remotes
	m.worktrees, m.submodules = r.worktrees, r.submodules
	m.index = make(map[string]int, len(m.commits))
	gc := make([]graph.Commit, len(m.commits))
	for i, c := range m.commits {
		m.index[c.ID] = i
		gc[i] = graph.Commit{ID: c.ID, Parents: c.Parents}
	}
	m.rows = graph.Layout(gc)
	m.glines, m.lineOf = graphLines(m.rows, m.lines)
	m.refsAt = map[string][]git.Ref{}
	for _, ref := range r.refs {
		if ref.Kind != git.Other && !strings.HasSuffix(ref.Name, "/HEAD") {
			m.refsAt[ref.Commit] = append(m.refsAt[ref.Commit], ref)
		}
	}
	for id := range m.refsAt {
		plan.SortRefs(m.refsAt[id], m.info.Branch)
	}
	m.refs = nil
	for _, ref := range r.refs {
		if ref.Kind != git.Other && !strings.HasSuffix(ref.Name, "/HEAD") {
			m.refs = append(m.refs, ref)
		}
	}
	plan.SortRefs(m.refs, m.info.Branch)
	// Keep the selection on the same commit and ref across reloads.
	if i, ok := m.index[selected]; ok {
		m.panes[tabGraph].cur.Pos = i
	}
	for i, ref := range m.branchRefs() {
		if ref.Name == selRef {
			m.panes[tabBranches].cur.Pos = i
		}
	}
	m.panes[tabGraph].cur.Pos = min(m.panes[tabGraph].cur.Pos, max(0, len(m.commits)-1))
	m.panes[tabBranches].cur.Pos = min(m.panes[tabBranches].cur.Pos, max(0, m.branchLen()-1))
	m.panes[tabReflog].cur.Pos = min(m.panes[tabReflog].cur.Pos, max(0, len(m.reflog)-1))
	m.panes[tabStash].cur.Pos = min(m.panes[tabStash].cur.Pos, max(0, len(m.stashes)-1))
	// Copied commits stay while something still reaches them, a ref or the
	// reflog.
	inReflog := map[string]bool{}
	for _, e := range m.reflog {
		inReflog[e.ID] = true
	}
	var keep []string
	for _, id := range m.copied {
		if _, ok := m.index[id]; ok || inReflog[id] {
			keep = append(keep, id)
		}
	}
	m.copied = keep
}

func (m *Model) applyStatus(s statusMsg) {
	m.statusErr = s.err
	if s.err != nil {
		return
	}
	sel, dir := m.selectedFile(), m.selectedDir()
	m.status = &s.st
	files := m.files()
	rows := m.changeRows()
	for i, r := range rows {
		if sel != nil && r.file >= 0 && files[r.file].Path == sel.Path || dir != "" && r.dir == dir {
			m.panes[tabChanges].cur.Pos = i
		}
	}
	m.panes[tabChanges].cur.Pos = min(m.panes[tabChanges].cur.Pos, max(0, len(rows)-1))
	// Diffs are cached until the status says the file changed. The work
	// tree can change without the status line changing (more edits to a
	// modified file), so the selected file's diff is read again, and shown
	// meanwhile.
	for path, d := range m.diffs {
		if f := m.fileByPath(path); f == nil || *f != d.status {
			delete(m.diffs, path)
		}
	}
	if f := m.selectedFile(); f != nil {
		if d := m.diffs[f.Path]; d != nil && !d.loading {
			d.stale = true
		}
	}
}

// ensure starts loading whatever the current screen needs and lacks.
func (m Model) ensure() tea.Cmd {
	if m.src == nil || !m.loaded {
		return nil
	}
	if f := m.cfiles[m.tab]; f.open && f.from != "" {
		if key := compareKey(f.from, f.id); m.details[key] == nil {
			m.details[key] = &commitDetail{loading: true}
			return m.loadCompare(f.from, f.id)
		}
		return nil
	}
	switch m.tab {
	case tabGraph:
		if id := m.selectedCommitID(); id != "" && m.details[id] == nil {
			m.details[id] = &commitDetail{loading: true}
			return m.loadDetail(id)
		}
	case tabChanges:
		if f := m.selectedFile(); f != nil {
			switch d := m.diffs[f.Path]; {
			case d == nil:
				m.diffs[f.Path] = &fileDiff{loading: true, status: *f}
				return m.loadDiff(*f)
			case d.stale && !d.reloading:
				d.reloading = true
				return m.loadDiff(*f)
			}
		}
	case tabReflog:
		if e := m.selectedReflog(); e != nil && m.details[e.ID] == nil {
			m.details[e.ID] = &commitDetail{loading: true}
			return m.loadDetail(e.ID)
		}
	case tabStash:
		if e := m.selectedStash(); e != nil && m.stashDetails[e.ID] == nil {
			m.stashDetails[e.ID] = &commitDetail{loading: true}
			return m.loadStashDetail(e.ID)
		}
	}
	return nil
}

func (m Model) header() chrome.Header {
	active := int(m.tab)
	if m.help {
		active = -1
	}
	var status []string
	switch {
	case m.src == nil:
		status = []string{style.FG(style.C.Yellow).Render("○") + style.S.Muted.Render(" not a repository")}
	default:
		r := m.info
		where := style.FG(colHead()).Render("⎇ ") + style.S.Subtle.Render(repo.Clean(r.Branch))
		if r.Branch == "" {
			where = style.FG(colTag()).Render("◆ ") + style.S.Subtle.Render("detached")
		}
		if r.Head != "" {
			where += style.S.Muted.Render(" @ " + git.Short(r.Head))
		} else if m.loaded {
			where += style.S.Muted.Render(" · no commits")
		}
		name := style.S.Subtle.Render(r.Name)
		if len(m.parents) > 0 {
			// In a submodule: where it sits, and that esc goes back.
			name = style.S.Muted.Render(m.parents[len(m.parents)-1].name+" › ") + name
		}
		status = []string{name, where, m.stateItem()}
	}
	return chrome.Header{Logo: logo, Tabs: tabs, Active: active, Status: status}
}

// stateItem is the header's last item: an operation in progress, or how
// much is uncommitted.
func (m Model) stateItem() string {
	switch {
	case m.running != "":
		return style.FG(colMod()).Render("⟳ ") + style.S.Subtle.Render(cut(repo.Clean(m.running), 40))
	case m.info.State != "":
		return style.FG(colDel()).Render("● ") + style.S.Bold.Render(m.info.State)
	case m.status == nil:
		return style.S.Muted.Render("○ reading")
	}
	n := len(m.status.Files)
	if n == 0 {
		return style.FG(colAdd()).Render("● ") + style.S.Muted.Render("clean")
	}
	return style.FG(colMod()).Render("● ") + style.S.Muted.Render(fmt.Sprintf("%d changed", n))
}

// View implements tea.Model.
func (m Model) View() string {
	bw, bh := chrome.BodySize(m.w, m.h)
	var body string
	hints := m.hints()
	switch {
	case m.help:
		body = chrome.HelpScrolled(style.S.Muted.Render("grove "+m.version), m.helpFor(), helpNote, bw, bh, m.helpOff)
		all := "all keys"
		if m.helpAll {
			all = "this view's keys"
		}
		hints = []string{chrome.Hint("↑↓", "scroll"), chrome.Hint("a", all), chrome.Hint("esc", "close")}
	case m.tab == tabLearn:
		body = widget.Card("Learn", style.S.Muted.Render(format.Percent(m.learn.ScrollPercent()*100)),
			strings.Split(m.learn.View(), "\n"), bw, bh, false)
	case m.src == nil:
		body = m.notRepo(bw, bh)
	case !m.loaded:
		body = chrome.Loading(logo, "reading git log --all --topo-order …", bw, bh)
	case m.loadErr != nil:
		body = widget.Card(tabs[m.tab].Name, "", append([]string{"", style.FG(colDel()).Render("git failed")},
			wrap(m.loadErr.Error(), widget.CardInner(bw), style.S.Muted)...), bw, bh, false)
	case m.plan != nil:
		body = m.viewPlan(bw, bh)
	case m.blame != nil:
		body = m.viewBlame(bw, bh)
	case m.tab == tabGraph:
		body = m.viewGraph(bw, bh)
	case m.tab == tabChanges:
		body = m.viewChanges(bw, bh)
	case m.tab == tabBranches:
		body = m.viewBranches(bw, bh)
	case m.tab == tabReflog:
		body = m.viewReflog(bw, bh)
	case m.tab == tabStash:
		body = m.viewStash(bw, bh)
	}
	footer := m.footer()
	if m.help {
		footer = chrome.Footer(hints, "", m.w)
	}
	return chrome.Screen{Header: m.header(), Body: body, Footer: footer}.Render(m.w, m.h)
}

func (m Model) noteText() string {
	if m.note == "" || m.now().After(m.noteUntil) {
		return ""
	}
	if m.noteErr {
		return style.FG(colDel()).Render(m.note)
	}
	return style.S.Muted.Render(m.note)
}

// notRepo explains what grove needs when it was started outside a
// repository.
func (m Model) notRepo(w, h int) string {
	if s, open := m.side(w, h); open {
		return s // the recent repositories (ctrl+r)
	}
	inner := widget.CardInner(w)
	body := []string{style.S.Big.Render("Not a repository"), ""}
	body = append(body, wrap("grove shows a git repository: start it inside a work tree, or give it a path (grove ~/code/project). "+
		"To look around first, grove --demo opens a made-up one.", inner, style.S.Subtle)...)
	if len(recent.Load(m.recent)) > 0 {
		body = append(body, "")
		body = append(body, wrap("ctrl+r lists the repositories grove opened before.", inner, style.S.Subtle)...)
	}
	body = append(body, "")
	body = append(body, wrap("git decides what a repository is: it walks up from the current directory looking for .git, "+
		"and git rev-parse --show-toplevel says where it found one.", inner, style.S.Muted)...)
	return widget.Card(tabs[m.tab].Name, "", body, w, h, true)
}

// wrap breaks text into lines of at most w cells, styled.
func wrap(s string, w int, st lipgloss.Style) []string {
	var out []string
	for _, l := range format.Wrap(s, max(1, w)) {
		out = append(out, st.Render(l))
	}
	return out
}
