package components

import (
	"math"
	"math/bits"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// inked counts the braille dots of a chart.
func inked(lines []string) int {
	n := 0
	for _, r := range strings.Join(lines, "") {
		if r > 0x2800 && r <= 0x28FF {
			n += bits.OnesCount32(uint32(r - 0x2800))
		}
	}
	return n
}

func checkSize(t *testing.T, lines []string, w, h int) {
	t.Helper()
	if len(lines) != h {
		t.Fatalf("%d lines, want %d", len(lines), h)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) != w {
			t.Errorf("line %q is %d wide, want %d", l, ansi.StringWidth(l), w)
		}
	}
}

func TestNiceTop(t *testing.T) {
	for v, want := range map[float64]float64{0: 5, 2: 5, 12.3: 20, 42.5: 50, 100: 100, 340: 500} {
		if got := NiceTop(v, 5); got != want {
			t.Errorf("NiceTop(%v) = %v, want %v", v, got, want)
		}
	}
}

func TestBar(t *testing.T) {
	empty, full := strings.Repeat("░", 10), strings.Repeat("█", 10)
	for f, want := range map[float64]string{0.5: "█████░░░░░", -1: empty, 1: full, 2: full} {
		if got := Bar(f, 10); got != want {
			t.Errorf("Bar(%v) = %q, want %q", f, got, want)
		}
	}
	if got := Bar(math.NaN(), 10); got != empty {
		t.Errorf("Bar(NaN) = %q", got)
	}
}

func TestArea(t *testing.T) {
	full := Area(slices.Repeat([]float64{100}, 60), 60, 12, 3, 100)
	checkSize(t, full, 12, 3)
	if strings.Trim(strings.Join(full, ""), "⣿") != "" {
		t.Errorf("a chart at its top is solid: %q", full)
	}
	checkSize(t, Area([]float64{340, 340}, 60, 12, 3, 100), 12, 3)

	few := Area([]float64{50, 50}, 60, 12, 3, 100)
	checkSize(t, few, 12, 3)
	for _, l := range few {
		if strings.TrimSpace(string([]rune(l)[:6])) != "" {
			t.Errorf("the past without samples is empty: %q", l)
		}
	}
	if inked(few) == 0 {
		t.Error("two samples should be visible at the right")
	}
	if Area(nil, 60, 0, 3, 100) != nil {
		t.Error("no room, no chart")
	}
}

func TestLines(t *testing.T) {
	s := slices.Repeat([]float64{50}, 60)
	solid, dotted := Lines(s, nil, 60, 20, 3, 100), Lines(nil, s, 60, 20, 3, 100)
	checkSize(t, solid, 20, 3)
	checkSize(t, dotted, 20, 3)
	if inked(dotted) == 0 || inked(solid) <= inked(dotted) {
		t.Errorf("solid has %d dots, dotted %d", inked(solid), inked(dotted))
	}
}

func TestRing(t *testing.T) {
	r := Ring(0.41, 14, 7, "41%")
	checkSize(t, r, 14, 7)
	if !strings.Contains(r[3], "41%") {
		t.Errorf("the value goes in the middle: %q", r)
	}
	if full, none := inked(Ring(1, 14, 7, "")), inked(Ring(0, 14, 7, "")); none == 0 || full <= none {
		t.Errorf("full ring %d dots, empty ring %d", full, none)
	}
	checkSize(t, Ring(math.NaN(), 14, 7, "n/d"), 14, 7)
}

// peak is the height in dots of the highest dot of a chart, counted from the
// bottom, or -1 if it is empty.
func peak(lines []string) int {
	for i, l := range lines {
		best := 4
		for _, r := range l {
			if r < 0x2800 || r > 0x28FF {
				continue
			}
			for row, mask := range []rune{0x01 | 0x08, 0x02 | 0x10, 0x04 | 0x20, 0x40 | 0x80} {
				if (r-0x2800)&mask != 0 {
					best = min(best, row)
				}
			}
		}
		if best < 4 {
			return len(lines)*4 - 1 - (i*4 + best)
		}
	}
	return -1
}

// A burst of one second must stay visible all the way as it scrolls, whatever
// gaps of the dotted line it falls in.
func TestLines_DottedKeepsShortBursts(t *testing.T) {
	const window, height = 59, 3
	for _, width := range []int{58, 60, 70, 80, 98} {
		for age := range window {
			values := make([]float64, window)
			values[window-1-age] = 100
			if got := peak(Lines(nil, values, window, width, height, 100)); got < 8 {
				t.Errorf("width %d, %d s old: the peak is %d dots high of 11", width, age, got)
			}
		}
	}
}

func TestSmallSharesAreVisible(t *testing.T) {
	if got := Bar(0.001, 10); got != "█░░░░░░░░░" {
		t.Errorf("Bar(0.001) = %q", got)
	}
	if small, none := inked(Ring(0.001, 14, 7, "")), inked(Ring(0, 14, 7, "")); small <= none {
		t.Errorf("a small share draws %d dots, none draws %d", small, none)
	}
}
