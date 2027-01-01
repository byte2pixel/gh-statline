package cmd

import (
	"fmt"
	"io"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// keyLog records the keys a program is handed and quits on q.
type keyLog struct{ keys []string }

func (keyLog) Init() tea.Cmd  { return nil }
func (keyLog) View() tea.View { return tea.NewView("") }
func (m keyLog) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		if key.String() == "q" {
			return m, tea.Quit
		}
		m.keys = append(m.keys, key.String())
	}
	return m, nil
}

// A terminal's answers to what Bubble Tea asks at start come in where the
// keys do. Wherever such an answer pauses, no part of it may act as a key: a
// mode report ends in y, which copies a view.
func TestTerminalAnswersAreNotKeys(t *testing.T) {
	const mode, color = "\x1b[?2026;0$y", "\x1b]11;rgb:1e1e/2f2f/ffff\x1b\\"
	type pausedAnswer struct {
		first, rest string
		pause       time.Duration
	}
	// The second Bubble Tea waits for the rest of an answer runs out.
	tests := []pausedAnswer{{mode[:len(mode)-1], "y", 1500 * time.Millisecond}}
	for _, answer := range []string{mode, color} {
		for cut := 1; cut < len(answer); cut++ { // past the 50ms it gives an ESC
			tests = append(tests, pausedAnswer{answer[:cut], answer[cut:], 150 * time.Millisecond})
		}
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%q for %s", tt.first, tt.pause), func(t *testing.T) {
			t.Parallel()
			in, terminal := io.Pipe()
			go func() {
				_, _ = io.WriteString(terminal, tt.first)
				time.Sleep(tt.pause)
				_, _ = io.WriteString(terminal, tt.rest)
				time.Sleep(150 * time.Millisecond) // an answer without its end would take the q in
				_, _ = io.WriteString(terminal, "q")
			}()
			final, err := newProgram(keyLog{}, tea.WithInput(in), tea.WithOutput(io.Discard)).Run()
			if err != nil {
				t.Fatal(err)
			}
			// ESC, ESC [ and ESC ] are keys until the rest arrives, and
			// none of them copies anything.
			got := slices.DeleteFunc(final.(keyLog).keys, func(k string) bool {
				return slices.Contains([]string{"esc", "[", "]", "alt+[", "alt+]"}, k)
			})
			if len(got) > 0 {
				t.Errorf("keys = %q, want none", got)
			}
		})
	}
}
