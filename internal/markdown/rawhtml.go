package markdown

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"golang.org/x/net/html"
)

// Only the tags listed here work as HTML. Any other is shown as it was
// written: in a technical text "<archivo>" or "List<String>" are words, and a
// browser would hide them; a <select> or a <textarea> would even swallow
// the rest of the page.
var (
	htmlTags = set("a abbr address article aside b bdi bdo big blockquote br caption center cite code col colgroup dd del details dfn div dl dt " +
		"em figcaption figure font footer h1 h2 h3 h4 h5 h6 header hr i img ins kbd li main mark nav ol p picture pre q rp rt ruby " +
		"s samp section small span strike strong sub summary sup svg table tbody td tfoot th thead time tr tt u ul var wbr")
	// These only count inside an <svg>.
	svgTags = set("circle clippath defs desc ellipse g line lineargradient marker mask path pattern polygon polyline radialgradient rect stop symbol text tspan")
	// The rest of htmlTags must be closed somewhere in the document. If not,
	// it is the name of the tag, as in "un <details> se pliega".
	neverClosed = set("br col hr img wbr p li dt dd tr td th thead tbody tfoot colgroup rp rt")

	// These run or change the page, so they go with all they contain. The
	// policy of the page would stop them anyway.
	droppedElements = set("script style")
	// The page cannot show these, and the reader misses something.
	mediaElements = set("iframe object embed video audio")

	droppedAttributes = set("srcset srcdoc action formaction ping background referrerpolicy")
)

func set(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

// remoteStyle matches a style that loads something. A "\" could hide it.
var remoteStyle = regexp.MustCompile(`(?i)url\(|image-set\(|\\`)

// closingTag matches the closing tags of a document.
var closingTag = regexp.MustCompile(`</([a-zA-Z][a-zA-Z0-9]*)`)

// htmlCleaner cleans the pieces of HTML of a document, in order.
type htmlCleaner struct {
	d      *Document
	o      Options
	closed map[string]bool // tags that are closed somewhere
	svg    int             // how many <svg> are open
}

// convertRawHTML cleans the HTML written in the document and passes its
// images and links through the resolvers.
//
// goldmark gives it in pieces: a <details> may open in one block and close
// in another, with Markdown between them. That is why every piece is read
// tag by tag, without expecting it to be complete.
func (d *Document) convertRawHTML(root ast.Node, src []byte, o Options) {
	c := &htmlCleaner{d: d, o: o, closed: map[string]bool{}}
	for _, m := range closingTag.FindAllSubmatch(src, -1) {
		c.closed[strings.ToLower(string(m[1]))] = true
	}
	for n := range nodes[ast.Node](root) {
		if !hangsFrom(n, root) {
			continue // it was inside a comment
		}
		switch n := n.(type) {
		case *ast.RawHTML: // one tag, or one comment
			var piece strings.Builder
			for i := range n.Segments.Len() {
				segment := n.Segments.At(i)
				piece.Write(segment.Value(src))
			}
			out, _ := c.clean(piece.String(), lineOf(n, src), true)
			if out == escape(piece.String()) {
				// Text and not HTML, so it counts in the ID of a heading.
				n.Parent().ReplaceChild(n.Parent(), n, textNode(piece.String()))
				continue
			}
			replaceWithHTML(n, out)
		case *ast.HTMLBlock:
			piece := blockText(n, src)
			if n.HasClosure() {
				piece += string(n.ClosureLine.Value(src))
			}
			line := lineOf(n, src)
			out, open := c.clean(piece, line, false)
			if open != "" && !hideComment(n, src) {
				// It never ends. Showing it is better than losing the rest
				// of the document.
				out += "<pre>" + escape(open) + "</pre>\n"
				d.warnComment(line + strings.Count(strings.TrimSuffix(piece, open), "\n"))
			}
			replaceWithHTML(n, out)
		}
	}
}

func hangsFrom(n, root ast.Node) bool {
	for ; n != nil; n = n.Parent() {
		if n == root {
			return true
		}
	}
	return false
}

func replaceWithHTML(n ast.Node, html string) {
	n.Parent().ReplaceChild(n.Parent(), n, htmlNode(html))
}

// The marks of an HTML comment.
const (
	commentStart = "<!--"
	commentEnd   = "-->"
)

// hideComment removes what follows n up to the end of the comment that n
// leaves open. An empty line ends an HTML block, so the rest of the comment
// was read as Markdown and would be shown. It returns false, and removes
// nothing, if the comment never ends.
func hideComment(n ast.Node, src []byte) bool {
	var hidden []ast.Node
	for s := n.NextSibling(); s != nil; s = s.NextSibling() {
		hidden = append(hidden, s)
		from, to := extent(s)
		_, rest, found := bytes.Cut(src[from:to], []byte(commentEnd))
		if !found {
			continue
		}
		parent := n.Parent()
		if rest = bytes.TrimSpace(rest); len(rest) > 0 {
			// Shown as plain text: it is no longer known what it was.
			p := ast.NewParagraph()
			p.AppendChild(p, textNode(string(rest)))
			parent.InsertAfter(parent, s, p)
		}
		for _, h := range hidden {
			parent.RemoveChild(parent, h)
		}
		return true
	}
	return false
}

// extent is the part of the document that a block takes.
func extent(block ast.Node) (from, to int) {
	from = -1
	for n := range nodes[ast.Node](block) {
		if n.Type() != ast.TypeBlock {
			continue
		}
		for i := range n.Lines().Len() {
			line := n.Lines().At(i)
			if from < 0 || line.Start < from {
				from = line.Start
			}
			to = max(to, line.Stop)
		}
		if h, ok := n.(*ast.HTMLBlock); ok && h.HasClosure() {
			to = max(to, h.ClosureLine.Stop)
		}
	}
	return max(from, 0), to
}

// clean returns a piece of HTML with only what the page admits. open is the
// comment that the piece leaves without its end, if any. inline says that
// the piece is a single tag in the middle of a text.
func (c *htmlCleaner) clean(piece string, line int, inline bool) (out, open string) {
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(piece))
	dropping, dropped, from := "", "", 0 // the element being dropped, what it had and its line
	for {
		kind := z.Next()
		raw := string(z.Raw()) // Token reuses its memory
		here := line
		if line > 0 { // 0 is unknown
			line += strings.Count(raw, "\n")
		}
		if kind == html.ErrorToken {
			// What is left is a tag without its ">". As text it cannot join
			// what comes next and become a tag in the browser.
			dropped += raw
			switch {
			case dropping == "":
				b.WriteString(escape(raw))
			default:
				b.WriteString("<pre>" + escape(dropped) + "</pre>\n")
				c.d.warn("html_open", from, "el <%s> no se cierra: lo que sigue se ve sin convertir", dropping)
			}
			return b.String(), open
		}
		tok := z.Token()
		tag, start := tok.Data, kind != html.EndTagToken
		switch {
		case dropping != "":
			dropped += raw
			if !start && tag == dropping {
				dropping = ""
			}
			continue
		case kind == html.TextToken:
			// Go reads some elements as text where a browser may not, and a
			// tag inside would pass without being looked at.
			b.WriteString(strings.ReplaceAll(raw, "<", "&lt;"))
			continue
		case kind == html.CommentToken && strings.HasPrefix(raw, commentStart):
			if !strings.HasSuffix(raw, commentEnd) && !strings.HasSuffix(raw, "--!>") {
				open = raw
			}
			continue
		case kind == html.CommentToken || kind == html.DoctypeToken: // "<?php ?>" is read as a comment
			b.WriteString(escape(raw))
			continue
		}
		if start && !inline && kind == html.StartTagToken && tag != "embed" && (droppedElements[tag] || mediaElements[tag]) {
			dropping, dropped, from = tag, raw, here
		}
		switch {
		case mediaElements[tag]:
			if start {
				c.d.warn("html_dropped", here, "se quitó un <%s>: la página no puede mostrarlo", tag)
			}
		case dropping != "" || tag == "source": // an <img> goes with it
		case !c.admits(tag):
			b.WriteString(escape(raw))
		case !start:
			if tag == "svg" {
				c.svg = max(c.svg-1, 0)
			}
			b.WriteString(raw)
		default:
			if tag == "svg" && kind == html.StartTagToken {
				c.svg++
			}
			b.WriteString(c.d.cleanTag(tok, raw, here, c.o))
		}
		if dropping == "" {
			z.NextIsNotRawText() // look at every tag, whatever it is inside of
		}
	}
}

