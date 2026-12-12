// Package graph lays out a commit graph in lanes, one line per commit, the
// way `git log --graph` does but with box-drawing lines:
//
//	●     Merge branch 'feature/auth'
//	├─╮
//	│ ●   Add session cookies
//	● │   Bump dependencies
//	├─╯
//	●     Load configuration
//
// A commit's dot only ever meets vertical lines: where lanes split or join,
// the horizontal line goes on a line of its own, above the commit (lanes
// that end at it) or below it (a merge's other parents). Terminals draw
// box-drawing lines at the middle of the cell, but a font puts ● where it
// likes, so a line meeting the dot from the side would miss its middle.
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

// Rune is the character the cell is drawn as.
func (c Cell) Rune() rune {
	if c.Node {
		return '●'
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

// Row is one commit's lines of the graph.
type Row struct {
	Commit int    // index into the commits Layout was given
	Col    int    // the commit's lane
	Above  []Cell // lanes ending at the commit, joining its lane; nil when none
	Cells  []Cell // the commit's own line, two cells per lane
	Below  []Cell // lines to a merge's other parents; nil when none
}

// Lines is the row's lines in order: Above if any, Cells, Below if any.
func (r Row) Lines() [][]Cell {
	var out [][]Cell
	if r.Above != nil {
		out = append(out, r.Above)
	}
	out = append(out, r.Cells)
	if r.Below != nil {
		out = append(out, r.Below)
	}
	return out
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
			col = free(lanes)
			if col == len(lanes) {
				lanes = append(lanes, lane{})
			}
			lanes[col] = lane{want: c.ID, color: nextColor()}
		}
		row := Row{Commit: i, Col: col}
		// An empty id would mark a lane free: such a parent is dropped.
		var parents []string
		for _, p := range c.Parents {
			if p != "" {
				parents = append(parents, p)
			}
		}
		size := 2*(len(lanes)+len(parents)) + 2

		// Above: the lanes that end here turn into this commit's lane.
		if len(targets) > 1 {
			cells := passing(lanes, size, -1)
			for _, t := range targets[1:] {
				cells[2*t].Dirs = Up
				connect(cells, col, t, lanes[t].color)
			}
			for _, t := range targets[1:] {
				lanes[t] = lane{}
			}
			row.Above = trim(cells)
		}

		// The commit's line: its dot, and the lanes passing by.
		cells := passing(lanes, size, col)
		node := Cell{Node: true, Lane: lanes[col].color}
		if hadAbove {
			node.Dirs |= Up
		}
		if len(parents) == 0 {
			lanes[col] = lane{}
		} else {
			lanes[col].want = parents[0]
			node.Dirs |= Down
		}
		cells[2*col] = node
		row.Cells = trim(cells)

		// Below: the first parent continues in this lane; the others join
		// lanes that already expect them or start new ones.
		if len(parents) > 1 {
			cells := passing(lanes, size, -1)
			for _, p := range parents[1:] {
				j := -1
				for k, l := range lanes {
					if k != col && l.want == p {
						j = k
						break
					}
				}
				if j < 0 {
					j = free(lanes)
					if j == len(lanes) {
						lanes = append(lanes, lane{})
					}
					lanes[j] = lane{want: p, color: nextColor()}
					cells[2*j].Dirs |= Down
					cells[2*j].Lane = lanes[j].color
				}
				connect(cells, col, j, lanes[j].color)
			}
			row.Below = trim(cells)
		}
		// Drop trailing free lanes.
		for len(lanes) > 0 && lanes[len(lanes)-1].want == "" {
			lanes = lanes[:len(lanes)-1]
		}
		rows = append(rows, row)
	}
	return rows
}

// passing is a line of size cells with a vertical line for every lane in
// use but skip.
func passing(lanes []lane, size, skip int) []Cell {
	cells := make([]Cell, size)
	for k := range cells {
		cells[k].Lane = -1
	}
	for j, l := range lanes {
		if l.want != "" && j != skip {
			cells[2*j] = Cell{Dirs: Up | Down, Lane: l.color}
		}
	}
	return cells
}

// trim drops the cells beyond the last line.
func trim(cells []Cell) []Cell {
	last := 0
	for k, c := range cells {
		if c.Dirs != 0 || c.Node {
			last = k
		}
	}
	return cells[:last+1]
}

// free finds a lane to reuse: the first one free, or one past the end.
func free(lanes []lane) int {
	for j, l := range lanes {
		if l.want == "" {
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

// Width is the widest row, in cells.
func Width(rows []Row) int {
	w := 0
	for _, r := range rows {
		w = max(w, len(r.Above), len(r.Cells), len(r.Below))
	}
	return w
}
