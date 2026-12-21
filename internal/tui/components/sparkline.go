// Package components has small reusable Bubble Tea building blocks. They are
// embedded in larger models, so View methods return strings.
package components

import "strings"

var sparkLevels = []rune("▁▂▃▄▅▆▇█")

// Sparkline renders values as a bar-glyph line exactly width cells wide.
// The newest value is the right-most; when there are fewer values than width
// the left side is padded with spaces, and when there are more only the newest
// width values are kept. max<=0 scales to the largest value in the data.
func Sparkline(values []float64, width int, max float64) string {
	if width <= 0 {
		return ""
	}
	if len(values) > width {
		values = values[len(values)-width:]
	}
	if max <= 0 {
		for _, v := range values {
			if v > max {
				max = v
			}
		}
	}
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", width-len(values)))
	top := len(sparkLevels) - 1
	for _, v := range values {
		idx := 0
		if max > 0 && v > 0 {
			idx = int(v / max * float64(top))
		}
		if idx > top {
			idx = top
		}
		b.WriteRune(sparkLevels[idx])
	}
	return b.String()
}
