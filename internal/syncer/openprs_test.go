package syncer

// The open-PR aging card must show open pull requests of any age, and the
// walk by updatedAt never reaches one untouched since before the backfill
// horizon.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/byte2pixel/gh-statline/internal/db"
	"github.com/byte2pixel/gh-statline/internal/metrics"
)

// openList renders a whole open-PR listing that fits in one page.
func openList(ids ...string) string {
	nodes := make([]string, len(ids))
	for i, id := range ids {
		nodes[i] = fmt.Sprintf(`{"id": %q}`, id)
	}
	return fmt.Sprintf(`{"rateLimit": {"cost": 1, "remaining": 5000, "resetAt": "2030-01-01T00:00:00Z"},
		"repository": {"pullRequests": {
			"pageInfo": {"hasNextPage": false, "endCursor": ""},
			"nodes": [%s]}}}`, strings.Join(nodes, ","))
}

// agedDoer is a repo with two open PRs, one of them last touched 200 days
// ago. The walk's page lists that one below the stop, so only the open
// listing and the lookup by id can deliver it. The listing runs oldest
// first over two pages, the stale PR on the second.
type agedDoer struct {
	now     time.Time
	listErr error
	quit    context.CancelFunc // set: the user quits during the listing
	asked   [][]string         // ids of each lookup
}

func (d *agedDoer) pr(id string) string {
	iso := func(daysAgo int) string { return d.now.AddDate(0, 0, -daysAgo).Format(time.RFC3339) }
	const empty = `{"totalCount": 0, "pageInfo": {"hasNextPage": false, "endCursor": ""}, "nodes": []}`
	if id == "PR_OLD" {
		return fmt.Sprintf(`{"id": "PR_OLD", "number": 7, "title": "waiting since spring", "state": "OPEN", "isDraft": false,
			"author": {"login": "alice", "__typename": "User"},
			"createdAt": %q, "updatedAt": %q,
			"additions": 40, "deletions": 3, "changedFiles": 4,
			"reviews": {"totalCount": 1, "pageInfo": {"hasNextPage": false, "endCursor": ""}, "nodes": [
				{"id": "RV_old", "author": {"login": "bob", "__typename": "User"},
				 "state": "CHANGES_REQUESTED", "submittedAt": %q, "comments": {"totalCount": 2}}]},
			"comments": %s}`, iso(230), iso(200), iso(200), empty)
	}
	return fmt.Sprintf(`{"id": "PR_LIVE", "number": 3, "title": "long-running", "state": "OPEN", "isDraft": false,
		"author": {"login": "alice", "__typename": "User"},
		"createdAt": %q, "updatedAt": %q,
		"additions": 5, "deletions": 1, "changedFiles": 1,
		"reviews": %s, "comments": %s}`, iso(300), iso(1), empty, empty)
}

func (d *agedDoer) DoWithContext(ctx context.Context, query string, vars map[string]interface{}, resp interface{}) error {
	const rl = `"rateLimit": {"cost": 1, "remaining": 5000, "resetAt": "2030-01-01T00:00:00Z"}`
	var payload string
	switch {
	case strings.Contains(query, "OpenPRs"):
		if d.quit != nil {
			d.quit()
			return ctx.Err()
		}
		if d.listErr != nil {
			return d.listErr
		}
		id, next := "PR_LIVE", `{"hasNextPage": true, "endCursor": "o1"}`
		if vars["cursor"] == "o1" {
			id, next = "PR_OLD", `{"hasNextPage": false, "endCursor": ""}`
		}
		payload = fmt.Sprintf(`{%s, "repository": {"pullRequests": {"pageInfo": %s, "nodes": [{"id": %q}]}}}`, rl, next, id)
	case strings.Contains(query, "PRsByID"):
		ids, _ := vars["ids"].([]string)
		d.asked = append(d.asked, append([]string(nil), ids...))
		var nodes []string
		for _, id := range ids {
			nodes = append(nodes, d.pr(id))
		}
		payload = fmt.Sprintf(`{%s, "nodes": [%s]}`, rl, strings.Join(nodes, ","))
	default:
		payload = fmt.Sprintf(`{%s, "repository": {"pullRequests": {
			"totalCount": 2,
			"pageInfo": {"hasNextPage": false, "endCursor": ""},
			"nodes": [%s, %s]}}}`, rl, d.pr("PR_LIVE"), d.pr("PR_OLD"))
	}
	return json.Unmarshal([]byte(payload), resp)
}

