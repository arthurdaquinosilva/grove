package ui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/tuikit/style"
)

// What each colour means in grove. Keep this true: a hue that means one
// thing here must not mean another anywhere else in the app.
//
//   - Accent (blue): HEAD and the branch it is on.
//   - Teal: other local branches.
//   - Purple: remote-tracking branches (origin/main).
//   - Yellow: tags, and a detached HEAD, which needs attention.
//   - Green: what is added (lines, files, new commits) and commits ahead.
//   - Red: what is removed or lost (lines, files, commits only the reflog
//     keeps) and conflicts.
//   - Orange: what is modified.
//   - Cyan: commits behind, to be pulled in (inbound, as in pulse); in a
//     conflict, theirs: the side coming in. Ours, HEAD's side, is accent.
//
// The graph's dots use their own cycle of hues, a hue per lane, only to tell
// one branch's commits from another's; they mean nothing else, and mono
// draws them all alike. The lines joining them are all one quiet colour. So does
// syntax highlighting in a diff (splitdiff.go), which never uses green or
// red: in a diff those are the tints of added and removed lines, blended
// from the theme's green and red into its background.
func colHead() lipgloss.Color   { return style.C.Accent }
func colLocal() lipgloss.Color  { return style.C.Teal }
func colRemote() lipgloss.Color { return style.C.Purple }
func colTag() lipgloss.Color    { return style.C.Yellow }
func colAdd() lipgloss.Color    { return style.C.Green }
func colDel() lipgloss.Color    { return style.C.Red }
func colMod() lipgloss.Color    { return style.C.Orange }
func colBehind() lipgloss.Color { return style.C.Cyan }
func colOurs() lipgloss.Color   { return colHead() }
func colTheirs() lipgloss.Color { return colBehind() }

func colGraphLine() lipgloss.Color { return style.C.Muted }

// laneColor is the colour of the dots in lane i of the graph.
func laneColor(i int) lipgloss.Color {
	cycle := []lipgloss.Color{style.C.Blue, style.C.Purple, style.C.Teal, style.C.Pink, style.C.Cyan, style.C.Orange}
	if i < 0 {
		return style.C.Muted
	}
	return cycle[i%len(cycle)]
}
