package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/ops"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// A custom patch, as lazygit builds one: files, hunks or lines picked
// from one commit's diff (space in its files, and in a file's diff), then
// taken out of the commit, moved into a commit of its own or to the
// index, or applied to the work tree (ctrl+p).
type customPatch struct {
	commit string
	label  string
	files  map[string]*patchFile // by path
}

// patchFile is one file's part of the patch: its diff, and the changed
// lines picked from it, by hunk.
type patchFile struct {
	ch  git.Change
	d   git.FileDiff
	sel map[int]map[int]bool
}

// lines counts the lines picked.
func (f *patchFile) lines() int {
	n := 0
	for _, h := range f.sel {
		for _, on := range h {
			if on {
				n++
			}
		}
	}
	return n
}

// changed lists a diff's changed lines as (hunk, line) pairs, in order.
func changed(d git.FileDiff) [][2]int {
	var out [][2]int
	for i, h := range d.Hunks {
		for j, l := range h.Lines {
			if l != "" && (l[0] == '+' || l[0] == '-') {
				out = append(out, [2]int{i, j})
			}
		}
	}
	return out
}

// whole reports whether every changed line of f's diff is picked.
func (f *patchFile) whole() bool {
	cs := changed(f.d)
	return len(cs) > 0 && f.lines() == len(cs)
}

// canPatch reports whether the commit files open here can feed a patch:
// a commit of the graph against its parent, not a stash or a comparison.
func (m Model) canPatch() bool {
	f := m.cfiles[m.tab]
	return m.tab == tabGraph && f.open && !f.stash && f.from == ""
}

// patchFor is the patch's entry for the selected file, made if need be,
// once the patch is this commit's: a patch from another commit is
// replaced after asking.
func (m Model) withPatch(do func(m Model, pf *patchFile) Model) (Model, tea.Cmd) {
	if !m.canPatch() {
		m.setNote("a patch is picked from a commit's own changes: enter on a commit in the Graph", true)
		return m, nil
	}
	ch, key := m.selectedChange()
	if ch == nil {
		return m, nil
	}
	cd := m.changeDiffs[key]
	if cd == nil || cd.loading {
		m.setNote("reading its diff: try again in a moment", false)
		return m, m.ensureChangeDiff()
	}
	if cd.err != nil {
		m.setNote(cd.err.Error(), true)
		return m, nil
	}
	if cd.d.Binary || len(cd.d.Hunks) == 0 {
		m.setNote("no lines to pick: a binary file, or a change of mode or name only", true)
		return m, nil
	}
	f := m.cfiles[m.tab]
	start := func(m Model) (Model, tea.Cmd) {
		if m.patch == nil || m.patch.commit != f.id {
			m.patch = &customPatch{commit: f.id, label: f.label, files: map[string]*patchFile{}}
		}
		p := *m.patch
		p.files = map[string]*patchFile{}
		for k, v := range m.patch.files {
			c := *v
			c.sel = map[int]map[int]bool{}
			for h, ls := range v.sel {
				c.sel[h] = map[int]bool{}
				for l, on := range ls {
					c.sel[h][l] = on
				}
			}
			p.files[k] = &c
		}
		pf := p.files[ch.Path]
		if pf == nil {
			pf = &patchFile{ch: *ch, d: cd.d, sel: map[int]map[int]bool{}}
			p.files[ch.Path] = pf
		}
		m.patch = &p
		m = do(m, pf)
		if pf.lines() == 0 {
			delete(m.patch.files, ch.Path)
		}
		if len(m.patch.files) == 0 {
			m.patch = nil
			m.setNote("the patch is empty", false)
		} else {
			m.setNote(m.patchSummary()+" · ctrl+p: what to do with it", false)
		}
		return m, nil
	}
	if m.patch != nil && m.patch.commit != f.id {
		return m.confirm(fmt.Sprintf("The patch holds changes from %s: start a new one from %s?", git.Short(m.patch.commit), git.Short(f.id)),
			func(m Model) (Model, tea.Cmd) { m.patch = nil; return start(m) })
	}
	return start(m)
}

// toggleLines picks the lines given, or drops them all when all are
// picked already.
func toggleLines(pf *patchFile, ls [][2]int) {
	all := true
	for _, l := range ls {
		if !pf.sel[l[0]][l[1]] {
			all = false
		}
	}
	for _, l := range ls {
		if pf.sel[l[0]] == nil {
			pf.sel[l[0]] = map[int]bool{}
		}
		if all {
			delete(pf.sel[l[0]], l[1])
		} else {
			pf.sel[l[0]][l[1]] = true
		}
	}
}

