package ui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/style"
)

// The Changes list as a tree, as lazygit's ` toggles: a row per directory
// (enter folds it, space stages everything in it) and per file under it.

// changeRow is one row of the Changes list.
type changeRow struct {
	dir   string // a directory, "a/b"; "" for a file
	file  int    // the file's index in files(), or -1
	depth int
	name  string // what the row shows: the last part of the path
}

// changeRows are the Changes list's rows: one per file, or the tree.
func (m Model) changeRows() []changeRow {
	files := m.files()
	if !m.tree {
		rows := make([]changeRow, len(files))
		for i := range files {
			rows[i] = changeRow{file: i, name: files[i].Path}
		}
		return rows
	}
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	// Conflicts stay on top, as in the flat list.
	return treeOf(paths, func(i int) bool { return files[i].Conflicted() }, m.collapsed)
}

// treeOf lays paths out as a tree: a row per directory and per path,
// sorted so each directory's paths come together, and none under a folded
// directory. The paths top says are first stay above the rest.
func treeOf(paths []string, top func(i int) bool, collapsed map[string]bool) []changeRow {
	order := make([]int, len(paths))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		if top != nil && top(order[a]) != top(order[b]) {
			return top(order[a])
		}
		return treeLess(paths[order[a]], paths[order[b]])
	})
	var rows []changeRow
	open := []string{} // the directories of the previous row
	for _, i := range order {
		parts := strings.Split(paths[i], "/")
		dirs := parts[:len(parts)-1]
		// Close the directories this path is not in, open the new ones.
		k := 0
		for k < len(open) && k < len(dirs) && open[k] == dirs[k] {
			k++
		}
		open = open[:k]
		hidden := false
		for d := 0; d < k; d++ {
			if collapsed[strings.Join(dirs[:d+1], "/")] {
				hidden = true
			}
		}
		for ; k < len(dirs); k++ {
			open = append(open, dirs[k])
			path := strings.Join(dirs[:k+1], "/")
			if !hidden {
				rows = append(rows, changeRow{dir: path, file: -1, depth: k, name: dirs[k]})
			}
			if collapsed[path] {
				hidden = true
			}
		}
		if !hidden {
			rows = append(rows, changeRow{file: i, depth: len(dirs), name: parts[len(parts)-1]})
		}
	}
	return rows
}

// treeLess orders paths as a tree shows them: a directory's files after
// its subdirectories, as most file trees do.
func treeLess(a, b string) bool {
	pa, pb := strings.Split(a, "/"), strings.Split(b, "/")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		aDir, bDir := i < len(pa)-1, i < len(pb)-1
		if aDir != bDir {
			return aDir
		}
		return pa[i] < pb[i]
	}
	return len(pa) < len(pb)
}

// selectedRow is the Changes row under the cursor.
func (m Model) selectedRow() *changeRow {
	rows := m.changeRows()
	if p := m.panes[tabChanges].cur.Pos; p >= 0 && p < len(rows) {
		return &rows[p]
	}
	return nil
}

// selectedDir is the directory under the cursor in the tree, or "".
func (m Model) selectedDir() string {
	if r := m.selectedRow(); r != nil {
		return r.dir
	}
	return ""
}

// filesUnder are the changed files in dir.
func (m Model) filesUnder(dir string) []git.FileStatus {
	var out []git.FileStatus
	for _, f := range m.files() {
		if strings.HasPrefix(f.Path, dir+"/") {
			out = append(out, f)
		}
	}
	return out
}

// dirKey handles the keys on a directory row of the tree.
func (m Model) dirKey(k, dir string) (Model, tea.Cmd, bool) {
	files := m.filesUnder(dir)
	name := repo.Clean(dir) + "/"
	switch k {
	case "enter", "right", "l", "left", "h":
		if m.collapsed == nil {
			m.collapsed = map[string]bool{}
		}
		fold := !m.collapsed[dir]
		if k == "right" || k == "l" {
			fold = false
		}
		if k == "left" || k == "h" {
			fold = true
		}
		c := map[string]bool{}
		for d, on := range m.collapsed {
			c[d] = on
		}
		c[dir] = fold
		m.collapsed = c
		return m, nil, true
	case " ":
		unstaged := false
		for _, f := range files {
			if f.Conflicted() {
				m.setNote(name+" has a conflict: resolve it first", true)
				return m, nil, true
			}
			unstaged = unstaged || f.HasUnstaged() || f.Kind == git.Untracked
		}
		if unstaged {
			mm, cmd := m.run("staged "+name, withPaths([]string{"add", "--all"}, dir))
			return mm, cmd, true
		}
		var ps []string
		for _, f := range files {
			ps = append(ps, paths(f)...)
		}
		args := []string{"restore", "--staged"}
		if m.info.Head == "" {
			args = []string{"rm", "--cached", "-r", "-q"}
		}
		mm, cmd := m.run("unstaged "+name, withPaths(args, ps...))
		return mm, cmd, true
	case "y":
		mm, cmd := m.copyText("the path", dir)
		return mm, cmd, true
	}
	if strings.Contains("xieo", k) && len(k) == 1 {
		m.setNote("that works on a file: select one inside "+name, true)
		return m, nil, true
	}
	return m, nil, false
}

