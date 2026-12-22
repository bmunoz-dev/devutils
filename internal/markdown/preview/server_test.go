package preview

import (
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/bmunoz-dev/devutils/internal/markdown"
)

// pngData is a valid 1x1 image.
var pngData, _ = base64.StdEncoding.DecodeString(
	"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

const poll = 5 * time.Millisecond

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// start opens repo/docs/doc.md, with that content, in a new server. It
// returns the folder of the repository and the address.
func start(t *testing.T, content string, p markdown.PageOptions) (dir, address string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "fuera.md"), "SECRETO")
	write(t, filepath.Join(dir, "fuera.png"), string(pngData))
	repo := filepath.Join(dir, "repo")
	for name, c := range map[string]string{
		".git/config": "SECRETO", ".env": "SECRETO", "docs/doc.md": content, "docs/mi nota.md": "# Nota",
		"docs/año.md": "# Año", "img/x.png": string(pngData), "img/falsa.png": "SECRETO", "run.sh": "SECRETO",
	} {
		write(t, filepath.Join(repo, filepath.FromSlash(name)), c)
	}
	src, err := markdown.OpenSource(filepath.Join(repo, "docs/doc.md"), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{Poll: poll})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return repo, s.Open(src, p)
}

func get(t *testing.T, address string) (status int, body string, h http.Header) {
	t.Helper()
	resp, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data), resp.Header
}

// follow returns the absolute address of the first match of attr="…".
func follow(t *testing.T, base, page, pattern string) string {
	t.Helper()
	m := regexp.MustCompile(pattern).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no %s in the page", pattern)
	}
	b, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := b.Parse(html.UnescapeString(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return ref.String()
}

func TestServer_DocumentAndItsReferences(t *testing.T) {
	_, address := start(t, "# Hola\n\n![i](../img/x.png)\n\n[n](<mi nota.md>)\n\n[a](a%C3%B1o.md#parte)\n\n[s](../run.sh)\n\n[z](nada.md)\n\n[w](https://e.com)\n", markdown.PageOptions{})
	if !strings.HasPrefix(address, "http://127.0.0.1:") {
		t.Errorf("address = %s", address)
	}
	status, page, _ := get(t, address)
	if status != 200 || !strings.Contains(page, "Hola</h1>") {
		t.Fatalf("status %d", status)
	}
	if status, body, h := get(t, follow(t, address, page, `<img src="([^"]+)"`)); status != 200 || h.Get("Content-Type") != "image/png" || body != string(pngData) {
		t.Errorf("image: status %d, type %s", status, h.Get("Content-Type"))
	}
	for pattern, want := range map[string]string{`href="([^"]*mi%20nota[^"]*)"`: "Nota</h1>", `href="([^"]*a%C3%B1o[^"]*)"`: "Año</h1>"} {
		link := follow(t, address, page, pattern)
		if status, body, _ := get(t, link); status != 200 || !strings.Contains(body, want) {
			t.Errorf("%s: status %d", link, status)
		}
	}
	if !strings.Contains(page, `#parte"`) {
		t.Error("the link lost its section")
	}
	if strings.Contains(page, "run.sh\"") || strings.Contains(page, "nada.md\"") || !strings.Contains(page, `href="https://e.com"`) {
		t.Error("only documents and web pages should be linked")
	}
	if !strings.Contains(page, "2 avisos") || !strings.Contains(page, "«nada.md»") {
		t.Error("the page does not show its warnings")
	}
}

func TestServer_RefusesTheRest(t *testing.T) {
	repo, address := start(t, "# Hola\n", markdown.PageOptions{})
	base := strings.TrimSuffix(address, "docs/doc.md")
	paths := map[string]string{
		"wrong key":       strings.Replace(address, regexp.MustCompile(`[0-9a-f]{32}`).FindString(address), strings.Repeat("0", 32), 1),
		"no key":          regexp.MustCompile(`^http://[^/]+/`).FindString(address),
		"another root":    strings.Replace(address, "/0/", "/7/", 1),
		"negative root":   strings.Replace(address, "/0/", "/-1/", 1),
		"escape":          base + "%2e%2e/fuera.md",
		"escape, slash":   base + "..%2ffuera.md",
		"escape, middle":  base + "docs/%2e%2e/%2e%2e/fuera.png",
		"environment":     base + ".env",
		"git":             base + ".git/config",
		"script":          base + "run.sh",
		"disguised image": base + "img/falsa.png",
		"folder":          base + "docs",
		"missing":         base + "docs/nada.md",
	}
	if runtime.GOOS != "windows" {
		for name, target := range map[string]string{"docs/enlace.md": "fuera.md", "docs/enlace.png": "fuera.png"} {
			if err := os.Symlink(filepath.Join(filepath.Dir(repo), target), filepath.Join(repo, name)); err != nil {
				t.Fatal(err)
			}
			paths["link "+name] = base + name
		}
	}
	for name, p := range paths {
		if status, body, _ := get(t, p); status != 404 || strings.Contains(body, "SECRETO") {
			t.Errorf("%s: %s gave %d", name, p, status)
		}
	}

	// Another web page may point a name of its own at 127.0.0.1 and ask from
	// the browser; the Host gives it away.
	req, _ := http.NewRequest("GET", address, nil)
	req.Host = "evil.test"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("foreign Host gave %d", resp.StatusCode)
	}
	resp, err = http.Post(address, "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 405 {
		t.Errorf("POST gave %d", resp.StatusCode)
	}
}

