package dockerui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file holds the panel's screen layout and its rendering.

// ---- layout and rendering ----

// View renders the full screen in the alternate screen, with mouse support.
func (p *Panel) View() tea.View {
	v := tea.NewView(p.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// helpBar renders the bottom help for the current context.
func (p *Panel) helpBar() string {
	hc := helpContext{
		tab:       p.tab,
		confirm:   p.modal != nil,
		form:      p.form != nil,
		palette:   p.palette != nil,
		logs:      p.logs != nil,
		filtering: p.logs != nil && p.logs.editing,
		inspect:   p.inspect != nil,
	}
	if r, ok := p.selected(); ok {
		hc.onProject = r.kind == rowGroup && !r.down()
		switch {
		case r.kind == rowContainer:
			hc.container = &r.container
		case !r.standalone():
			hc.project = &r.project
		}
	}
	_, hc.image = p.selectedImage()
	return components.HelpBar(p.keys.shortHelp(hc), p.width, p.theme)
}

// bodyHeight is the number of rows left for the body.
func (p *Panel) bodyHeight() int {
	helpLines := strings.Count(p.helpBar(), "\n") + 1
	return max(p.height-bodyTop-1-helpLines, 1)
}

// paneWidths splits the width: about 40 % for the tree, two columns for the
// separator and a margin, the rest for the detail pane.
func (p *Panel) paneWidths() (tree, detail int) {
	tree = max(p.width*2/5, 1)
	return tree, max(p.width-tree-2, 0)
}

func (p *Panel) render() string {
	t := p.theme
	title := padRight(t.Title.Render("devutils · docker"), p.width)
	lines := []string{title, p.tabsLine(), p.ruleLine()}
	switch {
	case p.logs != nil:
		// Full-screen views replace the tabs and rule with their own header.
		lines = append(lines[:1], p.logsBody()...)
	case p.inspect != nil:
		lines = append(lines[:1], p.inspectBody()...)
	case p.modal != nil:
		lines = append(lines, p.modalLines()...)
	case p.form != nil:
		lines = append(lines, p.formLines()...)
	case p.palette != nil:
		lines = append(lines, p.paletteLines()...)
	case p.showHelp:
		lines = append(lines, p.fullHelpLines()...)
	case p.tab == tabImages:
		lines = append(lines, p.imagesBody()...)
	case p.tab == tabCleanup:
		lines = append(lines, p.cleanupBody()...)
	default:
		lines = append(lines, p.containersBody()...)
	}
	return strings.Join(append(lines, p.statusLine(), p.helpBar()), "\n")
}

// ruleLine is the horizontal rule under the header.
func (p *Panel) ruleLine() string {
	return p.theme.Border.Render(strings.Repeat("─", p.width))
}

// tabsLine renders " CONTENEDORES   IMÁGENES   LIMPIEZA " with the active
// tab highlighted. onClick relies on this exact spacing.
func (p *Panel) tabsLine() string {
	parts := make([]string, len(tabLabels))
	for i, label := range tabLabels {
		style := p.theme.Muted
		if tab(i) == p.tab {
			style = p.theme.Selected
		}
		parts[i] = style.Render(" " + label + " ")
	}
	return padRight(strings.Join(parts, " "), p.width)
}

// containersBody renders the tree and the detail pane side by side.
func (p *Panel) containersBody() []string {
	h := p.bodyHeight()
	treeW, detailW := p.paneWidths()
	detail := p.detailLines(detailW)
	sep := p.theme.Border.Render("│") + " "

	lines := make([]string, h)
	for i := range lines {
		var left string
		switch idx := p.offset + i; {
		case idx < len(p.rows):
			left = p.treeLine(p.rows[idx], treeW, idx == p.cursor)
		case i == 0 && p.loaded:
			left = padRight(p.theme.Dim.Render("No hay contenedores."), treeW)
		case i == 0:
			left = padRight(p.theme.Dim.Render("Cargando…"), treeW)
		default:
			left = strings.Repeat(" ", treeW)
		}
		right := ""
		if i < len(detail) {
			right = detail[i]
		}
		lines[i] = left + sep + right
	}
	return lines
}

// fullHelpLines is the "?" overlay: every key with its description.
func (p *Panel) fullHelpLines() []string {
	t := p.theme
	lines := []string{t.Title.Render("Ayuda"), ""}
	for _, b := range p.keys.fullHelp() {
		h := b.Help()
		lines = append(lines, fit(fmt.Sprintf("  %-10s %s", h.Key, h.Desc), p.width))
	}
	lines = append(lines, "", t.Dim.Render(fit("Ratón: clic para seleccionar, rueda para desplazarse. ? o esc para cerrar.", p.width)))
	// Exactly the body height: cut what does not fit, pad the rest.
	h := p.bodyHeight()
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}

// statusLine shows the last message, or a summary of the containers.
func (p *Panel) statusLine() string {
	t := p.theme
	switch {
	case p.status.err:
		return t.Danger.Render(fit(p.status.text, p.width))
	case p.status.text != "":
		return t.Status.Render(fit(p.status.text, p.width))
	case p.tab == tabImages && p.imagesLoaded:
		ids := map[string]bool{}
		for _, r := range p.imageRows {
			ids[r.image.ID] = true
		}
		return t.Status.Render(fit(fmt.Sprintf("%d imagen(es)", len(ids)), p.width))
	case !p.loaded:
		return t.Status.Render(fit("Cargando contenedores…", p.width))
	}
	running := 0
	for _, c := range p.containers {
		if c.State == docker.StateRunning {
			running++
		}
	}
	return t.Status.Render(fit(fmt.Sprintf("%d contenedor(es) · %d en ejecución", len(p.containers), running), p.width))
}
