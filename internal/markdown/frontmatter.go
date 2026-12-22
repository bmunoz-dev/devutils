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
	return without, Meta{
		Title:  firstValue(data, "title", "título", "titulo"),
		Author: firstValue(data, "author", "autor", "authors", "autores"),
		Date:   firstValue(data, "date", "fecha"),
		Lang:   firstValue(data, "lang", "idioma"),
	}, nil
}

// firstValue returns the first of keys that has a value, as text. Keys are
// compared in lower case.
func firstValue(data map[string]any, keys ...string) string {
	for _, want := range keys {
		for k, v := range data {
			if strings.ToLower(k) == want {
				if s := yamlText(v); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// yamlText writes a YAML value the way a person would: a list as "a, b" and
// a date without its time.
func yamlText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case time.Time:
		return v.Format(time.DateOnly)
	case []any:
		var parts []string
		for _, e := range v {
			if s := yamlText(e); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		return "" // nothing sensible to show
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
