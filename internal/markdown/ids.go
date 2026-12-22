package markdown

import (
	"strconv"
	"strings"
	"unicode"
)

// slugger makes the IDs of the headings. They follow GitHub's rules, which
// keep accents: people write links such as [ver](#instalación) for them, and
// goldmark's own IDs would drop the "ó" and break those links.
type slugger map[string]bool

// next returns the ID for a heading with that text. A repeated one gets a
// number: notas, notas-1, notas-2.
func (s slugger) next(text string) string {
	base := slug(text)
	if base == "" {
		base = "seccion"
	}
	id := base
	for i := 1; s[id]; i++ {
		id = base + "-" + strconv.Itoa(i)
	}
	s[id] = true
	return id
}

// slug keeps letters, digits, "-" and "_", in lower case, and turns spaces
// into "-".
func slug(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return '-'
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			return unicode.ToLower(r)
		}
		return -1
	}, strings.TrimSpace(text))
}
