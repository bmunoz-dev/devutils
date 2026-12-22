package markdownui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/markdown"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// fake records what the screen asks for.
type fake struct {
	files      map[string][]string // by folder, the most recent first
	viewed     []string
	exported   []string // "file delivery overwrite"
	remembered []string
	searched   []string
	result     ExportResult
	viewURL    string
	err        error
}

func (f *fake) deps(dir string) Deps {
	return Deps{
		Dir: dir,
		Find: func(_ context.Context, dir string, batch func([]markdown.File)) error {
			f.searched = append(f.searched, dir)
			batch(docs(f.files[dir]...))
			return nil
		},
		View: func(file string) (string, error) {
			f.viewed = append(f.viewed, file)
			return f.viewURL, f.err
		},
		Export: func(file string, delivery, overwrite bool) (ExportResult, error) {
			f.exported = append(f.exported, fmt.Sprintf("%s %v %v", filepath.Base(file), delivery, overwrite))
			if overwrite {
				return ExportResult{Output: f.result.Output}, f.err
			}
			return f.result, f.err
		},
		Remember: func(dir string) { f.remembered = append(f.remembered, dir) },
		Theme:    tui.NewTheme("default", false),
	}
}

// docs makes files, each one an hour older than the one before.
func docs(paths ...string) []markdown.File {
	out := make([]markdown.File, len(paths))
	for i, p := range paths {
		out[i] = markdown.File{Path: p, Size: 2048, ModTime: time.Now().Add(-time.Duration(i) * time.Hour)}
	}
	return out
}

// open starts the screen at 100x24 and waits for the search to end.
func open(t *testing.T, d Deps) *Model {
	t.Helper()
	m := New(d)
	t.Cleanup(m.Close)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	drain(t, m, m.Init())
	return m
}

// drain runs cmd and those that come from its messages.
func drain(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0; steps++ {
		if steps > 1000 {
			t.Fatal("the commands do not settle")
		}
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil, tea.QuitMsg:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			_, next := m.Update(msg)
			queue = append(queue, next)
		}
	}
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	if c, ok := strings.CutPrefix(s, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func press(t *testing.T, m *Model, keys ...string) {
	t.Helper()
	for _, k := range keys {
		_, cmd := m.Update(key(k))
		drain(t, m, cmd)
	}
}

func typeText(t *testing.T, m *Model, s string) {
	t.Helper()
	for _, r := range s {
		press(t, m, string(r))
	}
}

// quits presses k and tells whether the program ends.
func quits(m *Model, k string) bool {
	_, cmd := m.Update(key(k))
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func view(m *Model) string { return ansi.Strip(m.View().Content) }

func has(t *testing.T, m *Model, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(view(m), w) {
			t.Errorf("the screen lacks %q:\n%s", w, view(m))
		}
	}
}

func lacks(t *testing.T, m *Model, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(view(m), w) {
			t.Errorf("the screen should not have %q:\n%s", w, view(m))
		}
	}
}

func TestFinder_Filter(t *testing.T) {
	f := &fake{files: map[string][]string{"/p": {"LEEME.md", "docs/sdd/02-arquitectura.md", "docs/sdd/07-arquitectura-datos.md", "docs/visión.md", "q.md"}}}
	m := open(t, f.deps("/p"))
	has(t, m, "devutils · markdown", "/p", "5 documentos", "LEEME.md", "2 KB", "hace 1 h")
	typeText(t, m, "sdd arq")
	has(t, m, "2 de 5", "02-arquitectura.md")
	lacks(t, m, "LEEME.md")
	press(t, m, "esc")
	typeText(t, m, "vision") // without the accent
	has(t, m, "1 de 5", "docs/visión.md")
	press(t, m, "esc")
	typeText(t, m, "q")
	if m.input.Value() != "q" {
		t.Error("q is a letter here")
	}
	press(t, m, "esc")
	typeText(t, m, "zzz")
	has(t, m, "0 de 5", "Nada coincide con «zzz»")
	press(t, m, "enter")
	if len(f.viewed) > 0 {
		t.Error("there was nothing to show")
	}
}

func TestFinder_Empty(t *testing.T) {
	has(t, open(t, (&fake{}).deps("/p")), "No hay documentos Markdown", "ctrl+o")
}

func TestFinder_SearchFails(t *testing.T) {
	d := (&fake{}).deps("/p")
	d.Find = func(context.Context, string, func([]markdown.File)) error { return errors.New("sin permiso") }
	has(t, open(t, d), "error: sin permiso")
}

