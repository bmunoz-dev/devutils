package markdown

import (
	"bytes"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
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

// A comment is dangerous both ways: a mark that pairs with the wrong one
// hides text that should be seen, and one without a pair shows a private
// note. So a pair is only accepted when it is clear, and whatever is left
// in view gets a warning.

// delimited is a block between marks. Its lines include the marks.
type delimited struct {
	ast.BaseBlock
	mark string
	end  int // position in the document right after the closing mark
}

var kindDelimited = ast.NewNodeKind("Delimited")

func (*delimited) Kind() ast.NodeKind           { return kindDelimited }
func (*delimited) IsRaw() bool                  { return true } // nothing in it is Markdown
func (n *delimited) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// delimitedParser reads the blocks that begin with mark.
type delimitedParser struct{ mark string }

func (p delimitedParser) Trigger() []byte { return []byte{p.mark[0]} }

func (p delimitedParser) Open(parent ast.Node, reader text.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, segment := reader.PeekLine()
	indent := len(line) - len(bytes.TrimLeft(line, " "))
	if !bytes.HasPrefix(line[indent:], []byte(p.mark)) {
		return nil, parser.NoChildren
	}
	inside := min(segment.Start-segment.Padding+indent+len(p.mark), len(reader.Source()))
	end := -1
	if i := bytes.Index(line[indent+len(p.mark):], []byte(p.mark)); i >= 0 {
		if p.mark == commentMark {
			return nil, parser.NoChildren // commentParser removes it, and reads what follows
		}
		if len(bytes.TrimSpace(line[indent+len(p.mark)+i+len(p.mark):])) > 0 {
			return nil, parser.NoChildren // the line goes on: formulaParser reads it
		}
		end = inside + i + len(p.mark)
	} else if parent.Kind() == ast.KindDocument {
		// Inside a quote or a list it is not known where the block ends, so
		// there only a pair within one paragraph counts.
		end = closingMark(reader.Source(), inside, p.mark)
	}
	if end < 0 {
		return nil, parser.NoChildren // without a pair it is ordinary text
	}
	n := &delimited{mark: p.mark, end: end}
	n.Lines().Append(segment)
	advanceLine(reader, line, segment)
	return n, parser.NoChildren
}

// fence matches the line that opens or closes a block of code.
var fence = regexp.MustCompile("^ {0,3}(```+|~~~+)")

// closingMark returns the position after the mark that closes the block
// whose first line has the position from, or -1 if there is none. A mark
// does not count if it is inside code, if it opens something of its own, or
// if it is a percentage, as in "sube 10%% cada mes".
func closingMark(src []byte, from int, mark string) int {
	open := "" // the fence of the code we are in
	for start := lineEnd(src, from); start < len(src); start = lineEnd(src, start) {
		line := src[start:lineEnd(src, start)]
		if m := fence.FindSubmatch(line); m != nil {
			switch f := string(m[1]); {
			case open == "":
				open = f
			case f[0] == open[0] && len(f) >= len(open):
				open = ""
			}
			continue
		}
		if open != "" {
			continue
		}
		text := bytes.TrimSpace(line)
		i := bytes.Index(text, []byte(mark))
		if i < 0 {
			continue
		}
		after := text[i+len(mark):]
		if mark == commentMark && len(after) > 0 && beforeMark(string(text), i) != otherBefore {
			continue
		}
		if bytes.Contains(after, []byte(mark)) || (i == 0 && len(after) > 0) {
			return -1
		}
		return start + bytes.Index(line, []byte(mark)) + len(mark)
	}
	return -1
}

// lineEnd returns where the line after the one at pos begins.
func lineEnd(src []byte, pos int) int {
	if i := bytes.IndexByte(src[pos:], '\n'); i >= 0 {
		return pos + i + 1
	}
	return len(src)
}

func (p delimitedParser) Continue(node ast.Node, reader text.Reader, _ parser.Context) parser.State {
	n := node.(*delimited)
	if last := n.Lines().At(n.Lines().Len() - 1); last.Stop >= n.end {
		return parser.Close
	}
	line, segment := reader.PeekLine()
	n.Lines().Append(segment)
	advanceLine(reader, line, segment)
	if segment.Stop >= n.end {
		return parser.Close
	}
	return parser.Continue | parser.NoChildren
}

// advanceLine moves to the end of the line, but not over its line break,
// which is what goldmark expects from a block parser.
func advanceLine(reader text.Reader, line []byte, segment text.Segment) {
	reader.Advance(segment.Len() - len(line) + len(bytes.TrimSuffix(line, []byte("\n"))))
}

// Close gives the text after the closing mark, if any, a paragraph of its own.
// The comments stay in the tree until removeComments.
func (p delimitedParser) Close(node ast.Node, reader text.Reader, _ parser.Context) {
	n := node.(*delimited)
	last := n.Lines().At(n.Lines().Len() - 1)
	if last.Stop <= n.end {
		return
	}
	n.Lines().Set(n.Lines().Len()-1, last.WithStop(n.end))
	rest := text.NewSegment(n.end, last.Stop)
	if rest = rest.TrimLeftSpace(reader.Source()); !rest.IsEmpty() {
		para := ast.NewParagraph()
		para.Lines().Append(rest)
		n.Parent().InsertAfter(n.Parent(), n, para)
	}
}

func (delimitedParser) CanInterruptParagraph() bool { return true }
func (delimitedParser) CanAcceptIndentedLine() bool { return false }

// commentNode is a %%comment%% inside a paragraph.
type commentNode struct{ ast.BaseInline }

var kindComment = ast.NewNodeKind("Comment")

func (*commentNode) Kind() ast.NodeKind           { return kindComment }
func (n *commentNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// commentParser reads the %%comments%% inside a paragraph.
type commentParser struct{}

// visibleComments is where the parser leaves the positions of the marks that
// look like a comment but stay in view.
var visibleComments = parser.NewContextKey()

func (commentParser) Trigger() []byte { return []byte{commentMark[0]} }

func (commentParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, segment := block.PeekLine()
	if !bytes.HasPrefix(line, []byte(commentMark)) {
		return nil
	}
	source := string(block.Source())
	startLine, start := block.Position()
	if inCodeTag(parent, block) {
		return nil
	}
	block.Advance(len(commentMark))
	end := -1 // where the closing mark is
	for end < 0 {
		line, seg := block.PeekLine()
		if line == nil {
			break
		}
		if i := bytes.Index(line, []byte(commentMark)); i >= 0 {
			end = seg.Start - seg.Padding + i
			block.Advance(i + len(commentMark))
		} else {
			block.AdvanceLine()
		}
	}
	verdict := judgeComment(source, segment.Start, end)
	if verdict == isComment {
		return &commentNode{}
	}
	block.SetPosition(startLine, start)

	atStart := !parent.HasChildren() && block.PrecendingCharacter() == '\n'
	elsewhere := strings.Contains(source[segment.Start+len(commentMark):], commentMark)
	if verdict == isUnclear || verdict == isOpen && (atStart || elsewhere) {
		seen, _ := pc.Get(visibleComments).([]int)
		pc.Set(visibleComments, append(seen, segment.Start))
	}
	return nil
}

// inCodeTag tells whether the reader is inside a <code> of the paragraph that
// is closed later on. Otherwise <code> is only the name of the tag.
func inCodeTag(parent ast.Node, block text.Reader) bool {
	for n := parent.LastChild(); n != nil; n = n.PreviousSibling() {
		raw, ok := n.(*ast.RawHTML)
		if !ok || raw.Segments.Len() == 0 {
			continue
		}
		first := raw.Segments.At(0)
		m := codeTag.FindSubmatch(first.Value(block.Source()))
		if m == nil {
			continue
		}
		if len(m[1]) > 0 {
			return false
		}
		line, start := block.Position()
		defer block.SetPosition(line, start)
		for {
			rest, _ := block.PeekLine()
			if rest == nil {
				return false
			}
			if bytes.Contains(bytes.ToLower(rest), append([]byte("</"), bytes.ToLower(m[2])...)) {
				return true
			}
			block.AdvanceLine()
		}
	}
	return false
}

// codeTag matches the tags of codeElements.
var codeTag = regexp.MustCompile(`(?i)^<(/?)(code|pre|samp)\b`)

// What is before a mark in its line.
const (
	otherBefore  = iota
	letterBefore // right before
	digitBefore  // right before
	spacedDigit  // a number and a space, as percentages are written in Spanish
)

func beforeMark(text string, pos int) int {
	last, _ := utf8.DecodeLastRuneInString(text[:pos])
	switch {
	case unicode.IsLetter(last):
		return letterBefore
	case unicode.IsDigit(last):
		return digitBefore
	}
	last, _ = utf8.DecodeLastRuneInString(strings.TrimRight(text[:pos], " \t\u00a0\u202f"))
	if unicode.IsDigit(last) {
		return spacedDigit
	}
	return otherBefore
}

// The answers of judgeComment.
const (
	isText    = iota
	isOpen    // it could be a comment, but it is not closed
	isUnclear // it could be one, and it could be something else
	isComment
)

// judgeComment tells what the mark at open is. end is where the next mark of
// the paragraph is, or -1. Only what is clearly a comment is hidden: hiding
// two percentages would take away the text between them.
func judgeComment(text string, open, end int) int {
	before := beforeMark(text, open)
	switch {
	case end < 0 && before == otherBefore:
		return isOpen
	case end < 0:
		return isText
	case before == otherBefore:
		return isComment
	case before == letterBefore:
		return isUnclear
	}
	inside, after := text[open+len(commentMark):end], text[end+len(commentMark):]
	first, _ := utf8.DecodeRuneInString(inside)
	last, _ := utf8.DecodeLastRuneInString(inside)
	if before == spacedDigit {
		// "A las 10 %%llamar a Ana%%" is one; "el 20 %% de…" may not be.
		if inside == "" || unicode.IsSpace(first) || unicode.IsDigit(last) && !unicode.IsLetter(first) {
			return isUnclear
		}
		return isComment
	}
	next, _ := utf8.DecodeRuneInString(after)
	switch {
	case inside == "":
		return isText
	case unicode.IsLetter(first): // "100%%preguntar a Ana%%"
		return isUnclear
	case unicode.IsDigit(last): // "de 100%% a 200%%"
		return isText
	case unicode.IsSpace(last) && after != "" && !unicode.IsSpace(next):
		return isText // "100%% seguro %%nota%%": the second mark opens the comment
	}
	return isUnclear
}

// cutComments removes the %%comments%% of a text inside HTML, with the same
// rules as commentParser. unclear is the position of the first mark that
// stays in view and may be a comment, or -1.
func cutComments(text string) (out string, unclear int) {
	var b strings.Builder
	unclear = -1
	kept := 0 // up to where text is already in b or left out
	for pos := 0; ; {
		i := strings.Index(text[pos:], commentMark)
		if i < 0 {
			b.WriteString(text[kept:])
			return b.String(), unclear
		}
		open := pos + i
		pos = open + len(commentMark)
		end := strings.Index(text[pos:], commentMark)
		if end >= 0 {
			end += pos
		}
		switch verdict := judgeComment(text, open, end); {
		case verdict == isComment:
			b.WriteString(text[kept:open])
			pos = end + len(commentMark)
			kept = pos
		case unclear < 0 && verdict != isText:
			unclear = open
		}
	}
}

// formulaNode is a $$formula$$ inside a paragraph.
type formulaNode struct {
	ast.BaseInline
	text string // as it was written, with its marks
	pos  int
}

var kindFormula = ast.NewNodeKind("Formula")

func (*formulaNode) Kind() ast.NodeKind           { return kindFormula }
func (n *formulaNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// formulaParser reads the $$formulas$$ inside a paragraph.
type formulaParser struct{}

func (formulaParser) Trigger() []byte { return []byte{formulaMark[0]} }

func (formulaParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, segment := block.PeekLine()
	if !bytes.HasPrefix(line, []byte(formulaMark)) {
		return nil
	}
	startLine, start := block.Position()
	var b strings.Builder
	b.WriteString(formulaMark)
	block.Advance(len(formulaMark))
	for {
		line, _ := block.PeekLine()
		if line == nil {
			break
		}
		i := bytes.Index(line, []byte(formulaMark))
		if i < 0 {
			b.Write(line)
			block.AdvanceLine()
			continue
		}
		b.Write(line[:i+len(formulaMark)])
		inside := b.String()[len(formulaMark):]
		if strings.TrimSpace(strings.TrimSuffix(inside, formulaMark)) == "" || notFormula.MatchString(inside) {
			break
		}
		block.Advance(i + len(formulaMark))
		return &formulaNode{text: b.String(), pos: segment.Start}
	}
	block.SetPosition(startLine, start)
	return nil
}

// notFormula matches what is not written in a formula: code, comments, links
// and bold text. The "$$" around are then something else, such as the number
// of a process in a shell.
var notFormula = regexp.MustCompile("`|%%|<!--|\\]\\(|\\*\\*")

// removeComments takes the %%comments%% out of the document, and the
// paragraphs that had nothing else.
func removeComments(root ast.Node, src []byte) {
	for n := range nodes[*delimited](root) {
		if n.mark == commentMark {
			n.Parent().RemoveChild(n.Parent(), n)
		}
	}
	for n := range nodes[*commentNode](root) {
		p := n.Parent()
		p.RemoveChild(p, n)
		if p.Kind() == ast.KindParagraph && isBlank(p, src) {
			p.Parent().RemoveChild(p.Parent(), p)
		}
	}
}

func isBlank(n ast.Node, src []byte) bool {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); !ok || !util.IsBlank(t.Value(src)) {
			return false
		}
	}
	return true
}

// warnComments notes the comments that will be seen: those that commentParser
// left, and the HTML ones that an empty line cuts in two.
func (d *Document) warnComments(root ast.Node, src []byte, pc parser.Context) {
	percent, _ := pc.Get(visibleComments).([]int)
	for _, pos := range percent {
		d.warnComment(lineAt(src, pos))
	}
	for t := range nodes[*ast.Text](root) {
		i := bytes.Index(t.Value(src), []byte(commentStart))
		if _, inCode := t.Parent().(*ast.CodeSpan); i < 0 || inCode {
			continue
		}
		if pos := t.Segment.Start + i; pos == 0 || src[pos-1] != '\\' {
			d.warnComment(lineAt(src, pos))
		}
	}
}

func (d *Document) warnComment(line int) {
	d.Warnings = append(d.Warnings, Warning{
		Type: "comment_visible", Line: line,
		Message: "este comentario se ve en la página: no está claro dónde empieza o termina",
	})
}

// warnFormulas notes the formulas of the document, which are not converted.
// Those inside a paragraph become plain text.
func (d *Document) warnFormulas(root ast.Node, src []byte) {
	const message = "las fórmulas no se convierten: se ven como están escritas"
	for n := range nodes[*delimited](root) {
		d.warn("math", lineOf(n, src), message)
	}
	for n := range nodes[*formulaNode](root) {
		d.warn("math", lineAt(src, n.pos), message)
		replaceWithText(n, n.text)
	}
}
