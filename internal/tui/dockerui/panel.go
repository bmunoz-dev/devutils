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
	"io"
	"os"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/cursor"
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
	Compose docker.Compose // Compose project actions and the project registry
	Runner  docker.Runner  // interactive docker CLI commands (the shell action)
	Shell   string         // shell for the "s" action; "" picks bash, then sh

	// Registry and ConfigProjects list projects that may be down, so they
	// still appear in the tree (see docker.DiscoverProjects).
	Registry       []docker.Project
	ConfigProjects map[string]string

	Refresh time.Duration // how often the container list reloads
	Theme   tui.Theme

	// FromMenu says the root menu opened the panel, so esc can go back to
	// it. Opened with `devutils docker` there is no menu behind.
	FromMenu bool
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
	deps    Deps
	theme   tui.Theme
	keys    keyMap
	termErr io.Writer       // the terminal's stderr, for commands run with tea.ExecProcess
	ctx     context.Context // cancelled by Close; parent of every engine call
	cancel  context.CancelFunc
	stats   *statsManager

	width, height int
	tab           tab
	showHelp      bool
	toMenu        bool // the user asked to go back to the root menu
	acting        int  // container and image actions still running (see act)
	status        status

	// At most one of these is open; it takes over the keyboard (see onKey).
	modal   *modal              // a confirmation over the body
	form    *formView           // a wizard or prompt (huh form)
	palette *components.Palette // the "/" action palette
	logs    *logsView           // full-screen logs of one container
	inspect *inspectView        // full-screen detail of one container
	logGen  uint64              // last log stream generation handed out
	wizard  *cleanupWizard      // the cleanup wizard, across its steps

	// followProject, when set, opens the logs of that project's first
	// running container after the next container reload (up wizard).
	followProject string

	containers []docker.Container
	loaded     bool // the first list arrived
	loading    bool // a list request is in flight
	rows       []row
	cursor     int             // index of the selected row
	offset     int             // first tree row on screen
	collapsed  map[string]bool // by group name, kept across reloads

	// Images tab.
	imageRows    []imageRow
	imagesLoaded bool
	imagesGen    uint64 // last image list request handed out
	imgCursor    int
	imgOffset    int
	pullGen      uint64 // last pull handed out
	pulling      bool   // a pull is running (only one at a time)

	// Cleanup tab.
	clean cleanupState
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
		keys:      newKeyMap(d.FromMenu),
		termErr:   os.Stderr,
		ctx:       ctx,
		cancel:    cancel,
		stats:     newStatsManager(ctx, d.Svc),
		width:     80, // until the first tea.WindowSizeMsg
		height:    24,
		collapsed: map[string]bool{},
	}
}

// BackToMenu tells, once the program ended, whether the user asked for the
// root menu instead of leaving devutils.
func (p *Panel) BackToMenu() bool { return p.toMenu }

// goToMenu ends the panel's program and leaves word that the menu comes next.
func (p *Panel) goToMenu() tea.Cmd {
	p.toMenu = true
	p.Close()
	return tea.Quit
}

// askMenu goes back to the menu. Closing the panel cancels its work, so it
// asks first if something the user started is still running.
func (p *Panel) askMenu() tea.Cmd {
	if !p.pulling && !p.clean.running && p.acting == 0 {
		return p.goToMenu()
	}
	p.modal = &modal{
		confirm: components.NewConfirm("¿Volver al menú?",
			[]string{"Hay una operación en curso y se cancelará."}, true),
		onYes: p.goToMenu,
	}
	return nil
}

// Close stops every stats stream and cancels pending engine calls. It is
// safe to call more than once.
func (p *Panel) Close() {
	p.closeLogs()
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
		p.moveImage(0)
		if p.logs != nil {
			p.resizeLogs()
			p.refreshLogs()
		}
		if p.form != nil {
			// The form gets the body area, minus its title lines.
			return p, p.updateForm(tea.WindowSizeMsg{Width: msg.Width - 4, Height: max(p.bodyHeight()-2, 1)})
		}
	case tickMsg:
		return p, tea.Batch(p.tick(), p.reload())
	case containersLoadedMsg:
		return p, p.onContainers(msg)
	case statsMsg:
		return p, p.stats.handle(msg)
	case logsOpenedMsg:
		return p, p.onLogsOpened(msg)
	case logLinesMsg:
		return p, p.onLogLines(msg)
	case inspectLoadedMsg:
		p.onInspectLoaded(msg)
	case actionDoneMsg:
		p.acting = max(p.acting-1, 0)
		if msg.err != nil {
			p.status = status{text: capitalize(msg.err.Error()), err: true}
		} else {
			p.status = status{text: msg.label}
		}
		if p.tab == tabImages {
			return p, tea.Batch(p.reload(), p.loadImages())
		}
		return p, p.reload()
	case imagesLoadedMsg:
		p.onImagesLoaded(msg)
	case pullLineMsg:
		return p, p.onPullLine(msg)
	case pullDoneMsg:
		return p, p.onPullDone(msg)
	case cleanupLoadedMsg:
		return p, p.onCleanupLoaded(msg)
	case wizardPlanMsg:
		p.onWizardPlan(msg)
	case cleanDoneMsg:
		return p, p.onCleanDone(msg)
	case composeDoneMsg:
		return p, p.onComposeDone(msg)
	case registryMsg:
		p.onRegistry(msg)
	case cursor.BlinkMsg:
		// Dropped: text cursors in forms stay steady, like in the palette.
	case tea.KeyPressMsg:
		return p, p.onKey(msg)
	case tea.MouseClickMsg:
		return p, p.onClick(msg)
	case tea.MouseWheelMsg:
		if p.logs != nil {
			switch msg.Button {
			case tea.MouseWheelUp:
				p.logs.vp.ScrollUp(3)
				p.logs.paused = true
			case tea.MouseWheelDown:
				p.logs.vp.ScrollDown(3)
			}
		} else if !p.overlayOpen() {
			var delta int
			switch msg.Button {
			case tea.MouseWheelUp:
				delta = -1
			case tea.MouseWheelDown:
				delta = 1
			}
			switch p.tab {
			case tabContainers:
				p.move(delta)
			case tabImages:
				p.moveImage(delta)
			}
		}
	default:
		// Anything else may be one of huh's internal messages (next field,
		// next group…): the open form needs it to make progress.
		if p.form != nil {
			return p, p.updateForm(msg)
		}
	}
	return p, nil
}

