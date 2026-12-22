package cli

import (
	"net/http"
	"path/filepath"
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
