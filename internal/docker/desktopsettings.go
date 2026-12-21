package docker

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// DashboardHint warns that Docker Desktop is about to open its window and
// says how to stop that. Docker Desktop opens its Dashboard on every start
// unless "Open Docker Dashboard when Docker Desktop starts" is unchecked,
// whoever starts it; devutils only reads that setting, it never changes
// another program's configuration.
const DashboardHint = "Docker Desktop abrirá su ventana. Para que no lo haga, desmarca " +
	"«Open Docker Dashboard when Docker Desktop starts» en Settings → General."

// DesktopSettingsFiles lists the files where Docker Desktop keeps its
// settings, newest format first: settings-store.json (Docker Desktop 4.35
// and later) and settings.json (older versions). home is the user's home
// folder and appData is %APPDATA% (only used on Windows). It returns nil
// when the folder cannot be known.
func DesktopSettingsFiles(goos, home, appData string) []string {
	var dir string
	switch goos {
	case "windows":
		if appData == "" {
			return nil
		}
		dir = filepath.Join(appData, "Docker")
	case "darwin":
		dir = filepath.Join(home, "Library", "Group Containers", "group.com.docker")
	default:
		dir = filepath.Join(home, ".docker", "desktop")
	}
	if home == "" && goos != "windows" {
		return nil
	}
	return []string{
		filepath.Join(dir, "settings-store.json"),
		filepath.Join(dir, "settings.json"),
	}
}

// DashboardOpensOnStart reports whether Docker Desktop will open its window
// when it starts. The first file of files that exists decides: the window
// opens unless its OpenUIOnStartupDisabled setting (openUIOnStartupDisabled
// in the old settings.json) is true. With no readable file it returns
// false: when devutils cannot tell, it does not warn.
func DashboardOpensOnStart(files []string) bool {
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			continue // not this one; try the older format
		}
		var settings map[string]any
		if json.Unmarshal(data, &settings) != nil {
			return false
		}
		for _, key := range []string{"OpenUIOnStartupDisabled", "openUIOnStartupDisabled"} {
			if v, ok := settings[key]; ok {
				disabled, _ := v.(bool)
				return !disabled
			}
		}
		return true // the setting was never changed: Docker Desktop's default is to open
	}
	return false
}
