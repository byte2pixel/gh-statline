package pages

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/byte2pixel/gh-statline/internal/metrics"
	"github.com/byte2pixel/gh-statline/internal/text"
	"github.com/byte2pixel/gh-statline/internal/tui/components"
	"github.com/byte2pixel/gh-statline/internal/tui/theme"
)

// trendCtx carries what every trend card needs to draw itself.
type trendCtx struct {
	styleCtx
	d               *metrics.TrendData
	risers, fallers []metrics.Mover // top movers for the grid card
}

// ---- shared card helpers ----

// trendAxis is the bottom line under a weekly chart: first-week label left,
// "now" pinned right.
func trendAxis(ctx trendCtx, w int) string {
	left := ctx.d.Weeks[0].Format("Jan 2")
	const right = "now"
	if pad := w - len(left) - len(right); pad > 0 {
		return ctx.faint().Render(left + strings.Repeat(" ", pad) + right)
	}
	return ctx.faint().Render(left)
}

// trendChart renders a weekly column chart (or a 1-line sparkline when
// there's no vertical room) with the axis underneath.
func trendChart(ctx trendCtx, vals []float64, w, h int, mark lipgloss.Style) []string {
	var max float64
	for _, v := range vals {
		if v > max {
			max = v
		}
	}
	if h < 2 {
		return []string{components.Sparkrow(vals, max, mark, ctx.faint())}
	}
	chartW := min(w, 3*len(vals)) // cap column width at 2+gap so bars stay dense
	rows := components.ColumnChart(vals, max, chartW, h-1, mark, ctx.faint())
	return append(rows, trendAxis(ctx, chartW))
}

// trendDelta is the count delta whose colours suit the metric.
func trendDelta(m metrics.Metric) func(th *theme.Theme, curr, prev int, hasPrev bool) (string, lipgloss.Style) {
	if m.MoreIsWorse() {
		return deltaBurden
	}
	return deltaCount
}

// weekHeadline joins the latest week's value and its change on the week
// before. A narrow card drops "this wk" first, then the change.
func weekHeadline(ctx trendCtx, w int, latest, delta string, deltaStyle lipgloss.Style) string {
	latest = lipgloss.NewStyle().Bold(true).Foreground(ctx.th.Primary).Render(latest)
	delta = " " + deltaStyle.Render(delta)
	return text.Fit(w, latest+" this wk"+delta, latest+delta, latest)
}

// latestWoW is the headline of a count series.
func latestWoW(ctx trendCtx, metric metrics.Metric, w int) string {
	vals := metric.OfTeam(ctx.d.Team)
	n := len(vals)
	prev := 0
	if n >= 2 {
		prev = vals[n-2]
	}
	d, st := trendDelta(metric)(ctx.th, vals[n-1], prev, n >= 2)
	return weekHeadline(ctx, w, fmt.Sprintf("%d", vals[n-1]), d, st)
}

// ---- count metric card ----

type trendCountCard struct {
	k, name string
	counted string // completes "members with no ..."; a title such as "Merged" cannot
	slot    int
	metric  metrics.Metric
}

func (c trendCountCard) key() string   { return c.k }
func (c trendCountCard) title() string { return c.name }

func (c trendCountCard) headline(ctx trendCtx, w int) string {
	return latestWoW(ctx, c.metric, w)
}

func (c trendCountCard) body(ctx trendCtx, w, h int, full bool) string {
	vals := toFloats(c.metric.OfTeam(ctx.d.Team))
	mark := ctx.mark(c.slot)
	if !full {
		return strings.Join(trendChart(ctx, vals, w, h, mark), "\n")
	}

	half := len(ctx.d.Weeks) / 2
	if half > 4 {
		half = 4
	}
	lines := trendChart(ctx, vals, w, 7, mark)
	label := "per member · latest week"
	if half > 0 {
		label = fmt.Sprintf("per member · last %dw and change vs the prior %dw", half, half)
	}
	lines = append(lines, "", ctx.label().Render(label))
	lines = append(lines, c.memberRows(ctx, w, half, mark)...)
	return strings.Join(lines, "\n")
}

