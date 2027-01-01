package pages

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/byte2pixel/gh-statline/internal/metrics"
	"github.com/byte2pixel/gh-statline/internal/tui/theme"
)

// The person page is a pure render of what the app hands it, so every
// number here is pinned by hand and asserted by eye, like the card exports.
var personRow = metrics.Row{
	Login: "alice", PRsOpened: 4, PRsMerged: 3,
	ReviewsGiven: 6, Approved: 3, Commented: 2, ChangesReq: 1,
	CommentsGiven: 7, CommentsRecv: 2, SizeP50: 40,
	CycleTimeP50: 20 * time.Hour, TTFRP50: 2 * time.Hour, ApprMergeP50: 45 * time.Minute,
	PRsClosed: 1, // of 4 resolved: 25%
}

func personRepos() []metrics.RepoBreakdown {
	return []metrics.RepoBreakdown{
		{Repo: "acme/api", PRsOpened: 3, PRsMerged: 2, ReviewsGiven: 4, CommentsGiven: 5},
		{Repo: "acme/web", PRsOpened: 1, PRsMerged: 1, ReviewsGiven: 2, CommentsGiven: 2},
	}
}

// activity is n days of a small repeating pulse.
func activity(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = float64(i % 4)
	}
	return out
}

func newTestPerson(w, h, days int) *Person {
	th := theme.New(true)
	p := NewPerson(&th)
	p.SetSize(w, h)
	p.SetData("alice", personRow, personRepos(), activity(days))
	return p
}

// The page renders nothing until it has both a size and a member, in
// either order. The app sizes every page up front and loads the member on
// drill-down, but a resize can land in between.
func TestPersonViewEmptyUntilSizedAndLoaded(t *testing.T) {
	th := theme.New(true)
	p := NewPerson(&th)
	if p.View() != "" {
		t.Fatal("a bare page rendered something")
	}
	p.SetData("alice", personRow, personRepos(), activity(30))
	if p.View() != "" {
		t.Error("data without a size rendered")
	}
	p.SetSize(100, 20)
	if !strings.Contains(plain(p.View()), "alice") {
		t.Error("sized and loaded, the page did not render the member")
	}

	q := NewPerson(&th)
	q.SetSize(100, 20)
	if q.View() != "" {
		t.Error("a size without a member rendered")
	}
}

// The sparkline gives every bar the same whole number of cells, as many as the
// width less a margin holds but no more than four, so short windows get wider
// bars. A bar that adds up days takes one. It is never given under ten cells.
func TestPersonSparklineWidth(t *testing.T) {
	for _, tc := range []struct {
		w, days, want int
	}{
		{100, 30, 90}, // three cells per day in width - 4
		{100, 60, 60}, // one: two would take 120
		{80, 91, 46},  // two days a bar
		{12, 30, 10},  // floor, from a narrow terminal
		{100, 3, 12},  // capped at four cells per day
	} {
		p := newTestPerson(tc.w, 20, tc.days)
		spark := strings.Join(p.spark, "\n")
		if got := lipgloss.Width(spark); got != tc.want {
			t.Errorf("width %d, %d days: sparkline width = %d, want %d", tc.w, tc.days, got, tc.want)
		}
		if got := lipgloss.Height(spark); got != personSparkH {
			t.Errorf("width %d, %d days: sparkline is %d rows, want %d", tc.w, tc.days, got, personSparkH)
		}
	}
}

// Bug: the sparkline drew a cell per day and dropped the oldest days past its
// width without saying so: of 90 days, a 64-column terminal showed the newest
// 60. Where the days outnumber the cells a bar now adds up several, and the
// caption says how many.
func TestPersonActivityCoversTheWholeWindow(t *testing.T) {
	// 91 calendar days is the 90-day preset, 366 a custom range.
	for _, days := range []int{8, 31, 91, 366} {
		for w := 64; w <= 160; w++ {
			p := newTestPerson(w, 20, days)
			oldest := make([]float64, days)
			oldest[0] = 1
			p.SetData("alice", personRow, personRepos(), oldest)
			if view := plain(p.View()); !strings.Contains(view, "█") {
				t.Errorf("%d days at %d columns: the oldest day is missing:\n%s", days, w, view)
			}
		}
	}

	for _, tc := range []struct {
		w, days int
		want    string
	}{
		{64, 31, "activity (PRs + reviews per day)"},
		{64, 91, "activity (PRs + reviews per 2 days)"},
		{80, 91, "activity (PRs + reviews per 2 days)"},
		{94, 91, "activity (PRs + reviews per 2 days)"},
		{95, 91, "activity (PRs + reviews per day)"}, // 91 cells and the margin of 4
		{64, 366, "activity (PRs + reviews per 7 days)"},
	} {
		if view := plain(newTestPerson(tc.w, 20, tc.days).View()); !strings.Contains(view, tc.want) {
			t.Errorf("%d days at %d columns: no caption %q:\n%s", tc.days, tc.w, tc.want, view)
		}
	}

	// The newest bar is whole; the oldest holds the day left over.
	bars, per := activityBars([]float64{1, 2, 3, 4, 5}, 3)
	if want := []float64{1, 5, 9}; !slices.Equal(bars, want) || per != 2 {
		t.Errorf("5 days in 3 cells: bars %v of %d days, want %v of 2", bars, per, want)
	}
}

