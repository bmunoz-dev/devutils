package markdown

import (
	"bytes"
	"fmt"
	"regexp"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// scheme matches the start of "https:" or "mailto:". One letter is not
// enough: "C:\foto.png" is a file.
var scheme = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9+.-]+:|//)`)

// isLocal tells whether ref points to a file and not to the web or to a
// section of the same page.
func isLocal(ref string) bool {
	return ref != "" && ref[0] != '#' && !scheme.MatchString(ref)
}

// image asks the resolver about an image and notes its warning.
func (d *Document) image(ref string, line int, o Options) string {
	if o.Image == nil {
		return ref
	}
	return d.take(o.Image(ref), line)
}

// link decides where a link goes; "" means that only its text stays.
func (d *Document) link(ref string, line int, o Options) string {
	switch {
	// javascript:, data: and the like. The page would not run them anyway.
	case html.IsDangerousURL([]byte(ref)):
		return d.take(Ref{Warning: &Warning{Type: "link_unsafe", Message: fmt.Sprintf("el enlace «%s» no es seguro y quedó como texto", ref)}}, line)
	case o.Link == nil || !isLocal(ref):
		return ref
	}
	return d.take(o.Link(ref), line)
}

func (d *Document) take(r Ref, line int) string {
	if r.Warning != nil {
		w := *r.Warning
		w.Line = line
		d.Warnings = append(d.Warnings, w)
	}
	return r.URL
}

// resolveRefs passes the images and links of the document through the
// resolvers, and replaces with their text those that lead nowhere.
func (d *Document) resolveRefs(root ast.Node, src []byte, o Options) {
	for n := range nodes[ast.Node](root) {
		switch n := n.(type) {
		case *ast.Image:
			raw := n.Destination
			if n.Destination = resolveDestination(raw, lineOf(n, src), o, d.image); len(n.Destination) == 0 {
				alt := plainText(n, src)
				if alt == "" {
					alt = unescapeRef(raw) // better than a silent hole in the text
				}
				n.Parent().ReplaceChild(n.Parent(), n, textNode(alt))
			}
		case *ast.Link:
			if n.Destination = resolveDestination(n.Destination, lineOf(n, src), o, d.link); len(n.Destination) == 0 {
				unwrap(n)
			}
		case *ast.AutoLink: // <https://…>
			if n.AutoLinkType == ast.AutoLinkURL && d.link(string(n.URL(src)), lineOf(n, src), o) == "" {
				replaceWithText(n, string(n.Label(src)))
			}
		}
	}
}

// unescapeRef returns the address that the author means with raw: goldmark
// keeps "a\_b.png" and "a&amp;b.png" as they were written.
func unescapeRef(raw []byte) string {
	return string(util.UnescapePunctuations(util.ResolveEntityNames(util.ResolveNumericReferences(raw))))
}

// resolveDestination resolves the address of a Markdown image or link. In a
// path of Windows the "\" is not an escape, so if nothing is found the
// address is tried as it was written.
func resolveDestination(raw []byte, line int, o Options, resolve func(string, int, Options) string) []byte {
	ref := unescapeRef(raw)
	if ref != string(raw) {
		o.Image, o.Link = orLiteral(o.Image, string(raw)), orLiteral(o.Link, string(raw))
	}
	got := resolve(ref, line, o)
	if got == ref {
		return raw // goldmark will read the escapes itself
	}
	return []byte(got)
}

func orLiteral(resolve func(string) Ref, raw string) func(string) Ref {
	if resolve == nil {
		return nil
	}
	return func(ref string) Ref {
		r := resolve(ref)
		if r.URL == "" {
			if literal := resolve(raw); literal.URL != "" {
				return literal
			}
		}
		return r
	}
}

// plainAlts leaves only text inside the images. It ends up in an attribute,
// where goldmark would write our clean HTML as it is: a quote in a tag closes
// the attribute, and what follows becomes part of the page.
func plainAlts(root ast.Node, src []byte) {
	for n := range nodes[*ast.Image](root) {
		alt := plainText(n, src)
		n.RemoveChildren(n)
		n.AppendChild(n, textNode(alt))
	}
}

// unwrap replaces n with its children.
func unwrap(n ast.Node) {
	parent := n.Parent()
	for c := n.FirstChild(); c != nil; {
		next := c.NextSibling()
		parent.InsertBefore(parent, n, c)
		c = next
	}
	parent.RemoveChild(parent, n)
}

// lineOf returns the line of the document where n is, or 0 if unknown.
// Inline nodes do not always know their position: then it is that of the
// first text inside or of the block around, which is close enough.
func lineOf(n ast.Node, src []byte) int {
	pos := n.Pos()
	if pos < 0 {
		for t := range nodes[*ast.Text](n) {
			pos = t.Segment.Start
			break
		}
	}
	for p := n; pos < 0 && p != nil; p = p.Parent() {
		if p.Type() == ast.TypeBlock && p.Lines().Len() > 0 {
			pos = p.Lines().At(0).Start
		}
	}
	if pos < 0 {
		return 0
	}
	return lineAt(src, pos)
}

// lineAt returns the line, from 1, of a position of the document.
func lineAt(src []byte, pos int) int {
	return bytes.Count(src[:min(pos, len(src))], []byte("\n")) + 1
}
