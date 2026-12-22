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

	// The root menu is black and white: it uses the terminal's own colours, so
	// it reads well on dark and light backgrounds.
	Art  lipgloss.Style // background drawings
	Mark lipgloss.Style // the highlighted entry of the menu
}

// NewTheme returns the named theme. Only "default" exists today; unknown names
// fall back to it. With color=false every style is plain, but bold and reverse
// video are kept so selection and titles stay visible (NO_COLOR support).
//
// The palette uses ANSI-256 indexes so it looks reasonable on both dark and
// light terminals: cyan accent, grey for secondary text, and the usual
// green / amber / red traffic-light trio.
func NewTheme(name string, color bool) Theme {
	_ = name // single theme for now
	s := lipgloss.NewStyle
	if !color {
		return Theme{
			Accent:   s().Bold(true),
			Muted:    s(),
			OK:       s(),
			Warn:     s(),
			Danger:   s().Bold(true),
			Border:   s(),
			Title:    s().Bold(true),
			Selected: s().Bold(true).Reverse(true),
			Dim:      s().Faint(true),
			Status:   s(),
			Art:      s().Faint(true),
			Mark:     s().Bold(true).Reverse(true),
		}
	}
	var (
		accent = lipgloss.Color("45")  // cyan
		muted  = lipgloss.Color("245") // grey
		ok     = lipgloss.Color("42")  // green
		warn   = lipgloss.Color("214") // amber
		danger = lipgloss.Color("203") // red
		border = lipgloss.Color("240") // dark grey
	)
	return Theme{
		Accent:   s().Foreground(accent),
		Muted:    s().Foreground(muted),
		OK:       s().Foreground(ok),
		Warn:     s().Foreground(warn),
		Danger:   s().Foreground(danger),
		Border:   s().Foreground(border),
		Title:    s().Foreground(accent).Bold(true),
		Selected: s().Foreground(lipgloss.Color("0")).Background(accent).Bold(true),
		Dim:      s().Foreground(muted).Faint(true),
		Status:   s().Foreground(muted),
		Art:      s().Foreground(border),
		Mark:     s().Bold(true).Reverse(true),
	}
}
