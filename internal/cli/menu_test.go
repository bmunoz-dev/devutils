package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The menu reads the config like the panel does: the theme comes from
// ui.theme, so a config that cannot be read is reported, not ignored.
func TestMenuTheme_ReadsConfig(t *testing.T) {
	h := newHarness(t)
	if _, err := menuTheme(h.deps, false); err != nil {
		t.Fatalf("missing config means defaults: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(bad, []byte("[ui\ntheme = \"default\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.deps.ConfigPath = bad
	if _, err := menuTheme(h.deps, false); err == nil || !strings.Contains(err.Error(), "config") {
		t.Errorf("err = %v, want a config error", err)
	}
}
