package markdown

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// update regenerates the golden files: go test ./internal/markdown -update
var update = flag.Bool("update", false, "rewrite golden files")

// convert converts src and fails the test on error.
func convert(t *testing.T, src string) Document {
	t.Helper()
	d, err := Convert([]byte(src), Options{Name: "prueba.md"})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// warningTypes lists the types of the warnings, in order.
func warningTypes(ws []Warning) string {
	var out []string
	for _, w := range ws {
		out = append(out, w.Type)
	}
	return strings.Join(out, " ")
}

func TestConvert_Golden(t *testing.T) {
	files, err := filepath.Glob("testdata/*.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("no test documents: %v", err)
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".md"), func(t *testing.T) {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			got := convert(t, string(src)).Body
			golden := strings.TrimSuffix(file, ".md") + ".golden"
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("missing golden (run with -update): %v", err)
			}
			// Git on Windows may check the file out with CRLF.
			if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
				t.Errorf("--- got ---\n%s\n--- want ---\n%s", got, want)
			}
		})
	}
}

func TestConvert_HeadingIDs(t *testing.T) {
	d := convert(t, "# Guía\n\n## Instalación\n\n## Notas\n\n### Notas\n\n## ¿Qué es C++?\n\n## Usa `make` y [Go](https://go.dev)\n\n#### Detalle\n")
	want := []Heading{
		{2, "instalación", "Instalación"},
		{2, "notas", "Notas"},
		{3, "notas-1", "Notas"},
		{2, "qué-es-c", "¿Qué es C++?"},
		{2, "usa-make-y-go", "Usa make y Go"},
	}
	if len(d.Headings) != len(want) {
		t.Fatalf("got %+v, want %+v", d.Headings, want)
	}
	for i, h := range d.Headings {
		if h != want[i] {
			t.Errorf("heading %d: got %+v, want %+v", i, h, want[i])
		}
		if !strings.Contains(d.Body, `id="`+want[i].ID+`"`) {
			t.Errorf("the body has no id %q:\n%s", want[i].ID, d.Body)
		}
	}
}

func TestConvert_WindowsFile(t *testing.T) {
	src := "\ufeff---\nautor: Ana Díaz\n---\n# Informe\n\n```sh\nls\n```\n"
	d := convert(t, strings.ReplaceAll(src, "\n", "\r\n"))
	if d.Meta.Author != "Ana Díaz" || d.Meta.Title != "Informe" {
		t.Errorf("got %+v", d.Meta)
	}
	if strings.Contains(d.Body, "\r") || strings.Contains(d.Body, "autor") {
		t.Errorf("the body keeps traces of the front matter or of CRLF:\n%q", d.Body)
	}
}

func TestConvert_NotUTF8(t *testing.T) {
	_, err := Convert([]byte{0xff, 0xfe, 'a'}, Options{Name: "viejo.md"})
	if err == nil || !strings.Contains(err.Error(), "UTF-8") || !strings.Contains(err.Error(), "viejo.md") {
		t.Errorf("got %v", err)
	}
}

func TestConvert_Meta(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want Meta
	}{
		"english":    {"---\ntitle: T\nauthor: A\ndate: \"2026-12-01\"\nlang: en\n---\n# H\n", Meta{"T", "A", "2026-12-01", "en"}},
		"spanish":    {"---\ntítulo: T\nautor: A\nfecha: 2026-12-01\n---\n# H\n", Meta{"T", "A", "2026-12-01", ""}},
		"several":    {"---\nauthor: [Ana, Luis]\n---\n# H\n", Meta{"H", "Ana, Luis", "", ""}},
		"first h1":   {"intro\n\n# Uno *dos*\n\n# Tres\n", Meta{"Uno dos", "", "", ""}},
		"file name":  {"solo texto\n", Meta{"prueba", "", "", ""}},
		"as written": {"---\ntitle: 1.10\nauthor: 007\ndate: 2026-12-01T10:00:00Z\n---\n", Meta{"1.10", "007", "2026-12-01", ""}},
		"version":    {"---\ntitle: 2.0\nauthor: ~\ndate:\n---\n", Meta{"2.0", "", "", ""}},
		"person":     {"---\ntitle: T\nauthor: {name: Ana, email: a@e.com}\n---\n", Meta{"T", "Ana", "", ""}},
		"people": {"---\ntitle: T\nautores:\n  - nombre: Ana\n  - &l {name: {given: Luis, family: Paz}}\n  - Eva\n  - *l\n---\n",
			Meta{"T", "Ana, Luis Paz, Eva, Luis Paz", "", ""}},
		"empty block": {"---\n---\n# H\n", Meta{"H", "", "", ""}},
	} {
		if got := convert(t, tc.src); got.Meta != tc.want || len(got.Warnings) > 0 {
			t.Errorf("%s: got %+v %v, want %+v", name, got.Meta, got.Warnings, tc.want)
		}
	}
}

func TestConvert_InvalidFrontMatter(t *testing.T) {
	d := convert(t, "---\nautor: [sin cerrar\n---\n# Título\n")
	if warningTypes(d.Warnings) != "frontmatter" || d.Warnings[0].Line != 1 {
		t.Errorf("warnings: %+v", d.Warnings)
	}
	if d.Meta.Title != "Título" || strings.Contains(d.Body, "sin cerrar") {
		t.Errorf("got %+v\n%s", d.Meta, d.Body)
	}
}

// A document may begin with a horizontal rule. Taking it for front matter
// would make its text disappear.
func TestConvert_RuleAtTheTop(t *testing.T) {
	for _, src := range []string{
		"---\n\nPrimer texto\n\n---\n\nSegundo texto\n",
		"---\nPrimer texto\n---\nSegundo texto\n",
		"---\nPrimer texto\n\nSegundo texto\n",
	} {
		d := convert(t, src)
		if !strings.Contains(d.Body, "Primer texto") || !strings.Contains(d.Body, "Segundo texto") || len(d.Warnings) > 0 {
			t.Errorf("%q: got %v\n%s", src, d.Warnings, d.Body)
		}
	}
}

// If the author cannot be read, somebody else would sign the delivery.
func TestConvert_UnreadableAuthor(t *testing.T) {
	for _, src := range []string{"---\nauthor: {orcid: 1}\n---\n# H\n", "---\nauthor: [Ana, {orcid: 1}]\n---\n# H\n"} {
		if d := convert(t, src); warningTypes(d.Warnings) != "frontmatter" || !strings.Contains(d.Warnings[0].Message, "author") || d.Warnings[0].Line != 2 {
			t.Errorf("%q: %+v", src, d.Warnings)
		}
	}
}
