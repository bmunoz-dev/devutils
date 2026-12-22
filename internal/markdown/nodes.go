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
			b.Write(n.Value)
		case *ast.AutoLink:
			b.Write(n.Label(src))
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}
