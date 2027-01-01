package keys

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// typed is what Bubble Tea makes of s when it reads it as keys.
func typed(s string) []tea.Msg {
	var out []tea.Msg
	for _, r := range s {
		switch r {
		case '\x1b':
			out = append(out, tea.KeyPressMsg{Code: tea.KeyEscape})
		case '\a':
			out = append(out, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		default:
			out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
	return out
}

func TestDropReplies(t *testing.T) {
	alt := func(r rune) tea.Msg { return tea.KeyPressMsg{Code: r, Mod: tea.ModAlt} }
	after := func(first tea.Msg, rest string) []tea.Msg { return append([]tea.Msg{first}, typed(rest)...) }

	tests := []struct {
		name string
		in   []tea.Msg
		want string // the keys that get through
	}{
		{"mode report after ESC", typed("\x1b[?2026;0$y"), "esc ["},
		{"mode report after ESC [", after(alt('['), "?2026;0$y"), "alt+["},
		{"mode report cut before its y", after(uv.UnknownEvent("\x1b[?2026;0$"), "y"), ""},
		{"keyboard flags", typed("\x1b[?0u"), "esc ["},
		{"device attributes", typed("\x1b[?62;22;52c"), "esc ["},
		{"color ended by BEL", typed("\x1b]11;rgb:1e1e/2f2f/ffff\a"), "esc ]"},
		{"color ended by ST", append(after(alt(']'), "11;rgb:1e1e/2f2f/ffff"), alt('\\')), "alt+]"},
		{"two in a row", typed("\x1b[?2026;0$y\x1b[?2027;0$y"), "esc [ esc ["},
		{"y after an answer", typed("\x1b[?2026;0$yy"), "esc [ y"},

		{"y after esc", typed("\x1by"), "esc y"},
		{"typing", typed("?2026;0$y"), "? 2 0 2 6 ; 0 $ y"},
		{"a key ends an answer that never came", after(uv.UnknownEvent("\x1b[?20"), "qy"), "q y"},
		{"so does a key without text", []tea.Msg{
			uv.UnknownEvent("\x1b[?2026;0$"), tea.KeyPressMsg{Code: tea.KeyUp}, typed("y")[0],
		}, "up y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filter := DropReplies()
			var got []string
			for _, msg := range tt.in {
				if key, ok := filter(nil, msg).(tea.KeyPressMsg); ok {
					got = append(got, key.String())
				}
			}
			if s := strings.Join(got, " "); s != tt.want {
				t.Errorf("keys = %q, want %q", s, tt.want)
			}
		})
	}
}
