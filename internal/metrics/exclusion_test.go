package metrics

import (
	"reflect"
	"testing"
	"time"

	"github.com/byte2pixel/gh-statline/internal/config"
	"github.com/byte2pixel/gh-statline/internal/db"
)

// Exclusion is one rule, enforced once (#106): every entry point reads the
// visible_members and bot_actors views, so a hidden member, a member
// GitHub typed as a Bot, and a member matching an exclude_bots glob leave
// every number, whatever they do. These pins mirror repofilter_test.go:
// one fixture, every entry point, and a snapshot of every dataset before
// and after the excluded actors get busy. The filter carries no matcher:
// the views alone must do it.

// exclusionFixture is alice and bob doing ordinary work, with three
// excluded members on the roster: carol hidden, svc-bot typed Bot, and
// renovate-team matching the default globs. The two bots each own one PR
// far outside every window, so the cache knows them the way a real sync
// would, without any in-window activity.
func exclusionFixture(t *testing.T) (*db.Store, Filter, int64) {
	t.Helper()
	sqldb, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqldb.Close() })
	store := db.NewStore(sqldb)

	teamID, repoIDs, err := store.MirrorTeam(config.Team{
		Name: "t", Org: "acme",
		Members: []config.Member{
			{Login: "alice"}, {Login: "bob"},
			{Login: "carol", Hidden: true},
			{Login: "svc-bot"},
			{Login: "renovate-team"},
		},
		Repos: []config.Repo{{Owner: "acme", Name: "api"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MirrorBotGlobs(config.Default().ExcludeBots); err != nil {
		t.Fatal(err)
	}
	repoID := repoIDs["acme/api"]
	setFloor(t, store, repoID, fixedNow.AddDate(0, 0, -120).Unix())

	now := fixedNow.Unix()
	at := func(d int64) int64 { return now - d }
	i64 := func(v int64) *int64 { return &v }
	if err := store.SavePullRequests([]db.PullRequest{
		exclusionPRA(repoID),
		{
			ID: "PR_B", RepoID: repoID, Number: 2, Author: "bob", Title: "b",
			State: "MERGED", CreatedAt: at(5 * day), MergedAt: i64(at(3 * day)),
			UpdatedAt: at(3 * day), Additions: 50, Deletions: 10, ChangedFiles: 2,
			Reviews: []db.Review{{ID: "RB1", Author: "alice", State: "COMMENTED",
				SubmittedAt: at(4 * day), CommentCount: 1}},
			Comments: []db.IssueComment{{ID: "CB1", Author: "alice", CreatedAt: at(4 * day)}},
		},
		{
			ID: "PR_OLD_SVC", RepoID: repoID, Number: 90, Author: "svc-bot", AuthorIsBot: true,
			Title: "ancient", State: "MERGED", CreatedAt: at(200 * day), MergedAt: i64(at(199 * day)),
			UpdatedAt: at(199 * day), Additions: 1, Deletions: 1, ChangedFiles: 1,
		},
		{
			ID: "PR_OLD_REN", RepoID: repoID, Number: 91, Author: "renovate-team",
			Title: "ancient", State: "MERGED", CreatedAt: at(200 * day), MergedAt: i64(at(199 * day)),
			UpdatedAt: at(199 * day), Additions: 1, Deletions: 1, ChangedFiles: 1,
		},
	}); err != nil {
		t.Fatal(err)
	}
	return store, Filter{TeamID: teamID}, repoID
}

// exclusionPRA is the merged PR alice owns: opened now-10d, merged now-9d,
// one approval from bob at open+12h with two thread comments, one
// conversation comment from bob. Callers append the noise of the excluded
// actors to it.
func exclusionPRA(repoID int64) db.PullRequest {
	now := fixedNow.Unix()
	at := func(d int64) int64 { return now - d }
	merged := at(9 * day)
	return db.PullRequest{
		ID: "PR_A", RepoID: repoID, Number: 1, Author: "alice", Title: "a",
		State: "MERGED", CreatedAt: at(10 * day), MergedAt: &merged,
		UpdatedAt: merged, Additions: 100, Deletions: 20, ChangedFiles: 3,
		Reviews: []db.Review{{ID: "RA1", Author: "bob", State: "APPROVED",
			SubmittedAt: at(10*day) + day/2, CommentCount: 2}},
		Comments: []db.IssueComment{{ID: "CA1", Author: "bob", CreatedAt: at(9 * day)}},
	}
}

// noisyPRA is exclusionPRA with the two bots reviewing and commenting on
// it before bob does: an earlier review that must not become the time to
// first review, and comments that must not be comments alice received.
// One bot also approves an hour before the merge, which must not become
// the approval that dates the approval-to-merge lag.
func noisyPRA(repoID int64) db.PullRequest {
	now := fixedNow.Unix()
	at := func(d int64) int64 { return now - d }
	prA := exclusionPRA(repoID)
	prA.Reviews = append(prA.Reviews,
		db.Review{ID: "RA_svc", Author: "svc-bot", AuthorIsBot: true, State: "COMMENTED",
			SubmittedAt: at(10*day) + 3600, CommentCount: 3},
		db.Review{ID: "RA_ren", Author: "renovate-team", State: "CHANGES_REQUESTED",
			SubmittedAt: at(10*day) + 7200, CommentCount: 2},
		db.Review{ID: "RA_svc_ok", Author: "svc-bot", AuthorIsBot: true, State: "APPROVED",
			SubmittedAt: *prA.MergedAt - 3600},
	)
	prA.Comments = append(prA.Comments,
		db.IssueComment{ID: "CA_svc", Author: "svc-bot", AuthorIsBot: true, CreatedAt: at(9 * day)},
		db.IssueComment{ID: "CA_ren", Author: "renovate-team", CreatedAt: at(9 * day)},
	)
	return prA
}

// snapshot is every dataset the app renders, from every entry point.
type snapshot struct {
	Dash     Dashboard
	Trend    TrendData
	Repos    []RepoBreakdown
	Activity []float64
}

func takeSnapshot(t *testing.T, store *db.Store, f Filter) snapshot {
	t.Helper()
	w := LastDays(30, fixedNow)
	var s snapshot
	var err error
	if s.Dash, err = LoadDashboard(store.DB, f, w, fixedNow); err != nil {
		t.Fatal(err)
	}
	if s.Trend, err = TrendSeries(store.DB, f, TrendWeeks, fixedNow); err != nil {
		t.Fatal(err)
	}
	person, err := LoadPerson(store.DB, f, w, "alice")
	if err != nil {
		t.Fatal(err)
	}
	s.Repos, s.Activity = person.Repos, person.Activity
	return s
}

// addExcludedNoise makes the three excluded members busy: each authors an
// in-window PR (two of them open, for the aging list), each reviews and
// comments on the others, and the two bots review and comment on the PR
// alice owns before bob does. Activity by a hidden member towards a
// visible one is the one thing that still counts;
// TestHiddenMembersStillCountTowardsVisibleOnes adds that separately.
func addExcludedNoise(t *testing.T, store *db.Store, repoID int64) {
	t.Helper()
	now := fixedNow.Unix()
	at := func(d int64) int64 { return now - d }
	i64 := func(v int64) *int64 { return &v }

	if err := store.SavePullRequests([]db.PullRequest{
		noisyPRA(repoID),
		{
			ID: "PR_C", RepoID: repoID, Number: 3, Author: "carol", Title: "hidden work",
			State: "MERGED", CreatedAt: at(6 * day), MergedAt: i64(at(5 * day)),
			UpdatedAt: at(5 * day), Additions: 200, Deletions: 100, ChangedFiles: 4,
			Reviews: []db.Review{
				{ID: "RC1", Author: "svc-bot", AuthorIsBot: true, State: "COMMENTED", SubmittedAt: at(6*day) + 600, CommentCount: 1},
				{ID: "RC2", Author: "renovate-team", State: "APPROVED", SubmittedAt: at(6*day) + 1200, CommentCount: 1},
			},
			Comments: []db.IssueComment{{ID: "CC1", Author: "renovate-team", CreatedAt: at(5 * day)}},
		},
		{
			ID: "PR_D", RepoID: repoID, Number: 4, Author: "svc-bot", AuthorIsBot: true, Title: "bot work",
			State: "MERGED", CreatedAt: at(8 * day), MergedAt: i64(at(7 * day)),
			UpdatedAt: at(7 * day), Additions: 600, Deletions: 300, ChangedFiles: 9,
			Reviews:  []db.Review{{ID: "RD1", Author: "carol", State: "APPROVED", SubmittedAt: at(8*day) + 600, CommentCount: 2}},
			Comments: []db.IssueComment{{ID: "CD1", Author: "carol", CreatedAt: at(7 * day)}},
		},
		{
			ID: "PR_E", RepoID: repoID, Number: 5, Author: "renovate-team", Title: "glob work",
			State: "OPEN", CreatedAt: at(4 * day), UpdatedAt: at(4 * day),
			Additions: 3, Deletions: 2, ChangedFiles: 1,
			Reviews: []db.Review{{ID: "RE1", Author: "carol", State: "COMMENTED", SubmittedAt: at(3 * day), CommentCount: 1}},
		},
		{
			ID: "PR_F", RepoID: repoID, Number: 6, Author: "carol", Title: "hidden and open",
			State: "OPEN", CreatedAt: at(2 * day), UpdatedAt: at(2 * day),
			Additions: 30, Deletions: 2, ChangedFiles: 1,
		},
		{
			ID: "PR_G", RepoID: repoID, Number: 7, Author: "carol", Title: "hidden and abandoned",
			State: "CLOSED", CreatedAt: at(9 * day), ClosedAt: i64(at(3 * day)), UpdatedAt: at(3 * day),
			Additions: 30, Deletions: 2, ChangedFiles: 1,
		},
		{
			ID: "PR_H", RepoID: repoID, Number: 8, Author: "renovate-team", Title: "glob and abandoned",
			State: "CLOSED", CreatedAt: at(9 * day), ClosedAt: i64(at(3 * day)), UpdatedAt: at(3 * day),
			Additions: 3, Deletions: 2, ChangedFiles: 1,
		},
	}); err != nil {
		t.Fatal(err)
	}
}

// Before the noise, the roster reads as the two visible members and the
// numbers are the ones every later assertion compares against.
func TestExclusionFixtureBaseline(t *testing.T) {
	store, f, _ := exclusionFixture(t)
	s := takeSnapshot(t, store, f)

	var logins []string
	for _, r := range s.Dash.Rows {
		logins = append(logins, r.Login)
	}
	if want := []string{"alice", "bob"}; !reflect.DeepEqual(logins, want) {
		t.Fatalf("rows = %q, want %q", logins, want)
	}
	alice := s.Dash.Rows[0]
	if alice.PRsOpened != 1 || alice.PRsMerged != 1 || alice.CommentsRecv != 3 ||
		alice.TTFRP50 != 12*time.Hour || alice.CycleTimeP50 != 24*time.Hour ||
		alice.ApprMergeP50 != 12*time.Hour || alice.PRsClosed != 0 {
		t.Errorf("alice baseline = %+v", alice)
	}
	if s.Dash.Tiles.ApprMerge != 12*time.Hour {
		t.Errorf("team approval-to-merge baseline = %v, want 12h", s.Dash.Tiles.ApprMerge)
	}
	if !s.Dash.Tiles.HasPrev {
		t.Error("120 days of coverage should enable the previous-window tiles")
	}
	if len(s.Trend.Weeks) != TrendWeeks || len(s.Trend.Members) != 2 {
		t.Errorf("trend baseline: %d weeks, %d members", len(s.Trend.Weeks), len(s.Trend.Members))
	}
	// alice's merge is the one approved one, and nothing is abandoned.
	if got := s.Trend.Team.ApprMerge[wk(9)]; got != 12*time.Hour {
		t.Errorf("weekly approval-to-merge baseline = %v, want 12h", got)
	}
	if got := sum(s.Trend.Team.Closed); got != 0 {
		t.Errorf("weekly closed baseline = %d, want 0", got)
	}
	if s.Dash.Aging.Total != 0 {
		t.Errorf("aging baseline lists %d open PRs, want none", s.Dash.Aging.Total)
	}
}

// Every dataset behind every view is identical with the excluded actors
// busy: the team table and its medians, the tiles including the previous
// window, throughput, cycle trend, the TTFR and size distributions, the
// review matrix, the punch card, open-PR aging, the weekly trends with
// every member series, and the person drill-down.
func TestExcludedActorsLeaveEveryNumber(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	before := takeSnapshot(t, store, f)
	addExcludedNoise(t, store, repoID)
	after := takeSnapshot(t, store, f)

	// Field by field over the whole struct, so a new dataset is compared
	// without being listed here.
	bv, av := reflect.ValueOf(before.Dash), reflect.ValueOf(after.Dash)
	for i := range bv.NumField() {
		if was, is := bv.Field(i).Interface(), av.Field(i).Interface(); !reflect.DeepEqual(was, is) {
			t.Errorf("Dashboard.%s moved:\n before %+v\n after  %+v", bv.Type().Field(i).Name, was, is)
		}
	}
	if !reflect.DeepEqual(before.Trend, after.Trend) {
		t.Errorf("trend series moved:\n before %+v\n after  %+v", before.Trend.Team, after.Trend.Team)
	}
	if !reflect.DeepEqual(before.Repos, after.Repos) || !reflect.DeepEqual(before.Activity, after.Activity) {
		t.Errorf("person drill-down moved")
	}
}

// The excluded members are excluded as actors; the roster itself is
// unchanged, and reviews the bots gave leave the matrix rather than
// landing in the (others) column.
func TestExcludedActorsAreNotRowsOrReviewers(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	addExcludedNoise(t, store, repoID)
	s := takeSnapshot(t, store, f)

	for _, r := range s.Dash.Rows {
		if r.Login != "alice" && r.Login != "bob" {
			t.Errorf("%q has a stat line", r.Login)
		}
	}
	for _, m := range s.Trend.Members {
		if m.Login != "alice" && m.Login != "bob" {
			t.Errorf("%q has a trend series", m.Login)
		}
	}
	if !reflect.DeepEqual(s.Dash.Matrix.Logins, []string{"alice", "bob"}) ||
		!reflect.DeepEqual(s.Dash.Matrix.Authors, []string{"alice", "bob"}) {
		t.Errorf("matrix axes = %q x %q, want alice and bob with no (others) column",
			s.Dash.Matrix.Logins, s.Dash.Matrix.Authors)
	}
	for _, p := range s.Dash.Aging.Stalest {
		if p.Author != "alice" && p.Author != "bob" {
			t.Errorf("open PR by %q is in the aging list", p.Author)
		}
	}
}

// A hidden member is hidden, not gone: their comment on a PR a visible
// member owns is still a comment that member received. The same holds
// after the excluded noise, so the two are added together.
func TestHiddenMembersStillCountTowardsVisibleOnes(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	addExcludedNoise(t, store, repoID)
	before := takeSnapshot(t, store, f)

	prA := noisyPRA(repoID)
	prA.Comments = append(prA.Comments,
		db.IssueComment{ID: "CA_carol", Author: "carol", CreatedAt: fixedNow.Unix() - 9*day})
	if err := store.SavePullRequests([]db.PullRequest{prA}); err != nil {
		t.Fatal(err)
	}
	after := takeSnapshot(t, store, f)

	if got, want := after.Dash.Rows[0].CommentsRecv, before.Dash.Rows[0].CommentsRecv+1; got != want {
		t.Errorf("alice.CommentsRecv = %d, want %d (the comment from the hidden member counts)", got, want)
	}
	// Received is the only number that moves; the hidden member gave it,
	// and giving is not counted for them anywhere.
	after.Dash.Rows[0].CommentsRecv = before.Dash.Rows[0].CommentsRecv
	if !reflect.DeepEqual(before.Dash.Rows, after.Dash.Rows) {
		t.Errorf("more than CommentsRecv moved:\n before %+v\n after  %+v", before.Dash.Rows, after.Dash.Rows)
	}
	if !reflect.DeepEqual(before.Trend, after.Trend) {
		t.Errorf("a conversation comment received is not a trend series, yet the trends moved")
	}
}

// A hidden member is a human author: a visible member reviewing their PR
// did real work, and it lands in the (others) column rather than vanishing
// or gaining the hidden member a row.
func TestHiddenAuthorReviewedByVisibleMemberIsOthers(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	before := takeSnapshot(t, store, f)
	if len(before.Dash.Matrix.Authors) != 2 {
		t.Fatalf("baseline matrix authors = %q, want alice and bob only", before.Dash.Matrix.Authors)
	}
	now := fixedNow.Unix()
	merged := now - 5*day
	if err := store.SavePullRequests([]db.PullRequest{{
		ID: "PR_C", RepoID: repoID, Number: 3, Author: "carol", Title: "hidden work",
		State: "MERGED", CreatedAt: now - 6*day, MergedAt: &merged, UpdatedAt: merged,
		Additions: 200, Deletions: 100, ChangedFiles: 4,
		Reviews: []db.Review{{ID: "RC_bob", Author: "bob", State: "APPROVED", SubmittedAt: now - 6*day + 3600}},
	}}); err != nil {
		t.Fatal(err)
	}
	after := takeSnapshot(t, store, f)

	mx := after.Dash.Matrix
	if !reflect.DeepEqual(mx.Logins, []string{"alice", "bob"}) ||
		!reflect.DeepEqual(mx.Authors, []string{"alice", "bob", "(others)"}) {
		t.Fatalf("matrix axes = %q x %q, want alice and bob plus (others)", mx.Logins, mx.Authors)
	}
	if got := mx.Counts[1][2]; got != 1 {
		t.Errorf("bob -> (others) = %d, want 1", got)
	}
	if got, want := after.Dash.Rows[1].ReviewsGiven, before.Dash.Rows[1].ReviewsGiven+1; got != want {
		t.Errorf("bob.ReviewsGiven = %d, want %d (a review on a hidden PR is still a review given)", got, want)
	}
}

// A hidden reviewer is human too: when their review is the earliest, it is
// the time to first review the visible author sees.
func TestHiddenReviewerCanBeTheFirstReview(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	before := takeSnapshot(t, store, f)
	if before.Dash.Rows[0].TTFRP50 != 12*time.Hour {
		t.Fatalf("baseline alice.TTFRP50 = %v, want 12h", before.Dash.Rows[0].TTFRP50)
	}
	prA := exclusionPRA(repoID)
	prA.Reviews = append(prA.Reviews, db.Review{ID: "RA_carol", Author: "carol", State: "COMMENTED",
		SubmittedAt: prA.CreatedAt + 2*3600, CommentCount: 1})
	if err := store.SavePullRequests([]db.PullRequest{prA}); err != nil {
		t.Fatal(err)
	}
	after := takeSnapshot(t, store, f)
	if got := after.Dash.Rows[0].TTFRP50; got != 2*time.Hour {
		t.Errorf("alice.TTFRP50 = %v, want 2h (the hidden reviewer was first)", got)
	}
	if got := after.Dash.TTFR.Counts; !reflect.DeepEqual(got, []int{0, 1, 0, 1, 0}) {
		t.Errorf("TTFR distribution = %v, want [0 1 0 1 0]", got)
	}
}

// A hidden approver is human too: their approval, when it is the last one
// before the merge, is the one that dates the visible author's
// approval-to-merge lag, in the row and in the team tile.
func TestHiddenApproverDatesTheApprovalToMergeLag(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	before := takeSnapshot(t, store, f)
	if before.Dash.Rows[0].ApprMergeP50 != 12*time.Hour {
		t.Fatalf("baseline alice.ApprMergeP50 = %v, want 12h", before.Dash.Rows[0].ApprMergeP50)
	}
	prA := exclusionPRA(repoID)
	prA.Reviews = append(prA.Reviews, db.Review{ID: "RA_carol_ok", Author: "carol", State: "APPROVED",
		SubmittedAt: *prA.MergedAt - 2*3600})
	if err := store.SavePullRequests([]db.PullRequest{prA}); err != nil {
		t.Fatal(err)
	}
	after := takeSnapshot(t, store, f)
	if got := after.Dash.Rows[0].ApprMergeP50; got != 2*time.Hour {
		t.Errorf("alice.ApprMergeP50 = %v, want 2h (the hidden approver was last)", got)
	}
	if got := after.Dash.Tiles.ApprMerge; got != 2*time.Hour {
		t.Errorf("team approval-to-merge = %v, want 2h", got)
	}
	if got := after.Trend.Team.ApprMerge[wk(9)]; got != 2*time.Hour {
		t.Errorf("weekly approval-to-merge = %v, want 2h", got)
	}
	// The lag is the only number that moves: the approval is carol's, and
	// giving it is not counted for her anywhere.
	after.Dash.Rows[0].ApprMergeP50 = before.Dash.Rows[0].ApprMergeP50
	if !reflect.DeepEqual(before.Dash.Rows, after.Dash.Rows) {
		t.Errorf("more than ApprMergeP50 moved:\n before %+v\n after  %+v", before.Dash.Rows, after.Dash.Rows)
	}
}

// A PR whose only review is a bot review has no first review: it drops out
// of the TTFR sample rather than contributing a bot latency.
func TestBotOnlyReviewYieldsNoTTFRSample(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	before := takeSnapshot(t, store, f)
	now := fixedNow.Unix()
	merged := now - 6*day
	if err := store.SavePullRequests([]db.PullRequest{{
		ID: "PR_G", RepoID: repoID, Number: 7, Author: "alice", Title: "bot-reviewed",
		State: "MERGED", CreatedAt: now - 7*day, MergedAt: &merged, UpdatedAt: merged,
		Additions: 30, Deletions: 5, ChangedFiles: 1,
		Reviews: []db.Review{{ID: "RG_svc", Author: "svc-bot", AuthorIsBot: true, State: "APPROVED",
			SubmittedAt: now - 7*day + 60}},
	}}); err != nil {
		t.Fatal(err)
	}
	after := takeSnapshot(t, store, f)
	if got, want := after.Dash.Rows[0].PRsOpened, before.Dash.Rows[0].PRsOpened+1; got != want {
		t.Fatalf("alice.PRsOpened = %d, want %d: the PR itself counts", got, want)
	}
	if got := after.Dash.Rows[0].TTFRP50; got != before.Dash.Rows[0].TTFRP50 {
		t.Errorf("alice.TTFRP50 = %v, want the baseline %v (no human review, no sample)", got, before.Dash.Rows[0].TTFRP50)
	}
	if !reflect.DeepEqual(after.Dash.TTFR, before.Dash.TTFR) {
		t.Errorf("TTFR distribution = %v, want the baseline %v", after.Dash.TTFR.Counts, before.Dash.TTFR.Counts)
	}
	if after.Dash.Tiles.TTFR != before.Dash.Tiles.TTFR {
		t.Errorf("team TTFR tile = %v, want the baseline %v", after.Dash.Tiles.TTFR, before.Dash.Tiles.TTFR)
	}
}

// Self-activity never counts: a review and a comment by the author on their
// own PR, earlier than anyone else, change nothing anywhere.
func TestSelfReviewsAndCommentsLeaveEveryNumber(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	before := takeSnapshot(t, store, f)
	prA := exclusionPRA(repoID)
	prA.Reviews = append(prA.Reviews, db.Review{ID: "RA_self", Author: "alice", State: "COMMENTED",
		SubmittedAt: prA.CreatedAt + 3600, CommentCount: 3})
	prA.Comments = append(prA.Comments, db.IssueComment{ID: "CA_self", Author: "alice", CreatedAt: prA.CreatedAt + 7200})
	if err := store.SavePullRequests([]db.PullRequest{prA}); err != nil {
		t.Fatal(err)
	}
	after := takeSnapshot(t, store, f)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("self-activity moved a number:\n before %+v\n after  %+v", before.Dash.Rows, after.Dash.Rows)
	}
}

// A team whose every member is hidden or a bot has no visible members: each
// entry point answers empty, without error or panic.
func TestNoVisibleMembersIsEmptyNotAnError(t *testing.T) {
	sqldb, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqldb.Close() })
	store := db.NewStore(sqldb)
	teamID, repoIDs, err := store.MirrorTeam(config.Team{
		Name: "ghosts", Org: "acme",
		Members: []config.Member{{Login: "carol", Hidden: true}, {Login: "renovate-team"}},
		Repos:   []config.Repo{{Owner: "acme", Name: "api"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MirrorBotGlobs(config.Default().ExcludeBots); err != nil {
		t.Fatal(err)
	}
	repoID := repoIDs["acme/api"]
	setFloor(t, store, repoID, fixedNow.AddDate(0, 0, -120).Unix())
	now := fixedNow.Unix()
	if err := store.SavePullRequests([]db.PullRequest{{
		ID: "PR_H", RepoID: repoID, Number: 1, Author: "carol", Title: "hidden and open",
		State: "OPEN", CreatedAt: now - 2*day, UpdatedAt: now - 2*day, Additions: 1, Deletions: 1, ChangedFiles: 1,
		Reviews: []db.Review{{ID: "RH", Author: "outsider", State: "APPROVED", SubmittedAt: now - day}},
	}}); err != nil {
		t.Fatal(err)
	}
	s := takeSnapshot(t, store, Filter{TeamID: teamID})
	if len(s.Dash.Rows) != 0 || len(s.Dash.Matrix.Logins) != 0 || len(s.Dash.Matrix.Authors) != 0 ||
		s.Dash.Aging.Total != 0 || s.Dash.Punch.Total != 0 || s.Dash.Sizes.Total() != 0 ||
		s.Dash.Tiles.Cycle != 0 || s.Dash.Tiles.TTFR != 0 || len(s.Trend.Members) != 0 {
		t.Errorf("a team with no visible members still produced data: rows %d, matrix %q, aging %d, punch %d",
			len(s.Dash.Rows), s.Dash.Matrix.Logins, s.Dash.Aging.Total, s.Dash.Punch.Total)
	}
}

// Stated intent: hidden-member visibility is enforced inside PersonRepos and
// PersonActivity, not left to their callers. Each login here has activity in
// the window that an unscoped query would return; sam is not on the roster.
func TestPersonQueriesRefuseExcludedMembers(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	addExcludedNoise(t, store, repoID)
	now := fixedNow.Unix()
	if err := store.SavePullRequests([]db.PullRequest{
		{
			ID: "PR_SAM", RepoID: repoID, Number: 20, Author: "sam", Title: "outside work",
			State: "OPEN", CreatedAt: now - 2*day, UpdatedAt: now - 2*day,
		},
		{
			ID: "PR_BOB", RepoID: repoID, Number: 21, Author: "bob", Title: "reviewed from outside",
			State: "OPEN", CreatedAt: now - 2*day, UpdatedAt: now - day,
			Reviews:  []db.Review{{ID: "RS1", Author: "sam", State: "COMMENTED", SubmittedAt: now - day, CommentCount: 1}},
			Comments: []db.IssueComment{{ID: "CS1", Author: "sam", CreatedAt: now - day}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	for _, login := range []string{"carol", "Carol", "svc-bot", "renovate-team", "sam"} {
		d, err := LoadPerson(store.DB, f, LastDays(30, fixedNow), login)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Repos) != 0 {
			t.Errorf("%s: repo rows %+v, want none", login, d.Repos)
		}
		for day, n := range d.Activity {
			if n != 0 {
				t.Errorf("%s: activity %v on day %d, want a flat line", login, n, day)
			}
		}
	}
}
