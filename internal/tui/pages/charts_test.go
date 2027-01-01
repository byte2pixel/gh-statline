package pages

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/byte2pixel/gh-statline/internal/config"
	"github.com/byte2pixel/gh-statline/internal/db"
	"github.com/byte2pixel/gh-statline/internal/metrics"
	"github.com/byte2pixel/gh-statline/internal/tui/keys"
	"github.com/byte2pixel/gh-statline/internal/tui/theme"
)

// ansiRE strips color escapes so substring checks can't accidentally match
// across a sequence boundary (e.g. "…;239m" + "39" reading as "m39").
var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func plain(s string) string { return ansiRE.ReplaceAllString(s, "") }

// bigChartData fills every dataset with n members so the per-person cards
// overflow any realistic screen.
func bigChartData(n int) metrics.Dashboard {
	var d metrics.Dashboard
	day := time.Date(2026, 2, 24, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 14; i++ {
		d.Buckets = append(d.Buckets, metrics.Bucket{Day: day.AddDate(0, 0, i), Opened: i % 5, Merged: i % 3})
	}
	for i := 0; i < 8; i++ {
		d.Trend = append(d.Trend, metrics.TrendPoint{WeekStart: day.AddDate(0, 0, i*7), Median: time.Duration(i+1) * time.Hour, Merged: i})
	}
	d.TTFR = metrics.Dist{Labels: []string{"<1h", "<4h", "<1d", "<3d", "3d+"}, Counts: []int{3, 4, 5, 2, 1}}
	d.Sizes = metrics.Dist{Labels: []string{"XS", "S", "M", "L", "XL"}, Counts: []int{5, 8, 6, 2, 1}}
	d.Aging = metrics.Aging{
		Buckets: metrics.Dist{Labels: []string{"<1d", "<3d", "<1w", "<2w", "2w+"}, Counts: []int{1, 2, 1, 1, 3}},
		Total:   8,
		Stalest: []metrics.StalePR{{Repo: "acme/api", Number: 12, Title: "old one", Author: "m00", AgeDays: 95}},
	}
	d.Punch.Counts[0][10] = 4
	d.Punch.Counts[5][14] = 2
	d.Punch.Max, d.Punch.Total = 4, 6

	logins := make([]string, n)
	for i := range logins {
		logins[i] = fmt.Sprintf("m%02d", i)
		d.Rows = append(d.Rows, metrics.Row{
			Login: logins[i], PRsOpened: 2, PRsMerged: 1,
			Approved: 3, Commented: 2, ChangesReq: 1,
			// Distinct, descending: m00 sorts first, m(n-1) last.
			ReviewsGiven:  5 + n - i,
			CommentsGiven: 4, CommentsRecv: 3, SizeP50: 40,
		})
	}
	d.Matrix.Logins = logins
	d.Matrix.Authors = logins
	d.Matrix.Counts = make([][]int, n)
	for i := range d.Matrix.Counts {
		d.Matrix.Counts[i] = make([]int, n)
		for j := range d.Matrix.Counts[i] {
			if i != j {
				d.Matrix.Counts[i][j] = (i + j) % 4
			}
		}
	}
	d.Matrix.Max = 3
	return d
}

// TestGridFitsExactly: the 3×3 grid must never exceed the size it was given —
// the overflow was what pushed the help footer off screen (gh symptom).
func TestGridFitsExactly(t *testing.T) {
	th := theme.New(true)
	cases := []struct{ w, h int }{
		{80, 21}, {100, 25}, {120, 35}, {80, 15}, {60, 20}, {80, 10},
	}
	for _, tc := range cases {
		c := NewCharts(&th, keys.Default())
		c.SetSize(tc.w, tc.h)
		_ = c.SetData(bigChartData(40))
		view := c.View()

		if got := lipgloss.Height(view); got > tc.h {
			t.Errorf("(%d×%d): view is %d lines tall, budget %d", tc.w, tc.h, got, tc.h)
		}
		if got := lipgloss.Width(view); got > tc.w {
			t.Errorf("(%d×%d): view is %d cols wide, budget %d", tc.w, tc.h, got, tc.w)
		}
		switch {
		case tc.h >= 18 && tc.w >= 80: // full grid: every card title visible
			for _, cd := range c.grid.cards {
				if !strings.Contains(view, cd.title()) {
					t.Errorf("(%d×%d): card %q missing from grid", tc.w, tc.h, cd.title())
				}
			}
		case tc.h < 15: // too short: explanatory message, not a broken grid
			if !strings.Contains(view, "too short") {
				t.Errorf("(%d×%d): expected too-short message", tc.w, tc.h)
			}
		}
	}
}

// TestFullscreenScrollsToLastMember is the regression for gh issue #2: with a
// 40-person team every member must be reachable in the fullscreen view.
func TestFullscreenScrollsToLastMember(t *testing.T) {
	th := theme.New(true)
	c := NewCharts(&th, keys.Default())
	c.SetSize(100, 28)
	_ = c.SetData(bigChartData(40))
	c.grid.openFull("outcomes")

	view := plain(c.View())
	if got := lipgloss.Height(view); got > 28 {
		t.Errorf("fullscreen view is %d lines, budget 28", got)
	}
	if strings.Contains(view, "m39") {
		t.Fatal("last member visible without scrolling — fixture not overflowing?")
	}
	if m, _ := regexp.MatchString(`of 4\d`, view); !m {
		t.Error("scroll indicator missing or wrong")
	}

	if !c.HandleKey(press("G")) {
		t.Fatal("G not handled in fullscreen")
	}
	if view = plain(c.View()); !strings.Contains(view, "m39") {
		t.Error("G (bottom) did not reveal the last member")
	}

	c.HandleKey(press("g"))
	if c.grid.vp.YOffset() != 0 {
		t.Error("g did not return to the top")
	}
}

func TestFullscreenWheelScroll(t *testing.T) {
	th := theme.New(true)
	c := NewCharts(&th, keys.Default())
	c.SetSize(100, 28)
	_ = c.SetData(bigChartData(40))

	c.Scroll(3) // grid mode: wheel must be a no-op
	c.grid.openFull("comments")
	before := c.grid.vp.YOffset()
	c.Scroll(3)
	if c.grid.vp.YOffset() == before {
		t.Error("wheel scroll did not move the fullscreen viewport")
	}
	c.Scroll(-3)
	if c.grid.vp.YOffset() != before {
		t.Error("wheel scroll up did not return")
	}
}

// TestMatrixPinnedLabels: the fullscreen matrix keeps the author header row
// and the reviewer name column on screen while j/k/h/l move the cell window.
func TestMatrixPinnedLabels(t *testing.T) {
	th := theme.New(true)
	c := NewCharts(&th, keys.Default())
	c.SetSize(80, 24)
	_ = c.SetData(bigChartData(40))
	c.grid.openFull("matrix")

	lineAt := func(i int) string { return strings.Split(plain(c.View()), "\n")[i] }
	if !strings.Contains(lineAt(1), "rev↓") || !strings.Contains(lineAt(1), "m00") {
		t.Fatalf("header row missing: %q", lineAt(1))
	}
	if !strings.HasPrefix(lineAt(2), "m00") {
		t.Fatalf("first reviewer row should be m00: %q", lineAt(2))
	}

	// Pan right and scroll down: both labels must stay pinned.
	if !c.HandleKey(press("l")) || !c.HandleKey(press("j")) {
		t.Fatal("l/j not handled in matrix fullscreen")
	}
	if !strings.Contains(lineAt(1), "rev↓") {
		t.Error("header row scrolled away after panning")
	}
	if strings.Contains(lineAt(1), "m00") || !strings.Contains(lineAt(1), "m01") {
		t.Errorf("header should start at m01 after l: %q", lineAt(1))
	}
	if !strings.HasPrefix(lineAt(2), "m01") {
		t.Errorf("first reviewer row should be m01 after j: %q", lineAt(2))
	}
	view := plain(c.View())
	if !strings.Contains(view, "rows 2–22 of 40") || !strings.Contains(view, "cols 2–19 of 40") {
		t.Errorf("indicator wrong: %q", view[strings.LastIndex(view, "rows"):])
	}

	// G jumps to the last reviewer; names still pinned left.
	c.HandleKey(press("G"))
	if !strings.Contains(plain(c.View()), "m39") {
		t.Error("G did not reveal the last reviewer")
	}
	c.HandleKey(press("g"))
	if c.mRow != 0 || c.mCol != 0 {
		t.Error("g did not reset the matrix window")
	}
}

// TestTileDeltas: stat tiles show window-over-window changes, with latency
// tiles colored inversely, and plain dashes when coverage is insufficient.
func TestTileDeltas(t *testing.T) {
	th := theme.New(true)
	c := NewCharts(&th, keys.Default())
	c.SetSize(160, 40)
	d := bigChartData(5) // sums: opened 10, merged 5, reviews 40, comments 20
	d.Tiles = metrics.TileTrend{
		HasPrev:    true,
		PrevOpened: 5, PrevMerged: 10, PrevReviews: 30, PrevComments: 20,
		Cycle: 20 * time.Hour, PrevCycle: 26 * time.Hour,
		TTFR: 5 * time.Hour, PrevTTFR: 3 * time.Hour,
	}
	_ = c.SetData(d)
	row := plain(c.tilesRow())
	for _, want := range []string{
		"▲100%",              // opened 10 vs 5
		"▼50%",               // merged 5 vs 10
		"▲33%",               // reviews 40 vs 30
		"±0",                 // comments 20 vs 20
		"Cycle p50", "▼6.0h", // 20h vs 26h: faster
		"TTFR p50", "▲2.0h", // 5h vs 3h: slower
	} {
		if !strings.Contains(row, want) {
			t.Errorf("tiles row missing %q:\n%s", want, row)
		}
	}

	d.Tiles = metrics.TileTrend{} // no coverage: comparisons must not render
	_ = c.SetData(d)
	row = plain(c.tilesRow())
	if strings.Contains(row, "▲") || strings.Contains(row, "▼") {
		t.Errorf("tiles must show dashes without coverage:\n%s", row)
	}
	if !strings.Contains(row, "–") {
		t.Errorf("expected dash placeholders:\n%s", row)
	}
}

// TestAbandonedAndApprovalTiles (#107): the last two tiles are the team
// approval-to-merge p50 and the abandoned count with its share of resolved
// PRs; all eight fit a 120-column terminal, and the two new ones are the
// first to go below it.
func TestAbandonedAndApprovalTiles(t *testing.T) {
	th := theme.New(true)
	c := NewCharts(&th, keys.Default())
	c.SetSize(120, 40)
	d := bigChartData(5) // merged 5
	d.Rows[0].PRsClosed = 1
	d.Tiles = metrics.TileTrend{
		HasPrev:   true,
		ApprMerge: 90 * time.Minute, PrevApprMerge: 3 * time.Hour,
		PrevClosed: 2,
	}
	_ = c.SetData(d)
	row := plain(c.tilesRow())
	for _, want := range []string{
		"Appr→merge", "1.5h", "▼1.5h", // 90m vs 3h: faster
		"Abandoned", "1 · 17%", "▼50%", // 1 of 6 resolved; 1 vs 2
	} {
		if !strings.Contains(row, want) {
			t.Errorf("tiles row missing %q:\n%s", want, row)
		}
	}
	if w := lipgloss.Width(row); w > 120 {
		t.Errorf("eight tiles are %d columns wide, want ≤ 120:\n%s", w, row)
	}

	c.SetSize(100, 40)
	_ = c.SetData(d)
	row = plain(c.tilesRow())
	if strings.Contains(row, "Abandoned") {
		t.Errorf("the abandoned tile should be the first dropped at 100 columns:\n%s", row)
	}
	if !strings.Contains(row, "PRs opened") || !strings.Contains(row, "Cycle p50") {
		t.Errorf("the original tiles should survive at 100 columns:\n%s", row)
	}

	// Nothing resolved: the count stands alone, no percentage of nothing.
	d.Rows = nil
	_ = c.SetData(d)
	row = plain(c.tilesRow())
	if !strings.Contains(row, "Abandoned") || strings.Contains(row, "%") && strings.Contains(row, "0 ·") {
		t.Errorf("empty abandoned tile = %q", row)
	}
}

// A rise in abandoned PRs is bad news and a fall good, the reverse of the
// volume tiles; the arrows stay the arrows.
func TestDeltaBurdenInvertsColours(t *testing.T) {
	th := theme.New(true)
	good := lipgloss.NewStyle().Foreground(th.Good)
	bad := lipgloss.NewStyle().Foreground(th.Bad)
	cases := []struct {
		curr, prev int
		text       string
		style      lipgloss.Style
	}{
		{4, 2, "▲100%", bad},
		{1, 2, "▼50%", good},
		{3, 0, "▲new", bad},
	}
	for _, tc := range cases {
		text, st := deltaBurden(&th, tc.curr, tc.prev, true)
		if text != tc.text || st.GetForeground() != tc.style.GetForeground() {
			t.Errorf("deltaBurden(%d, %d) = %q %v, want %q %v", tc.curr, tc.prev, text, st.GetForeground(), tc.text, tc.style.GetForeground())
		}
	}
	if text, _ := deltaBurden(&th, 4, 2, false); text != "–" {
		t.Errorf("without coverage = %q, want a dash", text)
	}
}

// TestPunchCardGranularitySteps: the punch card steps hourly → 2-hour →
// 4-hour buckets as width shrinks instead of jumping straight to 4-hour.
func TestPunchCardGranularitySteps(t *testing.T) {
	th := theme.New(true)
	d := bigChartData(5)
	ctx := renderCtx{styleCtx: styleCtx{&th}, d: &d, grow: 1}
	header := func(w int) string {
		return plain(strings.Split(punchCard{}.body(ctx, w, 20, true), "\n")[0])
	}
	if h := header(110); !strings.Contains(h, "23") {
		t.Errorf("110 cols should use hourly buckets, header %q", h)
	}
	if h := header(60); !strings.Contains(h, "22") || strings.Contains(h, "23") {
		t.Errorf("60 cols should use 2-hour buckets, header %q", h)
	}
	if h := header(40); !strings.Contains(h, "20") || strings.Contains(h, "22") {
		t.Errorf("40 cols should use 4-hour buckets, header %q", h)
	}
}

// TestMatrixCellsShowWholeCounts is the regression for gh issue #23: 3-digit
// review counts must render whole, like the punch card, not clip to " 1…".
// Four digits clipped to "12…" the same way; "(others)" reaches them first,
// and Max leaves that column out.
func TestMatrixCellsShowWholeCounts(t *testing.T) {
	th := theme.New(true)
	d := bigChartData(4)
	d.Matrix.Counts[0][1] = 123
	d.Matrix.Counts[1][0] = 999
	d.Matrix.Max = 999
	d.Matrix.Authors = append(slices.Clone(d.Matrix.Logins), "(others)")
	for i, n := range []int{1204, 0, 7, 31} {
		d.Matrix.Counts[i] = append(d.Matrix.Counts[i], n)
	}
	ctx := renderCtx{styleCtx: styleCtx{&th}, d: &d, grow: 1}

	grid := plain(matrixCard{}.body(ctx, 80, 20, false))
	full := plain(strings.Join(matrixCard{}.pinnedGrid(ctx, 0, 0, 10, 10), "\n"))
	for name, view := range map[string]string{"grid": grid, "fullscreen": full} {
		for _, want := range []string{"123", "999", "1204"} {
			if !strings.Contains(view, want) {
				t.Errorf("%s: count %s missing or clipped:\n%s", name, want, view)
			}
		}
		if strings.Contains(view, "…") {
			t.Errorf("%s: cell truncated:\n%s", name, view)
		}
	}
}

// TestAgingCardSanitizesTitles: PR titles are written by whoever opens a PR
// against a watched repo. The aging card must never pass their escape
// sequences to the terminal, and must truncate by display cells (gh #43).
func TestAgingCardSanitizesTitles(t *testing.T) {
	th := theme.New(true)
	d := bigChartData(3)
	d.Aging.Stalest = []metrics.StalePR{{
		Repo: "acme/api", Number: 7, Author: "mal", AgeDays: 40,
		Title: "evil \x1b]0;pwned\x07 \x1b[31mred 你好又 end",
	}}
	ctx := renderCtx{styleCtx: styleCtx{&th}, d: &d, grow: 1}

	for _, w := range []int{60, 24, 18} { // wide, cutting mid-title, cutting near 你好
		body := agingCard{}.body(ctx, w, 12, true)
		if strings.Contains(body, "\x1b]") || strings.Contains(body, "\a") {
			t.Errorf("w=%d: raw OSC/BEL reached the render:\n%q", w, body)
		}
		if strings.Contains(body, "pwned") {
			t.Errorf("w=%d: OSC payload survived:\n%q", w, body)
		}
		for _, ln := range strings.Split(plain(body), "\n") {
			if !utf8.ValidString(ln) {
				t.Errorf("w=%d: truncation split UTF-8: %q", w, ln)
			}
			if got := lipgloss.Width(ln); got > w {
				t.Errorf("w=%d: line is %d cells: %q", w, got, ln)
			}
		}
	}

	// The export hands the raw title to export.Table, whose cell() sanitizes;
	// the card itself must not pre-mangle cache data.
	_, rows := agingCard{}.export(ctx)
	if !strings.Contains(rows[0][2], "\x1b") {
		t.Error("export should carry the original title; sanitizing is the table renderer's job")
	}
}

// Export must follow the view: a fullscreen card exports its own table,
// the grid falls back to the team stat lines behind every chart.
func TestChartsExportFollowsView(t *testing.T) {
	th := theme.New(true)
	c := NewCharts(&th, keys.Default())
	c.SetSize(100, 28)
	_ = c.SetData(bigChartData(3))
	w := metrics.LastDays(30, time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC))

	if md := c.Export("acme", w); !strings.Contains(md, "## acme — Last 30 days") ||
		!strings.Contains(md, "| Member |") {
		t.Errorf("grid export should be the team stats table:\n%s", md)
	}

	c.grid.openFull("outcomes")
	md := c.Export("acme", w)
	if !strings.Contains(md, "## Review outcomes — Last 30 days") {
		t.Errorf("fullscreen export missing the card title and window label:\n%s", md)
	}
	if strings.Contains(md, "## acme") {
		t.Errorf("fullscreen export should be the card table, not team stats:\n%s", md)
	}
}

