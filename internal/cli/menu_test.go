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

// The commands announced in the menu must exist at the root.
func TestMenuItems_ShortcutsExist(t *testing.T) {
	root := NewRootCmd(newHarness(t).deps)
	for _, item := range menuItems() {
		for _, name := range item.Shortcuts {
			if cmd, _, err := root.Find([]string{name}); err != nil || cmd == root {
				t.Errorf("%s announces %q, which is not a command", item.Title, name)
			}
		}
	}
}

func TestMenuArt_OffInTextConsole(t *testing.T) {
	for term, want := range map[string]bool{"xterm-256color": true, "": true, "linux": false, "dumb": false} {
		if got := menuArt(func(string) string { return term }); got != want {
			t.Errorf("menuArt(TERM=%q) = %v, want %v", term, got, want)
		}
	}
}
