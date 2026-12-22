package markdown

import (
	"bytes"
	"fmt"
	"regexp"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
)

// goldmark, like GitHub, leaves out two things that the author did write.
// They are easy to miss, so there is a warning.

// warnExtraCells notes the rows with more cells than the header. A common
// reason is a "|" inside code, which has to be written "\|".
func (d *Document) warnExtraCells(root ast.Node, src []byte) {
	for row := range nodes[*extast.TableRow](root) {
		if row.Pos() < 0 {
			continue
		}
		cells := bytes.TrimSpace(src[row.Pos():lineEnd(src, row.Pos())])
		cells = bytes.TrimPrefix(cells, []byte("|"))
		for range row.ChildCount() {
			_, cells = cutCell(cells)
		}
		if len(bytes.Trim(cells, "| \t")) > 0 {
			d.Warnings = append(d.Warnings, Warning{
				Type: "table_cells", Line: lineAt(src, row.Pos()),
				Message: fmt.Sprintf("la fila tiene más celdas que el encabezado y no se ve «%s»; un | dentro de una celda se escribe \\|", bytes.TrimSpace(cells)),
			})
		}
	}
}

// cutCell splits a row after its first cell.
func cutCell(row []byte) (cell, rest []byte) {
	for i, c := range row {
		if c == '|' && (i == 0 || row[i-1] != '\\') {
			return row[:i], row[i+1:]
		}
	}
	return row, nil
}

// footnoteDefinition matches the start of "[^name]: text".
var footnoteDefinition = regexp.MustCompile(`(?m)^ {0,3}\[\^([^\]\n]+)\]:`)

// warnUnusedFootnotes notes the footnotes that the text never mentions, and
// those that repeat the name of another.
// goldmark has already removed them, so what gives them away is that no
// block of the document has their line.
func (d *Document) warnUnusedFootnotes(root ast.Node, src []byte) {
	matches := footnoteDefinition.FindAllSubmatchIndex(src, -1)
	if len(matches) == 0 {
		return
	}
	used := map[string]bool{}
	for f := range nodes[*extast.Footnote](root) {
		used[string(f.Ref)] = true
	}
	shown := map[int]bool{} // lines that belong to some block
	for n := range nodes[ast.Node](root) {
		if n.Type() == ast.TypeBlock {
			for i := range n.Lines().Len() {
				shown[lineAt(src, n.Lines().At(i).Start)] = true
			}
		}
	}
	for _, m := range matches {
		name, line := string(src[m[2]:m[3]]), lineAt(src, m[2])
		if shown[line] {
			continue
		}
		reason := "el texto no la menciona"
		if used[name] {
			if len(bytes.TrimSpace(src[m[1]:lineEnd(src, m[1])])) == 0 {
				continue // its text begins on the next line
			}
			reason = "hay otra antes con el mismo nombre"
		}
		d.warn("footnote_unused", line, "la nota al pie «%s» no se ve: %s", name, reason)
	}
}
