package dockerui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/output"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file holds the containers tab: the tree on the left (projects and
// their containers) and the detail pane on the right.

// rowKind tells group headers from container rows.
type rowKind int

const (
	rowGroup     rowKind = iota // a Compose project, or the "sueltos" group
	rowContainer                // one container
)

// row is one line of the tree. The tree is rebuilt from scratch on every
// reload; rows are identified by key() so the selection survives that.
type row struct {
	kind      rowKind
	group     string           // project name; "" for the standalone group
	project   docker.Project   // group rows of a Compose project
	count     int              // group rows: number of containers
	container docker.Container // container rows
}

// key identifies the row across reloads (container ID or group name).
func (r row) key() string {
	if r.kind == rowContainer {
		return "c:" + r.container.ID
	}
	return "g:" + r.group
}

// standalone reports whether r is the header of the "sueltos" group.
func (r row) standalone() bool { return r.kind == rowGroup && r.group == "" }

// down reports whether r is the header of a project with no containers.
func (r row) down() bool {
	return r.kind == rowGroup && !r.standalone() && r.project.State == docker.ProjectDown
}

// buildRows flattens the tree: projects sorted by name (including the ones
// that are down, from the registry or the config), then the standalone
// containers under "sueltos". Collapsed groups show only their header.
func buildRows(containers []docker.Container, registry []docker.Project, cfg map[string]string, collapsed map[string]bool) []row {
	var rows []row
	addChildren := func(group string, cs []docker.Container) {
		if collapsed[group] {
			return
		}
		cs = append([]docker.Container(nil), cs...)
		sort.Slice(cs, func(i, j int) bool { return cs[i].Name < cs[j].Name })
		for _, c := range cs {
			rows = append(rows, row{kind: rowContainer, group: group, container: c})
		}
	}
	for _, p := range docker.DiscoverProjects(containers, registry, cfg) {
		rows = append(rows, row{kind: rowGroup, group: p.Name, project: p, count: len(p.Containers)})
		addChildren(p.Name, p.Containers)
	}
	if _, loose := docker.GroupContainers(containers); len(loose) > 0 {
		rows = append(rows, row{kind: rowGroup, count: len(loose)})
		addChildren("", loose)
	}
	return rows
}

// ---- tree ----

// treeLine renders one tree row exactly width cells wide.
func (p *Panel) treeLine(r row, width int, selected bool) string {
	t := p.theme
	var plain, styled string
	switch {
	case r.kind == rowContainer:
		c := r.container
		name := c.Name
		if r.group != "" && c.Service != "" {
			name = c.Service // inside a project the service name is enough
		}
		dot, dotStyle := "○", t.Dim
		if c.State == docker.StateRunning {
			dot, dotStyle = "●", t.OK
		}
		cpu := p.cpuText(c)
		// "  ● name      12.3%": the name takes whatever the CPU column leaves.
		nameW := width - 4 - 1 - ansi.StringWidth(cpu)
		name = fit(name, nameW)
		plain = "  " + dot + " " + name + " " + cpu
		styled = "  " + dotStyle.Render(dot) + " " + name + " " + t.Muted.Render(cpu)
	default:
		arrow := "▼"
		if p.collapsed[r.group] || r.down() {
			arrow = "▶"
		}
		label := r.group
		if r.standalone() {
			label = "sueltos"
		}
		if r.down() {
			label += " (bajado)"
		}
		plain = arrow + " " + label
		if r.down() {
			styled = t.Dim.Render(plain)
		} else {
			styled = t.Title.Render(plain)
		}
	}
	if selected {
		return t.Selected.Render(fit(plain, width))
	}
	return padRight(styled, width)
}

// cpuText is the CPU column of a container row: the last CPU %, "n/d" when
// the metric does not exist, or "" when there is nothing to show.
func (p *Panel) cpuText(c docker.Container) string {
	if c.State != docker.StateRunning {
		return ""
	}
	s, ok := p.stats.last(c.ID)
	switch {
	case !ok:
		return ""
	case !s.CPUAvailable:
		return output.NA
	default:
		return output.Percent(s.CPUPercent)
	}
}

// ---- detail pane ----

// detailLines renders the pane for the selected row, each line at most
// width cells wide.
func (p *Panel) detailLines(width int) []string {
	r, ok := p.selected()
	if !ok {
		return nil
	}
	var lines []string
	if r.kind == rowContainer {
		lines = p.containerDetail(r.container, width)
	} else {
		lines = p.groupDetail(r)
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, width, "…")
	}
	return lines
}

// groupDetail describes a project (or the standalone group).
func (p *Panel) groupDetail(r row) []string {
	t := p.theme
	if r.standalone() {
		return []string{
			t.Title.Render("Contenedores sueltos"),
			"",
			fmt.Sprintf("%d contenedor(es) sin proyecto Compose", r.count),
		}
	}
	running := 0
	for _, c := range r.project.Containers {
		if c.State == docker.StateRunning {
			running++
		}
	}
	dir := r.project.WorkingDir
	if dir == "" {
		dir = "desconocida"
	}
	return []string{
		t.Title.Render(r.project.Name) + "  " + t.Muted.Render(projectStateText(r.project.State)),
		"",
		t.Muted.Render("Carpeta       ") + dir,
		t.Muted.Render("Contenedores  ") + fmt.Sprintf("%d (%d en ejecución)", r.count, running),
	}
}

