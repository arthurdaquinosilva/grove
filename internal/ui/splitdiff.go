package ui

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/style"
)

// A diff is drawn as git-split-diffs draws one: the old version on the
// left and the new on the right, each line with its number, removed lines
// on a red tint and added ones on a green tint, the words that changed
// within a line on a stronger tint, and the code highlighted. Too narrow
// for two columns, it is one column with both line numbers.

// splitMin is the narrowest a side of a split diff gets: narrower, the
// diff is drawn in one column.
const splitMin = 40

// tokKind is what syntax highlighting says a character is.
type tokKind uint8

const (
	tkText tokKind = iota
	tkKeyword
	tkFunc
	tkType
	tkString
	tkNumber
	tkComment
	tkPunct
)

// dcell is one character of a diff line.
type dcell struct {
	r    string // the character (a rune, never wider than 2 cells)
	w    int
	kind tokKind
	emph bool // part of the words that changed
}

// dline is one line of a hunk, prepared for drawing.
type dline struct {
	sign  byte // ' ', '+', '-', or '\\' for "no newline at end of file"
	old   int  // its number in the old file, 0 for none
	new   int
	cells []dcell
	idx   int // into the hunk's Lines
}

// prepHunk lexes and pairs a hunk's lines. It is cached: lexing is the
// slow part of drawing a diff.
func prepHunk(path string, h git.Hunk) []dline {
	key := prepKey{path, h.Header, strings.Join(h.Lines, "\n")}
	prepMu.Lock()
	if p, ok := prepCache[key]; ok {
		prepMu.Unlock()
		return p
	}
	prepMu.Unlock()
	p := prep(path, h)
	prepMu.Lock()
	if len(prepCache) > 256 {
		prepCache = map[prepKey][]dline{}
	}
	prepCache[key] = p
	prepMu.Unlock()
	return p
}

type prepKey struct{ path, header, lines string }

var (
	prepMu    sync.Mutex
	prepCache = map[prepKey][]dline{}
)

func prep(path string, h git.Hunk) []dline {
	lines := make([]dline, 0, len(h.Lines))
	old, now := h.OldStart, h.NewStart
	for i, l := range h.Lines {
		d := dline{sign: ' ', idx: i}
		if l != "" {
			d.sign = l[0]
		}
		text := ""
		if len(l) > 1 {
			text = l[1:]
		}
		switch d.sign {
		case '-':
			d.old, old = old, old+1
		case '+':
			d.new, now = now, now+1
		case '\\':
			text = "no newline at end of file"
		default:
			d.sign = ' '
			d.old, d.new = old, now
			old, now = old+1, now+1
		}
		d.cells = cells(repo.Clean(strings.ReplaceAll(text, "\t", "    ")))
		lines = append(lines, d)
	}
	highlight(path, lines)
	emphasize(lines)
	return lines
}

func cells(s string) []dcell {
	out := make([]dcell, 0, len(s))
	for _, r := range s {
		w := runewidth.RuneWidth(r)
		if w == 0 { // Clean leaves no controls; a combining mark joins the last cell
			if n := len(out); n > 0 {
				out[n-1].r += string(r)
			}
			continue
		}
		out = append(out, dcell{r: string(r), w: min(w, 2)})
	}
	return out
}

// highlightMax is the most text a hunk side may have to be highlighted.
const highlightMax = 256 << 10

// highlight marks each character with its syntax kind. The old and the new
// side are each lexed as one text, so a comment or string spanning lines
// is seen whole.
func highlight(path string, lines []dline) {
	lexer := lexers.Match(path)
	if lexer == nil {
		return
	}
	lexer = chroma.Coalesce(lexer)
	for _, side := range []byte{'-', '+'} {
		var idx []int
		var b strings.Builder
		for i, l := range lines {
			if l.sign == ' ' || l.sign == side {
				idx = append(idx, i)
				for _, c := range l.cells {
					b.WriteString(c.r)
				}
				b.WriteByte('\n')
			}
		}
		if b.Len() == 0 || b.Len() > highlightMax {
			continue
		}
		kinds := lex(lexer, b.String())
		if kinds == nil {
			continue
		}
		// Walk the kinds per rune, as the text was built.
		k := 0
		for _, i := range idx {
			for j := range lines[i].cells {
				for range lines[i].cells[j].r {
					if k < len(kinds) && lines[i].cells[j].kind == tkText {
						lines[i].cells[j].kind = kinds[k]
					}
					k++
				}
			}
			k++ // the newline
		}
	}
}

