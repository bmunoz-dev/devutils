package markdownui

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// folderList is the list to choose another folder: first the ones used
// before, then what is inside dir.
type folderList struct {
	dir     string
	entries []folderEntry
	cursor  int
	offset  int
	loading bool
}

// folderEntry is a row of the list. One without path is a heading, which
// cannot be highlighted.
type folderEntry struct {
	label, path string
	recent      bool
}

// openFolder shows dir in the folder list. from is the folder to highlight,
// if it is there.
func (m *Model) openFolder(dir, from string) tea.Cmd {
	m.foldGen++
	if m.folders == nil {
		m.folders = &folderList{dir: dir, loading: true}
	}
	gen, recent, short := m.foldGen, m.deps.Recent, m.tilde
	return func() tea.Msg {
		entries, err := readFolder(dir, recent, short)
		return foldersMsg{gen: gen, dir: dir, from: from, entries: entries, err: err}
	}
}

// readFolder makes the rows for dir. If it cannot be read, the recent
// folders and ".." are still useful.
func readFolder(dir string, recent []string, short func(string) string) ([]folderEntry, error) {
	var out []folderEntry
	for _, r := range recent {
		if info, err := os.Stat(r); r == dir || err != nil || !info.IsDir() {
			continue
		}
		if len(out) == 0 {
			out = append(out, folderEntry{label: "Recientes"})
		}
		out = append(out, folderEntry{label: short(r), path: r, recent: true})
	}
	if len(out) > 0 {
		out = append(out, folderEntry{label: "Dentro de " + short(dir)})
	}
	if parent := filepath.Dir(dir); parent != dir {
		out = append(out, folderEntry{label: "..", path: parent})
	}
	inside, err := os.ReadDir(dir)
	for _, e := range inside {
		path := filepath.Join(dir, e.Name())
		if !strings.HasPrefix(e.Name(), ".") && isFolder(path, e) {
			out = append(out, folderEntry{label: e.Name(), path: path})
		}
	}
	return out, err
}

func isFolder(path string, e fs.DirEntry) bool {
	if e.Type()&fs.ModeSymlink == 0 {
		return e.IsDir()
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (m *Model) onFolders(msg foldersMsg) {
	if msg.gen != m.foldGen || m.folders == nil {
		return
	}
	l := &folderList{dir: msg.dir, entries: msg.entries}
	l.selectRow(0)
	l.move(0)
	for i, e := range l.entries {
		// The last one: a recent folder may be the same as one inside.
		if msg.from != "" && e.path == msg.from {
			l.cursor = i
		}
	}
	m.folders = l
	if msg.err != nil {
		m.note = errorNote(msg.err)
	}
}

func (m *Model) onFolderKey(k string) tea.Cmd {
	l := m.folders
	switch k {
	case "esc":
		m.closeFolders()
	case "ctrl+s":
		return m.searchIn(l.dir)
	case "enter":
		if l.cursor >= len(l.entries) {
			return nil
		}
		switch e := l.entries[l.cursor]; {
		case e.recent: // it was chosen before, so there is no need to go in
			return m.searchIn(e.path)
		case e.path != "":
			return m.openFolder(e.path, l.dir)
		}
	}
	return nil
}

func (m *Model) closeFolders() {
	m.foldGen++ // whatever was still loading is not wanted
	m.folders = nil
}

// searchIn changes the finder to dir.
func (m *Model) searchIn(dir string) tea.Cmd {
	m.closeFolders()
	m.note = note{}
	return tea.Batch(m.find(dir), m.remember(dir))
}

// selectRow highlights a row, if it is not a heading.
func (l *folderList) selectRow(row int) {
	if row >= 0 && row < len(l.entries) && l.entries[row].path != "" {
		l.cursor = row
	}
}

// move moves the cursor delta rows, skipping headings. The first row may be
// one, so the cursor stops at the first folder.
func (l *folderList) move(delta int) {
	step := 1
	if delta < 0 {
		step = -1
	}
	row := min(max(l.cursor+delta, 0), len(l.entries)-1)
	for _, dir := range []int{step, -step} {
		for r := row; r >= 0 && r < len(l.entries); r += dir {
			if l.entries[r].path != "" {
				l.cursor = r
				return
			}
		}
	}
}
