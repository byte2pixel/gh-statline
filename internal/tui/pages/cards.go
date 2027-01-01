package pages

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/byte2pixel/gh-statline/internal/metrics"
	"github.com/byte2pixel/gh-statline/internal/text"
	"github.com/byte2pixel/gh-statline/internal/tui/components"
	"github.com/byte2pixel/gh-statline/internal/tui/theme"
)

// renderCtx carries what every chart card needs to draw itself.
type renderCtx struct {
	styleCtx
	d    *metrics.Dashboard
	grow float64 // 0..1 spring progress applied to bar lengths
	// agingSel is the cursor row in the fullscreen open-PR list, the one o
	// opens. The grid preview has no cursor and ignores it.
	agingSel int
}

// legend names the series in slots, in the first of wordings that fits w
// cells. It answers "" when none does, and the card draws no legend line.
func (ctx renderCtx) legend(w int, slots []int, wordings ...[]string) string {
	var forms []string
	for _, names := range wordings {
		forms = append(forms, ctx.legendLine(slots, names, " ", "  "), ctx.legendLine(slots, names, " ", " "))
	}
	return text.Fit(w, forms...)
}

// legendLine is one wording of a legend: gap parts a mark from its name, sep
// one series from the next.
func (ctx renderCtx) legendLine(slots []int, names []string, gap, sep string) string {
	marks := make([]string, len(slots))
	for i, slot := range slots {
		marks[i] = ctx.mark(slot).Render("█") + gap + ctx.th.HelpDesc.Render(names[i])
	}
	return strings.Join(marks, sep)
}

// digits is how many cells a count prints in.
func digits(n int) int { return len(strconv.Itoa(n)) }

// minBar is the length a one-part bar keeps while its label has cells to give.
const minBar = 5

// barWidths shares the w cells of a bar row between its label and its bar,
// beside two gaps and a column of valueW cells that holds the widest value.
// A narrow card gives up the spare cells of that column first, then the end
// of the label to keep the bar at minBar, then the bar, and never a value.
func barWidths(w, label, widest, valueW, minBar int) (labelW, barW int) {
	const minLabel = 6
	room := w - 2 - max(widest, valueW)
	if room < label+minBar {
		room = max(w-2-widest, 0)
	}
	labelW = min(label, max(room-minBar, minLabel), room)
	return labelW, max(room-labelW, 0)
}

// memberLabelW sizes the login column for member-keyed bar cards.
func memberLabelW(rows []metrics.Row) int {
	w := 6
	for _, r := range rows {
		if len(r.Login) > w {
			w = len(r.Login)
		}
	}
	if w > 14 {
		w = 14
	}
	return w
}

func clip(lines []string, h int) string {
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}

// finish joins all lines in fullscreen — the viewport scrolls any overflow —
// and clips to the preview height in the grid.
func finish(lines []string, h int, full bool) string {
	if full {
		return strings.Join(lines, "\n")
	}
	return clip(lines, h)
}

// ── PR throughput ────────────────────────────────────────────────────────

type throughputCard struct{}

func (throughputCard) key() string   { return "throughput" }
func (throughputCard) title() string { return "PR throughput" }

func (throughputCard) headline(ctx renderCtx, w int) string {
	var o, m int
	for _, b := range ctx.d.Buckets {
		o += b.Opened
		m += b.Merged
	}
	opened := fmt.Sprintf("%d opened", o)
	both := fmt.Sprintf("%s · %d merged", opened, m)
	per := "per " + bucketLabel(ctx.d.BucketDur)
	return text.Fit(w, both+" · "+per, both, opened, per)
}

