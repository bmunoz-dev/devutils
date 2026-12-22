package markdown

import (
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// markNode is ==highlighted text==.
type markNode struct{ ast.BaseInline }

var kindMark = ast.NewNodeKind("Mark")

func (*markNode) Kind() ast.NodeKind           { return kindMark }
func (n *markNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// markParser finds ==text== with goldmark's own rules for emphasis, which
// is what keeps "a == b" out: a delimiter must touch the text it marks.
type markParser struct{}

func (markParser) Trigger() []byte { return []byte{'='} }

func (p markParser) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	d := parser.ScanDelimiter(line, before, 2, p)
	if d == nil || d.OriginalLength != 2 {
		return nil
	}
	// "a==1 y b==2" compares: a mark does not begin nor end inside a word.
	d.CanOpen = d.CanOpen && !isWord(before)
	if after, _ := utf8.DecodeRune(line[d.OriginalLength:]); isWord(after) {
		d.CanClose = false
	}
	d.Segment = segment.WithStop(segment.Start + d.OriginalLength)
	block.Advance(d.OriginalLength)
	pc.PushDelimiter(d)
	return d
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// These three make markParser a parser.DelimiterProcessor.

func (markParser) IsDelimiter(b byte) bool { return b == '=' }
func (markParser) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}
func (markParser) OnMatch(int) ast.Node { return &markNode{} }

func (blockRenderer) mark(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<mark>")
	} else {
		_, _ = w.WriteString("</mark>")
	}
	return ast.WalkContinue, nil
}
