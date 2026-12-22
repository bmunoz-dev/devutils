package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// noEnv is an environment lookup that has no variables set.
func noEnv(string) string { return "" }

// envFrom builds an environment lookup backed by a map.
func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad_MissingFileReturnsDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.toml"), noEnv)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Engine.Autostart {
		t.Error("Autostart should default to true")
	}
	if cfg.UI.RefreshInterval.Duration != time.Second {
		t.Errorf("RefreshInterval = %v, want 1s", cfg.UI.RefreshInterval)
	}
	if cfg.UI.Theme != "default" {
		t.Errorf("Theme = %q, want default", cfg.UI.Theme)
	}
}

func TestLoad_FileOverridesDefaults(t *testing.T) {
	path := writeConfig(t, `
[engine]
autostart = false

[compose.projects]
odoo = "/srv/odoo"

[ui]
refresh_interval = "2s"
theme = "dark"
shell = "zsh"
`)
	cfg, err := Load(path, noEnv)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Engine.Autostart {
		t.Error("Autostart should be false")
	}
	if got := cfg.Compose.Projects["odoo"]; got != "/srv/odoo" {
		t.Errorf("odoo project = %q", got)
	}
	if cfg.UI.RefreshInterval.Duration != 2*time.Second {
		t.Errorf("RefreshInterval = %v, want 2s", cfg.UI.RefreshInterval)
	}
	if cfg.UI.Theme != "dark" || cfg.UI.Shell != "zsh" {
		t.Errorf("theme/shell = %q/%q", cfg.UI.Theme, cfg.UI.Shell)
	}
}

func TestLoad_PartialFileKeepsOtherDefaults(t *testing.T) {
	cfg, err := Load(writeConfig(t, "[ui]\ntheme = \"dark\"\n"), noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Engine.Autostart || cfg.UI.RefreshInterval.Duration != time.Second {
		t.Errorf("defaults lost: %+v", cfg)
	}
}

func TestLoad_EnvOverridesFile(t *testing.T) {
	path := writeConfig(t, "[engine]\nautostart = false\n[ui]\nrefresh_interval = \"2s\"\n")
	cfg, err := Load(path, envFrom(map[string]string{
		"DEVUTILS_ENGINE_AUTOSTART":    "true",
		"DEVUTILS_UI_REFRESH_INTERVAL": "500ms",
		"DEVUTILS_UI_THEME":            "light",
		"DEVUTILS_UI_SHELL":            "sh",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Engine.Autostart {
		t.Error("env should set Autostart=true")
	}
	if cfg.UI.RefreshInterval.Duration != 500*time.Millisecond {
		t.Errorf("RefreshInterval = %v, want 500ms", cfg.UI.RefreshInterval)
	}
	if cfg.UI.Theme != "light" || cfg.UI.Shell != "sh" {
		t.Errorf("theme/shell = %q/%q", cfg.UI.Theme, cfg.UI.Shell)
	}
}

func TestLoad_InvalidTOMLMentionsPath(t *testing.T) {
	path := writeConfig(t, "[engine\nautostart = ")
	_, err := Load(path, noEnv)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("error should mention %q, got %v", path, err)
	}
}

func TestLoad_InvalidEnvNamesVariable(t *testing.T) {
	for name, val := range map[string]string{
		"DEVUTILS_ENGINE_AUTOSTART":    "maybe",
		"DEVUTILS_UI_REFRESH_INTERVAL": "soon",
	} {
		_, err := Load(filepath.Join(t.TempDir(), "x.toml"), envFrom(map[string]string{name: val}))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: error should name the variable, got %v", name, err)
		}
	}
}

func TestLoad_InvalidDurationInFile(t *testing.T) {
	_, err := Load(writeConfig(t, "[ui]\nrefresh_interval = \"soon\"\n"), noEnv)
	if err == nil {
		t.Fatal("expected error for bad duration")
	}
}

func TestLoad_NonPositiveIntervalRejected(t *testing.T) {
	_, err := Load(writeConfig(t, "[ui]\nrefresh_interval = \"0s\"\n"), noEnv)
	if err == nil {
		t.Fatal("expected error for zero interval")
	}
}

func TestLoad_MarkdownAuthor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[markdown]\nauthor = \"Ana\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for env, want := range map[string]string{"": "Ana", "Luis": "Luis"} {
		cfg, err := Load(path, func(k string) string {
			if k == "DEVUTILS_MARKDOWN_AUTHOR" {
				return env
			}
			return ""
		})
		if err != nil || cfg.Markdown.Author != want {
			t.Errorf("env %q: author = %q, %v; want %q", env, cfg.Markdown.Author, err, want)
		}
	}
}
