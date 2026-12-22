package tui

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"
)

// This file has the two drawing surfaces of the root menu:
//
//   - grid is the screen: one rune and one ink per terminal cell.
//   - dots is a finer canvas for line drawings. Each cell holds a braille
//     character, which is a 2x4 matrix of dots, so lines look much smoother
//     than with one character per cell. It is drawn on a grid at the end.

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

// dots is a braille canvas of w x h cells, that is, 2w x 4h dots. The ink
// belongs to the cell, so where two drawings share one the last one wins.
type dots struct {
	w, h int
	mask []rune
	inks []ink
}

func newDots(w, h int) *dots {
	return &dots{w: w, h: h, mask: make([]rune, w*h), inks: make([]ink, w*h)}
}

// brailleBit is the bit of each dot, by row and column, in the Unicode
// braille block: U+2800 is the empty pattern and every bit adds one dot.
var brailleBit = [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// locate returns the cell and the bit of the dot nearest to (x, y).
func (d *dots) locate(x, y float64) (index int, bit rune, ok bool) {
	i, j := int(math.Round(x)), int(math.Round(y))
	if i < 0 || j < 0 || i >= d.w*2 || j >= d.h*4 {
		return 0, 0, false
	}
	return j/4*d.w + i/2, brailleBit[j%4][i%2], true
}

func (d *dots) dot(x, y float64, k ink) {
	if i, bit, ok := d.locate(x, y); ok {
		d.mask[i] |= bit
		d.inks[i] = k
	}
}

func (d *dots) erase(x, y float64) {
	if i, bit, ok := d.locate(x, y); ok {
		d.mask[i] &^= bit
	}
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
	for i, m := range d.mask {
		if m != 0 {
			g.set(x+i%d.w, y+i/d.w, 0x2800+m, d.inks[i])
		}
	}
}

// lerp returns the point at fraction f of the way from a to b.
func lerp(a, b point, f float64) point {
	return point{a.x + (b.x-a.x)*f, a.y + (b.y-a.y)*f}
}