// patchSummary says what the patch holds.
func (m Model) patchSummary() string {
	if m.patch == nil {
		return ""
	}
	n := 0
	for _, f := range m.patch.files {
		n += f.lines()
	}
	return fmt.Sprintf("patch: %s, %s from %s", plural(len(m.patch.files), "file", "files"), plural(n, "line", "lines"), git.Short(m.patch.commit))
}

// patchMark is the mark a file gets in the commit's files: ● when the
// patch has it whole, ◐ when it has some of its lines.
func (m Model) patchMark(path string, plain bool) string {
	f := m.cfiles[m.tab]
	if m.patch == nil || m.patch.commit != f.id || !m.canPatch() {
		return ""
	}
	pf := m.patch.files[path]
	switch {
	case pf == nil:
		return "  "
	case pf.whole():
		return paint("● ", plain, style.FG(colMod()).Render)
	}
	return paint("◐ ", plain, style.FG(colMod()).Render)
}

// patchText is the patch as one diff: forward (from the commit's parent)
// or reverse (to take it out of the commit).
func (p *customPatch) text(reverse bool) (string, error) {
	paths := make([]string, 0, len(p.files))
	for k := range p.files {
		paths = append(paths, k)
	}
	sort.Strings(paths)
	var b strings.Builder
	for _, k := range paths {
		f := p.files[k]
		t, err := f.d.Select(f.sel, reverse)
		if err != nil {
			return "", fmt.Errorf("%s: %v", repo.Clean(k), err)
		}
		b.WriteString(t)
	}
	return b.String(), nil
}

// patchMenu is what to do with the patch (ctrl+p).
func (m Model) patchMenu() (Model, tea.Cmd) {
	p := m.patch
	if p == nil {
		m.setNote("no patch yet: in a commit's files, space picks a file, and in its diff, space a line", true)
		return m, nil
	}
	short := git.Short(p.commit)
	src, head := m.src, m.info.Head
	patchPath := repo.FilePath(m.info.GitDir, "patch")
	msgPath := repo.FilePath(m.info.GitDir, "patch-message")
	reverse, rerr := p.text(true)
	forward, ferr := p.text(false)
	if rerr != nil || ferr != nil {
		m.setNote(fmt.Sprint(firstErr(rerr, ferr)), true)
		return m, nil
	}
	clear := func(m Model) (Model, tea.Cmd) { m.patch = nil; return m, nil }
	files := func(patch string) map[string]string { return map[string]string{"patch": patch} }
	take := func(msg string) func(context.Context) ([]repo.Command, error) {
		return func(c context.Context) ([]repo.Command, error) {
			mp := ""
			if msg != "" {
				mp = msgPath
			}
			cmd, err := ops.RemovePatch(c, src, head, p.commit, patchPath, mp)
			if err != nil {
				return nil, err
			}
			cmd.Files = files(reverse)
			if msg != "" {
				cmd.Files["patch-message"] = msg
			}
			return []repo.Command{cmd}, nil
		}
	}
	rewrite := func(note string, f func(context.Context) ([]repo.Command, error), extra ...repo.Command) step {
		return func(m Model) (Model, tea.Cmd) {
			return m, m.build(f, func(m Model, cmds []repo.Command) (Model, tea.Cmd) {
				return m.runThen(note, clear, append(cmds, extra...)...)
			})
		}
	}
	subject := ""
	if i, ok := m.index[p.commit]; ok {
		subject = m.commits[i].Subject
	}
	apply := func(rev bool) step {
		return func(m Model) (Model, tea.Cmd) {
			args, text, note := []string{"apply", patchPath}, forward, "applied the patch to the work tree"
			if rev {
				args, text, note = []string{"apply", "--reverse", patchPath}, reverse, "applied the patch in reverse to the work tree"
			}
			c := gitCmd(args...)
			c.Files = files(text)
			return m.runThen(note, clear, c)
		}
	}
	return m.openMenu("Patch from "+short,
		menuItem{widget.MenuItem{Key: "d", Label: "Remove it from the commit", Desc: "rebase: after picking " + short + ", git apply --reverse --index and amend"},
			rewrite("took the patch out of "+short, take(""))},
		menuItem{widget.MenuItem{Key: "n", Label: "Move it into a new commit after it…", Desc: "take it out, then commit it on its own, with a message you write"},
			func(m Model) (Model, tea.Cmd) {
				return m.writeMessage("Commit the patch", subject+" (part)\n", func(m Model, msg string) (Model, tea.Cmd) {
					return rewrite("moved the patch into a new commit after "+short, take(msg))(m)
				})
			}},
		menuItem{widget.MenuItem{Key: "i", Label: "Move it out to the index", Desc: "take it out of " + short + ", then stage it on top: git apply --index"},
			func(m Model) (Model, tea.Cmd) {
				out := gitCmd("apply", "--index", patchPath)
				out.Files = files(reverse)
				return rewrite("moved the patch out of "+short+" to the index", take(""), out)(m)
			}},
		menuItem{widget.MenuItem{Key: "a", Label: "Apply it to the work tree", Desc: "git apply: the changes, as uncommitted ones"}, apply(false)},
		menuItem{widget.MenuItem{Key: "r", Label: "Apply it in reverse to the work tree", Desc: "git apply --reverse: undo the changes, as uncommitted ones"}, apply(true)},
		menuItem{widget.MenuItem{Key: "c", Label: "Copy it", Desc: "the patch as git format, to the clipboard"},
			func(m Model) (Model, tea.Cmd) { return m.copyText("the patch", forward) }},
		menuItem{widget.MenuItem{Key: "x", Label: "Reset it", Desc: "drop every line picked"}, func(m Model) (Model, tea.Cmd) {
			m.patch = nil
			m.setNote("dropped the patch", false)
			return m, nil
		}},
	)
}

