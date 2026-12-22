package markdown

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// calloutMark is the first line of a callout: "[!tip]", with a "-" or "+" if
// it can be folded. GitHub calls them alerts and has five types; Obsidian
// has more.
var calloutMark = regexp.MustCompile(`^\[!([\p{L}\d_-]+)\]([+-]?)[ \t]*`)

// calloutTypes gives the look and the title of every known type.
var calloutTypes = map[string]struct{ class, title string }{
	"note": {"note", "Nota"}, "info": {"note", "Información"}, "todo": {"note", "Pendiente"},
	"abstract": {"note", "Resumen"}, "summary": {"note", "Resumen"}, "tldr": {"note", "Resumen"},
	"example": {"note", "Ejemplo"}, "quote": {"note", "Cita"}, "cite": {"note", "Cita"},
	"important": {"note", "Importante"},
	"tip":       {"tip", "Consejo"}, "hint": {"tip", "Pista"},
	"success": {"tip", "Correcto"}, "check": {"tip", "Correcto"}, "done": {"tip", "Hecho"},
	"question": {"warning", "Pregunta"}, "help": {"warning", "Ayuda"}, "faq": {"warning", "Preguntas frecuentes"},
	"warning": {"warning", "Advertencia"}, "attention": {"warning", "Atención"},
	"caution": {"danger", "Precaución"}, "danger": {"danger", "Peligro"}, "error": {"danger", "Error"},
	"failure": {"danger", "Fallo"}, "fail": {"danger", "Fallo"}, "missing": {"danger", "Falta"}, "bug": {"danger", "Error"},
}

// calloutNode is a callout. Its first child is always a calloutTitle.
type calloutNode struct {
	ast.BaseBlock
	class string
	fold  string // "" cannot be folded, "-" starts folded, "+" unfolded
}

type calloutTitle struct {
	ast.BaseBlock
	fold bool
}

var (
	kindCallout      = ast.NewNodeKind("Callout")
	kindCalloutTitle = ast.NewNodeKind("CalloutTitle")
)

func (*calloutNode) Kind() ast.NodeKind            { return kindCallout }
func (*calloutTitle) Kind() ast.NodeKind           { return kindCalloutTitle }
func (n *calloutNode) Dump(src []byte, level int)  { ast.DumpHelper(n, src, level, nil, nil) }
func (n *calloutTitle) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// convertCallouts turns the quotes that begin with "[!type]" into callouts.
func convertCallouts(root ast.Node, src []byte) {
	for quote := range nodes[*ast.Blockquote](root) {
		first, ok := quote.FirstChild().(*ast.Paragraph)
		if !ok || first.Lines().Len() == 0 {
			continue
		}
		line := first.Lines().At(0)
		m := calloutMark.FindSubmatch(line.Value(src))
		if m == nil {
			continue
		}
		name, fold := string(m[1]), string(m[2])
		look, known := calloutTypes[strings.ToLower(name)]
		if !known { // Obsidian also shows the name of a type it does not know
			r, size := utf8.DecodeRuneInString(name)
			look.class, look.title = "note", string(unicode.ToUpper(r))+strings.ToLower(name[size:])
		}

		title := &calloutTitle{fold: fold != ""}
		moveTitle(first, title, line.Start+len(m[0]))
		if plainText(title, src) == "" && title.ChildCount() == 0 {
			title.AppendChild(title, textNode(look.title))
		}
		box := &calloutNode{class: look.class, fold: fold}
		box.AppendChild(box, title)
		if first.ChildCount() == 0 {
			quote.RemoveChild(quote, first)
		}
		for c := quote.FirstChild(); c != nil; {
			next := c.NextSibling()
			box.AppendChild(box, c)
			c = next
		}
		quote.Parent().ReplaceChild(quote.Parent(), quote, box)
	}
}

// moveTitle moves the rest of the first line of p, from the position from,
// to title. What is before is the mark, which is dropped.
func moveTitle(p *ast.Paragraph, title ast.Node, from int) {
	for c := p.FirstChild(); c != nil; {
		next := c.NextSibling()
		t, isText := c.(*ast.Text)
		endOfLine := isText && (t.SoftLineBreak() || t.HardLineBreak())
		if isText {
			t.SetSoftLineBreak(false)
			t.SetHardLineBreak(false)
			t.Segment.Start = max(t.Segment.Start, from)
		}
		if isText && t.Segment.Start >= t.Segment.Stop {
			p.RemoveChild(p, c)
		} else {
			title.AppendChild(title, c)
		}
		if endOfLine {
			return
		}
		c = next
	}
}

// blockRenderer draws the blocks that goldmark does not have.
type blockRenderer struct{}

func (r blockRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindCallout, r.callout)
	reg.Register(kindCalloutTitle, r.calloutTitle)
	reg.Register(kindDelimited, r.formula)
	reg.Register(kindMark, r.mark)
}

func (blockRenderer) callout(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*calloutNode)
	tag, open := "div", ""
	if n.fold != "" {
		tag = "details"
	}
	if n.fold == "+" {
		open = " open"
	}
	if entering {
		_, _ = w.WriteString("<" + tag + ` class="callout callout-` + n.class + `"` + open + ">\n")
	} else {
		_, _ = w.WriteString("</" + tag + ">\n")
	}
	return ast.WalkContinue, nil
}

func (blockRenderer) calloutTitle(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	tag := "p"
	if node.(*calloutTitle).fold {
		tag = "summary"
	}
	if entering {
		_, _ = w.WriteString("<" + tag + ` class="callout-title">`)
	} else {
		_, _ = w.WriteString("</" + tag + ">\n")
	}
	return ast.WalkContinue, nil
}

func (blockRenderer) formula(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(`<pre class="math">` + escape(strings.TrimSpace(blockText(n, src))) + "</pre>\n")
	}
	return ast.WalkSkipChildren, nil
}
