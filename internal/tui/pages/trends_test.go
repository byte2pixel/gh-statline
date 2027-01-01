package pages

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/byte2pixel/gh-statline/internal/metrics"
	"github.com/byte2pixel/gh-statline/internal/tui/keys"
	"github.com/byte2pixel/gh-statline/internal/tui/theme"
)

// bigTrendData builds n members with twelve weeks of varied counts so the
// per-member fullscreen rows overflow any realistic screen. Every member
// opens the same total, so the busiest-first rows fall back to login
// order and the last login is the last row.
func bigTrendData(n int) metrics.TrendData {
	const weeks = metrics.TrendWeeks
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	zero := func() []int { return make([]int, weeks) }
	d := metrics.TrendData{
		Weeks: make([]time.Time, weeks),
		Team: metrics.TeamTrend{Opened: zero(), Merged: zero(), Reviews: zero(), Comments: zero(),
			Cycle: make([]time.Duration, weeks), TTFR: make([]time.Duration, weeks),
			Closed: zero(), ApprMerge: make([]time.Duration, weeks)},
	}
	for w := range d.Weeks {
		d.Weeks[w] = start.AddDate(0, 0, 7*w)
		d.Team.Cycle[w] = time.Duration(w+1) * time.Hour
		d.Team.TTFR[w] = time.Duration(w+1) * 30 * time.Minute
		d.Team.ApprMerge[w] = time.Duration(w+1) * 20 * time.Minute
	}
	for m := 0; m < n; m++ {
		mt := metrics.MemberTrend{Login: fmt.Sprintf("m%02d", m),
			Opened: zero(), Merged: zero(), Reviews: zero(), Comments: zero(), Closed: zero()}
		for w := 0; w < weeks; w++ {
			mt.Opened[w] = 1 + (m+w)%3
			mt.Merged[w] = (m * w) % 2
			mt.Reviews[w] = (m + 2*w) % 4
			mt.Comments[w] = (3*m + w) % 5
			mt.Closed[w] = (m + w) % 5 / 4
			d.Team.Closed[w] += mt.Closed[w]
			d.Team.Opened[w] += mt.Opened[w]
			d.Team.Merged[w] += mt.Merged[w]
			d.Team.Reviews[w] += mt.Reviews[w]
			d.Team.Comments[w] += mt.Comments[w]
		}
		d.Members = append(d.Members, mt)
	}
	return d
}

func newTestTrends(w, h int, d metrics.TrendData) *Trends {
	th := theme.New(true)
	tr := NewTrends(&th, keys.Default())
	tr.SetSize(w, h)
	tr.SetData(d)
	return tr
}

// The grid must never exceed the size it was given, whatever the terminal.
func TestTrendsGridFitsExactly(t *testing.T) {
	titles := []string{"PRs opened", "Merged", "Reviews", "Comments", "Cycle p50", "TTFR p50",
		"Abandoned PRs", "Appr→merge p50", "Movers"}
	// axes counts the cards with room for a chart over its date line: a card
	// of five lines or more.
	for _, tc := range []struct{ w, h, axes int }{
		{80, 21, 6}, {100, 25, 8}, {120, 35, 8}, {80, 13, 0}, {80, 17, 0}, {60, 20, 3}, {80, 10, 0},
	} {
		data := bigTrendData(40)
		view := newTestTrends(tc.w, tc.h, data).View()
		axis := regexp.MustCompile(data.Weeks[0].Format("Jan 2") + ` +now`)
		if got := len(axis.FindAllString(plain(view), -1)); got != tc.axes {
			t.Errorf("%dx%d: %d date axes, want %d", tc.w, tc.h, got, tc.axes)
		}
		if got := lipgloss.Height(view); got > tc.h {
			t.Errorf("(%d×%d): view is %d lines tall, budget %d", tc.w, tc.h, got, tc.h)
		}
		if got := lipgloss.Width(view); got > tc.w {
			t.Errorf("(%d×%d): view is %d cols wide, budget %d", tc.w, tc.h, got, tc.w)
		}
		switch {
		case tc.h >= 13 && tc.w >= 80:
			for _, title := range titles {
				if !strings.Contains(view, title) {
					t.Errorf("(%d×%d): card %q missing from grid", tc.w, tc.h, title)
				}
			}
		case tc.h < 13:
			if !strings.Contains(view, "too short") {
				t.Errorf("(%d×%d): expected too-short message", tc.w, tc.h)
			}
		}
	}
}

