package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Stated intent: the range picker reads the app's clock seam, not the wall
// clock, so its hints follow Deps.Now.
func TestRangePickerOpensOnTheAppClock(t *testing.T) {
	var m tea.Model = New(testDeps(t))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m, _ = m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})

	view := ansi.Strip(m.View().Content)
	// fixedNow is 2026-03-10.
	for _, want := range []string{"2025-12-10", "2026-03-10"} {
		if !strings.Contains(view, want) {
			t.Errorf("the picker does not hint %s:\n%s", want, view)
		}
	}
}
