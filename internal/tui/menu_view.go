package tui

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// menuLayout is one of the three ways to draw the menu.
type menuLayout int

const (
	layoutPlain menuLayout = iota // text only: tiny terminals, or no drawings
	layoutList                    // one column with the spider beside it
	layoutWeb                     // the web is the menu
)

// layout picks the richest drawing that fits. The web has five hand-placed
// knots; with another number of entries the list takes over.
func (m Menu) layout() menuLayout {
	switch {
	case !m.art || m.w < 58 || m.h < 20 || len(m.items) > 5:
		return layoutPlain
	case m.w < 78 || m.h < 23 || len(m.items) != 5:
		return layoutList
	}
	return layoutWeb
}

// View draws the menu for the current terminal size.
func (m Menu) View() tea.View {
	var content string
	if m.w > 0 && m.h > 0 { // the size arrives right after starting
		g := newGrid(m.w, m.h)
		switch m.layout() {
		case layoutWeb:
			m.drawWeb(g)
		case layoutList:
			m.drawList(g)
		default:
			m.drawPlain(g)
		}
		content = g.render(m.theme)
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// label is where the name of an entry is on the screen. Both the drawings and
// the mouse use it, so a click always matches what is seen.
type label struct {
	x, y int
	text string
}

func (l label) width() int { return utf8.RuneCountInString(l.text) }

// labels returns the position of every entry in the current layout.
func (m Menu) labels() []label {
	out := make([]label, len(m.items))
	knots := webKnots(m.w, m.h)
	for i, item := range m.items {
		name := fmt.Sprintf(" %d  %s ", i+1, item.Title)
		switch m.layout() {
		case layoutWeb:
			name = fmt.Sprintf(" %d %s ", i+1, item.Title)
			// Centred on its knot, without leaving the screen.
			w := utf8.RuneCountInString(name)
			x := max(1, min(int(knots[i].x/2)-w/2, m.w-w-1))
			out[i] = label{x, int(knots[i].y / 4), name}
		case layoutList:
			out[i] = label{2, 9 + i, fmt.Sprintf("%-30s", name)}
		default:
			if !item.Enabled {
				name += "(próximamente) "
			}
			out[i] = label{0, 2 + i, name}
		}
	}
	return out
}

// itemAt returns the entry drawn at a cell, for the mouse.
func (m Menu) itemAt(x, y int) (int, bool) {
	for i, l := range m.labels() {
		if y == l.y && x >= l.x && x < l.x+l.width() {
			return i, true
		}
	}
	return 0, false
}

func (m Menu) drawLabels(g *grid) {
	for i, l := range m.labels() {
		k := inkMuted
		switch {
		case i == m.cursor:
			k = inkMark
		case m.items[i].Enabled:
			k = inkBold
		}
		g.text(l.x, l.y, l.text, k)
	}
}

// status is the line under the description. It says in words what the colour
// of the entry suggests.
func (m Menu) status() string {
	switch {
	case m.note != "":
		return m.note
	case !m.items[m.cursor].Enabled:
		return "Próximamente"
	case len(m.items[m.cursor].Shortcuts) > 0:
		return strings.Join(m.items[m.cursor].Shortcuts, "  ")
	}
	return ""
}

func (m Menu) statusInk() ink {
	if m.note != "" || m.items[m.cursor].Enabled {
		return inkBold
	}
	return inkMuted
}

func (m Menu) drawHints(g *grid, x, y int) {
	for _, hint := range [][2]string{
		{"↑↓", "mover"}, {fmt.Sprintf("1-%d", len(m.items)), "ir"}, {"enter", "abrir"}, {"q", "salir"},
	} {
		x = g.text(x, y, hint[0], inkBold)
		x = g.text(x+1, y, hint[1], inkMuted) + 3
	}
}

// drawPlain is the menu without drawings.
func (m Menu) drawPlain(g *grid) {
	g.text(1, 0, "devutils", inkBold)
	m.drawLabels(g)
	y := 3 + len(m.items)
	if len(m.items) > 0 {
		g.text(1, y, m.items[m.cursor].Desc, inkText)
		g.text(1, y+1, m.status(), m.statusInk())
	}
	m.drawHints(g, 1, y+3)
}

// drawList is the narrow version: the entries in a column and the spider
// hanging from its thread, lower the further down the cursor is.
func (m Menu) drawList(g *grid) {
	const artWidth = 18
	d := newDots(artWidth, m.h-2)
	const top, travel = 42.0, 16.0 // in dots
	at := point{artWidth, top}
	if n := len(m.items); n > 1 {
		at.y += travel * m.pos / float64(n-1)
	}
	d.line(point{at.x, 0}, point{at.x, at.y - 9}, inkMuted)
	spider{at: at, scale: 0.52, heading: math.Pi, phase: m.phase, swing: m.swing()}.draw(d)
	d.drawOn(g, m.w-artWidth-2, 0)

	drawLogo(g, 1, 0)
	if len(m.items) > 0 {
		m.drawLabels(g)
		g.text(3, 15, m.items[m.cursor].Desc, inkText)
		g.text(3, 16, m.status(), m.statusInk())
	}
	m.drawHints(g, 3, m.h-2)
}

func (m Menu) swing() float64 {
	if m.walking() {
		return 0.3
	}
	return 0.05
}

// wideWeb is the width from which the web fits beside the logo with room to
// spare. Below it the web moves right.
const wideWeb = 96

// webHub is the centre of the web, in dots.
func webHub(w, h int) point {
	if w < wideWeb {
		return point{float64(w*2) * 0.64, float64(h*4) * 0.50}
	}
	return point{float64(w*2) * 0.60, float64(h*4) * 0.50}
}

// webKnots are the places of the five entries, clockwise from the top. They
// are irregular on purpose, like a real web, and leave the two left corners
// for the logo and the description.
func webKnots(w, h int) [5]point {
	W, H := float64(w*2), float64(h*4)
	top, bottom := 0.60, 0.52
	if w < wideWeb {
		top, bottom = 0.74, 0.57
	}
	return [5]point{
		{W * top, H * 0.13}, {W * 0.84, H * 0.34}, {W * 0.80, H * 0.73},
		{W * bottom, H * 0.84}, {W * 0.33, H * 0.60},
	}
}

// drawWeb is the full version of the menu.
func (m Menu) drawWeb(g *grid) {
	d := newDots(m.w, m.h)
	hub, knots := webHub(m.w, m.h), webKnots(m.w, m.h)

	// One spoke per entry and another between each two, a little longer.
	var spokes []point
	for i, k := range knots {
		between := lerp(k, knots[(i+1)%len(knots)], 0.5)
		spokes = append(spokes, k, lerp(hub, between, 1.25))
	}
	for i, end := range spokes {
		if i%2 == 1 {
			end = lerp(hub, end, 1.15)
		}
		d.line(hub, end, inkArt)
		next := spokes[(i+1)%len(spokes)]
		for _, ring := range []float64{0.20, 0.38, 0.58, 0.78, 0.96} {
			a, b := lerp(hub, spokes[i], ring), lerp(hub, next, ring)
			middle := lerp(lerp(a, b, 0.5), hub, 0.12) // the threads sag
			d.line(a, middle, inkArt)
			d.line(middle, b, inkArt)
		}
	}
	d.line(hub, knots[m.cursor], inkBold)
	m.webSpider(hub, knots).draw(d)
	d.drawOn(g, 0, 0)

	g.clear(0, 0, 48, 9)
	drawLogo(g, 2, 1)

	const textWidth = 26
	g.clear(0, m.h-8, textWidth+2, 8)
	for i, line := range wrapWords(m.items[m.cursor].Desc, textWidth) {
		g.text(2, m.h-7+i, line, inkText)
	}
	for i, line := range wrapWords(m.status(), textWidth) {
		g.text(2, m.h-5+i, line, m.statusInk())
	}
	g.clear(0, m.h-2, m.w, 1)
	m.drawHints(g, 2, m.h-2)
	m.drawLabels(g)
}

// webSpider places the spider: at rest it looks at its entry from halfway up
// the spoke; walking, it crosses from one spoke to the next.
func (m Menu) webSpider(hub point, knots [5]point) spider {
	i := min(int(m.pos), len(knots)-2)
	from, to := lerp(hub, knots[i], 0.5), lerp(hub, knots[i+1], 0.5)
	at := lerp(from, to, m.pos-float64(i))

	look := point{at.x - hub.x, at.y - hub.y}
	if m.walking() {
		look = point{to.x - from.x, to.y - from.y}
		if float64(m.cursor) < m.pos { // going back
			look = point{-look.x, -look.y}
		}
	}
	size := math.Min(float64(m.w)/100, float64(m.h)/30)
	return spider{
		at:      at,
		scale:   math.Max(0.6, math.Min(1.2, 0.72*size)),
		heading: math.Atan2(look.y, look.x) + math.Pi/2, // Atan2 is 0 to the right
		phase:   m.phase,
		swing:   m.swing(),
	}
}

// logo is ".dvu" cut from blocks of different heights. Every character is a
// square pixel, half a cell tall, so two lines make one row of the screen.
var logo = []string{
	"                ####                          ",
	"                ####                          ",
	"                ####               ####  #### ",
	"                ####               ####  #### ",
	"       ############# #####   ##### ####  #### ",
	"       ############# #####   ##### ####  #### ",
	"       ############# #####   ##### ####  #### ",
	"       ############# #####   ##### ####  #### ",
	"       ####    ##### #####   ##### ####  #### ",
	" ###   ####    ##### #####   ##### ####  #### ",
	"#####  #############  ##### #####  ####  #### ",
	"#####  #############  ##### #####  ########## ",
	"#####  #############   #########   ########## ",
	" ###   #############    #######    ########## ",
	"                        #######    ########## ",
	"                         #####     ########## ",
}

// drawLogo draws the logo with half-block characters.
func drawLogo(g *grid, x, y int) {
	for j := 0; j < len(logo); j += 2 {
		for i := range logo[j] {
			top := logo[j][i] == '#'
			bottom := j+1 < len(logo) && logo[j+1][i] == '#'
			switch {
			case top && bottom:
				g.set(x+i, y+j/2, '█', inkText)
			case top:
				g.set(x+i, y+j/2, '▀', inkText)
			case bottom:
				g.set(x+i, y+j/2, '▄', inkText)
			}
		}
	}
}

// wrapWords splits s into lines of at most width runes, without breaking
// words.
func wrapWords(s string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && utf8.RuneCountInString(line+" "+word) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
