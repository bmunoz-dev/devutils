package markdown

import (
	"bytes"
	"unicode"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Two things are written between a pair of marks and may take many lines:
// Obsidian's %%comments%% and $$formulas$$. They are goldmark parsers, and
// not replacements in the text, so what is inside code is left alone.

// commentMark hides text from the reader: it never reaches the page.
// formulaMark is shown as it is written, because devutils does not convert
// formulas; a parser of its own keeps goldmark from reading a_1*b_1 as
// Markdown.
const (
	commentMark = "%%"
	formulaMark = "$$"
)

// delimited is a block between marks. Its lines include the marks.
type delimited struct {
	ast.BaseBlock
	mark string
	done bool // the closing mark was found
}

var kindDelimited = ast.NewNodeKind("Delimited")

func (*delimited) Kind() ast.NodeKind           { return kindDelimited }
func (n *delimited) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// delimitedParser reads the blocks that begin with mark.
type delimitedParser struct{ mark string }

func (p delimitedParser) Trigger() []byte { return []byte{p.mark[0]} }

func (p delimitedParser) Open(_ ast.Node, reader text.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, segment := reader.PeekLine()
	indent := len(line) - len(bytes.TrimLeft(line, " "))
	if !bytes.HasPrefix(line[indent:], []byte(p.mark)) {
		return nil, parser.NoChildren
	}
	// Without a closing mark it is ordinary text. Taking it would hide the
	// rest of the document.
	inside := segment.Start - segment.Padding + indent + len(p.mark)
	if inside > len(reader.Source()) || !bytes.Contains(reader.Source()[inside:], []byte(p.mark)) {
		return nil, parser.NoChildren
	}
	n := &delimited{mark: p.mark}
	n.Lines().Append(segment)
	n.done = bytes.Contains(line[indent+len(p.mark):], []byte(p.mark))
	advanceLine(reader, line, segment)
	return n, parser.NoChildren
}

func (p delimitedParser) Continue(node ast.Node, reader text.Reader, _ parser.Context) parser.State {
	n := node.(*delimited)
	if n.done {
		return parser.Close
	}
	line, segment := reader.PeekLine()
	n.Lines().Append(segment)
	n.done = bytes.Contains(line, []byte(p.mark))
	advanceLine(reader, line, segment)
	if n.done {
		return parser.Close
	}
	return parser.Continue | parser.NoChildren
}

// advanceLine moves to the end of the line, but not over its line break,
// which is what goldmark expects from a block parser.
func advanceLine(reader text.Reader, line []byte, segment text.Segment) {
	reader.Advance(segment.Len() - len(line) + len(bytes.TrimSuffix(line, []byte("\n"))))
}

// Close removes a comment. The text after it, if any, becomes a paragraph.
func (p delimitedParser) Close(node ast.Node, reader text.Reader, _ parser.Context) {
	if p.mark != commentMark {
		return
	}
	parent := node.Parent()
	last := node.Lines().At(node.Lines().Len() - 1)
	after := bytes.LastIndex(last.Value(reader.Source()), []byte(p.mark)) + len(p.mark)
	last.Start += after - last.Padding
	last.Padding = 0
	if rest := last.TrimLeftSpace(reader.Source()); !rest.IsEmpty() {
		para := ast.NewParagraph()
		para.Lines().Append(rest)
		parent.ReplaceChild(parent, node, para)
		return
	}
	parent.RemoveChild(parent, node)
}

func (delimitedParser) CanInterruptParagraph() bool { return true }
func (delimitedParser) CanAcceptIndentedLine() bool { return false }

// commentParser removes the %%comments%% inside a paragraph.
type commentParser struct{}

func (commentParser) Trigger() []byte { return []byte{commentMark[0]} }

func (commentParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	before := block.PrecendingCharacter()
	// "100%% seguro y 200%% más" is not a comment.
	if !bytes.HasPrefix(line, []byte(commentMark)) || unicode.IsLetter(before) || unicode.IsDigit(before) {
		return nil
	}
	startLine, start := block.Position()
	block.Advance(len(commentMark))
	for {
		line, _ := block.PeekLine()
		if line == nil {
			block.SetPosition(startLine, start) // never closed: it is text
			return nil
		}
		if i := bytes.Index(line, []byte(commentMark)); i >= 0 {
			block.Advance(i + len(commentMark))
			return ast.NewString(nil)
		}
		block.AdvanceLine()
	}
}

// warnFormulas notes the formulas of the document, which are not converted.
func (d *Document) warnFormulas(root ast.Node, src []byte) {
	for n := range nodes[*delimited](root) {
		d.Warnings = append(d.Warnings, Warning{
			Type: "math", Line: lineOf(n, src),
			Message: "las fórmulas no se convierten: se ven como están escritas",
		})
	}
}
