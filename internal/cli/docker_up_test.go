package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// composeFolder creates parent/name with a compose file and returns its path.
func composeFolder(t *testing.T, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// liveProject makes the fake engine report one container of a project.
func liveProject(h *harness, name, dir string) {
	h.svc.Containers = []docker.Container{{ID: "p1", Name: name + "-web-1", State: docker.StateExited, Project: name,
		Labels: map[string]string{
			"com.docker.compose.project":              name,
			"com.docker.compose.project.working_dir":  dir,
			"com.docker.compose.project.config_files": filepath.Join(dir, "compose.yaml"),
		}}}
}

// upName returns the project name passed to the only `compose up` executed.
func upName(t *testing.T, h *harness) string {
	t.Helper()
	if len(h.runner.runs) != 1 {
		t.Fatalf("runs = %v, want one", h.runner.runs)
	}
	args := h.runner.runs[0]
	if args[0] != "compose" || args[1] != "-p" || !slices.Contains(args, "up") || !slices.Contains(args, "-d") {
		t.Fatalf("args = %v", args)
	}
	return args[2]
}

func TestUp_CurrentFolderIsRegistered(t *testing.T) {
	dir := composeFolder(t, t.TempDir(), "blog")
	t.Chdir(dir)
	h := newHarness(t)
	if err := h.run("dup", "--build"); err != nil {
		t.Fatal(err)
	}
	if got := upName(t, h); got != "blog" {
		t.Errorf("project = %q, want blog", got)
	}
	if !slices.Contains(h.runner.runs[0], "--build") || !sameFolder(h.runner.runDirs[0], dir) {
		t.Errorf("run %v in %s", h.runner.runs[0], h.runner.runDirs[0])
	}
	reg, err := docker.Registry{Path: h.deps.RegistryPath}.Load()
	if err != nil || !slices.ContainsFunc(reg, func(p docker.Project) bool { return p.Name == "blog" }) {
		t.Errorf("registry = %v, %v", reg, err)
	}
}

func TestUp_FolderWithoutComposeFile(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newHarness(t)
	if err := h.run("dup"); exitcode.Code(err) != 2 {
		t.Errorf("Code = %d, want 2 (err: %v)", exitcode.Code(err), err)
	}
	if len(h.runner.runs) != 0 {
		t.Errorf("runs = %v", h.runner.runs)
	}
}

func TestUp_ArgumentPriority(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	composeFolder(t, root, "sho") // also the beginning of «shop»
	composeFolder(t, root, "web")
	for arg, want := range map[string]string{
		"shop":  "shop", // project
		"sh":    "shop", // beginning of a project
		"sho":   "sho",  // folder beats the beginning of a project
		"web":   "web",
		"./web": "web",
	} {
		h := newHarness(t)
		liveProject(h, "shop", filepath.Join(root, "elsewhere"))
		if err := h.run("docker", "up", arg); err != nil {
			t.Errorf("%s: %v", arg, err)
			continue
		}
		if got := upName(t, h); got != want {
			t.Errorf("up %s = %q, want %q", arg, got, want)
		}
	}
}

// Same project name, another folder: going on would replace its containers.
func TestUp_RefusesNameUsedByAnotherFolder(t *testing.T) {
	root := t.TempDir()
	dir := composeFolder(t, root, "a/api")
	h := newHarness(t)
	liveProject(h, "api", composeFolder(t, root, "b/api"))
	err := h.run("dup", dir)
	if exitcode.Code(err) != 2 || !strings.Contains(err.Error(), "otro proyecto «api»") {
		t.Errorf("err = %v", err)
	}
	if len(h.runner.runs) != 0 {
		t.Errorf("runs = %v", h.runner.runs)
	}
}

// A folder started with `-p other` keeps that name: another one would create
// a parallel project with empty volumes.
func TestUp_KeepsTheNameInUse(t *testing.T) {
	dir := composeFolder(t, t.TempDir(), "api")
	h := newHarness(t)
	liveProject(h, "other", dir)
	if err := h.run("dup", dir); err != nil {
		t.Fatal(err)
	}
	if got := upName(t, h); got != "other" {
		t.Errorf("project = %q, want other", got)
	}
}