// containerDetail shows the live metrics of a container, its ports and image.
func (p *Panel) containerDetail(c docker.Container, width int) []string {
	t := p.theme
	dot := t.Dim.Render("○")
	if c.State == docker.StateRunning {
		dot = t.OK.Render("●")
	}
	lines := []string{t.Title.Render(c.Name) + "  " + dot + " " + containerStateText(c.State), ""}

	samples := p.stats.samples(c.ID)
	switch {
	case c.State != docker.StateRunning:
		lines = append(lines, t.Dim.Render("Sin métricas: el contenedor no está en ejecución."))
	case len(samples) == 0:
		lines = append(lines, t.Dim.Render("esperando datos…"))
	default:
		lines = append(lines, p.metricLines(samples, width)...)
	}

	return append(lines, "",
		t.Muted.Render("Puertos ")+portsText(c.Ports),
		t.Muted.Render("Imagen  ")+c.Image,
	)
}

// metricLines renders CPU and MEM sparklines plus NET and DISK rates.
// samples is non-empty. A metric that does not exist shows "n/d"; rates need
// two samples and show "…" until the second one arrives.
func (p *Panel) metricLines(samples []docker.StatsSample, width int) []string {
	t := p.theme
	last := samples[len(samples)-1]
	label := func(s string) string { return t.Muted.Render(fmt.Sprintf("%-5s", s)) }

	// The sparkline gets what the label (5) and the widest value (~22) leave.
	sparkW := min(max(width-5-22, 0), statsWindow)
	spark := func(values []float64, top float64) string {
		if sparkW < 4 {
			return ""
		}
		return t.Accent.Render(components.Sparkline(values, sparkW, top)) + " "
	}

	cpu, mem := label("CPU")+output.NA, label("MEM")+output.NA
	if last.CPUAvailable {
		values, top := make([]float64, len(samples)), 100.0 // 100 % unless several cores push it higher
		for i, s := range samples {
			values[i] = s.CPUPercent
			top = max(top, s.CPUPercent)
		}
		cpu = label("CPU") + spark(values, top) + output.Percent(last.CPUPercent)
	}
	if last.MemAvailable {
		values := make([]float64, len(samples))
		for i, s := range samples {
			values[i] = float64(s.MemUsage)
		}
		mem = label("MEM") + spark(values, float64(last.MemLimit)) +
			output.Bytes(last.MemUsage) + " / " + output.Bytes(last.MemLimit)
	}

	net, disk := label("NET")+"…", label("DISK")+"…"
	if n := len(samples); n >= 2 {
		r := docker.RatesBetween(samples[n-2], samples[n-1])
		net = label("NET") + "↓ " + output.Rate(r.NetRx) + "  ↑ " + output.Rate(r.NetTx)
		disk = label("DISK") + "r " + output.Rate(r.BlkRead) + "  w " + output.Rate(r.BlkWrite)
	}
	if !last.BlkAvailable {
		disk = label("DISK") + output.NA
	}
	return []string{cpu, mem, net, disk}
}

// portsText renders published ports as "3000→3000" and exposed-only ones as
// "5432/tcp". Engines report a mapping once per IP family: duplicates go.
func portsText(ports []docker.Port) string {
	var parts []string
	seen := map[string]bool{}
	for _, pt := range ports {
		s := fmt.Sprintf("%d/%s", pt.ContainerPort, pt.Proto)
		if pt.HostPort != 0 {
			s = fmt.Sprintf("%d→%d", pt.HostPort, pt.ContainerPort)
		}
		if !seen[s] {
			seen[s] = true
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return "ninguno"
	}
	return strings.Join(parts, "  ")
}

// containerStateText translates the engine state for the user.
func containerStateText(s docker.ContainerState) string {
	switch s {
	case docker.StateRunning:
		return "en ejecución"
	case docker.StateExited:
		return "detenido"
	case docker.StatePaused:
		return "en pausa"
	case docker.StateCreated:
		return "creado"
	case docker.StateRestarting:
		return "reiniciando"
	case docker.StateDead:
		return "muerto"
	default:
		return string(s)
	}
}

// projectStateText translates a project state for the user.
func projectStateText(s docker.ProjectState) string {
	switch s {
	case docker.ProjectRunning:
		return "en ejecución"
	case docker.ProjectPartial:
		return "en ejecución parcial"
	case docker.ProjectStopped:
		return "detenido"
	case docker.ProjectDown:
		return "bajado"
	default:
		return string(s)
	}
}

// ---- small text helpers ----

// fit truncates plain text to width cells (ending in "…") and pads it with
// spaces to exactly width.
func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return padRight(ansi.Truncate(s, width, "…"), width)
}

// padRight adds spaces until s (which may hold ANSI styles) is width cells
// wide; wider strings are truncated.
func padRight(s string, width int) string {
	w := ansi.StringWidth(s)
	if w > width {
		return ansi.Truncate(s, width, "…")
	}
	return s + strings.Repeat(" ", width-w)
}