// headings returns the first text line of every card in a grid view, in
// reading order.
func headings(view string) []string {
	var out []string
	top := false
	for _, line := range strings.Split(plain(view), "\n") {
		if top {
			for _, cell := range strings.Split(strings.Trim(line, "│ "), "││") {
				out = append(out, strings.TrimSpace(cell))
			}
		}
		top = strings.HasPrefix(line, "╭")
	}
	return out
}

// Bug: on an 80-column terminal a card cut its headline at the right edge,
// so a change of ▲69% read ▲69 and ▼10.5h read ▼10.5 on a 100-column one.
// The numbers are the last two weeks of the seeded demo team.
func TestTrendsHeadlinesShortenInsteadOfBeingCut(t *testing.T) {
	d := bigTrendData(0)
	last := func(vals []int, prev, latest int) { vals[10], vals[11] = prev, latest }
	lastDur := func(vals []time.Duration, prev, latest int) {
		vals[10], vals[11] = time.Duration(prev)*time.Second, time.Duration(latest)*time.Second
	}
	last(d.Team.Opened, 23, 22)
	last(d.Team.Merged, 15, 20)
	last(d.Team.Reviews, 29, 49)
	last(d.Team.Comments, 115, 213)
	lastDur(d.Team.Cycle, 109444, 71598)
	lastDur(d.Team.TTFR, 79200, 36000)
	last(d.Team.Closed, 1, 2)
	lastDur(d.Team.ApprMerge, 44449, 72433)

	const movers = "Movers last 4w vs prior 4w · risers and fallers"
	for _, tc := range []struct {
		w, h int
		want []string
	}{
		{120, 33, []string{
			"PRs opened 22 this wk ▼4%", "Merged 20 this wk ▲33%", "Reviews 49 this wk ▲69%",
			"Comments 213 this wk ▲85%", "Cycle p50 19.9h this wk ▼10.5h", "TTFR p50 10.0h this wk ▼12.0h",
			"Abandoned PRs 2 this wk ▲100%", "Appr→merge p50 20.1h this wk ▲7.8h", movers}},
		{100, 27, []string{
			"PRs opened 22 this wk ▼4%", "Merged 20 this wk ▲33%", "Reviews 49 this wk ▲69%",
			"Comments 213 this wk ▲85%", "Cycle p50 19.9h ▼10.5h", "TTFR p50 10.0h this wk ▼12.0h",
			"Abandoned PRs 2 this wk ▲100%", "Appr→merge p50 20.1h this wk ▲7.8h", movers}},
		{80, 21, []string{
			"PRs opened 22 ▼4%", "Merged 20 this wk ▲33%", "Reviews 49 ▲69%",
			"Comments 213 ▲85%", "Cycle p50 19.9h ▼10.5h", "TTFR p50 10.0h ▼12.0h",
			"Abandoned PRs 2 this wk ▲100%", "Appr→merge p50 20.1h this wk ▲7.8h", movers}},
	} {
		if got := headings(newTestTrends(tc.w, tc.h, d).View()); !slices.Equal(got, tc.want) {
			t.Errorf("%dx%d headings:\n got %q\nwant %q", tc.w, tc.h, got, tc.want)
		}
	}

	// Fullscreen gives the headline the whole line, so nothing is dropped there.
	full := newTestTrends(80, 21, d)
	full.grid.openFull("apprmerge")
	if got := plain(full.View()); !strings.HasPrefix(got, "Appr→merge p50  20.1h this wk ▲7.8h ") {
		t.Errorf("fullscreen heading lost part of its headline:\n%s", got)
	}

	// A week whose only merge is an old PR has a median of months, too long to
	// show beside its change.
	lastDur(d.Team.Cycle, 109444, 120*86400)
	if got := headings(newTestTrends(80, 21, d).View())[4]; got != "Cycle p50 120.0d" {
		t.Errorf("120-day cycle heading = %q, want the value alone", got)
	}
}

