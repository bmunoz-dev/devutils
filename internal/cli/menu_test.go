package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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

func TestMenuItems_Markdown(t *testing.T) {
	for _, item := range menuItems() {
		if item.ID == menuMarkdown {
			if !item.Enabled || !slices.Equal(item.Shortcuts, []string{"mhtml", "mview"}) {
				t.Errorf("got %+v", item)
			}
			return
		}
	}
	t.Error("the menu has no Markdown")
}

func TestMenuArt_OffInTextConsole(t *testing.T) {
	for term, want := range map[string]bool{"xterm-256color": true, "": true, "linux": false, "dumb": false} {
		if got := menuArt(func(string) string { return term }); got != want {
			t.Errorf("menuArt(TERM=%q) = %v, want %v", term, got, want)
		}
	}
}

// Going back from a utility shows the menu again, with that utility
// highlighted; quitting it ends the loop.
func TestMenuLoop(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name   string
		picks  []string // what the user chooses each time the menu is shown
		backs  []bool   // whether each opened utility goes back to the menu
		err    error    // returned by the last opened utility
		lasts  []string // entry highlighted each time the menu is shown
		opened int
	}{
		{"quit the menu", []string{""}, nil, nil, []string{""}, 0},
		{"quit the utility", []string{"docker"}, []bool{false}, nil, []string{""}, 1},
		{"back, then quit the menu", []string{"docker", ""}, []bool{true}, nil, []string{"", "docker"}, 1},
		{"back, open again, quit", []string{"docker", "docker"}, []bool{true, false}, nil, []string{"", "docker"}, 2},
		{"the utility fails", []string{"docker"}, []bool{false}, boom, []string{""}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lasts []string
			opened := 0
			err := menuLoop(
				func(last string) (string, error) {
					lasts = append(lasts, last)
					return tc.picks[len(lasts)-1], nil
				},
				func(string) (bool, error) {
					opened++
					if opened == len(tc.backs) {
						return tc.backs[opened-1], tc.err
					}
					return tc.backs[opened-1], nil
				})
			if !errors.Is(err, tc.err) || !slices.Equal(lasts, tc.lasts) || opened != tc.opened {
				t.Errorf("err = %v, menus = %q, opened = %d; want %v, %q, %d", err, lasts, opened, tc.err, tc.lasts, tc.opened)
			}
		})
	}
}
