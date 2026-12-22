// Package tui holds the look and feel shared by every interactive screen.
package tui

import "charm.land/lipgloss/v2"

// Theme is the set of styles used by all TUI components. Build it once with
// NewTheme and pass it by value to the View functions.
type Theme struct {
	Accent lipgloss.Style // highlights: focus, active tab, prompt
	Muted  lipgloss.Style // secondary text
	OK     lipgloss.Style // healthy / running
	Warn   lipgloss.Style // attention needed
	Danger lipgloss.Style // errors and destructive actions
	Border lipgloss.Style // frames and separators

	Title    lipgloss.Style // section and modal titles
	Selected lipgloss.Style // the highlighted row in a list
	Dim      lipgloss.Style // de-emphasised text (stopped containers, hints)
	Status   lipgloss.Style // one-line status / message area

	Art  lipgloss.Style // background drawings
	Mark lipgloss.Style // the highlighted entry of the menu
}

// NewTheme returns the named theme. Only "default" exists today; unknown names
// fall back to it.
//
// The interface is black and white. Text uses the terminal's own colour, so it
// reads well on dark and light backgrounds; two greys push secondary text and
// frames back; bold and reverse video mark what matters. Since no colour says
// "error" or "running", screens must always say it with a word or a shape.
//
// With color=false (NO_COLOR) the greys go too, and the rest stays the same.
func NewTheme(name string, color bool) Theme {
	_ = name // single theme for now
	plain := lipgloss.NewStyle()
	bold := plain.Bold(true)
	mark := bold.Reverse(true)

	muted, frame, art := plain, plain, plain.Faint(true)
	if color {
		muted = plain.Foreground(lipgloss.Color("245"))
		frame = plain.Foreground(lipgloss.Color("240"))
		art = frame
	}
	return Theme{
		Accent:   bold,
		Muted:    muted,
		OK:       plain,
		Warn:     bold,
		Danger:   bold,
		Border:   frame,
		Title:    bold,
		Selected: mark,
		Dim:      muted.Faint(true),
		Status:   muted,
		Art:      art,
		Mark:     mark,
	}
}
