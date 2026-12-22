package cli

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/bmunoz-dev/devutils/internal/tui/dockerui"
)

// runPanel opens the interactive Docker panel and hands the terminal to
// Bubble Tea until the user quits.
//
// If the engine is down and may be started, the program opens anyway on a
// wait screen that shows the start's progress and switches to the panel
// once the engine answers (or shows the error; q then exits with code 1).
// If it may not be started (--no-start or the config), the command fails
// before taking over the terminal, like every other command.
//
// fromMenu says the root menu opened it: esc then goes back there, which
// runPanel reports with toMenu.
func runPanel(deps Deps, cmd *cobra.Command, fromMenu bool) (toMenu bool, err error) {
	ctx := cmd.Context()
	e := newDockerEnv(deps, cmd)
	defer e.close()
	if err := e.connect(); err != nil {
		return false, err
	}
	engineUp := e.controller().Status(ctx) == docker.EngineRunning
	if !engineUp && !e.autostart() {
		// Fails with ErrEngineDown and how to start it (unless the engine
		// came up in the meantime).
		if err := e.controller().EnsureRunning(ctx, false); err != nil {
			return false, err
		}
		engineUp = true
	}

	comp, err := e.composeFor()
	if err != nil {
		return false, err
	}
	// A damaged registry only hides projects that are down: warn and go on.
	reg, err := comp.Registry.Load()
	if err != nil {
		e.printer.Errorf("aviso: %v\n", err)
	}

	noColor, _ := cmd.Flags().GetBool("no-color")
	panel := dockerui.NewPanel(dockerui.Deps{
		Svc:            e.svc,
		Compose:        comp,
		Runner:         e.runner,
		Shell:          e.cfg.UI.Shell,
		Registry:       reg,
		ConfigProjects: e.cfg.Compose.Projects,
		Refresh:        e.cfg.UI.RefreshInterval.Duration,
		Theme:          tui.NewTheme(e.cfg.UI.Theme, !noColor && e.printer.ColorEnabled()),
		FromMenu:       fromMenu,
	})
	defer panel.Close() // stops the stats streams even if Run fails

	var model tea.Model = panel
	var app *dockerui.App
	if !engineUp {
		app = dockerui.NewApp(panel, func(ctx context.Context, progress, warn func(string)) error {
			c := e.controller()
			c.Progress, c.Warn = progress, warn // to the wait screen instead of stderr
			return c.EnsureRunning(ctx, true)
		})
		defer app.Close()
		model = app
	}

	// With the context, Ctrl+C outside the panel (SIGINT) ends the program
	// too; the error then wraps context.Canceled, which exits with 130.
	_, err = tea.NewProgram(model, tea.WithContext(ctx)).Run()
	switch {
	case errors.Is(err, tea.ErrInterrupted):
		return false, exitcode.ErrInterrupted
	case err != nil:
		return false, err
	case app != nil:
		return panel.BackToMenu(), app.Err() // nil once the panel was shown
	}
	return panel.BackToMenu(), nil
}
