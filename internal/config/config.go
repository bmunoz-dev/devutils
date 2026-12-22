// Package config loads devutils settings with the precedence
// flags > environment > config file > defaults. Flags are applied by the CLI
// layer on top of the Config returned here.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Config is the full devutils configuration.
type Config struct {
	Engine   EngineConfig   `toml:"engine"`
	Compose  ComposeConfig  `toml:"compose"`
	UI       UIConfig       `toml:"ui"`
	Markdown MarkdownConfig `toml:"markdown"`
}

// EngineConfig controls how devutils talks to the Docker engine.
type EngineConfig struct {
	// Autostart starts Docker Desktop/the engine when it is not running.
	Autostart bool `toml:"autostart"`
}

// ComposeConfig holds Compose-related settings.
type ComposeConfig struct {
	// Projects maps a project name to its folder.
	Projects map[string]string `toml:"projects"`
}

// UIConfig holds settings for the interactive panel.
type UIConfig struct {
	RefreshInterval Duration `toml:"refresh_interval"`
	Theme           string   `toml:"theme"`
	// Shell used by "exec"; empty means auto-detect (bash, then sh).
	Shell string `toml:"shell"`
}

// MarkdownConfig holds settings for the Markdown utility.
type MarkdownConfig struct {
	// Author signs the documents exported with --entrega.
	Author string `toml:"author"`
}

// Duration wraps time.Duration so it is written in TOML as text such as "2s".
type Duration struct{ time.Duration }

// UnmarshalText parses values like "500ms" or "2s".
func (d *Duration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	if err != nil {
		return fmt.Errorf("duración inválida %q (ejemplos: 500ms, 2s)", text)
	}
	d.Duration = parsed
	return nil
}

// MarshalText writes the duration in the same text form it is read.
func (d Duration) MarshalText() ([]byte, error) {
	return []byte(d.Duration.String()), nil
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Engine:  EngineConfig{Autostart: true},
		Compose: ComposeConfig{Projects: map[string]string{}},
		UI: UIConfig{
			RefreshInterval: Duration{time.Second},
			Theme:           "default",
		},
	}
}

// DefaultPath returns <user config dir>/devutils/config.toml.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no se pudo determinar la carpeta de configuración: %w", err)
	}
	return filepath.Join(dir, "devutils", "config.toml"), nil
}

// Load reads the config file at path (a missing file is not an error), then
// applies DEVUTILS_* environment overrides read through env (os.Getenv in
// production, a fake in tests).
func Load(path string, env func(string) string) (Config, error) {
	cfg := Default()

	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// No file: keep defaults.
	case err != nil:
		return Config{}, fmt.Errorf("no se pudo leer %s: %w", path, err)
	default:
		// Decoding into a pre-filled struct keeps defaults for absent keys.
		if err := toml.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("archivo de configuración inválido %s: %w", path, err)
		}
	}

	if err := applyEnv(&cfg, env); err != nil {
		return Config{}, err
	}
	if cfg.UI.RefreshInterval.Duration <= 0 {
		return Config{}, fmt.Errorf("ui.refresh_interval debe ser mayor que cero (valor: %s)", cfg.UI.RefreshInterval.Duration)
	}
	return cfg, nil
}

// applyEnv overrides cfg with the supported DEVUTILS_* variables.
func applyEnv(cfg *Config, env func(string) string) error {
	if v := env("DEVUTILS_ENGINE_AUTOSTART"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("DEVUTILS_ENGINE_AUTOSTART inválida %q: use true o false", v)
		}
		cfg.Engine.Autostart = b
	}
	if v := env("DEVUTILS_UI_REFRESH_INTERVAL"); v != "" {
		var d Duration
		if err := d.UnmarshalText([]byte(v)); err != nil {
			return fmt.Errorf("DEVUTILS_UI_REFRESH_INTERVAL: %w", err)
		}
		cfg.UI.RefreshInterval = d
	}
	if v := env("DEVUTILS_UI_THEME"); v != "" {
		cfg.UI.Theme = v
	}
	if v := env("DEVUTILS_UI_SHELL"); v != "" {
		cfg.UI.Shell = v
	}
	if v := env("DEVUTILS_MARKDOWN_AUTHOR"); v != "" {
		cfg.Markdown.Author = v
	}
	return nil
}
