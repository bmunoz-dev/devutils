package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// complete returns what <tab> suggests for args (the last one is the word
// being typed), one per line, plus Cobra's directive line (":4" = no files).
func complete(t *testing.T, h *harness, args ...string) string {
	t.Helper()
	if err := h.run(append([]string{"__completeNoDesc"}, args...)...); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return strings.Join(strings.Fields(h.out.String()), " ")
}

func TestComplete_Arguments(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"dlog", ""}, "api db old :4"},
		{[]string{"docker", "logs", ""}, "api db old :4"},
		{[]string{"dlog", "a"}, "api :4"},
		{[]string{"dlog", "api", ""}, ":4"}, // takes only one
		{[]string{"dsh", ""}, "api db :4"},  // running
		{[]string{"dstat", ""}, "api db :4"},
		{[]string{"dstop", "api", ""}, "db :4"}, // not the one already typed
		{[]string{"dstart", ""}, "old :4"},      // stopped
		{[]string{"drestart", ""}, "api db old :4"},
		{[]string{"drm", ""}, "api db old :4"},
		{[]string{"dimg", "rm", ""}, "app:1 postgres:16 :4"},
		{[]string{"drun", ""}, "app:1 postgres:16 :4"},
		{[]string{"drun", "app:1", ""}, ":4"},
		{[]string{"dcomp", "up", ""}, "shop :4"},
		{[]string{"dup", ""}, "shop :4"},
		{[]string{"dup", "./"}, ":16"}, // folders
		{[]string{"dup", "shop", ""}, ":4"},
		{[]string{"dcomp", "add", ""}, ":16"}, // folders
		{[]string{"dps", ""}, ":4"},           // no file names
	} {
		h := newHarness(t)
		h.svc.Images = []docker.Image{{ID: "1", Tags: []string{"postgres:16"}}, {ID: "2", Tags: []string{"app:1"}}, {ID: "3"}}
		if got := complete(t, h, tc.args...); got != tc.want {
			t.Errorf("%q = %q, want %q", tc.args, got, tc.want)
		}
	}
}

// With the engine down <tab> must not start it, nor print errors.
func TestComplete_EngineDown(t *testing.T) {
	down := func() *harness {
		h := newHarness(t)
		h.svc.PingErr = errors.New("down")
		h.svc.Errs = map[string]error{"ListContainers": errors.New("down")}
		return h
	}
	h := down()
	if got := complete(t, h, "dlog", ""); got != ":4" {
		t.Errorf("got %q, want no suggestions", got)
	}
	if len(h.runner.runs)+len(h.runner.commands) != 0 {
		t.Errorf("completion ran processes: %v %v", h.runner.runs, h.runner.commands)
	}
	if s := h.errBuf.String(); strings.Contains(s, "down") {
		t.Errorf("stderr = %q", s)
	}

	// A registered project can still be suggested.
	h = down()
	dir := filepath.Join(t.TempDir(), "blog")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.run("dcomp", "add", dir); err != nil {
		t.Fatal(err)
	}
	if got := complete(t, h, "dcomp", "up", ""); got != "blog :4" {
		t.Errorf("got %q, want blog", got)
	}
}
