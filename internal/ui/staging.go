package ui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// lineRef is one changed line of the selected file's diffs, in display
// order: staged hunks first.
type lineRef struct {
	staged bool
	hunk   int
	idx    int // into the hunk's Lines
}

// lineRefs lists the changed lines that can be staged or unstaged one by
// one. An untracked file is staged whole, so it has none.
func (m Model) lineRefs() []lineRef {
	f := m.selectedFile()
	if f == nil || f.Kind == git.Untracked || f.Conflicted() {
		return nil
	}
	d := m.diffs[f.Path]
	if d == nil || d.loading {
		return nil
	}
	var out []lineRef
	add := func(fd git.FileDiff, staged bool) {
		for h, hk := range fd.Hunks {
			for i, l := range hk.Lines {
				if l != "" && (l[0] == '+' || l[0] == '-') {
					out = append(out, lineRef{staged, h, i})
				}
			}
		}
	}
	add(d.staged, true)
	add(d.unstaged, false)
	return out
}

// selectedLines is the range of lineRefs under the cursor: from the
// anchor (v) to the selected line.
func (m Model) selectedLines() (lo, hi int) {
	lo, hi = m.line, m.line
	if a := m.panes[tabChanges].anchor; a >= 0 {
		lo, hi = min(a, m.line), max(a, m.line)
	}
	return lo, hi
}

// stagingInfo is the detail card's info: what space acts on.
func (m Model) stagingInfo() string {
	f := m.selectedFile()
	if f == nil || !m.panes[tabChanges].focus {
		return ""
	}
	if f.Conflicted() {
		if d := m.diffs[f.Path]; d != nil && len(d.conflicts) > 0 {
			return style.S.Muted.Render(fmt.Sprintf("conflict %d of %d", m.conflict+1, len(d.conflicts)))
		}
		return ""
	}
	if !m.lineMode {
		return style.S.Muted.Render("by hunk · a: by line")
	}
	lo, hi := m.selectedLines()
	if hi > lo {
		return style.S.Muted.Render(fmt.Sprintf("%d lines · v: end range", hi-lo+1))
	}
	return style.S.Muted.Render("by line · a: by hunk")
}

// fileLines is the Changes detail: the three versions of the file and the
// diffs between them, or its conflicts. It returns where each hunk
// starts and the row of each lineRef (or each conflict), to scroll the
// selection into view.
// diffHits says which changed line (an index into lineRefs, or -1) is on
// each row of a diff, on the left and on the right.
type diffHits struct {
	rows  map[int][2]int
	split bool
	left  int
}

