package docker

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// labeled builds a container carrying compose labels.
func labeled(name string, state ContainerState, project, dir, files string) Container {
	labels := map[string]string{}
	if project != "" {
		labels[labelProject] = project
		labels[labelWorkingDir] = dir
		labels[labelConfigFiles] = files
	}
	return Container{Name: name, State: state, Project: project, Labels: labels}
}

func findProject(t *testing.T, ps []Project, name string) Project {
	t.Helper()
	for _, p := range ps {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("project %q not found in %+v", name, ps)
	return Project{}
}

func TestGroupContainers(t *testing.T) {
	cs := []Container{
		labeled("a", StateRunning, "nexus_soft", "/n", ""),
		labeled("b", StateRunning, "nexus_soft", "/n", ""),
		labeled("c", StateRunning, "", "", ""),
	}
	projects, standalone := GroupContainers(cs)
	if len(projects["nexus_soft"]) != 2 {
		t.Errorf("nexus_soft has %d containers, want 2", len(projects["nexus_soft"]))
	}
	if len(standalone) != 1 || standalone[0].Name != "c" {
		t.Errorf("standalone = %+v, want [c]", standalone)
	}
}

func TestDiscover_RegistryKeepsDownProjects(t *testing.T) {
	reg := []Project{{Name: "odoo", WorkingDir: "/o", ConfigFiles: []string{"/o/compose.yaml"}}}
	got := findProject(t, DiscoverProjects(nil, reg, nil), "odoo")
	if got.State != ProjectDown || got.Source != "registry" || got.WorkingDir != "/o" {
		t.Errorf("got %+v, want down/registry/dir /o", got)
	}
}

func TestDiscover_StateFromContainers(t *testing.T) {
	tests := []struct {
		name   string
		states []ContainerState
		want   ProjectState
	}{
		{"running", []ContainerState{StateRunning, StateRunning}, ProjectRunning},
		{"partial", []ContainerState{StateRunning, StateExited}, ProjectPartial},
		{"stopped", []ContainerState{StateExited, StateExited}, ProjectStopped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cs []Container
			for _, s := range tt.states {
				cs = append(cs, labeled("c", s, "p", "/p", ""))
			}
			got := findProject(t, DiscoverProjects(cs, nil, nil), "p")
			if got.State != tt.want || got.Source != "labels" || len(got.Containers) != 2 {
				t.Errorf("got %+v, want state %s from labels", got, tt.want)
			}
		})
	}
}

func TestDiscover_ConfigFilesFromLabel(t *testing.T) {
	cs := []Container{labeled("c", StateRunning, "odoo", "/a",
		"/a/docker-compose.yml,/a/docker-compose.override.yml")}
	got := findProject(t, DiscoverProjects(cs, nil, nil), "odoo")
	want := []string{"/a/docker-compose.yml", "/a/docker-compose.override.yml"}
	if !reflect.DeepEqual(got.ConfigFiles, want) || got.WorkingDir != "/a" {
		t.Errorf("got %+v, want files %v", got, want)
	}
}

func TestDiscover_PrecedenceAndSorting(t *testing.T) {
	cs := []Container{labeled("c", StateRunning, "zeta", "/live", "")}
	reg := []Project{{Name: "zeta", WorkingDir: "/old"}, {Name: "beta", WorkingDir: "/b"}}
	cfg := map[string]string{"beta": t.TempDir(), "alpha": t.TempDir()}
	got := DiscoverProjects(cs, reg, cfg)

	var names []string
	for _, p := range got {
		names = append(names, p.Name)
	}
	if !reflect.DeepEqual(names, []string{"alpha", "beta", "zeta"}) {
		t.Fatalf("names = %v, want sorted alpha,beta,zeta", names)
	}
	if p := findProject(t, got, "zeta"); p.Source != "labels" || p.WorkingDir != "/live" {
		t.Errorf("zeta = %+v, labels must win", p)
	}
	if p := findProject(t, got, "beta"); p.Source != "registry" {
		t.Errorf("beta = %+v, registry must win over config", p)
	}
}

func TestDiscover_ConfigFolderWithoutComposeFile(t *testing.T) {
	dir := t.TempDir()
	got := findProject(t, DiscoverProjects(nil, nil, map[string]string{"mine": dir}), "mine")
	if got.Source != "config" || got.State != ProjectDown || got.WorkingDir != dir || len(got.ConfigFiles) != 0 {
		t.Errorf("got %+v, want config/down/dir with no files", got)
	}
}

