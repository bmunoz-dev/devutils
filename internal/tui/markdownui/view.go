package markdownui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// The screen, from top to bottom: title, text box, list, message and keys.
// In a tall enough window there are lines around the list.

const (
	rulesFrom   = 12 // window height with room for the lines
	columnsFrom = 60 // window width with room for the date and the size
	boxFrom     = 56 // window width where the question fits in a box
	ageWidth    = 11 // "hace 59 min"
	sizeWidth   = 8  // "999,9 MB"
)

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(strings.Join(m.render(), "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// layout is what each part of the screen gets.
type layout struct {
	rules          bool
	listTop, listH int
	note, help     []string
}

func (m *Model) layout() layout {
	l := layout{rules: m.h >= rulesFrom, listTop: 2, note: m.noteLines()}
	l.help = strings.Split(components.HelpBar(m.keys(), m.w, m.theme), "\n")
	used := 2 + len(l.note)
	if l.rules {
		l.listTop++
		used += 2
	} else {
		l.help = l.help[:1]
	}
	l.listH = max(m.h-used-len(l.help), 1)
	return l
}

func (m *Model) render() []string {
	lines := []string{m.titleLine()}
	if m.question != nil {
		lines = append(lines, m.questionLines()...)
		return lines[:min(len(lines), m.h)]
	}
	l := m.layout()
	rule := m.theme.Border.Render(strings.Repeat("─", max(m.w, 0)))
	lines = append(lines, m.inputLine())
	if l.rules {
		lines = append(lines, rule)
	}
	lines = append(lines, m.listLines(l.listH)...)
	if l.rules {
		lines = append(lines, rule)
	}
	lines = append(append(lines, l.note...), l.help...)
	return lines[:min(len(lines), m.h)]
}

// keys are the hints of the help bar.
func (m *Model) keys() []components.KeyHint {
	if m.folders != nil {
		return []components.KeyHint{{Key: "enter", Label: "entrar"}, {Key: "ctrl+s", Label: "buscar aquí"}, {Key: "esc", Label: "volver"}}
	}
	esc := components.KeyHint{Key: "esc", Label: "salir"}
	switch {
	case m.input.Value() != "":
		esc.Label = "borrar filtro"
	case m.deps.FromMenu:
		esc.Label = "menú"
	}
	folder := components.KeyHint{Key: "ctrl+o", Label: "carpeta"}
	if m.deps.PickOnly {
		return []components.KeyHint{{Key: "enter", Label: "elegir"}, folder, esc}
	}
	view := components.KeyHint{Key: "enter", Label: "ver"}
	export := components.KeyHint{Key: "ctrl+e", Label: "exportar"}
	delivery := components.KeyHint{Key: "ctrl+d", Label: "entrega"}
	if m.h < rulesFrom { // only the first ones will fit
		return []components.KeyHint{view, esc, export, delivery, folder}
	}
	return []components.KeyHint{view, export, delivery, folder, esc}
}

func (m *Model) titleLine() string {
	title := "devutils · markdown"
	dir := m.dir
	if m.folders != nil {
		dir = m.folders.dir
	}
	room := m.w - ansi.StringWidth(title) - 2
	if room < 8 {
		return m.theme.Title.Render(fit(title, m.w))
	}
	where := shorten(m.tilde(dir), room)
	gap := m.w - ansi.StringWidth(title) - ansi.StringWidth(where)
	return m.theme.Title.Render(title) + strings.Repeat(" ", gap) + m.theme.Muted.Render(where)
}

func (m *Model) inputLine() string {
	if m.folders != nil {
		return m.theme.Muted.Render(fit("Elige la carpeta donde buscar", m.w))
	}
	count := m.countText()
	return padRight(m.input.View(), m.w-ansi.StringWidth(count)) + m.theme.Muted.Render(count)
}

// countText tells how many documents there are and how many match. It is
// empty if the text box needs the whole line.
func (m *Model) countText() string {
	count := fmt.Sprintf(" %d de %d", len(m.matches), len(m.files))
	if m.input.Value() == "" {
		count = fmt.Sprintf(" %d documentos", len(m.files))
		if len(m.files) == 1 {
			count = " 1 documento"
		}
	}
	if m.finding {
		count = " buscando…" + count
	}
	if m.w-ansi.StringWidth(count) < 12 {
		return ""
	}
	return count
}

// resizeInput gives the text box the room that the count leaves.
func (m *Model) resizeInput() {
	// Besides the text there are the prompt and the cursor at the end.
	m.input.SetWidth(max(m.w-ansi.StringWidth(m.countText())-ansi.StringWidth(m.input.Prompt)-1, 1))
	m.input.SetCursor(m.input.Position()) // makes it scroll to the cursor
}

// listLines draws exactly h rows.
func (m *Model) listLines(h int) []string {
	lines := make([]string, h)
	if m.folders != nil {
		m.folderLines(lines)
		return lines
	}
	if len(m.matches) == 0 {
		text := "No hay documentos Markdown en esta carpeta. Con ctrl+o eliges otra."
		switch {
		case m.finding:
			text = "Buscando documentos…"
		case len(m.files) > 0:
			text = "Nada coincide con «" + m.input.Value() + "». Con esc se borra el filtro."
		}
		copy(lines, strings.Split(ansi.Wrap(text, max(m.w, 1), ""), "\n"))
		return lines
	}
	now := time.Now()
	for i := range lines {
		row := m.offset + i
		if row >= len(m.matches) {
			break
		}
		f := m.files[m.matches[row]]
		info := ""
		if m.w >= columnsFrom {
			info = fmt.Sprintf("  %-*s  %*s ", ageWidth, age(now, f.ModTime), sizeWidth, size(f.Size))
		}
		nameW := m.w - 1 - ansi.StringWidth(info)
		name := " " + padRight(shorten(clean(f.Path), nameW), nameW)
		if row == m.cursor {
			lines[i] = m.theme.Selected.Render(name + info)
		} else {
			lines[i] = name + m.theme.Muted.Render(info)
		}
	}
	return lines
}

func (m *Model) folderLines(lines []string) {
	l := m.folders
	if l.loading {
		lines[0] = fit("Leyendo la carpeta…", m.w)
	}
	for i := range lines {
		row := l.offset + i
		if row >= len(l.entries) {
			break
		}
		e := l.entries[row]
		label := shorten(clean(e.label), m.w-3)
		switch {
		case e.path == "":
			lines[i] = m.theme.Muted.Render(shorten(clean(e.label), m.w))
		case row == l.cursor:
			lines[i] = m.theme.Selected.Render(padRight("  "+label, m.w))
		default:
			lines[i] = "  " + label
		}
	}
}

// noteLines is the message, in at most a third of the window. There is
// always a line for it, so the list does not jump with the first one.
func (m *Model) noteLines() []string {
	n := m.note
	if m.busy != "" {
		n = note{lines: []string{m.busy}}
	}
	style := m.theme.Status
	if n.err {
		style = m.theme.Danger
	}
	var out []string
	for _, line := range n.lines {
		out = append(out, strings.Split(ansi.Wrap(clean(line), max(m.w, 1), "/"), "\n")...)
	}
	if limit := max(m.h/3, 1); len(out) > limit {
		out = out[:limit]
		out[limit-1] = ansi.Truncate(out[limit-1], max(m.w-1, 0), "") + "…"
	}
	if len(out) == 0 {
		return []string{""}
	}
	for i := range out {
		out[i] = style.Render(ansi.Truncate(out[i], m.w, "…"))
	}
	return out
}

// questionLines draws the question in the middle of the screen, or without
// a box where it does not fit.
func (m *Model) questionLines() []string {
	q, room := m.question, m.h-1
	c := q.confirm
	c.Title = "¿Reemplazar " + shorten(q.target, m.w-22) + "?"
	box := strings.Split(c.View(m.theme, m.w), "\n")
	if m.w < boxFrom || len(box) > room {
		return []string{
			m.theme.Danger.Render(fit("¿Reemplazar "+shorten(q.target, m.w-13)+"?", m.w)),
			fit("No lo creó devutils.", m.w),
			m.theme.Muted.Render(fit("s/y sí · n/esc no", m.w)),
		}
	}
	lines := make([]string, (room-len(box))/2)
	for _, l := range box {
		lines = append(lines, strings.Repeat(" ", max((m.w-ansi.StringWidth(l))/2, 0))+l)
	}
	return lines
}

// tilde shortens a path inside the home folder.
func (m *Model) tilde(path string) string {
	if home := m.deps.Home; home != "" {
		if path == home {
			return "~"
		}
		if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
			return "~" + string(filepath.Separator) + rest
		}
	}
	return path
}

// ---- small text helpers ----

// clean removes the control characters of a text that comes from outside,
// such as a file name: the terminal would obey them.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '�'
		}
		return r
	}, s)
}

