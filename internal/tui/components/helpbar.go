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
func HelpBar(hints []KeyHint, width int, t tui.Theme) string {
	if width <= 0 || len(hints) == 0 {
		return ""
	}
	// Each entry is kept as plain text for measuring and styled text for output.
	var lines []string
	cur, curW := "", 0
	truncated := false
	for i, h := range hints {
		plain := h.Key + " " + h.Label
		styled := t.Accent.Render(h.Key) + " " + t.Muted.Render(h.Label)
		w := lipgloss.Width(plain)
		sepW := 0
		if cur != "" {
			sepW = lipgloss.Width(helpSep)
		}
		// Reserve room for the ellipsis when this is the last allowed line
		// and more hints follow.
		reserve := 0
		if len(lines) == helpMaxLines-1 && i < len(hints)-1 {
			reserve = lipgloss.Width(helpEllipsis) + sepW
		}
		if curW+sepW+w+reserve <= width {
			if cur != "" {
				cur += t.Muted.Render(helpSep)
			}
			cur += styled
			curW += sepW + w
			continue
		}
		if len(lines) == helpMaxLines-1 {
			truncated = true
			break
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		if w > width { // a single hint wider than the screen: cut it
			plain = truncateCells(plain, width)
			styled, w = t.Muted.Render(plain), lipgloss.Width(plain)
		}
		cur, curW = styled, w
	}
	if cur != "" {
		if truncated {
			cur += t.Muted.Render(helpEllipsis)
		}
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n")
}

// truncateCells cuts s to at most width cells, ending in an ellipsis.
func truncateCells(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > width {
		r = r[:len(r)-1]
	}
	return string(r) + helpEllipsis
}
