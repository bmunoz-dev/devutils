package markdown

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"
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
	// These only count inside an <svg>. The ones left out, such as <image>
	// or <animate>, could bring or change something behind our back.
	svgTags = set("circle clippath defs desc ellipse filter g line lineargradient marker mask path pattern polygon polyline radialgradient rect stop " +
		"switch symbol text textpath title tspan use view " +
		"feblend fecolormatrix fecomponenttransfer fecomposite feconvolvematrix fediffuselighting fedisplacementmap fedistantlight fedropshadow " +
		"feflood fefunca fefuncb fefuncg fefuncr fegaussianblur femerge femergenode femorphology feoffset fepointlight fespecularlighting " +
		"fespotlight fetile feturbulence")
	// The rest of htmlTags must be closed. If not, it is the name of the
	// tag, as in "un <details> se pliega".
	voidElements = set("br col hr img wbr")
	neverClosed  = set("br col hr img wbr p li dt dd tr td th thead tbody tfoot colgroup rp rt")

	// These run or change the page, so they go with all they contain. The
	// policy of the page would stop them anyway.
	droppedElements = set("script style")
	// The page cannot show these, and the reader misses something.
	mediaElements = set("iframe object embed video audio")
	// What is inside these is code: "%%" is not a comment there.
	codeElements = set("pre code samp")

	droppedAttributes = set("srcset srcdoc action formaction ping background referrerpolicy")
)