// Every member must be reachable in a fullscreen count card.
func TestTrendsFullscreenScrollsToLastMember(t *testing.T) {
	tr := newTestTrends(100, 28, bigTrendData(40))
	tr.grid.openFull("opened")

	view := plain(tr.View())
	if got := lipgloss.Height(view); got > 28 {
		t.Errorf("fullscreen view is %d lines, budget 28", got)
	}
	if strings.Contains(view, "m39") {
		t.Fatal("last member visible without scrolling: fixture not overflowing?")
	}
	if !strings.Contains(view, "per member") {
		t.Errorf("fullscreen count card lost its member breakdown:\n%s", view)
	}
	if !tr.HandleKey(press("G")) {
		t.Fatal("G not handled in fullscreen")
	}
	if view = plain(tr.View()); !strings.Contains(view, "m39") {
		t.Error("G (bottom) did not reveal the last member")
	}
	tr.HandleKey(press("g"))
	if tr.grid.vp.YOffset() != 0 {
		t.Error("g did not return to the top")
	}
}

// The line counting members with no activity was built from the card's title
// and a fixed plural, so it read "no prs opened", "no merged" and "1 members",
// all wording bugs.
func TestQuietMembersLineWording(t *testing.T) {
	d := bigTrendData(4)
	// m00 and m02 merge nothing, so they would be quiet on the Merged card.
	d.Members = []metrics.MemberTrend{d.Members[1], d.Members[3]}
	zero := make([]int, metrics.TrendWeeks)
	for _, step := range []struct {
		login string // the member who joins with no activity
		want  map[string]string
	}{
		{"noor", map[string]string{
			"opened":    "(1 member with no PRs opened)",
			"merged":    "(1 member with no PRs merged)",
			"reviews":   "(1 member with no reviews)",
			"comments":  "(1 member with no comments)",
			"abandoned": "(1 member with no abandoned PRs)",
		}},
		{"tomas", map[string]string{
			"opened":    "(2 members with no PRs opened)",
			"merged":    "(2 members with no PRs merged)",
			"abandoned": "(2 members with no abandoned PRs)",
		}},
	} {
		d.Members = append(d.Members, metrics.MemberTrend{Login: step.login,
			Opened: zero, Merged: zero, Reviews: zero, Comments: zero, Closed: zero})
		tr := newTestTrends(100, 28, d)
		for card, want := range step.want {
			tr.grid.openFull(card)
			if view := plain(tr.View()); !strings.Contains(view, want) {
				t.Errorf("%s card is missing %q:\n%s", card, want, view)
			}
		}
	}
}

// The movers card takes the whole bottom row; focus moves through it and
// back up to the right-hand card of the two above.
func TestTrendsNavigationMoversRow(t *testing.T) {
	tr := newTestTrends(100, 28, bigTrendData(5))
	for _, step := range []struct {
		k    string
		want int
	}{{"j", 3}, {"j", 6}, {"l", 7}, {"j", 8}, {"h", 8}, {"l", 8}, {"k", 7}, {"k", 5}, {"j", 7}, {"j", 8}} {
		tr.HandleKey(press(step.k))
		if tr.grid.focus != step.want {
			t.Errorf("after %q: focus = %d, want %d", step.k, tr.grid.focus, step.want)
		}
	}
	tr.HandleKey(press("f"))
	if !tr.Fullscreen() || tr.grid.full != "movers" {
		t.Errorf("f on the movers card opened %q", tr.grid.full)
	}
}

// Export follows the view: the fullscreen card's table, or the weekly
// summary plus movers from the grid.
func TestTrendsExportFollowsView(t *testing.T) {
	tr := newTestTrends(100, 28, bigTrendData(3))
	w := metrics.LastDays(30, time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC))

	if md := tr.Export("acme", w); !strings.Contains(md, "## acme — Trends (last 12 weeks)") ||
		!strings.Contains(md, "| Week |") {
		t.Errorf("grid export should be the weekly summary:\n%s", md)
	}
	tr.grid.openFull("opened")
	md := tr.Export("acme", w)
	if !strings.Contains(md, "## PRs opened — weekly trend") {
		t.Errorf("fullscreen export missing the card title:\n%s", md)
	}
	if strings.Contains(md, "## acme") {
		t.Errorf("fullscreen export should be the card table, not the summary:\n%s", md)
	}
}