// bucketLabel names a throughput bucket duration for chart labels.
func bucketLabel(d time.Duration) string {
	switch {
	case d <= 0 || d == 24*time.Hour:
		return "day"
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d == 7*24*time.Hour:
		return "week"
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func (t throughputCard) series(ctx renderCtx, bs []metrics.Bucket) (opened, merged []float64, max float64) {
	for _, b := range bs {
		opened = append(opened, float64(b.Opened)*ctx.grow)
		merged = append(merged, float64(b.Merged)*ctx.grow)
		if f := float64(b.Opened); f > max {
			max = f
		}
		if f := float64(b.Merged); f > max {
			max = f
		}
	}
	return opened, merged, max
}

func (t throughputCard) axis(ctx renderCtx, bs []metrics.Bucket, w int) string {
	if len(bs) < 2 {
		return ""
	}
	first := bs[0].Day.Format("01/02")
	last := bs[len(bs)-1].Day.Format("01/02")
	gap := w - len(first) - len(last)
	if gap < 1 {
		gap = 1
	}
	return ctx.th.HelpDesc.Render(first + strings.Repeat(" ", gap) + last)
}

func (t throughputCard) body(ctx renderCtx, w, h int, full bool) string {
	bs := ctx.d.Buckets
	if !full && len(bs) > w {
		bs = bs[len(bs)-max(w, 0):] // the newest, as Cycle time keeps its newest weeks
	}
	opened, merged, peak := t.series(ctx, bs)
	legend := ctx.legend(w, []int{0, 1}, []string{"opened", "merged"})
	if !full {
		sparkO := components.Sparkrow(opened, peak, ctx.mark(0), ctx.faint())
		sparkM := components.Sparkrow(merged, peak, ctx.mark(1), ctx.faint())
		// Shortest previews keep the sparklines and shed chrome first.
		var lines []string
		switch {
		case h >= 4 && legend != "":
			lines = []string{legend, sparkO, sparkM, t.axis(ctx, bs, len(opened))}
		case h >= 3:
			lines = []string{sparkO, sparkM, t.axis(ctx, bs, len(opened))}
		case h == 2:
			lines = []string{sparkO, sparkM}
		default:
			lines = []string{sparkO}
		}
		return clip(lines, h)
	}
	colH := (h - 4) / 2
	if colH < 3 {
		colH = 3
	}
	maxLbl := ctx.th.HelpDesc.Render(fmt.Sprintf("max %d/%s", int(peak), bucketLabel(ctx.d.BucketDur)))
	colsW := w - 2
	var lines []string
	lines = append(lines, legend+"   "+maxLbl)
	lines = append(lines, components.ColumnChart(opened, peak, colsW, colH, ctx.mark(0), ctx.faint())...)
	lines = append(lines, components.ColumnChart(merged, peak, colsW, colH, ctx.mark(1), ctx.faint())...)
	axisW := len(opened)
	if len(opened) > 0 && colsW/len(opened) >= 2 {
		per := colsW / len(opened)
		if per > 4 {
			per = 4
		}
		axisW = len(opened) * per
	}
	lines = append(lines, t.axis(ctx, bs, axisW))
	return clip(lines, h)
}

func (throughputCard) export(ctx renderCtx) ([]string, [][]string) {
	rows := make([][]string, len(ctx.d.Buckets))
	for i, b := range ctx.d.Buckets {
		rows[i] = []string{b.Day.Format("2006-01-02"), strconv.Itoa(b.Opened), strconv.Itoa(b.Merged)}
	}
	return []string{"Period", "Opened", "Merged"}, rows
}

// ── Review outcomes ──────────────────────────────────────────────────────

type outcomesCard struct{}

// outcome is one of the states metrics.Row.ReviewsGiven adds up.
type outcome struct {
	slot        int
	name, short string // short as the team table heads it
	count       func(metrics.Row) int
}

// outcomes is every such state, so the parts of a bar and of its breakdown
// add up to the total beside them. Dismissed is last: shownOutcomes drops it.
var outcomes = []outcome{
	{1, "approved", "appr", func(r metrics.Row) int { return r.Approved }},
	{0, "commented", "cmnt", func(r metrics.Row) int { return r.Commented }},
	{2, "changes", "chgrq", func(r metrics.Row) int { return r.ChangesReq }},
	{4, "dismissed", "dism", func(r metrics.Row) int { return r.Dismissed }},
}

// shownOutcomes is the states the card names. Where nobody has a dismissed
// review it leaves that one out, and a narrow card keeps the cells.
func shownOutcomes(rs []metrics.Row) []outcome {
	if slices.ContainsFunc(rs, func(r metrics.Row) bool { return r.Dismissed > 0 }) {
		return outcomes
	}
	return outcomes[:len(outcomes)-1]
}

func (outcomesCard) key() string   { return "outcomes" }
func (outcomesCard) title() string { return "Review outcomes" }

func (outcomesCard) headline(ctx renderCtx, w int) string {
	total := 0
	for _, r := range ctx.d.Rows {
		total += r.ReviewsGiven
	}
	return text.Fit(w, fmt.Sprintf("%d reviews", total), strconv.Itoa(total))
}

func (o outcomesCard) reviewers(ctx renderCtx) []metrics.Row {
	var rs []metrics.Row
	for _, r := range ctx.d.Rows {
		if r.ReviewsGiven > 0 {
			rs = append(rs, r)
		}
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].ReviewsGiven > rs[j].ReviewsGiven })
	return rs
}

