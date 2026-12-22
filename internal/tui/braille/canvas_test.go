package braille

import "testing"

func TestCanvas(t *testing.T) {
	c := New(1, 1)
	if _, ok := c.Set(0, 0); !ok || c.Rows()[0] != "⠁" {
		t.Errorf("first dot: %q", c.Rows())
	}
	c = New(1, 1)
	c.Set(1, 3)
	if c.Rows()[0] != "⢀" {
		t.Errorf("last dot: %q", c.Rows())
	}
	for _, p := range [][2]int{{-1, 0}, {0, -1}, {2, 0}, {0, 4}} {
		if _, ok := c.Set(p[0], p[1]); ok {
			t.Errorf("%v is outside the canvas", p)
		}
	}
	c.Unset(1, 3)
	if c.Rune(0) != 0 || c.Rows()[0] != " " {
		t.Errorf("an erased cell is empty: %q", c.Rows())
	}

	c = New(3, 2)
	if cell, _ := c.Set(5, 7); cell != 5 {
		t.Errorf("cell = %d, want the last one", cell)
	}
	if rows := c.Rows(); len(rows) != 2 || rows[0] != "   " || rows[1] != "  ⢀" {
		t.Errorf("rows = %q", rows)
	}
}
