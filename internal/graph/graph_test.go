package graph

import (
	"strings"
	"testing"
)

// draw renders rows as text, one line per commit, followed by its id.
func draw(cs []Commit) string {
	var b strings.Builder
	for _, r := range Layout(cs) {
		var line strings.Builder
		for _, c := range r.Cells {
			line.WriteRune(c.Rune())
		}
		b.WriteString(strings.TrimRight(line.String(), " ") + " " + cs[r.Commit].ID + "\n")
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
■ c
■ b
■ a
`},
		"merge": {[]Commit{c("m", "a", "b"), c("b", "base"), c("a", "base"), c("base")}, `
■─╮ m
│ ■ b
■ │ a
■─╯ base
`},
		"two tips": {[]Commit{c("x", "base"), c("y", "base"), c("base")}, `
■ x
│ ■ y
■─╯ base
`},
		"crossing": {[]Commit{c("m", "a", "z"), c("q", "a"), c("z"), c("a")}, `
■─╮ m
│ │ ■ q
│ ■ │ z
■───╯ a
`},
		"octopus": {[]Commit{c("m", "a", "b", "c"), c("a"), c("b"), c("c")}, `
■─┬─╮ m
■ │ │ a
  ■ │ b
    ■ c
`},
		"merge into existing lane": {[]Commit{c("t", "b"), c("m", "a", "b"), c("a", "b"), c("b")}, `
■ t
├─■ m
│ ■ a
■─╯ b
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
		for _, r := range rows {
			if r.Col*2 >= len(r.Cells) || !r.Cells[r.Col*2].Node {
				t.Fatalf("row %d: node not at lane %d", r.Commit, r.Col)
			}
		}
	})
}