func firstErr(es ...error) error {
	for _, e := range es {
		if e != nil {
			return e
		}
	}
	return nil
}

// pickKey handles a commit file's diff while picking lines: ↑↓ go from
// changed line to changed line, space picks one, a picks its hunk. It
// reports whether it took the key.
func (m Model) pickKey(k string) (Model, tea.Cmd, bool) {
	if !m.canPatch() || !m.cfiles[m.tab].focus {
		return m, nil, false
	}
	ch, key := m.selectedChange()
	cd := m.changeDiffs[key]
	if ch == nil || cd == nil || cd.loading || cd.err != nil {
		return m, nil, false
	}
	cs := changed(cd.d)
	if len(cs) == 0 {
		return m, nil, false
	}
	f := m.cfiles[m.tab]
	at, found := 0, false
	for i, c := range cs {
		if c == f.pick {
			at, found = i, true
		}
	}
	switch k {
	case "up", "k", "down", "j":
		switch {
		case !found: // the diff arrived after the focus: start at the top
		case k == "up" || k == "k":
			at = max(0, at-1)
		default:
			at = min(len(cs)-1, at+1)
		}
		f.pick = cs[at]
		m.cfiles[m.tab] = f
		m.showPick()
		return m, nil, true
	case " ":
		cur := cs[at]
		mm, cmd := m.withPatch(func(m Model, pf *patchFile) Model {
			toggleLines(pf, [][2]int{cur})
			return m
		})
		return mm, cmd, true
	case "a":
		var hunk [][2]int
		for _, c := range cs {
			if c[0] == cs[at][0] {
				hunk = append(hunk, c)
			}
		}
		mm, cmd := m.withPatch(func(m Model, pf *patchFile) Model {
			toggleLines(pf, hunk)
			return m
		})
		return mm, cmd, true
	}
	return m, nil, false
}

// showPick scrolls the diff so the line being picked is in view, and
// starts on the first changed line.
func (m *Model) showPick() {
	f := m.cfiles[m.tab]
	_, key := m.selectedChange()
	cd := m.changeDiffs[key]
	if cd == nil || cd.loading {
		return
	}
	if cs := changed(cd.d); len(cs) > 0 {
		ok := false
		for _, c := range cs {
			ok = ok || c == f.pick
		}
		if !ok {
			f.pick = cs[0]
		}
	}
	lines, at := m.changeDiffRows(widget.CardInner(m.detailW()))
	rows := m.detailRows()
	if at >= 0 {
		if at < f.scroll+1 {
			f.scroll = max(0, at-2)
		}
		if at >= f.scroll+rows-1 {
			f.scroll = at - rows + 3
		}
	}
	f.scroll = clampScroll(f.scroll, len(lines), rows)
	m.cfiles[m.tab] = f
}
