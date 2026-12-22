package markdown

import (
	"bytes"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v3"
	chromahtml "github.com/alecthomas/chroma/v3/formatters/html"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// codeRenderer draws the code blocks: highlighted by chroma, with their
// language on top. The copy button is added by page.js, because without
// JavaScript it would do nothing.
type codeRenderer struct{}

// RegisterFuncs implements renderer.NodeRenderer.
func (r codeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, r.render)
	reg.Register(ast.KindCodeBlock, r.render)
}

func (codeRenderer) render(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	if isDiagram(n, src) {
		_, _ = w.WriteString(`<figure class="diagram"><pre>` + escape(blockText(n, src)) + "</pre></figure>\n")
		return ast.WalkSkipChildren, nil
	}
	lang := ""
	if f, ok := n.(*ast.FencedCodeBlock); ok {
		lang = string(f.Language(src))
	}
	_, _ = w.WriteString(`<div class="code">`)
	if lang != "" {
		_, _ = w.WriteString(`<div class="code-lang">` + escape(lang) + `</div>`)
	}
	_, _ = w.WriteString(`<pre class="chroma"><code>`)
	if err := highlight(w, blockText(n, src), lang); err != nil {
		return ast.WalkStop, err
	}
	_, _ = w.WriteString("</code></pre></div>\n")
	return ast.WalkSkipChildren, nil
}

// codeFormatter writes only the coloured text, with CSS classes instead of
// colours, so one page can have a light and a dark theme.
var codeFormatter = chromahtml.New(chromahtml.WithClasses(true), chromahtml.PreventSurroundingPre(true))

// highlight writes code with colours, or plain if chroma does not know lang.
func highlight(w util.BufWriter, code, lang string) error {
	lexer := lexers.Get(lang)
	if lang == "" || lexer == nil {
		_, err := w.WriteString(escape(code))
		return err
	}
	tokens, err := chroma.Coalesce(lexer).Tokenise(code)
	if err != nil {
		_, err := w.WriteString(escape(code))
		return err
	}
	// Into a buffer first: if the lexer fails halfway, w has nothing yet.
	var buf bytes.Buffer
	if err := codeFormatter.Format(&buf, styles.Get("github"), tokens); err != nil {
		_, err := w.WriteString(escape(code))
		return err
	}
	_, err = w.Write(buf.Bytes())
	return err
}

// codeCSS is the style sheet of the highlighted code. Paper is always light.
// The themes do not mix: the dark one does not say every colour, and what it
// leaves out has to be like the rest of the text, not like the light one.
var codeCSS = sync.OnceValue(func() string {
	var light, dark bytes.Buffer
	// Writing to a buffer cannot fail.
	_ = codeFormatter.WriteCSS(&light, styles.Get("github"))
	_ = codeFormatter.WriteCSS(&dark, styles.Get("github-dark"))
	return "@media print, (prefers-color-scheme: light) {\n" + light.String() + "}\n@media screen and (prefers-color-scheme: dark) {\n" + dark.String() + "}\n"
})

// blockText returns the text of a block made of lines, such as a code block.
func blockText(n ast.Node, src []byte) string {
	var b strings.Builder
	for i := range n.Lines().Len() {
		line := n.Lines().At(i)
		b.Write(line.Value(src))
	}
	return b.String()
}

func escape(s string) string { return string(util.EscapeHTML([]byte(s))) }
