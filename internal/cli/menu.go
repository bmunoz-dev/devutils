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

// IDs of the menu entries that do something today.
const (
	menuDocker   = "docker"
	menuMarkdown = "markdown"
)

// menuItems lists the utilities shown by the root menu. The disabled ones are
// announced so the user knows what is coming.
func menuItems() []tui.MenuItem {
	return []tui.MenuItem{
		{ID: menuDocker, Title: "Docker", Desc: "Contenedores, imágenes, Compose y el motor", Enabled: true,
			Shortcuts: []string{"dps", "dlog", "dup", "dclean"}},
		{ID: menuMarkdown, Title: "Markdown → HTML", Desc: "Lee documentos en el navegador y los exporta", Enabled: true,
			Shortcuts: []string{"mhtml", "mview"}},
		{ID: "tests", Title: "Generador de tests", Desc: "Crea esqueletos de pruebas"},
		{ID: "perf", Title: "Monitor de rendimiento", Desc: "CPU, memoria y disco en vivo"},
		{ID: "logs", Title: "Analizador de logs", Desc: "Filtra y resume archivos de log"},
	}
}

// runMenu shows the root menu and runs the chosen utility, which can come
// back to the menu. Quitting the menu without choosing anything is not an
// error.
func runMenu(deps Deps, cmd *cobra.Command) error {
	noColor, _ := cmd.Flags().GetBool("no-color")
	color := !noColor && output.NewWithEnv(deps.Stdout, deps.Stderr, deps.Env).ColorEnabled()
	theme, err := menuTheme(deps, color)
	if err != nil {
		return err
	}
	pick := func(last string) (string, error) {
		final, err := tea.NewProgram(
			tui.NewMenu(menuItems(), theme, menuArt(deps.Env)).Highlight(last),
			tea.WithContext(cmd.Context()),
		).Run()
		switch {
		case errors.Is(err, tea.ErrInterrupted):
			return "", exitcode.ErrInterrupted
		case err != nil:
			return "", err
		}
		menu, _ := final.(tui.Menu)
		return menu.Selected(), nil
	}
	open := func(id string) (bool, error) {
		switch id {
		case menuDocker:
			return runPanel(deps, cmd, true)
		case menuMarkdown:
			return runMarkdown(deps, cmd, "", true)
		}
		return false, nil
	}
	return menuLoop(pick, open)
}

// menuLoop alternates between the menu and the utilities until the user quits
// one of them. Each screen is its own Bubble Tea program, so a utility only
// has to say whether it wants the menu back; it knows nothing else about it.
//
// pick shows the menu with the entry last highlighted and returns the chosen
// one ("" if none); open runs it and returns true to go back to the menu.
func menuLoop(pick func(last string) (string, error), open func(id string) (toMenu bool, err error)) error {
	last := ""
	for {
		id, err := pick(last)
		if err != nil || id == "" {
			return err
		}
		toMenu, err := open(id)
		if err != nil || !toMenu {
			return err
		}
		last = id
	}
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
