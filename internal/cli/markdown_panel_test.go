package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

func TestMarkdown_HelpWithoutTerminal(t *testing.T) {
	h := newHarness(t)
	if err := h.run("markdown"); err != nil || !strings.Contains(h.out.String(), "html") || !strings.Contains(h.out.String(), "view") {
		t.Errorf("err = %v, out:\n%s", err, h.out)
	}
}

func TestMarkdown_BadFolder(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# A"})
	for name, args := range map[string][]string{
		"typo": {"htlm"}, "a file": {filepath.Join(dir, "a.md")}, "two folders": {dir, dir},
	} {
		h := newHarness(t)
		h.deps.IsTTY = func() bool { return true }
		if err := h.run(append([]string{"markdown"}, args...)...); exitcode.Code(err) != 2 {
			t.Errorf("%s: code %d (%v), want 2", name, exitcode.Code(err), err)
		}
	}
}

// With a terminal, html and view would open the finder, but not for scripts.
func TestMarkdown_JSONNeverOpensTheFinder(t *testing.T) {
	for _, name := range []string{"mhtml", "mview"} {
		h := newHarness(t)
		h.deps.IsTTY = func() bool { return true }
		if err := h.run(name, "--json"); exitcode.Code(err) != 2 {
			t.Errorf("%s: code %d (%v), want 2", name, exitcode.Code(err), err)
		}
	}
}

func TestMarkdownActions_Export(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# Hola\n\n![x](no.png)\n", "a.html": "mío"})
	h := newHarness(t)
	a := newMarkdownActions(h.deps, testConfig("Ana"))
	defer a.close()
	doc, out := filepath.Join(dir, "a.md"), filepath.Join(dir, "a.html")

	r, err := a.export(doc, true, false)
	if err != nil || !r.NeedsConfirm || r.Output != out || readFile(t, out) != "mío" {
		t.Fatalf("got %+v, %v; the file of the user must stay", r, err)
	}
	r, err = a.export(doc, true, true)
	if err != nil || r.NeedsConfirm || len(r.Warnings) != 1 || !strings.Contains(readFile(t, out), "Ana") {
		t.Errorf("got %+v, %v", r, err)
	}
	if r, err = a.export(doc, false, false); err != nil || r.NeedsConfirm || strings.Contains(readFile(t, out), "Ana") {
		t.Errorf("our own page is replaced without asking: %+v, %v", r, err)
	}
	if _, err := a.export(filepath.Join(dir, "no.md"), false, false); err == nil {
		t.Error("a missing document should fail")
	}
}

func TestMarkdownActions_View(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# A", "b.md": "# B"})
	h := newHarness(t)
	var opened []string
	h.deps.OpenBrowser = func(target string) error { opened = append(opened, target); return nil }
	a := newMarkdownActions(h.deps, testConfig(""))
	first, err := a.view(filepath.Join(dir, "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.view(filepath.Join(dir, "b.md"))
	if err != nil || !slices.Equal(opened, []string{first, second}) {
		t.Fatalf("opened %v, %v", opened, err)
	}
	for _, address := range []string{first, second} { // both at once
		resp, err := http.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("%s: %d", address, resp.StatusCode)
		}
	}
	h.deps.OpenBrowser = nil
	b := newMarkdownActions(h.deps, testConfig(""))
	defer b.close()
	if address, err := b.view(filepath.Join(dir, "a.md")); address == "" || err == nil {
		t.Errorf("without a browser the address is still useful: %q, %v", address, err)
	}
	a.close()
	if _, err := http.Get(first); err == nil {
		t.Error("the server is still there")
	}
	// A slow key press may arrive when the screen has already closed.
	if _, err := a.view(filepath.Join(dir, "a.md")); err == nil {
		t.Error("no server should start after closing")
	}
}

// A link named like the page may lead to the document itself.
func TestMarkdownActions_ExportNeverReplacesTheDocument(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need special permissions")
	}
	dir := mdFolder(t, map[string]string{"a.md": "# Hola\n"})
	doc := filepath.Join(dir, "a.md")
	if err := os.Symlink(doc, filepath.Join(dir, "a.html")); err != nil {
		t.Fatal(err)
	}
	a := newMarkdownActions(newHarness(t).deps, testConfig(""))
	defer a.close()
	if _, err := a.export(doc, false, true); err == nil || readFile(t, doc) != "# Hola\n" {
		t.Errorf("err = %v, the document has %q", err, readFile(t, doc))
	}
}

// Bash takes the first suggestion as the folder to look in when it is told
// to complete folders, and here the first ones are the subcommands.
func TestMarkdown_CompletesFolders(t *testing.T) {
	dir := mdFolder(t, map[string]string{"hola.txt": ""})
	for _, name := range []string{"docs", "hojas", ".oculta"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	sep := string(filepath.Separator)
	for word, want := range map[string]string{
		"":              "html view docs" + sep + " hojas" + sep + " :2",
		"h":             "html hojas" + sep + " :2",
		".o":            ".oculta" + sep + " :2",
		dir + sep + "d": filepath.Join(dir, "docs") + sep + " :2",
		"no/x":          ":2",
	} {
		if got := complete(t, newHarness(t), "markdown", word); got != want {
			t.Errorf("%q = %q, want %q", word, got, want)
		}
	}
	if got := complete(t, newHarness(t), "markdown", "docs", ""); got != ":4" {
		t.Errorf("a second folder = %q", got)
	}
}
