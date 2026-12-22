// Package braille draws with dots smaller than a terminal cell. Each cell
// holds one braille character, a matrix of 2x4 dots, so lines and curves look
// much smoother than with one character per cell. The dots are also about as
// wide as they are tall, so circles look round.
package braille

import "strings"

// Canvas is a drawing of w x h cells, that is, 2w x 4h dots, with (0, 0) at
// the top left. It knows nothing about colours: whoever prints it adds them.
type Canvas struct {
	w, h int
	mask []rune // the dots of each cell, row by row
}

// New returns an empty canvas of w x h cells.
func New(w, h int) *Canvas {
	return &Canvas{w: w, h: h, mask: make([]rune, w*h)}
}

// bits is the bit of each dot, by row and column, in the Unicode braille
// block: U+2800 is the empty pattern and every bit adds one dot.
var bits = [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// locate returns the cell and the bit of a dot.
func (c *Canvas) locate(x, y int) (cell int, bit rune, ok bool) {
	if x < 0 || y < 0 || x >= c.w*2 || y >= c.h*4 {
		return 0, 0, false
	}
	return y/4*c.w + x/2, bits[y%4][x%2], true
}

// Set paints a dot and returns the cell it belongs to. Dots outside the
// canvas are ignored (ok is false), so callers do not have to clip.
func (c *Canvas) Set(x, y int) (cell int, ok bool) {
	cell, bit, ok := c.locate(x, y)
	if ok {
		c.mask[cell] |= bit
	}
	return cell, ok
}

// Unset erases a dot.
func (c *Canvas) Unset(x, y int) {
	if cell, bit, ok := c.locate(x, y); ok {
		c.mask[cell] &^= bit
	}
}

// Rune returns the character of a cell, or 0 if it has no dots.
func (c *Canvas) Rune(cell int) rune {
	if c.mask[cell] == 0 {
		return 0
	}
	return 0x2800 + c.mask[cell]
}

// Rows returns the drawing as h lines of w cells; empty cells are spaces.
func (c *Canvas) Rows() []string {
	rows := make([]string, c.h)
	for y := range rows {
		var b strings.Builder
		for x := range c.w {
			if r := c.Rune(y*c.w + x); r != 0 {
				b.WriteRune(r)
			} else {
				b.WriteByte(' ')
			}
		}
		rows[y] = b.String()
	}
	return rows
}