// fit cuts or pads plain text to exactly width cells.
func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return padRight(ansi.Truncate(s, width, "…"), width)
}

// padRight adds spaces until s, which may have styles, is width cells wide.
func padRight(s string, width int) string {
	return s + strings.Repeat(" ", max(width-ansi.StringWidth(s), 0))
}

// shorten cuts a path at the beginning: its end is what tells files apart.
func shorten(s string, width int) string {
	if width <= 0 {
		return ""
	}
	// Cutting through a wide character can leave one cell too many.
	for cut := ansi.StringWidth(s) - width + 1; ansi.StringWidth(s) > width; cut++ {
		if short := ansi.TruncateLeft(s, cut, "…"); ansi.StringWidth(short) <= width {
			return short
		}
	}
	return s
}

// age says how long ago t was, or its date after a week.
func age(now, t time.Time) string {
	ago := now.Sub(t)
	midnight := func(t time.Time) time.Time {
		y, m, d := t.Local().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	days := int(midnight(now).Sub(midnight(t)).Hours() / 24)
	switch {
	case ago < time.Minute:
		return "ahora"
	case ago < time.Hour:
		return fmt.Sprintf("hace %d min", int(ago.Minutes()))
	case ago < 24*time.Hour:
		return fmt.Sprintf("hace %d h", int(ago.Hours()))
	case days == 1:
		return "ayer"
	case days < 7:
		return fmt.Sprintf("hace %d días", days)
	}
	return t.Local().Format("2006-01-02")
}

// size writes a file size.
func size(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(1<<20)), ".", ",", 1)
}
