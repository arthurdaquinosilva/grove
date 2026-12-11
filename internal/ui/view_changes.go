package ui

import (
	"fmt"
	"strings"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// Columns of the changes table.
const (
	ccStaged = iota
	ccUnstaged
	ccPath
)

// files are the paths the Changes view lists: conflicts first, then the
// rest in git's order (by path). Ignored files are left out.
func (m Model) files() []git.FileStatus {
	if m.status == nil {
		return nil
	}
	var conflicts, rest []git.FileStatus
	for _, f := range m.status.Files {
		switch {
		case f.Kind == git.Ignored:
		case f.Conflicted():
			conflicts = append(conflicts, f)
		default:
			rest = append(rest, f)
		}
	}
	return append(conflicts, rest...)
}

func (m Model) selectedFile() *git.FileStatus {
	fs := m.files()
	if p := m.panes[tabChanges].cur.Pos; p >= 0 && p < len(fs) {
		return &fs[p]
	}
	return nil
}

func (m Model) fileByPath(path string) *git.FileStatus {
	for _, f := range m.files() {
		if f.Path == path {
			return &f
		}
	}
	return nil
}

func (m Model) viewChanges(w, h int) string {
	if m.status == nil {
		if m.statusErr != nil {
			return widget.Card("Changes", "", append([]string{"", style.FG(colDel()).Render("git status failed")},
				wrap(m.statusErr.Error(), widget.CardInner(w), style.S.Muted)...), w, h, false)
		}
		return chrome.Loading(logo, "reading git status --porcelain=v2 …", w, h)
	}
	p := m.panes[tabChanges]
	return master(w, h, p.focus, m.changesTable, func(w, h int, focused bool) string {
		f := m.selectedFile()
		title := "Nothing to commit"
		if f != nil {
			title = format.Truncate(repo.Clean(f.Path), max(8, w-20))
		}
		lines, _ := m.fileLines(widget.CardInner(w))
		return scrollCard(title, "", lines, p.scroll, w, h, focused)
	})
}

// counts are how many paths have staged changes, unstaged changes, and
// are untracked.
func (m Model) counts() (staged, unstaged, untracked, conflicts int) {
	for _, f := range m.files() {
		switch {
		case f.Kind == git.Untracked:
			untracked++
		case f.Conflicted():
			conflicts++
		default:
			if f.HasStaged() {
				staged++
			}
			if f.HasUnstaged() {
				unstaged++
			}
		}
	}
	return
}

func (m Model) changesTable(w, h int) string {
	files := m.files()
	s, u, n, c := m.counts()
	var parts []string
	add := func(k int, word string) {
		if k > 0 {
			parts = append(parts, style.S.Big.Render(fmt.Sprint(k))+style.S.Muted.Render(" "+word))
		}
	}
	add(c, "in conflict")
	add(s, "staged")
	add(u, "unstaged")
	add(n, "untracked")
	above := []string{strings.Join(parts, style.S.Muted.Render("   ")), ""}
	if len(parts) == 0 {
		above = []string{style.S.Big.Render("Clean") + style.S.Muted.Render("  the work tree and index match HEAD"), ""}
	}
	cols := []widget.Column{
		{ID: ccStaged, Title: "STAGED", Width: 8},
		{ID: ccUnstaged, Title: "UNSTAGED", Width: 8},
		{ID: ccPath, Title: "PATH", Width: 12, Flex: true},
	}
	cell := func(i int, c widget.Column, sel bool) string {
		f := files[i]
		switch c.ID {
		case ccStaged:
			if f.Kind == git.Untracked {
				return changeWord('.', sel)
			}
			return changeWord(f.Staged, sel)
		case ccUnstaged:
			if f.Kind == git.Untracked {
				return changeWord('?', sel)
			}
			return changeWord(f.Unstaged, sel)
		case ccPath:
			path := repo.Clean(f.Path)
			if f.OldPath != "" {
				path = repo.Clean(f.OldPath) + " → " + path
			}
			return paint(path, sel, style.S.Text.Render)
		}
		return ""
	}
	t := widget.Table{Columns: cols, Rows: len(files), Cell: cell, Cursor: m.panes[tabChanges].cur, Above: above}
	return t.Render("Changes", "", w, h, !m.panes[tabChanges].focus)
}

// diffLinesMax is the most lines the Changes detail lays out: past it,
// git diff is the better tool.
const diffLinesMax = 4000

// hunkRef is one hunk the Changes detail shows: in the staged diff or the
// unstaged one.
type hunkRef struct {
	staged bool
	i      int
}

// hunks lists the selected file's hunks in display order: staged first.
func (m Model) hunks() (refs []hunkRef, d *fileDiff) {
	f := m.selectedFile()
	if f == nil {
		return nil, nil
	}
	d = m.diffs[f.Path]
	if d == nil || d.loading {
		return nil, d
	}
	for i := range d.staged.Hunks {
		refs = append(refs, hunkRef{true, i})
	}
	if f.Kind != git.Untracked { // an untracked file is staged whole
		for i := range d.unstaged.Hunks {
			refs = append(refs, hunkRef{false, i})
		}
	}
	return refs, d
}

func (m *Model) clampHunk() {
	refs, _ := m.hunks()
	m.hunk = max(0, min(m.hunk, len(refs)-1))
}

// fileLines is the Changes detail: the three versions of the file and the
// diffs between them. It also returns the line each hunk starts at, to
// scroll the selected one into view.
func (m Model) fileLines(w int) ([]string, []int) {
	f := m.selectedFile()
	if f == nil {
		return wrap("The work tree, the index and HEAD all match: git commit would have nothing to record.", w, style.S.Muted), nil
	}
	d := m.diffs[f.Path]
	var out []string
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
		out = append(out, kv(name, v+style.S.Muted.Render(format.Truncate(note, max(0, w-kw-idw()-10))), kw))
	}
	switch f.Kind {
	case git.Untracked:
		ver("HEAD", "", "", "")
		ver("index", "", "", "")
		work := ""
		if d != nil {
			work = d.work
		}
		ver("work tree", work, "", "  untracked: git does not know it yet")
	case git.Unmerged:
		ver("HEAD", f.IDHead, f.ModeHead, "  ours")
		out = append(out, kv("index", style.FG(colDel()).Render("conflict")+style.S.Muted.Render(": stages 1, 2 and 3 hold base, ours, theirs"), kw))
		ver("work tree", "", f.ModeWork, "  with conflict markers")
	default:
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
		return append(out, "", style.S.Muted.Render("reading git diff …")), nil
	case d.err != nil:
		return append(out, "", style.FG(colDel()).Render(format.Truncate(d.err.Error(), w))), nil
	}
	refs, _ := m.hunks()
	starts := make([]int, len(refs))
	k := 0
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
			hdr := format.Truncate(repo.Clean(h.Header), w)
			sel := m.panes[tabChanges].focus && k < len(refs) && refs[k] == (hunkRef{staged, i}) && k == m.hunk
			if k < len(refs) && refs[k] == (hunkRef{staged, i}) {
				starts[k] = len(out)
				k++
			}
			if sel {
				out = append(out, style.Selected().Render(layout.Fit(hdr, w)))
			} else {
				out = append(out, style.FG(style.C.Accent).Render(hdr))
			}
			out = append(out, diffLines(h, w)...)
		}
	}
	section("Staged · HEAD → index", d.staged, true)
	unstagedTitle := "Unstaged · index → work tree"
	if f.Kind == git.Untracked {
		unstagedTitle = "Untracked · the whole file"
	}
	section(unstagedTitle, d.unstaged, false)
	return out, starts
}

// versionsNote explains a file's state in a sentence.
func versionsNote(f git.FileStatus) string {
	switch {
	case f.Kind == git.Untracked:
		return "git add would copy it into the index as a new blob; until then git status lists it but no commit can include it."
	case f.Conflicted():
		return "A merge left both sides here: edit the file to resolve it, then git add it to put one version back in the index."
	case f.HasStaged() && f.HasUnstaged():
		return "Staged and unstaged at once: the index holds one version (what git commit would record) and the work tree a newer one. git add copies the newer one in."
	case f.HasStaged():
		return "The index holds the version git commit would record, and the work tree matches it."
	case f.Unstaged == 'D':
		return "Deleted from the work tree but still in the index: git commit would keep it until git add or git rm records the deletion."
	default:
		return "Changed in the work tree only: git commit would not include it until git add copies it into the index."
	}
}
