package syncer

// backfill_until must never claim days nobody fetched, and a repo can go
// unsynced for longer than backfill_days: dropped from a team and added back,
// or a small --backfill.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// snapshotDoer serves a repo as it stands at one moment, in a single page.
type snapshotDoer struct {
	nodes []string // newest updatedAt first, as GitHub orders the walk
	open  []string
}

func (d snapshotDoer) DoWithContext(_ context.Context, query string, _ map[string]interface{}, resp interface{}) error {
	if strings.Contains(query, "OpenPRs") {
		return json.Unmarshal([]byte(openList(d.open...)), resp)
	}
	return json.Unmarshal(fmt.Appendf(nil, `{%s, "repository": {"pullRequests": {
		"totalCount": %d,
		"pageInfo": {"hasNextPage": false, "endCursor": ""},
		"nodes": [%s]}}}`, rlBlock("2030-01-01T00:00:00Z"), len(d.nodes), strings.Join(d.nodes, ",")), resp)
}

func TestSyncAfterAPauseLongerThanTheBackfill(t *testing.T) {
	iso := func(daysAgo int) string { return fixedNow.AddDate(0, 0, -daysAgo).Format(time.RFC3339) }
	merged := func(id string, number, created, mergedAgo int) string {
		return strings.Replace(minNode(id, number, iso(created), iso(mergedAgo)),
			`"state": "OPEN"`, fmt.Sprintf(`"state": "MERGED", "mergedAt": %q`, iso(mergedAgo)), 1)
	}
	old := merged("PR_1", 1, 210, 200)
	recent := minNode("PR_3", 3, iso(5), iso(1))

	// The last sync ran 150 days ago with a 120-day backfill, so coverage
	// starts 270 days ago. #2 merged 130 days ago: after that sync, and
	// before the 120-day horizon of the one that follows.
	for name, tc := range map[string]struct{ before, after snapshotDoer }{
		"PR open at the last sync": {
			before: snapshotDoer{nodes: []string{minNode("PR_2", 2, iso(160), iso(155)), old}, open: []string{"PR_2"}},
			after:  snapshotDoer{nodes: []string{recent, merged("PR_2", 2, 160, 130), old}, open: []string{"PR_3"}},
		},
		// No PR means no watermark to walk back to.
		"repo empty at the last sync": {
			before: snapshotDoer{},
			after:  snapshotDoer{nodes: []string{recent, merged("PR_2", 2, 140, 130)}, open: []string{"PR_3"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, target := newTestStore(t)
			sync := func(doer snapshotDoer, daysAgo int) (walked int) {
				t.Helper()
				engine := newEngine(store, doer, Options{BackfillDays: 120, PageSize: 25, Concurrency: 1})
				engine.now = func() time.Time { return fixedNow.AddDate(0, 0, -daysAgo) }
				events := make(chan Event, 32)
				if err := engine.SyncAll(context.Background(), []Target{target}, events); err != nil {
					t.Fatal(err)
				}
				for ev := range events {
					if d, ok := ev.(RepoDone); ok {
						if d.Err != nil {
							t.Fatal(d.Err)
						}
						walked = d.PRs
					}
				}
				return walked
			}
			sync(tc.before, 150)
			walked := sync(tc.after, 0)

			var state string
			if err := store.DB.QueryRow(`SELECT COALESCE(MAX(state), 'missing') FROM pull_requests WHERE number = 2`).Scan(&state); err != nil {
				t.Fatal(err)
			}
			if state != "MERGED" {
				t.Errorf("#2, merged during the pause, is %s in the cache, want MERGED", state)
			}
			// #3 and #2. #1 has not moved since the last sync, so the walk
			// ends before it rather than going down to the floor again.
			if walked != 2 {
				t.Errorf("PRs fetched after the pause = %d, want 2", walked)
			}
			st, err := store.GetSyncState(target.RepoID)
			if err != nil {
				t.Fatal(err)
			}
			if st.BackfillUntil == nil {
				t.Fatal("backfill_until not recorded")
			}
			if want := fixedNow.AddDate(0, 0, -270).Unix(); *st.BackfillUntil != want {
				t.Errorf("backfill_until = %d, want %d (270 days ago)", *st.BackfillUntil, want)
			}
		})
	}
}
