package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/graph"
	"github.com/arthurdaquinosilva/grove/internal/plan"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// planLayout splits the body into the before and after graphs, side by
// side on top, and the explanation below.
func (m Model) planLayout(w, h int) (graphH, textH int) {
	n := 2
	if p := m.plan; p != nil {
		n = max(len(p.p.Before), len(p.p.After), 2)
	}
	graphH = min(n+widget.CardChrome+1, (h-layout.GapY)*3/5)
	return graphH, h - graphH - layout.GapY
}

func (m Model) viewPlan(w, h int) string {
	pv := m.plan
	if pv.loading {
		return chrome.Loading(logo, "working out what git "+pv.op.String()+" would do …", w, h)
	}
	if pv.err != nil {
		lines := []string{style.S.Big.Render("Cannot preview this"), ""}
		lines = append(lines, wrap(pv.err.Error(), widget.CardInner(w), style.S.Subtle)...)
		return widget.Card("What will this do?", "", lines, w, h, true)
	}
	p := pv.p
	gh, th := m.planLayout(w, h)
	half := (w - layout.GapX) / 2
	ws := []int{half, w - layout.GapX - half}
	before := widget.Card("Before", "", m.planGraph(p.Before, widget.CardInner(ws[0])), ws[0], gh, false)
	afterInfo := ""
	if p.Created > 0 {
		afterInfo = style.FG(colAdd()).Render("+ " + plural(p.Created, "new commit", "new commits"))
	}
	if len(p.Lost) > 0 {
		if afterInfo != "" {
			afterInfo += style.S.Faint.Render("  ·  ")
		}
		afterInfo += style.FG(colDel()).Render("× " + plural(len(p.Lost), "unreachable", "unreachable"))
	}
	after := widget.Card("After", afterInfo, m.planGraph(p.After, widget.CardInner(ws[1])), ws[1], gh, false)
	text := scrollCard(format.Truncate(p.Title, max(8, w-30)), style.S.Key.Render(p.Command), m.planLines(widget.CardInner(w)), pv.scroll, w, th, true)
	return layout.Stack(layout.Row(before, after), text)
}

// planGraph draws a before or after graph: a line per commit, and the
// lines joining lanes.
func (m Model) planGraph(nodes []plan.Node, w int) []string {
	gc := make([]graph.Commit, len(nodes))
	for i, n := range nodes {
		gc[i] = graph.Commit{ID: n.ID, Parents: n.Parents}
	}
	rows := graph.Layout(gc)
	gw := min(12, graph.Width(rows))
	byShort := map[string]git.Ref{}
	for _, r := range m.refs {
		byShort[r.Short] = r
	}
	var out []string
	for i, r := range rows {
		n := nodes[i]
		if !m.lines {
			r = dotted(r)
		}
		if r.Above != nil {
			out = append(out, m.graphCells(r.Above, gw, false, false, nil))
		}
		cells := m.graphCells(r.Cells, gw, n.Head, false, func(graph.Cell) (string, lipgloss.Color) {
			switch {
			case n.New:
				return "+", colAdd()
			case n.Lost:
				return "×", colDel()
			}
			return "", ""
		})
		id := style.S.Subtle.Render(git.Short(n.ID))
		if n.New {
			id = style.FG(colAdd()).Render(layout.Fit("new", idw()))
		}
		var labels []string
		if n.Head && m.info.Branch == "" {
			labels = append(labels, style.FG(colTag()).Bold(true).Render("HEAD"))
		}
		for _, l := range n.Labels {
			ref, ok := byShort[l]
			if !ok {
				ref = git.Ref{Short: l, Kind: git.Branch}
			}
			labels = append(labels, refLabel(ref, m.info.Branch, false))
		}
		lab := strings.Join(labels, " ")
		if lab != "" {
			lab += " "
		}
		subj := style.S.Text.Render(repo.Clean(n.Subject))
		if n.Lost {
			subj = style.FG(colDel()).Render(repo.Clean(n.Subject))
		}
		line := layout.Fit(cells, gw) + " " + id + " " + lab + subj
		out = append(out, line)
		if r.Below != nil {
			out = append(out, m.graphCells(r.Below, gw, false, false, nil))
		}
	}
	return out
}

// planLines is the explanation under the graphs.
func (m Model) planLines(w int) []string {
	p := m.plan.p
	var out []string
	for i, s := range p.Summary {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, wrap(s, w, style.S.Subtle)...)
	}
	for _, s := range p.Warn {
		out = append(out, "")
		ws := wrap("! "+s, w, style.FG(colMod()))
		out = append(out, ws...)
	}
	if len(p.Lost) > 0 {
		out = append(out, "", heading("No longer reachable")+style.S.Muted.Render(" · kept only by the reflog"))
		for _, c := range p.Lost {
			out = append(out, style.FG(colDel()).Render("× ")+short(c.ID)+"  "+style.S.Text.Render(format.Truncate(repo.Clean(c.Subject), max(0, w-11))))
		}
	}
	out = append(out, "")
	if len(m.plan.run) > 0 {
		out = append(out, wrap("Nothing has run yet: enter runs it, esc goes back. If it goes wrong, z undoes it (the reflog keeps where HEAD was).", w, style.S.Muted)...)
	} else {
		out = append(out, wrap("Nothing has run. To do it, run the command above in a terminal; grove will show the result.", w, style.S.Muted)...)
	}
	return out
}
