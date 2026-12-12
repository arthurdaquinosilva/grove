package git

import (
	"fmt"
	"strconv"
	"strings"
)

// FileDiff is the unified diff of one file.
type FileDiff struct {
	Header []string // "diff --git", "index", "---", "+++" … up to the first hunk
	Hunks  []Hunk
	Binary bool
	// Truncated means the diff was cut short, so its last hunk may be
	// partial: it can be shown but not applied (Patch refuses it).
	Truncated bool
}

// Whole reports whether hunk i arrived complete, so it can be applied.
func (d FileDiff) Whole(i int) bool {
	return i >= 0 && i < len(d.Hunks) && !(d.Truncated && i == len(d.Hunks)-1)
}

// Hunk is one "@@ -a,b +c,d @@" section of a diff.
type Hunk struct {
	Header             string // the @@ line
	OldStart, OldLines int
	NewStart, NewLines int
	Lines              []string // each starting with ' ', '+', '-' or '\'
}

// Added and Removed count a hunk's changed lines.
func (h Hunk) Added() int   { return h.count('+') }
func (h Hunk) Removed() int { return h.count('-') }

func (h Hunk) count(c byte) int {
	n := 0
	for _, l := range h.Lines {
		if len(l) > 0 && l[0] == c {
			n++
		}
	}
	return n
}

// ParseDiff reads the unified diff of one file, as `git diff --no-color
// --no-ext-diff -- <path>` prints it. Output for more files is read as one.
func ParseDiff(b []byte) FileDiff {
	var d FileDiff
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return d
	}
	var cur *Hunk
	for _, l := range lines {
		if strings.HasPrefix(l, "@@ ") {
			h, ok := parseHunkHeader(l)
			if ok {
				d.Hunks = append(d.Hunks, h)
				cur = &d.Hunks[len(d.Hunks)-1]
				continue
			}
		}
		if cur == nil {
			d.Header = append(d.Header, l)
			if strings.HasPrefix(l, "Binary files ") || l == "GIT binary patch" {
				d.Binary = true
			}
			continue
		}
		if l == "" {
			l = " " // some tools strip the space of an empty context line
		}
		switch l[0] {
		case ' ', '+', '-', '\\':
			cur.Lines = append(cur.Lines, l)
		default:
			cur = nil // the next file's header
			d.Header = append(d.Header, l)
		}
	}
	return d
}

// parseHunkHeader reads "@@ -a,b +c,d @@ context".
func parseHunkHeader(l string) (Hunk, bool) {
	h := Hunk{Header: l}
	rest := strings.TrimPrefix(l, "@@ ")
	end := strings.Index(rest, " @@")
	if end < 0 {
		return h, false
	}
	parts := strings.Fields(rest[:end])
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "-") || !strings.HasPrefix(parts[1], "+") {
		return h, false
	}
	var ok1, ok2 bool
	h.OldStart, h.OldLines, ok1 = rangeOf(parts[0][1:])
	h.NewStart, h.NewLines, ok2 = rangeOf(parts[1][1:])
	return h, ok1 && ok2
}

func rangeOf(s string) (start, n int, ok bool) {
	a, b, has := strings.Cut(s, ",")
	start, err := strconv.Atoi(a)
	if err != nil || start < 0 {
		return 0, 0, false
	}
	n = 1
	if has {
		if n, err = strconv.Atoi(b); err != nil || n < 0 {
			return 0, 0, false
		}
	}
	return start, n, true
}