// The list grows while the user is already looking at it.
func TestFinder_Batches(t *testing.T) {
	m := New((&fake{}).deps("/p"))
	defer m.Close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m.Init()
	has(t, m, "buscando…")
	batch := func(gen uint64, names ...string) { m.Update(filesMsg{gen: gen, files: docs(names...), src: closed()}) }
	batch(m.findGen, "b.md", "c.md")
	if s := m.selected(); s != "b.md" {
		t.Errorf("selected %q", s)
	}
	newer := docs("a.md")
	newer[0].ModTime = time.Now().Add(time.Hour)
	m.Update(filesMsg{gen: m.findGen, files: newer, src: closed()})
	if s := m.selected(); s != "a.md" {
		t.Errorf("untouched, the cursor should stay at the top: %q", s)
	}
	m.Update(key("down"))
	newer[0].Path = "aa.md"
	m.Update(filesMsg{gen: m.findGen, files: newer, src: closed()})
	if s := m.selected(); s != "b.md" {
		t.Errorf("the highlighted file moved: %q", s)
	}
	m.Update(key("c"))
	batch(m.findGen, "zcz.md", "nada.md")
	has(t, m, "2 de 6")
	lacks(t, m, "nada.md")
	batch(m.findGen-1, "viejo-c.md")
	lacks(t, m, "viejo-c.md")
}

func closed() *fileSource {
	c := make(chan []markdown.File)
	close(c)
	return &fileSource{files: c, err: make(chan error, 1)}
}

func TestFinder_ViewAndExport(t *testing.T) {
	f := &fake{files: map[string][]string{"/p": {"a.md", "sub/b.md"}}, viewURL: "http://127.0.0.1:1/x/0/a.md"}
	m := open(t, f.deps("/p"))
	press(t, m, "down", "enter")
	if !slices.Equal(f.viewed, []string{filepath.Join("/p", "sub", "b.md")}) {
		t.Errorf("viewed %v", f.viewed)
	}
	has(t, m, "Viendo sub/b.md", f.viewURL)
	if !slices.Equal(f.remembered, []string{"/p"}) {
		t.Errorf("a folder that was used should be remembered: %v", f.remembered)
	}

	f.err = errors.New("sin navegador")
	press(t, m, "enter")
	has(t, m, f.viewURL, "sin navegador")
	f.err, f.viewURL = errors.New("roto"), ""
	press(t, m, "enter")
	has(t, m, "error: roto")
	f.err = nil

	f.result = ExportResult{Output: "/p/a.html", Diagrams: 1, Warnings: []markdown.Warning{{Message: "falta «x.png»", Line: 3}}}
	press(t, m, "up", "ctrl+e")
	has(t, m, "/p/a.html", "Línea 3: falta «x.png»", "diagramas")
	press(t, m, "ctrl+d")
	if !slices.Equal(f.exported, []string{"a.md false false", "a.md true false"}) {
		t.Errorf("exported %v", f.exported)
	}
}

func TestFinder_AsksBeforeReplacing(t *testing.T) {
	f := &fake{files: map[string][]string{"/p": {"a.md"}}, result: ExportResult{Output: "/p/a.html", NeedsConfirm: true}}
	m := open(t, f.deps("/p"))
	press(t, m, "ctrl+d")
	has(t, m, "a.html", "no lo creó devutils")
	press(t, m, "enter") // "No" has the focus
	if len(f.exported) != 1 {
		t.Fatalf("a stray enter replaced the file: %v", f.exported)
	}
	has(t, m, "No se reemplazó")
	press(t, m, "ctrl+d", "s")
	if got := f.exported[len(f.exported)-1]; got != "a.md true true" {
		t.Errorf("exported %q", got)
	}
}

// A second key while the first is still working must not repeat the work.
func TestFinder_OneActionAtATime(t *testing.T) {
	f := &fake{files: map[string][]string{"/p": {"a.md"}}}
	m := open(t, f.deps("/p"))
	_, first := m.Update(key("ctrl+e"))
	has(t, m, "Exportando a.md")
	if _, second := m.Update(key("ctrl+e")); second != nil {
		t.Error("the second key should do nothing")
	}
	drain(t, m, first)
	if len(f.exported) != 1 {
		t.Errorf("exported %v", f.exported)
	}
}

