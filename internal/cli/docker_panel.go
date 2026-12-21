package cli

import (
	"errors"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/exitcode"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/bmunoz-dev/devutils/internal/tui/dockerui"
)

// runPanel opens the interactive Docker panel. It makes sure the engine is
// up first (autostarting it like the other commands), then hands the
// terminal to Bubble Tea until the user quits.
func runPanel(deps Deps, cmd *cobra.Command) error {
	ctx := cmd.Context()
	e := newDockerEnv(deps, cmd)
	defer e.close()
	svc, err := e.ready(ctx)
	if err != nil {
		return err
	}
	comp, err := e.composeFor()
	if err != nil {
		return err
	}
	// A damaged registry only hides projects that are down: warn and go on.
	reg, err := comp.Registry.Load()
	if err != nil {
		e.printer.Errorf("aviso: %v\n", err)
	}

	noColor, _ := cmd.Flags().GetBool("no-color")
	panel := dockerui.NewPanel(dockerui.Deps{
		Svc:            svc,
		Compose:        comp,
		Runner:         e.runner,
		Shell:          e.cfg.UI.Shell,
		Registry:       reg,
		ConfigProjects: e.cfg.Compose.Projects,
		Refresh:        e.cfg.UI.RefreshInterval.Duration,
		Theme:          tui.NewTheme(e.cfg.UI.Theme, !noColor && e.printer.ColorEnabled()),
	})
	defer panel.Close() // stops the stats streams even if Run fails

	// With the context, Ctrl+C outside the panel (SIGINT) ends the program
	// too; the error then wraps context.Canceled, which exits with 130.
	_, err = tea.NewProgram(panel, tea.WithContext(ctx)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return exitcode.ErrInterrupted
	}
	return err
}
