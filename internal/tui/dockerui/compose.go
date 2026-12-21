package dockerui

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file holds the Compose actions on a project header of the containers
// tab: up (with a small wizard), down, restart and build. They run the
// docker CLI on the terminal with tea.ExecProcess: the panel steps aside
// while Compose prints its own progress, and comes back when it ends.

// projectKeyAction maps a key to the project action it triggers, or "".
func (p *Panel) projectKeyAction(k tea.KeyPressMsg) string {
	switch {
	case key.Matches(k, p.keys.ProjectUp):
		return actUp
	case key.Matches(k, p.keys.ProjectDown):
		return actDown
	case key.Matches(k, p.keys.ProjectRestart):
		return actProjectRestart
	case key.Matches(k, p.keys.ProjectBuild):
		return actBuild
	}
	return ""
}

// projectAction runs a project action, whether it came from a key or from
// the palette. A project that is down only accepts up.
func (p *Panel) projectAction(action string, pr docker.Project) tea.Cmd {
	if action == "" || (pr.State == docker.ProjectDown && action != actUp) {
		return nil
	}
	r := p.deps.Compose.Runner
	if r == nil || r.LookPath() != nil {
		p.status = status{text: "No se puede ejecutar Compose: " + docker.ErrNoDockerCLI.Error(), err: true}
		return nil
	}
	// up and build read the compose files, which live in the project folder.
	if (action == actUp || action == actBuild) && pr.WorkingDir == "" && len(pr.ConfigFiles) == 0 {
		p.status = status{text: "No se conoce la carpeta del proyecto " + pr.Name, err: true}
		return nil
	}
	switch action {
	case actUp:
		return p.askUp(pr)
	case actDown:
		p.askDown(pr)
	case actProjectRestart:
		return p.runCompose(pr, docker.ActionRestart, docker.ComposeOpts{}, false)
	case actBuild:
		return p.runCompose(pr, docker.ActionBuild, docker.ComposeOpts{}, false)
	}
	return nil
}

// upChoices are the answers of the up wizard, bound to its two questions.
type upChoices struct {
	build  bool // add --build
	follow bool // open the logs afterwards
}

// askUp opens the up wizard. Both answers default to no.
func (p *Panel) askUp(pr docker.Project) tea.Cmd {
	c := &upChoices{}
	form := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title("¿Reconstruir imágenes (--build)?").
			Affirmative("Sí").Negative("No").Value(&c.build),
		huh.NewConfirm().Title("¿Seguir logs al terminar?").
			Affirmative("Sí").Negative("No").Value(&c.follow),
	))
	return p.openForm("Levantar "+pr.Name, form,
		func() tea.Cmd {
			return p.runCompose(pr, docker.ActionUp, docker.ComposeOpts{Build: c.build}, c.follow)
		},
		func() { p.status = status{text: "Cancelado"} })
}

// askDown asks before bringing the project down, listing its containers.
func (p *Panel) askDown(pr docker.Project) {
	body := []string{"Se detendrán y eliminarán sus contenedores y redes", "(los volúmenes se conservan):"}
	for _, c := range pr.Containers {
		body = append(body, "  "+c.Name)
	}
	p.modal = &modal{
		confirm: components.NewConfirm("¿Bajar el proyecto?", body, true),
		onYes: func() tea.Cmd {
			return p.runCompose(pr, docker.ActionDown, docker.ComposeOpts{}, false)
		},
	}
}

// runCompose hands the terminal to `docker compose <action>` in the
// project's folder.
func (p *Panel) runCompose(pr docker.Project, action docker.ComposeAction, opts docker.ComposeOpts, follow bool) tea.Cmd {
	return tea.ExecProcess(p.composeCommand(pr, action, opts, follow))
}