func TestQuitting(t *testing.T) {
	f := &fake{files: map[string][]string{"/p": {"a.md"}}}
	for _, fromMenu := range []bool{false, true} {
		d := f.deps("/p")
		d.FromMenu = fromMenu
		m := open(t, d)
		label := map[bool]string{true: "esc menú", false: "esc salir"}[fromMenu]
		has(t, m, label)
		typeText(t, m, "a")
		if quits(m, "esc") || m.input.Value() != "" {
			t.Error("the first esc should only clear the filter")
		}
		if !quits(m, "esc") || m.BackToMenu() != fromMenu {
			t.Errorf("fromMenu=%v: esc gave BackToMenu=%v", fromMenu, m.BackToMenu())
		}
		m = open(t, d)
		if !quits(m, "ctrl+c") || m.BackToMenu() {
			t.Error("ctrl+c should leave devutils")
		}
		if m.ctx.Err() == nil {
			t.Error("leaving should stop the search")
		}
	}
}

func TestPickOnly(t *testing.T) {
	f := &fake{files: map[string][]string{"/p": {"a.md", "b.md"}}}
	d := f.deps("/p")
	d.PickOnly = true
	m := open(t, d)
	has(t, m, "enter elegir", "ctrl+o carpeta", "esc salir")
	lacks(t, m, "ctrl+e", "ctrl+d")
	press(t, m, "ctrl+e", "down")
	if len(f.exported) > 0 {
		t.Error("ctrl+e should do nothing")
	}
	if !quits(m, "enter") || m.Picked() != filepath.Join("/p", "b.md") {
		t.Errorf("picked %q", m.Picked())
	}
	m = open(t, d)
	if !quits(m, "esc") || m.Picked() != "" {
		t.Error("esc should pick nothing")
	}
}

func TestFolders(t *testing.T) {
	root := t.TempDir()
	at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	for _, p := range []string{"uno/dentro", "dos", ".oculta", "reciente"} {
		if err := os.MkdirAll(at(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(at("archivo.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fake{files: map[string][]string{root: {"raiz.md"}, at("uno"): {"en-uno.md"}, at("reciente"): {"nuevo.md"}}}
	d := f.deps(root)
	d.Home = root
	d.Recent = []string{root, at("reciente"), at("borrada")}

	m := open(t, d)
	press(t, m, "ctrl+o")
	has(t, m, "Recientes", "~"+string(filepath.Separator)+"reciente", "..", "dos", "uno", "ctrl+s buscar aquí")
	lacks(t, m, "borrada", ".oculta", "archivo.md")
	press(t, m, "esc")
	has(t, m, "raiz.md")
	if len(f.searched) != 1 || len(f.remembered) != 0 {
		t.Error("esc should change nothing")
	}

	// Enter goes into a folder and ctrl+s searches the one that is shown.
	press(t, m, "ctrl+o")
	goTo(t, m, at("uno"))
	press(t, m, "enter")
	has(t, m, "dentro")
	press(t, m, "ctrl+s")
	has(t, m, "en-uno.md")
	lacks(t, m, "raiz.md")
	if !slices.Equal(f.remembered, []string{at("uno")}) {
		t.Errorf("remembered %v", f.remembered)
	}

	// Going up leaves the cursor on the folder it came from.
	press(t, m, "ctrl+o")
	for m.folders.entries[m.folders.cursor].label != ".." {
		press(t, m, "down")
	}
	press(t, m, "enter")
	if e := m.folders.entries[m.folders.cursor]; e.path != at("uno") {
		t.Errorf("the cursor is on %q", e.path)
	}

	// A recent folder is searched at once.
	goTo(t, m, at("reciente"))
	press(t, m, "enter")
	has(t, m, "nuevo.md")
}

// goTo highlights the first row of the folder list with that path.
func goTo(t *testing.T, m *Model, path string) {
	t.Helper()
	for range m.folders.entries {
		press(t, m, "up")
	}
	for range m.folders.entries {
		if m.folders.entries[m.folders.cursor].path == path {
			return
		}
		press(t, m, "down")
	}
	t.Fatalf("%s is not in the list:\n%s", path, view(m))
}

func TestFolders_Unreadable(t *testing.T) {
	m := open(t, (&fake{}).deps(filepath.Join(t.TempDir(), "nada")))
	press(t, m, "ctrl+o")
	has(t, m, "error:", "..")
}

func TestMouse(t *testing.T) {
	m := open(t, (&fake{files: map[string][]string{"/p": {"a.md", "b.md", "c.md"}}}).deps("/p"))
	y := slices.IndexFunc(strings.Split(view(m), "\n"), func(l string) bool { return strings.Contains(l, "c.md") })
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 3, Y: y})
	if m.selected() != "c.md" {
		t.Errorf("selected %q", m.selected())
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.selected() != "b.md" {
		t.Errorf("selected %q", m.selected())
	}
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 3, Y: 0})
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 3, Y: y + 5})
	if m.selected() != "b.md" {
		t.Error("a click outside the list should do nothing")
	}
}

