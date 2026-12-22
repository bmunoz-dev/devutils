package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/config"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// mdFolder writes files (name -> content) in a new folder and returns it.
func mdFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func testConfig(author string) config.Config {
	cfg := config.Default()
	cfg.Markdown.Author = author
	return cfg
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestMarkdownHTML_WritesBesideTheDocument(t *testing.T) {
	for _, cmd := range [][]string{{"markdown", "html"}, {"md", "html"}, {"mhtml"}} {
		dir := mdFolder(t, map[string]string{"a.md": "# Hola\n\n![x](no.png)\n"})
		h := newHarness(t)
		if err := h.run(append(cmd, filepath.Join(dir, "a.md"))...); err != nil {
			t.Fatalf("%v: %v", cmd, err)
		}
		out := filepath.Join(dir, "a.html")
		if h.out.String() != out+"\n" {
			t.Errorf("%v: stdout = %q, want the path", cmd, h.out)
		}
		if !strings.Contains(h.errBuf.String(), "línea 3") || !strings.Contains(h.errBuf.String(), "no.png") {
			t.Errorf("%v: stderr = %q, want the warning", cmd, h.errBuf)
		}
		if !strings.Contains(readFile(t, out), "Hola</h1>") {
			t.Errorf("%v: the page has no title", cmd)
		}
	}
}

func TestMarkdownHTML_UsageErrors(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# A", "b.md": "# B", "a.markdown": "# A2"})
	a, b := filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md")
	for name, args := range map[string][]string{
		"no file":              {},
		"two files and -o":     {a, b, "-o", filepath.Join(dir, "x.html")},
		"json to stdout":       {a, "--json", "-o", "-"},
		"open stdout":          {a, "--open", "-o", "-"},
		"output is the source": {a, "-o", a, "--yes"},
		"same output twice":    {a, filepath.Join(dir, "a.markdown")},
	} {
		h := newHarness(t)
		if err := h.run(append([]string{"mhtml"}, args...)...); exitcode.Code(err) != 2 {
			t.Errorf("%s: code %d (%v), want 2", name, exitcode.Code(err), err)
		}
	}
	if readFile(t, a) != "# A" || exists(filepath.Join(dir, "a.html")) {
		t.Error("a usage error must not write anything")
	}
}

func TestMarkdownHTML_Overwrite(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# Uno", "b.md": "# B"})
	a, out := filepath.Join(dir, "a.md"), filepath.Join(dir, "a.html")
	if err := newHarness(t).run("mhtml", a); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, []byte("# Dos"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := newHarness(t).run("mhtml", a); err != nil || !strings.Contains(readFile(t, out), "Dos") {
		t.Errorf("our own page should be replaced without asking: %v", err)
	}

	if err := os.WriteFile(out, []byte("ajeno"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Nothing is written until every target is known to be fine: b.md comes
	// first and is not exported either.
	if err := newHarness(t).run("mhtml", filepath.Join(dir, "b.md"), a); exitcode.Code(err) != 2 {
		t.Errorf("code %d (%v), want 2", exitcode.Code(err), err)
	}
	if readFile(t, out) != "ajeno" || exists(filepath.Join(dir, "b.html")) {
		t.Error("a file was written without permission")
	}
	if err := newHarness(t).run("mhtml", a, "--yes"); err != nil || !strings.Contains(readFile(t, out), "Dos") {
		t.Errorf("--yes should replace it: %v", err)
	}
}

func TestMarkdownHTML_KeepsGoingAfterAFailure(t *testing.T) {
	dir := mdFolder(t, map[string]string{"b.md": "# B"})
	h := newHarness(t)
	err := h.run("mhtml", filepath.Join(dir, "no.md"), filepath.Join(dir, "b.md"))
	if exitcode.Code(err) != 1 || !strings.Contains(h.errBuf.String(), "no.md") {
		t.Errorf("code %d (%v), stderr %q", exitcode.Code(err), err, h.errBuf)
	}
	if !exists(filepath.Join(dir, "b.html")) {
		t.Error("the other file should be exported")
	}
}

func TestMarkdownHTML_JSON(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# A\n\n[b](b.md)\n", "b.md": "# B"})
	h := newHarness(t)
	err := h.run("mhtml", "--json", filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md"), filepath.Join(dir, "no.md"))
	if exitcode.Code(err) != 1 {
		t.Errorf("code %d (%v), want 1", exitcode.Code(err), err)
	}
	var got []struct{ Bytes int }
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || len(got) != 3 || got[0].Bytes == 0 || got[2].Bytes != 0 {
		t.Fatalf("%v: %s", err, h.out)
	}
	// The size and the folder change; the rest is the contract.
	out := strings.ReplaceAll(h.out.String(), filepath.ToSlash(dir), "DIR")
	for _, g := range got[:2] {
		b, _ := json.Marshal(g.Bytes)
		out = strings.Replace(out, `"bytes":`+string(b), `"bytes":N`, 1)
	}
	assertGolden(t, "markdown_html", out)
}

func TestMarkdownHTML_Output(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# A"})
	a := filepath.Join(dir, "a.md")
	h := newHarness(t)
	if err := h.run("mhtml", a, "-o", "-"); err != nil || !strings.HasPrefix(h.out.String(), "<!DOCTYPE html>") {
		t.Errorf("%v: stdout = %.40q", err, h.out)
	}
	other := filepath.Join(dir, "otro.html")
	if err := newHarness(t).run("mhtml", a, "-o", other); err != nil || !exists(other) {
		t.Errorf("%v: %s was not written", err, other)
	}
	sub := filepath.Join(dir, "salida")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := newHarness(t).run("mhtml", a, "-o", sub); err != nil || !exists(filepath.Join(sub, "a.html")) {
		t.Errorf("%v: a folder as output should get a.html", err)
	}
	if exists(filepath.Join(dir, "a.html")) {
		t.Error("with -o nothing goes beside the document")
	}
}

func TestMarkdownHTML_Delivery(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# A", "config.toml": "[markdown]\nauthor = \"Ana Config\"\n"})
	a, out := filepath.Join(dir, "a.md"), filepath.Join(dir, "a.html")
	for _, tc := range []struct {
		config      bool
		args        []string
		want, avoid string
		warns       bool
	}{
		{true, nil, "", "Ana Config", false},
		{true, []string{"--entrega"}, "Ana Config", "", false},
		{true, []string{"--entrega", "--author", "Luis"}, "Luis", "Ana Config", false},
		{true, []string{"--author", "Luis"}, "Luis", "Ana Config", false},
		{true, []string{"--date", "2026-01-02"}, "2 de enero de 2026", "", false},
		{true, []string{"--title", "Otro"}, "<title>Otro</title>", "Ana Config", false},
		{false, []string{"--entrega"}, `class="delivery"`, "", true},
	} {
		h := newHarness(t)
		if tc.config {
			h.deps.ConfigPath = filepath.Join(dir, "config.toml")
		}
		if err := h.run(append([]string{"mhtml", a}, tc.args...)...); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		page := readFile(t, out)
		if !strings.Contains(page, tc.want) || (tc.avoid != "" && strings.Contains(page, tc.avoid)) {
			t.Errorf("%v: want %q and not %q", tc.args, tc.want, tc.avoid)
		}
		if got := strings.Contains(h.errBuf.String(), "markdown.author"); got != tc.warns {
			t.Errorf("%v: stderr = %q", tc.args, h.errBuf)
		}
	}
}

func TestMarkdownHTML_Open(t *testing.T) {
	dir := mdFolder(t, map[string]string{"mi nota.md": "# A"})
	h := newHarness(t)
	var opened string
	h.deps.OpenBrowser = func(target string) error { opened = target; return nil }
	if err := h.run("mhtml", "--open", filepath.Join(dir, "mi nota.md")); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(opened, "file:///") || !strings.HasSuffix(opened, "/mi%20nota.html") {
		t.Errorf("opened %q", opened)
	}
	h = newHarness(t)
	h.deps.OpenBrowser = func(string) error { return errors.New("sin navegador") }
	if err := h.run("mhtml", "--open", filepath.Join(dir, "mi nota.md")); err != nil {
		t.Errorf("the page was written, so this is not a failure: %v", err)
	}
	if !strings.Contains(h.errBuf.String(), "sin navegador") {
		t.Errorf("stderr = %q", h.errBuf)
	}
}

// A document full of local links would bury the path under its warnings.
func TestMarkdownHTML_ManyWarnings(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": strings.Repeat("[b](b.md)\n\n", 30)})
	h := newHarness(t)
	if err := h.run("mhtml", filepath.Join(dir, "a.md")); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(h.errBuf.String(), "\n"); n > 7 || !strings.Contains(h.errBuf.String(), "25 más") {
		t.Errorf("%d lines:\n%s", n, h.errBuf)
	}
	h = newHarness(t)
	if err := h.run("mhtml", "-q", filepath.Join(dir, "a.md")); err != nil || h.errBuf.Len() > 0 {
		t.Errorf("--quiet: %v, stderr = %q", err, h.errBuf)
	}
}

func TestMarkdown_Shortcuts(t *testing.T) {
	shortcuts := map[string]string{"mhtml": "html", "mview": "view"}
	root := NewRootCmd(newHarness(t).deps)
	md := child(t, root, "markdown")
	for short, full := range shortcuts {
		s, f := child(t, root, short), child(t, md, full)
		if got, want := describe(s), describe(f); got != want {
			t.Errorf("%s differs from markdown %s:\n%s\nwant:\n%s", short, full, got, want)
		}
	}
	if got, want := len(md.Commands()), len(shortcuts); got != want {
		t.Errorf("markdown has %d subcommands but there are %d shortcuts", got, want)
	}
	h := newHarness(t)
	if err := h.run("--help"); err != nil {
		t.Fatal(err)
	}
	if _, section, ok := strings.Cut(h.out.String(), "Atajos de Markdown:"); !ok || !strings.Contains(section, "[markdown html]") {
		t.Errorf("help:\n%s", h.out)
	}
}

// Only a browser can tell whether a diagram is right, so the user is told
// where to check it before sending the page.
func TestMarkdownHTML_SuggestsCheckingDiagrams(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "```mermaid\npie\n```\n", "b.md": "# B"})
	h := newHarness(t)
	if err := h.run("mhtml", filepath.Join(dir, "a.md")); err != nil || !strings.Contains(h.errBuf.String(), "markdown view") {
		t.Errorf("%v, stderr = %q", err, h.errBuf)
	}
	h = newHarness(t)
	if err := h.run("mhtml", filepath.Join(dir, "b.md")); err != nil || h.errBuf.Len() > 0 {
		t.Errorf("%v, stderr = %q", err, h.errBuf)
	}
}

// The same target written in two ways is still the same target.
func TestMarkdownHTML_SameTargetTwoSpellings(t *testing.T) {
	dir := mdFolder(t, map[string]string{"n.md": "# Uno", "n.markdown": "# Dos"})
	t.Chdir(dir)
	if err := newHarness(t).run("mhtml", "n.md", filepath.Join(dir, "n.markdown")); exitcode.Code(err) != 2 || exists("n.html") {
		t.Errorf("code %d (%v), want 2 and nothing written", exitcode.Code(err), err)
	}
}

func TestMarkdownHTML_Interrupted(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		dir := mdFolder(t, map[string]string{"a.md": "# A", "b.md": "# B", "c.md": "# C"})
		h := newHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		h.deps.OpenBrowser = func(string) error { cancel(); return nil } // after the first
		args := []string{"mhtml", "--open"}
		if asJSON {
			args = append(args, "--json")
		}
		for _, name := range []string{"a.md", "b.md", "c.md"} {
			args = append(args, filepath.Join(dir, name))
		}
		if err := execute(ctx, h.deps, args); exitcode.Code(err) != 130 {
			t.Errorf("json=%v: code %d (%v), want 130", asJSON, exitcode.Code(err), err)
		}
		if !exists(filepath.Join(dir, "a.html")) || exists(filepath.Join(dir, "b.html")) || exists(filepath.Join(dir, "c.html")) {
			t.Errorf("json=%v: it should stop after the first", asJSON)
		}
		if !asJSON {
			if out := h.out.String(); !strings.Contains(out, "a.html") || strings.Contains(out, "b.html") {
				t.Errorf("stdout = %q", out)
			}
			continue
		}
		var got []exported
		if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || len(got) != 3 || got[0].Error != "" || got[1].Error == "" || got[2].Error == "" {
			t.Errorf("%v: %+v", err, got)
		}
	}
}

// The document may be somebody else's: it must not write on the terminal.
func TestMarkdownHTML_ControlCharactersInWarnings(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "![x](<a\x1b[31mb\u009b2J.png>)\n"})
	h := newHarness(t)
	if err := h.run("mhtml", filepath.Join(dir, "a.md")); err != nil {
		t.Fatal(err)
	}
	if s := h.errBuf.String(); strings.ContainsAny(s, "\x1b\u009b") || !strings.Contains(s, "[31mb") {
		t.Errorf("stderr = %q", s)
	}
}
