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
	for _, answer := range []string{"\x1b[?2026;0$y", "\x1b]11;rgb:1e1e/2f2f/ffff\x1b\\"} {
		for cut := 1; cut < len(answer); cut++ {
			t.Run(fmt.Sprintf("%q", answer[:cut]), func(t *testing.T) {
				t.Parallel()
				in, terminal := io.Pipe()
				go func() {
					for _, part := range []string{answer[:cut], answer[cut:], "q"} {
						_, _ = io.WriteString(terminal, part)
						time.Sleep(150 * time.Millisecond) // past the 50ms Bubble Tea gives an ESC
					}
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
}
