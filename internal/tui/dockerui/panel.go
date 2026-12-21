// Package dockerui is the interactive Docker panel (`devutils docker`): a
// Bubble Tea program with tabs for containers, images and cleanup.
//
// Panel is the root model. It only talks to the engine through
// docker.Service, from tea.Cmds, so the UI never blocks; tests drive it with
// dockertest.Fake by calling Update directly.
package dockerui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// defaultRefresh is used when Deps.Refresh is not set.
const defaultRefresh = time.Second

// Deps is everything the panel needs from the outside world.
type Deps struct {
	Svc     docker.Service
	Compose docker.Compose // project actions (later tasks)
	Runner  docker.Runner  // interactive docker CLI commands (later tasks)

	// Registry and ConfigProjects list projects that may be down, so they
	// still appear in the tree (see docker.DiscoverProjects).
	Registry       []docker.Project
	ConfigProjects map[string]string

	Refresh time.Duration // how often the container list reloads
	Theme   tui.Theme
}

// tab is one of the panel's tabs.
type tab int

const (
	tabContainers tab = iota
	tabImages
	tabCleanup
	tabCount // number of tabs, for wrapping around
)

var tabLabels = [tabCount]string{"CONTENEDORES", "IMÁGENES", "LIMPIEZA"}

// Screen layout, top to bottom: title, tabs, a rule, the body, the status
// line and the help bar (one or two lines).
const (
	lineTabs = 1 // row of the tab labels
	bodyTop  = 3 // first row of the body
)

// status is the message shown above the help bar.
type status struct {
	text     string
	err      bool // render as an error
	fromList bool // set by a failed reload; cleared by the next good one
}

// Panel is the root Bubble Tea model of the Docker panel. Use it through a
// pointer: Update changes it in place and returns the same pointer.
type Panel struct {
	deps   Deps
	theme  tui.Theme
	keys   keyMap
	ctx    context.Context // cancelled by Close; parent of every engine call
	cancel context.CancelFunc
	stats  *statsManager

	width, height int
	tab           tab
	showHelp      bool
	status        status

	containers []docker.Container
	loaded     bool // the first list arrived
	loading    bool // a list request is in flight
	rows       []row
	cursor     int             // index of the selected row
	offset     int             // first tree row on screen
	collapsed  map[string]bool // by group name, kept across reloads
}

var _ tea.Model = (*Panel)(nil)

