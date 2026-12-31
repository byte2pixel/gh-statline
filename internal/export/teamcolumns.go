package export

import (
	"cmp"
	"slices"

	"github.com/byte2pixel/gh-statline/internal/metrics"
)

// TeamColumn is one column of the team table, declared once for everything
// that shows it: the exports, the team page and its status bar.
type TeamColumn struct {
	Column
	Page PageColumn
	// Cell is the column's value for one member. Exports and the team page
	// both read it, and the page sorts by it.
	Cell func(metrics.Row) Cell
}

// PageColumn is how the team page lays a column out.
type PageColumn struct {
	// Key is what config ui.sort stores, so renaming one forgets a saved sort.
	Key   string
	Title string
	Width int
	// Priority decides what a narrow terminal drops: the highest goes first,
	// the leftmost among equals, and 0 never.
	Priority int
	// Order places the column left to right on the page. It is separate from
	// declaration order, which is the order of the exports.
	Order int
}

// teamColumns are declared in export order: append, so existing CSV positions
// do not move (#107). The team page shows the Doc of the sort column (#121);
// the long form of each is the README's "Metric definitions".
//
// The page widths add up to exactly 120 columns at an eleven-character login,
// so a 120-column terminal shows everything, and the two priority 5 columns
// are the first to go below that (#107).
var teamColumns = []TeamColumn{
	{
		Column: Column{Key: "login", Header: "Member",
			Doc: "GitHub login; hidden members and bots are left out of the table"},
		// The page fits this width to the longest login.
		Page: PageColumn{Key: "member", Title: "Member", Width: 12, Priority: 0, Order: 10},
		Cell: func(r metrics.Row) Cell { return Text(r.Login) },
	},
	{
		Column: num("prs_opened", "PRs").
			doc("PRs opened in the window, drafts and closed-unmerged ones included"),
		Page: PageColumn{Key: "prs_opened", Title: "PRs", Width: 5, Priority: 1, Order: 20},
		Cell: func(r metrics.Row) Cell { return Num(r.PRsOpened) },
	},
	{
		Column: num("prs_merged", "Merged").
			doc("PRs by the member merged in the window"),
		Page: PageColumn{Key: "prs_merged", Title: "Merged", Width: 7, Priority: 1, Order: 30},
		Cell: func(r metrics.Row) Cell { return Num(r.PRsMerged) },
	},
	{
		Column: num("reviews_given", "Reviews").
			doc("Reviews on others' PRs; the four review columns add up to it"),
		Page: PageColumn{Key: "reviews", Title: "Rev", Width: 5, Priority: 2, Order: 50},
		Cell: func(r metrics.Row) Cell { return Num(r.ReviewsGiven) },
	},
	{
		Column: num("approved", "Approved").
			doc("Reviews on others' PRs submitted as Approve"),
		Page: PageColumn{Key: "approved", Title: "Appr", Width: 5, Priority: 2, Order: 60},
		Cell: func(r metrics.Row) Cell { return Num(r.Approved) },
	},
	{
		Column: num("commented", "Commented").
			doc("Reviews on others' PRs submitted as Comment; a thread reply is not one"),
		Page: PageColumn{Key: "commented", Title: "Cmnt", Width: 5, Priority: 3, Order: 70},
		Cell: func(r metrics.Row) Cell { return Num(r.Commented) },
	},
	{
		Column: num("changes_requested", "Changes req.").
			doc("Reviews on others' PRs submitted as Request changes"),
		Page: PageColumn{Key: "changes_req", Title: "ChgRq", Width: 6, Priority: 3, Order: 80},
		Cell: func(r metrics.Row) Cell { return Num(r.ChangesReq) },
	},
	{
		Column: num("dismissed", "Dismissed").
			doc("Reviews GitHub later dismissed, usually a push after an approval"),
		Page: PageColumn{Key: "dismissed", Title: "Dism", Width: 5, Priority: 4, Order: 90},
		Cell: func(r metrics.Row) Cell { return Num(r.Dismissed) },
	},
	{
		Column: num("comments_given", "Comments given").
			doc("Thread and conversation comments on others' PRs, replies included"),
		Page: PageColumn{Key: "c_given", Title: "CGivn", Width: 6, Priority: 4, Order: 130},
		Cell: func(r metrics.Row) Cell { return Num(r.CommentsGiven) },
	},
	{
		Column: num("comments_received", "Comments recv.").
			doc("Comments by others on the member's PRs, bots excluded"),
		Page: PageColumn{Key: "c_recv", Title: "CRecv", Width: 6, Priority: 4, Order: 140},
		Cell: func(r metrics.Row) Cell { return Num(r.CommentsRecv) },
	},
	{
		Column: num("cycle_time_p50_seconds", "Cycle p50").
			doc("Median open-to-merge time of the member's PRs merged in the window"),
		Page: PageColumn{Key: "cycle", Title: "Cycle", Width: 6, Priority: 2, Order: 100},
		Cell: func(r metrics.Row) Cell { return Dur(r.CycleTimeP50) },
	},
	{
		Column: num("ttfr_p50_seconds", "First review p50").
			doc("Median wait for the first review by someone else, PRs opened in window"),
		Page: PageColumn{Key: "ttfr", Title: "TTFR", Width: 6, Priority: 3, Order: 120},
		Cell: func(r metrics.Row) Cell { return Dur(r.TTFRP50) },
	},
	{
		Column: num("size_p50", "Size p50").
			doc("Median lines added plus deleted, PRs opened in the window"),
		Page: PageColumn{Key: "size", Title: "Size", Width: 6, Priority: 4, Order: 150},
		Cell: func(r metrics.Row) Cell { return Size(r.SizeP50) },
	},
	{
		Column: num("approval_to_merge_p50_seconds", "Approval to merge p50").
			doc("Median wait from the last approval to the merge, PRs merged in window"),
		Page: PageColumn{Key: "appr_merge", Title: "A→M", Width: 5, Priority: 5, Order: 110},
		Cell: func(r metrics.Row) Cell { return Dur(r.ApprMergeP50) },
	},
	{
		Column: num("prs_closed_unmerged", "Closed unmerged").
			doc("PRs by the member closed without merging in the window"),
		Page: PageColumn{Key: "abandoned", Title: "Abnd", Width: 5, Priority: 5, Order: 40},
		Cell: func(r metrics.Row) Cell { return Num(r.PRsClosed) },
	},
}

// doc attaches the one-line definition; see Column.Doc.
func (c Column) doc(s string) Column {
	c.Doc = s
	return c
}

// TeamColumns are the team table's columns in the order the page shows them.
func TeamColumns() []TeamColumn {
	out := slices.Clone(teamColumns)
	slices.SortFunc(out, func(a, b TeamColumn) int { return cmp.Compare(a.Page.Order, b.Page.Order) })
	return out
}

// TeamColumnDoc is the definition of a team column by its machine key, or
// empty for a key the table does not have.
func TeamColumnDoc(key string) string {
	for _, c := range teamColumns {
		if c.Key == key {
			return c.Doc
		}
	}
	return ""
}

func teamHeaders() []Column {
	out := make([]Column, len(teamColumns))
	for i, c := range teamColumns {
		out[i] = c.Column
	}
	return out
}

func teamCells(r metrics.Row) []Cell {
	out := make([]Cell, len(teamColumns))
	for i, c := range teamColumns {
		out[i] = c.Cell(r)
	}
	return out
}
