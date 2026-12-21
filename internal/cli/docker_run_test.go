package cli

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// runPrints makes the fake `docker run` print id and return err.
func runPrints(h *harness, id string, err error) {
	h.runner.runFn = func(_ []string, stdout io.Writer) error {
		_, _ = io.WriteString(stdout, id+"\n")
		return err
	}
}

func TestRun_PassesOptions(t *testing.T) {
	h := newHarness(t)
	runPrints(h, "aaa111", nil) // «api», running, 8080→80
	if err := h.run("drun", "app:1", "--name", "api", "-p", "8080:80", "-e", "A=1,2", "-e", "B", "-v", "d:/d", "--rm", "--", "ls", "-l"); err != nil {
		t.Fatal(err)
	}
	want := []string{"run", "-d", "--name", "api", "-p", "8080:80", "-e", "A=1,2", "-e", "B", "-v", "d:/d", "--rm", "app:1", "ls", "-l"}
	if got := h.runner.runs[0]; !slices.Equal(got, want) {
		t.Errorf("args = %q\nwant   %q", got, want)
	}
	if got := h.errBuf.String(); got != "✓ en ejecución api (8080→80)\n" {
		t.Errorf("stderr = %q", got)
	}
	if h.out.Len() != 0 {
		t.Errorf("stdout = %q", h.out)
	}
}

func TestRun_JSON(t *testing.T) {
	h := newHarness(t)
	runPrints(h, "bbb222", nil) // «db», without ports
	if err := h.run("docker", "run", "postgres:16", "--json"); err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &c); err != nil {
		t.Fatalf("%v: %s", err, h.out)
	}
	if ports, ok := c["ports"].([]any); c["name"] != "db" || !ok || len(ports) != 0 {
		t.Errorf("json = %s", h.out)
	}
}

func TestRun_NotRunningIsNotSuccess(t *testing.T) {
	for id, want := range map[string]string{
		"ccc333": "devutils docker logs old", // exited
		"gone":   "se eliminó (--rm)",
	} {
		h := newHarness(t)
		runPrints(h, id, nil)
		if err := h.run("drun", "busybox"); err != nil {
			t.Fatal(err)
		}
		if got := h.errBuf.String(); !strings.Contains(got, want) || strings.Contains(got, "✓") {
			t.Errorf("%s: stderr = %q, want %q", id, got, want)
		}
	}
}

// With --rm the engine may still list the container while deleting it: its
// logs must not be suggested.
func TestRun_RmStillBeingDeleted(t *testing.T) {
	h := newHarness(t)
	h.svc.Containers = []docker.Container{{ID: "eee555", Name: "tmp", State: docker.StateDead, Status: "Dead"}}
	runPrints(h, "eee555", nil)
	if err := h.run("drun", "busybox", "--rm"); err != nil {
		t.Fatal(err)
	}
	if got := h.errBuf.String(); !strings.Contains(got, "se eliminó (--rm)") || strings.Contains(got, "logs") {
		t.Errorf("stderr = %q", got)
	}
}

// A container that could not start still exists and keeps its name.
func TestRun_FailureNamesLeftover(t *testing.T) {
	h := newHarness(t)
	h.svc.Containers = append(h.svc.Containers, docker.Container{ID: "ddd444", Name: "web", State: docker.StateCreated})
	runPrints(h, "ddd444", errors.New("port is already allocated"))
	if err := h.run("drun", "nginx"); exitcode.Code(err) != 1 {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(h.errBuf.String(), "devutils docker rm web") {
		t.Errorf("stderr = %q", h.errBuf)
	}
}

func TestRun_UsageErrors(t *testing.T) {
	for _, args := range [][]string{{"drun"}, {"drun", ""}, {"drun", "--", "alpine"}, {"drun", "alpine", "sleep"}} {
		h := newHarness(t)
		if err := h.run(args...); exitcode.Code(err) != 2 {
			t.Errorf("%q: Code = %d, want 2 (err: %v)", args, exitcode.Code(err), err)
		}
		if len(h.runner.runs) != 0 {
			t.Errorf("%q: runs = %v", args, h.runner.runs)
		}
	}
}
