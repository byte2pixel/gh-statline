package pages

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/NimbleMarkets/ntcharts/v2/sparkline"

	"github.com/byte2pixel/gh-statline/internal/export"
	"github.com/byte2pixel/gh-statline/internal/metrics"
	"github.com/byte2pixel/gh-statline/internal/text"
	"github.com/byte2pixel/gh-statline/internal/tui/theme"
)

// Person is the drill-down view for one member: headline stats, an activity
// sparkline, and a per-repo breakdown.
type Person struct {
	theme *theme.Theme

	Login    string
	row      metrics.Row
	repos    []metrics.RepoBreakdown
	activity []float64

	head    []string // the stat lines under the name
	spark   sparkline.Model
	barDays int // the days one sparkline bar adds up
	tbl     table.Model

	width, height int
	ready         bool
}

func NewPerson(th *theme.Theme) *Person {
	p := &Person{theme: th}
	p.tbl = table.New(table.WithFocused(true))
	p.tbl.SetStyles(tableStyles(p.theme))
	return p
}

func (p *Person) SetTheme(th *theme.Theme) {
	p.theme = th
	p.tbl.SetStyles(tableStyles(p.theme))
	p.rebuild()
}

func (p *Person) SetSize(w, h int) {
	p.width, p.height = w, h
	p.rebuild()
}

func (p *Person) SetData(login string, row metrics.Row, repos []metrics.RepoBreakdown, activity []float64) {
	p.Login = login
	p.row = row
	p.repos = repos
	p.activity = activity
	p.rebuild()
}

// SetRow replaces the headline alone, under the row's spelling of the login;
// the repo table and activity line have a load of their own.
func (p *Person) SetRow(row metrics.Row) {
	p.Login = row.Login
	p.row = row
	p.rebuild() // the new numbers may take another line
}

const (
	personSparkH = 4
	personSparkW = 10 // the sparkline's least width
	personTableH = 3  // the repo table's least height: its header and one repo
	// personMinH is the least height the page draws in: the name, two stat
	// lines, the caption, the sparkline and the smallest table.
	personMinH = 4 + personSparkH + personTableH

	personRepoW = 32 // the repo column's width where there is room
	statGap     = "   "
)

func (p *Person) rebuild() {
	if p.width <= 0 || p.Login == "" {
		p.ready = false
		return
	}
	p.ready = true

	p.head = p.statLines()
	// A third stat line takes its row from the repo table. On the shortest
	// terminals the table has none to give and the sparkline gives it.
	rest := max(p.height, personMinH) - 1 - len(p.head) - 1 // name, caption
	sparkH := min(max(rest-personTableH, 1), personSparkH)

	room := max(p.width-4, personSparkW)
	bars, barDays := activityBars(p.activity, room)
	p.barDays = barDays
	sw := len(bars) // no blank start, which would read as quiet days
	if barDays == 1 {
		// Up to two cells per day, though a bar takes one: the rest stay blank
		// ahead of the oldest day.
		sw = max(min(room, 2*len(bars)), personSparkW)
	}
	p.spark = sparkline.New(sw, sparkH,
		sparkline.WithStyle(lipgloss.NewStyle().Foreground(p.theme.Primary)))
	p.spark.PushAll(bars)
	p.spark.Draw()

	rows := make([]table.Row, len(p.repos))
	for i, r := range p.repos {
		rows[i] = table.Row{
			r.Repo,
			fmt.Sprintf("%d", r.PRsOpened),
			fmt.Sprintf("%d", r.PRsMerged),
			fmt.Sprintf("%d", r.ReviewsGiven),
			fmt.Sprintf("%d", r.CommentsGiven),
		}
	}
	p.tbl.SetColumns(repoColumns(rows, p.width))
	p.tbl.SetRows(rows)
	p.tbl.SetWidth(p.width)
	p.tbl.SetHeight(max(rest-sparkH, personTableH))
}

// activityBars fits the daily counts into w bars and returns the days each bar
// adds up: the sparkline draws a bar per cell and drops the oldest past its
// width without a word. Bars end at the newest day, so the oldest may add up
// fewer days.
func activityBars(days []float64, w int) (bars []float64, per int) {
	per = max((len(days)+w-1)/w, 1)
	bars = make([]float64, (len(days)+per-1)/per)
	short := len(bars)*per - len(days)
	for i, n := range days {
		bars[(i+short)/per] += n
	}
	return bars, per
}

