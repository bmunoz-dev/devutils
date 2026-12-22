package components

import (
	"math"
	"strings"

	"github.com/bmunoz-dev/devutils/internal/tui/braille"
)

// The charts of the container detail. They are plain functions from numbers
// to lines of text, without styles: the caller decides how they look.

// NiceTop returns the top of a chart's scale for a largest value of v: the
// next of 1, 2, 5, 10, 20, 50… It is never below floor, so that the noise of
// an idle container does not look like a peak. Round steps also keep the
// scale still while the values move a little.
func NiceTop(v, floor float64) float64 {
	top := floor
	for unit := 1.0; top < v; unit *= 10 {
		for _, step := range []float64{1, 2, 5} {
			if top < v {
				top = math.Max(floor, step*unit)
			}
		}
	}
	return top
}

// clamp01 limits f to 0..1. NaN (0 divided by 0) counts as 0.
func clamp01(f float64) float64 {
	if !(f > 0) {
		return 0
	}
	return math.Min(f, 1)
}

// Bar draws a horizontal bar of width cells, filled up to fraction. Any
// fraction above 0 fills at least one cell.
func Bar(fraction float64, width int) string {
	if width < 1 {
		return ""
	}
	fraction = clamp01(fraction)
	n := int(math.Round(fraction * float64(width)))
	if fraction > 0 {
		n = max(n, 1)
	}
	return strings.Repeat("█", n) + strings.Repeat("░", width-n)
}

// heights gives the height in dots of a series at every dot column, or -1
// where there is no data. The whole width stands for window samples and the
// newest one is at the right edge, so a young series starts at the right and
// grows to the left. Between two samples the value is interpolated.
func heights(values []float64, window, columns, rows int, top float64) []int {
	out := make([]int, columns)
	step := float64(max(window-1, 1)) / float64(max(columns-1, 1))
	for x := range out {
		pos := float64(len(values)-1) - float64(columns-1-x)*step
		if pos < 0 {
			out[x] = -1
			continue
		}
		i := int(pos)
		v := values[i]
		if i+1 < len(values) {
			v += (values[i+1] - v) * (pos - float64(i))
		}
		out[x] = int(math.Round(clamp01(v/top) * float64(rows)))
		if v > 0 && out[x] == 0 {
			out[x] = 1 // a small value is not the same as none
		}
	}
	return out
}

// Area draws a series as a filled area of width x height cells, where top is
// the value of the upper edge. See heights for the time axis.
func Area(values []float64, window, width, height int, top float64) []string {
	if width < 1 || height < 1 {
		return nil
	}
	c := braille.New(width, height)
	rows := height * 4
	for x, h := range heights(values, window, width*2, rows, top) {
		for y := range h { // nothing to draw when h is -1 or 0
			c.Set(x, rows-1-y)
		}
	}
	return c.Rows()
}

// Lines draws two series on the same scale, told apart by their stroke:
// one is a solid line and the other a dotted one.
func Lines(solid, dotted []float64, window, width, height int, top float64) []string {
	if width < 1 || height < 1 {
		return nil
	}
	c := braille.New(width, height)
	rows := height * 4
	stroke := func(x, from, to int) { // vertical, between two heights
		for y := min(from, to); y <= max(from, to); y++ {
			c.Set(x, rows-1-y)
		}
	}

	prev := -1
	for x, h := range heights(solid, window, width*2, rows-1, top) {
		if h >= 0 {
			if prev < 0 {
				prev = h
			}
			stroke(x, prev, h) // joined to the previous column, so jumps have no gaps
		}
		prev = h
	}

	// Only one of every four columns is painted, but it covers the heights of
	// all four: otherwise a short burst could fall in a gap and disappear.
	// Counting from the right makes sure the newest sample is painted.
	const every = 4
	hs := heights(dotted, window, width*2, rows-1, top)
	for x := len(hs) - 1; x >= 0; x -= every {
		if hs[x] < 0 {
			break // older than the first sample
		}
		low, high := hs[x], hs[x]
		for _, h := range hs[max(x-every+1, 0):x] {
			if h >= 0 {
				low, high = min(low, h), max(high, h)
			}
		}
		stroke(x, low, high)
	}
	return c.Rows()
}

// Ring draws a gauge: a circle whose thick part, clockwise from the top, is
// fraction of the whole. center is written in the middle.
func Ring(fraction float64, width, height int, center string) []string {
	if width < 1 || height < 1 {
		return nil
	}
	const thickness = 4.0 // in dots
	fraction = clamp01(fraction)
	if fraction > 0 {
		fraction = math.Max(fraction, 0.02) // a small share is not the same as none
	}
	c := braille.New(width, height)
	cx, cy := float64(width*2-1)/2, float64(height*4-1)/2
	radius := math.Min(cx, cy) + 0.5
	for y := range height * 4 {
		for x := range width * 2 {
			dx, dy := float64(x)-cx, float64(y)-cy
			inward := radius - math.Hypot(dx, dy) // how far inside the edge
			// Atan2 with these arguments is 0 at the top and grows clockwise.
			turn := math.Atan2(dx, -dy) / (2 * math.Pi)
			if turn < 0 {
				turn++
			}
			used := turn < fraction && inward >= 0 && inward < thickness
			track := inward >= thickness/2-0.5 && inward < thickness/2+0.5
			if used || track {
				c.Set(x, y)
			}
		}
	}
	rows := c.Rows()
	middle, text := []rune(rows[height/2]), []rune(center)
	if len(text) <= width {
		copy(middle[(width-len(text))/2:], text)
	}
	rows[height/2] = string(middle)
	return rows
}
