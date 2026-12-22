package markdown

import (
	"bytes"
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
	if p.Delivery && p.author(doc.Meta) == "" {
		doc.Warnings = append(doc.Warnings, Warning{
			Type:    "author_missing",
			Message: "la entrega no lleva autor: usa --author o pon tu nombre en markdown.author, en la configuración",
		})
	}
	page, err := RenderPage(doc, p)
	return Exported{HTML: page, Warnings: doc.Warnings, Diagrams: doc.Diagrams}, err
}

func (s Source) embedImage(ref string) Ref {
	if strings.HasPrefix(ref, "data:") {
		return Ref{URL: ref}
	}
	if ref != "" && !isLocal(ref) {
		return Ref{URL: ref, Warning: &Warning{
			Type:    "image_remote",
			Message: fmt.Sprintf("la imagen «%s» está en internet: sin conexión no se verá", ref),
		}}
	}
	data, mime, w := s.Image(ref)
	if w != nil {
		return Ref{Warning: w}
	}
	return Ref{URL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}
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
// halfway never leaves a cut page in place of the previous one.
func WriteFile(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".devutils-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // does nothing after the rename
	_, err = tmp.Write(data)
	// CreateTemp only lets the owner read the file.
	err = errors.Join(err, tmp.Chmod(mode), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