// memberRows renders one sparkline row per member, busiest first, with the
// same recent-half vs prior-half comparison the movers use (week-over-week
// would flag every quiet week as ▼100%). Members with no activity across
// the series are summarized, not listed.
func (c trendCountCard) memberRows(ctx trendCtx, w, half int, mark lipgloss.Style) []string {
	type row struct {
		login string
		vals  []int
		total int
	}
	var rows []row
	quiet := 0
	loginW := 6
	for _, m := range ctx.d.Members {
		vals := c.metric.Of(m)
		total := 0
		for _, v := range vals {
			total += v
		}
		if total == 0 {
			quiet++
			continue
		}
		rows = append(rows, row{m.Login, vals, total})
		if len(m.Login) > loginW {
			loginW = len(m.Login)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].total != rows[j].total {
			return rows[i].total > rows[j].total
		}
		return rows[i].login < rows[j].login
	})

	n := len(ctx.d.Weeks)
	cellW := 1
	if w >= loginW+2+2*n+14 {
		cellW = 2
	}
	out := make([]string, 0, len(rows)+1)
	for _, r := range rows {
		vals := toFloats(r.vals)
		if cellW == 2 {
			vals = doubleCells(vals)
		}
		var max float64
		for _, v := range vals {
			if v > max {
				max = v
			}
		}
		recent, prior := 0, 0
		for i := n - half; i < n; i++ {
			recent += r.vals[i]
		}
		for i := n - 2*half; i < n-half; i++ {
			prior += r.vals[i]
		}
		display, hasPrior := recent, half > 0 && n >= 2*half
		if half == 0 {
			display = r.vals[n-1]
		}
		d, st := trendDelta(c.metric)(ctx.th, recent, prior, hasPrior)
		out = append(out, ctx.label().Render(components.Pad(r.login, loginW+2))+
			components.Sparkrow(vals, max, mark, ctx.faint())+
			ctx.value().Render(fmt.Sprintf("%4d", display))+
			"  "+st.Render(d))
	}
	if quiet > 0 {
		noun := "members"
		if quiet == 1 {
			noun = "member"
		}
		out = append(out, ctx.faint().Render(fmt.Sprintf("(%d %s with no %s)", quiet, noun, c.counted)))
	}
	return out
}

func (c trendCountCard) export(ctx trendCtx) ([]string, [][]string) {
	headers := []string{"Week", c.name}
	vals := c.metric.OfTeam(ctx.d.Team)
	rows := make([][]string, len(vals))
	for i, v := range vals {
		rows[i] = []string{ctx.d.Weeks[i].Format("2006-01-02"), fmt.Sprintf("%d", v)}
	}
	return headers, rows
}

// ---- duration metric card ----

type trendDurCard struct {
	k, name string
	slot    int
	team    func(metrics.TeamTrend) []time.Duration
}

func (c trendDurCard) key() string   { return c.k }
func (c trendDurCard) title() string { return c.name }

func (c trendDurCard) headline(ctx trendCtx, w int) string {
	vals := c.team(ctx.d.Team)
	n := len(vals)
	var prev time.Duration
	if n >= 2 {
		prev = vals[n-2]
	}
	latest := "–"
	if vals[n-1] > 0 {
		latest = metrics.FmtDur(vals[n-1])
	}
	d, st := deltaDur(ctx.th, vals[n-1], prev, n >= 2)
	return weekHeadline(ctx, w, latest, d, st)
}

