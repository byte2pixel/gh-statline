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

// The line counting members with no activity lower-cased the whole card name,
// so it read "no prs opened" and "no abandoned prs", a wording bug.
func TestQuietMembersLineWritesPRs(t *testing.T) {
	d := bigTrendData(3)
	zero := make([]int, metrics.TrendWeeks)
	for _, login := range []string{"noor", "tomas"} {
		d.Members = append(d.Members, metrics.MemberTrend{Login: login,
			Opened: zero, Merged: zero, Reviews: zero, Comments: zero, Closed: zero})
	}
	tr := newTestTrends(100, 28, d)
	for card, want := range map[string]string{
		"opened":    "(2 members with no PRs opened)",
		"abandoned": "(2 members with no abandoned PRs)",
	} {
		tr.grid.openFull(card)
		if view := plain(tr.View()); !strings.Contains(view, want) {
			t.Errorf("%s card is missing %q:\n%s", card, want, view)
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
	if got := latestWoW(ctx, metrics.MetricClosed); !strings.Contains(got, want) {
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
		if line := moverLine(ctx, c.m, 6, false); !strings.HasPrefix(line, c.want.Render(c.m.Arrow())) {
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