func (o outcomesCard) body(ctx renderCtx, w, h int, full bool) string {
	rs := o.reviewers(ctx)
	if len(rs) == 0 {
		return "" // the headline already counts no reviews
	}
	shown := shownOutcomes(rs)
	var lines []string
	legend := o.legend(ctx, w, shown)
	if legend != "" && (full || h >= 3) { // tiny previews spend every line on reviewers
		lines = append(lines, legend)
	}
	display := func(r metrics.Row) string {
		total := strconv.Itoa(r.ReviewsGiven)
		if !full {
			return total
		}
		counts := make([]string, len(shown))
		for i, s := range shown {
			counts[i] = strconv.Itoa(s.count(r))
		}
		return total + " (" + strings.Join(counts, "/") + ")"
	}
	valueW, widest := 3, 0
	if full {
		valueW = 14
	}
	for _, r := range rs {
		widest = max(widest, len(display(r)))
	}
	// A cell for every part and the spacers between them: in a shorter bar
	// StackedRow drops the last part, and the bar contradicts the total.
	labelW, barW := barWidths(w, memberLabelW(rs), widest, valueW, 2*len(shown)-1)
	for _, r := range rs {
		if !full && len(lines) >= h {
			break
		}
		segs := make([]components.Seg, len(shown))
		for i, s := range shown {
			segs[i] = components.Seg{Value: float64(s.count(r)) * ctx.grow, Style: ctx.mark(s.slot)}
		}
		lines = append(lines, components.StackedRow(r.Login, labelW, segs,
			float64(rs[0].ReviewsGiven), barW, display(r), ctx.label(), ctx.value()))
	}
	return finish(lines, h, full)
}

func (outcomesCard) legend(ctx renderCtx, w int, shown []outcome) string {
	var slots []int
	var names, shorts []string
	for _, s := range shown {
		slots, names, shorts = append(slots, s.slot), append(names, s.name), append(shorts, s.short)
	}
	legend := ctx.legend(w, slots, names, shorts)
	if legend == "" && len(shown) == len(outcomes) {
		// Four names in the 21 cells the other three take above, so one
		// dismissed review never costs a card its legend.
		legend = text.Fit(w, ctx.legendLine(slots, []string{"appr", "cmnt", "chg", "dis"}, "", " "))
	}
	return legend
}

func (o outcomesCard) export(ctx renderCtx) ([]string, [][]string) {
	var rows [][]string
	for _, r := range o.reviewers(ctx) {
		rows = append(rows, []string{r.Login, strconv.Itoa(r.Approved),
			strconv.Itoa(r.Commented), strconv.Itoa(r.ChangesReq), strconv.Itoa(r.Dismissed),
			strconv.Itoa(r.ReviewsGiven)})
	}
	return []string{"Member", "Approved", "Commented", "Changes req.", "Dismissed", "Total"}, rows
}

// ── Cycle-time trend ─────────────────────────────────────────────────────

type cycleCard struct{}

func (cycleCard) key() string   { return "cycle" }
func (cycleCard) title() string { return "Cycle time" }