func TestServer_Policy(t *testing.T) {
	_, address := start(t, "# Hola\n", markdown.PageOptions{})
	_, page, _ := get(t, address)
	csp := html.UnescapeString(regexp.MustCompile(`Content-Security-Policy" content="([^"]*)"`).FindStringSubmatch(page)[1])
	if !strings.Contains(csp, "connect-src 'self'") || strings.Contains(regexp.MustCompile(`script-src[^;]*`).FindString(csp), "unsafe") {
		t.Errorf("CSP = %s", csp)
	}
	if !strings.Contains(page, `<meta name="referrer" content="no-referrer">`) {
		t.Error("the key in the address would reach the sites of remote images")
	}
}

func TestServer_Part(t *testing.T) {
	_, address := start(t, "# Hola\n\n## Uno\n\n## Dos\n\n## Tres\n\n![x](no.png)\n", markdown.PageOptions{Delivery: true, Author: "Ana"})
	_, body, h := get(t, address+"?part=1")
	var part struct {
		Title, Contents, Main, Warnings string
		Diagrams                        int
	}
	if err := json.Unmarshal([]byte(body), &part); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	if !strings.HasPrefix(h.Get("Content-Type"), "application/json") || part.Title != "Hola" || !strings.Contains(part.Contents, `href="#dos"`) ||
		!strings.Contains(part.Main, "Ana") || !strings.Contains(part.Main, "Tres</h2>") || !strings.Contains(part.Warnings, "1 aviso<") {
		t.Errorf("got %+v", part)
	}
}

// Delivery belongs to the document that was opened, not to those it links.
func TestServer_DeliveryOnlyForTheOpenedDocument(t *testing.T) {
	_, address := start(t, "# Hola\n\n[n](<mi nota.md>)\n", markdown.PageOptions{Delivery: true, Author: "Ana"})
	_, page, _ := get(t, address)
	if !strings.Contains(page, `class="delivery"`) {
		t.Error("the opened document should have the header")
	}
	if _, page, _ := get(t, follow(t, address, page, `href="([^"]*nota[^"]*)"`)); strings.Contains(page, `class="delivery"`) {
		t.Error("the linked document should not")
	}
}

func TestServer_NotUTF8(t *testing.T) {
	repo, address := start(t, "\xff\xfe", markdown.PageOptions{})
	status, page, _ := get(t, address)
	if status != 200 || !strings.Contains(page, "UTF-8") {
		t.Fatalf("status %d, and the page should say why", status)
	}
	next := events(t, address, page)
	write(t, filepath.Join(repo, "docs/doc.md"), "# Arreglado")
	if e := next(); e != "change" {
		t.Errorf("event = %q", e)
	}
	if _, page, _ := get(t, address); !strings.Contains(page, "Arreglado</h1>") {
		t.Error("the page should recover")
	}
}

func TestServer_FindsNewNotes(t *testing.T) {
	repo, address := start(t, "[[nueva]]\n", markdown.PageOptions{})
	if _, page, _ := get(t, address); !strings.Contains(page, "1 aviso") {
		t.Error("the note does not exist yet")
	}
	write(t, filepath.Join(repo, "nueva.md"), "# Nueva")
	_, page, _ := get(t, address)
	if status, _, _ := get(t, follow(t, address, page, `<a href="([^"]*nueva.md)"`)); status != 200 {
		t.Errorf("status = %d", status)
	}
}