// TestGridNavigationThreeColumns: arrows move within a 3-wide grid.
func TestGridNavigationThreeColumns(t *testing.T) {
	th := theme.New(true)
	c := NewCharts(&th, keys.Default())
	c.SetSize(100, 28)
	_ = c.SetData(bigChartData(5))

	c.HandleKey(press("l"))
	c.HandleKey(press("j"))
	if c.grid.focus != 4 {
		t.Errorf("l+j: focus = %d, want 4", c.grid.focus)
	}
	c.HandleKey(press("j"))
	if c.grid.focus != 7 {
		t.Errorf("j: focus = %d, want 7", c.grid.focus)
	}
	c.HandleKey(press("j")) // 7+3 > 8: clamped
	if c.grid.focus != 7 {
		t.Errorf("j at bottom row: focus = %d, want 7", c.grid.focus)
	}
	c.HandleKey(press("k"))
	c.HandleKey(press("k"))
	if c.grid.focus != 1 {
		t.Errorf("k,k: focus = %d, want 1", c.grid.focus)
	}
	c.HandleKey(press("h"))
	c.HandleKey(press("h"))
	if c.grid.focus != 0 {
		t.Errorf("h,h from the row start: focus = %d, want 0 (edges clamp, no wrap)", c.grid.focus)
	}
}

