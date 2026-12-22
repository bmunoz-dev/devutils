package cli

import (
	"errors"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/config"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
	"github.com/bmunoz-dev/devutils/internal/output"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// Menu entry IDs. Only menuDocker does something today.
const menuDocker = "docker"

// menuItems lists the utilities shown by the root menu. The disabled ones are
// announced so the user knows what is coming.
func menuItems() []tui.MenuItem {
	return []tui.MenuItem{
		{ID: menuDocker, Title: "Docker", Desc: "Contenedores, imágenes, Compose y el motor", Enabled: true,
			Shortcuts: []string{"dps", "dlog", "dup", "dclean"}},
		{ID: "markdown", Title: "Markdown → HTML", Desc: "Convierte documentos Markdown a HTML"},
		{ID: "tests", Title: "Generador de tests", Desc: "Crea esqueletos de pruebas"},
		{ID: "perf", Title: "Monitor de rendimiento", Desc: "CPU, memoria y disco en vivo"},
		{ID: "logs", Title: "Analizador de logs", Desc: "Filtra y resume archivos de log"},
	}
}

// runMenu shows the root menu and runs the chosen utility. Quitting the menu
// without choosing anything is not an error.
func runMenu(deps Deps, cmd *cobra.Command) error {
	noColor, _ := cmd.Flags().GetBool("no-color")
	color := !noColor && output.NewWithEnv(deps.Stdout, deps.Stderr, deps.Env).ColorEnabled()
	theme, err := menuTheme(deps, color)
	if err != nil {
		return err
	}
	final, err := tea.NewProgram(
		tui.NewMenu(menuItems(), theme, menuArt(deps.Env)),
		tea.WithContext(cmd.Context()),
	).Run()
	switch {
	case errors.Is(err, tea.ErrInterrupted):
		return exitcode.ErrInterrupted
	case err != nil:
		return err
	}
	if menu, ok := final.(tui.Menu); ok && menu.Selected() == menuDocker {
		return runPanel(deps, cmd)
	}
	return nil
}

// menuTheme builds the theme named by ui.theme in the config, like the
// panel does, so both screens look the same.
func menuTheme(deps Deps, color bool) (tui.Theme, error) {
	cfg, err := config.Load(deps.ConfigPath, deps.Env)
	if err != nil {
		return tui.Theme{}, err
	}
	return tui.NewTheme(cfg.UI.Theme, color), nil
}

// menuArt tells whether the terminal can show the drawings of the menu. The
// Linux text console (TERM=linux) has no braille characters in its font.
func menuArt(env func(string) string) bool {
	term := env("TERM")
	return term != "linux" && term != "dumb"
}
