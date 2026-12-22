package tui

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bmunoz-dev/devutils/internal/tui/braille"
)

// This file has the two drawing surfaces of the root menu:
//
//   - grid is the screen: one rune and one ink per terminal cell.
//   - dots is a finer canvas for line drawings, made of braille dots (see the
//     braille package) with an ink. It is drawn on a grid at the end.

// ink says how a cell is painted. Drawing code picks an ink by its meaning
// and grid.render turns it into a style of the theme, so NO_COLOR and future
// themes need no changes in the drawings.
type ink int

const (
	inkText  ink = iota // the terminal's own text colour
	inkBold             // emphasis: available entries, keys, the spider
	inkMuted            // secondary text
	inkArt              // background drawing (the web)
	inkMark             // the selected entry
)

type cell struct {
	r   rune
	ink ink
}

type grid struct {
	w, h  int
	cells []cell // row by row
}

func newGrid(w, h int) *grid {
	g := &grid{w: w, h: h, cells: make([]cell, w*h)}
	g.clear(0, 0, w, h)
	return g
}

// set paints one cell. Anything outside the grid is ignored, so callers do
// not have to clip their drawings.
func (g *grid) set(x, y int, r rune, k ink) {
	if x >= 0 && y >= 0 && x < g.w && y < g.h {
		g.cells[y*g.w+x] = cell{r, k}
	}
}

// text writes s from (x, y) and returns the column after it. It assumes one
// column per rune, which holds for the Spanish texts of the menu.
func (g *grid) text(x, y int, s string, k ink) int {
	for _, r := range s {
		g.set(x, y, r, k)
		x++
	}
	return x
}

// clear blanks a rectangle.
func (g *grid) clear(x, y, w, h int) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			g.set(i, j, ' ', inkText)
		}
	}
}

// render joins the cells into the frame. Neighbours with the same ink are
// styled together to keep the escape sequences few.
func (g *grid) render(t Theme) string {
	styles := map[ink]lipgloss.Style{
		inkText:  lipgloss.NewStyle(),
		inkBold:  lipgloss.NewStyle().Bold(true),
		inkMuted: t.Muted,
		inkArt:   t.Art,
		inkMark:  t.Mark,
	}
	var b strings.Builder
	for y := range g.h {
		row := g.cells[y*g.w : (y+1)*g.w]
		for start := 0; start < g.w; {
			end := start
			var run strings.Builder
			for end < g.w && row[end].ink == row[start].ink {
				run.WriteRune(row[end].r)
				end++
			}
			b.WriteString(styles[row[start].ink].Render(run.String()))
			start = end
		}
		if y < g.h-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// point is a position in dots.
type point struct{ x, y float64 }

// dots is a braille canvas with inks, w cells wide. The ink belongs to the
// cell, so where two drawings share one the last one wins.
type dots struct {
	w      int
	canvas *braille.Canvas
	inks   []ink
}

func newDots(w, h int) *dots {
	return &dots{w: w, canvas: braille.New(w, h), inks: make([]ink, w*h)}
}

// dot paints the dot nearest to (x, y).
func (d *dots) dot(x, y float64, k ink) {
	if i, ok := d.canvas.Set(int(math.Round(x)), int(math.Round(y))); ok {
		d.inks[i] = k
	}
}

func (d *dots) erase(x, y float64) {
	d.canvas.Unset(int(math.Round(x)), int(math.Round(y)))
}

func (d *dots) line(a, b point, k ink) {
	steps := math.Max(1, math.Ceil(math.Max(math.Abs(b.x-a.x), math.Abs(b.y-a.y))))
	for i := 0.0; i <= steps; i++ {
		p := lerp(a, b, i/steps)
		d.dot(p.x, p.y, k)
	}
}

// drawOn copies the canvas to g with its corner at (x, y). Empty cells are
// skipped, so whatever was under them stays.
func (d *dots) drawOn(g *grid, x, y int) {
	for i, k := range d.inks {
		if r := d.canvas.Rune(i); r != 0 {
			g.set(x+i%d.w, y+i/d.w, r, k)
		}
	}
}

// lerp returns the point at fraction f of the way from a to b.
func lerp(a, b point, f float64) point {
	return point{a.x + (b.x-a.x)*f, a.y + (b.y-a.y)*f}
}
