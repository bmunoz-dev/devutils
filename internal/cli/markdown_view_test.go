package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// lineWriter sends every write to a channel, to follow a command that is
// still running.
type lineWriter chan string

func (w lineWriter) Write(p []byte) (int, error) { w <- string(p); return len(p), nil }

func (w lineWriter) next(t *testing.T) string {
	t.Helper()
	select {
	case s := <-w:
		return strings.TrimSpace(s)
	case <-time.After(5 * time.Second):
		t.Fatal("the command wrote nothing in 5 s")
		return ""
	}
}

func TestMarkdownView(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# Hola"})
	for name, tc := range map[string]struct {
		args    []string
		openErr error
		opens   bool
	}{
		"markdown view": {[]string{"markdown", "view"}, nil, true},
		"mview":         {[]string{"mview"}, nil, true},
		"--no-open":     {[]string{"mview", "--no-open"}, nil, false},
		"no browser":    {[]string{"mview"}, errors.New("sin navegador"), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			out := make(lineWriter, 10)
			h.deps.Stdout = out
			opened := make(chan string, 1)
			h.deps.OpenBrowser = func(target string) error { opened <- target; return tc.openErr }
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- execute(ctx, h.deps, append(tc.args, filepath.Join(dir, "a.md"))) }()

			address := out.next(t)
			resp, err := http.Get(address)
			if err != nil {
				t.Fatal(err)
			}
			page, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if !strings.Contains(string(page), "Hola</h1>") {
				t.Errorf("%s does not show the document", address)
			}
			if tc.opens {
				if got := <-opened; got != address {
					t.Errorf("opened %q, want %q", got, address)
				}
			}
			cancel()
			if err := <-done; exitcode.Code(err) != 0 {
				t.Errorf("ctrl+c is how it ends: code %d (%v), want 0", exitcode.Code(err), err)
			}
			if !tc.opens && len(opened) > 0 {
				t.Error("--no-open opened the browser")
			}
			if tc.openErr != nil && !strings.Contains(h.errBuf.String(), "sin navegador") {
				t.Errorf("stderr = %q", h.errBuf)
			}
			if _, err := http.Get(address); err == nil {
				t.Error("the server is still there")
			}
		})
	}
}

func TestMarkdownView_Errors(t *testing.T) {
	dir := mdFolder(t, map[string]string{"a.md": "# A", "b.md": "# B"})
	a := filepath.Join(dir, "a.md")
	for name, tc := range map[string]struct {
		args []string
		code int
	}{
		"no file":   {nil, 2},
		"two files": {[]string{a, filepath.Join(dir, "b.md")}, 2},
		"json":      {[]string{a, "--json"}, 2},
		"missing":   {[]string{filepath.Join(dir, "no.md")}, 1},
	} {
		if err := newHarness(t).run(append([]string{"mview"}, tc.args...)...); exitcode.Code(err) != tc.code {
			t.Errorf("%s: code %d (%v), want %d", name, exitcode.Code(err), err, tc.code)
		}
	}
}
