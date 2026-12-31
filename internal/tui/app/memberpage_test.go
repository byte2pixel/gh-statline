package app

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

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
