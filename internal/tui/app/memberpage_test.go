package app

import (
	"regexp"
	"slices"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/byte2pixel/gh-statline/internal/db"
	"github.com/byte2pixel/gh-statline/internal/tui/pages"
)

// land delivers what the loads bring back, in the order given. Commands
// those messages start in turn are left alone.
func land(m Model, loads ...tea.Cmd) Model {
	for len(loads) > 0 {
		load := loads[0]
		loads = loads[1:]
		if load == nil {
			continue
		}
		msg := load()
		if batch, ok := msg.(tea.BatchMsg); ok {
			loads = append(slices.Clone(loads), batch...)
			continue
		}
		model, _ := m.Update(msg)
		m = model.(Model)
	}
	return m
}

// threeWindowDeps extends testDeps so that a window of 7, 30 or 90 days holds
// 1, 2 or 3 PRs, all opened by alice: 1, 20 and 60 days ago.
func threeWindowDeps(t *testing.T) Deps {
	t.Helper()
	deps := testDeps(t)
	prs := []db.PullRequest{{ID: "PR_2", Number: 2}, {ID: "PR_3", Number: 3}}
	for i, daysAgo := range []int{20, 60} {
		at := fixedNow.AddDate(0, 0, -daysAgo).Unix()
		prs[i].RepoID, prs[i].Author, prs[i].State = deps.Targets[0].RepoID, "alice", "OPEN"
		prs[i].CreatedAt, prs[i].UpdatedAt = at, at
	}
	if err := deps.Store.SavePullRequests(prs); err != nil {
		t.Fatal(err)
	}
	return deps
}

// choose asks for a member's page and returns its load, still running.
func choose(m Model, login string) (Model, tea.Cmd) {
	model, load := m.Update(pages.MemberChosenMsg{Login: login})
	return model.(Model), load
}

// Bug: a member page opened whenever a load of it finished, so one the user
// had left while it loaded came back.
func TestFinishedLoadLeavesTheRouteAlone(t *testing.T) {
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	window := tea.KeyPressMsg{Code: 'w', Text: "w"}
	charts := tea.KeyPressMsg{Code: '2', Text: "2"}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}

	for _, tc := range []struct {
		name    string
		opening bool // the presses land before the page first opens
		presses []tea.KeyPressMsg
		want    route
	}{
		{"esc twice from sync status", false, []tea.KeyPressMsg{shiftS(), esc, esc}, routeTeam},
		{"window change, esc", false, []tea.KeyPressMsg{window, esc}, routeTeam},
		{"window change, charts", false, []tea.KeyPressMsg{window, charts}, routeCharts},
		{"window change, sync status", false, []tea.KeyPressMsg{window, shiftS()}, routeSyncStatus},
		{"chosen, esc", true, []tea.KeyPressMsg{esc}, routeTeam},
		{"chosen, tab", true, []tea.KeyPressMsg{tab}, routeCharts},
		{"chosen, sync status", true, []tea.KeyPressMsg{shiftS()}, routeSyncStatus},
		{"chosen, sync status and back", true, []tea.KeyPressMsg{shiftS(), esc}, routeTeam},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, load := choose(teamWithRows(t, testDeps(t)), "bob")
			loads := []tea.Cmd{load}
			if !tc.opening {
				if m = land(m, load); m.nav.cur != routePerson {
					t.Fatalf("route = %d after choosing bob, want bob's page", m.nav.cur)
				}
				loads = nil
			}
			for _, press := range tc.presses {
				model, cmd := m.Update(press)
				m = model.(Model)
				loads = append(loads, cmd)
			}
			if m = land(m, loads...); m.nav.cur != tc.want {
				t.Errorf("route = %d once the loads finished, want %d", m.nav.cur, tc.want)
			}
		})
	}
}

// Bug: the page showed whichever member's load finished last, not the member
// chosen last.
func TestMemberPageShowsTheMemberChosenLast(t *testing.T) {
	t.Run("two members chosen", func(t *testing.T) {
		m, alice := choose(teamWithRows(t, testDeps(t)), "alice")
		m, bob := choose(m, "bob")
		if m = land(m, bob, alice); m.nav.cur != routePerson || m.person.Login != "bob" {
			t.Errorf("route %d shows %q, want bob's page", m.nav.cur, m.person.Login)
		}
	})
	t.Run("late reload of the page left before", func(t *testing.T) {
		m, bob := choose(teamWithRows(t, testDeps(t)), "bob")
		m = land(m, bob)
		reload := m.loadPerson(m.person.Login)
		model, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m, alice := choose(model.(Model), "alice")
		if m = land(m, alice, reload); m.nav.cur != routePerson || m.person.Login != "alice" {
			t.Errorf("route %d shows %q, want alice's page", m.nav.cur, m.person.Login)
		}
	})
}

// Bug: a member page showed the repo rows and activity line of an older
// window than the one on screen, when the window changed while a load of the
// page was still running.
func TestMemberPageShowsTheWindowOnScreen(t *testing.T) {
	window := tea.KeyPressMsg{Code: 'w', Text: "w"}
	// alice reviewed nothing, so each PR of hers in the window is a bar of its
	// own on the activity line.
	for _, tc := range []struct {
		name    string
		open    bool  // the page is open before the presses
		presses int   // of w: from 30 days to 90, then to 7
		order   []int // the order the loads finish in
		want    int
	}{
		{"chosen, window change", false, 1, []int{0, 1}, 3},
		{"chosen, window change, older load last", false, 1, []int{1, 0}, 3},
		{"chosen, two window changes, oldest load last", false, 2, []int{2, 1, 0}, 1},
		{"open, two window changes, older load last", true, 2, []int{1, 0}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, load := choose(teamWithRows(t, threeWindowDeps(t)), "alice")
			loads := []tea.Cmd{load}
			if tc.open {
				m, loads = land(m, load), nil
			}
			for range tc.presses {
				model, cmd := m.Update(window)
				m = model.(Model)
				loads = append(loads, cmd)
			}
			for _, i := range tc.order {
				m = land(m, loads[i])
			}

			if m.nav.cur != routePerson {
				t.Fatalf("route = %d once the loads finished, want alice's page", m.nav.cur)
			}
			v := stripANSI(m.person.View())
			if row := repoRow(m, "acme/api"); row == nil || row[1] != strconv.Itoa(tc.want) {
				t.Errorf("repo row = %v, want %d PRs opened\n%s", row, tc.want, v)
			}
			// a bar is four lines tall, and as wide as the window leaves room for
			if bars := len(regexp.MustCompile("█+").FindAllString(v, -1)) / 4; bars != tc.want {
				t.Errorf("activity line has %d bars, want %d\n%s", bars, tc.want, v)
			}
		})
	}
}

// The bug this keeps out: a page that failed to load opening by itself at the
// next window change, which reloads a page still waiting to open.
func TestFailedLoadStopsWaitingForThePage(t *testing.T) {
	m := teamWithRows(t, testDeps(t))
	cache := m.deps.DB
	broken, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	broken.Close()

	m.deps.DB = broken
	m, load := choose(m, "bob")
	if m = land(m, load); m.loadErrs[srcPerson] == nil {
		t.Fatal("the load of a closed cache reported no error")
	}
	m.deps.DB = cache
	model, reload := m.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if m = land(model.(Model), reload); m.nav.cur != routeTeam {
		t.Errorf("route = %d after the window change, want the team table", m.nav.cur)
	}
}
