package markdown

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Source is a document and the folder that its references may not leave. The
// limit protects the reader of somebody else's document: without it, an
// image could point to any file of the computer and end up in the page.
type Source struct {
	Root string // absolute
	Path string // from Root, with "/"
}

// OpenSource finds the root of file, or checks the one given.
func OpenSource(file, root string) (Source, error) {
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Source{}, fmt.Errorf("no existe el archivo %s", file)
	case err != nil:
		return Source{}, err
	case info.IsDir():
		return Source{}, fmt.Errorf("%s es una carpeta, no un documento", file)
	}
	real, err := realPath(file)
	if err != nil {
		return Source{}, err
	}
	if root == "" {
		root = FindRoot(real)
	} else if root, err = realPath(root); err != nil {
		return Source{}, fmt.Errorf("no se pudo usar la raíz: %w", err)
	}
	rel, ok := within(root, real)
	if !ok {
		return Source{}, fmt.Errorf("la raíz %s no contiene %s", root, file)
	}
	return Source{Root: root, Path: rel}, nil
}

// realPath is the absolute path of p with its links followed, so two paths
// of the same file can be compared.
func realPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// within returns the path of file from root, with "/", if it is inside.
func within(root, file string) (string, bool) {
	rel, err := filepath.Rel(root, file)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// FindRoot returns the nearest folder above file with a .obsidian or a .git
// in it, or the folder of the file if there is none. Those are the folders
// that references are usually written from.
func FindRoot(file string) string {
	own := filepath.Dir(file)
	for dir := own; ; dir = filepath.Dir(dir) {
		for _, mark := range []string{".obsidian", ".git"} {
			// .git is a file, not a folder, in a git worktree.
			if _, err := os.Stat(filepath.Join(dir, mark)); err == nil {
				return dir
			}
		}
		if dir == filepath.Dir(dir) {
			return own
		}
	}
}

// ReadFile reads a file given by its path from the root. os.Root refuses to
// leave the root, whether by ".." or through a symbolic link.
func (s Source) ReadFile(rel string) ([]byte, error) {
	root, err := os.OpenRoot(s.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(filepath.FromSlash(rel))
}

// errOutside says that a reference leaves the root.
var errOutside = errors.New("está fuera de la raíz del documento")

// Resolve finds the file that ref, written in the document, points to and
// returns its path from the root, with its links followed. References are written in many ways
// (escaped or not, with a "?raw=true", with "\"), so it tries them in turn.
func (s Source) Resolve(ref string) (string, error) {
	outside := false
	for _, c := range candidates(ref) {
		rel, ok := s.locate(c)
		if !ok {
			outside = true
			continue
		}
		info, err := os.Stat(filepath.Join(s.Root, filepath.FromSlash(rel)))
		if err != nil || info.IsDir() {
			continue
		}
		// The file may be a link to another place. ReadFile refuses the
		// links with an absolute path, so what counts is where it leads.
		real, err := realPath(filepath.Join(s.Root, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		if rel, ok = within(s.Root, real); !ok {
			return "", errOutside
		}
		return rel, nil
	}
	if outside {
		return "", errOutside
	}
	return "", fs.ErrNotExist
}

// Candidates returns the paths, from the root, where the file of ref may be
// or appear later. There are none for what is not a file of the document.
func (s Source) Candidates(ref string) []string {
	if ref = fromFileURL(ref); !isLocal(ref) {
		return nil
	}
	var out []string
	for _, c := range candidates(ref) {
		rel, ok := s.locate(c)
		if !ok && strings.HasPrefix(c, "/") { // locate only accepts it if it exists
			rel = strings.TrimPrefix(path.Clean(c), "/")
			ok = filepath.IsLocal(filepath.FromSlash(rel))
		}
		if ok {
			out = append(out, rel)
		}
	}
	return out
}

// candidates are the paths that ref may stand for, the most literal first.
func candidates(ref string) []string {
	if ref == "" {
		return nil
	}
	refs := []string{ref}
	if i := strings.IndexAny(ref, "?#"); i > 0 {
		refs = append(refs, ref[:i])
	}
	for _, r := range refs {
		if u, err := url.PathUnescape(r); err == nil && u != r {
			refs = append(refs, u)
		}
	}
	for _, r := range refs {
		if strings.Contains(r, `\`) {
			refs = append(refs, strings.ReplaceAll(r, `\`, "/"))
		}
	}
	return refs
}

// locate turns a reference into a path from the root; false if it leaves it.
func (s Source) locate(ref string) (string, bool) {
	if filepath.IsAbs(ref) || strings.HasPrefix(ref, "/") {
		if rel, ok := within(s.Root, filepath.Clean(ref)); ok {
			return rel, true
		}
		// "/img/x.png" starts at the root of the project, as on GitHub. If
		// there is no such file, it was a path of this computer.
		rel := strings.TrimPrefix(path.Clean(filepath.ToSlash(ref)), "/")
		_, err := os.Stat(filepath.Join(s.Root, filepath.FromSlash(rel)))
		return rel, err == nil
	}
	rel := path.Join(path.Dir(s.Path), filepath.ToSlash(ref))
	return rel, filepath.IsLocal(filepath.FromSlash(rel))
}

// Picture is an image of the document.
type Picture struct {
	Path string // from the root
	MIME string
	Data []byte
}

// Image reads the image that ref points to and tells its type. It decides
// by the content and not by the name: a "photo.png" with other things in it
// is not included. If it cannot be used, only the warning is returned.
func (s Source) Image(ref string) (Picture, *Warning) {
	var data []byte
	rel, err := s.Resolve(ref)
	if err == nil {
		data, err = s.ReadFile(rel)
	}
	switch {
	case errors.Is(err, errOutside):
		return Picture{}, &Warning{Type: "image_outside", Message: fmt.Sprintf("la imagen «%s» %v y no se incluyó; usa --root para ampliarla", ref, err)}
	case errors.Is(err, fs.ErrNotExist):
		return Picture{}, &Warning{Type: "image_missing", Message: fmt.Sprintf("no existe la imagen «%s»", ref)}
	case err != nil:
		return Picture{}, &Warning{Type: "image_missing", Message: fmt.Sprintf("no se pudo leer la imagen «%s»: %v", ref, err)}
	}
	mime := imageType(data)
	if mime == "" {
		return Picture{}, &Warning{Type: "image_invalid", Message: fmt.Sprintf("«%s» no es una imagen que un navegador pueda mostrar", ref)}
	}
	return Picture{Path: rel, MIME: mime, Data: data}, nil
}

// driveLetter matches the start of the path of a "file:///C:/x.png".
var driveLetter = regexp.MustCompile(`^/[a-zA-Z]:`)

// fromFileURL returns the path of a "file:" address of this computer, and
// any other reference as it is.
func fromFileURL(ref string) string {
	u, err := url.Parse(ref)
	if err != nil || u.Scheme != "file" || u.Path == "" || u.Host != "" && u.Host != "localhost" {
		return ref
	}
	if driveLetter.MatchString(u.Path) {
		return u.Path[1:]
	}
	return u.Path
}

// ResolveImage answers for Options.Image. Remote images stay as they are;
// for those of the document, address says where the page finds them.
func (s Source) ResolveImage(ref string, address func(Picture) string) Ref {
	ref = fromFileURL(ref)
	lower := strings.ToLower(ref)
	switch {
	case strings.HasPrefix(lower, "data:"):
		return Ref{URL: ref}
	case ref != "" && !isLocal(ref):
		if strings.HasPrefix(ref, "//") {
			ref = "https:" + ref // it would be a file in an exported page
		} else if !strings.HasPrefix(lower, "https:") && !strings.HasPrefix(lower, "http:") {
			return Ref{Warning: &Warning{
				Type:    "image_unsupported",
				Message: fmt.Sprintf("la imagen «%s» no se puede mostrar: solo valen las del documento y las de una página web", ref),
			}}
		}
		return Ref{URL: ref, Warning: &Warning{
			Type:    "image_remote",
			Message: fmt.Sprintf("la imagen «%s» está en internet: sin conexión no se verá", ref),
		}}
	}
	pic, w := s.Image(ref)
	if w != nil {
		return Ref{Warning: w}
	}
	return Ref{URL: address(pic)}
}

// imageType returns the MIME type of an image, or "" if data is not one that
// browsers show.
func imageType(data []byte) string {
	switch mime := http.DetectContentType(data); mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return mime
	}
	// These two are unknown to DetectContentType.
	if len(data) >= 12 && (string(data[4:12]) == "ftypavif" || string(data[4:12]) == "ftypavis") {
		return "image/avif"
	}
	if isSVG(data) {
		return "image/svg+xml"
	}
	return ""
}

// isSVG tells whether the first element of an XML file is <svg>.
func isSVG(data []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		switch tok := tok.(type) {
		case xml.CharData:
			// Any text file may have an <svg> somewhere.
			if len(bytes.TrimSpace(tok)) > 0 {
				return false
			}
		case xml.StartElement:
			return tok.Name.Local == "svg"
		}
	}
}
