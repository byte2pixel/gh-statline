package app

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/byte2pixel/gh-statline/internal/config"
	"github.com/byte2pixel/gh-statline/internal/db"
	"github.com/byte2pixel/gh-statline/internal/tui/overlays"
)

// Bug: the team table, the charts and a member page's headline showed the
// window of whichever dashboard load finished last, not the window on screen.
func TestDashboardShowsTheWindowOnScreen(t *testing.T) {
	window := tea.KeyPressMsg{Code: 'w', Text: "w"}
	m := teamWithRows(t, threeWindowDeps(t))
	m, page := choose(m, "alice")
	m = land(m, page)

	model, ninety := m.Update(window)
	model, seven := model.(Model).Update(window)
	m = land(model.(Model), seven, ninety)

	for name, shown := range map[string]struct {
		view string
		want string // one PR opened in 7 days; 90 days hold three
	}{
		"team table":           {m.teamStats.View(), `alice +1 `},
		"charts":               {m.charts.View(), `PR throughput 1 opened`},
		"member page headline": {m.person.View(), `PRs 1 opened`},
	} {
		if v := stripANSI(shown.view); !regexp.MustCompile(shown.want).MatchString(v) {
			t.Errorf("%s does not match %q for the last 7 days:\n%s", name, shown.want, v)
		}
	}
}

// Bug: choosing a team while the one before it was still loading could leave
// the old team's numbers on screen under the new team's name.
func TestTeamSwitchOutlastsTheOldTeamsLoads(t *testing.T) {
	deps := testDeps(t)
	deps.Team.NoSync = true // the loads are the only thing running
	others := config.Team{
		Name: "others", Org: "acme", NoSync: true,
		Members: []config.Member{{Login: "carol"}},
		Repos:   []config.Repo{{Owner: "acme", Name: "docs"}},
	}
	deps.Cfg.Teams = []config.Team{deps.Team, others}
	_, repoIDs, err := deps.Store.MirrorTeam(others)
	if err != nil {
		t.Fatal(err)
	}
	// Trends show no weeks until every repo is covered: ten weeks for the old
	// team, five for the new one.
	for repoID, daysAgo := range map[int64]int{deps.Targets[0].RepoID: 70, repoIDs["acme/docs"]: 35} {
		synced, floor := fixedNow.Unix(), fixedNow.AddDate(0, 0, -daysAgo).Unix()
		if err := deps.Store.SetSyncState(db.SyncState{
			RepoID: repoID, WatermarkUpdated: &synced, BackfillUntil: &floor, LastSyncedAt: &synced,
		}); err != nil {
			t.Fatal(err)
		}
	}

	model, _ := New(deps).Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m := model.(Model)
	testers := m.Init()
	model, switched := m.Update(overlays.TeamChosenMsg{Name: "others"})
	m = land(model.(Model), switched, testers)

	for name, shown := range map[string]struct{ view, want string }{
		"team table":  {m.teamStats.View(), "carol"},
		"trends":      {m.trends.View(), "5 weeks"},
		"sync status": {m.syncHealth.View(), "acme/docs"},
	} {
		if v := stripANSI(shown.view); !strings.Contains(v, shown.want) {
			t.Errorf("%s lacks %q of the team switched to:\n%s", name, shown.want, v)
		}
	}
}

// The status bar speaks for the newest load too: an older one neither raises
// an error the page has recovered from nor clears the one it shows.
func TestOlderLoadLeavesTheErrorAlone(t *testing.T) {
	broken, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	broken.Close()

	for name, newestFails := range map[string]bool{"older failed": false, "newest failed": true} {
		t.Run(name, func(t *testing.T) {
			m := teamWithRows(t, testDeps(t))
			failing := m
			failing.deps.DB = broken
			older, newest := failing, m
			if newestFails {
				older, newest = m, failing
			}
			late := older.loadData()
			m = land(m, newest.loadData(), late)
			if got := strings.Contains(stripANSI(m.statusLine()), "error: "); got != newestFails {
				t.Errorf("status line %q, want an error: %v", stripANSI(m.statusLine()), newestFails)
			}
		})
	}
}