// File names come from the disk: a control character must not reach the
// terminal, which would obey it.
func TestView_ControlCharacters(t *testing.T) {
	f := &fake{files: map[string][]string{"/p": {"a\x1b]0;x\x07\nb.md"}}, result: ExportResult{Output: "/p/\x1b[2J.html"}}
	m := open(t, f.deps("/p"))
	press(t, m, "ctrl+e")
	for _, bad := range []string{"\x1b]0;x", "\x07", "\x1b[2J"} {
		if strings.Contains(m.View().Content, bad) {
			t.Errorf("%q reached the terminal", bad)
		}
	}
}

func TestView_FitsEverySize(t *testing.T) {
	long := strings.Repeat("carpeta-larguísima/", 12) + "descripción-de-la-visión.md"
	f := &fake{
		files:  map[string][]string{"/p": append([]string{long, "日本語のとても長い名前のファイル.md"}, strings.Fields(strings.Repeat("a.md ", 80))...)},
		result: ExportResult{Output: "/p/" + long, NeedsConfirm: true, Warnings: []markdown.Warning{{Message: long}, {Message: "b"}, {Message: "c"}, {Message: "d"}, {Message: "e"}}},
	}
	f.viewURL = "http://127.0.0.1:1/" + long
	states := map[string]func(m *Model){
		"list":    func(*Model) {},
		"nothing": func(m *Model) { typeText(t, m, "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzz") },
		"viewing": func(m *Model) { press(t, m, "enter") },
		"asking":  func(m *Model) { press(t, m, "ctrl+e") },
		"report": func(m *Model) {
			f.result.NeedsConfirm = false
			press(t, m, "ctrl+e")
			f.result.NeedsConfirm = true
		},
		"folders": func(m *Model) { press(t, m, "ctrl+o") },
	}
	for name, prepare := range states {
		m := open(t, f.deps("/p"))
		prepare(m)
		for w := 20; w <= 160; w += 7 {
			for h := 6; h <= 50; h++ {
				m.Update(tea.WindowSizeMsg{Width: w, Height: h})
				lines := strings.Split(m.View().Content, "\n")
				if len(lines) > h {
					t.Fatalf("%s, %dx%d: %d lines", name, w, h, len(lines))
				}
				for _, l := range lines {
					if ansi.StringWidth(l) > w {
						t.Fatalf("%s, %dx%d: a line of %d cells: %q", name, w, h, ansi.StringWidth(l), ansi.Strip(l))
					}
				}
				if name == "asking" && (!strings.Contains(view(m), "eemplazar") || !strings.Contains(view(m), "s/y")) {
					t.Fatalf("%dx%d: the question cannot be read:\n%s", w, h, view(m))
				}
			}
		}
	}
}

// The highlighted file is always on screen.
func TestView_CursorStaysVisible(t *testing.T) {
	names := make([]string, 60)
	for i := range names {
		names[i] = fmt.Sprintf("doc%02d.md", i)
	}
	m := open(t, (&fake{files: map[string][]string{"/p": names}}).deps("/p"))
	for range 59 {
		press(t, m, "down")
	}
	has(t, m, "doc59.md")
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 8})
	has(t, m, "doc59.md")
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 40})
	has(t, m, "doc59.md", "doc40.md")
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.Local)
	for ago, want := range map[time.Duration]string{
		-time.Hour: "ahora", 20 * time.Second: "ahora", 5 * time.Minute: "hace 5 min", 3 * time.Hour: "hace 3 h",
		26 * time.Hour: "ayer", 4 * 24 * time.Hour: "hace 4 días", 60 * 24 * time.Hour: "2026-10-23",
	} {
		if got := age(now, now.Add(-ago)); got != want {
			t.Errorf("%v: got %q, want %q", ago, got, want)
		}
	}
	for n, want := range map[int64]string{0: "0 B", 900: "900 B", 2048: "2 KB", 3 << 20: "3,0 MB"} {
		if got := size(n); got != want {
			t.Errorf("%d: got %q, want %q", n, got, want)
		}
	}
}

