package docker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Compose labels set by `docker compose` on every container it creates.
const (
	labelProject     = "com.docker.compose.project"
	labelWorkingDir  = "com.docker.compose.project.working_dir"
	labelConfigFiles = "com.docker.compose.project.config_files" // comma-separated
)

// ProjectState summarizes the containers of a Compose project.
type ProjectState string

// Known project states.
const (
	ProjectRunning ProjectState = "running" // every container is running
	ProjectPartial ProjectState = "partial" // some containers are running
	ProjectStopped ProjectState = "stopped" // containers exist but none is running
	ProjectDown    ProjectState = "down"    // no containers at all
)

// ProjectStateLabel returns the Spanish word for a project state, shared by
// the CLI and the panel. Unknown states come back as their raw value.
func ProjectStateLabel(s ProjectState) string {
	switch s {
	case ProjectRunning:
		return "en ejecución"
	case ProjectPartial:
		return "en ejecución parcial"
	case ProjectStopped:
		return "detenido"
	case ProjectDown:
		return "bajado"
	default:
		return string(s)
	}
}

// Project is a Compose project. It is part of the `--json` contract of
// `compose ls`.
type Project struct {
	Name        string       `json:"name"`
	WorkingDir  string       `json:"working_dir"`
	ConfigFiles []string     `json:"config_files"`
	State       ProjectState `json:"state"`
	Containers  []Container  `json:"containers"`
	Source      string       `json:"source"` // "labels" | "registry" | "config"
}

// GroupContainers splits containers into Compose projects (keyed by project
// label) and standalone containers that belong to none.
func GroupContainers(containers []Container) (projects map[string][]Container, standalone []Container) {
	projects = map[string][]Container{}
	for _, c := range containers {
		name := c.Labels[labelProject]
		if name == "" {
			name = c.Project
		}
		if name == "" {
			standalone = append(standalone, c)
			continue
		}
		projects[name] = append(projects[name], c)
	}
	return projects, standalone
}

// DiscoverProjects merges every known source of projects into one list sorted
// by name. A project seen in several sources keeps the richest one: labels
// (live containers) win over the registry, which wins over config. Projects
// that only come from the registry or config have no containers and are
// reported as "down", so they do not vanish once they are brought down.
func DiscoverProjects(containers []Container, reg []Project, cfg map[string]string) []Project {
	byName := map[string]Project{}

	grouped, _ := GroupContainers(containers)
	for name, cs := range grouped {
		p := Project{Name: name, Containers: cs, State: stateOf(cs), Source: "labels"}
		// All containers of a project carry the same labels; read the first.
		p.WorkingDir = cs[0].Labels[labelWorkingDir]
		if files := cs[0].Labels[labelConfigFiles]; files != "" {
			p.ConfigFiles = strings.Split(files, ",")
		}
		byName[name] = p
	}

	for _, r := range reg {
		if _, seen := byName[r.Name]; seen {
			continue
		}
		byName[r.Name] = Project{
			Name: r.Name, WorkingDir: r.WorkingDir, ConfigFiles: r.ConfigFiles,
			State: ProjectDown, Source: "registry",
		}
	}

	for name, dir := range cfg {
		if _, seen := byName[name]; seen {
			continue
		}
		// The config key is the project name even if the folder has a
		// different one. A folder without compose files is still listed:
		// the error surfaces when an action runs on it.
		p, err := ProjectFromDir(dir)
		if err != nil {
			p = Project{WorkingDir: dir}
		}
		p.Name, p.State, p.Source = name, ProjectDown, "config"
		byName[name] = p
	}

	out := make([]Project, 0, len(byName))
	for _, p := range byName {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// stateOf derives the project state from its (non-empty) container list.
func stateOf(cs []Container) ProjectState {
	if len(cs) == 0 {
		return ProjectDown
	}
	running := 0
	for _, c := range cs {
		if c.State == StateRunning {
			running++
		}
	}
	switch running {
	case 0:
		return ProjectStopped
	case len(cs):
		return ProjectRunning
	default:
		return ProjectPartial
	}
}

// composeFiles lists the base file names Compose looks for, in its priority
// order, each with the override file that goes with it.
var composeFiles = []struct{ base, override string }{
	{"compose.yaml", "compose.override.yaml"},
	{"compose.yml", "compose.override.yml"},
	{"docker-compose.yaml", "docker-compose.override.yaml"},
	{"docker-compose.yml", "docker-compose.override.yml"},
}

// ProjectFromDir builds a Project from a folder holding a compose file. The
// first compose file found is the base; its matching override is added when
// present. The name is the one Compose would use (see composeProjectName).
func ProjectFromDir(dir string) (Project, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Project{}, err
	}
	for _, cf := range composeFiles {
		base := filepath.Join(abs, cf.base)
		if !fileExists(base) {
			continue
		}
		files := []string{base}
		if override := filepath.Join(abs, cf.override); fileExists(override) {
			files = append(files, override)
		}
		return Project{
			Name: composeProjectName(abs, files), WorkingDir: abs,
			ConfigFiles: files, State: ProjectDown,
		}, nil
	}
	return Project{}, fmt.Errorf("no se encontró ningún archivo compose en %s", abs)
}

// composeProjectName picks the project name the way Compose does when run
// in dir without -p. devutils always passes -p, so a different name would
// make Compose create a second, parallel project (with new, empty named
// volumes) instead of driving the existing one. In order:
//
//  1. COMPOSE_PROJECT_NAME in dir/.env;
//  2. the top-level "name:" of the compose files (a later file, such as
//     the override, wins over the base);
//  3. the folder name.
//
// Whatever the source, the result is sanitized like Compose does. A value
// with ${...} variables cannot be resolved here, so it is skipped.
func composeProjectName(dir string, files []string) string {
	if name := dotEnvValue(filepath.Join(dir, ".env"), "COMPOSE_PROJECT_NAME"); usableName(name) {
		return sanitizeProjectName(name)
	}
	for i := len(files) - 1; i >= 0; i-- {
		if name := topLevelName(files[i]); usableName(name) {
			return sanitizeProjectName(name)
		}
	}
	return sanitizeProjectName(filepath.Base(dir))
}

// usableName reports whether a name read from a file can be used as is.
func usableName(name string) bool {
	return name != "" && !strings.Contains(name, "$") && sanitizeProjectName(name) != ""
}

// dotEnvValue returns the value of key in a .env file ("" when the file or
// the key is missing). It understands the common forms: comments, blank
// lines, "export KEY=value", spaces around "=" and quoted values.
func dotEnvValue(path, key string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	value := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if ok && strings.TrimSpace(k) == key {
			value = unquote(strings.TrimSpace(v)) // the last assignment wins
		}
	}
	return value
}

