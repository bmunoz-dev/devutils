package markdownui

import (
	"cmp"
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sahilm/fuzzy"

	"github.com/bmunoz-dev/devutils/internal/markdown"
)

// find empties the list and starts looking for documents in dir.
func (m *Model) find(dir string) tea.Cmd {
	m.stopFind()
	ctx, cancel := context.WithCancel(m.ctx)
	m.stopFind = cancel
	m.findGen++
	m.dir, m.finding = dir, true
	m.files = nil
	m.input.Reset()
	m.refilter("")
	return search(ctx, m.findGen, dir, m.deps.Find)
}

func (m *Model) onFiles(msg filesMsg) tea.Cmd {
	if msg.gen != m.findGen {
		return nil
	}
	if msg.done {
		m.finding = false
		if msg.err != nil {
			m.note = errorNote(msg.err)
		}
		return nil
	}
	// The list grows while it is being used. The highlighted file stays
	// highlighted wherever it moves to; but if the user has not touched the
	// list yet, what they expect is the first one, the most recent.
	keep := ""
	if m.cursorUsed {
		keep = m.selected()
	}
	m.files = append(m.files, msg.files...)
	markdown.SortRecent(m.files)
	m.refilter(keep)
	return nextFiles(m.ctx, msg.gen, msg.src)
}

// selected returns the highlighted file, or "" if there is none.
func (m *Model) selected() string {
	if m.cursor >= len(m.matches) {
		return ""
	}
	return m.files[m.matches[m.cursor]].Path
}

// edit gives msg to the text box and filters again if the text changed.
func (m *Model) edit(msg tea.Msg) tea.Cmd {
	before := m.input.Value()
	m.input, _ = m.input.Update(msg)
	if m.input.Value() != before {
		m.refilter("")
	}
	return nil
}

// refilter computes the list again. The cursor goes to the file keep, or to
// the first one if it is "" or no longer there.
func (m *Model) refilter(keep string) {
	m.matches = filter(m.files, m.input.Value())
	at := -1
	if keep != "" {
		at = slices.IndexFunc(m.matches, func(i int) bool { return m.files[i].Path == keep })
	}
	m.cursor, m.cursorUsed = max(at, 0), at >= 0
}

// filter returns the indexes of the files that match every word of query,
// the best match first and, among equals, the most recent.
func filter(files []markdown.File, query string) []int {
	found := make([]int, len(files))
	for i := range found {
		found[i] = i
	}
	words := strings.Fields(fold(query))
	if len(words) == 0 {
		return found
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = fold(f.Path)
	}
	score := make([]int, len(files))
	for _, word := range words {
		candidates := make([]string, len(found))
		for i, f := range found {
			candidates[i] = names[f]
		}
		matches := fuzzy.FindNoSort(word, candidates)
		next := make([]int, len(matches))
		for i, match := range matches {
			next[i] = found[match.Index]
			score[next[i]] += match.Score
		}
		found = next
	}
	slices.SortStableFunc(found, func(a, b int) int { return cmp.Compare(score[b], score[a]) })
	return found
}

// accents lets "vision" find "visión".
var accents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n")

func fold(s string) string { return accents.Replace(strings.ToLower(s)) }

// move moves the cursor of the list on screen.
func (m *Model) move(delta int) {
	if m.folders != nil {
		m.folders.move(delta)
		return
	}
	if len(m.matches) > 0 {
		m.cursor = min(max(m.cursor+delta, 0), len(m.matches)-1)
		m.cursorUsed = true
	}
}

// clickRow highlights the row of the list that is y rows below its top.
func (m *Model) clickRow(y int) {
	if y < 0 || y >= m.layout().listH {
		return
	}
	if m.folders != nil {
		m.folders.selectRow(m.folders.offset + y)
		return
	}
	if row := m.offset + y; row < len(m.matches) {
		m.cursor, m.cursorUsed = row, true
	}
}

// scroll keeps the cursor on screen.
func (m *Model) scroll() {
	h := m.layout().listH
	if m.folders != nil {
		m.folders.offset = scrolled(m.folders.offset, m.folders.cursor, len(m.folders.entries), h)
		return
	}
	m.offset = scrolled(m.offset, m.cursor, len(m.matches), h)
}

// scrolled returns the first row to show so that the cursor is visible,
// moving as little as possible and without leaving empty rows at the end.
func scrolled(offset, cursor, rows, height int) int {
	offset = min(offset, max(rows-height, 0))
	return max(min(offset, cursor), cursor-height+1, 0)
}
