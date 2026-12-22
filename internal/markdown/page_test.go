package markdown

import (
	"crypto/sha256"
	"encoding/base64"
	"html"
	"regexp"
	"strings"
	"testing"
	"time"
)

// page converts src and renders it with o.
func page(t *testing.T, src string, o PageOptions) string {
	t.Helper()
	out, err := RenderPage(convert(t, src), o)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestRenderPage(t *testing.T) {
	out := page(t, "---\nautor: Ana\n---\n# Informe & más\n\nHola\n", PageOptions{})
	for _, want := range []string{
		"<!DOCTYPE html>", `<html lang="es">`, `<meta charset="utf-8">`,
		`<meta name="generator" content="devutils">`, `http-equiv="Content-Security-Policy"`,
		"<title>Informe &amp; más</title>", "<p>Hola</p>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the page has no %s", want)
		}
	}
	if strings.Contains(out, "Ana") {
		t.Error("without Delivery the author must not be shown")
	}
	if out := page(t, "---\nlang: en\n---\nHi\n", PageOptions{}); !strings.Contains(out, `<html lang="en">`) {
		t.Error("the page ignores the language of the document")
	}
}

func TestRenderPage_Delivery(t *testing.T) {
	today := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	const src = "# Informe\n\nHola\n"
	for name, tc := range map[string]struct {
		src         string
		o           PageOptions
		want, avoid []string
		h1          int
	}{
		"today": {src, PageOptions{Author: "Ana"}, []string{"Ana", "22 de diciembre de 2026"}, nil, 1},
		"document data": {"---\nautor: Luis\nfecha: 2026-03-01\n---\n" + src, PageOptions{DefaultAuthor: "Ana"},
			[]string{"Luis", "1 de marzo de 2026"}, []string{"Ana", "diciembre"}, 1},
		"options win": {"---\nautor: Luis\nfecha: 2026-03-01\n---\n" + src, PageOptions{Author: "Ana", Date: "Semestre 2"},
			[]string{"Ana", "Semestre 2"}, []string{"Luis", "marzo"}, 1},
		"default author": {src, PageOptions{DefaultAuthor: "Ana"}, []string{"Ana"}, nil, 1},
		"no author":      {src, PageOptions{}, []string{"22 de diciembre"}, []string{"·"}, 1},
		// Another title: the heading of the document is still content.
		"other title": {src, PageOptions{Title: "Entrega 1"}, []string{"Entrega 1", ">Informe</h1>"}, nil, 2},
	} {
		tc.o.Delivery, tc.o.Today = true, today
		out := page(t, tc.src, tc.o)
		body := out[strings.Index(out, "<body"):]
		for _, s := range tc.want {
			if !strings.Contains(body, s) {
				t.Errorf("%s: the page has no %q", name, s)
			}
		}
		for _, s := range tc.avoid {
			if strings.Contains(body, s) {
				t.Errorf("%s: the page should not have %q", name, s)
			}
		}
		if n := strings.Count(body, "<h1"); n != tc.h1 {
			t.Errorf("%s: %d h1, want %d", name, n, tc.h1)
		}
	}
}

func TestRenderPage_Contents(t *testing.T) {
	three := page(t, "# T\n\n## Uno\n\n### Dos\n\n## Tres\n", PageOptions{})
	if !strings.Contains(three, `<a href="#dos">Dos</a>`) {
		t.Error("three headings should give a table of contents")
	}
	if strings.Contains(page(t, "# T\n\n## Uno\n\n## Dos\n", PageOptions{}), `<details class="toc"`) {
		t.Error("two headings should not give a table of contents")
	}
}

var (
	scriptTag = regexp.MustCompile(`(?s)<script>(.*?)</script>`)
	cspTag    = regexp.MustCompile(`http-equiv="Content-Security-Policy" content="([^"]*)"`)
)

// policy returns the CSP of a page and its script-src part.
func policy(t *testing.T, page string) (csp, scriptSrc string) {
	t.Helper()
	m := cspTag.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("the page has no CSP")
	}
	csp = html.UnescapeString(m[1])
	for _, d := range strings.Split(csp, ";") {
		if d = strings.TrimSpace(d); strings.HasPrefix(d, "script-src") {
			scriptSrc = d
		}
	}
	return csp, scriptSrc
}

func TestRenderPage_CSP(t *testing.T) {
	out := page(t, "# Hola\n\n```go\nx := 1\n```\n", PageOptions{})
	csp, scriptSrc := policy(t, out)
	scripts := scriptTag.FindAllStringSubmatch(out, -1)
	if len(scripts) == 0 {
		t.Fatal("the page has no script")
	}
	for _, s := range scripts {
		// A browser reads CRLF as LF before hashing: with a CR the hash
		// would not match and the script would not run.
		if strings.Contains(s[1], "\r") {
			t.Error("a script has carriage returns")
		}
		sum := sha256.Sum256([]byte(s[1]))
		if h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(scriptSrc, h) {
			t.Errorf("%s is not in %s", h, scriptSrc)
		}
	}
	if strings.Contains(scriptSrc, "unsafe") {
		t.Errorf("unsafe script policy: %s", scriptSrc)
	}
	for _, want := range []string{"default-src 'none'", "base-uri 'none'", "form-action 'none'", "img-src data: https: http:"} {
		if !strings.Contains(csp, want) {
			t.Errorf("the CSP has no %q: %s", want, csp)
		}
	}
}

// Links to the first heading must keep working when the header replaces it.
func TestRenderPage_DeliveryKeepsTheAnchor(t *testing.T) {
	out := page(t, "# Mi informe\n\n[Arriba](#mi-informe)\n", PageOptions{Delivery: true})
	if n := strings.Count(out, `id="mi-informe"`); n != 1 {
		t.Errorf("%d elements with the ID of the heading, want 1", n)
	}
}

// The page brings its own fonts: it must look the same without a connection.
func TestRenderPage_Fonts(t *testing.T) {
	out := page(t, "# Hola\n", PageOptions{})
	if n := strings.Count(out, "url(data:font/woff2;base64,d09GMg"); n != 2 {
		t.Errorf("%d embedded fonts, want regular and italic", n)
	}
	if len(out) > 200_000 {
		t.Errorf("a small page takes %d bytes", len(out))
	}
}

// A colour that only the light theme has must not reach the dark one, where
// it cannot be read.
func TestCodeCSS_ThemesDoNotMix(t *testing.T) {
	css := codeCSS()
	light, dark, ok := strings.Cut(css, "@media screen and (prefers-color-scheme: dark) {\n")
	if !ok || !strings.HasPrefix(light, "@media print, (prefers-color-scheme: light) {\n") || !strings.HasSuffix(light, "}\n}\n") && !strings.HasSuffix(light, " }\n}\n") {
		t.Errorf("the light colours apply everywhere: %.120s", css)
	}
	if !strings.Contains(light, ".nx") || !strings.Contains(dark, ".chroma") {
		t.Error("a theme is missing")
	}
}

// The document may have things with the class of our table of contents.
func TestAssets_OnlyTouchTheirOwnContents(t *testing.T) {
	for _, name := range []string{"live.js", "page.js"} {
		if strings.Contains(asset(name), `querySelector(".toc")`) {
			t.Errorf("%s takes a .toc of the document for ours", name)
		}
	}
	_, print, _ := strings.Cut(asset("style.css"), "@media print")
	if !strings.Contains(print, "body > .toc, button.copy { display: none; }") {
		t.Error("on paper, a .toc or a .copy of the document is missing")
	}
}