// lex is the syntax kind of each rune of text, or nil if the lexer fails.
func lex(lexer chroma.Lexer, text string) (kinds []tokKind) {
	defer func() {
		if recover() != nil {
			kinds = nil
		}
	}()
	it, err := lexer.Tokenise(nil, text)
	if err != nil {
		return nil
	}
	for t := it(); t != chroma.EOF; t = it() {
		k := kindOf(t.Type)
		for range t.Value {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

func kindOf(t chroma.TokenType) tokKind {
	switch {
	case t.InCategory(chroma.Comment):
		return tkComment
	case t == chroma.KeywordType, t == chroma.NameClass, t == chroma.NameBuiltin:
		return tkType
	case t.InCategory(chroma.Keyword), t == chroma.NameTag:
		return tkKeyword
	case t == chroma.NameFunction, t == chroma.NameFunctionMagic, t == chroma.NameAttribute:
		return tkFunc
	case t.InSubCategory(chroma.LiteralString):
		return tkString
	case t.InSubCategory(chroma.LiteralNumber):
		return tkNumber
	case t.InCategory(chroma.Operator), t.InCategory(chroma.Punctuation):
		return tkPunct
	}
	return tkText
}

// emphasize marks the words that changed between each removed line and
// the added line it pairs with, as git-split-diffs and git diff
// --word-diff do, when the two lines are alike enough for it to help.
func emphasize(lines []dline) {
	for i := 0; i < len(lines); {
		if lines[i].sign != '-' {
			i++
			continue
		}
		var dels, adds []int
		for ; i < len(lines) && (lines[i].sign == '-' || lines[i].sign == '\\'); i++ {
			if lines[i].sign == '-' {
				dels = append(dels, i)
			}
		}
		for ; i < len(lines) && (lines[i].sign == '+' || lines[i].sign == '\\'); i++ {
			if lines[i].sign == '+' {
				adds = append(adds, i)
			}
		}
		for k := 0; k < len(dels) && k < len(adds); k++ {
			wordDiff(lines[dels[k]].cells, lines[adds[k]].cells)
		}
	}
}

// wordDiff marks the words of a and b not in their longest common
// sequence of words. Lines with little in common are left unmarked: the
// tint says enough.
func wordDiff(a, b []dcell) {
	wa, wb := words(a), words(b)
	n, m := len(wa), len(wb)
	if n == 0 || m == 0 || n*m > 40000 {
		return
	}
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if wa[i].text == wb[j].text {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	keepA, keepB := make([]bool, n), make([]bool, m)
	same := 0
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case wa[i].text == wb[j].text:
			keepA[i], keepB[j] = true, true
			if strings.TrimSpace(wa[i].text) != "" {
				same += len(wa[i].text)
			}
			i, j = i+1, j+1
		case lcs[i+1][j] >= lcs[i][j+1]:
			i++
		default:
			j++
		}
	}
	total := 0
	for _, w := range wa {
		total += len(strings.TrimSpace(w.text))
	}
	if total == 0 || same*3 < total { // under a third in common
		return
	}
	mark := func(cs []dcell, ws []word, keep []bool) {
		changed := func(i int) bool { return i >= 0 && i < len(ws) && !keep[i] && strings.TrimSpace(ws[i].text) != "" }
		for i, w := range ws {
			// A space between two changed words is part of the change.
			if changed(i) || strings.TrimSpace(w.text) == "" && changed(i-1) && changed(i+1) {
				for c := w.from; c < w.to; c++ {
					cs[c].emph = true
				}
			}
		}
	}
	mark(a, wa, keepA)
	mark(b, wb, keepB)
}

type word struct {
	text     string
	from, to int // cells
}

// words splits cells into words, runs of spaces and single punctuation.
func words(cs []dcell) []word {
	var out []word
	class := func(r string) int {
		c := []rune(r)[0]
		switch {
		case unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_':
			return 1
		case unicode.IsSpace(c):
			return 2
		}
		return 0
	}
	for i := 0; i < len(cs); {
		j := i + 1
		if k := class(cs[i].r); k != 0 {
			for j < len(cs) && class(cs[j].r) == k {
				j++
			}
		}
		var b strings.Builder
		for _, c := range cs[i:j] {
			b.WriteString(c.r)
		}
		out = append(out, word{b.String(), i, j})
		i = j
	}
	return out
}

// diffColors are the tints, derived from the theme: each hue blended
// into the background, so they follow every theme.
var diffColors struct {
	delBg, delEmph, addBg, addEmph lipgloss.Color
}

func init() {
	style.OnChange(func() {
		drawMu.Lock()
		drawn = map[drawKey][]string{}
		drawMu.Unlock()
		if style.Mono() {
			diffColors.delBg, diffColors.delEmph, diffColors.addBg, diffColors.addEmph = "", "", "", ""
			return
		}
		bg := string(style.C.DarkFg)
		diffColors.delBg = blend(string(colDel()), bg, 0.16)
		diffColors.delEmph = blend(string(colDel()), bg, 0.38)
		diffColors.addBg = blend(string(colAdd()), bg, 0.14)
		diffColors.addEmph = blend(string(colAdd()), bg, 0.34)
		styleMu.Lock()
		styleCache = map[styleKey]lipgloss.Style{}
		styleMu.Unlock()
	})
}

// blend mixes a into b: f of a, the rest b. Both are #rrggbb.
func blend(a, b string, f float64) lipgloss.Color {
	pa, pb := rgb(a), rgb(b)
	if pa == nil || pb == nil {
		return lipgloss.Color(a)
	}
	mix := func(i int) int { return int(float64(pa[i])*f + float64(pb[i])*(1-f) + 0.5) }
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", mix(0), mix(1), mix(2)))
}

func rgb(s string) []int64 {
	if len(s) != 7 || s[0] != '#' {
		return nil
	}
	var out []int64
	for i := 1; i < 7; i += 2 {
		v, err := strconv.ParseInt(s[i:i+2], 16, 0)
		if err != nil {
			return nil
		}
		out = append(out, v)
	}
	return out
}

// kindColor is the colour of a syntax kind. Syntax gets its own hues, as
// the graph's lanes do, and never green or red: those say what was added
// and removed.
func kindColor(k tokKind) lipgloss.Color {
	switch k {
	case tkKeyword:
		return style.C.Purple
	case tkFunc:
		return style.C.Blue
	case tkType:
		return style.C.Cyan
	case tkString:
		return style.C.Yellow
	case tkNumber:
		return style.C.Orange
	case tkComment:
		return style.C.Muted
	case tkPunct:
		return style.C.Subtle
	}
	return style.C.Text
}

type styleKey struct {
	fg, bg    lipgloss.Color
	emph, sel bool
}

var (
	styleMu    sync.Mutex
	styleCache = map[styleKey]lipgloss.Style{}
)

// cellStyle is the style of a run of characters.
func cellStyle(fg, bg lipgloss.Color, emph, sel bool) lipgloss.Style {
	k := styleKey{fg, bg, emph, sel}
	styleMu.Lock()
	defer styleMu.Unlock()
	if s, ok := styleCache[k]; ok {
		return s
	}
	var s lipgloss.Style
	switch {
	case style.Mono():
		s = lipgloss.NewStyle()
		if sel {
			s = s.Reverse(true)
		}
		if emph {
			s = s.Underline(true).Bold(true)
		}
	default:
		s = lipgloss.NewStyle().Foreground(fg)
		if sel {
			s = s.Background(style.C.SelectBg)
		} else if bg != "" {
			s = s.Background(bg)
		}
	}
	styleCache[k] = s
	return s
}

// hunkLayout is a hunk drawn w wide.
type hunkLayout struct {
	rows  []string
	first map[int]int // a hunk line's first row
	// at is, per row, the hunk line on the left (in one column, the
	// line) and on the right, or -1.
	at    [][2]int
	split bool
	left  int // the left side's width, gap excluded
	mark  map[int]bool
}

// markCol is the patch column of a gutter: "" without marks.
func markCol(mark map[int]bool, i int) string {
	switch {
	case mark == nil:
		return ""
	case mark[i]:
		return "●"
	}
	return " "
}

// layoutHunk draws a hunk's lines w wide, the lines in sel selected.
// numW is the width of the line numbers. When mark is not nil, the gutter
// has a column more, with a ● for the lines in it (a custom patch's).
// A hunk is split old | new only when it is wide enough and both sides
// change: one that only adds lines (a new file) or only removes them would
// leave half the width empty, so it takes one column.
func layoutHunk(lines []dline, w, numW int, sel, mark map[int]bool) hunkLayout {
	lay := hunkLayout{first: map[int]int{}, mark: mark}
	adds, dels := false, false
	for _, l := range lines {
		adds, dels = adds || l.sign == '+', dels || l.sign == '-'
	}
	lay.split = w >= 2*splitMin+1 && adds && dels
	if lay.split {
		lay.left = (w - 1) / 2
		right := w - 1 - lay.left
		for i := 0; i < len(lines); {
			if lines[i].sign == ' ' {
				lay.pair(&lines[i], &lines[i], sel, numW, right)
				i++
				continue
			}
			var dels, adds []*dline
			for ; i < len(lines) && lines[i].sign != ' '; i++ {
				switch {
				case lines[i].sign == '-', lines[i].sign == '\\' && len(adds) == 0 && len(dels) > 0:
					dels = append(dels, &lines[i])
				case lines[i].sign == '\\' && len(dels) == 0 && len(adds) == 0:
					// After a context line: the note belongs to both sides.
					dels, adds = append(dels, &lines[i]), append(adds, &lines[i])
				default:
					adds = append(adds, &lines[i])
				}
			}
			for k := 0; k < max(len(dels), len(adds)); k++ {
				var l, r *dline
				if k < len(dels) {
					l = dels[k]
				}
				if k < len(adds) {
					r = adds[k]
				}
				lay.pair(l, r, sel, numW, right)
			}
		}
		return lay
	}
	for i := range lines {
		l := &lines[i]
		cell := drawCells(l, w, markCol(mark, l.idx)+num(l.old, numW)+" "+num(l.new, numW), sel[l.idx])
		lay.first[l.idx] = len(lay.rows)
		for range cell {
			lay.at = append(lay.at, [2]int{l.idx, -1})
		}
		lay.rows = append(lay.rows, cell...)
	}
	return lay
}

// pair draws one row of a split diff: l on the left, r on the right.
func (lay *hunkLayout) pair(l, r *dline, sel map[int]bool, numW, right int) {
	var left, rt []string
	li, ri := -1, -1
	if l != nil {
		left, li = drawSide(l, lay.left, numW, false, sel[l.idx], markCol(lay.mark, l.idx)), l.idx
	}
	if r != nil {
		rt, ri = drawSide(r, right, numW, true, sel[r.idx], markCol(lay.mark, r.idx)), r.idx
	}
	n := max(len(left), len(rt))
	start := len(lay.rows)
	for k := 0; k < n; k++ {
		a, b := strings.Repeat(" ", lay.left), strings.Repeat(" ", right)
		if k < len(left) {
			a = left[k]
		}
		if k < len(rt) {
			b = rt[k]
		}
		lay.rows = append(lay.rows, a+" "+b)
		lay.at = append(lay.at, [2]int{li, ri})
	}
	for _, i := range []int{li, ri} {
		if _, ok := lay.first[i]; i >= 0 && !ok {
			lay.first[i] = start
		}
	}
}

// drawSide draws line l as one side of a split diff, w wide: its number
// on that side, then its text.
func drawSide(l *dline, w, numW int, newSide, sel bool, mark string) []string {
	no := l.old
	if newSide {
		no = l.new
	}
	return drawCells(l, w, mark+num(no, numW), sel)
}

func num(n, w int) string {
	if n <= 0 {
		return strings.Repeat(" ", w)
	}
	s := strconv.Itoa(n)
	if len(s) > w {
		return s[len(s)-w:]
	}
	return strings.Repeat(" ", w-len(s)) + s
}

// drawn caches drawn lines: a frame redraws the whole diff, and drawing is
// the slow part once the lines are lexed.
var (
	drawMu sync.Mutex
	drawn  = map[drawKey][]string{}
)

type drawKey struct {
	line   *dline
	w      int
	gutter string
	sel    bool
	theme  string
}

// drawCells draws a line w wide after its gutter, wrapping its text: the
// rows after the first have a blank gutter.
func drawCells(l *dline, w int, gutter string, sel bool) []string {
	k := drawKey{l, w, gutter, sel, style.Current()}
	drawMu.Lock()
	rows, ok := drawn[k]
	drawMu.Unlock()
	if ok {
		return rows
	}
	rows = draw(l, w, gutter, sel)
	drawMu.Lock()
	if len(drawn) > 50000 {
		drawn = map[drawKey][]string{}
	}
	drawn[k] = rows
	drawMu.Unlock()
	return rows
}

func draw(l *dline, w int, gutter string, sel bool) []string {
	var bg, emphBg lipgloss.Color
	sign := " "
	signCol := style.C.Faint
	switch l.sign {
	case '-':
		bg, emphBg, sign, signCol = diffColors.delBg, diffColors.delEmph, "-", colDel()
	case '+':
		bg, emphBg, sign, signCol = diffColors.addBg, diffColors.addEmph, "+", colAdd()
	}
	gw := runewidth.StringWidth(gutter) + 3 // " " + sign + " "
	tw := w - gw
	// A custom patch's mark leads the gutter, in the colour that marks
	// what grove holds for you.
	mark := ""
	if rest, ok := strings.CutPrefix(gutter, "●"); ok {
		mark, gutter = cellStyle(colMod(), bg, false, sel).Bold(true).Render("●"), rest
	}
	gut := mark + style.S.Faint.Render(gutter) + cellStyle(signCol, bg, false, sel).Render(" "+sign+" ")
	if l.sign == '-' || l.sign == '+' {
		gut = mark + cellStyle(style.C.Muted, bg, false, sel).Render(gutter) + cellStyle(signCol, bg, false, sel).Bold(true).Render(" "+sign+" ")
	}
	blank := cellStyle(style.C.Faint, bg, false, sel).Render(strings.Repeat(" ", max(0, gw)))
	if tw < 1 {
		return []string{cellStyle(style.C.Text, bg, false, sel).Render(strings.Repeat(" ", max(0, w)))}
	}
	if l.sign == '\\' {
		return []string{blank + style.S.Faint.Render(fit("⏎ no newline at end of file", tw))}
	}
	var rows []string
	for n, seg := range wrapCells(l.cells, tw) {
		var b strings.Builder
		used := 0
		for k := 0; k < len(seg); {
			e := k + 1
			for e < len(seg) && seg[e].kind == seg[k].kind && seg[e].emph == seg[k].emph {
				e++
			}
			var t strings.Builder
			for _, c := range seg[k:e] {
				t.WriteString(c.r)
				used += c.w
			}
			cbg := bg
			if seg[k].emph {
				cbg = emphBg
			}
			b.WriteString(cellStyle(kindColor(seg[k].kind), cbg, seg[k].emph, sel).Render(t.String()))
			k = e
		}
		if used < tw {
			b.WriteString(cellStyle(style.C.Text, bg, false, sel).Render(strings.Repeat(" ", tw-used)))
		}
		g := gut
		if n > 0 {
			g = blank
		}
		rows = append(rows, g+b.String())
	}
	return rows
}

// wrapCells splits a line into rows w wide, at a space when there is one
// in the row, as a word wrap does; a word longer than a row is cut.
func wrapCells(cs []dcell, w int) [][]dcell {
	var out [][]dcell
	for len(cs) > 0 {
		used, end := 0, 0
		for end < len(cs) && used+cs[end].w <= w {
			used += cs[end].w
			end++
		}
		if end == len(cs) {
			out = append(out, cs)
			break
		}
		if end == 0 { // a 2-cell rune in a 1-cell row: it cannot fit
			c := cs[0]
			c.r, c.w = "…", 1
			out = append(out, []dcell{c})
			cs = cs[1:]
			continue
		}
		brk := end
		for k := end; k > end/2; k-- {
			if cs[k-1].r == " " {
				brk = k
				break
			}
		}
		out = append(out, cs[:brk])
		cs = cs[brk:]
	}
	if len(out) == 0 {
		out = append(out, nil)
	}
	return out
}

// fit cuts or pads s to w cells.
func fit(s string, w int) string {
	s = runewidth.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(0, w-runewidth.StringWidth(s)))
}

// numWidth is the width of the line numbers of a file's hunks.
func numWidth(hs ...[]git.Hunk) int {
	n := 0
	for _, h := range hs {
		for _, x := range h {
			n = max(n, x.OldStart+x.OldLines, x.NewStart+x.NewLines)
		}
	}
	return max(2, len(strconv.Itoa(n)))
}

// hunkHeader draws a hunk's @@ line as a rule across the diff, with the
// function git found it in.
func hunkHeader(h git.Hunk, w int, sel bool) string {
	text := repo.Clean(h.Header)
	if sel {
		return style.Selected().Render(fit(text, w))
	}
	at, fn, _ := strings.Cut(strings.TrimPrefix(text, "@@ "), " @@")
	label := style.FG(style.C.Accent).Render("@@ "+at+" @@") + style.S.Subtle.Render(fn)
	used := runewidth.StringWidth("@@ " + at + " @@" + fn)
	if used+2 > w {
		return style.FG(style.C.Accent).Render(fit(text, w))
	}
	return label + " " + style.S.Faint.Render(strings.Repeat("─", w-used-1))
}

// renderDiff draws every hunk of a diff w wide, for a diff no one selects
// lines in.
func renderDiff(path string, d git.FileDiff, w int) []string {
	var out []string
	nw := numWidth(d.Hunks)
	for _, h := range d.Hunks {
		out = append(out, "", hunkHeader(h, w, false))
		out = append(out, layoutHunk(prepHunk(path, h), w, nw, nil, nil).rows...)
	}
	return out
}

// renderPick draws a diff for picking lines into a patch: the line cur
// (hunk, line) selected, the lines in marks marked. It returns the row
// cur's line starts on, or -1.
func renderPick(path string, d git.FileDiff, w int, cur [2]int, marks map[int]map[int]bool) ([]string, int) {
	var out []string
	nw := numWidth(d.Hunks)
	at := -1
	for i, h := range d.Hunks {
		out = append(out, "", hunkHeader(h, w, false))
		var sel map[int]bool
		if cur[0] == i {
			sel = map[int]bool{cur[1]: true}
		}
		mark := marks[i]
		if mark == nil {
			mark = map[int]bool{}
		}
		lay := layoutHunk(prepHunk(path, h), w, nw, sel, mark)
		if r, ok := lay.first[cur[1]]; ok && cur[0] == i {
			at = len(out) + r
		}
		out = append(out, lay.rows...)
	}
	return out, at
}
