package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// composeHarness has a "shop" project with labels on its two containers.
func composeHarness(t *testing.T) *harness {
	h := newHarness(t)
	labels := map[string]string{
		"com.docker.compose.project":              "shop",
		"com.docker.compose.project.working_dir":  "/srv/shop",
		"com.docker.compose.project.config_files": "/srv/shop/compose.yaml",
	}
	for i := range h.svc.Containers {
		if h.svc.Containers[i].Project == "shop" {
			h.svc.Containers[i].Labels = labels
		}
	}
	return h
}

func TestComposeLs_IncludesRegistryDown(t *testing.T) {
	h := composeHarness(t)
	reg := docker.Registry{Path: h.deps.RegistryPath}
	if err := reg.Save([]docker.Project{{Name: "blog", WorkingDir: "/srv/blog"}}); err != nil {
		t.Fatal(err)
	}
	if err := h.run("docker", "compose", "ls"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	for _, want := range []string{"PROYECTO", "blog", "apagado", "/srv/blog", "shop", "en ejecución"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	// ls remembers what it found.
	saved, _ := reg.Load()
	if len(saved) != 2 {
		t.Errorf("registry = %+v, want blog and shop", saved)
	}
}

func TestComposeLs_JSONEmptyIsArray(t *testing.T) {
	h := newHarness(t)
	h.svc.Containers = nil
	if err := h.run("docker", "compose", "ls", "--json"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(h.out.String()); got != "[]" {
		t.Errorf("stdout = %q", got)
	}
}

func TestComposeLs_JSONNoNulls(t *testing.T) {
	h := newHarness(t)
	h.svc.Containers = nil
	reg := docker.Registry{Path: h.deps.RegistryPath}
	_ = reg.Save([]docker.Project{{Name: "blog", WorkingDir: "/srv/blog"}})
	if err := h.run("docker", "compose", "ls", "--json"); err != nil {
		t.Fatal(err)
	}
	var raw []map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw[0]["config_files"] == nil || raw[0]["containers"] == nil {
		t.Errorf("nulls in %v", raw[0])
	}
}

func TestComposeUp_Args(t *testing.T) {
	h := composeHarness(t)
	if err := h.run("docker", "compose", "up", "sh", "--build"); err != nil {
		t.Fatal(err)
	}
	want := docker.ComposeArgs(docker.Project{Name: "shop", ConfigFiles: []string{"/srv/shop/compose.yaml"}}, docker.ActionUp, docker.ComposeOpts{Build: true})
	if len(h.runner.runs) != 1 || strings.Join(h.runner.runs[0], " ") != strings.Join(want, " ") {
		t.Errorf("runs = %v, want %v", h.runner.runs, want)
	}
	if h.runner.runDirs[0] != "/srv/shop" {
		t.Errorf("dir = %q", h.runner.runDirs[0])
	}
	if !strings.Contains(h.errBuf.String(), "✓ levantado «shop»") {
		t.Errorf("stderr = %q", h.errBuf)
	}
}

func TestCompose_AmbiguousAndUnknown(t *testing.T) {
	h := composeHarness(t)
	_ = docker.Registry{Path: h.deps.RegistryPath}.Save([]docker.Project{{Name: "shop-admin", WorkingDir: "/srv/a"}})
	err := h.run("docker", "compose", "up", "sho")
	if exitcode.Code(err) != 2 || !strings.Contains(err.Error(), "shop, shop-admin") {
		t.Errorf("ambiguous: Code = %d, err = %v", exitcode.Code(err), err)
	}
	// An exact name wins over longer names sharing the prefix.
	if err := h.run("docker", "compose", "up", "shop"); err != nil {
		t.Errorf("exact: %v", err)
	}
	err = h.run("docker", "compose", "up", "zzz")
	if exitcode.Code(err) != 2 || !strings.Contains(err.Error(), "zzz") {
		t.Errorf("unknown: Code = %d, err = %v", exitcode.Code(err), err)
	}
}

func TestComposeDown_NeedsYesNoTTY(t *testing.T) {
	h := composeHarness(t)
	err := h.run("docker", "compose", "down", "shop")
	if exitcode.Code(err) != 2 || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	if !strings.Contains(h.errBuf.String(), "api") || len(h.runner.runs) != 0 {
		t.Errorf("stderr = %q runs = %v", h.errBuf, h.runner.runs)
	}
	if err := h.run("docker", "compose", "down", "shop", "--yes"); err != nil {
		t.Fatal(err)
	}
	if len(h.runner.runs) != 1 || h.runner.runs[0][len(h.runner.runs[0])-1] != "down" {
		t.Errorf("runs = %v", h.runner.runs)
	}
}

func TestCompose_NoDockerCLI(t *testing.T) {
	h := composeHarness(t)
	h.runner.lookErr = errors.New("not found")
	err := h.run("docker", "compose", "up", "shop")
	if exitcode.Code(err) != 1 || !strings.Contains(err.Error(), "Se necesita el comando docker en el PATH para Compose") {
		t.Errorf("Code = %d, err = %v", exitcode.Code(err), err)
	}
}

func TestComposeAdd_Registers(t *testing.T) {
	h := newHarness(t)
	h.svc.PingFailures = 100 // proves the engine is not needed
	dir := filepath.Join(t.TempDir(), "My App")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.run("docker", "compose", "add", dir); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errBuf.String(), "✓ Proyecto «myapp» registrado") {
		t.Errorf("stderr = %q", h.errBuf)
	}
	saved, err := docker.Registry{Path: h.deps.RegistryPath}.Load()
	if err != nil || len(saved) != 1 || saved[0].Name != "myapp" || saved[0].WorkingDir != dir {
		t.Errorf("registry = %+v, err = %v", saved, err)
	}
}

// The logs are the output of `compose logs`: no "✓" line after them.
func TestComposeLogs_NoDoneLine(t *testing.T) {
	h := composeHarness(t)
	if err := h.run("docker", "compose", "logs", "shop"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.errBuf.String(), "✓") {
		t.Errorf("stderr = %q, want no ✓ line", h.errBuf)
	}
}

// An empty (or blank) name would prefix-match every project.
func TestCompose_EmptyNameIsUsageError(t *testing.T) {
	for _, name := range []string{"", "  "} {
		h := composeHarness(t)
		err := h.run("docker", "compose", "up", name)
		if exitcode.Code(err) != 2 || len(h.runner.runs) != 0 {
			t.Errorf("%q: Code = %d, err = %v, runs = %v", name, exitcode.Code(err), err, h.runner.runs)
		}
	}
}
