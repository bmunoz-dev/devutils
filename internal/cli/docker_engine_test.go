package cli

import (
	"encoding/json"
	"strings"
	"testing"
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