// Bug: with room to spare the sparkline drew its bars at the right end of a
// wider canvas, so 31 blank cells before a 30-day window at 80 columns, and 25
// before a 90-day one at 120, read as quiet days. Every quiet day now shows a
// dot, from the first cell on, and no blank cell is left to stand for one.
func TestPersonQuietDaysAreDotsNotBlanks(t *testing.T) {
	for _, tc := range []struct {
		w, days int
		want    string
	}{
		{80, 31, strings.Repeat("· ", 31)}, // the 30-day preset
		{120, 31, strings.Repeat("·· ", 31)},
		{120, 91, strings.Repeat("·", 91)}, // the 90-day preset
		{80, 91, strings.Repeat("·", 46)},  // two days a bar
		{80, 8, strings.Repeat("··· ", 8)}, // the 7-day preset
		{80, 1, "···"},
	} {
		p := newTestPerson(tc.w, 20, tc.days)
		p.SetData("alice", personRow, personRepos(), make([]float64, tc.days))
		// the chart's last row, under the name, two stat lines and the caption
		got := strings.TrimRight(strings.Split(plain(p.View()), "\n")[3+personSparkH], " ")
		if want := strings.TrimRight(tc.want, " "); got != want {
			t.Errorf("%d quiet days at %d columns:\n got %q\nwant %q", tc.days, tc.w, got, want)
		}
	}
}

// The frame is exactly the height it was given: four header lines (the
// name, the counts, the timings, the sparkline caption), the sparkline,
// and a table that takes the rest. Under eleven rows the table's three-row
// floor wins and the page is eleven rows, the documented minimum.
func TestPersonFrameFitsHeight(t *testing.T) {
	for _, tc := range []struct{ h, want int }{
		{40, 40}, {20, 20}, {12, 12}, {11, 11},
		{10, 11}, {9, 11}, {3, 11},
	} {
		view := newTestPerson(100, tc.h, 30).View()
		if got := lipgloss.Height(view); got != tc.want {
			t.Errorf("height %d: frame is %d rows, want %d", tc.h, got, tc.want)
		}
		if got := lipgloss.Width(view); got > 100 {
			t.Errorf("height %d: frame is %d cols wide, budget 100", tc.h, got)
		}
	}
}

// The stat line, the sparkline caption, and the repo table print the
// fixture's numbers in the fixture's order.
func TestPersonRendersStatsAndRepoTable(t *testing.T) {
	view := plain(newTestPerson(100, 20, 30).View())
	for _, want := range []string{
		"alice",
		"PRs 4 opened · 3 merged   reviews 6 (3✓ 2💬 1±)   comments 7 given / 2 received",
		"cycle 20.0h · first review 2.0h · appr→merge 45m   abandoned 1 (25%)",
		"activity (PRs + reviews per day)",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}

	lines := strings.Split(view, "\n")
	row := func(repo string) []string {
		t.Helper()
		for _, l := range lines {
			if strings.Contains(l, repo) {
				return strings.Fields(l)
			}
		}
		t.Fatalf("no row for %s:\n%s", repo, view)
		return nil
	}
	header := row("Repo")
	if want := []string{"Repo", "PRs", "Merged", "Reviews", "Comments"}; !slices.Equal(header, want) {
		t.Errorf("table header = %q, want %q", header, want)
	}
	if got, want := row("acme/api"), []string{"acme/api", "3", "2", "4", "5"}; !slices.Equal(got, want) {
		t.Errorf("acme/api row = %q, want %q", got, want)
	}
	if got, want := row("acme/web"), []string{"acme/web", "1", "1", "2", "2"}; !slices.Equal(got, want) {
		t.Errorf("acme/web row = %q, want %q", got, want)
	}
}