// Patch is the diff with only hunk i, for `git apply --cached`: the file
// header followed by that hunk. Applying it stages (or, with -R, unstages)
// exactly that hunk.
func (d FileDiff) Patch(i int) string {
	if !d.Whole(i) {
		return ""
	}
	var b strings.Builder
	for _, l := range d.Header {
		b.WriteString(l + "\n")
	}
	h := d.Hunks[i]
	b.WriteString(h.Header + "\n")
	for _, l := range h.Lines {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// PatchLines is the diff with only some lines of hunk i, for `git apply
// --cached` (and --reverse when reverse is set): sel holds indexes into
// the hunk's Lines. To stage chosen lines of an unstaged diff, the lines
// left out must stay as the index has them: an unchosen removal becomes
// context, an unchosen addition is dropped. Unstaging chosen lines of a
// staged diff, applied in reverse, is the mirror image: an unchosen
// addition is context (it stays in the index), an unchosen removal is
// dropped. It returns "" when no chosen line is a change.
func (d FileDiff) PatchLines(i int, sel map[int]bool, reverse bool) string {
	if !d.Whole(i) {
		return ""
	}
	for _, l := range d.Header {
		// A file being created or deleted cannot be half there: stage it
		// whole.
		if strings.HasPrefix(l, "new file mode") || strings.HasPrefix(l, "deleted file mode") {
			return ""
		}
	}
	h := d.Hunks[i]
	keepAs, drop := byte('-'), byte('+') // what an unchosen line of each kind turns into
	if reverse {
		keepAs, drop = '+', '-'
	}
	var body []string
	oldN, newN, changes := 0, 0, 0
	kept := false // whether the line a "\ No newline" marker belongs to was kept
	for j, l := range h.Lines {
		if l == "" {
			continue
		}
		c := l[0]
		switch {
		case c == '\\':
			if kept {
				body = append(body, l)
			}
			continue
		case c == ' ':
		case sel[j] && (c == '+' || c == '-'):
			changes++
		case c == keepAs:
			l, c = " "+l[1:], ' '
		case c == drop:
			kept = false
			continue
		}
		kept = true
		body = append(body, l)
		if c != '+' {
			oldN++
		}
		if c != '-' {
			newN++
		}
	}
	if changes == 0 {
		return ""
	}
	var b strings.Builder
	for _, l := range d.Header {
		b.WriteString(l + "\n")
	}
	// git apply --recount trusts the lines over the counts, but keep them
	// right anyway; the new side starts where the old one does, give or
	// take the lines this patch adds above it, which apply works out.
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", h.OldStart, oldN, h.OldStart, newN)
	for _, l := range body {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// Select is the diff with only the chosen changes, sel[hunk][line] (an
// index into the hunk's Lines), as one patch. Forward, it applies to the
// old side: an unchosen removal becomes context, an unchosen addition is
// dropped. With reverse, it is built against the new side, to be applied
// with git apply --reverse there (taking the changes out of a commit): an
// unchosen addition becomes context, an unchosen removal is dropped. A
// file created or deleted must be chosen whole: it cannot be half there.
// It returns "" when no change is chosen.
func (d FileDiff) Select(sel map[int]map[int]bool, reverse bool) (string, error) {
	if d.Binary {
		return "", fmt.Errorf("a binary file has no lines to pick")
	}
	whole, chosen := true, false
	for i, h := range d.Hunks {
		for j, l := range h.Lines {
			if l != "" && (l[0] == '+' || l[0] == '-') {
				if sel[i][j] {
					chosen = true
				} else {
					whole = false
				}
			}
		}
	}
	if !chosen {
		return "", nil
	}
	for _, l := range d.Header {
		if (strings.HasPrefix(l, "new file mode") || strings.HasPrefix(l, "deleted file mode")) && !whole {
			return "", fmt.Errorf("a file the commit creates or deletes goes into a patch whole")
		}
	}
	if d.Truncated {
		return "", fmt.Errorf("the diff was cut short: too big to pick from")
	}
	keepAs, drop := byte('-'), byte('+') // what an unchosen change of each kind turns into
	if reverse {
		keepAs, drop = '+', '-'
	}
	var b strings.Builder
	for _, l := range d.Header {
		b.WriteString(l + "\n")
	}
	delta := 0 // lines the chosen changes above add, less those they remove
	for i, h := range d.Hunks {
		var body []string
		oldN, newN, changes := 0, 0, 0
		kept := false // whether the line a "\ No newline" marker belongs to was kept
		for j, l := range h.Lines {
			if l == "" {
				continue
			}
			c := l[0]
			switch {
			case c == '\\':
				if kept {
					body = append(body, l)
				}
				continue
			case c == ' ':
			case sel[i][j]:
				changes++
			case c == keepAs:
				l, c = " "+l[1:], ' '
			case c == drop:
				kept = false
				continue
			}
			kept = true
			body = append(body, l)
			if c != '+' {
				oldN++
			}
			if c != '-' {
				newN++
			}
		}
		if changes == 0 {
			continue
		}
		// One side is as the diff has it; the other starts where the
		// changes chosen above have moved it. A side with no lines names
		// the line before.
		var oldStart, newStart int
		if reverse {
			newStart, oldStart = h.NewStart, h.NewStart-delta
			switch {
			case newN == 0 && oldN > 0:
				oldStart++
			case oldN == 0 && newN > 0:
				oldStart--
			}
		} else {
			oldStart, newStart = h.OldStart, h.OldStart+delta
			switch {
			case oldN == 0 && newN > 0:
				newStart++
			case newN == 0 && oldN > 0:
				newStart--
			}
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", max(0, oldStart), oldN, max(0, newStart), newN)
		for _, l := range body {
			b.WriteString(l + "\n")
		}
		delta += newN - oldN
	}
	return b.String(), nil
}
