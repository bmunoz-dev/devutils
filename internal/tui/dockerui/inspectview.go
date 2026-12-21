package dockerui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// This file holds the full-screen inspect view of one container.

// secretMask replaces the value of a secret environment variable.
const secretMask = "••••"

// inspectView is the state of the inspect screen.
type inspectView struct {
	id, name string
	detail   *docker.ContainerDetail // nil while loading
	sel      int                     // selected variable (index into detail.Env)
	revealed map[int]bool            // secret variables shown in clear
	offset   int                     // first line on screen
}

// inspectLoadedMsg carries the result of InspectContainer.
type inspectLoadedMsg struct {
	id     string
	detail docker.ContainerDetail
	err    error
}

// openInspect switches to the inspect view and loads the container's detail.
func (p *Panel) openInspect(c docker.Container) tea.Cmd {
	p.inspect = &inspectView{id: c.ID, name: c.Name, revealed: map[int]bool{}}
	ctx, svc := p.ctx, p.deps.Svc
	return func() tea.Msg {
		d, err := svc.InspectContainer(ctx, c.ID)
		return inspectLoadedMsg{id: c.ID, detail: d, err: err}
	}
}

// onInspectLoaded fills the view, or goes back to the tree on an error.
func (p *Panel) onInspectLoaded(msg inspectLoadedMsg) {
	v := p.inspect
	if v == nil || v.id != msg.id {
		return // the user already left
	}
	if msg.err != nil {
		p.inspect = nil
		p.status = status{text: "No se pudo inspeccionar " + v.name + ": " + msg.err.Error(), err: true}
		return
	}
	v.detail = &msg.detail
}

// onInspectKey handles a key press while the inspect view is open.
func (p *Panel) onInspectKey(k tea.KeyPressMsg) {
	v := p.inspect
	switch {
	case key.Matches(k, p.keys.Back):
		p.inspect = nil
	case v.detail == nil:
		// Still loading: only leaving works.
	case key.Matches(k, p.keys.Up):
		v.sel = max(v.sel-1, 0)
		p.followSelection(v)
	case key.Matches(k, p.keys.Down):
		v.sel = min(v.sel+1, max(len(v.detail.Env)-1, 0))
		p.followSelection(v)
	case key.Matches(k, p.keys.PageUp):
		v.offset = max(v.offset-p.bodyHeight(), 0)
	case key.Matches(k, p.keys.PageDown):
		v.offset += p.bodyHeight()
	case key.Matches(k, p.keys.Reveal):
		if v.sel < len(v.detail.Env) {
			v.revealed[v.sel] = !v.revealed[v.sel]
		}
	}
}

// followSelection scrolls so the selected variable is on screen. It runs
// when the selection moves, not on every render, so paging is not undone.
func (p *Panel) followSelection(v *inspectView) {
	_, selLine := p.inspectLines(v)
	h := p.bodyHeight()
	switch {
	case selLine < 0:
	case selLine < v.offset:
		v.offset = selLine
	case selLine >= v.offset+h:
		v.offset = selLine - h + 1
	}
}

// inspectBody renders the inspect screen between the header and the status line.
func (p *Panel) inspectBody() []string {
	v, t := p.inspect, p.theme
	lines := []string{padRight(t.Title.Render(v.name), p.width), p.ruleLine()}
	h := p.bodyHeight()
	if v.detail == nil {
		lines = append(lines, t.Dim.Render("Cargando…"))
		return lines
	}
	content, _ := p.inspectLines(v)
	// Paging may leave the selection off screen; only keep the offset in range.
	v.offset = max(min(v.offset, len(content)-h), 0)
	end := min(v.offset+h, len(content))
	return append(lines, content[v.offset:end]...)
}

// inspectLines builds every line of the detail and returns the index of the
// selected variable's line (-1 when there are no variables).
func (p *Panel) inspectLines(v *inspectView) (lines []string, selLine int) {
	t, d := p.theme, v.detail
	selLine = -1
	section := func(title string) {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, t.Title.Render(title))
	}
	item := func(s string) { lines = append(lines, fit("  "+s, p.width)) }
	none := func() { item(t.Dim.Render("ninguno")) }

	section("Puertos")
	if len(d.Ports) == 0 {
		none()
	} else {
		item(portsText(d.Ports))
	}

	section("Variables")
	if len(d.Env) == 0 {
		none()
	}
	for i, e := range d.Env {
		val := e.Value
		if e.Secret && !v.revealed[i] {
			val = secretMask
		}
		text := e.Key + "=" + val
		if i == v.sel {
			selLine = len(lines)
			lines = append(lines, t.Selected.Render(fit("▸ "+text, p.width)))
			continue
		}
		item(text)
	}

	section("Volúmenes")
	if len(d.Mounts) == 0 {
		none()
	}
	for _, m := range d.Mounts {
		mode := ""
		if m.ReadOnly {
			mode = " (solo lectura)"
		}
		item(fmt.Sprintf("%s  %s → %s%s", m.Type, m.Source, m.Destination, mode))
	}

	section("Redes")
	if len(d.Networks) == 0 {
		none()
	}
	for _, n := range d.Networks {
		item(n)
	}

	section("Comando")
	cmd := strings.TrimSpace(d.Command)
	if cmd == "" {
		none()
	} else {
		item(cmd)
	}
	return lines, selLine
}
