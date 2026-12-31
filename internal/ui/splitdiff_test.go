package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/tuikit/style"
)

const sampleDiff = `diff --git a/x.go b/x.go
--- a/x.go
+++ b/x.go
@@ -1,4 +1,5 @@ package x
 package x
-func Old(a int) int { return a }
+func Old(a int) int { return a + 1 }
+// added
 var y = "z"
\ No newline at end of file
`

// Every row is exactly as wide as asked, split or not, in every theme.
func TestSplitDiffWidths(t *testing.T) {
	d := git.ParseDiff([]byte(sampleDiff))
	for _, theme := range style.Names() {
		style.Set(theme)
		for _, w := range []int{20, 50, 81, 120, 200} {
			for _, l := range renderDiff("x.go", d, w) {
				if got := ansi.StringWidth(l); l != "" && got != w {
					t.Errorf("%s %d: row %d wide: %q", theme, w, got, ansi.Strip(l))
				}
			}
		}
	}
	style.Set("dark")
}

func TestSplitDiffPairsAndEmphasis(t *testing.T) {
	d := git.ParseDiff([]byte(sampleDiff))
	lines := prepHunk("x.go", d.Hunks[0])
	lay := layoutHunk(lines, 120, 2, nil, nil)
	if !lay.split {
		t.Fatal("120 wide should split")
	}
	// The removed line and the first added one share a row.
	if lay.first[1] != lay.first[2] {
		t.Errorf("removed line on row %d, added on %d", lay.first[1], lay.first[2])
	}
	var emph []string
	for _, c := range lines[2].cells {
		if c.emph {
			emph = append(emph, c.r)
		}
	}
	if got := strings.Join(emph, ""); got != "+ 1" {
		t.Errorf("emphasised %q, want the words that changed", got)
	}
	if lines[1].cells[0].kind != tkKeyword {
		t.Errorf("func is %d, want a keyword", lines[1].cells[0].kind)
	}
	if lay := layoutHunk(lines, 60, 2, nil, nil); lay.split {
		t.Error("60 wide should be one column")
	}
}

// A hunk with nothing on one side (a new file, lines only added or only
// removed) takes one column at any width, its text using all of it.
func TestOneSidedHunkTakesOneColumn(t *testing.T) {
	long := strings.Repeat("x", 150)
	for _, text := range []string{
		"@@ -0,0 +1,2 @@\n+package main\n+// " + long + "\n",
		"@@ -1,3 +1,1 @@\n keep\n-gone\n-// " + long + "\n",
	} {
		d := git.ParseDiff([]byte("diff --git a/f.go b/f.go\n--- a/f.go\n+++ b/f.go\n" + text))
		lay := layoutHunk(prepHunk("f.go", d.Hunks[0]), 200, 2, nil, nil)
		if lay.split {
			t.Errorf("one-sided hunk split: %q", text[:16])
		}
		for _, r := range lay.rows {
			if strings.Contains(ansi.Strip(r), long[:120]) {
				goto found
			}
		}
		t.Errorf("the long line is not drawn across the width: %q", text[:16])
	found:
	}
	d := git.ParseDiff([]byte(sampleDiff))
	if !layoutHunk(prepHunk("x.go", d.Hunks[0]), 200, 2, nil, nil).split {
		t.Error("a hunk that removes and adds should still split")
	}
}

// Drawing hostile diff text never panics and keeps every row its width.
func FuzzSplitDiff(f *testing.F) {
	f.Add([]byte(sampleDiff), 90)
	f.Add([]byte("@@ -1 +1 @@\n-\x1b[31m\t世界́\n+\n\\\n"), 3)
	f.Fuzz(func(t *testing.T, b []byte, w int) {
		if w < 0 {
			w = -w
		}
		w = w%300 + 1
		d := git.ParseDiff(b)
		for _, h := range d.Hunks {
			for _, l := range layoutHunk(prepHunk("f.go", h), w, numWidth(d.Hunks), map[int]bool{0: true}, map[int]bool{1: true}).rows {
				if got := ansi.StringWidth(l); got != w {
					t.Fatalf("row %d wide, want %d: %q", got, w, l)
				}
			}
		}
	})
}
