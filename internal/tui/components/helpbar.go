package components

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// KeyHint is one "key label" pair shown in the help bar.
type KeyHint struct{ Key, Label string }

const (
	helpSep      = " · "
	helpEllipsis = "…"
	helpMaxLines = 2
)

// HelpBar lays hints out as "key label · key label" in at most two lines of
// width cells. Hints that do not fit are dropped and the last line ends in "…".
// Every returned line is at most width cells wide.
func HelpBar(hints []KeyHint, width int, t tui.Theme) string {
	if width <= 0 || len(hints) == 0 {
		return ""
	}
	sepW := lipgloss.Width(helpSep)
	ellW := lipgloss.Width(helpEllipsis)

	var lines []string
	cur, curW := "", 0
	truncated := false // the last line needs a trailing "…" for dropped hints
	flush := func() { lines = append(lines, cur); cur, curW = "", 0 }

loop:
	for i, h := range hints {
		plain := h.Key + " " + h.Label
		styled := t.Accent.Render(h.Key) + " " + t.Muted.Render(h.Label)
		w := lipgloss.Width(plain)
		more := i < len(hints)-1

		// fits reports whether the hint can be appended to the current line,
		// keeping room for "…" when it is the last allowed line and more follow.
		fits := func() bool {
			sep := 0
			if curW > 0 {
				sep = sepW
			}
			reserve := 0
			if len(lines) == helpMaxLines-1 && more {
				reserve = ellW
			}
			return curW+sep+w+reserve <= width
		}
		if !fits() && curW > 0 {
			if len(lines) == helpMaxLines-1 {
				truncated = true
				break loop
			}
			flush()
		}
		switch {
		case fits():
			if curW > 0 {
				cur += t.Muted.Render(helpSep)
				curW += sepW
			}
			cur += styled
			curW += w
		default:
			// Empty line and the hint alone is too wide: cut it with "…".
			plain = ellipsize(plain, width)
			cur, curW = t.Muted.Render(plain), lipgloss.Width(plain)
			if len(lines) == helpMaxLines-1 {
				break loop // the cut hint already ends in "…"
			}
		}
	}
	if cur != "" {
		if truncated {
			cur += t.Muted.Render(helpEllipsis)
		}
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n")
}

// ellipsize shortens s so it ends in "…" and is at most width cells wide.
func ellipsize(s string, width int) string {
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+lipgloss.Width(helpEllipsis) > width {
		r = r[:len(r)-1]
	}
	return string(r) + helpEllipsis
}