func (cycleCard) headline(ctx renderCtx, w int) string {
	for i := len(ctx.d.Trend) - 1; i >= 0; i-- {
		if p := ctx.d.Trend[i]; p.Merged > 0 {
			// Never the value alone: the Cycle p50 tile above holds the
			// median of the whole window, a different number.
			v := metrics.FmtDur(p.Median)
			return text.Fit(w, "latest wk p50 "+v, "latest wk "+v, "wk "+v)
		}
	}
	return "no merges in window"
}

func (c cycleCard) body(ctx renderCtx, w, h int, full bool) string {
	display := func(p metrics.TrendPoint) string {
		switch {
		case p.Merged == 0:
			return "–"
		case full:
			return fmt.Sprintf("%s (%d merged)", metrics.FmtDur(p.Median), p.Merged)
		}
		return metrics.FmtDur(p.Median)
	}
	var longest time.Duration
	valueW, widest := 6, 0
	if full {
		valueW = 14
	}
	for _, p := range ctx.d.Trend {
		longest = max(longest, p.Median)
		widest = max(widest, text.Width(display(p)))
	}
	if longest == 0 {
		return "" // the headline already says there were no merges
	}
	labelW, barW := barWidths(w, len("01/02"), widest, valueW, minBar)
	var lines []string
	trend := ctx.d.Trend
	if !full && len(trend) > h {
		trend = trend[len(trend)-h:]
	}
	for _, p := range trend {
		if !full && len(lines) >= h {
			break
		}
		lines = append(lines, components.BarRow(p.WeekStart.Format("01/02"), labelW,
			p.Median.Seconds()*ctx.grow, longest.Seconds(), barW, display(p), ctx.mark(1), ctx.label(), ctx.value()))
	}
	return finish(lines, h, full)
}

func (cycleCard) export(ctx renderCtx) ([]string, [][]string) {
	var rows [][]string
	for _, p := range ctx.d.Trend {
		rows = append(rows, []string{p.WeekStart.Format("2006-01-02"),
			metrics.FmtDur(p.Median), strconv.Itoa(p.Merged)})
	}
	return []string{"Week", "Median cycle", "Merged"}, rows
}

// ── Review matrix ────────────────────────────────────────────────────────

type matrixCard struct{}

func (matrixCard) key() string   { return "matrix" }
func (matrixCard) title() string { return "Who reviews whom" }

func (matrixCard) headline(ctx renderCtx, w int) string {
	pairs := 0
	for _, row := range ctx.d.Matrix.Counts {
		for _, n := range row {
			if n > 0 {
				pairs++
			}
		}
	}
	return text.Fit(w, fmt.Sprintf("%d active pair(s)", pairs), fmt.Sprintf("%d pair(s)", pairs))
}

// matrixCellW is the width of a matrix column with its gap. Matrix.Max leaves
// the "(others)" column out, so it cannot size the cells.
func matrixCellW(mx metrics.Matrix) int {
	most := 0
	for _, row := range mx.Counts {
		for _, n := range row {
			most = max(most, n)
		}
	}
	return max(digits(most), 3) + 1
}

func (m matrixCard) body(ctx renderCtx, w, h int, full bool) string {
	mx := ctx.d.Matrix
	if len(mx.Logins) == 0 {
		return ""
	}
	labelW := 6
	if full {
		labelW = memberLabelW(rowsFromLogins(mx.Logins))
	}
	cellW := matrixCellW(mx)
	cols := len(mx.Authors)
	if !full { // fullscreen renders every column; the viewport pans h/l
		maxCols := (w - labelW - 1) / cellW
		if cols > maxCols {
			cols = maxCols
		}
	}

	// Header: author short names across the top; "oth" is the non-member column.
	head := ctx.th.HelpDesc.Render(components.Pad("rev↓", labelW))
	for a := 0; a < cols; a++ {
		name := mx.Authors[a]
		if name == "(others)" {
			name = "oth"
		}
		head += " " + ctx.th.HelpDesc.Render(components.Pad(shortLogin(name, cellW-1), cellW-1))
	}
	lines := []string{head}

	for r := 0; r < len(mx.Logins) && (full || len(lines) < h); r++ {
		line := ctx.label().Render(components.Pad(shortLogin(mx.Logins[r], labelW), labelW))
		for a := 0; a < cols; a++ {
			if r == a {
				line += " " + ctx.faint().Render(fmt.Sprintf("%*s", cellW-1, "·"))
				continue
			}
			n := mx.Counts[r][a]
			line += " " + heatStyle(ctx.th, n, mx.Max).Render(fmt.Sprintf("%*d", cellW-1, n))
		}
		lines = append(lines, line)
	}
	if cols < len(mx.Authors) && len(lines) < h {
		more := fmt.Sprintf("… %d more", len(mx.Authors)-cols)
		lines = append(lines, ctx.th.HelpDesc.Render(
			text.Fit(w, more+" author column(s) in fullscreen", more+" in fullscreen", more)))
	}
	return finish(lines, h, full)
}

