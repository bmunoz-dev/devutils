package markdown

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// pngData is a valid 1x1 image.
var pngData, _ = base64.StdEncoding.DecodeString(
	"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

// tree writes files (path -> content) in a new folder and returns it. A path
// ending in "/" is an empty folder.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	// The real path: on macOS and Windows the temporary folder may be a link.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			err = os.MkdirAll(path, 0o755)
		} else if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, []byte(content), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// open is OpenSource for a file that must open.
func open(t *testing.T, file, root string) Source {
	t.Helper()
	s, err := OpenSource(file, root)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFindRoot(t *testing.T) {
	dir := tree(t, map[string]string{
		"repo/.git/":               "",
		"repo/docs/a.md":           "",
		"repo/notas/.obsidian/":    "",
		"repo/notas/sub/deep/b.md": "",
		"worktree/.git":            "gitdir: elsewhere",
		"worktree/docs/c.md":       "",
		"suelta/d.md":              "",
	})
	for file, want := range map[string]string{
		"repo/docs/a.md":           "repo",
		"repo/notas/sub/deep/b.md": "repo/notas",
		"worktree/docs/c.md":       "worktree", // .git is a file in a worktree
		"suelta/d.md":              "suelta",
	} {
		if got := FindRoot(filepath.Join(dir, file)); got != filepath.Join(dir, want) {
			t.Errorf("FindRoot(%s) = %s, want %s", file, got, want)
		}
	}
}

func TestOpenSource(t *testing.T) {
	dir := tree(t, map[string]string{"repo/.git/": "", "repo/docs/a.md": "hola", "otra/": ""})
	file := filepath.Join(dir, "repo/docs/a.md")
	s := open(t, file, "")
	if s.Root != filepath.Join(dir, "repo") || s.Path != "docs/a.md" {
		t.Errorf("got %+v", s)
	}
	if data, err := s.ReadFile(s.Path); err != nil || string(data) != "hola" {
		t.Errorf("ReadFile = %q, %v", data, err)
	}
	if s := open(t, file, dir); s.Path != "repo/docs/a.md" {
		t.Errorf("with a wider root: %+v", s)
	}
	if _, err := OpenSource(file, filepath.Join(dir, "otra")); err == nil {
		t.Error("a root that does not contain the file should fail")
	}
	if _, err := OpenSource(filepath.Join(dir, "nada.md"), ""); err == nil || !strings.Contains(err.Error(), "no existe") {
		t.Errorf("missing file: %v", err)
	}
	if _, err := OpenSource(filepath.Join(dir, "repo"), ""); err == nil || !strings.Contains(err.Error(), "carpeta") {
		t.Errorf("a folder: %v", err)
	}
}

func TestSource_Image(t *testing.T) {
	dir := tree(t, map[string]string{
		"fuera.png":              string(pngData),
		"repo/.git/":             "",
		"repo/logo.png":          string(pngData),
		"repo/docs/a.md":         "",
		"repo/docs/mi foto.png":  string(pngData),
		"repo/docs/año#1.png":    string(pngData),
		"repo/docs/dibujo.svg":   "<?xml version=\"1.0\"?>\n<!-- hola -->\n<svg xmlns=\"http://www.w3.org/2000/svg\"/>",
		"repo/docs/falsa.png":    "contraseña secreta",
		"repo/docs/pagina.svg":   "<html></html>",
		"repo/docs/foto.avif":    "\x00\x00\x00\x20ftypavif\x00\x00\x00\x00",
		"repo/docs/carpeta.png/": "",
	})
	if runtime.GOOS != "windows" { // there, links need special permissions
		if err := os.Symlink(filepath.Join(dir, "fuera.png"), filepath.Join(dir, "repo/docs/enlace.png")); err != nil {
			t.Fatal(err)
		}
	}
	s := open(t, filepath.Join(dir, "repo/docs/a.md"), "")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(s.Root, "logo.png"), filepath.Join(dir, "repo/docs/dentro.png")); err != nil {
			t.Fatal(err)
		}
		if pic, w := s.Image("dentro.png"); w != nil || pic.Path != "logo.png" {
			t.Errorf("an absolute link inside the root: %+v, %+v", pic.Path, w)
		}
	}
	for ref, want := range map[string]string{ // MIME type or warning type
		"mi foto.png":                       "image/png",
		"mi%20foto.png":                     "image/png",
		"./mi%20foto.png?raw=true":          "image/png",
		"a%C3%B1o%231.png":                  "image/png",
		"../logo.png":                       "image/png",
		`..\logo.png`:                       "image/png", // written on Windows
		"/logo.png":                         "image/png", // from the root, as on GitHub
		filepath.Join(dir, "repo/logo.png"): "image/png",
		"dibujo.svg":                        "image/svg+xml",
		"foto.avif":                         "image/avif",
		"falsa.png":                         "image_invalid",
		"pagina.svg":                        "image_invalid",
		"carpeta.png":                       "image_missing",
		"nada.png":                          "image_missing",
		"":                                  "image_missing",
		"../../fuera.png":                   "image_outside",
		"%2e%2e/%2e%2e/fuera.png":           "image_outside",
		filepath.Join(dir, "fuera.png"):     "image_outside",
		"enlace.png":                        "image_outside",
	} {
		if ref == "enlace.png" && runtime.GOOS == "windows" {
			continue
		}
		pic, w := s.Image(ref)
		got := pic.MIME
		if w != nil {
			got = w.Type
			if pic.Data != nil {
				t.Errorf("%s: data with a warning", ref)
			}
			if w.Type == "image_outside" && !strings.Contains(w.Message, "--root") {
				t.Errorf("%s: the message does not mention --root: %s", ref, w.Message)
			}
		}
		if got != want {
			t.Errorf("Image(%q) = %s, want %s", ref, got, want)
		}
	}
}

// "file:" is a file of this computer; any other scheme but the web's is
// something that the page cannot show.
func TestSource_ImageSchemes(t *testing.T) {
	dir := tree(t, map[string]string{"repo/.git/": "", "repo/a.md": "", "repo/mi foto.png": string(pngData), "fuera.png": string(pngData)})
	s := open(t, filepath.Join(dir, "repo/a.md"), "")
	file := func(p string) string {
		p = filepath.ToSlash(p)
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		return "file://" + strings.ReplaceAll(p, " ", "%20")
	}
	for ref, want := range map[string]string{ // address and warning
		file(filepath.Join(s.Root, "mi foto.png")):                                       "mi foto.png ",
		"FILE://localhost" + file(filepath.Join(s.Root, "mi foto.png"))[len("file://"):]: "mi foto.png ",
		file(filepath.Join(filepath.Dir(s.Root), "fuera.png")):                           " image_outside",
		file(filepath.Join(s.Root, "no.png")):                                            " image_missing",
		"ftp://e.com/x.png":                                                              " image_unsupported",
		"HTTPS://e.com/x.png":                                                            "HTTPS://e.com/x.png image_remote",
		"//e.com/x.png":                                                                  "https://e.com/x.png image_remote",
		"data:image/png;base64,":                                                         "data:image/png;base64, ",
	} {
		r := s.ResolveImage(ref, func(p Picture) string { return p.Path })
		got := r.URL + " "
		if r.Warning != nil {
			got += r.Warning.Type
		}
		if got != want {
			t.Errorf("%s: %q, want %q", ref, got, want)
		}
	}
}
