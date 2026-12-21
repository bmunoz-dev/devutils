package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

func cleanHarness(t *testing.T) *harness {
	h := newHarness(t)
	h.svc.Images = []docker.Image{{ID: "sha256:aaaaaaaaaaaaaaaa", Size: 10 << 20, Dangling: true}}
	h.svc.Disk = docker.DiskUsage{BuildCacheSize: 20 << 20}
	h.svc.Volumes = []docker.Volume{{Name: "pgdata", Size: 50 << 20}}
	h.svc.Reclaimed = 1 << 20
	return h
}

func TestClean_DryRunNoCalls(t *testing.T) {
	h := cleanHarness(t)
	if err := h.run("docker", "clean", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if len(h.svc.CallLog()) != 0 {
		t.Errorf("calls = %v, want none", h.svc.CallLog())
	}
	assertGolden(t, "clean_dry_run", h.out.String())
}

func TestClean_DryRunJSON(t *testing.T) {
	h := cleanHarness(t)
	if err := h.run("docker", "clean", "--dry-run", "--json", "--named-volumes"); err != nil {
		t.Fatal(err)
	}
	var plan docker.CleanPlan
	if err := json.Unmarshal(h.out.Bytes(), &plan); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, h.out)
	}
	if len(plan.Items) != 4 || len(h.svc.CallLog()) != 0 {
		t.Errorf("plan = %+v calls = %v", plan, h.svc.CallLog())
	}
}

func TestClean_NothingToClean(t *testing.T) {
	h := newHarness(t)
	h.svc.Containers = nil
	if err := h.run("docker", "clean", "--yes"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errBuf.String(), "Nada que limpiar") || len(h.svc.CallLog()) != 0 {
		t.Errorf("stderr = %q calls = %v", h.errBuf, h.svc.CallLog())
	}
}

func TestClean_NeedsYesNoTTY(t *testing.T) {
	h := cleanHarness(t)
	err := h.run("docker", "clean")
	if exitcode.Code(err) != 2 || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	if len(h.svc.CallLog()) != 0 {
		t.Errorf("calls = %v", h.svc.CallLog())
	}
}

func TestClean_Yes(t *testing.T) {
	h := cleanHarness(t)
	if err := h.run("docker", "clean", "--yes"); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(h.svc.CallLog(), "|")
	if strings.Contains(calls, "RemoveVolume") || !strings.Contains(calls, "PruneContainers") {
		t.Errorf("calls = %s", calls)
	}
	if !strings.Contains(h.errBuf.String(), "✓ Liberados") {
		t.Errorf("stderr = %q", h.errBuf)
	}
}

// Review focus 4 at the CLI level: --volumes removes anonymous volumes only;
// the named pgdata (where a database lives) is never touched.
func TestClean_VolumesKeepsNamed(t *testing.T) {
	h := cleanHarness(t)
	anon := strings.Repeat("ab", 32) // 64 hex characters: an anonymous volume
	h.svc.Volumes = append(h.svc.Volumes, docker.Volume{Name: anon, Anonymous: true, Size: 1 << 20})
	if err := h.run("docker", "clean", "--yes", "--volumes"); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(h.svc.CallLog(), "|")
	if strings.Contains(calls, "RemoveVolume pgdata") || !strings.Contains(calls, "RemoveVolume "+anon) {
		t.Errorf("calls = %s", calls)
	}
}

func TestClean_NamedVolumesSecondConfirmNoTTY(t *testing.T) {
	h := cleanHarness(t)
	if err := h.run("docker", "clean", "--yes", "--named-volumes"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(h.svc.CallLog(), "|"), "RemoveVolume pgdata") {
		t.Errorf("calls = %v", h.svc.CallLog())
	}

	h = cleanHarness(t)
	err := h.run("docker", "clean", "--named-volumes")
	if exitcode.Code(err) != 2 || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	if len(h.svc.CallLog()) != 0 {
		t.Errorf("calls = %v", h.svc.CallLog())
	}
}

func TestClean_ExecuteErrorReportsReclaimed(t *testing.T) {
	h := cleanHarness(t)
	h.svc.Errs = map[string]error{"PruneNetworks": errTest}
	err := h.run("docker", "clean", "--yes")
	if exitcode.Code(err) != 1 {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	if !strings.Contains(h.errBuf.String(), "✓ Liberados") {
		t.Errorf("stderr = %q", h.errBuf)
	}
}

// Without --dry-run, --json still shows the plan (on stderr) before acting,
// and stdout gets one object with the plan and what was freed.
func TestClean_JSONShowsPlanAndResult(t *testing.T) {
	h := cleanHarness(t)
	if err := h.run("docker", "clean", "--json", "--yes"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errBuf.String(), "Se liberarán") {
		t.Errorf("stderr lacks the plan: %q", h.errBuf)
	}
	var got struct {
		Plan      docker.CleanPlan `json:"plan"`
		Reclaimed *uint64          `json:"reclaimed"`
	}
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, h.out)
	}
	if len(got.Plan.Items) == 0 || got.Reclaimed == nil || *got.Reclaimed == 0 {
		t.Errorf("got %+v", got)
	}
}

// A script that forgets --yes sees the plan it would have run.
func TestClean_JSONNoYesShowsPlan(t *testing.T) {
	h := cleanHarness(t)
	err := h.run("docker", "clean", "--json")
	if exitcode.Code(err) != 2 {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	if !strings.Contains(h.errBuf.String(), "Se liberarán") || h.out.Len() != 0 {
		t.Errorf("stdout = %q, stderr = %q", h.out, h.errBuf)
	}
}

var errTest = errors.New("fallo de prueba")
