package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/config"
	"github.com/bmunoz-dev/devutils/internal/markdown"
	"github.com/bmunoz-dev/devutils/internal/markdown/preview"
)

// newMarkdownViewCmd builds `markdown view`.
func newMarkdownViewCmd(deps Deps) *cobra.Command {
	var (
		page   pageFlags
		noOpen bool
	)
	cmd := &cobra.Command{
		Use:   "view [archivo]",
		Short: "Muestra un documento en el navegador y lo actualiza al guardar",
		Long: "Muestra un documento en el navegador, igual que quedaría exportado, y lo actualiza cada vez que lo guardas.\n\n" +
			"Solo se puede ver desde este equipo, y dura hasta que pulses ctrl+c. Sin archivo, en una terminal, abre un buscador para elegirlo.",
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return completeDocuments(cmd, args, toComplete)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			e := newMarkdownEnv(deps, cmd)
			switch {
			case e.json:
				return usageErrorf("«%s» no admite --json", cmd.CommandPath())
			case len(args) > 1:
				return usageErrorf("«%s» acepta un solo archivo", cmd.CommandPath())
			case len(args) == 0 && !isTTY(deps):
				return usageErrorf("«%s» necesita un archivo", cmd.CommandPath())
			}
			cfg, err := config.Load(deps.ConfigPath, deps.Env)
			if err != nil {
				return err
			}
			if len(args) == 0 {
				file, err := pickDocument(deps, cmd)
				if err != nil {
					return err
				}
				args = []string{file}
			}
			src, err := markdown.OpenSource(args[0], page.root)
			if err != nil {
				return err
			}
			server, err := preview.New(preview.Config{})
			if err != nil {
				return err
			}
			defer server.Close()
			address := server.Open(src, page.options(cfg))
			fmt.Fprintln(e.printer.Out(), address)
			e.info("Viendo %s: se actualiza al guardar. Pulsa ctrl+c para terminar.", args[0])
			if !noOpen {
				e.open(address)
			}
			// Ctrl+C cancels the context. Here it is the normal way to end,
			// not an interruption, so there is no error.
			<-cmd.Context().Done()
			return nil
		},
	}
	page.add(cmd)
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "no abre el navegador, solo muestra la dirección")
	return cmd
}
