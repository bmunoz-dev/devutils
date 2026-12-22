package tui

import (
	"math"
	"time"

	tea "charm.land/bubbletea/v2"
)

// MenuItem is one entry of the root menu.
type MenuItem struct {
	ID        string // returned by Menu.Selected when the entry is chosen
	Title     string
	Desc      string
	Shortcuts []string // a few commands worth knowing, shown when highlighted
	Enabled   bool     // false for utilities that do not exist yet
}

// comingSoonNote is the status line shown when a disabled entry is chosen.
const comingSoonNote = "Próximamente: todavía no está disponible"

// menuFrameTime is the time between two frames while the spider walks.
const menuFrameTime = 40 * time.Millisecond

// menuTickMsg asks for the next frame of the walk. gen tells apart the ticks
// of the current walk from those of one replaced by a newer key press.
type menuTickMsg struct{ gen int }

// Menu is the Bubble Tea model of the root menu: a spider web where every
// utility is a knot and the spider walks to the highlighted one. Disabled
// entries can be highlighted (so the user sees what is coming) but not chosen.
//
// This file has the state and how it changes; menu_view.go draws it.
type Menu struct {
	items    []MenuItem
	theme    Theme
	art      bool // false in terminals that cannot show the drawings
	w, h     int  // terminal size; 0 until Bubble Tea reports it
	cursor   int
	selected string // ID of the chosen entry; empty until one is chosen
	note     string // status shown instead of the usual one

	// The walk. The cursor moves at once and the spider follows it: pos is
	// where it is, so 1.5 is halfway between the entries 1 and 2.
	pos   float64
	phase float64
	gen   int
}

var _ tea.Model = Menu{}

// NewMenu builds a menu with the cursor on the first entry. With art=false it
// is a plain list, for terminals whose font lacks the drawing characters.
func NewMenu(items []MenuItem, theme Theme, art bool) Menu {
	return Menu{items: items, theme: theme, art: art}
}

// Highlight puts the cursor, and the spider, on the entry with that ID. An
// unknown ID changes nothing. It is for a menu shown again after a utility.
func (m Menu) Highlight(id string) Menu {
	for i, item := range m.items {
		if item.ID == id {
			m.cursor, m.pos = i, float64(i)
		}
	}
	return m
}

// Selected returns the ID of the chosen entry, or "" if the user quit
// without choosing (or has not chosen yet).
func (m Menu) Selected() string { return m.selected }

// Init implements tea.Model; the menu needs no startup work.
func (m Menu) Init() tea.Cmd { return nil }

// Update moves the cursor, chooses an entry, quits or advances the walk.
func (m Menu) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case menuTickMsg:
		if msg.gen == m.gen {
			return m.step()
		}
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return m, nil
		}
		// One click highlights an entry and a second one opens it.
		if i, ok := m.itemAt(msg.X, msg.Y); ok {
			if i == m.cursor {
				return m.choose()
			}
			return m.moveTo(i)
		}
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

func (m Menu) handleKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		return m.moveTo(m.cursor - 1)
	case "down", "j":
		return m.moveTo(m.cursor + 1)
	case "enter":
		return m.choose()
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	}
	// The digits go straight to an entry: "1" is the first one.
	if len(key) == 1 && key[0] >= '1' && int(key[0]-'1') < len(m.items) {
		return m.moveTo(int(key[0] - '1'))
	}
	return m, nil
}

// moveTo highlights entry i, or the nearest one if i is out of range, and
// sends the spider there.
func (m Menu) moveTo(i int) (tea.Model, tea.Cmd) {
	m.note = ""
	i = max(0, min(i, len(m.items)-1))
	if i == m.cursor {
		return m, nil
	}
	m.cursor = i
	m.gen++ // ticks of the previous walk are ignored from now on
	return m, m.tick()
}

func (m Menu) choose() (tea.Model, tea.Cmd) {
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
}

func (m Menu) tick() tea.Cmd {
	gen := m.gen
	return tea.Tick(menuFrameTime, func(time.Time) tea.Msg { return menuTickMsg{gen} })
}

// step moves the spider one frame closer to the cursor. It covers a fraction
// of what is left, so it starts fast and slows down on arrival. Once there it
// asks for no more ticks: a menu at rest uses no CPU.
func (m Menu) step() (tea.Model, tea.Cmd) {
	left := float64(m.cursor) - m.pos
	if math.Abs(left) < 0.03 {
		m.pos = float64(m.cursor)
		return m, nil
	}
	stride := math.Min(math.Abs(left), math.Max(0.04, math.Abs(left)*0.22))
	m.pos += math.Copysign(stride, left)
	m.phase += 0.9
	return m, m.tick()
}

// walking tells whether the spider is still on its way.
func (m Menu) walking() bool { return m.pos != float64(m.cursor) }
