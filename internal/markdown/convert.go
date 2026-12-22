// Package markdown turns Markdown documents into self-contained HTML pages.
// It knows nothing about the terminal: the CLI and the TUI are built on it.
package markdown

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"go.abhg.dev/goldmark/wikilink"
)

// Warning says that something in the document could not be converted as it is
// written. The JSON form is part of the contract of `--json`.
type Warning struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Line    int    `json:"line"` // from 1; 0 if unknown
}

// Heading is a heading of level 2 or 3, for the table of contents.
type Heading struct {
	Level    int
	ID, Text string
}

// Document is a converted document, ready for RenderPage.
type Document struct {
	Body     string // HTML
	Meta     Meta   // Title is never empty if Options.Name is not
	Headings []Heading
	Warnings []Warning
	Diagrams int

	// The first h1: its text, its ID and how it is in Body, so RenderPage
	// can take it out when the delivery header already shows the same title.
	h1Text, h1ID, h1HTML string
}

// Ref is what a resolver answers about an image or a link. An empty URL drops
// it and keeps only its text.
type Ref struct {
	URL     string
	Warning *Warning
}

// Options says how to convert a document. The resolvers are the only thing
// that differs between exporting a document and previewing it.
type Options struct {
	Name  string               // file name, the last resort for the title
	Image func(ref string) Ref // nil keeps the references as they are
	// Link is called only for references to local files.
	Link func(ref string) Ref
	// Wiki finds a note or an image by its name, the way Obsidian does, and
	// returns its path from the root of the document.
	Wiki func(name string) (path string, ok bool)
}

// Convert turns a Markdown document into HTML.
func Convert(src []byte, o Options) (Document, error) {
	src = normalize(src)
	// UTF-16 without its mark is valid UTF-8 full of zeros.
	if !utf8.Valid(src) || bytes.IndexByte(src, 0) >= 0 {
		return Document{}, fmt.Errorf("%s no está en UTF-8; guárdalo con esa codificación e inténtalo de nuevo", o.Name)
	}

	var d Document
	src, d.Meta, d.Warnings = splitFrontMatter(src)

	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Footnote),
		// They go before goldmark's own (whose links have priority 200).
		goldmark.WithParserOptions(
			parser.WithBlockParsers(
				util.Prioritized(delimitedParser{commentMark}, 90),
				util.Prioritized(delimitedParser{formulaMark}, 91),
			),
			parser.WithInlineParsers(
				util.Prioritized(&wikilink.Parser{}, 190),
				util.Prioritized(commentParser{}, 191),
				util.Prioritized(formulaParser{}, 192),
				util.Prioritized(markParser{}, 500),
			),
		),
		// Raw HTML is kept, already cleaned by convertRawHTML. Besides, the
		// policy of the page only runs our own scripts (see page.go).
		goldmark.WithRendererOptions(
			html.WithUnsafe(),
			renderer.WithNodeRenderers(util.Prioritized(codeRenderer{}, 100), util.Prioritized(blockRenderer{}, 101)),
		),
	)
	pc := parser.NewContext()
	root := md.Parser().Parse(text.NewReader(src), parser.WithContext(pc))
	// While the tree still is what goldmark read.
	d.warnExtraCells(root, src)
	d.warnUnusedFootnotes(root, src)
	removeComments(root, src)
	d.warnFormulas(root, src)
	// The order matters: the first steps produce the links and images that
	// resolveRefs goes through, and the headings need their final text.
	d.convertRawHTML(root, src, o)
	d.warnComments(root, src, pc)
	convertCallouts(root, src)
	d.convertWikilinks(root, src, o)
	d.resolveRefs(root, src, o)
	plainAlts(root, src)
	slices.SortStableFunc(d.Warnings, func(a, b Warning) int { return a.Line - b.Line })
	d.addHeadings(root, src)
	d.Diagrams = countDiagrams(root, src)
	if err := d.renderTitle(md.Renderer(), root, src); err != nil {
		return Document{}, err
	}
	if d.Meta.Title == "" {
		d.Meta.Title = d.h1Text
	}
	if d.Meta.Title == "" {
		d.Meta.Title = strings.TrimSuffix(o.Name, filepath.Ext(o.Name))
	}

	var body bytes.Buffer
	if err := md.Renderer().Render(&body, src, root); err != nil {
		return Document{}, err
	}
	d.Body = body.String()
	return d, nil
}

// normalize removes what Windows editors add: the byte order mark, which
// would hide a front matter or a heading on the first line, and the CRs.
func normalize(src []byte) []byte {
	src = bytes.TrimPrefix(src, []byte("\ufeff"))
	return bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
}

// addHeadings gives every heading its ID and lists those of the table of
// contents.
func (d *Document) addHeadings(root ast.Node, src []byte) {
	ids := slugger{}
	for h := range nodes[*ast.Heading](root) {
		txt := plainText(h, src)
		id := ids.next(txt)
		h.SetAttributeString("id", []byte(id))
		if h.Level == 2 || h.Level == 3 {
			d.Headings = append(d.Headings, Heading{h.Level, id, txt})
		}
	}
}

// renderTitle fills h1Text, h1ID and h1HTML from the first h1, if there is one.
func (d *Document) renderTitle(r renderer.Renderer, root ast.Node, src []byte) error {
	for h := range nodes[*ast.Heading](root) {
		if h.Level != 1 {
			continue
		}
		var buf bytes.Buffer
		if err := r.Render(&buf, src, h); err != nil {
			return err
		}
		id, _ := h.AttributeString("id") // set by addHeadings
		d.h1Text, d.h1ID, d.h1HTML = plainText(h, src), string(id.([]byte)), buf.String()
		return nil
	}
	return nil
}
