package dockerui

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file holds the per-container actions of the containers tab: restart,
// stop/start, remove and the interactive shell. Logs and inspect have their
// own files because they are full-screen views.

// modal is a confirmation question shown over the body. While it is open it
// receives every key; onYes builds the command that runs on a "yes", and
// onNo (optional) runs on a "no".
type modal struct {
	confirm components.Confirm
	onYes   func() tea.Cmd
	onNo    func()
}

// containerKeyAction maps a key to the container action it triggers, or ""
// when k is not a container key. The palette uses the same action names.
func (p *Panel) containerKeyAction(k tea.KeyPressMsg) string {
	switch {
	case key.Matches(k, p.keys.Logs):
		return actLogs
	case key.Matches(k, p.keys.Inspect):
		return actInspect
	case key.Matches(k, p.keys.Shell):
		return actShell
	case key.Matches(k, p.keys.Restart):
		return actRestart
	case key.Matches(k, p.keys.StopStart):
		return actToggle
	case key.Matches(k, p.keys.Remove):
		return actRemove
	}
	return ""
}

// containerAction runs a container action, whether it came from a key or
// from the palette.
func (p *Panel) containerAction(action string, c docker.Container) tea.Cmd {
	switch action {
	case actLogs:
		return p.openLogs(c)
	case actInspect:
		return p.openInspect(c)
	case actShell:
		return p.openShell(c)
	case actRestart:
		p.askRestart(c)
	case actToggle:
		return p.toggleRunning(c)
	case actRemove:
		p.askRemove(c)
	}
	return nil
}

// onModalKey feeds a key to the open confirmation and closes it on an answer.
func (p *Panel) onModalKey(k tea.KeyPressMsg) tea.Cmd {
	m := p.modal
	var res components.ConfirmResult
	m.confirm, res = m.confirm.Update(k)
	switch res {
	case components.ConfirmYes:
		p.modal = nil
		return m.onYes()
	case components.ConfirmNo:
		p.modal = nil
		if m.onNo != nil {
			m.onNo()
		}
	}
	return nil
}

// askRestart opens the restart confirmation (default answer: yes).
func (p *Panel) askRestart(c docker.Container) {
	p.modal = &modal{
		confirm: components.NewConfirm("¿Reiniciar el contenedor?", []string{c.Name}, false),
		onYes: func() tea.Cmd {
			return p.act("✓ Reiniciado "+c.Name,
				func() error { return p.deps.Svc.RestartContainer(p.ctx, c.ID) })
		},
	}
}

// toggleRunning stops a running container (after asking) or starts a stopped
// one right away: starting is harmless, so it needs no confirmation.
func (p *Panel) toggleRunning(c docker.Container) tea.Cmd {
	if c.State != docker.StateRunning {
		return p.act("✓ Iniciado "+c.Name,
			func() error { return p.deps.Svc.StartContainer(p.ctx, c.ID) })
	}
	p.modal = &modal{
		confirm: components.NewConfirm("¿Detener el contenedor?", []string{c.Name}, false),
		onYes: func() tea.Cmd {
			return p.act("✓ Detenido "+c.Name,
				func() error { return p.deps.Svc.StopContainer(p.ctx, c.ID) })
		},
	}
	return nil
}

// askRemove opens the removal confirmation (default answer: no). A running
// container is only removed with force, and the question says so.
func (p *Panel) askRemove(c docker.Container) {
	running := c.State == docker.StateRunning
	body := []string{c.Name, "Imagen: " + c.Image}
	if running {
		body = append(body, "", "Está en ejecución: se forzará su eliminación.")
	}
	p.modal = &modal{
		confirm: components.NewConfirm("¿Eliminar el contenedor?", body, true),
		onYes: func() tea.Cmd {
			return p.act("✓ Eliminado "+c.Name,
				func() error { return p.deps.Svc.RemoveContainer(p.ctx, c.ID, running) })
		},
	}
}

// act runs fn in a command and reports the outcome as an actionDoneMsg:
// done on success, fn's error otherwise (the Service's errors already say
// what failed, e.g. "no se pudo reiniciar «…»: …").
func (p *Panel) act(done string, fn func() error) tea.Cmd {
	return func() tea.Msg {
		return actionDoneMsg{label: done, err: fn()}
	}
}

// errNotRunning and errShellNoCLI are the notices of the shell key.
var (
	errNotRunning = errors.New("El contenedor no está en ejecución")
	errShellNoCLI = errors.New("Se necesita el comando docker en el PATH para abrir una shell")
)

// openShell suspends the panel and runs `docker exec -it` on the terminal.
// The container must be running and the docker CLI installed.
func (p *Panel) openShell(c docker.Container) tea.Cmd {
	switch {
	case c.State != docker.StateRunning:
		p.status = status{text: errNotRunning.Error(), err: true}
		return nil
	case p.deps.Runner == nil || p.deps.Runner.LookPath() != nil:
		p.status = status{text: errShellNoCLI.Error(), err: true}
		return nil
	}
	cmd := p.deps.Runner.Command(p.ctx, "", docker.ShellExecArgs(c.ID, p.deps.Shell)...)
	return tea.ExecProcess(cmd, shellDone)
}

// shellDone turns the end of a shell session into an actionDoneMsg. The
// shell's own exit status (e.g. after a failed last command) is the end of
// the user's session, not a failure; only not being able to start is one.
func shellDone(err error) tea.Msg {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		err = nil
	}
	if err != nil {
		err = fmt.Errorf("no se pudo abrir la shell: %w", err)
	}
	return actionDoneMsg{err: err}
}

// modalLines renders the open confirmation centered in the body area.
func (p *Panel) modalLines() []string {
	h := p.bodyHeight()
	box := strings.Split(p.modal.confirm.View(p.theme, p.width), "\n")
	top := max((h-len(box))/2, 0)
	lines := make([]string, h)
	for i := range lines {
		if j := i - top; j >= 0 && j < len(box) {
			pad := max((p.width-ansi.StringWidth(box[j]))/2, 0)
			lines[i] = strings.Repeat(" ", pad) + box[j]
		}
	}
	return lines
}