func (c trendDurCard) body(ctx trendCtx, w, h int, full bool) string {
	durs := c.team(ctx.d.Team)
	vals := make([]float64, len(durs))
	for i, d := range durs {
		vals[i] = d.Seconds()
	}
	mark := ctx.mark(c.slot)
	if !full {
		return strings.Join(trendChart(ctx, vals, w, h, mark), "\n")
	}

	// Fullscreen: one labeled bar per week — exact values, oldest first.
	var max float64
	for _, v := range vals {
		if v > max {
			max = v
		}
	}
	const labelW = 6
	barW := w - labelW - 9
	if barW < 8 {
		barW = 8
	}
	lines := make([]string, 0, len(durs))
	for i, d := range durs {
		display := "–"
		if d > 0 {
			display = metrics.FmtDur(d)
		}
		lines = append(lines, components.BarRow(ctx.d.Weeks[i].Format("Jan 02"), labelW,
			vals[i], max, barW, display, mark, ctx.label(), ctx.value()))
	}
	lines = append(lines, "", ctx.faint().Render("weekly p50 · missing weeks had no samples"))
	return strings.Join(lines, "\n")
}

func (c trendDurCard) export(ctx trendCtx) ([]string, [][]string) {
	headers := []string{"Week", c.name}
	vals := c.team(ctx.d.Team)
	rows := make([][]string, len(vals))
	for i, v := range vals {
		display := "–"
		if v > 0 {
			display = metrics.FmtDur(v)
		}
		rows[i] = []string{ctx.d.Weeks[i].Format("2006-01-02"), display}
	}
	return headers, rows
}

// ---- movers card ----

type trendMoversCard struct{}

func (trendMoversCard) key() string   { return "movers" }
func (trendMoversCard) title() string { return "Movers" }

func (trendMoversCard) headline(ctx trendCtx, _ int) string {
	weeks := len(ctx.d.Weeks)
	if weeks < 4 {
		return ctx.th.HelpDesc.Render("unlock at 4 weeks of history")
	}
	h := weeks / 2
	if h > 4 {
		h = 4
	}
	return ctx.th.HelpDesc.Render(fmt.Sprintf("last %dw vs prior %dw · risers and fallers", h, h))
}

// moverForm is what a list of movers shows. A card without the cells for one
// form takes the next, so a number is left out rather than cut.
type moverForm struct {
	wide        bool // fixed columns with wider gaps, so a roomy card's rows line up
	badge       bool // the streak
	shortMetric bool // "merged" for "PRs merged"
	counts      bool // prior → recent
	minLogin    int  // a login may be cut to this many cells, never further
}

const wholeLogin = math.MaxInt

// moverForms are longest first. The change is in every one: it is what the
// card is for, and fullscreen has the rest.
var moverForms = []moverForm{
	{wide: true, badge: true, counts: true, minLogin: wholeLogin},
	{badge: true, counts: true, minLogin: wholeLogin},
	{counts: true, minLogin: wholeLogin},
	{shortMetric: true, counts: true, minLogin: 10},
	{shortMetric: true, minLogin: 1},
}

func (f moverForm) metric(m metrics.Mover) string {
	if f.shortMetric {
		return strings.TrimPrefix(m.Metric.String(), "PRs ")
	}
	return m.Metric.String()
}

func (f moverForm) streak(m metrics.Mover) string {
	if s := m.StreakLabel(); f.badge && s != "" {
		return "  " + s
	}
	return ""
}

// moverSpark is where a line has the member's weekly series.
type moverSpark int

const (
	noSpark moverSpark = iota
	sparkBeforeCounts
	sparkAfterChange
)

// moverCols is a form and the cells each of its columns takes in one list.
type moverCols struct {
	moverForm
	login, gap, label, prior, recent, change, badgeW int

	spark              moverSpark
	sparkGap, badgeGap int // extra cells before a column behind the change
}

