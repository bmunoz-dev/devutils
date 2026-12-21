package docker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Endpoint sources reported in Endpoint.Source.
const (
	SourceEnv     = "env"
	SourceContext = "context"
	SourceDefault = "default"
)

// Endpoint says which Docker engine socket to talk to and where that
// decision came from.
type Endpoint struct {
	Host        string // e.g. unix:///home/u/.docker/desktop/docker.sock or npipe:////./pipe/dockerDesktopLinuxEngine
	ContextName string // "" when from DOCKER_HOST or the platform default
	Source      string // "env" | "context" | "default"
	IsDesktop   bool   // context name starts with "desktop-" or its description is "Docker Desktop"
}

// ResolveEndpoint decides which engine to use. The Moby SDK does not read the
// active Docker context by itself, so we replicate what the docker CLI does:
//
//  1. DOCKER_HOST wins.
//  2. Otherwise the context named by DOCKER_CONTEXT, or by "currentContext"
//     in <dockerConfigDir>/config.json, is looked up in its meta.json.
//  3. Otherwise (or for the context "default") the platform's standard socket.
//
// env is injected (instead of calling os.Getenv) so tests stay hermetic.
func ResolveEndpoint(env func(string) string, dockerConfigDir string, goos string) (Endpoint, error) {
	if host := env("DOCKER_HOST"); host != "" {
		return Endpoint{Host: host, Source: SourceEnv}, nil
	}

	name := env("DOCKER_CONTEXT")
	if name == "" {
		var err error
		if name, err = currentContext(dockerConfigDir); err != nil {
			return Endpoint{}, err
		}
	}
	if name == "" || name == "default" {
		return platformDefault(goos), nil
	}

	meta, err := readContextMeta(dockerConfigDir, name)
	if err != nil {
		return Endpoint{}, err
	}
	return Endpoint{
		Host:        meta.Endpoints.Docker.Host,
		ContextName: name,
		Source:      SourceContext,
		IsDesktop:   strings.HasPrefix(name, "desktop-") || meta.Metadata.Description == "Docker Desktop",
	}, nil
}

// DefaultDockerConfigDir returns $DOCKER_CONFIG, or ~/.docker when unset.
func DefaultDockerConfigDir(env func(string) string) string {
	if dir := env("DOCKER_CONFIG"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".docker"
	}
	return filepath.Join(home, ".docker")
}

// CLIEnv returns the environment entries to append to every docker CLI
// invocation. Pinning DOCKER_HOST to the host we resolved makes the SDK and
// the CLI hit the same engine, even if the user switches their active Docker
// context while devutils is running.
func (e Endpoint) CLIEnv() []string {
	return []string{"DOCKER_HOST=" + e.Host}
}

// platformDefault is the engine the docker CLI uses with no context. On
// Windows, Docker Desktop serves docker_engine as well.
func platformDefault(goos string) Endpoint {
	host := "unix:///var/run/docker.sock"
	if goos == "windows" {
		host = "npipe:////./pipe/docker_engine"
	}
	return Endpoint{Host: host, Source: SourceDefault}
}

// currentContext reads "currentContext" from config.json. A missing or
// unreadable file means "no current context"; only malformed JSON is an error.
func currentContext(dir string) (string, error) {
	path := filepath.Join(dir, "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil
	}
	var cfg struct {
		CurrentContext string `json:"currentContext"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return "", fmt.Errorf("el archivo %s no es un JSON válido: %w", path, err)
	}
	return cfg.CurrentContext, nil
}

// contextMeta is the subset of a context's meta.json that we need.
type contextMeta struct {
	Metadata struct {
		Description string
	}
	Endpoints struct {
		Docker struct {
			Host string
		} `json:"docker"`
	}
}

// readContextMeta loads <dir>/contexts/meta/<sha256 hex of name>/meta.json,
// the layout the docker CLI uses to store contexts.
func readContextMeta(dir, name string) (contextMeta, error) {
	var meta contextMeta
	sum := sha256.Sum256([]byte(name))
	path := filepath.Join(dir, "contexts", "meta", hex.EncodeToString(sum[:]), "meta.json")

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return meta, fmt.Errorf("contexto de Docker «%s» no encontrado (se buscó en %s)", name, path)
	}
	if err != nil {
		return meta, fmt.Errorf("no se pudo leer el contexto de Docker «%s»: %w", name, err)
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return meta, fmt.Errorf("el contexto de Docker «%s» tiene un meta.json inválido (%s): %w", name, path, err)
	}
	if meta.Endpoints.Docker.Host == "" {
		return meta, fmt.Errorf("el contexto de Docker «%s» no define un endpoint de Docker", name)
	}
	return meta, nil
}