// composeCommand prepares the command for runCompose and the callback that
// turns its end into a composeDoneMsg.
//
// The panel comes back as soon as Compose exits, so whatever Compose printed
// on the terminal disappears behind the panel. To still say why it failed,
// its stderr also goes to a lastLine, whose content becomes the status.
// (tea.ExecProcess only sets the command's stdio when it is unset, so this
// writer is kept.)
func (p *Panel) composeCommand(pr docker.Project, action docker.ComposeAction, opts docker.ComposeOpts, follow bool) (*exec.Cmd, tea.ExecCallback) {
	cmd := p.deps.Compose.Runner.Command(p.ctx, pr.WorkingDir, docker.ComposeArgs(pr, action, opts)...)
	tail := &lastLine{}
	cmd.Stderr = io.MultiWriter(p.termErr, tail)
	return cmd, func(err error) tea.Msg {
		return composeDoneMsg{project: pr, action: action, follow: follow, err: err, stderr: tail.String()}
	}
}

// lastLine is an io.Writer that remembers the last non-empty line written
// to it (lines end at "\n" or "\r"); an unfinished line counts too.
type lastLine struct {
	mu      sync.Mutex
	last    string
	partial []byte
}

func (l *lastLine) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range b {
		if c != '\n' && c != '\r' {
			l.partial = append(l.partial, c)
			continue
		}
		if line := strings.TrimSpace(string(l.partial)); line != "" {
			l.last = line
		}
		l.partial = l.partial[:0]
	}
	return len(b), nil
}

// String returns the last non-empty line.
func (l *lastLine) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if line := strings.TrimSpace(string(l.partial)); line != "" {
		return line
	}
	return l.last
}

// composeLabels are the status texts of each action: done and failed.
var composeLabels = map[docker.ComposeAction][2]string{
	docker.ActionUp:      {"✓ Levantado ", "No se pudo levantar "},
	docker.ActionDown:    {"✓ Bajado ", "No se pudo bajar "},
	docker.ActionRestart: {"✓ Reiniciado ", "No se pudo reiniciar "},
	docker.ActionBuild:   {"✓ Construido ", "No se pudo construir "},
}

// onComposeDone reports the result, remembers the project (so it stays in
// the tree once it is down), reloads, and opens the logs if asked.
func (p *Panel) onComposeDone(msg composeDoneMsg) tea.Cmd {
	labels := composeLabels[msg.action]
	name := msg.project.Name
	if msg.err != nil {
		text := msg.err.Error()
		var exitErr *exec.ExitError
		if errors.As(msg.err, &exitErr) {
			// Compose ran and failed: its last stderr line usually says why
			// ("Bind for 0.0.0.0:5432 failed…"); the exit code is the fallback.
			text = msg.stderr
			if text == "" {
				text = fmt.Sprintf("terminó con código %d", exitErr.ExitCode())
			}
		}
		p.status = status{text: labels[1] + name + ": " + text, err: true}
	} else {
		p.status = status{text: labels[0] + name}
		if msg.follow {
			p.followProject = name
		}
	}
	return tea.Batch(p.reload(), p.remember(msg.project))
}

// remember saves the project in the registry, in a command, and reads the
// registry back so the tree knows about it.
func (p *Panel) remember(pr docker.Project) tea.Cmd {
	comp := p.deps.Compose
	pr.Containers, pr.State = nil, ""
	return func() tea.Msg {
		if err := comp.Remember([]docker.Project{pr}); err != nil {
			return registryMsg{err: err}
		}
		list, err := comp.Registry.Load()
		return registryMsg{list: list, err: err}
	}
}

// onRegistry applies the registry read back after a compose action. A
// failure is only a warning: the action itself already happened.
func (p *Panel) onRegistry(msg registryMsg) {
	if msg.err != nil {
		p.status = status{text: "Aviso: no se pudo recordar el proyecto: " + msg.err.Error(), err: true}
		return
	}
	p.deps.Registry = msg.list
	p.rebuild()
}

// followLogs opens the logs of the first running container of the project
// that was just brought up (see composeDoneMsg.follow).
func (p *Panel) followLogs(project string) tea.Cmd {
	if p.collapsed[project] {
		p.collapsed[project] = false
		p.rebuild()
	}
	for i, r := range p.rows {
		if r.kind == rowContainer && r.group == project && r.container.State == docker.StateRunning {
			p.cursor = i
			p.scrollToCursor()
			return p.openLogs(r.container)
		}
	}
	p.status = status{text: "El proyecto " + project + " no tiene contenedores en ejecución", err: true}
	return nil
}