// Bug: on an 80-column terminal a card cut its headline at the right edge, so
// PR throughput read "76 opene" and the punch card showed 22 for 226 events.
// The numbers are the last 30 days of the seeded demo team.
func TestChartsHeadlinesShortenInsteadOfBeingCut(t *testing.T) {
	d := bigChartData(12) // 102 of its reviewer and author pairs are not zero
	day := d.Buckets[0].Day
	d.Buckets = []metrics.Bucket{{Day: day, Opened: 40, Merged: 30}, {Day: day.AddDate(0, 0, 1), Opened: 36, Merged: 32}}
	d.Rows = []metrics.Row{{Login: "rosa", ReviewsGiven: 150, Approved: 150, CommentsGiven: 558, CommentsRecv: 551}}
	d.Trend[len(d.Trend)-1].Median = 48240 * time.Second
	d.TTFR.Counts = []int{12, 15, 21, 11, 14} // 48 of 73 within a day
	d.Sizes.Counts = []int{22, 16, 24, 12, 2}
	d.Aging.Total = 17
	d.Punch.Total = 226

	th := theme.New(true)
	for _, tc := range []struct {
		w, h int
		want []string
	}{
		{160, 37, []string{
			"PR throughput 76 opened · 62 merged · per day", "Review outcomes 150 reviews", "Cycle time latest wk p50 13.4h",
			"Who reviews whom 102 active pair(s)", "First review after 65% within a day · n=73", "PR size mostly M · n=76",
			"Comments 558 given · 551 received", "Open PRs now 17 open · oldest 95d", "Activity punch card 226 events · local time"}},
		{120, 33, []string{
			"PR throughput 76 opened · 62 merged", "Review outcomes 150 reviews", "Cycle time latest wk p50 13.4h",
			"Who reviews whom 102 active pair(s)", "First review after 65% within a day", "PR size mostly M · n=76",
			"Comments 558 given · 551 received", "Open PRs now 17 open · oldest 95d", "Activity punch card 226 events"}},
		{100, 27, []string{
			"PR throughput 76 opened", "Review outcomes 150 reviews", "Cycle time latest wk 13.4h",
			"Who reviews whom 102 pair(s)", "First review after 65% in 1d", "PR size mostly M · n=76",
			"Comments 558 given", "Open PRs now 17 open", "Activity punch card 226"}},
		{80, 21, []string{
			"PR throughput per day", "Review outcomes 150", "Cycle time wk 13.4h",
			"Who reviews whom", "First review after", "PR size mostly M",
			"Comments 558 given", "Open PRs now 17 open", "Activity punch card"}},
	} {
		c := NewCharts(&th, keys.Default())
		c.SetSize(tc.w, tc.h)
		_ = c.SetData(d)
		got := headings(c.View())
		got = got[len(got)-len(tc.want):] // the stat tiles are boxes too
		if !slices.Equal(got, tc.want) {
			t.Errorf("%dx%d headings:\n got %q\nwant %q", tc.w, tc.h, got, tc.want)
		}
	}

	// Fullscreen gives the headline the whole line, so nothing is dropped
	// there. The matrix draws its own title line.
	c := NewCharts(&th, keys.Default())
	c.SetSize(80, 21)
	_ = c.SetData(d)
	for key, want := range map[string]string{
		"ttfr":   "First review after  65% within a day · n=73 ",
		"matrix": "Who reviews whom  102 active pair(s) ",
	} {
		c.grid.openFull(key)
		if got := plain(c.View()); !strings.HasPrefix(got, want) {
			t.Errorf("fullscreen %s heading lost part of its headline:\n%s", key, got)
		}
	}
}