// Coverage can vanish mid-session (a repo over-claimed its backfill). A
// fullscreen card must survive an empty series and come back with data.
func TestTrendsSurvivesEmptySeriesFullscreen(t *testing.T) {
	tr := newTestTrends(100, 28, bigTrendData(5))
	tr.grid.openFull("opened")

	tr.SetData(metrics.TrendData{})
	tr.SetSize(90, 24)
	if v := plain(tr.View()); !strings.Contains(v, "unlock") {
		t.Errorf("empty series should show the unlock hint:\n%s", v)
	}
	if !tr.Fullscreen() {
		t.Error("an empty series must not silently close the card")
	}
	tr.SetData(bigTrendData(5))
	if v := plain(tr.View()); !strings.Contains(v, "PRs opened") || !strings.Contains(v, "per member") {
		t.Errorf("fullscreen did not resume once data returned:\n%s", v)
	}
	tr.Reset()
	if tr.Fullscreen() {
		t.Error("Reset must return to the grid for the next team")
	}
}

// Each mover's sparkline comes from the series its typed metric names, so
// the fullscreen movers card shows one for every metric.
func TestMoverSparklinesFollowTypedMetric(t *testing.T) {
	series := func(vals ...int) []int { return vals }
	zero := series(0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	d := bigTrendData(0)
	d.Members = []metrics.MemberTrend{
		{Login: "ramp", Opened: zero, Merged: zero, Comments: zero, Closed: zero,
			Reviews: series(0, 0, 0, 0, 0, 0, 0, 0, 3, 3, 3, 3)}, // new riser
		{Login: "drop", Merged: zero, Reviews: zero, Comments: zero, Closed: zero,
			Opened: series(5, 5, 5, 5, 5, 5, 5, 5, 1, 0, 0, 0)}, // -95% faller
		{Login: "chat", Opened: zero, Merged: zero, Reviews: zero, Closed: zero,
			Comments: series(2, 2, 2, 2, 2, 2, 2, 2, 8, 8, 8, 8)}, // +300% riser
		{Login: "ship", Opened: zero, Reviews: zero, Comments: zero, Closed: zero,
			Merged: series(1, 1, 1, 1, 4, 4, 4, 4, 2, 2, 2, 2)}, // -50% faller
		{Login: "bail", Opened: zero, Merged: zero, Reviews: zero, Comments: zero,
			Closed: series(0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1)}, // new riser
	}
	risers, fallers := metrics.Movers(d.Members, 0)
	movers := slices.Concat(risers, fallers)
	if len(movers) != 5 {
		t.Fatalf("fixture yields %d movers, want 5: %+v", len(movers), movers)
	}

	tr := newTestTrends(120, 40, d)
	ctx := tr.ctx()
	for _, m := range movers {
		i := slices.IndexFunc(d.Members, func(mt metrics.MemberTrend) bool { return mt.Login == m.Login })
		want := toFloats(m.Metric.Of(d.Members[i]))
		if got := memberMetricSeries(ctx, m); !slices.Equal(got, want) {
			t.Errorf("%s/%s: series = %v, want %v", m.Login, m.Metric, got, want)
		}
	}

	tr.grid.openFull("movers")
	spark := regexp.MustCompile("[·▁▂▃▄▅▆▇█]{12}")
	for _, line := range strings.Split(plain(tr.View()), "\n") {
		for _, m := range movers {
			if strings.Contains(line, m.Login) && !spark.MatchString(line) {
				t.Errorf("%s (%s) has no sparkline: %q", m.Login, m.Metric, line)
			}
		}
	}
}

// The wheel moves a fullscreen card and nothing in the grid, and the page
// has no residual message handling: HandleKey claims everything it reacts
// to, so whatever reaches Update is not its business.
func TestTrendsWheelAndResidualUpdate(t *testing.T) {
	tr := newTestTrends(100, 28, bigTrendData(40))
	tr.Scroll(3)
	if tr.Fullscreen() || tr.grid.vp.YOffset() != 0 {
		t.Error("wheel in the grid must be a no-op")
	}
	tr.grid.openFull("opened")
	tr.Scroll(3)
	if got := tr.grid.vp.YOffset(); got != 3 {
		t.Errorf("wheel down: y offset = %d, want 3", got)
	}
	if view := plain(tr.View()); !strings.Contains(view, "rows 4–") {
		t.Errorf("the indicator did not follow the wheel:\n%s", view)
	}
	tr.Scroll(-3)
	if got := tr.grid.vp.YOffset(); got != 0 {
		t.Errorf("wheel up: y offset = %d, want 0", got)
	}
	if cmd := tr.Update(press("x")); cmd != nil {
		t.Error("the trends page acted on a residual message")
	}
}

// A history shorter than the trend span says so on the coverage line, so
// a flat-looking chart is not mistaken for a quiet team; a full span does
// not carry the caveat.
func TestTrendsCoverageLineNamesAShortHistory(t *testing.T) {
	short := plain(newTestTrends(100, 28, exportTrends()).View())
	if want := "3 weeks · Jun 1 → now · history starts Jun 1, deepening with each sync"; !strings.Contains(short, want) {
		t.Errorf("three-week coverage line missing %q:\n%s", want, short)
	}
	full := plain(newTestTrends(100, 28, bigTrendData(3)).View())
	if !strings.Contains(full, "12 weeks · Jun 1 → now") || strings.Contains(full, "history starts") {
		t.Errorf("full-span coverage line is wrong:\n%s", full)
	}
}

// One week of coverage read "1 weeks", a wording bug.
func TestTrendsCoverageLineNamesASingleWeek(t *testing.T) {
	view := plain(newTestTrends(100, 28, metrics.TrendData{
		Weeks: []time.Time{exportDay(0)},
		Team: metrics.TeamTrend{
			Opened: []int{3}, Merged: []int{2}, Reviews: []int{7}, Comments: []int{1},
			Cycle: []time.Duration{2 * time.Hour}, TTFR: []time.Duration{30 * time.Minute},
			Closed: []int{1}, ApprMerge: []time.Duration{20 * time.Minute},
		},
	}).View())
	if want := " 1 week · Jun 1 → now · history starts Jun 1, deepening with each sync"; !strings.Contains(view, want) {
		t.Errorf("one-week coverage line missing %q:\n%s", want, view)
	}
}

// Below four weeks of history the movers card read "Movers unlock at 4 weeks
// of history" twice, in its heading and again in its body, a wording bug. The
// message has to stay, since it is all the card shows until then.
func TestTrendsMoversUnlockMessageShowsOnce(t *testing.T) {
	const msg = "unlock at 4 weeks of history"
	tr := newTestTrends(100, 28, exportTrends())
	if view := plain(tr.View()); strings.Count(view, msg) != 1 {
		t.Errorf("grid shows %q %d times, want once:\n%s", msg, strings.Count(view, msg), view)
	}
	tr.grid.openFull("movers")
	if view := plain(tr.View()); strings.Count(view, msg) != 1 {
		t.Errorf("fullscreen shows %q %d times, want once:\n%s", msg, strings.Count(view, msg), view)
	}
}

// Stated intent: a count of something unwanted is coloured as the dashboard
// colours it (AGENTS.md, deltaBurden), so more abandoned PRs reads as bad
// news in the card's headline and in the movers, whichever way the arrow
// points.
func TestAbandonedRiseReadsAsBadNews(t *testing.T) {
	d := bigTrendData(0)
	d.Team.Closed = []int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 3}
	zero := make([]int, 12)
	// One abandoned in the prior four weeks, four in the recent four.
	d.Members = []metrics.MemberTrend{{Login: "bail", Opened: zero, Merged: zero, Reviews: zero, Comments: zero,
		Closed: []int{0, 0, 0, 0, 1, 0, 0, 0, 1, 1, 1, 1}}}
	tr := newTestTrends(120, 40, d)
	ctx := tr.ctx()

	want := lipgloss.NewStyle().Foreground(ctx.th.Bad).Render("▲200%")
	if got := latestWoW(ctx, metrics.MetricClosed, 40); !strings.Contains(got, want) {
		t.Errorf("headline = %q, want the rise in the bad colour", got)
	}

	for _, c := range []struct {
		m    metrics.Mover
		want lipgloss.Style
	}{
		{metrics.Mover{Login: "a", Metric: metrics.MetricClosed, Recent: 4, IsNew: true}, ctx.bad()},
		{metrics.Mover{Login: "a", Metric: metrics.MetricClosed, Prior: 8, Recent: 2, Pct: -75}, ctx.good()},
		{metrics.Mover{Login: "a", Metric: metrics.MetricMerged, Prior: 2, Recent: 8, Pct: 300}, ctx.good()},
	} {
		if line := moverLine(ctx, c.m, moverForms[0].measure([]metrics.Mover{c.m})); !strings.HasPrefix(line, c.want.Render(c.m.Arrow())) {
			t.Errorf("%s %s: arrow has the wrong colour: %q", c.m.Metric, c.m.ChangeLabel(), line)
		}
	}

	// Fullscreen: the headings say which way, and leave good or bad to the rows.
	full := trendMoversCard{}.body(ctx, 100, 30, true)
	for _, heading := range []string{"▲ Risers", "▼ Fallers"} {
		if !strings.Contains(full, ctx.label().Render(heading)) {
			t.Errorf("%q is not in the neutral label style:\n%q", heading, full)
		}
	}
	card := trendCountCard{k: "abandoned", name: "Abandoned PRs", slot: 6, metric: metrics.MetricClosed}
	rows := card.memberRows(ctx, 100, 4, ctx.mark(card.slot))
	rose := lipgloss.NewStyle().Foreground(ctx.th.Bad).Render("▲300%")
	if len(rows) != 1 || !strings.Contains(rows[0], rose) {
		t.Errorf("per-member change = %q, want the rise in the bad colour", rows)
	}
}

