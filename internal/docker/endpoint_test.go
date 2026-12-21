package docker

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// envMap turns a map into the lookup function ResolveEndpoint expects.
func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// writeContext creates <dir>/contexts/meta/<sha256(name)>/meta.json.
func writeContext(t *testing.T, dir, name, meta string) {
	t.Helper()
	sum := sha256.Sum256([]byte(name))
	metaDir := filepath.Join(dir, "contexts", "meta", hex.EncodeToString(sum[:]))
	if err := os.MkdirAll(metaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(metaDir, "meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const desktopMeta = `{"Name":"desktop-linux","Metadata":{"Description":"Docker Desktop"},"Endpoints":{"docker":{"Host":"unix:///home/u/.docker/desktop/docker.sock"}}}`

func TestResolve_EnvWins(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"currentContext":"desktop-linux"}`)
	writeContext(t, dir, "desktop-linux", desktopMeta)

	ep, err := ResolveEndpoint(envMap(map[string]string{"DOCKER_HOST": "tcp://x:2375"}), dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if ep.Host != "tcp://x:2375" || ep.Source != "env" || ep.IsDesktop || ep.ContextName != "" {
		t.Fatalf("unexpected endpoint: %+v", ep)
	}
}

func TestResolve_ActiveContext(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"currentContext":"desktop-linux"}`)
	writeContext(t, dir, "desktop-linux", desktopMeta)

	ep, err := ResolveEndpoint(envMap(nil), dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	want := Endpoint{
		Host:        "unix:///home/u/.docker/desktop/docker.sock",
		ContextName: "desktop-linux",
		Source:      "context",
		IsDesktop:   true,
	}
	if ep != want {
		t.Fatalf("got %+v, want %+v", ep, want)
	}
}

func TestResolve_DesktopByDescription(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"currentContext":"mine"}`)
	writeContext(t, dir, "mine", `{"Metadata":{"Description":"Docker Desktop"},"Endpoints":{"docker":{"Host":"unix:///a.sock"}}}`)

	ep, err := ResolveEndpoint(envMap(nil), dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if !ep.IsDesktop {
		t.Fatalf("expected IsDesktop: %+v", ep)
	}
}

func TestResolve_NonDesktopContext(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"currentContext":"remote"}`)
	writeContext(t, dir, "remote", `{"Endpoints":{"docker":{"Host":"ssh://u@h"}}}`)

	ep, err := ResolveEndpoint(envMap(nil), dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if ep.IsDesktop || ep.Host != "ssh://u@h" {
		t.Fatalf("unexpected endpoint: %+v", ep)
	}
}

func TestResolve_DockerContextEnvOverridesConfig(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"currentContext":"desktop-linux"}`)
	writeContext(t, dir, "desktop-linux", desktopMeta)
	writeContext(t, dir, "other", `{"Endpoints":{"docker":{"Host":"tcp://other:2376"}}}`)

	ep, err := ResolveEndpoint(envMap(map[string]string{"DOCKER_CONTEXT": "other"}), dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if ep.Host != "tcp://other:2376" || ep.ContextName != "other" || ep.Source != "context" {
		t.Fatalf("unexpected endpoint: %+v", ep)
	}
}

func TestResolve_DefaultLinux(t *testing.T) {
	ep, err := ResolveEndpoint(envMap(nil), t.TempDir(), "linux")
	if err != nil {
		t.Fatal(err)
	}
	if ep.Host != "unix:///var/run/docker.sock" || ep.Source != "default" || ep.ContextName != "" {
		t.Fatalf("unexpected endpoint: %+v", ep)
	}
}

func TestResolve_DefaultWindows(t *testing.T) {
	ep, err := ResolveEndpoint(envMap(nil), t.TempDir(), "windows")
	if err != nil {
		t.Fatal(err)
	}
	if ep.Host != "npipe:////./pipe/docker_engine" || ep.Source != "default" {
		t.Fatalf("unexpected endpoint: %+v", ep)
	}
}

func TestResolve_ContextNamedDefaultUsesPlatformDefault(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"currentContext":"default"}`)
	ep, err := ResolveEndpoint(envMap(nil), dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if ep.Source != "default" || ep.Host != "unix:///var/run/docker.sock" || ep.ContextName != "" {
		t.Fatalf("unexpected endpoint: %+v", ep)
	}
}

func TestResolve_MissingMetaIsError(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"currentContext":"x"}`)
	_, err := ResolveEndpoint(envMap(nil), dir, "linux")
	if err == nil || !strings.Contains(err.Error(), "contexto de Docker «x» no encontrado") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestResolve_MalformedConfigIsError(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{not json`)
	_, err := ResolveEndpoint(envMap(nil), dir, "linux")
	if err == nil || !strings.Contains(err.Error(), "config.json") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestResolve_MissingConfigIsNotError(t *testing.T) {
	// The temp dir has no config.json at all.
	if _, err := ResolveEndpoint(envMap(nil), t.TempDir(), "linux"); err != nil {
		t.Fatal(err)
	}
}

func TestResolve_ContextWithoutHostIsError(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, `{"currentContext":"empty"}`)
	writeContext(t, dir, "empty", `{"Endpoints":{}}`)
	_, err := ResolveEndpoint(envMap(nil), dir, "linux")
	if err == nil || !strings.Contains(err.Error(), "«empty»") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDefaultDockerConfigDir(t *testing.T) {
	got := DefaultDockerConfigDir(envMap(map[string]string{"DOCKER_CONFIG": "/custom"}))
	if got != "/custom" {
		t.Fatalf("got %q", got)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	if got := DefaultDockerConfigDir(envMap(nil)); got != filepath.Join(home, ".docker") {
		t.Fatalf("got %q", got)
	}
}

func TestCLIEnv(t *testing.T) {
	got := Endpoint{Host: "unix:///a.sock"}.CLIEnv()
	if len(got) != 1 || got[0] != "DOCKER_HOST=unix:///a.sock" {
		t.Fatalf("got %v", got)
	}
}