// Bug: the stat line counted a dismissed review in the total and named it
// nowhere, so 6 read (3✓ 0💬 2±). Naming it takes cells an 80-column terminal
// lacks, and a line cut at the edge would show 2 comments received for 28.
func TestPersonNamesDismissedReviews(t *testing.T) {
	row := metrics.Row{
		Login: "liam", PRsOpened: 4, PRsMerged: 4, ReviewsGiven: 6, Approved: 3, ChangesReq: 2, Dismissed: 1,
		CommentsGiven: 13, CommentsRecv: 28,
	}
	for w, want := range map[int]string{
		88: "PRs 4 opened · 4 merged   reviews 6 (3✓ 0💬 2± 1 dism)   comments 13 given / 28 received",
		80: "PRs 4 · 4 merged   reviews 6 (3✓ 0💬 2± 1 dism)   comments 13 given / 28 recv",
	} {
		p := newTestPerson(w, 20, 30)
		p.SetData("liam", row, personRepos(), activity(30))
		if got := strings.TrimRight(strings.Split(plain(p.View()), "\n")[1], " "); got != want {
			t.Errorf("%d columns:\n got %q\nwant %q", w, got, want)
		}
	}
}

// liamRow is the demo member whose numbers a 64-column terminal cut; busyRow
// has counts that cut on an 80-column one too.
var (
	liamRow = metrics.Row{
		Login: "liam", PRsOpened: 4, PRsMerged: 4, ReviewsGiven: 6, Approved: 4, ChangesReq: 2,
		CommentsGiven: 13, CommentsRecv: 28,
		CycleTimeP50: 1356 * time.Minute, TTFRP50: 149 * time.Hour, ApprMergeP50: 2 * time.Hour,
	}
	busyRow = metrics.Row{
		Login: "busy", PRsOpened: 1234, PRsMerged: 1100,
		ReviewsGiven: 456, Approved: 300, Commented: 100, ChangesReq: 50, Dismissed: 6,
		CommentsGiven: 1234, CommentsRecv: 2345,
		CycleTimeP50: 2952 * time.Hour, TTFRP50: 149 * time.Hour, ApprMergeP50: 35 * time.Hour,
		PRsClosed: 134, // of 1234 resolved: 11%
	}
)

// Bug: on a 64-column terminal the edge cut the stat lines and the repo table,
// so 28 comments received read 2 and the Comments column was gone. From 40
// columns up every number is whole, and what gives way is words and rows.
func TestPersonNeverCutsANumber(t *testing.T) {
	repos := []metrics.RepoBreakdown{
		{Repo: "christopher-oconnell/statline-web", PRsOpened: 1111, PRsMerged: 2222, ReviewsGiven: 3333, CommentsGiven: 44444},
	}
	for _, tc := range []struct {
		row   metrics.Row
		parts []string
	}{
		{liamRow, []string{
			"4 merged", "reviews 6 (4✓ 0💬 2±)", "comments 13 given / 28 rec",
			"cycle 22.6h", "first review 6.2d", "appr→merge 2.0h", "abandoned 0 (0%)",
		}},
		{busyRow, []string{
			"1100 merged", "reviews 456 (300✓ 100💬 50± 6 dism)", "comments 1234 given / 2345 rec",
			"cycle 123.0d", "first review 6.2d", "appr→merge 35.0h", "abandoned 134 (11%)",
		}},
	} {
		for w := 40; w <= 160; w++ {
			p := newTestPerson(w, 20, 30)
			p.SetData(tc.row.Login, tc.row, repos, activity(30))
			view := plain(p.View())
			if got := lipgloss.Width(view); got > w {
				t.Errorf("%s at %d columns: the page is %d wide", tc.row.Login, w, got)
			}
			for _, want := range append(tc.parts, "Comments") {
				if !strings.Contains(view, want) {
					t.Errorf("%s at %d columns: no %q:\n%s", tc.row.Login, w, want, view)
				}
			}
			if !regexp.MustCompile(`chr\S*(…|web) +1111 +2222 +3333 +44444`).MatchString(view) {
				t.Errorf("%s at %d columns: the repo row lost a count:\n%s", tc.row.Login, w, view)
			}
		}
	}

	for _, tc := range []struct {
		w    int
		row  metrics.Row
		want []string
	}{
		{72, liamRow, []string{
			"PRs 4 · 4 merged   reviews 6 (4✓ 0💬 2±)   comments 13 given / 28 recv",
			"cycle 22.6h · first review 6.2d · appr→merge 2.0h   abandoned 0 (0%)",
		}},
		{64, liamRow, []string{
			"PRs 4 opened · 4 merged   abandoned 0 (0%)",
			"reviews 6 (4✓ 0💬 2±)   comments 13 given / 28 received",
			"cycle 22.6h · first review 6.2d · appr→merge 2.0h",
		}},
		{64, busyRow, []string{
			"PRs 1234 opened · 1100 merged   abandoned 134 (11%)",
			"reviews 456 (300✓ 100💬 50± 6 dism)",
			"comments 1234 given / 2345 received",
			"cycle 123.0d · first review 6.2d · appr→merge 35.0h",
		}},
	} {
		p := newTestPerson(tc.w, 20, 30)
		p.SetRow(tc.row)
		got := strings.Split(plain(p.View()), "\n")[1 : 1+len(tc.want)]
		for i := range got {
			got[i] = strings.TrimRight(got[i], " ")
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s at %d columns:\n got %q\nwant %q", tc.row.Login, tc.w, got, tc.want)
		}
	}
}