// repoColumns sizes the repo table for w cells. Only the names give way: a
// count cut short reads as another number. When the names run out of room the
// counts first give up the cells they can spare.
func repoColumns(rows []table.Row, w int) []table.Column {
	cols := []table.Column{
		{Title: "Repo", Width: personRepoW},
		{Title: "PRs", Width: 5},
		{Title: "Merged", Width: 7},
		{Title: "Reviews", Width: 8},
		{Title: "Comments", Width: 9},
	}
	widest := make([]int, len(cols))
	for i, c := range cols {
		widest[i] = text.Width(c.Title)
		for _, r := range rows {
			widest[i] = max(widest[i], text.Width(r[i]))
		}
	}
	room := w - 2*len(cols) // theme.TableCell pads each cell by one on both sides
	for _, c := range cols[1:] {
		room -= c.Width
	}
	if room < min(widest[0], personRepoW) {
		for i := 1; i < len(cols); i++ {
			room += cols[i].Width - widest[i]
			cols[i].Width = widest[i]
		}
	}
	cols[0].Width = max(min(room, personRepoW), 1)
	return cols
}

// Scroll moves the repo table cursor by delta rows (mouse wheel).
func (p *Person) Scroll(delta int) {
	if delta < 0 {
		p.tbl.MoveUp(-delta)
	} else {
		p.tbl.MoveDown(delta)
	}
}

// HandleKey claims no keys ahead of the global keymap; the repo table's
// cursor keys ride the residual Update path after it instead.
func (p *Person) HandleKey(tea.KeyPressMsg) bool { return false }

// HandleClick is a no-op: the person page marks no click zones.
func (p *Person) HandleClick(tea.MouseClickMsg) tea.Cmd { return nil }

// Export renders the member's stats and repo breakdown as Markdown. The
// team name goes unused: the heading is the member's login.
func (p *Person) Export(_ string, w metrics.Window) string {
	return export.Person(p.Login, w, p.row, p.repos)
}

func (p *Person) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	p.tbl, cmd = p.tbl.Update(msg)
	return cmd
}

func (p *Person) View() string {
	if !p.ready {
		return ""
	}
	lines := []string{lipgloss.NewStyle().Bold(true).Foreground(p.theme.Accent).Render(p.Login)}
	for _, l := range p.head {
		lines = append(lines, p.theme.Header.Render(l))
	}
	per := "day"
	if p.barDays > 1 {
		per = fmt.Sprintf("%d days", p.barDays)
	}
	sparkTitle := p.theme.HelpDesc.Render("activity (PRs + reviews per " + per + ")")
	return lipgloss.JoinVertical(lipgloss.Left,
		append(lines, sparkTitle, p.spark.View(), p.tbl.View())...)
}

// statLines words the member's counts and timings for the width. Cut at the
// edge, 28 comments received would read 2, so they shorten or wrap instead.
// Two lines hold them where they can, the timings on their own (#107), since
// every further line costs the repo table a row. Otherwise the abandoned
// count joins the PRs, and the reviews and the timings get a line each, or
// two where one is not enough.
func (p *Person) statLines() []string {
	r := p.row
	prs := fmt.Sprintf("PRs %d opened · %d merged", r.PRsOpened, r.PRsMerged)
	prsShort := fmt.Sprintf("PRs %d · %d merged", r.PRsOpened, r.PRsMerged)
	reviews := fmt.Sprintf("reviews %d (%d✓ %d💬 %d±", r.ReviewsGiven, r.Approved, r.Commented, r.ChangesReq)
	if r.Dismissed > 0 {
		reviews += fmt.Sprintf(" %d dism", r.Dismissed)
	}
	reviews += ")"
	comments := fmt.Sprintf("comments %d given / %d received", r.CommentsGiven, r.CommentsRecv)
	commentsShort := fmt.Sprintf("comments %d given / %d recv", r.CommentsGiven, r.CommentsRecv)
	timings := []string{
		"cycle " + metrics.FmtDur(r.CycleTimeP50),
		"first review " + metrics.FmtDur(r.TTFRP50),
		"appr→merge " + metrics.FmtDur(r.ApprMergeP50),
	}
	abandoned := fmt.Sprintf("abandoned %d", r.PRsClosed)
	if rate := abandonRate(r.PRsClosed, r.PRsMerged); rate != "" {
		abandoned += " (" + rate + ")"
	}

	counts := text.Fit(p.width,
		prs+statGap+reviews+statGap+comments,
		prsShort+statGap+reviews+statGap+commentsShort)
	times := text.Fit(p.width, strings.Join(timings, " · ")+statGap+abandoned)
	if counts != "" && times != "" {
		return []string{counts, times}
	}

	lines := wrapParts(p.width, statGap, prs, abandoned)
	if l := text.Fit(p.width, reviews+statGap+comments, reviews+statGap+commentsShort); l != "" {
		lines = append(lines, l)
	} else {
		lines = append(lines, reviews, comments)
	}
	return append(lines, wrapParts(p.width, " · ", timings...)...)
}

// wrapParts joins parts with sep, starting a new line before a part that
// would run past w cells.
func wrapParts(w int, sep string, parts ...string) []string {
	lines := []string{parts[0]}
	for _, part := range parts[1:] {
		last := len(lines) - 1
		if joined := lines[last] + sep + part; text.Width(joined) <= w {
			lines[last] = joined
		} else {
			lines = append(lines, part)
		}
	}
	return lines
}
