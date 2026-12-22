package markdown

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Meta is what the front matter (the YAML block at the top) says about the
// document. Missing data is empty.
type Meta struct{ Title, Author, Date, Lang string }

// yamlKey matches a text that begins with "key:".
var yamlKey = regexp.MustCompile(`^[\p{L}_][\p{L}\d_ -]*:(\s|$)`)

// splitFrontMatter reads the front matter and blanks it out of the document.
// Its lines are kept, empty, so the line numbers of the warnings stay right.
//
// "---" is also a horizontal rule, and a document may begin with one. The
// block only counts as front matter if it is closed, does not start with an
// empty line and is a list of "key: value"; otherwise it is ordinary text
// and must not disappear. If the YAML is wrong, it has to look like one.
func splitFrontMatter(src []byte) ([]byte, Meta, []Warning) {
	first, rest, _ := bytes.Cut(src, []byte("\n"))
	if strings.TrimRight(string(first), " \t") != "---" {
		return src, Meta{}, nil
	}
	var block []byte
	closed := false
	body := rest
	for len(body) > 0 && !closed {
		line, after, _ := bytes.Cut(body, []byte("\n"))
		trimmed := strings.TrimRight(string(line), " \t")
		if trimmed == "" && len(block) == 0 {
			return src, Meta{}, nil
		}
		if closed = trimmed == "---" || trimmed == "..."; !closed {
			block = append(append(block, line...), '\n')
		}
		body = after
	}
	if !closed {
		return src, Meta{}, nil
	}
	blank := bytes.Repeat([]byte("\n"), bytes.Count(block, []byte("\n"))+2)
	without := append(blank, body...)

	var root yaml.Node
	if err := yaml.Unmarshal(block, &root); err != nil {
		if !yamlKey.Match(block) || bytes.Contains(block, []byte("\n\n")) {
			return src, Meta{}, nil
		}
		return without, Meta{}, []Warning{{
			Type:    "frontmatter",
			Message: "los datos del inicio no son YAML válido y no se usaron: " + strings.TrimPrefix(err.Error(), "yaml: "),
			Line:    1,
		}}
	}
	// No content is an empty block, or one with only "# comments", which are
	// also how a heading is written.
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return src, Meta{}, nil
	}
	var data map[string]any
	if err := root.Decode(&data); err != nil {
		return without, Meta{}, []Warning{{Type: "frontmatter", Message: "no se pudieron leer los datos del inicio: " + err.Error(), Line: 1}}
	}
	var warnings []Warning
	value := func(keys ...string) string {
		text, unread := firstValue(root.Content[0], keys...)
		if unread != nil {
			warnings = append(warnings, Warning{
				Type: "frontmatter", Line: unread.Line + 1, // the "---" is not in the block
				Message: fmt.Sprintf("no se entendió todo lo que dice «%s» en los datos del inicio: escribe solo un texto o una lista", unread.Value),
			})
		}
		return text
	}
	meta := Meta{
		Title:  value("title", "título", "titulo"),
		Author: value("author", "autor", "authors", "autores"),
		Date:   value("date", "fecha"),
		Lang:   value("lang", "idioma"),
	}
	return without, meta, warnings
}

// firstValue returns the first of keys that has a value, as text. Keys are
// compared in lower case. unread is the key of a value that could not be
// read, at least in part.
func firstValue(data *yaml.Node, keys ...string) (text string, unread *yaml.Node) {
	for _, want := range keys {
		for i := 0; i+1 < len(data.Content); i += 2 {
			if key := data.Content[i]; strings.ToLower(key.Value) == want {
				text, ok := yamlText(data.Content[i+1])
				if !ok {
					unread = key
				}
				if text != "" {
					return text, unread
				}
			}
		}
	}
	return "", unread
}

// yamlText writes a YAML value the way a person would: a list as "a, b", a
// person by their name and a date without its time. The rest stays as it was
// written: read as a number, the version 1.10 would become 1.1. ok is false
// if some of it is not understood.
func yamlText(n *yaml.Node) (text string, ok bool) {
	switch n.Kind {
	case yaml.AliasNode:
		return yamlText(n.Alias)
	case yaml.SequenceNode:
		var parts []string
		ok = true
		for _, e := range n.Content {
			text, understood := yamlText(e)
			ok = ok && understood
			if text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, ", "), ok
	case yaml.MappingNode: // {name: Ana, email: …}, as in Pandoc and Quarto
		if text, _ := firstValue(n, "name", "nombre", "literal"); text != "" {
			return text, true
		}
		given, _ := firstValue(n, "given")
		family, _ := firstValue(n, "family")
		text = strings.TrimSpace(given + " " + family)
		return text, text != ""
	}
	if n.Tag == "!!null" {
		return "", true
	}
	var t time.Time
	if n.Tag == "!!timestamp" && n.Decode(&t) == nil {
		return t.Format(time.DateOnly), true
	}
	return strings.TrimSpace(n.Value), true
}
