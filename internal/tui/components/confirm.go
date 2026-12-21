package components

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// ConfirmResult is the outcome reported by Confirm.Update.
type ConfirmResult int

// Possible outcomes of a Confirm interaction.
const (
	ConfirmPending ConfirmResult = iota // still waiting for an answer
	ConfirmYes
	ConfirmNo
)

// Confirm is a modal yes/no question. Destructive questions (Danger) start with
// "No" focused so a stray Enter never destroys anything.
type Confirm struct {
	Title    string
	Body     []string
	Danger   bool
	focusYes bool
}

// NewConfirm builds a confirmation modal.
func NewConfirm(title string, body []string, danger bool) Confirm {
	return Confirm{Title: title, Body: body, Danger: danger, focusYes: !danger}
}

// Update handles a key press and reports whether the user has answered.
func (c Confirm) Update(msg tea.Msg) (Confirm, ConfirmResult) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return c, ConfirmPending
	}
	switch k.String() {
	case "y", "s":
		return c, ConfirmYes
	case "n", "esc":
		return c, ConfirmNo
	case "left", "right", "tab":
		c.focusYes = !c.focusYes
	case "enter":
		if c.focusYes {
			return c, ConfirmYes
		}
		return c, ConfirmNo
	}
	return c, ConfirmPending
}

// View renders the modal as a bordered box no wider than width.
func (c Confirm) View(t tui.Theme, width int) string {
	titleStyle := t.Title
	if c.Danger {
		titleStyle = t.Danger.Bold(true)
	}
	button := func(label string, focused bool) string {
		s := t.Muted
		if focused {
			s = t.Selected
			if c.Danger && !c.focusYes {
				s = t.Danger.Reverse(true).Bold(true)
			}
		}
		return s.Render(" " + label + " ")
	}
	rows := []string{titleStyle.Render(c.Title), ""}
	rows = append(rows, c.Body...)
	rows = append(rows, "", button("Sí", c.focusYes)+"  "+button("No", !c.focusYes),
		t.Dim.Render("s/y sí · n/esc no · ←/→ cambiar · enter elegir"))

	border := t.Border
	if c.Danger {
		border = t.Danger
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border.GetForeground()).
		Padding(0, 2)
	if width > 4 {
		box = box.MaxWidth(width)
	}
	return box.Render(strings.Join(rows, "\n"))
}