// pinnedGrid renders the fullscreen matrix window: the header row (authors
// from colOff) plus visRows reviewer rows from rowOff. The caller keeps the
// header and label column pinned by re-rendering on every offset change.
func (m matrixCard) pinnedGrid(ctx renderCtx, rowOff, colOff, visRows, visCols int) []string {
	mx := ctx.d.Matrix
	if len(mx.Logins) == 0 {
		return nil
	}
	labelW := memberLabelW(rowsFromLogins(mx.Logins))
	cellW := matrixCellW(mx)
	endCol := min(colOff+visCols, len(mx.Authors))
	endRow := min(rowOff+visRows, len(mx.Logins))

	head := ctx.th.HelpDesc.Render(components.Pad("rev↓", labelW))
	for a := colOff; a < endCol; a++ {
		name := mx.Authors[a]
		if name == "(others)" {
			name = "oth"
		}
		head += " " + ctx.th.HelpDesc.Render(components.Pad(shortLogin(name, cellW-1), cellW-1))
	}
	lines := []string{head}

	for r := rowOff; r < endRow; r++ {
		line := ctx.label().Render(components.Pad(shortLogin(mx.Logins[r], labelW), labelW))
		for a := colOff; a < endCol; a++ {
			if r == a {
				line += " " + ctx.faint().Render(fmt.Sprintf("%*s", cellW-1, "·"))
				continue
			}
			n := mx.Counts[r][a]
			line += " " + heatStyle(ctx.th, n, mx.Max).Render(fmt.Sprintf("%*d", cellW-1, n))
		}
		lines = append(lines, line)
	}
	return lines
}

func (matrixCard) export(ctx renderCtx) ([]string, [][]string) {
	mx := ctx.d.Matrix
	var rows [][]string
	for r, reviewer := range mx.Logins {
		for a, author := range mx.Authors {
			if mx.Counts[r][a] > 0 {
				rows = append(rows, []string{reviewer, author, strconv.Itoa(mx.Counts[r][a])})
			}
		}
	}
	return []string{"Reviewer", "Author", "Reviews"}, rows
}

func rowsFromLogins(logins []string) []metrics.Row {
	rs := make([]metrics.Row, len(logins))
	for i, l := range logins {
		rs[i].Login = l
	}
	return rs
}

func shortLogin(l string, w int) string {
	return text.Clip(l, w)
}

// heatStyle maps a count onto the theme's sequential ramp.
func heatStyle(th *theme.Theme, n, max int) lipgloss.Style {
	if n <= 0 || max <= 0 {
		return th.Heat[0]
	}
	steps := len(th.Heat) - 1
	idx := 1 + (n-1)*steps/max
	if idx > steps {
		idx = steps
	}
	return th.Heat[idx]
}

// ── Time to first review ─────────────────────────────────────────────────

type ttfrCard struct{}

func (ttfrCard) key() string   { return "ttfr" }
func (ttfrCard) title() string { return "First review after" }

func (ttfrCard) shortTitle() string { return "First review" }