// moverMember is a member active on one metric, newest week last.
func moverMember(login string, metric metrics.Metric, weeks ...int) metrics.MemberTrend {
	zero := make([]int, len(weeks))
	m := metrics.MemberTrend{Login: login, Opened: zero, Merged: zero, Reviews: zero, Comments: zero, Closed: zero}
	switch metric {
	case metrics.MetricOpened:
		m.Opened = weeks
	case metrics.MetricMerged:
		m.Merged = weeks
	case metrics.MetricReviews:
		m.Reviews = weeks
	case metrics.MetricComments:
		m.Comments = weeks
	case metrics.MetricClosed:
		m.Closed = weeks
	}
	return m
}

// moverRows are the lines of the movers box under its heading, outer spaces
// dropped.
func moverRows(t *testing.T, w, h int, members []metrics.MemberTrend) []string {
	t.Helper()
	d := bigTrendData(0)
	d.Members = members
	_, box, ok := strings.Cut(plain(newTestTrends(w, h, d).View()), "Movers last 4w")
	if !ok {
		t.Fatalf("%d×%d: no movers card", w, h)
	}
	var rows []string
	for _, line := range strings.Split(box, "\n")[1:] {
		if strings.HasPrefix(line, "╰") {
			break
		}
		if row := strings.TrimSpace(strings.Trim(line, "│")); row != "" {
			rows = append(rows, row)
		}
	}
	return rows
}