func (m Model) fileLines(w int) (out []string, hunkRows, rows []int, hits diffHits) {
	hits.rows = map[int][2]int{}
	f := m.selectedFile()
	if f == nil {
		return wrap("The work tree, the index and HEAD all match: git commit would have nothing to record.", w, style.S.Muted), nil, nil, hits
	}
	d := m.diffs[f.Path]
	if f.Conflicted() {
		out, _, rows := m.conflictLines(*f, d, w)
		return out, nil, rows, hits
	}
	out = append(out, heading("Three versions of this file"))
	const kw = 11
	ver := func(name, id, mode, note string) {
		v := style.S.Faint.Render(layout.Fit("none", idw()))
		if id != "" && strings.Trim(id, "0") != "" {
			v = style.S.Subtle.Render(git.Short(id))
		}
		if mode != "" && strings.Trim(mode, "0") != "" {
			v += style.S.Muted.Render("  " + mode)
		}
		// A note too long to sit beside the id goes on the line below it,
		// whole, rather than cut.
		if note != "" && kw+layout.Width(v)+layout.Width(note) > w {
			out = append(out, kv(name, v, kw))
			for _, l := range format.Wrap(strings.TrimSpace(note), max(1, w-kw)) {
				out = append(out, strings.Repeat(" ", kw)+style.S.Muted.Render(l))
			}
			return
		}
		out = append(out, kv(name, v+style.S.Muted.Render(note), kw))
	}
	if f.Kind == git.Untracked {
		ver("HEAD", "", "", "")
		ver("index", "", "", "")
		work := ""
		if d != nil {
			work = d.work
		}
		ver("work tree", work, "", "  untracked: git does not know it yet")
	} else {
		ver("HEAD", f.IDHead, f.ModeHead, "")
		note := "  same as HEAD"
		if f.HasStaged() {
			note = "  staged"
		}
		ver("index", f.IDIndex, f.ModeIndex, note)
		work, note := "", "  same as the index"
		if d != nil {
			work = d.work
		}
		if f.HasUnstaged() {
			note = "  changed since staged"
			if f.Unstaged == 'D' {
				note = "  deleted"
			}
		} else {
			work = f.IDIndex
		}
		ver("work tree", work, f.ModeWork, note)
	}
	out = append(out, "")
	out = append(out, wrap(versionsNote(*f), w, style.S.Muted)...)

	switch {
	case d == nil || d.loading:
		return append(out, "", style.S.Muted.Render("reading git diff …")), nil, nil, hits
	case d.err != nil:
		return append(out, "", style.FG(colDel()).Render(format.Truncate(d.err.Error(), w))), nil, nil, hits
	}
	focus := m.panes[tabChanges].focus
	refs, _ := m.hunks()
	hunkRows = make([]int, len(refs))
	lrefs := m.lineRefs()
	rows = make([]int, len(lrefs))
	lo, hi := m.selectedLines()
	selected := map[lineRef]bool{}
	if focus && m.lineMode {
		for i := lo; i <= hi && i < len(lrefs); i++ {
			selected[lrefs[i]] = true
		}
	}
	at := map[lineRef]int{}
	for i, r := range lrefs {
		at[r] = i
	}
	k := 0
	nw := numWidth(d.staged.Hunks, d.unstaged.Hunks)
	section := func(title string, fd git.FileDiff, staged bool) {
		if len(fd.Hunks) == 0 && !fd.Binary && len(fd.Header) == 0 {
			return
		}
		out = append(out, "", cut(heading(title)+style.S.Muted.Render(" · "+plural(len(fd.Hunks), "hunk", "hunks")), w))
		if fd.Binary {
			out = append(out, style.S.Muted.Render("binary file: no line diff"))
		}
		for _, l := range fd.Header {
			if strings.HasPrefix(l, "rename ") || strings.HasPrefix(l, "similarity") || strings.Contains(l, " mode ") {
				out = append(out, style.S.Muted.Render(format.Truncate(repo.Clean(l), w)))
			}
		}
		if fd.Truncated {
			out = append(out, style.FG(colMod()).Render(cut(fmt.Sprintf("! cut at %s: git diff -- <path> shows it all", format.Bytes(1<<20)), w)))
		}
		for i, h := range fd.Hunks {
			if len(out) > diffLinesMax {
				out = append(out, style.S.Muted.Render(fmt.Sprintf("… %s more", plural(len(fd.Hunks)-i, "hunk", "hunks"))))
				break
			}
			isRef := k < len(refs) && refs[k] == (hunkRef{staged, i})
			sel := focus && !m.lineMode && isRef && k == m.hunk
			if isRef {
				hunkRows[k] = len(out)
				k++
			}
			out = append(out, "", hunkHeader(h, w, sel))
			chosen := map[int]bool{}
			for j := range h.Lines {
				chosen[j] = selected[lineRef{staged, i, j}]
			}
			lay := layoutHunk(prepHunk(f.Path, h), w, nw, chosen, nil)
			start := len(out)
			for j, row := range lay.at {
				hit := [2]int{-1, -1}
				for side, idx := range row {
					if n, ok := at[lineRef{staged, i, idx}]; ok && idx >= 0 {
						hit[side] = n
					}
				}
				hits.rows[start+j] = hit
			}
			hits.split, hits.left = lay.split, lay.left
			for j := range h.Lines {
				if n, ok := at[lineRef{staged, i, j}]; ok {
					if r, ok := lay.first[j]; ok {
						rows[n] = start + r
					}
				}
			}
			out = append(out, lay.rows...)
		}
	}
	section("Staged · HEAD → index", d.staged, true)
	unstagedTitle := "Unstaged · index → work tree"
	if f.Kind == git.Untracked {
		unstagedTitle = "Untracked · the whole file"
	}
	section(unstagedTitle, d.unstaged, false)
	return out, hunkRows, rows, hits
}

