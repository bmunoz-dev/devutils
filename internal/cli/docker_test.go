package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// Without a terminal, `devutils docker` cannot open the panel: it lists the
// running containers like `devutils docker ps`.
func TestDocker_NoTTYPrintsPs(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker"); err != nil {
		t.Fatal(err)
	}
	want := newHarness(t)
	if err := want.run("docker", "ps"); err != nil {
		t.Fatal(err)
	}
	if got := h.out.String(); got != want.out.String() || !strings.Contains(got, "NOMBRE") {
		t.Errorf("docker without a TTY should print ps:\n%s\nwant:\n%s", got, want.out)
	}
}

// --json never opens the panel, even on a terminal: it prints the ps JSON.
func TestDocker_JSONPrintsPs(t *testing.T) {
	h := newHarness(t)
	h.deps.IsTTY = func() bool { return true }
	if err := h.run("docker", "--json"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(h.out.String()); !strings.HasPrefix(got, "[") || !strings.Contains(got, `"name":"api"`) {
		t.Errorf("docker --json should print the containers as JSON, got %q", got)
	}
}

// On a terminal with the engine down and autostart off, the panel is not
// opened: the command fails like the others, before any TUI starts.
func TestDocker_PanelEngineDownNoStart(t *testing.T) {
	h := newHarness(t)
	h.deps.IsTTY = func() bool { return true }
	h.svc.PingErr = errors.New("connection refused")
	err := h.run("docker", "--no-start")
	if !errors.Is(err, docker.ErrEngineDown) || !strings.Contains(err.Error(), "devutils docker engine start") {
		t.Fatalf("err = %v, want ErrEngineDown with the start hint", err)
	}
	if len(h.runner.runs) != 0 {
		t.Errorf("--no-start must not try to start the engine, got %v", h.runner.runs)
	}
}
