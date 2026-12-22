package dockerui

import (
	"context"
	"errors"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file holds App, the root model used when the engine is down at
// launch: it shows a wait screen while the engine starts and then hands the
// whole screen (and every message) over to the Panel.

// StartFunc starts the engine and returns once it answers (or failed).
// progress receives Spanish progress messages for the wait screen; each one
// replaces the previous. warn receives a warning that stays on screen under
// the progress (for example, that Docker Desktop will open its window).
type StartFunc func(ctx context.Context, progress, warn func(string)) error

// engineProgressMsg is one progress message of the engine start.
type engineProgressMsg string

// engineWarningMsg is a warning of the engine start; it stays on screen.
type engineWarningMsg string

// engineReadyMsg reports the end of the engine start; err is nil when the
// engine answers.
type engineReadyMsg struct{ err error }

// startHint is shown under a start failure.
const startHint = "Prueba: devutils docker engine start"

// App is the root model while the engine starts: a wait screen, then the
// Panel. Use it through a pointer and call Close when the program ends.
type App struct {
	panel    *Panel
	start    StartFunc
	ctx      context.Context // cancelled by Close or when the user gives up
	cancel   context.CancelFunc
	progress chan tea.Msg // engine progress and warnings, from the start command to Update

	wait    components.WaitScreen
	waiting bool  // the wait screen is shown (starting, or the start failed)
	failed  bool  // the start failed: the screen shows the error
	err     error // why the program ends without a panel (see Err)

	width, height int
}

var _ tea.Model = (*App)(nil)

// progressBuffer is how many progress messages may wait for the screen.
const progressBuffer = 16

// NewApp builds the wait screen in front of panel. start runs from Init.
func NewApp(panel *Panel, start StartFunc) *App {
	ctx, cancel := context.WithCancel(context.Background())
	wait := components.NewWaitScreen("Iniciando Docker…")
	if panel.keys.Menu.Enabled() {
		wait = wait.SetKeys("esc para volver al menú · q para salir")
	}
	return &App{
		panel:    panel,
		start:    start,
		ctx:      ctx,
		cancel:   cancel,
		progress: make(chan tea.Msg, progressBuffer),
		wait:     wait,
		waiting:  true,
		width:    80,
		height:   24,
	}
}

// Err is why the program ended without reaching the panel: the start error
// (exit 1) or context.Canceled when the user quit while waiting (exit 130).
// It is nil once the panel was shown, or if the user went back to the menu.
func (a *App) Err() error { return a.err }

// Close stops a start still in progress and closes the panel.
func (a *App) Close() {
	a.cancel()
	a.panel.Close()
}

// Init animates the spinner, starts the engine and listens to its progress.
func (a *App) Init() tea.Cmd {
	return tea.Batch(a.wait.Init(), a.startEngine(), a.listenProgress())
}

// startEngine runs the StartFunc. Its progress goes through a.progress,
// which is closed when the start ends so listenProgress stops too.
func (a *App) startEngine() tea.Cmd {
	ctx, start, ch := a.ctx, a.start, a.progress
	return func() tea.Msg {
		defer close(ch)
		send := func(msg tea.Msg) {
			select {
			case ch <- msg:
			case <-ctx.Done():
			}
		}
		err := start(ctx,
			func(s string) { send(engineProgressMsg(s)) },
			func(s string) { send(engineWarningMsg(s)) })
		return engineReadyMsg{err: err}
	}
}

// listenProgress waits for the next progress message.
func (a *App) listenProgress() tea.Cmd {
	ch := a.progress
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// Update shows the start's progress until it ends; then every message goes
// to the panel.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if !a.waiting {
		_, cmd := a.panel.Update(msg)
		return a, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.panel.Update(msg) // so the panel has the right size when it shows
	case engineProgressMsg:
		if !a.failed {
			a.wait = a.wait.SetMessage(string(msg))
		}
		return a, a.listenProgress()
	case engineWarningMsg:
		a.wait = a.wait.SetNote(string(msg))
		return a, a.listenProgress()
	case engineReadyMsg:
		if msg.err != nil {
			a.failed, a.err = true, msg.err
			a.wait = a.wait.SetError(msg.err, hintFor(msg.err))
			return a, nil
		}
		a.waiting = false
		return a, a.panel.Init()
	case tea.KeyPressMsg:
		if key.Matches(msg, a.panel.keys.Menu) {
			// Going back is not a failure, even if the start did fail.
			a.err = nil
			a.cancel()
			return a, a.panel.goToMenu()
		}
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			if !a.failed {
				a.err = context.Canceled // gave up while waiting: exit 130
			}
			a.cancel()
			return a, tea.Quit
		}
	default:
		var cmd tea.Cmd
		a.wait, cmd = a.wait.Update(msg) // spinner ticks
		return a, cmd
	}
	return a, nil
}

// hintFor is the recovery hint for a start error. When the engine must be
// started by hand, the error already says how, so no hint is added.
func hintFor(err error) string {
	// These messages already say what to do; starting the engine would
	// not help with a permission problem.
	if errors.Is(err, docker.ErrNeedsManualStart) || errors.Is(err, docker.ErrEnginePermission) {
		return ""
	}
	return startHint
}

// View renders the wait screen under the panel's title, or the panel.
func (a *App) View() tea.View {
	if !a.waiting {
		return a.panel.View()
	}
	t := a.panel.theme
	title := padRight(t.Title.Render("devutils · docker"), a.width)
	v := tea.NewView(title + "\n" + a.wait.View(t, a.width, max(a.height-1, 1)))
	v.AltScreen = true
	return v
}
