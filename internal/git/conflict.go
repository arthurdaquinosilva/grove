package git

import "strings"

// Conflict is one region a merge could not decide, between git's
// conflict markers in a work tree file:
//
//	<<<<<<< ours label
//	our lines
//	||||||| base label     (with merge.conflictStyle diff3 or zdiff3)
//	base lines
//	=======
//	their lines
//	>>>>>>> theirs label
type Conflict struct {
	Start, End             int // line indexes of the <<<<<<< and >>>>>>> markers
	Ours, Base, Theirs     []string
	OursLabel, TheirsLabel string
	HasBase                bool // Base is known, even if empty: the file had a ||||||| section
}

// ParseConflicts finds the conflicts in a file's lines (without their
// newlines). A region missing its middle or end marker is not a conflict
// and is left alone, as is anything nested inside one.
func ParseConflicts(lines []string) []Conflict {
	var out []Conflict
	for i := 0; i < len(lines); i++ {
		if !marker(lines[i], '<') {
			continue
		}
		c := Conflict{Start: i, OursLabel: label(lines[i])}
		part := &c.Ours
		mid, ok := false, false
		j := i + 1
		for ; j < len(lines); j++ {
			l := lines[j]
			switch {
			case marker(l, '<'):
				// Another start before this one ended: not a conflict.
				j = len(lines)
			case !mid && marker(l, '|'):
				part, c.HasBase = &c.Base, true
				continue
			case !mid && l == "=======":
				mid, part = true, &c.Theirs
				continue
			case mid && marker(l, '>'):
				c.End, c.TheirsLabel, ok = j, label(l), true
			}
			if ok || j == len(lines) {
				break
			}
			*part = append(*part, l)
		}
		if ok {
			out = append(out, c)
			i = c.End
		}
	}
	return out
}

// marker reports whether l is a 7-character conflict marker of c, alone
// or followed by a space and a label.
func marker(l string, c byte) bool {
	if len(l) < 7 || strings.Count(l[:7], string(c)) != 7 {
		return false
	}
	return len(l) == 7 || l[7] == ' '
}

func label(l string) string {
	if len(l) > 8 {
		return l[8:]
	}
	return ""
}

// Resolve replaces conflict c in lines with keep: "ours", "theirs" or
// "both" (ours, then theirs).
func Resolve(lines []string, c Conflict, keep string) []string {
	var mid []string
	switch keep {
	case "ours":
		mid = c.Ours
	case "theirs":
		mid = c.Theirs
	case "both":
		mid = append(append([]string(nil), c.Ours...), c.Theirs...)
	default:
		return lines
	}
	if c.Start < 0 || c.End >= len(lines) || c.Start > c.End {
		return lines
	}
	out := append([]string(nil), lines[:c.Start]...)
	out = append(out, mid...)
	return append(out, lines[c.End+1:]...)
}