// measure sizes the columns of a list by its longest entries.
func (f moverForm) measure(movers []metrics.Mover) moverCols {
	c := moverCols{moverForm: f, gap: 1}
	if f.wide {
		c = moverCols{moverForm: f, login: 6, gap: 2, label: 11, prior: 3, recent: 3, change: 5}
	}
	for _, m := range movers {
		c.login = max(c.login, text.Width(m.Login))
		c.label = max(c.label, text.Width(f.metric(m)))
		c.prior = max(c.prior, digits(m.Prior))
		c.recent = max(c.recent, digits(m.Recent))
		c.change = max(c.change, text.Width(m.ChangeLabel()))
		c.badgeW = max(c.badgeW, text.Width(f.streak(m)))
	}
	return c
}

// width is the cells the list's moverLines take without sparklines.
func (c moverCols) width() int {
	w := 2 + c.login + c.gap + c.label + 1 + c.change + c.badgeW
	if c.counts {
		w += c.prior + 3 + c.recent + 1
	}
	return w
}

// moverGap is the least space between the risers and the fallers.
const moverGap = 2

// fitMovers picks the longest form in which both lists fit w cells side by
// side.
func fitMovers(risers, fallers []metrics.Mover, w int) (left, right moverCols) {
	for _, f := range moverForms {
		left, right = f.measure(risers), f.measure(fallers)
		if f.wide {
			login := max(left.login, right.login)
			left.login, right.login = login, login
		}
		over := left.width() + moverGap + right.width() - w
		if over <= 0 {
			break
		}
		// The longer logins give up their cells first.
		room, shorter := left.login+right.login-over, min(left.login, right.login)
		if longest := max(room/2, room-shorter, 1); longest >= f.minLogin {
			left.login, right.login = min(left.login, longest), min(right.login, longest)
			break
		}
	}
	return left, right
}

// fitFullMovers sizes the fullscreen list, where a line may run past w cells
// because the view pans. The change may not: cut at the edge, +200% reads
// +200. So the gaps narrow first, then the sparkline moves behind the change,
// and only a login too long even then is cut.
func fitFullMovers(movers []metrics.Mover, weeks, w int) moverCols {
	sparkW, edge := weeks+2, w+fullMargin
	for _, f := range moverForms[:2] {
		c := f.measure(movers)
		c.spark = sparkBeforeCounts
		if end := c.width() - c.badgeW + sparkW; end <= w {
			c.badgeGap = gapPastEdge(end, c.badgeW, edge)
			return c
		}
	}
	c := moverForms[1].measure(movers)
	c.spark = sparkAfterChange
	over := c.width() - c.badgeW - w
	c.login = max(c.login-max(over, 0), 1)
	end := c.width() - c.badgeW
	c.sparkGap = gapPastEdge(end, sparkW, edge)
	c.badgeGap = gapPastEdge(end+c.sparkGap+sparkW, c.badgeW, edge)
	return c
}

// gapPastEdge is the extra space before a column that starts at a cell, its
// own two blanks counted in width. A column the edge would cut starts past it
// instead: panning shows it whole, and no stray letter is left behind.
func gapPastEdge(start, width, edge int) int {
	if start+width <= edge {
		return 0
	}
	return max(edge-start-2, 0)
}

func moverLine(ctx trendCtx, m metrics.Mover, c moverCols) string {
	// The arrow says which way it went; the colour says whether that is good.
	st := ctx.good()
	if m.Rising() == m.Metric.MoreIsWorse() {
		st = ctx.bad()
	}
	spark := ""
	if c.spark != noSpark {
		if vals := memberMetricSeries(ctx, m); vals != nil {
			var max float64
			for _, v := range vals {
				if v > max {
					max = v
				}
			}
			spark = components.Sparkrow(vals, max, st, ctx.faint())
		}
	}
	counts := ""
	if c.counts {
		counts = ctx.value().Render(fmt.Sprintf("%*d → %-*d", c.prior, m.Prior, c.recent, m.Recent)) + " "
	}
	before, after := "", ""
	switch c.spark {
	case sparkBeforeCounts:
		before = spark + "  "
	case sparkAfterChange:
		after = strings.Repeat(" ", c.sparkGap+2) + spark
	}
	if streak := c.streak(m); streak != "" {
		after += strings.Repeat(" ", c.badgeGap) + ctx.th.HelpDesc.Render(streak)
	}
	return st.Render(m.Arrow()) + " " +
		ctx.value().Render(components.Pad(m.Login, c.login)+strings.Repeat(" ", c.gap)) +
		ctx.label().Render(components.Pad(c.metric(m), c.label)+" ") +
		before + counts +
		st.Render(fmt.Sprintf("%*s", c.change, m.ChangeLabel())) + after
}

