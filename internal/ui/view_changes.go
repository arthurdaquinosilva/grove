package ui

import (
	"fmt"
	"strings"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"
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
	all := m.allFiles()
	if m.fileFilter == filterNone {
		return all
	}
	var out []git.FileStatus
	for _, f := range all {
		if f.Conflicted() || m.fileFilter.keeps(f) {
			out = append(out, f)
		}
	}
	return out
}

// allFiles is every changed path, conflicts first, whatever the filter.
func (m Model) allFiles() []git.FileStatus {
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
	r := m.selectedRow()
	if r == nil || r.file < 0 {
		return nil
	}
	fs := m.files()
	return &fs[r.file]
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
	return m.master(w, h, p.focus, m.changesTable, func(w, h int, focused bool) string {
		if dir := m.selectedDir(); dir != "" {
			return scrollCard("Directory", "", m.dirLines(dir, widget.CardInner(w)), p.scroll, w, h, focused)
		}
		f := m.selectedFile()
		title := "Nothing to commit"
		if f != nil {
			title = format.Truncate(repo.Clean(f.Path), max(8, w-20))
		}
		lines, _, _, _ := m.fileLines(widget.CardInner(w))
		return scrollCard(title, joinInfo(m.diffOptInfo(), m.stagingInfo()), lines, p.scroll, w, h, focused)
	})
}

// counts are how many paths have staged changes, unstaged changes, and
// are untracked.
func (m Model) counts() (staged, unstaged, untracked, conflicts int) {
	for _, f := range m.allFiles() {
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
	t, info := m.changesSpec()
	return t.Render("Changes", info, w, h, !m.panes[tabChanges].focus)
}

// changesSpec is the changes table, and its card's info.
func (m Model) changesSpec() (widget.Table, string) {
	files := m.files()
	rows := m.changeRows()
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
		r := rows[i]
		if r.file < 0 {
			if c.ID != ccPath {
				return ""
			}
			fold := "▾ "
			if m.collapsed[r.dir] {
				fold = "▸ "
			}
			return strings.Repeat("  ", r.depth) + paint(fold+repo.Clean(r.name)+"/", sel, style.S.Subtle.Render)
		}
		f := files[r.file]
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
			if m.tree {
				path = strings.Repeat("  ", r.depth) + "  " + repo.Clean(r.name)
			}
			if f.OldPath != "" {
				path = repo.Clean(f.OldPath) + " → " + path
				if m.tree {
					path = strings.Repeat("  ", r.depth) + "  " + repo.Clean(r.name) + " ← " + repo.Clean(f.OldPath)
				}
			}
			return paint(path, sel, style.S.Text.Render)
		}
		return ""
	}
	t := widget.Table{Columns: cols, Rows: len(rows), Cell: cell, Cursor: m.panes[tabChanges].cur, Above: above}
	info := ""
	if m.fileFilter != filterNone {
		info = style.FG(colMod()).Render("▼ ") + style.S.Subtle.Render(fileFilterNames[m.fileFilter])
		t.Empty = "No file matches the filter: ctrl+b changes it."
	}
	return t, info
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
