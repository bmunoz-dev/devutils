package markdown

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/yuin/goldmark/ast"
	"golang.org/x/net/html"
)

// Tags that do not reach the page. Its policy already stops them from doing
// anything; without them there are no empty boxes nor broken styles either.
var (
	// These go with all they contain.
	droppedElements = map[string]bool{
		"script": true, "style": true, "template": true, "title": true,
		"iframe": true, "object": true, "embed": true, "video": true, "audio": true,
	}
	// The reader misses something if these are removed, so there is a warning.
	visibleElements = map[string]bool{"iframe": true, "object": true, "embed": true, "video": true, "audio": true}
	// Of these only the tag goes; what they contain stays.
	droppedTags = map[string]bool{
		"html": true, "head": true, "body": true, "base": true, "meta": true, "link": true,
		"form": true, "frame": true, "frameset": true, "source": true,
	}
	droppedAttributes = map[string]bool{
		"srcset": true, // the src is enough, and it is the one that goes inside
		"srcdoc": true, "action": true, "formaction": true, "ping": true, "background": true,
	}
)

// convertRawHTML cleans the HTML written in the document and passes its
// images and links through the resolvers.
//
// goldmark gives it in pieces: a <details> may open in one block and close
// in another, with Markdown between them. That is why every piece is read
// tag by tag, without expecting it to be complete.
func (d *Document) convertRawHTML(root ast.Node, src []byte, o Options) {
	for n := range nodes[ast.Node](root) {
		if !hangsFrom(n, root) {
			continue // it was inside a comment
		}
		switch n := n.(type) {
		case *ast.RawHTML:
			var piece bytes.Buffer
			for i := range n.Segments.Len() {
				segment := n.Segments.At(i)
				piece.Write(segment.Value(src))
			}
			out, _ := d.cleanHTML(piece.Bytes(), lineOf(n, src), o)
			replaceWithHTML(n, out)
		case *ast.HTMLBlock:
			piece := blockText(n, src)
			if n.HasClosure() {
				piece += string(n.ClosureLine.Value(src))
			}
			out, openComment := d.cleanHTML([]byte(piece), lineOf(n, src), o)
			if openComment {
				hideComment(n, src)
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

// commentEnd closes an HTML comment.
const commentEnd = "-->"

// hideComment removes what follows n up to the end of the comment that n
// leaves open. An empty line ends an HTML block, so the rest of the comment
// was read as Markdown and would be shown.
func hideComment(n ast.Node, src []byte) {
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
		return
	}
	// Never closed: leaving the text in view is better than losing it.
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

// cleanHTML returns a piece of HTML without comments, scripts and the like.
// openComment tells that it ends inside a comment.
func (d *Document) cleanHTML(piece []byte, line int, o Options) (out string, openComment bool) {
	var b strings.Builder
	z := html.NewTokenizer(bytes.NewReader(piece))
	skipping := "" // the element whose content is being dropped
	for {
		kind := z.Next()
		raw := string(z.Raw()) // Token reuses its memory
		here := line
		if line > 0 {
			line += strings.Count(raw, "\n")
		}
		if kind == html.ErrorToken {
			if z.Err() == io.EOF {
				// What is left is a tag without its ">". As text it cannot
				// join what comes next and become a tag in the browser.
				b.WriteString(escape(raw))
			}
			return b.String(), openComment
		}
		tok := z.Token()
		switch {
		case kind == html.CommentToken:
			openComment = strings.HasPrefix(raw, "<!--") && !strings.HasSuffix(raw, commentEnd) && !strings.HasSuffix(raw, "--!>")
		case kind == html.DoctypeToken:
		case skipping != "":
			if kind == html.EndTagToken && tok.Data == skipping {
				skipping = ""
			}
		case kind == html.TextToken:
			b.WriteString(raw)
		case droppedElements[tok.Data]:
			if kind != html.StartTagToken {
				break
			}
			if tok.Data != "embed" { // it has no closing tag
				skipping = tok.Data
			}
			if visibleElements[tok.Data] {
				d.take(Ref{Warning: &Warning{Type: "html_dropped", Message: fmt.Sprintf("se quitó un <%s>: la página no puede mostrarlo", tok.Data)}}, here)
			}
		case droppedTags[tok.Data]:
		case kind == html.EndTagToken:
			b.WriteString(raw)
		default:
			b.WriteString(d.cleanTag(tok, raw, here, o))
		}
	}
}

// cleanTag returns an opening tag without the attributes that run code, and
// with its image or link resolved.
func (d *Document) cleanTag(tok html.Token, raw string, line int, o Options) string {
	kept := make([]html.Attribute, 0, len(tok.Attr))
	changed := false
	alt, missing := "", ""
	for _, a := range tok.Attr {
		if strings.HasPrefix(a.Key, "on") || droppedAttributes[a.Key] {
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