// quietDashboard is what the charts page loads for a team with no activity in
// the window and no open PR.
func quietDashboard(t *testing.T) metrics.Dashboard {
	t.Helper()
	sqldb, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqldb.Close()
	teamID, _, err := db.NewStore(sqldb).MirrorTeam(config.Team{
		Name: "platform", Org: "acme",
		Members: []config.Member{{Login: "alice"}, {Login: "bob"}},
		Repos:   []config.Repo{{Owner: "acme", Name: "api"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	d, err := metrics.LoadDashboard(sqldb, metrics.Filter{TeamID: teamID},
		exportWindow, time.Unix(exportWindow.End, 0))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// gridCardText reads card i off the rendered grid: everything between its
// borders, with line breaks and padding folded to single spaces. Every rune
// on an empty charts page is one cell wide, so runes count columns.
func gridCardText(c *Charts, i int) string {
	rowHs, showTiles, _ := c.gridGeometry()
	row, col := c.grid.position(i)
	top := 0
	if showTiles {
		top = tilesH
	}
	for _, h := range rowHs[:row] {
		top += h
	}
	boxW := c.grid.width / len(c.grid.layout[row])
	var words []string
	for _, line := range strings.Split(plain(c.View()), "\n")[top+1 : top+rowHs[row]-1] {
		inner := []rune(line)[col*boxW+1 : (col+1)*boxW-1]
		words = append(words, strings.Fields(string(inner))...)
	}
	return strings.Join(words, " ")
}

// An empty chart card said so in its heading and again in its body, mostly in
// other words ("none open", then "no open PRs in the cache"), a wording bug.
// Comparing all of the card's text catches a repeat in any words, and a
// heading cut off at 80 columns, where nothing else says the card is empty.
func TestEmptyCardMessageShowsOnce(t *testing.T) {
	want := map[string]string{
		"outcomes": "Review outcomes 0 reviews",
		"cycle":    "Cycle time no merges in window",
		"ttfr":     "First review after no reviewed PRs",
		"size":     "PR size no PRs opened",
		"comments": "Comments 0 given · 0 received",
		"aging":    "Open PRs now none open",
		"punch":    "Activity punch card 0 events",
	}
	th := theme.New(true)
	for _, size := range []struct{ w, h int }{{120, 35}, {80, 21}} {
		c := NewCharts(&th, keys.Default())
		c.SetSize(size.w, size.h)
		_ = c.SetData(quietDashboard(t))
		seen := 0
		for i, cd := range c.grid.cards {
			msg, ok := want[cd.key()]
			if !ok {
				continue // throughput and the matrix draw their zeros
			}
			seen++
			if got := gridCardText(c, i); got != msg {
				t.Errorf("%d×%d grid: %s card reads %q, want %q", size.w, size.h, cd.key(), got, msg)
			}
			c.grid.openFull(cd.key())
			title, body, _ := strings.Cut(plain(c.View()), "\n")
			heading, _, _ := strings.Cut(title, "esc back") // the key hint follows it
			if got := strings.Join(strings.Fields(heading+" "+body), " "); got != msg {
				t.Errorf("%d×%d fullscreen: %s card reads %q, want %q", size.w, size.h, cd.key(), got, msg)
			}
			c.grid.closeFull()
		}
		if seen != len(want) {
			t.Errorf("checked %d cards, want %d", seen, len(want))
		}
	}
}

// press builds the key message the app hands a page for a typed key.
func press(k string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: rune(k[0]), Text: k}
}

// demoCharts is the last 30 days of the seeded demo team, as read off
// seed/testdata/charts-30d.golden.md: its busiest reviewers and commenters,
// every throughput day, every punch-card hour and its oldest open PR.
func demoCharts() metrics.Dashboard {
	d := bigChartData(4)
	day := time.Date(2026, 8, 7, 0, 0, 0, 0, time.UTC)
	opened := []int{4, 0, 0, 2, 1, 2, 3, 1, 1, 1, 3, 1, 1, 4, 5, 1, 0, 1, 3, 1, 11, 7, 3, 0, 1, 1, 1, 10, 2, 2, 0}
	merged := []int{5, 4, 0, 2, 1, 1, 2, 5, 0, 1, 0, 1, 1, 4, 3, 2, 1, 1, 2, 1, 5, 6, 6, 3, 0, 0, 0, 2, 4, 1, 0}
	d.Buckets = nil
	for i := range opened {
		d.Buckets = append(d.Buckets, metrics.Bucket{Day: day.AddDate(0, 0, i), Opened: opened[i], Merged: merged[i]})
	}
	d.Rows = []metrics.Row{
		{Login: "aiko", ReviewsGiven: 11, Approved: 3, Commented: 6, ChangesReq: 2, CommentsGiven: 27, CommentsRecv: 12},
		{Login: "bianca", ReviewsGiven: 7, Approved: 5, Commented: 2, CommentsGiven: 22, CommentsRecv: 11},
		{Login: "alberto", ReviewsGiven: 5, Approved: 4, Commented: 1, CommentsGiven: 15, CommentsRecv: 12},
	}
	d.TTFR.Counts = []int{12, 15, 20, 11, 12}
	d.Punch = metrics.Punch{Max: 11, Total: 234, Counts: [7][24]int{
		{0, 0, 0, 0, 0, 0, 1, 1, 0, 0, 3, 2, 4, 1, 1, 1, 3, 1, 0, 0, 0, 0, 0, 0},
		{1, 0, 1, 0, 0, 1, 0, 2, 1, 3, 0, 2, 1, 2, 2, 0, 0, 0, 0, 0, 1, 0, 1, 0},
		{0, 2, 1, 0, 1, 0, 0, 0, 0, 1, 2, 1, 2, 2, 1, 0, 2, 0, 0, 0, 2, 0, 0, 1},
		{1, 0, 0, 1, 0, 0, 0, 1, 0, 5, 4, 2, 11, 6, 8, 3, 1, 1, 1, 2, 2, 1, 0, 0},
		{2, 7, 0, 2, 1, 1, 1, 2, 5, 5, 6, 3, 8, 5, 2, 2, 3, 1, 1, 2, 1, 1, 4, 3},
		{4, 1, 1, 4, 1, 2, 0, 3, 4, 2, 1, 3, 1, 1, 3, 0, 4, 1, 3, 1, 1, 0, 1, 0},
		{1, 1, 1, 0, 0, 2, 1, 1, 0, 0, 0, 3, 1, 0, 0, 1, 3, 0, 1, 0, 1, 2, 0, 1},
	}}
	return d
}

// Bug: on a narrow terminal a card's body was cut at the right edge. At 80
// columns the punch card's last visible column read 3 for 31, the review
// outcomes legend ended at "commente" and PR throughput lost its newest days;
// at 64 columns two card titles were cut as well.
func TestChartsCardsShortenInsteadOfBeingCut(t *testing.T) {
	th := theme.New(true)
	for _, tc := range []struct {
		w, h int
		want map[string]string // the card's text without its bars
	}{
		{80, 21, map[string]string{
			"throughput": "PR throughput per day ▁▂▁▁▃▄▁·▁▂▁█▅▂·▁▁▁▇▁▁· ▁·▁▁▃▂▁▁▁▁▁▄▄▄▂···▁▃▁· 08/16 09/06",
			"outcomes":   "Review outcomes 23 appr cmnt chgrq aiko 11 bianca 7",
			"punch":      "Activity punch card 0 4 8 12 16 20 All 31 22 58 69 31 23",
		}},
		{80, 37, map[string]string{
			"matrix": "Who reviews whom rev↓ m00 m01 m02 m00 · 1 2 m01 1 · 3 m02 2 3 · m03 3 0 1 … 1 more in fullscreen",
			"punch": "Activity punch card 0 4 8 12 16 20 Mon · 2 5 7 4 · Tue 2 3 6 5 · 2 Wed 3 1 4 5 2 3 " +
				"Thu 2 1 11 28 5 3 Fri 11 5 19 17 7 9 Sat 10 6 10 5 9 2 Sun 3 4 3 2 4 4",
		}},
		{64, 21, map[string]string{
			"throughput": "PR throughput ▄▁·▁▂▁█▅▂·▁▁▁▇▁▁· ▂▁▁▁▁▁▄▄▄▂···▁▃▁· 08/21 09/06",
			"outcomes":   "Review outcomes aiko 11 bianca 7 alberto 5",
			"ttfr":       "First review <1h 12 <4h 15 <1d 20",
			"punch":      "Punch card 234 0 6 12 18 All 40 71 89 34",
		}},
		{64, 37, map[string]string{
			"comments": "Comments 64 given given recv aiko 27 12 bianca 22 11 alberto 15 12",
		}},
	} {
		c := NewCharts(&th, keys.Default())
		c.SetSize(tc.w, tc.h)
		_ = c.SetData(demoCharts())
		c.grow = 1 // a sparkline grows in from nothing
		for i, cd := range c.grid.cards {
			want, ok := tc.want[cd.key()]
			if !ok {
				continue
			}
			got := gridCardText(c, i)
			if cd.key() != "throughput" { // its tallest column is a full block
				got = strings.Join(strings.Fields(strings.ReplaceAll(got, "█", "")), " ")
			}
			if got != want {
				t.Errorf("%d×%d: %s card reads\n got %q\nwant %q", tc.w, tc.h, cd.key(), got, want)
			}
		}
	}
}

// The same bug for a large team over a year, whose long logins and four-digit
// counts took the cells the last digits needed: at 80 columns 1204 reviews
// read 1. No width may cut a count, whatever else the card gives up.
func TestChartsCardsNeverCutACount(t *testing.T) {
	d := demoCharts()
	d.Rows = []metrics.Row{
		{Login: "christopher-oconnell", ReviewsGiven: 1204, Approved: 890, Commented: 250, ChangesReq: 64, CommentsGiven: 2310, CommentsRecv: 1987},
		{Login: "maria-fernandez", ReviewsGiven: 967, Approved: 967, CommentsGiven: 1455, CommentsRecv: 1602},
	}
	d.Trend[len(d.Trend)-1].Median = 2914 * time.Hour // 121.4 days
	d.Matrix.Counts[1][0], d.Matrix.Max = 1033, 1033
	d.TTFR.Counts[0], d.Sizes.Counts[0], d.Aging.Buckets.Counts[0] = 1102, 1350, 1043
	total := 0
	for day := range d.Punch.Counts {
		for hour := range d.Punch.Counts[day] {
			d.Punch.Counts[day][hour] *= 25
			total += d.Punch.Counts[day][hour]
		}
	}
	d.Punch.Total = total
	want := map[string][]string{
		"outcomes": {"1204"}, "cycle": {"121.4d"}, "matrix": {"1033"}, "ttfr": {"1102"},
		"size": {"1350"}, "comments": {"2310", "1987"}, "aging": {"1043"},
	}

	th := theme.New(true)
	for _, h := range []int{21, 37} {
		for w := 52; w <= 120; w++ { // wider cards drop nothing
			c := NewCharts(&th, keys.Default())
			c.SetSize(w, h)
			_ = c.SetData(d)
			c.grow = 1
			rowHs, _, _ := c.gridGeometry()
			for i, cd := range c.grid.cards {
				row, _ := c.grid.position(i)
				cardW, cardH := w/3-4, rowHs[row]-3
				for _, line := range strings.Split(cd.body(c.ctx(), cardW, cardH, false), "\n") {
					if got := lipgloss.Width(line); got > cardW {
						t.Errorf("%d×%d: %s card has %d cells, its line %d: %q", w, h, cd.key(), cardW, got, plain(line))
					}
				}
				words := strings.Fields(gridCardText(c, i))
				for _, n := range want[cd.key()] {
					if !slices.Contains(words, n) {
						t.Errorf("%d×%d: %s card lost %s: %q", w, h, cd.key(), n, words)
					}
				}
				if cd.key() != "punch" {
					continue
				}
				// The hours lead. The first row after them, or the seven days
				// where all are drawn, adds up to every event.
				from, to := slices.Index(words, "Mon"), len(words)
				if all := slices.Index(words, "All"); all >= 0 {
					if from >= 0 {
						to = from
					}
					from = all
				}
				sum := 0
				for _, word := range words[from:to] {
					n, _ := strconv.Atoi(word) // a day's name or a dot adds nothing
					sum += n
				}
				if sum != total {
					t.Errorf("%d×%d: punch card adds up to %d of %d events: %q", w, h, sum, total, words)
				}
			}
		}
	}
}

// Bug: fullscreen sized a row's value at 14 cells, so Cycle time read
// "28.6h (12 merged" at any width and a breakdown of four digits lost its
// last one. A reader pans only what they know is missing.
func TestFullscreenRowsShowTheirWholeValue(t *testing.T) {
	th := theme.New(true)
	d := demoCharts()
	d.Rows[0].ReviewsGiven, d.Rows[0].Approved, d.Rows[0].Commented, d.Rows[0].ChangesReq = 1204, 890, 250, 64
	last := len(d.Trend) - 1
	d.Trend[last].Median, d.Trend[last].Merged = 28*time.Hour+36*time.Minute, 12
	for _, w := range []int{60, 80, 160} {
		c := NewCharts(&th, keys.Default())
		c.SetSize(w, 21)
		_ = c.SetData(d)
		for key, want := range map[string]string{
			"outcomes": "1204 (890/250/64)", "cycle": "28.6h (12 merged)",
		} {
			c.grid.openFull(key)
			if view := plain(c.View()); !strings.Contains(view, want) {
				t.Errorf("%d columns: fullscreen %s lost part of %q:\n%s", w, key, want, view)
			}
		}
	}
}

// outcomesBody is the Review outcomes card of rows, in w cells.
func outcomesBody(rows []metrics.Row, w, h int, full bool) string {
	th := theme.New(true)
	ctx := renderCtx{styleCtx: styleCtx{&th}, d: &metrics.Dashboard{Rows: rows}, grow: 1}
	return plain(outcomesCard{}.body(ctx, w, h, full))
}

// Bug: Review outcomes counted dismissed reviews in its total alone. Four
// approvals, a comment and a dismissed review read 6 (4/1/0), beside a bar one
// review short. Here a review is two cells, and six reviews fill the bar.
func TestReviewOutcomesPartsAddUpToTheTotal(t *testing.T) {
	got := outcomesBody([]metrics.Row{
		{Login: "lucia", ReviewsGiven: 6, Approved: 4, Commented: 1, Dismissed: 1},
		{Login: "wes", ReviewsGiven: 6, Approved: 1, Commented: 4, ChangesReq: 1},
	}, 36, 10, true)
	want := "█ appr  █ cmnt  █ chgrq  █ dism\n" +
		"lucia  ████████ ██ ██ 6 (4/1/0/1)\n" +
		"wes    ██ ████████ ██ 6 (1/4/1/0)"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The same bug on a narrow terminal, where a fourth part needs cells of its
// own: 21 are what a card has at 75 columns, and the fewest that hold the
// legend of a team without dismissed reviews.
func TestReviewOutcomesKeepsEveryPartInANarrowCard(t *testing.T) {
	got := outcomesBody([]metrics.Row{
		{Login: "aiko", ReviewsGiven: 11, Approved: 2, Commented: 6, ChangesReq: 2, Dismissed: 1},
		{Login: "maria-fernandez", ReviewsGiven: 7, Approved: 4, Commented: 1, ChangesReq: 1, Dismissed: 1},
	}, 21, 3, false)
	want := "█appr █cmnt █chg █dis\n" +
		"aiko       █ █ █ █ 11\n" +
		"maria-fer… █ █ █ █ 7"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Bug: the oldest open PR's line was cut at the right edge wherever it ran
// out of cells, its number included.
func TestOldestPRKeepsItsNumber(t *testing.T) {
	th := theme.New(true)
	d := demoCharts()
	d.Aging.Stalest = []metrics.StalePR{{
		Repo: "byte2pixel/gh-statline", Number: 1157, AgeDays: 95, Title: "Shorten Charts headlines",
	}}
	ctx := renderCtx{styleCtx: styleCtx{&th}, d: &d, grow: 1}
	for w, want := range map[int]string{
		60: "95d byte2pixel/gh-statline#1157 Shorten Charts headlines",
		36: "95d byte2pixel/gh-statline#1157 Sho…",
		29: "95d gh-statline#1157 Shorten…",
		21: "95d gh-statline#1157",
		17: "95d gh-stat…#1157",
	} {
		lines := strings.Split(plain(agingCard{}.body(ctx, w, 6, false)), "\n")
		if got := lines[len(lines)-1]; got != want {
			t.Errorf("%d cells: %q, want %q", w, got, want)
		}
	}
}
