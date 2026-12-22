package components

import (
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// WaitScreen shows a spinner and a message (for example while the engine
// starts) or, after SetError, the failure with a hint on how to recover.
type WaitScreen struct {
	spinner spinner.Model
	msg     string
	note    string // stays under the message while it changes (see SetNote)
	err     error
	hint    string
	keys    string // the keys that leave the screen, always shown
}

// NewWaitScreen creates a wait screen showing msg.
func NewWaitScreen(msg string) WaitScreen {
	return WaitScreen{spinner: spinner.New(spinner.WithSpinner(spinner.Dot)), msg: msg, keys: "q para salir"}
}

// Init starts the spinner animation.
func (w WaitScreen) Init() tea.Cmd { return w.spinner.Tick }

// Update advances the spinner.
func (w WaitScreen) Update(msg tea.Msg) (WaitScreen, tea.Cmd) {
	var cmd tea.Cmd
	w.spinner, cmd = w.spinner.Update(msg)
	return w, cmd
}

// SetMessage changes the progress message.
func (w WaitScreen) SetMessage(msg string) WaitScreen { w.msg = msg; return w }

// SetNote sets a line shown under the progress message, for a warning that
// must stay visible while the message changes.
func (w WaitScreen) SetNote(note string) WaitScreen { w.note = note; return w }

// SetKeys changes the line that says which keys leave the screen.
func (w WaitScreen) SetKeys(keys string) WaitScreen { w.keys = keys; return w }

// SetError replaces the spinner with err and a recovery hint.
func (w WaitScreen) SetError(err error, hint string) WaitScreen {
	w.err, w.hint = err, hint
	return w
}

// View renders the screen centered in width x height.
func (w WaitScreen) View(t tui.Theme, width, height int) string {
	var body string
	if w.err != nil {
		lines := []string{t.Danger.Render(w.err.Error())}
		if w.hint != "" {
			lines = append(lines, t.Muted.Render(w.hint))
		}
		body = strings.Join(lines, "\n")
	} else {
		body = t.Accent.Render(w.spinner.View()) + " " + w.msg
		if w.note != "" {
			// Wrapped to the screen so a long warning is not cut off.
			body += "\n\n" + t.Warn.Width(max(min(width-4, 72), 20)).Render(w.note)
		}
	}
	body += "\n\n" + t.Dim.Render(w.keys)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, body)
}