func set(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

// htmlCleaner cleans the HTML of a document. It does so in three steps,
// because whether a tag is HTML or a word depends on what comes later: read
// cuts every piece into parts, pair joins each opening tag with the one that
// closes it, and write puts the parts together again.
type htmlCleaner struct {
	d      *Document
	o      Options
	pieces []*htmlPiece

	// How many are open, while writing.
	svg, picture, media int
}

// htmlPiece is one node with HTML: a whole block, or a single tag in the
// middle of a text.
type htmlPiece struct {
	node   ast.Node
	raw    string
	inline bool
	parts  []*htmlPart
}

// htmlPart is a tag, or a text that is already as it must be written.
type htmlPart struct {
	text string // of a text; the rest is empty then

	tag    string
	kind   html.TokenType
	tok    html.Token
	raw    string
	line   int
	inline bool // as in htmlPiece
	paired bool // it closes another tag or is closed by it
	gone   bool // an element that has been dropped, already without its content
}

// convertRawHTML cleans the HTML written in the document and passes its
// images and links through the resolvers.
//
// goldmark gives it in pieces: a <details> may open in one block and close
// in another, with Markdown between them. That is why every piece is read
// tag by tag, without expecting it to be complete.
func (d *Document) convertRawHTML(root ast.Node, src []byte, o Options) {
	c := &htmlCleaner{d: d, o: o}
	for n := range nodes[ast.Node](root) {
		if !hangsFrom(n, root) {
			continue // it was inside a comment
		}
		switch n := n.(type) {
		case *ast.RawHTML: // one tag, or one comment
			var raw strings.Builder
			for i := range n.Segments.Len() {
				segment := n.Segments.At(i)
				raw.Write(segment.Value(src))
			}
			p := &htmlPiece{node: n, raw: raw.String(), inline: true}
			c.read(p, lineOf(n, src))
			c.pieces = append(c.pieces, p)
		case *ast.HTMLBlock:
			p := &htmlPiece{node: n, raw: blockText(n, src)}
			if n.HasClosure() {
				p.raw += string(n.ClosureLine.Value(src))
			}
			line := lineOf(n, src)
			if open := c.read(p, line); open != "" && !d.hideComment(n, src) {
				// It never ends. Showing it is better than losing the rest
				// of the document.
				p.parts = append(p.parts, &htmlPart{text: "<pre>" + escape(open) + "</pre>\n"})
				d.warnComment(line + strings.Count(strings.TrimSuffix(p.raw, open), "\n"))
			}
			c.pieces = append(c.pieces, p)
		}
	}
	c.pair(src)
	for _, p := range c.pieces {
		out := c.write(p)
		if p.inline && out == escape(p.raw) {
			// Text and not HTML, so it counts in the ID of a heading.
			replaceWithText(p.node, p.raw)
			continue
		}
		replaceWithHTML(p.node, out)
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
// nothing, if the comment never ends or does so in another place, such as a
// footnote: looking for a later end would hide what is in between.
func (d *Document) hideComment(n ast.Node, src []byte) bool {
	_, start := extent(n)
	i := bytes.Index(src[start:], []byte(commentEnd))
	if i < 0 {
		return false
	}
	end := start + i
	var hidden []ast.Node
	for s := n.NextSibling(); s != nil; s = s.NextSibling() {
		if s.Kind() == extast.KindFootnoteList {
			return false // goldmark puts it at the end, wherever it was
		}
		hidden = append(hidden, s)
		from, to := extent(s)
		switch {
		case from > end:
			return false
		case end >= to: // or it has no text, and to is 0
			continue
		}
		parent := n.Parent()
		if rest := bytes.TrimSpace(src[end+len(commentEnd) : max(to, end+len(commentEnd))]); len(rest) > 0 {
			// Shown as plain text: it is no longer known what it was.
			p := ast.NewParagraph()
			p.AppendChild(p, textNode(string(rest)))
			parent.InsertAfter(parent, s, p)
		}
		for _, h := range hidden {
			parent.RemoveChild(parent, h)
		}
		// The footnotes written inside the comment are still in the page.
		for f := range nodes[*extast.Footnote](n.OwnerDocument()) {
			if from, _ := extent(f); from > start && from < end {
				d.warnComment(lineAt(src, from))
			}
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

// read cuts a piece into parts, and leaves out what never reaches the page.
// It returns the comment that the piece leaves without its end, if any.
func (c *htmlCleaner) read(p *htmlPiece, line int) (open string) {
	add := func(text string) { p.parts = append(p.parts, &htmlPart{text: text}) }
	z := html.NewTokenizer(strings.NewReader(p.raw))
	dropping, dropped, from := "", "", 0 // the element being dropped, what it had and its line
	code, warned := 0, false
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
			if dropping == "" {
				add(escape(raw))
			} else {
				add("<pre>" + escape(dropped) + "</pre>\n")
				c.d.warn("html_open", from, "el <%s> no se cierra: lo que sigue se ve sin convertir", dropping)
			}
			return open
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
			if code == 0 {
				// goldmark does not look for comments here.
				text, unclear := cutComments(raw)
				if unclear >= 0 && !warned {
					warned = true
					c.d.warnComment(here + strings.Count(raw[:unclear], "\n"))
				}
				raw = text
			}
			// Go reads some elements as text where a browser may not, and a
			// tag inside would pass without being looked at.
			add(strings.ReplaceAll(raw, "<", "&lt;"))
			continue
		case kind == html.CommentToken && strings.HasPrefix(raw, commentStart):
			if !strings.HasSuffix(raw, commentEnd) && !strings.HasSuffix(raw, "--!>") {
				open = raw
			}
			continue
		case kind == html.CommentToken || kind == html.DoctypeToken: // "<?php ?>" is read as a comment
			add(escape(raw))
			continue
		}
		part := &htmlPart{tag: tag, kind: kind, tok: tok, raw: raw, line: here, inline: p.inline}
		if !p.inline && kind == html.StartTagToken && tag != "embed" && (droppedElements[tag] || mediaElements[tag]) {
			dropping, dropped, from = tag, raw, here
			part.gone = true
		} else {
			z.NextIsNotRawText() // look at every tag, whatever it is inside of
		}
		if codeElements[tag] && kind == html.StartTagToken {
			code++
		} else if codeElements[tag] && !start {
			code = max(code-1, 0)
		}
		p.parts = append(p.parts, part)
	}
}

// pair joins the tags of the document. One in the middle of a paragraph only
// goes with others of the same paragraph: "un <details> se pliega" must not
// open what a real </details> closes later. At the start of a paragraph it
// may open something longer, and at the end it may close it.
func (c *htmlCleaner) pair(src []byte) {
	c.pairTitles()
	type opening struct {
		part  *htmlPart
		block ast.Node
		outer bool // it may be closed in another block
	}
	open := map[string][]opening{}
	for _, p := range c.pieces {
		block, first, last := p.node, true, true
		if p.inline {
			block = blockOf(p.node)
			first = p.node.Parent() == block && onlyHTML(p.node, ast.Node.PreviousSibling, src)
			last = p.node.Parent() == block && onlyHTML(p.node, ast.Node.NextSibling, src)
		}
		for _, part := range p.parts {
			if part.gone || part.tag == "title" { // see pairTitles
				continue
			}
			switch part.kind {
			case html.StartTagToken:
				open[part.tag] = append(open[part.tag], opening{part, block, first})
			case html.EndTagToken:
				list := open[part.tag]
				for i := len(list) - 1; i >= 0; i-- {
					if o := list[i]; o.block == block || o.outer && last {
						o.part.paired, part.paired = true, true
						open[part.tag] = list[:i] // what opened inside it never closed
						break
					}
				}
			}
		}
	}
}

// pairTitles joins every <title> of a drawing with its end, which has to be in
// the same block, and turns the tags between them into text. Depending on
// what is around, a browser reads that as HTML or as text up to the first
// "</title>", even inside an attribute: a tag could then hide another.
func (c *htmlCleaner) pairTitles() {
	type place struct {
		part  *htmlPart
		block ast.Node
	}
	var all []place
	for _, p := range c.pieces {
		block := blockOf(p.node)
		for _, part := range p.parts {
			all = append(all, place{part, block})
		}
	}
	svg := 0
	for i := 0; i < len(all); i++ {
		part := all[i].part
		switch {
		case part.tag == "svg" && part.kind == html.StartTagToken:
			svg++
		case part.tag == "svg" && part.kind == html.EndTagToken:
			svg = max(svg-1, 0)
		case part.tag == "title" && part.kind == html.StartTagToken && svg > 0:
			end := i + 1
			for end < len(all) && all[end].block == all[i].block && (all[end].part.tag != "title" || all[end].part.kind != html.EndTagToken) {
				end++
			}
			if end == len(all) || all[end].block != all[i].block {
				continue
			}
			part.paired, all[end].part.paired = true, true
			for _, inside := range all[i+1 : end] {
				if p := inside.part; p.tag != "" && !p.gone {
					*p = htmlPart{text: escape(p.raw)}
				}
			}
			i = end
		}
	}
}

// blockOf returns the block that n is in, or n if it is one.
func blockOf(n ast.Node) ast.Node {
	for n.Type() != ast.TypeBlock {
		n = n.Parent()
	}
	return n
}

// onlyHTML tells whether there is nothing but tags and spaces from n to one
// end of its paragraph.
func onlyHTML(n ast.Node, next func(ast.Node) ast.Node, src []byte) bool {
	for s := next(n); s != nil; s = next(s) {
		if t, ok := s.(*ast.Text); ok && util.IsBlank(t.Value(src)) {
			continue
		}
		if _, ok := s.(*ast.RawHTML); !ok {
			return false
		}
	}
	return true
}

// write returns a piece with only what the page admits.
func (c *htmlCleaner) write(p *htmlPiece) string {
	var b strings.Builder
	for _, part := range p.parts {
		tag, start := part.tag, part.kind != html.EndTagToken
		switch {
		case tag == "":
			b.WriteString(part.text)
		case mediaElements[tag] && !part.gone && !part.paired && (!start || len(part.tok.Attr) == 0):
			b.WriteString(escape(part.raw)) // the name of the tag
		case mediaElements[tag]:
			if start {
				c.d.warn("html_dropped", part.line, "se quitó un <%s>: la página no puede mostrarlo", tag)
			}
			if part.paired && start {
				c.media++
			} else if part.paired {
				c.media--
			}
		case tag == "source" && (c.picture > 0 || c.media > 0): // the <img> that goes with it is enough
		case c.svg > 0 && !c.admits(part):
			// As text it would not be seen either.
			if start && tag != "script" && tag != "metadata" && !strings.Contains(tag, ":") {
				c.d.warn("html_dropped", part.line, "el dibujo pierde un <%s>: la página no lo admite dentro de un <svg>", tag)
			}
		case part.gone:
		case !c.admits(part):
			b.WriteString(escape(part.raw))
		case !start:
			switch tag {
			case "svg":
				c.svg--
			case "picture":
				c.picture--
			}
			b.WriteString(part.raw)
		default:
			b.WriteString(c.d.cleanTag(part.tok, part.raw, part.line, c.svg > 0 || tag == "svg", c.o))
			switch {
			case part.kind == html.SelfClosingTagToken && c.svg == 0 && tag != "svg" && !neverClosed[tag]:
				b.WriteString("</" + tag + ">") // for a browser, <a name="x"/> stays open
			case part.kind == html.StartTagToken && tag == "svg":
				c.svg++
			case part.kind == html.StartTagToken && tag == "picture":
				c.picture++
			}
		}
	}
	return b.String()
}

// admits tells whether a tag works as HTML here.
func (c *htmlCleaner) admits(p *htmlPart) bool {
	switch {
	case p.gone:
		return false
	case c.svg > 0 && p.tag == "title":
		return p.paired // open, it would swallow the page if the <svg> is not right
	case c.svg > 0 && p.tag == "use" && p.kind != html.EndTagToken:
		return !slices.ContainsFunc(p.tok.Attr, outsideRef)
	case c.svg > 0 && svgTags[p.tag]:
		return true
	case !htmlTags[p.tag]:
		return false
	case voidElements[p.tag]:
		return p.kind != html.EndTagToken || p.paired || p.tag == "br"
	case neverClosed[p.tag]:
		// In a sentence, "un <li>" is the name of the tag.
		return p.paired || p.kind != html.EndTagToken && (!p.inline || len(p.tok.Attr) > 0)
	case p.kind == html.SelfClosingTagToken:
		return c.svg > 0 || len(p.tok.Attr) > 0 // <a name="x"/>, but not the name of a tag
	}
	return p.paired
}

// outsideRef tells whether an attribute of a drawing points out of the page.
func outsideRef(a html.Attribute) bool {
	return (a.Key == "href" || a.Key == "xlink:href") && !strings.HasPrefix(strings.TrimSpace(a.Val), "#")
}

func (d *Document) warn(kind string, line int, format string, a ...any) {
	d.Warnings = append(d.Warnings, Warning{Type: kind, Line: line, Message: fmt.Sprintf(format, a...)})
}

// remoteStyle tells whether a style loads something: it could bring it from
// the internet, and tell who reads. Only url(#id), a part of a drawing, is
// inside the page. A "\" could hide the rest.
func remoteStyle(style string) bool {
	style = strings.ToLower(style)
	if strings.Contains(style, `\`) || strings.Contains(style, "image-set(") {
		return true
	}
	for _, rest := range strings.Split(style, "url(")[1:] {
		if !strings.HasPrefix(strings.TrimLeft(rest, " \t\n\"'"), "#") {
			return true
		}
	}
	return false
}

// pixels matches the sizes that aspectRatio can use.
var pixels = regexp.MustCompile(`^([1-9]\d*)(?:px)?$`)

// aspectRatio is the style of an image that has both sizes. When it does not
// fit, the page makes it narrower and this keeps the proportion that the
// author gave. It is empty if a size is missing or is not in pixels.
func aspectRatio(width, height string) string {
	w, h := pixels.FindStringSubmatch(width), pixels.FindStringSubmatch(height)
	if w == nil || h == nil {
		return ""
	}
	return "aspect-ratio:" + w[1] + "/" + h[1]
}

// cleanAddress is an address as browsers read it: they ignore the spaces
// around it and the line breaks and tabs inside.
func cleanAddress(ref string) string {
	return strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(strings.Trim(ref, " \t\n\r\f"))
}

// cleanTag returns an opening tag without the attributes that run code, and
// with its image or link resolved. drawing says that it belongs to an <svg>,
// where many attributes are styles.
func (d *Document) cleanTag(tok html.Token, raw string, line int, drawing bool, o Options) string {
	kept := make([]html.Attribute, 0, len(tok.Attr))
	changed := false
	alt, missing := "", ""
	if tok.Data == "img" && len(tok.Attr) == 0 {
		return escape(raw) // the name of the tag, not an image
	}
	for _, a := range tok.Attr {
		if strings.HasPrefix(a.Key, "on") || droppedAttributes[a.Key] {
			changed = true
			continue
		}
		if (drawing || a.Key == "style") && a.Key != "href" && a.Key != "xlink:href" && remoteStyle(a.Val) || svgTags[tok.Data] && outsideRef(a) {
			changed = true
			d.warn("html_dropped", line, "se quitó «%s» de un <%s>: carga algo de fuera de la página", a.Key, tok.Data)
			continue
		}
		old := a.Val
		switch {
		case tok.Data == "img" && a.Key == "src":
			if a.Val = d.image(cleanAddress(old), line, o); a.Val == "" {
				missing = old
			}
		case tok.Data == "a" && (a.Key == "href" || a.Key == "xlink:href"):
			a.Val = d.link(cleanAddress(old), line, o)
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
	if tok.Data == "img" {
		if ratio := aspectRatio(attribute(kept, "width"), attribute(kept, "height")); ratio != "" {
			style := strings.TrimRight(attribute(kept, "style"), "; \n")
			if style != "" {
				style += ";"
			}
			kept = slices.DeleteFunc(kept, func(a html.Attribute) bool { return a.Key == "style" })
			kept = append(kept, html.Attribute{Key: "style", Val: style + ratio})
			changed = true
		}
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

func attribute(list []html.Attribute, key string) string {
	for _, a := range list {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
