package markdown

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"sync"

	"github.com/yuin/goldmark/ast"
)

// isDiagram tells whether a code block is a Mermaid diagram. It is drawn by
// the browser, with the library inside the page: drawing it here would need
// a browser engine.
func isDiagram(n ast.Node, src []byte) bool {
	f, ok := n.(*ast.FencedCodeBlock)
	return ok && strings.EqualFold(string(f.Language(src)), "mermaid")
}

// countDiagrams tells RenderPage whether the page needs Mermaid.
func countDiagrams(root ast.Node, src []byte) int {
	total := 0
	for n := range nodes[*ast.FencedCodeBlock](root) {
		if isDiagram(n, src) {
			total++
		}
	}
	return total
}

// mermaidJS is the library (mermaid.min.js 11.17.2 from npm, MIT). It is 3.5
// MB, so it is kept compressed in the binary and only goes into the pages
// that have diagrams.
var mermaidJS = sync.OnceValue(func() string {
	data, err := assets.ReadFile("assets/mermaid.min.js.gz")
	if err != nil {
		panic(err) // the file is part of the binary
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		panic(err)
	}
	js, err := io.ReadAll(r)
	if err != nil {
		panic(err)
	}
	return string(js)
})