// dirLines is the detail of a directory row: what changed in it.
func (m Model) dirLines(dir string, w int) []string {
	files := m.filesUnder(dir)
	staged, unstaged := 0, 0
	for _, f := range files {
		if f.HasStaged() {
			staged++
		}
		if f.HasUnstaged() || f.Kind == git.Untracked {
			unstaged++
		}
	}
	out := []string{style.S.Big.Render(format.Truncate(repo.Clean(dir)+"/", w)), ""}
	out = append(out, style.S.Muted.Render(format.Truncate(fmt.Sprintf("%s · %d staged · %d unstaged", plural(len(files), "file", "files"), staged, unstaged), w)), "")
	for _, f := range files {
		word := changeWord(f.Unstaged, false)
		if f.Kind == git.Untracked {
			word = changeWord('?', false)
		} else if f.Unstaged == '.' {
			word = changeWord(f.Staged, false)
		}
		out = append(out, word+" "+style.S.Text.Render(format.Truncate(repo.Clean(strings.TrimPrefix(f.Path, dir+"/")), max(0, w-9))))
	}
	out = append(out, "", heading("Keys"))
	for _, kd := range [][2]string{{"space", "stage everything in it, or unstage it"}, {"enter", "fold or unfold it"}, {"`", "back to the flat list"}} {
		out = append(out, style.S.Key.Render(fmt.Sprintf("%-6s", kd[0]))+style.S.Subtle.Render(format.Truncate(kd[1], max(0, w-6))))
	}
	return out
}

// toggleFileTree switches a commit's files between the list and the tree,
// keeping the selected file selected.
func (m Model) toggleFileTree() Model {
	f := m.cfiles[m.tab]
	keep := -1
	if r := m.selectedFileRow(); r != nil {
		keep = r.file
	}
	m.tree = !m.tree
	f.cur.Pos = 0
	for i, r := range m.fileRows() {
		if keep >= 0 && r.file == keep {
			f.cur.Pos = i
		}
	}
	f.cur.Scroll(len(m.fileRows()), m.filesRows())
	f.scroll = 0
	m.cfiles[m.tab] = f
	return m
}

// fileDirKey handles the keys on a directory of a commit's files.
func (m Model) fileDirKey(k, dir string) (tea.Model, tea.Cmd) {
	switch k {
	case "enter", "right", "l", "left", "h":
		if m.fcollapsed == nil {
			m.fcollapsed = map[string]bool{}
		}
		fold := !m.fcollapsed[dir]
		if k == "right" || k == "l" {
			fold = false
		}
		if (k == "left" || k == "h") && m.fcollapsed[dir] {
			f := m.cfiles[m.tab]
			f.open = false // folded already: back to the list, as h does on a file
			m.cfiles[m.tab] = f
			return m, nil
		}
		m.fcollapsed[dir] = fold
	case "y":
		return m.copyText("the directory", dir)
	case " ", "c", "e", "o":
		m.setNote("that works on a file: select one in "+repo.Clean(dir)+"/", false)
	case "ctrl+p":
		return m.patchMenu()
	}
	return m, nil
}

// fileDirLines is the detail for a directory of a commit's files: what
// changed in it.
func (m Model) fileDirLines(dir string, w int) []string {
	_, chs := m.filesDetail()
	var in []git.Change
	for _, ch := range chs {
		if strings.HasPrefix(ch.Path, dir+"/") {
			in = append(in, ch)
		}
	}
	out := []string{style.S.Big.Render(format.Truncate(repo.Clean(dir)+"/", w)), ""}
	out = append(out, style.S.Muted.Render(format.Truncate(plural(len(in), "file changed", "files changed")+" in it", w)), "")
	for _, ch := range in {
		out = append(out, changeWord(ch.Status, false)+" "+style.S.Text.Render(format.Truncate(repo.Clean(strings.TrimPrefix(ch.Path, dir+"/")), max(0, w-9))))
	}
	out = append(out, "", heading("Keys"))
	for _, kd := range [][2]string{{"enter", "fold or unfold it"}, {"y", "copy its path"}, {"`", "back to the flat list"}} {
		out = append(out, style.S.Key.Render(fmt.Sprintf("%-6s", kd[0]))+style.S.Subtle.Render(format.Truncate(kd[1], max(0, w-6))))
	}
	return out
}