func (ttfrCard) headline(ctx renderCtx, w int) string {
	d := ctx.d.TTFR
	total := d.Total()
	if total == 0 {
		return "no reviewed PRs"
	}
	within := (d.Counts[0] + d.Counts[1] + d.Counts[2]) * 100 / total
	day := fmt.Sprintf("%d%% within a day", within)
	return text.Fit(w, fmt.Sprintf("%s · n=%d", day, total), day, fmt.Sprintf("%d%% in 1d", within))
}

func (t ttfrCard) body(ctx renderCtx, w, h int, full bool) string {
	return distBars(ctx, ctx.d.TTFR, w, h, ctx.mark(0), full)
}

func (ttfrCard) export(ctx renderCtx) ([]string, [][]string) {
	return distExport(ctx.d.TTFR, "Waited")
}

// ── PR size ──────────────────────────────────────────────────────────────

type sizeCard struct{}

func (sizeCard) key() string   { return "size" }
func (sizeCard) title() string { return "PR size" }

func (sizeCard) headline(ctx renderCtx, w int) string {
	d := ctx.d.Sizes
	if d.Total() == 0 {
		return "no PRs opened"
	}
	best, n := "", 0
	for i, c := range d.Counts {
		if c > n {
			best, n = d.Labels[i], c
		}
	}
	return text.Fit(w, fmt.Sprintf("mostly %s · n=%d", best, d.Total()), "mostly "+best)
}

func (s sizeCard) body(ctx renderCtx, w, h int, full bool) string {
	return distBars(ctx, ctx.d.Sizes, w, h, ctx.mark(0), full)
}

func (sizeCard) export(ctx renderCtx) ([]string, [][]string) {
	return distExport(ctx.d.Sizes, "Size")
}

func distBars(ctx renderCtx, d metrics.Dist, w, h int, mark lipgloss.Style, full bool) string {
	most := 0
	for _, c := range d.Counts {
		most = max(most, c)
	}
	if most == 0 {
		return "" // the headline of each card drawn here already says so
	}
	labelW, barW := barWidths(w, 4, digits(most), 3, minBar)
	var lines []string
	for i, label := range d.Labels {
		if !full && len(lines) >= h {
			break
		}
		lines = append(lines, components.BarRow(label, labelW,
			float64(d.Counts[i])*ctx.grow, float64(most), barW, strconv.Itoa(d.Counts[i]),
			mark, ctx.label(), ctx.value()))
	}
	return finish(lines, h, full)
}

func distExport(d metrics.Dist, name string) ([]string, [][]string) {
	rows := make([][]string, len(d.Labels))
	for i, l := range d.Labels {
		rows[i] = []string{l, strconv.Itoa(d.Counts[i])}
	}
	return []string{name, "PRs"}, rows
}

// ── Comments given vs received ───────────────────────────────────────────

type commentsCard struct{}

func (commentsCard) key() string   { return "comments" }
func (commentsCard) title() string { return "Comments" }

func (commentsCard) headline(ctx renderCtx, w int) string {
	var g, r int
	for _, row := range ctx.d.Rows {
		g += row.CommentsGiven
		r += row.CommentsRecv
	}
	return text.Fit(w, fmt.Sprintf("%d given · %d received", g, r), fmt.Sprintf("%d given", g))
}

func (cc commentsCard) active(ctx renderCtx) []metrics.Row {
	var rs []metrics.Row
	for _, r := range ctx.d.Rows {
		if r.CommentsGiven > 0 || r.CommentsRecv > 0 {
			rs = append(rs, r)
		}
	}
	sort.Slice(rs, func(i, j int) bool {
		return rs[i].CommentsGiven+rs[i].CommentsRecv > rs[j].CommentsGiven+rs[j].CommentsRecv
	})
	return rs
}

