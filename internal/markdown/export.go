package markdown

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Exported is a page ready to be sent.
type Exported struct {
	HTML     []byte
	Warnings []Warning
	Diagrams int // how many it has; only a browser can tell if they are right
}

// Export converts a document into a page that can be sent to somebody: its
// images go inside, and links to local files, which the other person does
// not have, become text.
func Export(s Source, p PageOptions) (Exported, error) {
	src, err := s.ReadFile(s.Path)
	if err != nil {
		return Exported{}, err
	}
	doc, err := Convert(src, Options{Name: path.Base(s.Path), Image: s.embedImage, Link: dropLink, Wiki: NewWikiIndex(s)})
	if err != nil {
		return Exported{}, err
	}
	doc.CheckDelivery(p)
	page, err := RenderPage(doc, p)
	return Exported{HTML: page, Warnings: doc.Warnings, Diagrams: doc.Diagrams}, err
}

// embedImage puts the image inside the page.
func (s Source) embedImage(ref string) Ref {
	return s.ResolveImage(ref, func(p Picture) string {
		return "data:" + p.MIME + ";base64," + base64.StdEncoding.EncodeToString(p.Data)
	})
}

func dropLink(ref string) Ref {
	return Ref{Warning: &Warning{
		Type:    "link_local",
		Message: fmt.Sprintf("el enlace a «%s» quedó como texto: quien reciba la página no tiene ese archivo", ref),
	}}
}

// DefaultOutput is where file is exported to: beside it, as .html.
func DefaultOutput(file string) string {
	return strings.TrimSuffix(file, filepath.Ext(file)) + ".html"
}

// IsOurs tells whether devutils wrote the page at path, so it can be
// replaced without asking.
func IsOurs(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	// The mark is among the first lines; the page may be very long.
	head := make([]byte, 1024)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return bytes.Contains(head[:n], []byte(`<meta name="generator" content="`+generator+`">`)), nil
}

// WriteFile writes data in a temporary file and renames it, so an error
// halfway never leaves a cut page in place of the previous one. If path is a
// link, the page goes where it leads: renaming over it would remove the link.
func WriteFile(path string, data []byte) error {
	path, err := followLinks(path)
	if err != nil {
		return err
	}
	mode, exists := os.FileMode(0o644), false
	if info, err := os.Stat(path); err == nil {
		mode, exists = info.Mode().Perm(), true
	}
	// Not os.CreateTemp: its files are only for the owner, and giving them
	// other permissions later would ignore the umask of the user.
	tmp := filepath.Join(filepath.Dir(path), ".devutils-"+rand.Text()+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer os.Remove(tmp) // does nothing after the rename
	_, err = f.Write(data)
	if exists {
		err = errors.Join(err, f.Chmod(mode)) // as it was, whatever the umask
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// followLinks returns where path leads, which may not exist yet:
// filepath.EvalSymlinks only follows the links to something that does.
func followLinks(path string) (string, error) {
	for range 40 { // as many as Linux follows
		target, err := os.Readlink(path)
		if err != nil {
			return path, nil // not a link
		}
		if !filepath.IsAbs(target) {
			// The folder may be a link too, and ".." starts at the real one.
			dir, err := filepath.EvalSymlinks(filepath.Dir(path))
			if err != nil {
				return "", err
			}
			target = filepath.Join(dir, target)
		}
		path = target
	}
	return "", fmt.Errorf("%s es un enlace que no termina en ningún archivo", path)
}