// Bug: on a 64-column terminal the movers card was cut inside its right-hand
// list, so a faller showed a name and a metric and no change. The members are
// the six movers of the seeded demo team, as read off
// seed/testdata/trends.golden.md.
func TestMoversShortenInsteadOfBeingCut(t *testing.T) {
	demo := []metrics.MemberTrend{
		moverMember("rosa", metrics.MetricMerged, 0, 1, 2, 0, 0, 0, 0, 0, 1, 0, 2, 1),
		moverMember("wes", metrics.MetricReviews, 3, 1, 3, 0, 0, 0, 1, 0, 1, 2, 1, 2),
		moverMember("aiko", metrics.MetricReviews, 1, 1, 2, 0, 0, 2, 0, 0, 2, 3, 4, 2),
		moverMember("yusuf", metrics.MetricMerged, 0, 2, 0, 0, 2, 1, 0, 1, 0, 0, 0, 0),
		moverMember("nadia", metrics.MetricReviews, 0, 2, 0, 0, 1, 1, 3, 2, 0, 0, 0, 1),
		moverMember("elena", metrics.MetricComments, 5, 2, 2, 3, 2, 8, 3, 5, 0, 0, 0, 3),
	}
	for _, tc := range []struct {
		w    int
		want []string
	}{
		{80, []string{
			"▲ rosa    PRs merged    0 → 4     new  ▼ yusuf   PRs merged    4 → 0   -100%",
			"▲ wes     reviews       1 → 6   +500%  ▼ nadia   reviews       7 → 1    -86%",
			"▲ aiko    reviews       2 → 11  +450%  ▼ elena   comments     18 → 3    -83%",
		}},
		{64, []string{
			"▲ rosa merged  0 → 4    new   ▼ yusuf merged    4 → 0 -100%",
			"▲ wes  reviews 1 → 6  +500%   ▼ nadia reviews   7 → 1  -86%",
			"▲ aiko reviews 2 → 11 +450%   ▼ elena comments 18 → 3  -83%",
		}},
		{52, []string{
			"▲ rosa merged    new    ▼ yusuf merged   -100%",
			"▲ wes  reviews +500%    ▼ nadia reviews   -86%",
			"▲ aiko reviews +450%    ▼ elena comments  -83%",
		}},
	} {
		if got := moverRows(t, tc.w, 21, demo); !slices.Equal(got, tc.want) {
			t.Errorf("%d columns:\n got %q\nwant %q", tc.w, got, tc.want)
		}
	}
}