// memberMetricSeries finds the weekly series behind a mover's metric.
func memberMetricSeries(ctx trendCtx, m metrics.Mover) []float64 {
	for _, mt := range ctx.d.Members {
		if mt.Login == m.Login {
			return toFloats(m.Metric.Of(mt))
		}
	}
	return nil
}

func (trendMoversCard) body(ctx trendCtx, w, h int, full bool) string {
	if len(ctx.d.Weeks) < 4 {
		return "" // the headline already says when movers unlock
	}

	risers, fallers := ctx.risers, ctx.fallers
	if full {
		risers, fallers = metrics.Movers(ctx.d.Members, 0)
	}
	if len(risers)+len(fallers) == 0 {
		return ctx.faint().Render("no significant movers (volume floors not met)")
	}
	if full {
		cols := fitFullMovers(slices.Concat(risers, fallers), len(ctx.d.Weeks), w)
		lines := []string{ctx.label().Render("▲ Risers")}
		for _, m := range risers {
			lines = append(lines, moverLine(ctx, m, cols))
		}
		if len(risers) == 0 {
			lines = append(lines, ctx.faint().Render("none"))
		}
		lines = append(lines, "", ctx.label().Render("▼ Fallers"))
		for _, m := range fallers {
			lines = append(lines, moverLine(ctx, m, cols))
		}
		if len(fallers) == 0 {
			lines = append(lines, ctx.faint().Render("none"))
		}
		lines = append(lines, "", ctx.faint().Width(w).Render(
			"ranked by percent change, new activity first, with per-metric volume floors · one metric per member per direction"))
		return strings.Join(lines, "\n")
	}

	// Grid: risers left, fallers right, side by side. The fallers start at the
	// middle unless one of the lists needs more than its half.
	risers, fallers = risers[:min(len(risers), h)], fallers[:min(len(fallers), h)]
	leftCols, rightCols := fitMovers(risers, fallers, w)
	at := max(min(w/2, w-rightCols.width()), leftCols.width()+moverGap)
	lines := make([]string, max(len(risers), len(fallers)))
	for i := range lines {
		left, right := "", ""
		if i < len(risers) {
			left = moverLine(ctx, risers[i], leftCols)
		}
		if i < len(fallers) {
			right = moverLine(ctx, fallers[i], rightCols)
		}
		lines[i] = components.Pad(left, at) + right
	}
	return strings.Join(lines, "\n")
}

func (trendMoversCard) export(ctx trendCtx) ([]string, [][]string) {
	headers := []string{"", "Member", "Metric", "Prior", "Recent", "Change", "Streak"}
	risers, fallers := metrics.Movers(ctx.d.Members, 0)
	var rows [][]string
	for _, list := range [][]metrics.Mover{risers, fallers} {
		for _, m := range list {
			rows = append(rows, []string{m.Arrow(), m.Login, m.Metric.String(),
				fmt.Sprintf("%d", m.Prior), fmt.Sprintf("%d", m.Recent), m.ChangeLabel(), m.StreakLabel()})
		}
	}
	return headers, rows
}

func toFloats(vals []int) []float64 {
	out := make([]float64, len(vals))
	for i, v := range vals {
		out[i] = float64(v)
	}
	return out
}

func doubleCells(vals []float64) []float64 {
	out := make([]float64, 0, 2*len(vals))
	for _, v := range vals {
		out = append(out, v, v)
	}
	return out
}
