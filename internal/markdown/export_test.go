package markdown

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// export exports src as repo/docs/a.md, with the image repo/img/x.png.
func export(t *testing.T, src string, o PageOptions) (string, []Warning) {
	t.Helper()
	dir := tree(t, map[string]string{
		"repo/.git/":     "",
		"repo/docs/a.md": src,
		"repo/docs/b.md": "",
		"repo/img/x.png": string(pngData),
	})
	page, err := Export(open(t, filepath.Join(dir, "repo/docs/a.md"), ""), o)
	if err != nil {
		t.Fatal(err)
	}
	return string(page.HTML), page.Warnings
}

func TestExport(t *testing.T) {
	for name, tc := range map[string]struct {
		src, want, avoid, warnings string
	}{
		"local image":     {"![Foto](../img/x.png)", `src="data:image/png;base64,iVBOR`, "../img", ""},
		"image reference": {"![Foto][f]\n\n[f]: ../img/x.png", `src="data:image/png;base64,iVBOR`, "../img", ""},
		"remote image":    {"![Foto](https://e.com/x.png)", `src="https://e.com/x.png"`, "", "image_remote"},
		"embedded image":  {"![Foto](data:image/png;base64,AAAA)", `src="data:image/png;base64,AAAA"`, "", ""},
		"missing image":   {"Antes ![Foto *bonita*](no.png)", "Antes Foto bonita", "<img", "image_missing"},
		"no alt text":     {"![](no.png)", "no.png", "<img", "image_missing"},
		"local link":      {"Ver [el *otro*](b.md#x).", "Ver el <em>otro</em>.", "b.md", "link_local"},
		"section link":    {"[Ir](#ñu)", `href="#%C3%B1u"`, "", ""},
		"web link":        {"[Ir](https://e.com)", `href="https://e.com"`, "", ""},
		"mail link":       {"[Ir](mailto:a@e.com)", `href="mailto:a@e.com"`, "", ""},
		"script link":     {"[Ir](javascript:alert(1))", "Ir", "javascript:", "link_unsafe"},
		"image in a link": {"[![Foto](../img/x.png)](b.md)", `src="data:image/png`, "b.md", "link_local"},
	} {
		page, ws := export(t, "Uno\n\n"+tc.src+"\n", PageOptions{})
		body := page[strings.Index(page, "<body"):]
		if !strings.Contains(body, tc.want) {
			t.Errorf("%s: the page has no %q", name, tc.want)
		}
		if tc.avoid != "" && strings.Contains(body, tc.avoid) {
			t.Errorf("%s: the page should not have %q", name, tc.avoid)
		}
		if got := warningTypes(ws); got != tc.warnings {
			t.Errorf("%s: warnings %q, want %q", name, got, tc.warnings)
		}
		for _, w := range ws {
			if w.Line != 3 {
				t.Errorf("%s: warning on line %d, want 3", name, w.Line)
			}
		}
	}
}

func TestExport_WarnsWithoutAuthor(t *testing.T) {
	if _, ws := export(t, "# A\n", PageOptions{Delivery: true}); warningTypes(ws) != "author_missing" || !strings.Contains(ws[0].Message, "markdown.author") {
		t.Errorf("got %+v", ws)
	}
	if _, ws := export(t, "# A\n", PageOptions{Delivery: true, DefaultAuthor: "Ana"}); len(ws) > 0 {
		t.Errorf("got %+v", ws)
	}
}

func TestDefaultOutput(t *testing.T) {
	for in, want := range map[string]string{
		"a.md": "a.html", "docs/v1.2.md": "docs/v1.2.html", "LEEME": "LEEME.html", "a.markdown": "a.html",
	} {
		if got := DefaultOutput(in); got != want {
			t.Errorf("DefaultOutput(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsOurs(t *testing.T) {
	page, _ := export(t, "# A\n", PageOptions{})
	dir := tree(t, map[string]string{
		"nuestra.html": page,
		"ajena.html":   "<!DOCTYPE html><p>devutils</p>",
		"vacia.html":   "",
	})
	for name, want := range map[string]bool{"nuestra.html": true, "ajena.html": false, "vacia.html": false} {
		if got, err := IsOurs(filepath.Join(dir, name)); got != want || err != nil {
			t.Errorf("IsOurs(%s) = %v, %v", name, got, err)
		}
	}
}

func TestWriteFile(t *testing.T) {
	dir := tree(t, map[string]string{"a.html": "viejo"})
	path := filepath.Join(dir, "a.html")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, filepath.Join(dir, "b.html")} {
		if err := WriteFile(p, []byte("nuevo")); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(p); string(data) != "nuevo" {
			t.Errorf("%s = %q", p, data)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("temporary files were left behind: %v", entries)
	}
	if runtime.GOOS == "windows" {
		return // it has no such permissions
	}
	for p, want := range map[string]os.FileMode{path: 0o600, filepath.Join(dir, "b.html"): 0o644} {
		if info, _ := os.Stat(p); info.Mode().Perm() != want {
			t.Errorf("%s has permissions %v, want %v", p, info.Mode().Perm(), want)
		}
	}
	if err := WriteFile(filepath.Join(dir, "no/existe/a.html"), nil); err == nil {
		t.Error("a missing folder should fail")
	}
}

// What belongs to the live view must not be in a page that is sent.
func TestExport_NothingFromTheLiveView(t *testing.T) {
	page, _ := export(t, "# A\n\n![x](no.png)\n", PageOptions{})
	for _, s := range []string{"EventSource", "data-events", `id="live"`, "connect-src", "1 aviso"} {
		if strings.Contains(page, s) {
			t.Errorf("the exported page has %q", s)
		}
	}
}

// The page goes where the link leads, and the link stays.
func TestWriteFile_Link(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need special permissions")
	}
	dir := tree(t, map[string]string{"real/x.html": "viejo"})
	link, real := filepath.Join(dir, "x.html"), filepath.Join(dir, "real/x.html")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(link, []byte("nuevo")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(real); string(data) != "nuevo" {
		t.Errorf("the page has %q", data)
	}
	if target, err := os.Readlink(link); err != nil || target != real {
		t.Errorf("the link: %q, %v", target, err)
	}
}
