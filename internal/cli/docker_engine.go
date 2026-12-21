package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

func newEngineCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "engine",
		Short: "Consulta, inicia o detiene el motor de Docker",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageErrorf("comando desconocido «%s» para «%s»", args[0], cmd.CommandPath())
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "status",
			Short: "Muestra si el motor está corriendo y a qué socket se conecta",
			Args:  noArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				e := newDockerEnv(deps, cmd)
				defer e.close()
				if err := e.connect(); err != nil {
					return err
				}
				status := e.controller().Status(cmd.Context())
				if e.json {
					return e.printer.JSON(map[string]string{
						"status":  string(status),
						"host":    e.endpoint.Host,
						"context": e.endpoint.ContextName,
					})
				}
				out := e.printer.Out()
				fmt.Fprintln(out, engineStatusText(status))
				fmt.Fprintf(out, "socket: %s\n", e.endpoint.Host)
				if e.endpoint.ContextName != "" {
					fmt.Fprintf(out, "contexto: %s\n", e.endpoint.ContextName)
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "start",
			Short: "Inicia el motor de Docker (ignora la opción de autoarranque)",
			Args:  noArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				e := newDockerEnv(deps, cmd)
				defer e.close()
				if err := e.connect(); err != nil {
					return err
				}
				ctrl := e.controller()
				if ctrl.Status(cmd.Context()) == docker.EngineRunning {
					e.info("Docker ya está corriendo.")
					return nil
				}
				if err := ctrl.Start(cmd.Context()); err != nil {
					return err
				}
				e.info("✓ Docker iniciado")
				return nil
			},
		},
		&cobra.Command{
			Use:   "stop",
			Short: "Detiene Docker Desktop",
			Args:  noArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				e := newDockerEnv(deps, cmd)
				defer e.close()
				if err := e.connect(); err != nil {
					return err
				}
				if err := e.controller().Stop(cmd.Context()); err != nil {
					return err
				}
				e.info("✓ Docker detenido")
				return nil
			},
		},
	)
	return cmd
}

// engineStatusText translates the engine state for humans (JSON keeps the
// raw value).
func engineStatusText(s docker.EngineStatus) string {
	if s == docker.EngineRunning {
		return "en ejecución"
	}
	return "detenido"
}