// conflictLines shows a conflicted file's conflicts, each side in its
// colour, the selected one highlighted.
func (m Model) conflictLines(f git.FileStatus, d *fileDiff, w int) (out []string, _ []int, rows []int) {
	switch {
	case d == nil || d.loading:
		return []string{style.S.Muted.Render("reading " + repo.Clean(f.Path) + " …")}, nil, nil
	case d.err != nil:
		return []string{style.FG(colDel()).Render(format.Truncate(d.err.Error(), w))}, nil, nil
	}
	n := len(d.conflicts)
	if n == 0 {
		out = append(out, style.S.Big.Render("No conflict markers left"))
		out = append(out, wrap("git still lists the file as unmerged: space (or M, then r) stages it as it is, which tells git it is resolved.", w, style.S.Muted)...)
		return out, nil, nil
	}
	out = append(out, style.S.Big.Render(plural(n, "conflict", "conflicts"))+style.S.Muted.Render("  in "+cut(repo.Clean(f.Path), max(0, w-16))))
	out = append(out, wrap("git could not merge these regions: for each, keep ours (o), theirs (t) or both (b). Once none is left grove stages the file, which marks it resolved.", w, style.S.Muted)...)
	if len(d.conflicts) > 0 && d.conflicts[0].HasBase {
		note := "base is what both sides started from, their merge base: what each side did is how it differs from base."
		if d.baseWorked {
			note += " The file's markers leave it out (git's default merge.conflictStyle); grove worked it out from the index with git merge-file --diff3."
		}
		out = append(out, wrap(note, w, style.S.Muted)...)
	}
	focus := m.panes[tabChanges].focus
	side := func(lines []string, col func() string) {
		for _, l := range lines {
			out = append(out, col()+style.S.Text.Render(format.Truncate(repo.Clean(strings.ReplaceAll(l, "\t", "    ")), max(0, w-2))))
		}
		if len(lines) == 0 {
			out = append(out, style.S.Faint.Render("  (nothing)"))
		}
	}
	for i, c := range d.conflicts {
		rows = append(rows, len(out)+1)
		hdr := fmt.Sprintf("Conflict %d of %d · line %d", i+1, n, c.Start+1)
		if focus && i == m.conflict {
			out = append(out, "", style.Selected().Render(layout.Fit(hdr, w)))
		} else {
			out = append(out, "", heading(hdr))
		}
		ours, theirs := "ours", "theirs"
		if c.OursLabel != "" {
			ours += " · " + repo.Clean(c.OursLabel)
		}
		if c.TheirsLabel != "" {
			theirs += " · " + repo.Clean(c.TheirsLabel)
		}
		if c.HasBase && w >= conflictColumnsMin {
			out = append(out, conflictColumns(c, ours, theirs, w)...)
			continue
		}
		out = append(out, style.FG(colOurs()).Render(cut(ours, w)))
		side(c.Ours, func() string { return style.FG(colOurs()).Render("│ ") })
		if c.HasBase {
			out = append(out, style.S.Muted.Render("base"))
			side(c.Base, func() string { return style.S.Faint.Render("│ ") })
		}
		out = append(out, style.FG(colTheirs()).Render(cut(theirs, w)))
		side(c.Theirs, func() string { return style.FG(colTheirs()).Render("│ ") })
	}
	return out, nil, rows
}

// stagingKey handles keys in the Changes detail: by line, by hunk, or a
// conflict at a time.
func (m Model) stagingKey(k string) (tea.Model, tea.Cmd) {
	f := m.selectedFile()
	if f == nil {
		return m, nil
	}
	if f.Conflicted() {
		return m.conflictKey(k, *f)
	}
	p := &m.panes[tabChanges]
	_, hunkRows, rows, _ := m.fileLines(widget.CardInner(m.detailW()))
	scrollTo := func(row int) {
		rowsN := m.detailRows()
		if row < p.scroll+2 || row >= p.scroll+rowsN-2 {
			p.scroll = max(0, row-rowsN/3)
		}
	}
	switch k {
	case "up", "k", "down", "j":
		d := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1}[k]
		if m.lineMode {
			if n := len(m.lineRefs()); n > 0 {
				m.line = max(0, min(n-1, m.line+d))
				if m.line < len(rows) {
					scrollTo(rows[m.line])
				}
			}
			return m, nil
		}
		refs, _ := m.hunks()
		m.hunk = max(0, min(len(refs)-1, m.hunk+d))
		if m.hunk < len(hunkRows) {
			p.scroll = max(0, hunkRows[m.hunk]-2)
		}
		return m, nil
	case "a":
		m.lineMode = !m.lineMode
		p.anchor = -1
		if !m.lineMode {
			// Select the hunk the line was in.
			if refs := m.lineRefs(); m.line < len(refs) {
				hr, _ := m.hunks()
				for i, h := range hr {
					if h.staged == refs[m.line].staged && h.i == refs[m.line].hunk {
						m.hunk = i
					}
				}
			}
		}
		return m, nil
	case "v":
		if m.lineMode {
			if p.anchor >= 0 {
				p.anchor = -1
			} else {
				p.anchor = m.line
			}
		}
		return m, nil
	case " ", "enter":
		if f.Kind == git.Untracked {
			return m.run("staged "+repo.Clean(f.Path), stageCmd(*f))
		}
		if m.lineMode {
			return m.stageLines(*f)
		}
		return m.stageHunk(*f)
	case "e":
		return m.edit(f.Path, m.selectedFileLine())
	case "x":
		return m.discardMenu(*f)
	}
	if d, ok := move(k, m.detailRows(), len(m.detailLines())); ok {
		p.scroll = clampScroll(p.scroll+d, len(m.detailLines()), m.detailRows())
	}
	return m, nil
}

