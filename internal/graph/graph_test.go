package graph

import (
	"strings"
	"testing"
)

// draw renders rows as text: each commit's line followed by its id, and
// the connecting lines above and below it.
func draw(cs []Commit) string {
	var b strings.Builder
	for _, r := range Layout(cs) {
		for _, cells := range r.Lines() {
			var line strings.Builder
			for _, c := range cells {
				line.WriteRune(c.Rune())
			}
			s := strings.TrimRight(line.String(), " ")
			if &cells[0] == &r.Cells[0] {
				s += " " + cs[r.Commit].ID
			}
			b.WriteString(s + "\n")
		}
	}
	return b.String()
}

func c(id string, parents ...string) Commit { return Commit{ID: id, Parents: parents} }

func TestLayout(t *testing.T) {
	for name, tc := range map[string]struct {
		commits []Commit
		want    string
	}{
		"line": {[]Commit{c("c", "b"), c("b", "a"), c("a")}, `
● c
● b
● a
`},
		"merge": {[]Commit{c("m", "a", "b"), c("b", "base"), c("a", "base"), c("base")}, `
● m
├─╮
│ ● b
● │ a
├─╯
● base
`},
		"two tips": {[]Commit{c("x", "base"), c("y", "base"), c("base")}, `
● x
│ ● y
├─╯
● base
`},
		"crossing": {[]Commit{c("m", "a", "z"), c("q", "a"), c("z"), c("a")}, `
● m
├─╮
│ │ ● q
│ ● │ z
├───╯
● a
`},
		"octopus": {[]Commit{c("m", "a", "b", "c"), c("a"), c("b"), c("c")}, `
● m
├─┬─╮
● │ │ a
  ● │ b
    ● c
`},
		"merge into existing lane": {[]Commit{c("t", "b"), c("m", "a", "b"), c("a", "b"), c("b")}, `
● t
│ ● m
├─┤
│ ● a
├─╯
● b
`},
	} {
		if got := "\n" + draw(tc.commits); got != tc.want {
			t.Errorf("%s:\ngot%s\nwant%s", name, got, tc.want)
		}
	}
}

// Parents outside the list run off the bottom, and ids may repeat or be
// empty without a panic.
func TestLayoutOddInput(t *testing.T) {
	Layout([]Commit{c("a", "missing"), c("b", "a", "a"), c("", ""), c("a", "a")})
	Layout(nil)
}

func FuzzLayout(f *testing.F) {
	f.Add("a:b,c b:c c:")
	f.Add("t:b m:a,b a:b b:")
	f.Add("m:a,b,c a: b: c:")
	f.Add("x:z y:z z:")
	f.Fuzz(func(t *testing.T, spec string) {
		var cs []Commit
		for _, rec := range strings.Fields(spec) {
			id, ps, _ := strings.Cut(rec, ":")
			var parents []string
			if ps != "" {
				parents = strings.Split(ps, ",")
			}
			cs = append(cs, Commit{ID: id, Parents: parents})
		}
		rows := Layout(cs)
		if len(rows) != len(cs) {
			t.Fatalf("%d rows for %d commits", len(rows), len(cs))
		}
		var lines [][]Cell
		for _, r := range rows {
			if r.Col*2 >= len(r.Cells) || !r.Cells[r.Col*2].Node {
				t.Fatalf("row %d: node not at lane %d", r.Commit, r.Col)
			}
			if r.Cells[r.Col*2].Dirs&(Left|Right) != 0 {
				t.Fatalf("row %d: a line meets the dot from the side", r.Commit)
			}
			lines = append(lines, r.Lines()...)
		}
		checkJoined(t, lines)
	})
}

// checkJoined fails unless every line that leaves a cell arrives in the
// next: right into the cell beside it, down into the cell below. Lines
// may run off the bottom.
func checkJoined(t *testing.T, lines [][]Cell) {
	t.Helper()
	at := func(l []Cell, k int) Dir {
		if k < len(l) {
			return l[k].Dirs
		}
		return 0
	}
	for i, l := range lines {
		for k := range l {
			if (at(l, k)&Right != 0) != (at(l, k+1)&Left != 0) {
				t.Fatalf("line %d cell %d: a horizontal line is broken", i, k)
			}
			if i+1 < len(lines) && (at(l, k)&Down != 0) != (at(lines[i+1], k)&Up != 0) {
				t.Fatalf("line %d cell %d: a vertical line is broken", i, k)
			}
		}
		if i+1 < len(lines) {
			for k := len(l); k < len(lines[i+1]); k++ {
				if at(lines[i+1], k)&Up != 0 {
					t.Fatalf("line %d cell %d: a line comes from nowhere", i+1, k)
				}
			}
		}
	}
}
