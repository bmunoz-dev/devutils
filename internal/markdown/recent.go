package markdown

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
)

// maxRecent is how many folders are remembered.
const maxRecent = 10

// Recent remembers the last folders where documents were searched, in a
// small JSON file. It is only a convenience: if the file is missing or
// damaged, there are no recent folders and nothing else happens.
type Recent struct{ Path string }

// DefaultRecentPath returns <user cache dir>/devutils/markdown.json.
func DefaultRecentPath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "devutils", "markdown.json"), nil
}

// recentFile is the content of the file.
type recentFile struct {
	Folders []string `json:"folders"`
}

// Load returns the folders, the last one used first.
func (r Recent) Load() []string {
	data, err := os.ReadFile(r.Path)
	if err != nil {
		return nil
	}
	var f recentFile
	if json.Unmarshal(data, &f) != nil {
		return nil
	}
	return f.Folders
}

// Add puts dir first.
func (r Recent) Add(dir string) error {
	folders := slices.DeleteFunc(r.Load(), func(d string) bool { return d == dir })
	folders = append([]string{dir}, folders...)
	data, err := json.Marshal(recentFile{Folders: folders[:min(len(folders), maxRecent)]})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.Path), 0o755); err != nil {
		return err
	}
	return WriteFile(r.Path, data)
}

// StartDir is where to start searching: where the user is, except in their
// home folder. Nobody works there, and it is slow to search, so the last
// folder used is a better guess.
func StartDir(cwd, home string, recent []string) string {
	if cwd != home {
		return cwd
	}
	for _, dir := range recent {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return cwd
}