func TestDiscover_ConfigUsesKeyAsName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got := findProject(t, DiscoverProjects(nil, nil, map[string]string{"custom": dir}), "custom")
	if len(got.ConfigFiles) != 1 {
		t.Errorf("got %+v, want one config file", got)
	}
}

func TestRegistry_RoundTripAndMissingFile(t *testing.T) {
	reg := Registry{Path: filepath.Join(t.TempDir(), "sub", "projects.json")}

	got, err := reg.Load()
	if err != nil || len(got) != 0 {
		t.Fatalf("missing file: got %v, %v; want empty, nil", got, err)
	}

	in := []Project{{
		Name: "odoo", WorkingDir: "/o", ConfigFiles: []string{"/o/compose.yaml"},
		State: ProjectRunning, Containers: []Container{{Name: "x"}},
	}}
	if err := reg.Save(in); err != nil {
		t.Fatal(err)
	}
	got, err = reg.Load()
	if err != nil {
		t.Fatal(err)
	}
	// State and containers are runtime data and are not persisted.
	want := []Project{{Name: "odoo", WorkingDir: "/o", ConfigFiles: []string{"/o/compose.yaml"}, Source: "registry"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// No temp files left behind.
	entries, _ := os.ReadDir(filepath.Dir(reg.Path))
	if len(entries) != 1 {
		t.Errorf("dir has %d entries, want only projects.json", len(entries))
	}
}

func TestProjectFromDir_FindsOverride(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"docker-compose.yml", "docker-compose.override.yml"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := ProjectFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "docker-compose.yml"), filepath.Join(dir, "docker-compose.override.yml")}
	if !reflect.DeepEqual(p.ConfigFiles, want) || p.WorkingDir != dir {
		t.Errorf("got %+v, want files %v", p, want)
	}
}

func TestProjectFromDir_PrefersComposeYamlAndSanitizesName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My App.v2")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"docker-compose.yml", "compose.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := ProjectFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "myappv2" {
		t.Errorf("name = %q, want myappv2", p.Name)
	}
	if len(p.ConfigFiles) != 1 || filepath.Base(p.ConfigFiles[0]) != "compose.yaml" {
		t.Errorf("files = %v, want only compose.yaml", p.ConfigFiles)
	}
}

func TestProjectFromDir_NoComposeFile(t *testing.T) {
	if _, err := ProjectFromDir(t.TempDir()); err == nil {
		t.Fatal("want error for folder without compose file")
	}
}

// writeFiles creates the files (name → content) in dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Compose takes COMPOSE_PROJECT_NAME from the folder's .env before anything
// else; devutils must use the same name or it would drive another project.
func TestProjectFromDir_NameFromDotEnv(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".env":         "# comment\nPOSTGRES_DB=x\nCOMPOSE_PROJECT_NAME = \"Shop_Dev\"\n",
		"compose.yaml": "name: other\nservices: {}\n",
	})
	p, err := ProjectFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "shop_dev" {
		t.Errorf("name = %q, want shop_dev", p.Name)
	}
}

// Without .env, the top-level name: of the compose files wins (the override
// over the base); indented or commented "name:" lines are not it.
func TestProjectFromDir_NameFromComposeFile(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".env":         "POSTGRES_DB=x\n",
		"compose.yaml": "# name: commented\nname: 'blog' # the blog\nservices:\n  web:\n    name: nested\n",
	})
	p, err := ProjectFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "blog" {
		t.Errorf("name = %q, want blog", p.Name)
	}

	writeFiles(t, dir, map[string]string{"compose.override.yaml": "name: blog-dev\n"})
	if p, _ = ProjectFromDir(dir); p.Name != "blog-dev" {
		t.Errorf("with override: name = %q, want blog-dev", p.Name)
	}
}

// With neither, the folder name is used (sanitized), also when name: uses
// variables that only Compose can resolve.
func TestProjectFromDir_NameFallsBackToFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Site")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{"compose.yaml": "name: ${PROJECT}\nservices: {}\n"})
	p, err := ProjectFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "site" {
		t.Errorf("name = %q, want site", p.Name)
	}
}

// The CLI and the panel share these words; "bajado" is the spec's.
func TestProjectStateLabel(t *testing.T) {
	want := map[ProjectState]string{
		ProjectRunning: "en ejecución",
		ProjectPartial: "en ejecución parcial",
		ProjectStopped: "detenido",
		ProjectDown:    "bajado",
	}
	for s, w := range want {
		if got := ProjectStateLabel(s); got != w {
			t.Errorf("%s: got %q, want %q", s, got, w)
		}
	}
}
