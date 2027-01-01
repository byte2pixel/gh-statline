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

// Bug: the page behind the message still took the keys, so q went into a
// member search nobody could see and l changed the saved sort.
func TestPageBehindTheNarrowMessageGetsNoKeys(t *testing.T) {
	press := func(m Model, keys string) Model {
		for _, k := range keys {
			model, _ := m.Update(tea.KeyPressMsg{Code: k, Text: string(k)})
			m = model.(Model)
		}
		return m
	}
	resize := func(m Model, w int) Model {
		model, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		return model.(Model)
	}

	m := resize(teamWithRows(t, testDeps(t)), 63)
	sort, login := m.teamStats.SortLabel(), m.teamStats.SelectedLogin()
	model, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m = press(model.(Model), "j")
	if got := m.teamStats.SelectedLogin(); got != login {
		t.Errorf("selected %q after the wheel and j at 63 columns, want %q", got, login)
	}
	m = press(m, "/l-")
	if got := m.teamStats.SortLabel(); got != sort {
		t.Errorf("sort = %q after l and - at 63 columns, want %q", got, sort)
	}
	if !press(m, "q").quitting {
		t.Error("/ then q at 63 columns did not quit")
	}

	// A search already being typed waits for the page to come back.
	m = resize(press(resize(m, 64), "/b"), 63)
	if !press(m, "q").quitting {
		t.Error("q did not quit after the terminal shrank during a search")
	}
	if m = press(resize(m, 64), "o"); m.teamStats.Query() != "bo" {
		t.Errorf("query = %q once the page is back, want bo", m.teamStats.Query())
	}
}
