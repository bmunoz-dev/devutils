package docker

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeSettings(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDashboardOpensOnStart(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		content string // "" means the file does not exist
		want    bool
	}{
		{"key missing: Desktop opens the dashboard", `{"AutoStart": false}`, true},
		{"disabled", `{"OpenUIOnStartupDisabled": true}`, false},
		{"explicitly enabled", `{"OpenUIOnStartupDisabled": false}`, true},
		{"old settings.json spelling", `{"openUIOnStartupDisabled": true}`, false},
		{"unreadable JSON: do not guess", `{not json`, false},
		{"no file: do not guess", "", false},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "missing.json")
			if tc.content != "" {
				path = writeSettings(t, dir, "s"+string(rune('a'+i))+".json", tc.content)
			}
			if got := DashboardOpensOnStart([]string{path}); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDashboardOpensOnStart_FirstExistingFileDecides(t *testing.T) {
	dir := t.TempDir()
	newer := writeSettings(t, dir, "settings-store.json", `{"OpenUIOnStartupDisabled": true}`)
	older := writeSettings(t, dir, "settings.json", `{}`)
	missing := filepath.Join(dir, "nope.json")
	if DashboardOpensOnStart([]string{missing, newer, older}) {
		t.Fatal("settings-store.json says disabled; the older file must not override it")
	}
}

func TestDesktopSettingsFiles(t *testing.T) {
	got := DesktopSettingsFiles("linux", "/home/u", "")
	want := []string{
		filepath.Join("/home/u", ".docker", "desktop", "settings-store.json"),
		filepath.Join("/home/u", ".docker", "desktop", "settings.json"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("linux: got %v, want %v", got, want)
	}
	got = DesktopSettingsFiles("windows", `C:\Users\u`, `C:\Users\u\AppData\Roaming`)
	want = []string{
		filepath.Join(`C:\Users\u\AppData\Roaming`, "Docker", "settings-store.json"),
		filepath.Join(`C:\Users\u\AppData\Roaming`, "Docker", "settings.json"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("windows: got %v, want %v", got, want)
	}
	if got := DesktopSettingsFiles("windows", `C:\Users\u`, ""); got != nil {
		t.Fatalf("windows without APPDATA: got %v, want nil", got)
	}
}