func aging(t *testing.T, store *db.Store) metrics.Aging {
	t.Helper()
	var team int64
	if err := store.DB.QueryRow(`SELECT id FROM teams`).Scan(&team); err != nil {
		t.Fatal(err)
	}
	a, err := metrics.OpenAging(store.DB, metrics.Filter{TeamID: team}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSyncCachesOpenPRsUntouchedSinceBeforeTheHorizon(t *testing.T) {
	store, target := newTestStore(t)
	doer := &agedDoer{now: fixedNow}
	opts := Options{BackfillDays: 30, PageSize: 25, Concurrency: 1}
	if _, repoErr := syncOnce(t, store, target, doer); repoErr != nil {
		t.Fatal(repoErr)
	}

	a := aging(t, store)
	if a.Total != 2 || len(a.Stalest) != 2 || a.Stalest[1].Number != 7 || a.Stalest[1].AgeDays != 230 {
		t.Fatalf("aging = %d open, stalest %+v; want 2 open, #7 second at 230 days", a.Total, a.Stalest)
	}
	// Fetched whole, like a walked PR: the review comes with it.
	if _, reviews := counts(t, store); reviews != 1 {
		t.Fatalf("reviews = %d, want 1 (the old PR's)", reviews)
	}
	// The walk's own bookkeeping does not move: coverage still starts at the
	// horizon, and the watermark is the newest PR's updatedAt.
	st, err := store.GetSyncState(target.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if st.BackfillUntil == nil || *st.BackfillUntil != fixedNow.AddDate(0, 0, -30).Unix() {
		t.Fatalf("backfill_until = %v, want the 30-day horizon", st.BackfillUntil)
	}
	if st.WatermarkUpdated == nil || *st.WatermarkUpdated != fixedNow.AddDate(0, 0, -1).Unix() {
		t.Fatalf("watermark = %v, want PR_LIVE's updatedAt", st.WatermarkUpdated)
	}

	// Only the PR the walk could not reach was looked up, and a cached one is
	// not fetched again.
	if err := newEngine(store, doer, opts).SyncAll(context.Background(), []Target{target}, nil); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"PR_OLD"}}; !reflect.DeepEqual(doer.asked, want) {
		t.Fatalf("lookups over two syncs = %v, want %v", doer.asked, want)
	}
}

// A PR reopened longer ago than the horizon, after a sync had seen it
// closed, sits closed in the cache with nothing left for the walk to report.
func TestSyncRefetchesAnOpenPRCachedAsClosed(t *testing.T) {
	store, target := newTestStore(t)
	closed := fixedNow.AddDate(0, 0, -215).Unix()
	if err := store.SavePullRequests([]db.PullRequest{{
		ID: "PR_OLD", RepoID: target.RepoID, Number: 7, Author: "alice",
		Title: "waiting since spring", State: "CLOSED",
		CreatedAt: fixedNow.AddDate(0, 0, -230).Unix(), UpdatedAt: closed, ClosedAt: &closed,
	}}); err != nil {
		t.Fatal(err)
	}
	if _, repoErr := syncOnce(t, store, target, &agedDoer{now: fixedNow}); repoErr != nil {
		t.Fatal(repoErr)
	}
	if a := aging(t, store); a.Total != 2 || a.Stalest[1].Number != 7 {
		t.Fatalf("aging = %d open, stalest %+v; want the reopened #7 among 2", a.Total, a.Stalest)
	}
}

// The listing runs after the walk is committed: its failure marks the repo
// failing without costing the backfill, and the next run completes it. The
// last sync time and the failure are doctor's "last synced cleanly" and "why
// the last sync failed", so only a whole sync moves them.
func TestFailedOpenListingKeepsTheWalk(t *testing.T) {
	store, target := newTestStore(t)
	doer := &agedDoer{now: fixedNow, listErr: errors.New("listing refused")}
	_, repoErr := syncOnce(t, store, target, doer)
	if repoErr == nil || !strings.Contains(repoErr.Error(), "open PRs of acme/api: listing refused") {
		t.Fatalf("RepoDone.Err = %v, want the listing failure naming the repo", repoErr)
	}
	st, err := store.GetSyncState(target.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if st.WatermarkUpdated == nil || st.BackfillUntil == nil {
		t.Fatalf("walk bookkeeping lost: %+v", st)
	}
	if st.LastSyncedAt != nil {
		t.Fatalf("LastSyncedAt = %d after a failed sync, want never", *st.LastSyncedAt)
	}
	if st.LastError == nil || !strings.Contains(*st.LastError, "listing refused") {
		t.Fatalf("LastError = %v, want the listing failure", st.LastError)
	}

	// Quitting during the next run's listing says nothing new about the repo.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	doer.listErr, doer.quit = nil, cancel
	engine := newEngine(store, doer, Options{BackfillDays: 30, PageSize: 25, Concurrency: 1})
	if err := engine.SyncAll(ctx, []Target{target}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("SyncAll = %v, want context.Canceled", err)
	}
	if st, err = store.GetSyncState(target.RepoID); err != nil {
		t.Fatal(err)
	}
	if st.LastSyncedAt != nil || st.LastError == nil || !strings.Contains(*st.LastError, "listing refused") {
		t.Fatalf("state after quitting = %+v, want the earlier failure and no sync time", st)
	}

	doer.quit = nil
	if _, repoErr := syncOnce(t, store, target, doer); repoErr != nil {
		t.Fatal(repoErr)
	}
	if a := aging(t, store); a.Total != 2 {
		t.Fatalf("after the next sync aging = %d open, want 2", a.Total)
	}
	if st, err = store.GetSyncState(target.RepoID); err != nil {
		t.Fatal(err)
	}
	if st.LastError != nil || st.LastSyncedAt == nil || *st.LastSyncedAt != fixedNow.Unix() {
		t.Fatalf("state after recovery = %+v, want the error cleared and the sync stamped", st)
	}
}
