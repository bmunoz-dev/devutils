// Package markdownui is the interactive Markdown screen: a finder of
// documents that shows them in the browser and exports them.
package markdownui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"charm.land/bubbles/v2/cursor"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/markdown"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// FindFunc looks for documents under dir and gives them in batches; see
// markdown.Find.
type FindFunc func(ctx context.Context, dir string, batch func([]markdown.File)) error

// Deps is what the screen needs from outside. The functions run in commands,
// so they may take their time.
type Deps struct {
	Dir    string   // where to start searching
	Recent []string // folders used before, the last one first
	Home   string   // shown as "~"; empty shows whole paths
	Find   FindFunc
	// View shows a document in the browser and returns its address. With an
	// address and an error, only the browser failed.
	View     func(file string) (url string, err error)
	Export   func(file string, delivery, overwrite bool) (ExportResult, error)
	Remember func(dir string)
	Theme    tui.Theme
	FromMenu bool // esc goes back to the root menu
	PickOnly bool // enter chooses a document and ends; there is nothing else to do
}

// ExportResult is what Export did.
type ExportResult struct {
	Output       string
	Warnings     []markdown.Warning
	Diagrams     int
	NeedsConfirm bool // the target exists and is not ours; nothing was written
}

// question is the confirmation before replacing a file.
type question struct {
	confirm  components.Confirm
	target   string
	name     string // the document, as shown
	file     string // where it is; the finder may be in another folder by now
	delivery bool
}

// Model is the Bubble Tea model of the screen. Update changes it in place,
// and nothing else does.
type Model struct {
	deps   Deps
	theme  tui.Theme
	ctx    context.Context
	cancel context.CancelFunc
	w, h   int

	// The finder.
	dir        string
	findGen    uint64
	stopFind   context.CancelFunc
	finding    bool
	files      []markdown.File // all, the most recent first
	matches    []int           // indexes of files that match the filter, best first
	cursor     int             // in matches
	offset     int             // first row on screen
	cursorUsed bool            // the user moved the cursor; see addFiles
	input      textinput.Model

	folders *folderList // nil while the finder is shown
	foldGen uint64

	question *question // nil when nothing is being asked
	busy     string    // what is being done; empty when idle
	saving   bool      // it is an export, which must not be left half done
	leaving  bool      // the user wants to leave as soon as it ends
	note     note

	picked     string
	backToMenu bool
}

var _ tea.Model = (*Model)(nil)

// New builds the screen. Close must be called when it ends.
func New(d Deps) *Model {
	in := textinput.New()
	in.Prompt = "> "
	in.Placeholder = "buscar"
	// The command only makes the cursor blink; without it, it is steady.
	_ = in.Focus()
	ctx, cancel := context.WithCancel(context.Background())
	return &Model{
		deps: d, theme: d.Theme, ctx: ctx, cancel: cancel, stopFind: func() {},
		w: 80, h: 24, dir: d.Dir, input: in,
	}
}

// Close stops the search.
func (m *Model) Close() { m.cancel() }

// BackToMenu tells whether the user wants the root menu again.
func (m *Model) BackToMenu() bool { return m.backToMenu }

// Picked returns the document chosen with PickOnly, or "" if none was.
func (m *Model) Picked() string { return m.picked }

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd { return m.find(m.dir) }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	m.resizeInput()
	m.scroll()
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case filesMsg:
		return m.onFiles(msg)
	case foldersMsg:
		m.onFolders(msg)
	case viewedMsg:
		m.busy = ""
		m.note = viewNote(msg)
	case exportedMsg:
		return m.onExported(msg)
	case tea.KeyPressMsg:
		return m.onKey(msg)
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft && m.question == nil {
			m.clickRow(msg.Y - m.layout().listTop)
		}
	case tea.MouseWheelMsg:
		switch {
		case m.question != nil:
		case msg.Button == tea.MouseWheelUp:
			m.move(-1)
		case msg.Button == tea.MouseWheelDown:
			m.move(1)
		}
	case cursor.BlinkMsg:
	default: // a paste, for example
		if m.question == nil && m.folders == nil {
			return m.edit(msg)
		}
	}
	return nil
}

func (m *Model) onKey(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	switch {
	case k == "ctrl+c":
		m.backToMenu = false // esc may have asked for it, and be waiting
		return m.quit()
	case m.question != nil:
		return m.answer(msg)
	}
	switch k {
	case "up", "ctrl+p":
		m.move(-1)
		return nil
	case "down", "ctrl+n":
		m.move(1)
		return nil
	case "pgup":
		m.move(-m.layout().listH)
		return nil
	case "pgdown":
		m.move(m.layout().listH)
		return nil
	}
	if m.folders != nil {
		return m.onFolderKey(k)
	}
	switch k {
	case "esc":
		if m.input.Value() != "" {
			m.input.Reset()
			m.refilter("")
			return nil
		}
		if m.leaving {
			return nil // already waiting
		}
		m.backToMenu = m.deps.FromMenu
		return m.quit()
	case "ctrl+o":
		return m.openFolder(m.dir, "")
	case "enter":
		if m.deps.PickOnly {
			return m.pick()
		}
		return m.view()
	case "ctrl+e", "ctrl+d":
		if m.deps.PickOnly {
			return nil
		}
		name := m.selected()
		if name == "" {
			return nil
		}
		return m.export(name, m.path(name), k == "ctrl+d", false)
	}
	return m.edit(msg)
}

