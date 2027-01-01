package app

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/byte2pixel/gh-statline/internal/metrics"
	"github.com/byte2pixel/gh-statline/internal/tui/overlays"
)

// Bug: an 80-column terminal cut the header at the right edge, so its sort
// label read "sort Merg".
func TestHeaderShortensInsteadOfBeingCut(t *testing.T) {
	const tabs = " Statline   1 Team │ 2 Charts │ 3 Trends"
	february := metrics.Range(
		time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC))
	for _, tc := range []struct {
		name     string
		width    int
		team     string
		custom   bool // February instead of the last 30 days
		filtered bool // to acme/api
		want     string
	}{
		{"wide", 110, "demo", false, false, tabs + "  ·  demo  ·  Last 30 days  ·  sort Merged↓"},
		{"narrower gaps", 80, "demo", false, false, tabs + " · demo · Last 30 days · sort Merged↓"},
		{"no sort", 80, "platform-engineering", false, false, tabs + " · platform-engineering · Last 30 days"},
		{"custom range", 80, "demo", true, false, tabs + " · demo · 2026-02-01 → 2026-02-28"},
		{"team name cut", 80, "platform-engineering", false, true, tabs + " · platform-e… · acme/api · Last 30 days"},
		{"both names cut", 80, "demo", true, true, tabs + " · … · acme/a… · 2026-02-01 → 2026-02-28"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps, apiID, _ := multiRepoDeps(t)
			deps.Team.Name = tc.team
			model, _ := New(deps).Update(tea.WindowSizeMsg{Width: tc.width, Height: 24})
			if tc.filtered {
				model, _ = model.Update(overlays.ReposChosenMsg{IDs: []int64{apiID}})
			}
			m := model.(Model)
			if tc.custom {
				m.window = february
			}
			if got := stripANSI(m.headerLine()); got != tc.want {
				t.Errorf("header at %d columns:\n got %q\nwant %q", tc.width, got, tc.want)
			}
		})
	}
}
