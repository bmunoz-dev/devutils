package markdownui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/markdown"
)

// Everything slow (walking the disk, converting a document) runs in a
// command and comes back to Update as one of these messages.

// fileSource is what a search produces: batches of files and, once files is
// closed, the error that ended it (nil for a normal end).
type fileSource struct {
	files <-chan []markdown.File
	err   <-chan error // buffered; written before files is closed
}

// filesMsg brings a batch of the search number gen. One of an earlier
// search, in a folder that is no longer shown, is ignored.
type filesMsg struct {
	gen   uint64
	files []markdown.File
	done  bool
	err   error
	src   *fileSource
}

// foldersMsg brings the content of a folder for the folder list.
type foldersMsg struct {
	gen     uint64
	dir     string
	from    string // the folder to highlight, when going up
	entries []folderEntry
	err     error
}

// viewedMsg is the result of showing a document in the browser.
type viewedMsg struct {
	name, url string
	err       error
}

// exportedMsg is the result of exporting a document.
type exportedMsg struct {
	name     string // as shown
	file     string // where it is
	delivery bool
	result   ExportResult
	err      error
}

// search starts looking for documents in dir.
func search(ctx context.Context, gen uint64, dir string, find FindFunc) tea.Cmd {
	return func() tea.Msg {
		files, errc := make(chan []markdown.File), make(chan error, 1)
		go func() {
			defer close(files)
			err := find(ctx, dir, func(batch []markdown.File) {
				select {
				case files <- batch:
				case <-ctx.Done():
				}
			})
			if err != nil && ctx.Err() == nil {
				errc <- err
			}
		}()
		return nextFiles(ctx, gen, &fileSource{files: files, err: errc})()
	}
}

// nextFiles waits for the next batch of a search.
func nextFiles(ctx context.Context, gen uint64, src *fileSource) tea.Cmd {
	return func() tea.Msg {
		select {
		case batch, ok := <-src.files:
			if ok {
				return filesMsg{gen: gen, files: batch, src: src}
			}
		case <-ctx.Done():
		}
		select {
		case err := <-src.err:
			return filesMsg{gen: gen, done: true, err: err}
		default:
			return filesMsg{gen: gen, done: true}
		}
	}
}
