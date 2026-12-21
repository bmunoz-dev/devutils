package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

func TestEngineStatus_JSON(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "engine", "status", "--json"); err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["status"] != "running" || got["host"] != "unix:///test.sock" || got["context"] != "desktop-linux" {
		t.Errorf("got %v", got)
	}
}

func TestEngineStatus_StoppedHuman(t *testing.T) {
	h := newHarness(t)
	h.svc.PingFailures = 100
	if err := h.run("docker", "engine", "status"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h.out.String(), "detenido\n") {
		t.Errorf("stdout = %q", h.out)
	}
	// status must not try to start anything.
	if len(h.runner.runs) != 0 {
		t.Errorf("runs = %v", h.runner.runs)
	}
}

func TestEngineStatus_RunningHuman(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "engine", "status"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h.out.String(), "en ejecución\n") {
		t.Errorf("stdout = %q", h.out)
	}
}

func TestEngineStart_IgnoresAutostartConfig(t *testing.T) {
	h := newHarness(t)
	h.svc.PingFailures = 2
	if err := h.run("docker", "engine", "start", "--no-start"); err != nil {
		t.Fatal(err)
	}
	if len(h.runner.runs) != 1 || strings.Join(h.runner.runs[0], " ") != "desktop start --detach" {
		t.Errorf("runs = %v", h.runner.runs)
	}
}

func TestEngineStop(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "engine", "stop"); err != nil {
		t.Fatal(err)
	}
	if len(h.runner.runs) != 1 || strings.Join(h.runner.runs[0], " ") != "desktop stop" {
		t.Errorf("runs = %v", h.runner.runs)
	}
}

// A socket the user may not open is reported as such, never as "detenido",
// and devutils does not try to start an engine that may well be running.
func TestEngine_PermissionDenied(t *testing.T) {
	h := newHarness(t)
	h.svc.PingErr = fmt.Errorf("no se pudo conectar con Docker: %w", docker.ErrEnginePermission)
	if err := h.run("docker", "engine", "status"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h.out.String(), "sin permiso\n") {
		t.Errorf("stdout = %q", h.out)
	}
	h.out.Reset()
	if err := h.run("docker", "engine", "status", "--json"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), `"status":"no_access"`) {
		t.Errorf("json = %s", h.out)
	}

	for _, args := range [][]string{{"docker", "engine", "start"}, {"docker", "ps"}} {
		err := h.run(args...)
		if !errors.Is(err, docker.ErrEnginePermission) {
			t.Errorf("%v: err = %v, want ErrEnginePermission", args, err)
		}
	}
	if len(h.runner.runs) != 0 {
		t.Errorf("nothing may be started: runs = %v", h.runner.runs)
	}
}

// Before starting Docker Desktop, devutils warns when it will open its window.
func TestEngineStart_WarnsAboutDesktopWindow(t *testing.T) {
	h := newHarness(t)
	settings := filepath.Join(t.TempDir(), "settings-store.json")
	if err := os.WriteFile(settings, []byte(`{"AutoStart": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.deps.DesktopSettings = []string{settings}
	h.svc.PingFailures = 2
	if err := h.run("docker", "ps"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errBuf.String(), docker.DashboardHint) {
		t.Errorf("stderr = %q", h.errBuf)
	}
	if strings.Contains(h.out.String(), "Docker Desktop abrirá") {
		t.Error("the warning goes to stderr, never stdout")
	}
}
