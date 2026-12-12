// Package graph lays out a commit graph in lanes, one row per commit, the
// way `git log --graph` does but with box-drawing lines:
//
//	■     Merge branch 'feature/auth'
//	├─╮
//	│ ■   Add session cookies
//
// is drawn instead as
//
//	■─╮   Merge branch 'feature/auth'
//	│ ■   Add session cookies
//	■ │   Bump dependencies
//	■─╯   Load configuration
//
// Each lane is two cells wide: the line and a gap that horizontal
// connections cross. Commits must come children before parents (git's
// --topo-order); parents missing from the list run off the bottom.
package graph

// Dir is a set of directions a cell's line leaves in.
type Dir uint8

// The directions.
const (
	Up Dir = 1 << iota
	Down
	Left
	Right
)

// Cell is one character cell of a row.
type Cell struct {
	Dirs Dir
	Node bool // the commit itself
	Lane int  // which lane's colour the cell takes; -1 for none
}

// Rune is the character the cell is drawn as. A commit is ■, not ●: many
// fonts put ● on the maths axis, or lack it and borrow it from one that
// does, so it sits below the ─ that terminals draw at the cell's middle.
// ■ sits on it in more of them.
func (c Cell) Rune() rune {
	if c.Node {
		return '■'
	}
	return glyphs[c.Dirs]
}

var glyphs = [16]rune{
	0:                        ' ',
	Up:                       '│',
	Down:                     '│',
	Up | Down:                '│',
	Left:                     '─',
	Right:                    '─',
	Left | Right:             '─',
	Down | Right:             '╭',
	Down | Left:              '╮',
	Up | Right:               '╰',
	Up | Left:                '╯',
	Up | Down | Right:        '├',
	Up | Down | Left:         '┤',
	Left | Right | Down:      '┬',
	Left | Right | Up:        '┴',
	Up | Down | Left | Right: '┼',
}

// Row is one commit's line of the graph.
type Row struct {
	Commit int    // index into the commits Layout was given
	Col    int    // the commit's lane
	Cells  []Cell // two per lane
}

// Commit is what Layout needs to know of a commit.
type Commit struct {
	ID      string
	Parents []string
}

// lane is a line running down the graph towards the commit it expects.
type lane struct {
	want  string // "" when free
	color int
}

// Layout assigns every commit a lane and draws the lines between them.
func Layout(commits []Commit) []Row {
	var lanes []lane
	colors := 0
	nextColor := func() int { colors++; return colors - 1 }
	rows := make([]Row, 0, len(commits))
	for i, c := range commits {
		// The lanes expecting this commit: the first is where it is drawn,
		// the others end here, joining it from the side.
		var targets []int
		for j, l := range lanes {
			if l.want != "" && l.want == c.ID {
				targets = append(targets, j)
			}
		}
		col := -1
		hadAbove := len(targets) > 0
		if hadAbove {
			col = targets[0]
		} else {
			col = free(lanes, nil)
			if col == len(lanes) {
				lanes = append(lanes, lane{})
			}
			lanes[col] = lane{want: c.ID, color: nextColor()}
		}
		width := len(lanes)
		cells := make([]Cell, 2*width+2*len(c.Parents))
		for k := range cells {
			cells[k].Lane = -1
		}
		// Lanes passing by keep going.
		for j, l := range lanes {
			if l.want != "" && j != col && !contains(targets, j) {
				cells[2*j] = Cell{Dirs: Up | Down, Lane: l.color}
			}
		}
		node := Cell{Node: true, Lane: lanes[col].color}
		if hadAbove {
			node.Dirs |= Up
		}
		// Lanes that end here.
		closing := map[int]bool{}
		for _, t := range targets[min(1, len(targets)):] {
			closing[t] = true
			cells[2*t].Dirs |= Up
			cells[2*t].Lane = lanes[t].color
			connect(cells, col, t, lanes[t].color)
			lanes[t] = lane{}
		}
		// The first parent continues in this lane; the others join lanes
		// that already expect them or start new ones.
		if len(c.Parents) == 0 {
			lanes[col] = lane{}
		} else {
			lanes[col].want = c.Parents[0]
			node.Dirs |= Down
		}
		for _, p := range c.Parents[min(1, len(c.Parents)):] {
			j := -1
			for k, l := range lanes {
				if k != col && l.want == p && !closing[k] {
					j = k
					break
				}
			}
			if j < 0 {
				j = free(lanes, closing)
				if j == len(lanes) {
					lanes = append(lanes, lane{})
				}
				lanes[j] = lane{want: p, color: nextColor()}
				cells[2*j].Dirs |= Down
			}
			cells[2*j].Lane = lanes[j].color
			connect(cells, col, j, lanes[j].color)
		}
		cells[2*col] = mergeNode(cells[2*col], node)
		// Drop trailing free lanes, and the cells beyond the last line.
		for len(lanes) > 0 && lanes[len(lanes)-1].want == "" {
			lanes = lanes[:len(lanes)-1]
		}
		last := 0
		for k, cell := range cells {
			if cell.Dirs != 0 || cell.Node {
				last = k
			}
		}
		rows = append(rows, Row{Commit: i, Col: col, Cells: cells[:last+1]})
	}
	return rows
}

func mergeNode(existing, node Cell) Cell {
	node.Dirs |= existing.Dirs
	return node
}

// free finds a lane to reuse: the first one free and not ending in this
// row, or one past the end.
func free(lanes []lane, closing map[int]bool) int {
	for j, l := range lanes {
		if l.want == "" && !closing[j] {
			return j
		}
	}
	return len(lanes)
}

// connect draws a horizontal line in cells between lanes a and b, the
// colour of lane colour.
func connect(cells []Cell, a, b, color int) {
	from, to := 2*a, 2*b
	if from > to {
		from, to = to, from
	}
	cells[from].Dirs |= Right
	cells[to].Dirs |= Left
	cells[2*b].Lane = color
	for k := from + 1; k < to; k++ {
		cells[k].Dirs |= Left | Right
		if cells[k].Lane < 0 || k%2 == 1 {
			cells[k].Lane = color
		}
	}
}

func contains(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Width is the widest row, in cells.
func Width(rows []Row) int {
	w := 0
	for _, r := range rows {
		w = max(w, len(r.Cells))
	}
	return w
}
