package dockerui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file holds the "/" action palette: a fuzzy search over everything
// the panel can do right now. Every action has a stable name, shared by the
// keys and the palette, so choosing "Reiniciar X" runs exactly the same code
// as selecting X and pressing r.

// Action names, used as components.PaletteItem.Action.
const (
	actLogs           = "logs"
	actRestart        = "restart"
	actToggle         = "toggle" // stop a running container, start a stopped one
	actShell          = "shell"
	actInspect        = "inspect"
	actRemove         = "remove"
	actUp             = "up"
	actDown           = "down"
	actProjectRestart = "project_restart"
	actBuild          = "build"
	actCleanup        = "cleanup"
	actImages         = "images"
)

// paletteItems lists the actions for the current containers and projects,
// plus the global ones. Container items target the container ID, project
// items the project name.
func (p *Panel) paletteItems() []components.PaletteItem {
	var items []components.PaletteItem
	add := func(label, action, target string) {
		items = append(items, components.PaletteItem{Label: label, Action: action, Target: target})
	}

	cs := append([]docker.Container(nil), p.containers...)
	sort.Slice(cs, func(i, j int) bool { return cs[i].Name < cs[j].Name })
	for _, c := range cs {
		toggle := "Iniciar "
		if c.State == docker.StateRunning {
			toggle = "Detener "
		}
		add("Ver logs "+c.Name, actLogs, c.ID)
		add("Reiniciar "+c.Name, actRestart, c.ID)
		add(toggle+c.Name, actToggle, c.ID)
		add("Abrir shell en "+c.Name, actShell, c.ID)
		add("Inspeccionar "+c.Name, actInspect, c.ID)
	}
	for _, pr := range docker.DiscoverProjects(p.containers, p.deps.Registry, p.deps.ConfigProjects) {
		add("Levantar "+pr.Name, actUp, pr.Name)
		if pr.State != docker.ProjectDown {
			add("Bajar "+pr.Name, actDown, pr.Name)
		}
	}
	add("Limpieza", actCleanup, "")
	add("Ir a imágenes", actImages, "")
	return items
}

// openPalette shows the palette over the body.
func (p *Panel) openPalette() {
	pal := components.NewPalette(p.paletteItems())
	p.palette = &pal
}

// onPaletteKey feeds a key to the palette and runs the chosen item.
func (p *Panel) onPaletteKey(k tea.KeyPressMsg) tea.Cmd {
	pal, chosen, closed := p.palette.Update(k)
	p.palette = &pal
	switch {
	case closed:
		p.palette = nil
	case chosen != nil:
		p.palette = nil
		return p.dispatch(*chosen)
	}
	return nil
}

// dispatch runs a palette item: it selects the target row, then calls the
// same handler as the key.
func (p *Panel) dispatch(it components.PaletteItem) tea.Cmd {
	switch it.Action {
	case actImages:
		return p.setTab(tabImages)
	case actCleanup:
		return tea.Batch(p.setTab(tabCleanup), p.openCleanupWizard())
	case actUp, actDown, actProjectRestart, actBuild:
		p.tab = tabContainers
		r, ok := p.revealGroup(it.Target)
		if !ok {
			p.status = status{text: "El proyecto " + it.Target + " ya no está en la lista", err: true}
			return nil
		}
		return p.projectAction(it.Action, r.project)
	default:
		p.tab = tabContainers
		r, ok := p.revealContainer(it.Target)
		if !ok {
			p.status = status{text: "El contenedor ya no existe", err: true}
			return nil
		}
		return p.containerAction(it.Action, r.container)
	}
}

// revealContainer expands the container's group if needed and moves the
// cursor to its row.
func (p *Panel) revealContainer(id string) (row, bool) {
	for _, c := range p.containers {
		if c.ID != id {
			continue
		}
		// The group of a container, computed the same way the tree does
		// ("" is the standalone group).
		group := ""
		projects, _ := docker.GroupContainers([]docker.Container{c})
		for name := range projects {
			group = name
		}
		if p.collapsed[group] {
			p.collapsed[group] = false
			p.rebuild()
		}
		break
	}
	for i, r := range p.rows {
		if r.kind == rowContainer && r.container.ID == id {
			p.cursor = i
			p.scrollToCursor()
			return r, true
		}
	}
	return row{}, false
}

// revealGroup moves the cursor to the header of the named project.
func (p *Panel) revealGroup(name string) (row, bool) {
	for i, r := range p.rows {
		if r.kind == rowGroup && !r.standalone() && r.group == name {
			p.cursor = i
			p.scrollToCursor()
			return r, true
		}
	}
	return row{}, false
}

// paletteLines renders the open palette in the body area.
func (p *Panel) paletteLines() []string {
	h := p.bodyHeight()
	view := strings.Split(p.palette.View(p.theme, p.width-2, h), "\n")
	lines := make([]string, h)
	for i := range lines {
		if i < len(view) {
			lines[i] = " " + ansi.Truncate(view[i], p.width-1, "…")
		}
	}
	return lines
}
