package components

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/sahilm/fuzzy"
)

// PaletteItem is one entry the user can pick from the palette.
type PaletteItem struct {
	Label  string // text shown and searched, e.g. "Reiniciar nexus_soft-api"
	Action string // machine name of the action, e.g. "restart"
	Target string // what the action applies to, e.g. a container ID
}

// Palette is the "/" fuzzy action search: a text box over a ranked list.
type Palette struct {
	items   []PaletteItem
	input   textinput.Model
	results []PaletteItem
	cursor  int
}

// paletteSource adapts items to fuzzy.Source (matching on Label).
type paletteSource []PaletteItem

func (s paletteSource) String(i int) string { return s[i].Label }
func (s paletteSource) Len() int            { return len(s) }

// NewPalette creates a focused palette over items.
func NewPalette(items []PaletteItem) Palette {
	in := textinput.New()
	in.Prompt = "/ "
	in.Placeholder = "Buscar acción o contenedor…"
	// The returned cmd only drives cursor blinking; we drop it (see Update),
	// so the cursor is static.
	_ = in.Focus()
	p := Palette{items: items, input: in}
	p.refilter()
	return p
}

// refilter recomputes results from the current query.
func (p *Palette) refilter() {
	q := strings.TrimSpace(p.input.Value())
	if q == "" {
		p.results = p.items // original order
	} else {
		matches := fuzzy.FindFrom(q, paletteSource(p.items)) // sorted best first
		p.results = make([]PaletteItem, len(matches))
		for i, m := range matches {
			p.results[i] = p.items[m.Index]
		}
	}
	p.cursor = 0
}

// Update handles a message. It returns the chosen item on Enter (nil when no
// result is highlighted) and closed=true on Esc. Cursor-blink commands from the
// text input are discarded, so the cursor does not blink.
func (p Palette) Update(msg tea.Msg) (Palette, *PaletteItem, bool) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc":
			return p, nil, true
		case "enter":
			if p.cursor < len(p.results) {
				it := p.results[p.cursor]
				return p, &it, false
			}
			return p, nil, false
		case "up":
			if p.cursor > 0 {
				p.cursor--
			}
			return p, nil, false
		case "down":
			if p.cursor < len(p.results)-1 {
				p.cursor++
			}
			return p, nil, false
		}
	}
	before := p.input.Value()
	p.input, _ = p.input.Update(msg)
	if p.input.Value() != before {
		p.refilter()
	}
	return p, nil, false
}

// View renders the input line followed by at most height-2 results.
func (p Palette) View(t tui.Theme, width, height int) string {
	p.input.SetWidth(max(width-4, 10))
	lines := []string{p.input.View(), ""}
	limit := max(height-2, 0)
	if len(p.results) == 0 {
		lines = append(lines, t.Dim.Render("Sin resultados"))
	}
	// Scroll the window so the highlighted row is always visible.
	start := 0
	if limit > 0 && p.cursor >= limit {
		start = p.cursor - limit + 1
	}
	for i := start; i < len(p.results) && i-start < limit; i++ {
		row := "  " + p.results[i].Label
		if i == p.cursor {
			row = t.Selected.Render("> " + p.results[i].Label)
		}
		lines = append(lines, row)
	}
	return strings.Join(lines, "\n")
}
