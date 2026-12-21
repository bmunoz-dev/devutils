package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// MenuItem is one entry of the root menu.
type MenuItem struct {
	ID      string // returned by Menu.Selected when the entry is chosen
	Title   string
	Desc    string
	Enabled bool // false for utilities that do not exist yet
}

// comingSoonNote is the status line shown when a disabled entry is chosen.
const comingSoonNote = "Próximamente: esta utilidad todavía no está disponible."

// Menu is the Bubble Tea model of the root menu. Disabled entries can be
// highlighted (so the user sees what is coming) but not chosen.
type Menu struct {
	items    []MenuItem
	theme    Theme
	cursor   int
	selected string // ID of the chosen entry; empty until one is chosen
	note     string // status line under the list
}

var _ tea.Model = Menu{}

// NewMenu builds a menu with the cursor on the first entry.
func NewMenu(items []MenuItem, theme Theme) Menu {
	return Menu{items: items, theme: theme}
}

// Selected returns the ID of the chosen entry, or "" if the user quit
// without choosing (or has not chosen yet).
func (m Menu) Selected() string { return m.selected }

// Init implements tea.Model; the menu needs no startup work.
func (m Menu) Init() tea.Cmd { return nil }

// Update moves the cursor, chooses an entry or quits.
func (m Menu) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
		m.note = ""
	case "down", "j":
		m.cursor = min(m.cursor+1, len(m.items)-1)
		m.note = ""
	case "enter":
		if len(m.items) == 0 {
			return m, nil
		}
		item := m.items[m.cursor]
		if !item.Enabled {
			m.note = comingSoonNote
			return m, nil
		}
		m.selected = item.ID
		return m, tea.Quit
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

// View draws the header, the entries, the status note and the help line.
func (m Menu) View() tea.View {
	t := m.theme
	var b strings.Builder
	b.WriteString(t.Title.Render("devutils") + "\n")
	b.WriteString(t.Muted.Render("Utilidades de desarrollo desde la terminal") + "\n\n")
	for i, item := range m.items {
		title, desc := item.Title, item.Desc
		if !item.Enabled {
			title += " (próximamente)"
		}
		switch {
		case i == m.cursor:
			b.WriteString(t.Selected.Render("› "+title) + "\n")
		case !item.Enabled:
			b.WriteString(t.Dim.Render("  "+title) + "\n")
		default:
			b.WriteString("  " + title + "\n")
		}
		if desc != "" {
			b.WriteString("    " + t.Muted.Render(desc) + "\n")
		}
	}
	b.WriteString("\n")
	if m.note != "" {
		b.WriteString(t.Warn.Render(m.note) + "\n")
	}
	b.WriteString(t.Dim.Render("↑/↓ mover · enter elegir · q salir"))
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}
