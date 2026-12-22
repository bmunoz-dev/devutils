package markdown

import (
	"cmp"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// File is a document found by Find.
type File struct {
	Path    string // from the folder that was searched, with "/"
	ModTime time.Time
	Size    int64
}

// A batch is sent when it has this many files or this much time has passed,
// so the list on screen starts to fill at once, even in a huge folder.
const (
	batchFiles = 200
	batchTime  = 100 * time.Millisecond
)

// Find looks for documents under dir and gives them in batches, in no
// particular order. It skips the folders of skipDir, and those it may not
// read. It returns when it finishes or ctx is cancelled.
func Find(ctx context.Context, dir string, batch func([]File)) error {
	// WalkDir does not enter a folder that is a link, not even the first.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	var files []File
	last := time.Now()
	err = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == dir {
				return err
			}
			return nil
		}
		if e.IsDir() {
			if path != dir && skipDir(e.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if IsMarkdown(e.Name()) {
			// Stat and not e.Info, to follow a link to a document.
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				if rel, ok := within(dir, path); ok {
					files = append(files, File{Path: rel, ModTime: info.ModTime(), Size: info.Size()})
				}
			}
		}
		if len(files) >= batchFiles || (len(files) > 0 && time.Since(last) >= batchTime) {
			batch(files)
			files, last = nil, time.Now()
		}
		return nil
	})
	if err == nil && len(files) > 0 {
		batch(files)
	}
	return err
}

// SortRecent puts first the documents that changed last.
func SortRecent(files []File) {
	slices.SortFunc(files, func(a, b File) int {
		return cmp.Or(b.ModTime.Compare(a.ModTime), cmp.Compare(a.Path, b.Path))
	})
}