// topLevelName returns the top-level "name:" of a compose file, or "".
//
// It scans lines instead of parsing YAML: the only line that matters is an
// unindented "name: value", and a full YAML library would be a large
// dependency for that. Indented "name:" keys (inside services) and comments
// are ignored.
func topLevelName(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "name:")
		if !ok {
			continue
		}
		if i := strings.Index(rest, " #"); i >= 0 { // trailing comment
			rest = rest[:i]
		}
		return unquote(strings.TrimSpace(rest))
	}
	return ""
}

// unquote removes one pair of matching single or double quotes.
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// sanitizeProjectName follows Compose's rules: lowercase, only [a-z0-9_-],
// and the first character must be a letter or digit.
func sanitizeProjectName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return strings.TrimLeft(b.String(), "_-")
}

// Registry remembers projects between runs in a small JSON file, so a project
// that is down (no containers, hence no labels) can still be found.
type Registry struct{ Path string }

// registryEntry is what is persisted: only what is needed to find the
// project again, never its runtime state or containers.
type registryEntry struct {
	Name        string   `json:"name"`
	WorkingDir  string   `json:"working_dir"`
	ConfigFiles []string `json:"config_files"`
}

// DefaultRegistryPath returns <user cache dir>/devutils/projects.json.
func DefaultRegistryPath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "devutils", "projects.json"), nil
}

// Load reads the registry. A missing file is an empty registry, not an error.
func (r Registry) Load() ([]Project, error) {
	data, err := os.ReadFile(r.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []registryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("registro de proyectos dañado (%s): %w", r.Path, err)
	}
	ps := make([]Project, 0, len(entries))
	for _, e := range entries {
		ps = append(ps, Project{Name: e.Name, WorkingDir: e.WorkingDir, ConfigFiles: e.ConfigFiles, Source: "registry"})
	}
	return ps, nil
}

// Save writes the registry atomically: it writes a temp file next to the
// target and renames it, so a crash never leaves a half-written file.
func (r Registry) Save(ps []Project) error {
	entries := make([]registryEntry, 0, len(ps))
	for _, p := range ps {
		entries = append(entries, registryEntry{Name: p.Name, WorkingDir: p.WorkingDir, ConfigFiles: p.ConfigFiles})
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(r.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "projects-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), r.Path)
}