func (cc commentsCard) body(ctx renderCtx, w, h int, full bool) string {
	rs := cc.active(ctx)
	if len(rs) == 0 {
		return "" // the headline already counts none either way
	}
	var lines []string
	legend := ctx.legend(w, []int{0, 3}, []string{"given", "received"}, []string{"given", "recv"})
	if legend != "" && (full || h >= 4) { // below that the legend would crowd out every member
		lines = append(lines, legend)
	}
	most := 0
	for _, r := range rs {
		most = max(most, r.CommentsGiven, r.CommentsRecv)
	}
	labelW, barW := barWidths(w, memberLabelW(rs), digits(most), 3, minBar)
	for _, r := range rs {
		if !full && len(lines)+2 > h {
			break
		}
		lines = append(lines,
			components.BarRow(r.Login, labelW, float64(r.CommentsGiven)*ctx.grow, float64(most), barW,
				strconv.Itoa(r.CommentsGiven), ctx.mark(0), ctx.label(), ctx.value()),
			components.BarRow("", labelW, float64(r.CommentsRecv)*ctx.grow, float64(most), barW,
				strconv.Itoa(r.CommentsRecv), ctx.mark(3), ctx.label(), ctx.value()))
	}
	return finish(lines, h, full)
}

func (cc commentsCard) export(ctx renderCtx) ([]string, [][]string) {
	var rows [][]string
	for _, r := range cc.active(ctx) {
		rows = append(rows, []string{r.Login, strconv.Itoa(r.CommentsGiven), strconv.Itoa(r.CommentsRecv)})
	}
	return []string{"Member", "Given", "Received"}, rows
}

// ── Open-PR aging ────────────────────────────────────────────────────────

type agingCard struct{}

func (agingCard) key() string   { return "aging" }
func (agingCard) title() string { return "Open PRs now" }

func (agingCard) headline(ctx renderCtx, w int) string {
	a := ctx.d.Aging
	if a.Total == 0 {
		return "none open"
	}
	oldest := 0
	if len(a.Stalest) > 0 {
		oldest = a.Stalest[0].AgeDays
	}
	open := fmt.Sprintf("%d open", a.Total)
	return text.Fit(w, fmt.Sprintf("%s · oldest %dd", open, oldest), open, strconv.Itoa(a.Total))
}

func (ac agingCard) body(ctx renderCtx, w, h int, full bool) string {
	a := ctx.d.Aging
	if a.Total == 0 {
		return "" // the headline already says none are open
	}
	bars := distBars(ctx, a.Buckets, w, min(h, len(a.Buckets.Labels)), ctx.mark(2), full)
	lines := strings.Split(bars, "\n")
	stale := a.Stalest
	if !full && len(stale) > 1 {
		stale = stale[:1]
	}
	for i, s := range stale {
		if !full && len(lines) >= h {
			break
		}
		switch {
		case !full:
			lines = append(lines, ctx.th.HelpDesc.Render(staleLine(s, w)))
		case i == ctx.agingSel:
			// Fullscreen carries a cursor so o can open any of the five.
			lines = append(lines, ctx.th.Selected.Render("▸ "+staleLine(s, w-2)))
		default:
			lines = append(lines, ctx.th.HelpDesc.Render("  "+staleLine(s, w-2)))
		}
	}
	return finish(lines, h, full)
}

// staleLine is one open PR in w cells. The title gives way first, then the
// repo's owner, then its name; the age and the PR number stay whole. The
// title is written by whoever opened the PR: sanitize before it reaches the
// terminal, and truncate by display cells, not bytes.
func staleLine(s metrics.StalePR, w int) string {
	age, number := fmt.Sprintf("%dd ", s.AgeDays), fmt.Sprintf("#%d", s.Number)
	repo, room := text.Sanitize(s.Repo), max(w-len(age)-len(number), 0)
	if text.Width(repo) > room {
		repo = text.Truncate(repo[strings.LastIndex(repo, "/")+1:], room)
	}
	line := age + repo + number
	if left := w - text.Width(line) - 1; left > 1 { // one cell would hold only the …
		line += " " + text.Truncate(text.Sanitize(s.Title), left)
	}
	return line
}

func (agingCard) export(ctx renderCtx) ([]string, [][]string) {
	var rows [][]string
	for _, s := range ctx.d.Aging.Stalest {
		rows = append(rows, []string{s.Repo, strconv.Itoa(s.Number), s.Title, s.Author, strconv.Itoa(s.AgeDays)})
	}
	return []string{"Repo", "PR", "Title", "Author", "Age (days)"}, rows
}

