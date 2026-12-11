package git

import (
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