// NewPanel builds the panel. Call Close when the program ends.
func NewPanel(d Deps) *Panel {
	if d.Refresh <= 0 {
		d.Refresh = defaultRefresh
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Panel{
		deps:      d,
		theme:     d.Theme,
		keys:      newKeyMap(),
		ctx:       ctx,
		cancel:    cancel,
		stats:     newStatsManager(ctx, d.Svc),
		width:     80, // until the first tea.WindowSizeMsg
		height:    24,
		collapsed: map[string]bool{},
	}
}

// Close stops every stats stream and cancels pending engine calls. It is
// safe to call more than once.
func (p *Panel) Close() {
	p.stats.stopAll()
	p.cancel()
}

// Init loads the containers and starts the refresh timer.
func (p *Panel) Init() tea.Cmd {
	return tea.Batch(p.reload(), p.tick())
}

// tick fires one tickMsg after the refresh interval.
func (p *Panel) tick() tea.Cmd {
	return tea.Tick(p.deps.Refresh, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// reload lists the containers again, unless a request is still running.
func (p *Panel) reload() tea.Cmd {
	if p.loading {
		return nil
	}
	p.loading = true
	ctx, svc := p.ctx, p.deps.Svc
	return func() tea.Msg {
		list, err := svc.ListContainers(ctx, true)
		return containersLoadedMsg{list: list, err: err}
	}
}

// Update handles one message.
func (p *Panel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		p.scrollToCursor()
	case tickMsg:
		return p, tea.Batch(p.tick(), p.reload())
	case containersLoadedMsg:
		return p, p.onContainers(msg)
	case statsMsg:
		return p, p.stats.handle(msg)
	case actionDoneMsg:
		if msg.err != nil {
			p.status = status{text: fmt.Sprintf("%s: %v", msg.label, msg.err), err: true}
		} else {
			p.status = status{text: msg.label}
		}
		return p, p.reload()
	case tea.KeyPressMsg:
		return p, p.onKey(msg)
	case tea.MouseClickMsg:
		p.onClick(msg)
	case tea.MouseWheelMsg:
		if p.tab == tabContainers && !p.showHelp {
			switch msg.Button {
			case tea.MouseWheelUp:
				p.move(-1)
			case tea.MouseWheelDown:
				p.move(1)
			}
		}
	}
	return p, nil
}

// onContainers applies a fresh container list and syncs the stats streams.
func (p *Panel) onContainers(msg containersLoadedMsg) tea.Cmd {
	p.loading = false
	if msg.err != nil {
		// The service's errors already carry Spanish context; show them as
		// they are. An engine that stopped answering (e.g. Docker Desktop
		// turned off) gets a short notice: the ticks keep retrying.
		text := capitalize(msg.err.Error())
		if errors.Is(msg.err, docker.ErrEngineDown) {
			text = "Docker dejó de responder; reintentando…"
		}
		p.status = status{text: text, err: true, fromList: true}
		return nil
	}
	if p.status.fromList {
		p.status = status{}
	}
	p.containers, p.loaded = msg.list, true
	p.rebuild()
	return p.stats.sync(msg.list)
}

// rebuild recomputes the tree and puts the cursor back on the row that was
// selected before (by container ID or group name). If that row is gone the
// cursor keeps its position, clamped to the new length.
func (p *Panel) rebuild() {
	prev, hadSel := p.selected()
	p.rows = buildRows(p.containers, p.deps.Registry, p.deps.ConfigProjects, p.collapsed)
	if hadSel {
		for i, r := range p.rows {
			if r.key() == prev.key() {
				p.cursor = i
				break
			}
		}
	}
	p.cursor = min(p.cursor, max(len(p.rows)-1, 0))
	p.scrollToCursor()
}

// selected returns the row under the cursor.
func (p *Panel) selected() (row, bool) {
	if p.cursor < 0 || p.cursor >= len(p.rows) {
		return row{}, false
	}
	return p.rows[p.cursor], true
}

// move shifts the cursor by delta rows, staying inside the tree.
func (p *Panel) move(delta int) {
	p.cursor = min(max(p.cursor+delta, 0), max(len(p.rows)-1, 0))
	p.scrollToCursor()
}

// toggle collapses or expands the selected group. Groups that are down have
// no children, so there is nothing to toggle.
func (p *Panel) toggle() {
	r, ok := p.selected()
	if !ok || r.kind != rowGroup || r.down() {
		return
	}
	p.collapsed[r.group] = !p.collapsed[r.group]
	p.rebuild()
}

// scrollToCursor adjusts the tree offset so the cursor is on screen.
func (p *Panel) scrollToCursor() {
	h := p.bodyHeight()
	switch {
	case p.cursor < p.offset:
		p.offset = p.cursor
	case p.cursor >= p.offset+h:
		p.offset = p.cursor - h + 1
	}
	p.offset = max(min(p.offset, len(p.rows)-h), 0)
}

// onKey handles a key press.
func (p *Panel) onKey(k tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(k, p.keys.Quit):
		p.Close()
		return tea.Quit
	case p.showHelp:
		if key.Matches(k, p.keys.Help, p.keys.Close) {
			p.showHelp = false
		}
	case key.Matches(k, p.keys.Help):
		p.showHelp = true
	case key.Matches(k, p.keys.NextTab):
		p.tab = (p.tab + 1) % tabCount
	case key.Matches(k, p.keys.PrevTab):
		p.tab = (p.tab + tabCount - 1) % tabCount
	case key.Matches(k, p.keys.Tab1):
		p.tab = tabContainers
	case key.Matches(k, p.keys.Tab2):
		p.tab = tabImages
	case key.Matches(k, p.keys.Tab3):
		p.tab = tabCleanup
	case p.tab != tabContainers:
		// The other tabs have no keys of their own yet.
	case key.Matches(k, p.keys.Up):
		p.move(-1)
	case key.Matches(k, p.keys.Down):
		p.move(1)
	case key.Matches(k, p.keys.Toggle):
		p.toggle()
	}
	return nil
}

// onClick selects a tab or a tree row; a click on a group also toggles it.
func (p *Panel) onClick(m tea.MouseClickMsg) {
	if m.Button != tea.MouseLeft {
		return
	}
	if m.Y == lineTabs {
		x := 0
		for i, label := range tabLabels {
			w := ansi.StringWidth(label) + 2 // " LABEL "
			if m.X >= x && m.X < x+w {
				p.tab = tab(i)
				return
			}
			x += w + 1
		}
		return
	}
	treeW, _ := p.paneWidths()
	idx := p.offset + m.Y - bodyTop
	if p.tab != tabContainers || p.showHelp || m.X >= treeW ||
		m.Y < bodyTop || m.Y >= bodyTop+p.bodyHeight() || idx >= len(p.rows) {
		return
	}
	p.cursor = idx
	p.scrollToCursor()
	if p.rows[idx].kind == rowGroup {
		p.toggle()
	}
}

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
	r, ok := p.selected()
	onGroup := ok && r.kind == rowGroup && !r.down()
	return components.HelpBar(p.keys.shortHelp(onGroup, p.tab), p.width, p.theme)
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
	lines := []string{
		padRight(t.Title.Render("devutils · docker"), p.width),
		p.tabsLine(),
		t.Border.Render(strings.Repeat("─", p.width)),
	}
	switch {
	case p.showHelp:
		lines = append(lines, p.fullHelpLines()...)
	case p.tab == tabContainers:
		lines = append(lines, p.containersBody()...)
	default:
		lines = append(lines, p.placeholderBody()...)
	}
	return strings.Join(append(lines, p.statusLine(), p.helpBar()), "\n")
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

// placeholderBody fills the tabs that later tasks implement.
func (p *Panel) placeholderBody() []string {
	lines := make([]string, p.bodyHeight())
	lines[0] = p.theme.Dim.Render(fit("Próximamente en esta pestaña.", p.width))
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

// capitalize upper-cases the first letter of a message, so error texts
// written to be wrapped ("no se pudo…") read as a sentence on their own.
func capitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}