// admits tells whether a tag works as HTML here.
func (c *htmlCleaner) admits(tag string) bool {
	if svgTags[tag] && c.svg > 0 {
		return true
	}
	return htmlTags[tag] && (neverClosed[tag] || c.closed[tag])
}

func (d *Document) warn(kind string, line int, format string, a ...any) {
	d.Warnings = append(d.Warnings, Warning{Type: kind, Line: line, Message: fmt.Sprintf(format, a...)})
}

// cleanTag returns an opening tag without the attributes that run code, and
// with its image or link resolved.
func (d *Document) cleanTag(tok html.Token, raw string, line int, o Options) string {
	kept := make([]html.Attribute, 0, len(tok.Attr))
	changed := false
	alt, missing := "", ""
	if tok.Data == "img" && len(tok.Attr) == 0 {
		return escape(raw) // the name of the tag, not an image
	}
	for _, a := range tok.Attr {
		// A style can bring things from the internet, and tell who reads.
		remote := a.Key == "style" && remoteStyle.MatchString(a.Val)
		if strings.HasPrefix(a.Key, "on") || droppedAttributes[a.Key] || remote {
			changed = true
			continue
		}
		old := a.Val
		switch {
		case tok.Data == "img" && a.Key == "src":
			if a.Val = d.image(old, line, o); a.Val == "" {
				missing = old
			}
		case tok.Data == "a" && a.Key == "href":
			a.Val = d.link(old, line, o)
		case tok.Data == "img" && a.Key == "alt":
			alt = a.Val
		}
		if a.Val != old {
			changed = true
			if a.Val == "" {
				continue // an <a> without href is plain text
			}
		}
		kept = append(kept, a)
	}
	switch {
	case missing != "" && alt != "":
		return escape(alt)
	case missing != "":
		return escape(missing)
	case !changed:
		return raw // as it was: names such as viewBox keep their capitals
	}
	tok.Attr = kept
	return tok.String()
}
