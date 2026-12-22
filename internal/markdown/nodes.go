package markdown

import (
	"iter"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

// nodes lists the nodes of type T under root, in document order. It collects
// them first, so the caller may change the tree while it goes through them.
func nodes[T ast.Node](root ast.Node) iter.Seq[T] {
	var found []T
	// The callback never fails, so Walk does not either.
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := n.(T); ok && entering {
			found = append(found, t)
		}
		return ast.WalkContinue, nil
	})
	return func(yield func(T) bool) {
		for _, n := range found {
			if !yield(n) {
				return
			}
		}
	}
}

// plainText is the text of n as a reader sees it, without markup.
func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Text:
			v := n.Value(src)
			if _, inCode := n.Parent().(*ast.CodeSpan); !inCode {
				// "\*" and "&amp;" are read as "*" and "&".
				v = util.UnescapePunctuations(util.ResolveEntityNames(util.ResolveNumericReferences(v)))
			}
			b.Write(v)
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			if !n.IsCode() { // tags are not text
				b.Write(n.Value)
			}
		case *ast.AutoLink:
			b.Write(n.Label(src))
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// textNode is a node with that text, exactly: goldmark would otherwise read
// "\\*" or "&amp;" in it as if it came from the document.
func textNode(s string) *ast.String {
	n := ast.NewString([]byte(s))
	n.SetRaw(true)
	return n
}

// htmlNode is a node that is written to the page as it is. In goldmark that
// is what "code" means; its "raw" still escapes the text.
func htmlNode(html string) *ast.String {
	n := ast.NewString([]byte(html))
	n.SetCode(true)
	return n
}