// overlayOpen reports whether something covers the tabs' own content.
func (p *Panel) overlayOpen() bool {
	return p.modal != nil || p.form != nil || p.palette != nil ||
		p.logs != nil || p.inspect != nil || p.showHelp
}

// setTab switches tabs and loads the data of the images and cleanup tabs,
// which (unlike the containers) are not refreshed on every tick.
func (p *Panel) setTab(t tab) tea.Cmd {
	p.tab = t
	switch t {
	case tabImages:
		return p.loadImages()
	case tabCleanup:
		return p.loadCleanup()
	}
	return nil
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
	cmd := p.stats.sync(msg.list)
	if name := p.followProject; name != "" {
		// Only if nothing else was opened meanwhile.
		p.followProject = ""
		if !p.overlayOpen() {
			cmd = tea.Batch(cmd, p.followLogs(name))
		}
	}
	return cmd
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
	// ctrl+c quits from anywhere; a plain q only quits from the tabs, since
	// inside the logs and inspect views it means "back" (and in a form it
	// is just a letter).
	if k.String() == "ctrl+c" {
		p.Close()
		return tea.Quit
	}
	// An open modal, form, palette or full-screen view gets the keys first.
	switch {
	case p.modal != nil:
		return p.onModalKey(k)
	case p.form != nil:
		return p.onFormKey(k)
	case p.palette != nil:
		return p.onPaletteKey(k)
	case p.logs != nil:
		return p.onLogsKey(k)
	case p.inspect != nil:
		p.onInspectKey(k)
		return nil
	}
	switch {
	case key.Matches(k, p.keys.Quit):
		p.Close()
		return tea.Quit
	case p.showHelp:
		if key.Matches(k, p.keys.Help, p.keys.Close) {
			p.showHelp = false
		}
		return nil
	case key.Matches(k, p.keys.Help):
		p.showHelp = true
		return nil
	case key.Matches(k, p.keys.Menu) && (p.tab != tabCleanup || p.wizard == nil):
		// While the cleanup wizard computes its plan, esc cancels that first
		// (see onCleanupKey).
		return p.askMenu()
	case key.Matches(k, p.keys.Palette):
		p.openPalette()
		return nil
	case key.Matches(k, p.keys.NextTab):
		return p.setTab((p.tab + 1) % tabCount)
	case key.Matches(k, p.keys.PrevTab):
		return p.setTab((p.tab + tabCount - 1) % tabCount)
	case key.Matches(k, p.keys.Tab1):
		return p.setTab(tabContainers)
	case key.Matches(k, p.keys.Tab2):
		return p.setTab(tabImages)
	case key.Matches(k, p.keys.Tab3):
		return p.setTab(tabCleanup)
	}
	switch p.tab {
	case tabImages:
		return p.onImagesKey(k)
	case tabCleanup:
		return p.onCleanupKey(k)
	}
	switch {
	case key.Matches(k, p.keys.Up):
		p.move(-1)
	case key.Matches(k, p.keys.Down):
		p.move(1)
	case key.Matches(k, p.keys.Toggle):
		p.toggle()
	default:
		r, ok := p.selected()
		switch {
		case !ok:
		case r.kind == rowContainer:
			return p.containerAction(p.containerKeyAction(k), r.container)
		case !r.standalone():
			return p.projectAction(p.projectKeyAction(k), r.project)
		}
	}
	return nil
}

// onClick selects a tab or a tree row; a click on a group also toggles it.
func (p *Panel) onClick(m tea.MouseClickMsg) tea.Cmd {
	if m.Button != tea.MouseLeft || p.modal != nil || p.form != nil || p.palette != nil ||
		p.logs != nil || p.inspect != nil {
		return nil
	}
	if m.Y == lineTabs {
		x := 0
		for i, label := range tabLabels {
			w := ansi.StringWidth(label) + 2 // " LABEL "
			if m.X >= x && m.X < x+w {
				return p.setTab(tab(i))
			}
			x += w + 1
		}
		return nil
	}
	treeW, _ := p.paneWidths()
	idx := p.offset + m.Y - bodyTop
	if p.tab != tabContainers || p.showHelp || m.X >= treeW ||
		m.Y < bodyTop || m.Y >= bodyTop+p.bodyHeight() || idx >= len(p.rows) {
		return nil
	}
	p.cursor = idx
	p.scrollToCursor()
	if p.rows[idx].kind == rowGroup {
		p.toggle()
	}
	return nil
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