// quit ends the program. It would not wait for an export, and the page would
// be lost without a word, so then it leaves when the export ends. Asking for
// it again with ctrl+c does not wait.
func (m *Model) quit() tea.Cmd {
	if m.saving && !m.leaving {
		m.leaving = true
		m.busy += " Al terminar se cierra; ctrl+c sale sin esperar."
		return nil
	}
	m.cancel()
	return tea.Quit
}

// path is where a file of the finder is.
func (m *Model) path(name string) string { return filepath.Join(m.dir, filepath.FromSlash(name)) }

func (m *Model) pick() tea.Cmd {
	name := m.selected()
	if name == "" {
		return nil
	}
	m.picked = m.path(name)
	// Not in a command: the program ends now and could leave it half done.
	if m.useFolder(m.dir) {
		m.deps.Remember(m.dir)
	}
	return m.quit()
}

// act runs fn as a command, one at a time: a key pressed twice must not do
// the work twice. The message of fn clears busy.
func (m *Model) act(busy string, fn func() tea.Msg) tea.Cmd {
	if m.busy != "" {
		return nil
	}
	m.busy = busy
	return tea.Batch(fn, m.remember(m.dir))
}

func (m *Model) view() tea.Cmd {
	name := m.selected()
	if name == "" {
		return nil
	}
	file, view := m.path(name), m.deps.View
	return m.act("Abriendo "+name+"…", func() tea.Msg {
		url, err := view(file)
		return viewedMsg{name: name, url: url, err: err}
	})
}

func (m *Model) export(name, file string, delivery, overwrite bool) tea.Cmd {
	export := m.deps.Export
	if m.busy == "" {
		m.saving = true
	}
	return m.act("Exportando "+name+"…", func() tea.Msg {
		r, err := export(file, delivery, overwrite)
		return exportedMsg{name: name, file: file, delivery: delivery, result: r, err: err}
	})
}

func (m *Model) onExported(msg exportedMsg) tea.Cmd {
	leaving := m.leaving
	m.busy, m.saving, m.leaving = "", false, false
	if msg.err == nil && !msg.result.NeedsConfirm && leaving {
		return m.quit()
	}
	// It stays: a failure or a question has to be seen.
	m.backToMenu = false
	if msg.err != nil || !msg.result.NeedsConfirm {
		m.note = exportNote(msg, m.tilde(msg.result.Output))
		return nil
	}
	target := clean(filepath.Base(msg.result.Output))
	m.question = &question{
		confirm: components.NewConfirm("¿Reemplazar "+target+"?",
			[]string{"Ya existe junto al documento y no lo creó devutils."}, true),
		target: target, name: msg.name, file: msg.file, delivery: msg.delivery,
	}
	return nil
}

// answer handles a key while a question is open.
func (m *Model) answer(msg tea.KeyPressMsg) tea.Cmd {
	q := m.question
	var result components.ConfirmResult
	q.confirm, result = q.confirm.Update(msg)
	switch result {
	case components.ConfirmYes:
		m.question = nil
		return m.export(q.name, q.file, q.delivery, true)
	case components.ConfirmNo:
		m.question = nil
		m.note = note{lines: []string{"No se reemplazó " + q.target + "."}}
	}
	return nil
}

// useFolder puts dir first in the recent folders. It returns false if it
// already was, so there is nothing to save.
func (m *Model) useFolder(dir string) bool {
	if len(m.deps.Recent) > 0 && m.deps.Recent[0] == dir {
		return false
	}
	rest := slices.DeleteFunc(slices.Clone(m.deps.Recent), func(d string) bool { return d == dir })
	m.deps.Recent = append([]string{dir}, rest...)
	return true
}

// remember saves dir as the last folder used.
func (m *Model) remember(dir string) tea.Cmd {
	if !m.useFolder(dir) {
		return nil
	}
	save := m.deps.Remember
	return func() tea.Msg { save(dir); return nil }
}

// note is the message under the list. It stays until there is another.
type note struct {
	lines []string
	err   bool
}

func errorNote(err error) note { return note{lines: []string{"error: " + err.Error()}, err: true} }

func viewNote(msg viewedMsg) note {
	if msg.url == "" {
		return errorNote(msg.err)
	}
	n := note{lines: []string{"Viendo " + msg.name + ": se actualiza al guardar.", msg.url}}
	if msg.err != nil {
		n.lines = append(n.lines, fmt.Sprintf("No se pudo abrir el navegador (%v): abre tú esa dirección.", msg.err))
	}
	return n
}

// maxNoteWarnings is how many warnings are shown here. The page shown by View
// does not have the others: some only concern who receives an exported one.
const maxNoteWarnings = 4

func exportNote(msg exportedMsg, output string) note {
	if msg.err != nil {
		return errorNote(msg.err)
	}
	n := note{lines: []string{"Exportado: " + output}}
	if msg.result.Diagrams > 0 {
		n.lines = append(n.lines, "Tiene diagramas: compruébalos con enter antes de enviarla.")
	}
	for i, w := range msg.result.Warnings {
		if i == maxNoteWarnings {
			n.lines = append(n.lines, fmt.Sprintf("… y %d avisos más: «devutils markdown html --json» los da todos.", len(msg.result.Warnings)-i))
			break
		}
		text := "Aviso: " + w.Message
		if w.Line > 0 {
			text = fmt.Sprintf("Línea %d: %s", w.Line, w.Message)
		}
		n.lines = append(n.lines, text)
	}
	return n
}
