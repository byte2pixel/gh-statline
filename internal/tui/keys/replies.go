package keys

import (
	"regexp"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// The answers a terminal gives to the questions asked at start: a mode, the
// keyboard flags or the device attributes (CSI ?), and a color (OSC 10 to
// 12). The patterns are this narrow so that a typed key outside them ends the
// match and gets through.
var (
	wholeReply = regexp.MustCompile(`^\x1b(\[\?[\d;]+(\$y|[uc])|\]1[0-2];[^\a\x1b]*(\a|\x1b\\))$`)
	partReply  = regexp.MustCompile(`^\x1b(\[(\?[\d;]{0,32}\$?)?|\](1([0-2](;[rgba:/[:xdigit:]]{0,32}\x1b?)?)?)?)?$`)
)

// DropReplies returns an event filter that keeps a terminal's answer from
// acting as keys. Bubble Tea joins an answer that arrives in parts, but not
// one that pauses right after ESC or ESC [, which are keys too, nor one that
// pauses for over a second. What follows is then read as typing, and a mode
// report ends in y, the key that copies a view.
//
// The ESC itself still gets through: only what follows tells it from the key.
// The filter keeps state, so each program needs its own.
func DropReplies() func(tea.Model, tea.Msg) tea.Msg {
	var seen string // the answer so far, as the terminal sent it
	return func(_ tea.Model, msg tea.Msg) tea.Msg {
		raw, ok := rawInput(msg)
		if !ok {
			return msg
		}
		switch next := seen + raw; {
		case wholeReply.MatchString(next):
			seen = ""
			return nil
		case partReply.MatchString(next):
			seen = next
			if len(next) > len("\x1b[") {
				return nil
			}
		case partReply.MatchString(raw):
			seen = raw
		default:
			seen = ""
		}
		return msg
	}
}

// rawInput is what the terminal sent for msg, or a NUL for a key that no
// answer holds. ok is false for a message that is not such input.
func rawInput(msg tea.Msg) (raw string, ok bool) {
	switch msg := msg.(type) {
	case uv.UnknownEvent: // the start of an answer whose rest did not come
		return string(msg), true
	case tea.KeyPressMsg:
		switch {
		case msg.Text != "":
			return msg.Text, true
		case msg.Code == tea.KeyEscape && msg.Mod == 0:
			return "\x1b", true
		case msg.Mod == tea.ModAlt:
			return "\x1b" + string(msg.Code), true
		case msg.Mod == tea.ModCtrl && msg.Code == 'g':
			return "\a", true
		}
		return "\x00", true
	}
	return "", false
}
