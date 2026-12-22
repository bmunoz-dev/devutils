package tui

import (
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"
)

// The interface is black and white: the terminal's own text colour, two greys
// for what is secondary, bold and reverse video.
func TestTheme_Monochrome(t *testing.T) {
	th := NewTheme("default", true)
	allowed := []color.Color{lipgloss.NoColor{}, lipgloss.Color("240"), lipgloss.Color("245")}
	for name, s := range map[string]lipgloss.Style{
		"Accent": th.Accent, "Muted": th.Muted, "OK": th.OK, "Warn": th.Warn,
		"Danger": th.Danger, "Border": th.Border, "Title": th.Title,
		"Selected": th.Selected, "Dim": th.Dim, "Status": th.Status,
		"Art": th.Art, "Mark": th.Mark,
	} {
		found := false
		for _, c := range allowed {
			found = found || s.GetForeground() == c
		}
		if !found {
			t.Errorf("%s has a coloured foreground: %v", name, s.GetForeground())
		}
		if s.GetBackground() != (lipgloss.NoColor{}) {
			t.Errorf("%s has a background: %v", name, s.GetBackground())
		}
	}
	if !th.Selected.GetReverse() {
		t.Error("the selection needs reverse video: no colour marks it")
	}
	if !th.Danger.GetBold() || !th.Accent.GetBold() {
		t.Error("errors and highlights need bold: no colour marks them")
	}
}
