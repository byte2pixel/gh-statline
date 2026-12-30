package metrics

import (
	"testing"

	"github.com/byte2pixel/gh-statline/internal/db"
)

// Coverage is the latest backfill among the repos in scope: before it at
// least one of them has no data, so a period delta or a trend week reaching
// past it would report that repo's missing history as a quiet one. acme/api
// reaches back 200 days and acme/web, the newly added repo, only 10.
func TestCoverageFollowsShallowestRepoInScope(t *testing.T) {
	store, teamID, repoIDs := twoRepoFixture(t)
	api, web := repoIDs["acme/api"], repoIDs["acme/web"]
	now := fixedNow.Unix()
	apiFloor, webFloor := now-200*day, now-10*day

	// One api PR inside the previous 30-day window, so a delta that shows
	// has something to compare against.
	merged := now - 44*day
	if err := store.SavePullRequests([]db.PullRequest{{
		ID: "PREV_API", RepoID: api, Number: 40, Author: "alice", Title: "earlier",
		State: "MERGED", CreatedAt: now - 45*day, MergedAt: &merged, UpdatedAt: merged,
		Additions: 10, Deletions: 2, ChangedFiles: 1,
	}}); err != nil {
		t.Fatal(err)
	}

	synced := func(repoID, floor int64) {
		t.Helper()
		st := db.SyncState{RepoID: repoID, WatermarkUpdated: &now, BackfillUntil: &floor, LastSyncedAt: &now}
		if err := store.SetSyncState(st); err != nil {
			t.Fatal(err)
		}
	}

	type want struct {
		floor      int64 // 0 = unknown
		prevOpened int   // -1 = no period delta
		weeks      int
		opened     int // summed over the plotted weeks
	}
	check := func(name string, f Filter, w want) {
		t.Run(name, func(t *testing.T) {
			floor, ok := CoverageFloor(store.DB, f)
			if ok != (w.floor != 0) || floor != w.floor {
				t.Errorf("CoverageFloor = %d/%v, want %d", floor, ok, w.floor)
			}

			d, err := LoadDashboard(store.DB, f, LastDays(30, fixedNow), fixedNow)
			if err != nil {
				t.Fatal(err)
			}
			if d.Tiles.HasPrev != (w.prevOpened >= 0) {
				t.Errorf("HasPrev = %v, want %v", d.Tiles.HasPrev, w.prevOpened >= 0)
			}
			if want := max(w.prevOpened, 0); d.Tiles.PrevOpened != want {
				t.Errorf("PrevOpened = %d, want %d", d.Tiles.PrevOpened, want)
			}

			tr, err := TrendSeries(store.DB, f, TrendWeeks, fixedNow)
			if err != nil {
				t.Fatal(err)
			}
			if len(tr.Weeks) != w.weeks {
				t.Errorf("trend weeks = %d, want %d", len(tr.Weeks), w.weeks)
			}
			if got := sum(tr.Team.Opened); got != w.opened {
				t.Errorf("trend opened = %d, want %d", got, w.opened)
			}
		})
	}

	// web is on the team but has not synced yet: the team is unknown, a view
	// filtered to api is not.
	synced(api, apiFloor)
	check("unsynced repo, unfiltered", repoFilter(teamID), want{prevOpened: -1})
	check("unsynced repo, filtered out", repoFilter(teamID, api), want{apiFloor, 1, 12, 2})
	check("unsynced repo, filtered to it", repoFilter(teamID, web), want{prevOpened: -1})

	synced(web, webFloor)
	// Ten days back one whole week. Both repos' base PRs were opened ten
	// days ago, before that week starts.
	check("unfiltered", repoFilter(teamID), want{webFloor, -1, 1, 0})
	check("both picked", repoFilter(teamID, api, web), want{webFloor, -1, 1, 0})
	check("deep repo only", repoFilter(teamID, api), want{apiFloor, 1, 12, 2})
	check("shallow repo only", repoFilter(teamID, web), want{webFloor, -1, 1, 0})
}