// A small window has room for few keys: how to leave must be among them.
func TestView_SmallWindowSaysHowToLeave(t *testing.T) {
	m := open(t, (&fake{files: map[string][]string{"/p": {"a.md"}}}).deps("/p"))
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 8})
	has(t, m, "enter ver", "esc salir")
}

// The answer may arrive when the finder is already in another folder, which
// may have a file with the same name.
func TestFinder_ReplacesTheFileItAskedAbout(t *testing.T) {
	f := &fake{files: map[string][]string{"/a": {"LEEME.md"}, "/b": {"LEEME.md"}}, result: ExportResult{Output: "/a/LEEME.html", NeedsConfirm: true}}
	var asked []string
	d := f.deps("/a")
	export := d.Export
	d.Export = func(file string, delivery, overwrite bool) (ExportResult, error) {
		asked = append(asked, file)
		return export(file, delivery, overwrite)
	}
	m := open(t, d)
	_, slow := m.Update(key("ctrl+e"))
	drain(t, m, m.searchIn("/b"))
	drain(t, m, slow)
	press(t, m, "s")
	want := filepath.Join("/a", "LEEME.md")
	if !slices.Equal(asked, []string{want, want}) {
		t.Errorf("exported %v", asked)
	}
}

// Leaving in the middle of an export would leave it half done.
func TestQuitting_WaitsForTheExport(t *testing.T) {
	exporting := func(f *fake, k string) (*Model, tea.Msg) {
		t.Helper()
		f.files = map[string][]string{"/p": {"a.md"}}
		d := f.deps("/p")
		d.FromMenu = true
		m := open(t, d)
		m.useFolder("/p") // so the only command is the export
		_, cmd := m.Update(key("ctrl+e"))
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			msg = batch[0]()
		}
		if quits(m, k) || m.ctx.Err() != nil {
			t.Fatalf("%s left without waiting", k)
		}
		has(t, m, "Exportando a.md", "ctrl+c")
		return m, msg
	}
	ends := func(m *Model, msg tea.Msg) bool {
		_, cmd := m.Update(msg)
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	if m, msg := exporting(&fake{}, "esc"); !ends(m, msg) || !m.BackToMenu() {
		t.Error("esc: it should go back to the menu when the export ends")
	}
	if m, msg := exporting(&fake{}, "ctrl+c"); !ends(m, msg) || m.BackToMenu() {
		t.Error("ctrl+c: it should leave when the export ends")
	}
	if m, _ := exporting(&fake{}, "ctrl+c"); !quits(m, "ctrl+c") {
		t.Error("a second ctrl+c should not wait")
	}
	if m, _ := exporting(&fake{}, "esc"); !quits(m, "ctrl+c") || m.BackToMenu() {
		t.Error("esc and then ctrl+c should leave devutils")
	}
	// A failure or a question has to be seen.
	m, msg := exporting(&fake{err: errors.New("disco lleno")}, "esc")
	if ends(m, msg) || m.BackToMenu() {
		t.Error("it left with an error that nobody saw")
	}
	has(t, m, "disco lleno")
	m, msg = exporting(&fake{result: ExportResult{NeedsConfirm: true, Output: "/p/a.html"}}, "esc")
	if ends(m, msg) || m.question == nil {
		t.Error("it left without asking")
	}
}

func TestView_ControlCharactersInTheFolder(t *testing.T) {
	m := open(t, (&fake{}).deps("/p/a\nb\x1b[31mc"))
	first, _, _ := strings.Cut(m.View().Content, "\n")
	if line := ansi.Strip(first); !strings.Contains(line, "a\uFFFDb\uFFFD[31mc") {
		t.Errorf("title = %q", line)
	}
}

// The page that enter shows does not have the warnings of an export, so the
// screen must not send anybody there.
func TestExport_WhereTheOtherWarningsAre(t *testing.T) {
	f := &fake{files: map[string][]string{"/p": {"a.md"}}}
	f.result = ExportResult{Output: "/p/a.html", Warnings: make([]markdown.Warning, maxNoteWarnings+2)}
	m := open(t, f.deps("/p"))
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	press(t, m, "ctrl+e")
	has(t, m, "2 avisos más", "markdown html --json")
	lacks(t, m, "se ven todos en la página")
}