// applyCmd is git apply --cached for a patch built from the diffs.
func applyCmd(patch string, reverse bool) repo.Command {
	args := []string{"apply", "--cached", "--recount", "--whitespace=nowarn"}
	if reverse {
		args = append(args, "--reverse")
	}
	return repo.Command{Args: append(args, "-"), Stdin: patch}
}

func (m Model) stageHunk(f git.FileStatus) (Model, tea.Cmd) {
	if m.diffOpt.IgnoreSpace {
		m.setNote("the diff ignores whitespace, so its hunks are not git's: ctrl+w shows it all, then stage", true)
		return m, nil
	}
	refs, d := m.hunks()
	if d == nil || m.hunk >= len(refs) {
		return m, nil
	}
	h := refs[m.hunk]
	fd, note := d.unstaged, "staged a hunk of "+repo.Clean(f.Path)
	if h.staged {
		fd, note = d.staged, "unstaged a hunk of "+repo.Clean(f.Path)
	}
	patch := fd.Patch(h.i)
	if patch == "" {
		m.setNote("this hunk was cut short: stage the whole file, or use git add -p", true)
		return m, nil
	}
	return m.run(note, applyCmd(patch, h.staged))
}

// stageLines stages (or unstages) the selected lines: one patch of the
// chosen lines of each hunk they are in.
func (m Model) stageLines(f git.FileStatus) (Model, tea.Cmd) {
	if m.diffOpt.IgnoreSpace {
		m.setNote("the diff ignores whitespace, so its hunks are not git's: ctrl+w shows it all, then stage", true)
		return m, nil
	}
	refs := m.lineRefs()
	d := m.diffs[f.Path]
	if d == nil || len(refs) == 0 {
		return m, nil
	}
	lo, hi := m.selectedLines()
	hi = min(hi, len(refs)-1)
	staged := refs[lo].staged
	sel := map[int]map[int]bool{}
	var order []int
	for i := lo; i <= hi; i++ {
		r := refs[i]
		if r.staged != staged {
			m.setNote("the range spans staged and unstaged lines: select one side", true)
			return m, nil
		}
		if sel[r.hunk] == nil {
			sel[r.hunk] = map[int]bool{}
			order = append(order, r.hunk)
		}
		sel[r.hunk][r.idx] = true
	}
	fd := d.unstaged
	if staged {
		fd = d.staged
	}
	var patch strings.Builder
	for n, h := range order {
		p := fd.PatchLines(h, sel[h], staged)
		if p == "" {
			m.setNote("cannot stage part of a file being created, deleted or cut short: stage the whole file (esc, space)", true)
			return m, nil
		}
		if n > 0 { // one header is enough
			if i := strings.Index(p, "\n@@ "); i >= 0 {
				p = p[i+1:]
			}
		}
		patch.WriteString(p)
	}
	verb := "staged"
	if staged {
		verb = "unstaged"
	}
	m.panes[tabChanges].anchor = -1
	return m.run(fmt.Sprintf("%s %s of %s", verb, plural(hi-lo+1, "line", "lines"), repo.Clean(f.Path)), applyCmd(patch.String(), staged))
}