// A stat line more takes its row from the repo table, and under that from the
// sparkline, so the page still fills the height it was given: one row over
// pushes the key help off the screen. The app replaces the headline alone when
// a reload lands, and that may add the line.
func TestPersonFrameFitsHeightWithMoreStatLines(t *testing.T) {
	for _, h := range []int{11, 12, 13, 14, 20, 40} {
		p := newTestPerson(64, h, 30)
		for _, row := range []metrics.Row{liamRow, busyRow, liamRow} {
			p.SetRow(row)
			view := plain(p.View())
			if got := lipgloss.Height(view); got != h {
				t.Errorf("%s at height %d: frame is %d rows:\n%s", row.Login, h, got, view)
			}
			if !strings.Contains(view, "acme/api") {
				t.Errorf("%s at height %d: no repo in view:\n%s", row.Login, h, view)
			}
		}
	}
}

// The export is the member's own document: the login heads it, not the
// team, and the table is the page's repo breakdown.
func TestPersonExportIsTheMemberDoc(t *testing.T) {
	md := newTestPerson(100, 20, 30).Export("acme", exportWindow)
	assertTable(t, md, "alice — Last 30 days",
		[]string{"Repo", "PRs", "Merged", "Reviews", "Comments"},
		[][]string{{"acme/api", "3", "2", "4", "5"}, {"acme/web", "1", "1", "2", "2"}})
	if want := "PRs opened 4 · merged 3 · reviews given 6 (3 approved, 2 commented, 1 changes requested) · comments given 7 / received 2"; !strings.Contains(md, want) {
		t.Errorf("export missing the stat line %q:\n%s", want, md)
	}
	if strings.Contains(md, "## acme") {
		t.Errorf("the team name is not this export's heading:\n%s", md)
	}
}

// The wheel and the table's own keys move the repo cursor; the page claims
// no keys ahead of the global keymap and marks no click zones.
func TestPersonScrollAndKeysMoveTheRepoCursor(t *testing.T) {
	repos := make([]metrics.RepoBreakdown, 12)
	for i := range repos {
		repos[i] = metrics.RepoBreakdown{Repo: fmt.Sprintf("acme/r%02d", i), PRsOpened: 12 - i}
	}
	th := theme.New(true)
	p := NewPerson(&th)
	p.SetSize(100, 12) // a 5-row table: four repos visible at a time
	p.SetData("alice", personRow, repos, activity(30))
	if view := plain(p.View()); !strings.Contains(view, "acme/r00") || strings.Contains(view, "acme/r11") {
		t.Fatalf("expected the first rows and not the last:\n%s", view)
	}

	at := func(step string, want int) {
		t.Helper()
		if got := p.tbl.Cursor(); got != want {
			t.Errorf("after %s: cursor = %d, want %d", step, got, want)
		}
	}
	at("load", 0)
	p.Scroll(3)
	at("wheel down 3", 3)
	p.Scroll(-2)
	at("wheel up 2", 1)
	p.Update(press("j"))
	at("j", 2)
	p.Update(press("k"))
	at("k", 1)
	p.Scroll(100)
	at("wheel past the end", 11)
	if view := plain(p.View()); !strings.Contains(view, "acme/r11") {
		t.Errorf("the table did not follow the cursor to the last repo:\n%s", view)
	}
	p.Scroll(-100)
	at("wheel past the top", 0)

	if p.HandleKey(press("j")) || p.HandleKey(keyEnter) {
		t.Error("the person page claimed a key ahead of the global keymap")
	}
	if cmd := p.HandleClick(tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft}); cmd != nil {
		t.Error("a click on the person page produced a command")
	}
}
