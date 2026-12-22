package markdown

import (
	"path/filepath"
	"strings"
	"testing"
)

func vault(t *testing.T, src string) Source {
	t.Helper()
	dir := tree(t, map[string]string{
		"v/.obsidian/":           "",
		"v/diario/hoy.md":        src,
		"v/Nota.md":              "",
		"v/otra/muy/Nota.md":     "",
		"v/otra/Ideas año 1.md":  "",
		"v/adjuntos/mi foto.png": string(pngData),
		"v/node_modules/Dep.md":  "",
	})
	return open(t, filepath.Join(dir, "v/diario/hoy.md"), "")
}

func TestWikiIndex(t *testing.T) {
	find := NewWikiIndex(vault(t, ""))
	for name, want := range map[string]string{
		"Nota":         "Nota.md", // the shortest path wins
		"nota":         "Nota.md",
		"Nota.md":      "Nota.md",
		"muy/Nota":     "otra/muy/Nota.md",
		"ideas año 1":  "otra/Ideas año 1.md",
		"mi foto.png":  "adjuntos/mi foto.png",
		"mi foto":      "", // only notes may go without their extension
		"Dep":          "",
		"no existe":    "",
		"../v/Nota.md": "",
	} {
		if got, ok := find(name); got != want || ok != (want != "") {
			t.Errorf("find(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
}

func TestWikilinks(t *testing.T) {
	const src = "# Hoy\n\n[[nota]] y [[nota|ver esto]]\n\n[[nota#Un título]] y [[#Más cosas]]\n\n![[mi foto.png]]\n\n![[mi foto.png|120]]\n\n" +
		"[[no existe]]\n\n![[nota]]\n\n![[nada.png]]\n\n| a |\n|---|\n| [[nota\\|celda]] |\n\n`[[código]]` y [[ -f x ]]\n"
	s := vault(t, src)
	d, err := Convert([]byte(src), Options{
		Name: "hoy.md", Wiki: NewWikiIndex(s),
		Link:  func(ref string) Ref { return Ref{URL: "L:" + ref} },
		Image: func(ref string) Ref { return Ref{URL: "I:" + ref} },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<a href="L:/Nota.md">nota</a>`, `<a href="L:/Nota.md">ver esto</a>`, `<a href="L:/Nota.md#un-t%C3%ADtulo">nota &gt; Un título</a>`,
		`<a href="#m%C3%A1s-cosas">Más cosas</a>`, `<img src="I:/adjuntos/mi%20foto.png" alt="mi foto.png">`, `width="120"`,
		"<p>no existe</p>", "<p>nota</p>", "<p>nada.png</p>", `>celda</a>`, "<code>[[código]]</code>", "[[ -f x ]]",
	} {
		if !strings.Contains(d.Body, want) {
			t.Errorf("no %s in\n%s", want, d.Body)
		}
	}
	if got := warningTypes(d.Warnings); got != "link_missing embed_note image_missing" {
		t.Errorf("warnings: %+v", d.Warnings)
	}
}

func TestExport_Wikilinks(t *testing.T) {
	page, err := Export(vault(t, "![[mi foto.png]] y [[Nota]]\n"), PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page.HTML), "data:image/png;base64,") || warningTypes(page.Warnings) != "link_local" {
		t.Errorf("warnings: %+v", page.Warnings)
	}
}

// Folders such as build are not searched, but a full path is not a search.
func TestWikiIndex_SkippedFolders(t *testing.T) {
	dir := tree(t, map[string]string{
		".git/": "", "a.md": "", "build/y.png": string(pngData), "build/guia.md": "", "build/b.md": "", ".notas/n.md": "", "docs/build/z.md": "",
	})
	fromRoot, fromBuild := NewWikiIndex(open(t, filepath.Join(dir, "a.md"), "")), NewWikiIndex(open(t, filepath.Join(dir, "build/b.md"), ""))
	for name, want := range map[string]string{
		"build/y.png": "build/y.png", "build/guia": "build/guia.md", "build/guia.md": "build/guia.md", ".notas/n": ".notas/n.md", "guia": "", "y.png": "", "../a": "",
	} {
		if got, ok := fromRoot(name); got != want || ok != (want != "") {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{"guia": "build/guia.md", "../a": "a.md", "./guia": "build/guia.md"} {
		if got, _ := fromBuild(name); got != want {
			t.Errorf("%s, from build/b.md = %q, want %q", name, got, want)
		}
	}
}
