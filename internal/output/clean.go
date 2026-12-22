package output

import (
	"strings"
	"unicode"
)

// Clean replaces the control characters of a text that comes from outside,
// such as a document or the name of a file. The terminal would obey them:
// they can change colors, erase lines or move the cursor.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '\uFFFD'
		}
		return r
	}, s)
}
