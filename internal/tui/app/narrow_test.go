package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
)

// Bug: nothing set a minimum width, so at 40 columns the edge cut a mover's
// -100% to -100. Below minWidth every page gives way to a message that is
// whole itself, and comes back once the terminal is wide enough.
func TestNarrowTerminalShowsAMessageInsteadOfThePage(t *testing.T) {
	const h = 24
	m := New(testDeps(t))
	m = land(m, m.loadData(), m.loadTrends(), m.loadSyncHealth(), m.loadPerson("alice"))
	frame := func(w int) string {
		model, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m = model.(Model)
		return stripANSI(m.View().Content)
	}
	const want = "terminal too narrow (need ≥ 64 columns) resize to see this page"

	for r := range numRoutes {
		m.nav.to(r)
		for _, w := range []int{63, 40, 20} {
			lines := strings.Split(frame(w), "\n")
			if len(lines) != h {
				t.Fatalf("route %d at %d columns: frame is %d rows, want %d", r, w, len(lines), h)
			}
			var words []string
			for _, line := range lines[1 : 1+m.contentHeight()] { // between the header and the status bar
				line = strings.TrimRight(line, " ")
				if lipgloss.Width(line) > w {
					t.Errorf("route %d at %d columns: %q runs past the edge", r, w, line)
				}
				words = append(words, strings.Fields(line)...)
			}
			if got := strings.Join(words, " "); got != want {
				t.Errorf("route %d at %d columns shows %q, want %q", r, w, got, want)
			}
		}
		if f := frame(64); strings.Contains(f, "too narrow") {
			t.Errorf("route %d at 64 columns does not show its page:\n%s", r, f)
		}
	}

	// An overlay takes the keys, so it stays in sight.
	model, _ := m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	m = model.(Model)
	if f := frame(63); !strings.Contains(f, "Switch team") {
		t.Errorf("the open team switcher is gone at 63 columns:\n%s", f)
	}
}