// longMovers are three risers and three fallers with long logins, streaks and
// counts past three digits. The first has the login given.
func longMovers(login string) []metrics.MemberTrend {
	return []metrics.MemberTrend{
		moverMember(login, metrics.MetricComments, 0, 0, 0, 0, 0, 4, 4, 4, 200, 300, 340, 360),
		moverMember("maria-fernandez", metrics.MetricOpened, 2, 2, 2, 2, 2, 2, 2, 2, 5, 6, 8, 13),
		moverMember("li", metrics.MetricClosed, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 2),
		moverMember("aleksandra-wisniewska", metrics.MetricComments, 300, 300, 300, 300, 390, 300, 300, 260, 50, 40, 30, 5),
		moverMember("bartholomew-jones", metrics.MetricMerged, 9, 9, 9, 9, 9, 9, 9, 9, 6, 4, 3, 2),
		moverMember("jo", metrics.MetricReviews, 5, 5, 5, 5, 5, 5, 5, 5, 5, 3, 1, 1),
	}
}

// The same bug for long logins, streaks and counts past three digits, which
// cut a change at 80 columns too: a +9900% that reads +99 is another number.
func TestMoversNeverCutAChange(t *testing.T) {
	members := longMovers("christopher-oconnell")
	d := bigTrendData(0)
	d.Members = members
	ctx := newTestTrends(80, 21, d).ctx()
	change := regexp.MustCompile(`new|[+-]\d+%`)
	want := [][]string{{"new", "-90%"}, {"+9900%", "-58%"}, {"+300%", "-50%"}} // riser, faller
	for w := 52; w <= 160; w++ {
		rows := strings.Split(plain(trendMoversCard{}.body(ctx, w-4, 3, false)), "\n")
		if len(rows) != len(want) {
			t.Fatalf("%d columns: %d rows, want %d: %q", w, len(rows), len(want), rows)
		}
		for i, row := range rows {
			if got := lipgloss.Width(row); got > w-4 {
				t.Errorf("%d columns: row %d takes %d cells of the card's %d: %q", w, i, got, w-4, row)
			}
			if got := change.FindAllString(row, -1); !slices.Equal(got, want[i]) {
				t.Errorf("%d columns: row %d shows the changes %q, want %q: %q", w, i, got, want[i], row)
			}
		}
	}

	// What gives way, in order: the streak, the end of a long login, the counts.
	for w, want := range map[int]string{
		160: "▲ christopher-oconnell   comments     12 → 1200 +9900%  up 4w running         ▼ bartholomew-jones      PRs merged    36 → 15   -58%  down 4w running",
		100: "▲ christopher-oconne… comments  12 → 1200 +9900%  ▼ bartholomew-jones   merged     36 → 15  -58%",
		64:  "▲ christophe… comments  +9900%  ▼ bartholome… merged   -58%",
	} {
		if got := moverRows(t, w, 21, members)[1]; got != want {
			t.Errorf("%d columns:\n got %q\nwant %q", w, got, want)
		}
	}
}