// selectedFileLine is the work tree line the selection is on, for the
// editor.
func (m Model) selectedFileLine() int {
	refs := m.lineRefs()
	f := m.selectedFile()
	if f == nil || len(refs) == 0 || m.line >= len(refs) {
		return 0
	}
	d := m.diffs[f.Path]
	r := refs[m.line]
	fd := d.unstaged
	if r.staged {
		fd = d.staged
	}
	h := fd.Hunks[r.hunk]
	n := h.NewStart
	for _, l := range h.Lines[:r.idx] {
		if l != "" && l[0] != '-' && l[0] != '\\' {
			n++
		}
	}
	return n
}

func (m Model) conflictKey(k string, f git.FileStatus) (tea.Model, tea.Cmd) {
	d := m.diffs[f.Path]
	p := &m.panes[tabChanges]
	if d == nil || d.loading {
		return m, nil
	}
	_, _, rows, _ := m.fileLines(widget.CardInner(m.detailW()))
	n := len(d.conflicts)
	switch k {
	case "left", "right", "[", "]", "up", "down", "k", "j":
		if n == 0 {
			return m, nil
		}
		dir := 1
		if k == "left" || k == "[" || k == "up" || k == "k" {
			dir = -1
		}
		m.conflict = max(0, min(n-1, m.conflict+dir))
		if m.conflict < len(rows) {
			p.scroll = max(0, rows[m.conflict]-1)
		}
		return m, nil
	case "o", "t", "b":
		if m.conflict >= n {
			return m, nil
		}
		keep := map[string]string{"o": "ours", "t": "theirs", "b": "both"}[k]
		lines := git.Resolve(d.lines, d.conflicts[m.conflict], keep)
		text := strings.Join(lines, "\n")
		if d.eol {
			text += "\n"
		}
		done := len(git.ParseConflicts(lines)) == 0
		path, src, file := f.Path, m.src, f
		what := fmt.Sprintf("kept %s in %s (conflict %d of %d)", keep, path, m.conflict+1, n)
		note := what
		if done {
			what += "; git add -- " + repo.ShellArg(path)
			note = "resolved " + repo.Clean(path) + " and staged it"
		}
		m.conflict = max(0, min(m.conflict, n-2))
		return m.do(note, what, func(c context.Context) error {
			if err := src.WriteFile(path, []byte(text)); err != nil {
				return err
			}
			if done {
				if out, err := src.Exec(c, stageCmd(file)); err != nil {
					return fmt.Errorf("%v: %s", err, out)
				}
			}
			return nil
		})
	case " ", "r":
		if n == 0 {
			return m.run("marked "+repo.Clean(f.Path)+" resolved", stageCmd(f))
		}
		return m.conflictMenu(f)
	case "M":
		return m.conflictMenu(f)
	case "e":
		line := 0
		if m.conflict < n {
			line = d.conflicts[m.conflict].Start + 1
		}
		return m.edit(f.Path, line)
	}
	if d, ok := move(k, m.detailRows(), len(m.detailLines())); ok {
		p.scroll = clampScroll(p.scroll+d, len(m.detailLines()), m.detailRows())
	}
	return m, nil
}

// conflictColumnsMin is the narrowest detail that shows a conflict's three
// sides in columns rather than one under another.
const conflictColumnsMin = 96

// conflictColumns draws a conflict's sides beside each other, ours, base
// and theirs, so a line of one lines up with the same line of the others.
func conflictColumns(c git.Conflict, ours, theirs string, w int) []string {
	cw := (w - 6) / 3
	sep := style.S.Faint.Render(" │ ")
	cell := func(lines []string, i int) string {
		if i >= len(lines) {
			if i == 0 {
				return style.S.Faint.Render(layout.Fit("(nothing)", cw))
			}
			return layout.Fit("", cw)
		}
		return style.S.Text.Render(layout.Fit(format.Truncate(repo.Clean(expandTabs(lines[i])), cw), cw))
	}
	out := []string{style.FG(colOurs()).Render(layout.Fit(cut(ours, cw), cw)) + sep +
		style.S.Muted.Render(layout.Fit("base", cw)) + sep +
		style.FG(colTheirs()).Render(layout.Fit(cut(theirs, cw), cw))}
	n := max(1, len(c.Ours), len(c.Base), len(c.Theirs))
	for i := 0; i < n; i++ {
		out = append(out, cell(c.Ours, i)+sep+cell(c.Base, i)+sep+cell(c.Theirs, i))
	}
	return out
}