// ── Punch card ───────────────────────────────────────────────────────────

type punchCard struct{}

func (punchCard) key() string   { return "punch" }
func (punchCard) title() string { return "Activity punch card" }

func (punchCard) shortTitle() string { return "Punch card" }

func (punchCard) headline(ctx renderCtx, w int) string {
	if ctx.d.Punch.Total == 0 {
		return "0 events" // no hours on screen for "local time" to explain
	}
	events := fmt.Sprintf("%d events", ctx.d.Punch.Total)
	return text.Fit(w, events+" · local time", events, strconv.Itoa(ctx.d.Punch.Total))
}

var punchDays = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

const punchLabelW = 3 // "Mon", "All"

// punchGrid is the punch card added up into columns of hoursPer hours, each
// cellW cells wide with its gap.
type punchGrid struct {
	hoursPer, cellW int
	days            [7][]int
	all             []int // the seven days together
	peak            int   // the largest count in days
}

// layPunch picks the finest columns that show every count whole in w cells:
// hourly, 2-hour, then 4-hour. Where those do not fit, the cells close up
// before more hours share a column, and a day is never cut short.
func layPunch(pc metrics.Punch, w int, withAll bool) punchGrid {
	var g punchGrid
	for _, hoursPer := range []int{1, 2, 4, 6, 8, 12, 24} {
		cols := 24 / hoursPer
		g = punchGrid{hoursPer: hoursPer, all: make([]int, cols)}
		for d := range g.days {
			g.days[d] = make([]int, cols)
			for hh, n := range pc.Counts[d] {
				g.days[d][hh/hoursPer] += n
				g.all[hh/hoursPer] += n
			}
			g.peak = max(g.peak, slices.Max(g.days[d]))
		}
		widest := digits(g.peak)
		if withAll {
			widest = digits(slices.Max(g.all))
		}
		g.cellW = max(widest, 3) + 1
		if hoursPer >= 4 && punchLabelW+cols*g.cellW > w {
			g.cellW = max(widest, 2) + 1 // the hours above them take two
		}
		if punchLabelW+cols*g.cellW <= w {
			break
		}
	}
	return g
}

func (p punchCard) body(ctx renderCtx, w, h int, full bool) string {
	pc := ctx.d.Punch
	if pc.Total == 0 {
		return "" // the headline already counts no events
	}
	// A preview too short for all 7 days leads with an aggregate row so the
	// daily shape is still readable, then as many days as fit.
	withAll := !full && h < 8
	g := layPunch(pc, w, withAll)

	head := strings.Repeat(" ", punchLabelW+1)
	for hh := 0; hh < 24; hh += g.hoursPer {
		head += components.Pad(strconv.Itoa(hh), g.cellW)
	}
	lines := []string{ctx.th.HelpDesc.Render(strings.TrimRight(head, " "))}

	row := func(label string, counts []int, scale int) string {
		line := ctx.th.HelpDesc.Render(label)
		for _, n := range counts {
			c := "·"
			if n > 0 {
				c = strconv.Itoa(n)
			}
			line += " " + heatStyle(ctx.th, n, scale).Render(fmt.Sprintf("%*s", g.cellW-1, c))
		}
		return line
	}
	if withAll {
		lines = append(lines, row("All", g.all, slices.Max(g.all)))
	}
	for d := 0; d < 7 && (full || len(lines) < h); d++ {
		lines = append(lines, row(punchDays[d], g.days[d], g.peak))
	}
	return finish(lines, h, full)
}

func (punchCard) export(ctx renderCtx) ([]string, [][]string) {
	var rows [][]string
	for d := 0; d < 7; d++ {
		for hh := 0; hh < 24; hh++ {
			if n := ctx.d.Punch.Counts[d][hh]; n > 0 {
				rows = append(rows, []string{punchDays[d], fmt.Sprintf("%02d:00", hh), strconv.Itoa(n)})
			}
		}
	}
	return []string{"Day", "Hour", "Events"}, rows
}