// fullMoverRows are the risers and then the fallers of the fullscreen movers
// card, as the terminal shows them after the keys are pressed.
func fullMoverRows(w int, members []metrics.MemberTrend, pressed ...string) []string {
	d := bigTrendData(0)
	d.Members = members
	tr := newTestTrends(w, 21, d)
	tr.grid.openFull("movers")
	for _, k := range pressed {
		tr.HandleKey(press(k))
	}
	lines := strings.Split(plain(tr.View()), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return slices.Concat(lines[2:5], lines[7:10]) // title and ▲ Risers above, a blank and ▼ Fallers between
}

// Bug: on a 64-column terminal one login of 20 letters cut every change in the
// fullscreen list, so +200% read +200. A streak cut there left a lone "u".
func TestFullscreenMoversNeverCutAChange(t *testing.T) {
	const longest = "christopher-oconnell-of-platform-office" // 39 letters, GitHub's limit
	// The change, then whole columns or nothing.
	tail := regexp.MustCompile(`(new|[+-]\d+%)(?:  [·▁▂▃▄▅▆▇█]{12})?(?:  (?:up|down) \d+w running)?$`)
	want := []string{"new", "+9900%", "+300%", "-90%", "-58%", "-50%"}
	for _, login := range []string{"christopher-oconnell", longest} {
		for w := 52; w <= 160; w++ {
			for i, row := range fullMoverRows(w, longMovers(login)) {
				if got := tail.FindStringSubmatch(row); got == nil || got[1] != want[i] {
					t.Errorf("%d columns: row %d does not end in %q and whole columns: %q", w, i, want[i], row)
				}
			}
		}
	}

	// What gives way, in order: the gaps, the sparkline's place before the
	// counts, the end of a login.
	for _, tc := range []struct {
		w     int
		login string
		want  string
	}{
		{80, "christopher-oconnell", "▲ christopher-oconnell   comments    ·····▁▁▁▄▇██    12 → 1200 +9900%"},
		{70, "christopher-oconnell", "▲ christopher-oconnell  comments   ·····▁▁▁▄▇██    12 → 1200 +9900%"},
		{64, "christopher-oconnell", "▲ christopher-oconnell  comments     12 → 1200 +9900%"},
		{64, longest, "▲ christopher-oconnell-of-platf… comments     12 → 1200 +9900%"},
	} {
		if got := fullMoverRows(tc.w, longMovers(tc.login))[1]; got != tc.want {
			t.Errorf("%d columns:\n got %q\nwant %q", tc.w, got, tc.want)
		}
	}

	// Panning right still reaches all of what runs past the edge.
	nine := []string{"l", "l", "l", "l", "l", "l", "l", "l", "l"}
	if got, want := fullMoverRows(64, longMovers(longest), nine...)[1], "tf… comments     12 → 1200 +9900%  ·····▁▁▁▄▇██  up 4w running"; got != want {
		t.Errorf("panned right:\n got %q\nwant %q", got, want)
	}
}

// Bug: the sentence under the fullscreen list, which says how movers rank, was
// cut at the edge below 117 columns.
func TestFullscreenMoversWrapTheRankingRule(t *testing.T) {
	d := bigTrendData(0)
	d.Members = longMovers("christopher-oconnell")
	for _, w := range []int{52, 64, 80, 120} {
		tr := newTestTrends(w, 21, d)
		tr.grid.openFull("movers")
		const rule = "ranked by percent change, new activity first, with per-metric volume floors · one metric per member per direction"
		if got := strings.Join(strings.Fields(plain(tr.View())), " "); !strings.Contains(got, rule) {
			t.Errorf("%d columns: the ranking rule is cut:\n%s", w, plain(tr.View()))
		}
	}
}
