// Package cli builds the devutils command tree.
package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// Deps groups everything commands need from the outside world, so tests can
// replace it. Later tasks add more fields.
type Deps struct {
	Stdout, Stderr io.Writer
	Stdin          io.Reader
	Env            func(string) string
	Version        string
}

// NewRootCmd builds the root command and its subcommands.
func NewRootCmd(deps Deps) *cobra.Command {
	root := &cobra.Command{
		Use:           "devutils",
		Short:         "Utilidades de desarrollo desde la terminal",
		SilenceUsage:  true,
		SilenceErrors: true,
		// Placeholder until the interactive menu exists.
		RunE: func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetIn(deps.Stdin)
	// Turn Cobra's flag errors into usage errors (exit code 2).
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &exitcode.UsageError{Msg: err.Error()}
	})

	pf := root.PersistentFlags()
	pf.Bool("json", false, "salida en JSON")
	pf.Bool("no-color", false, "desactiva los colores")
	pf.BoolP("quiet", "q", false, "solo muestra errores")
	pf.BoolP("verbose", "v", false, "salida detallada")
	pf.BoolP("yes", "y", false, "responde sí a las confirmaciones")
	pf.Bool("no-start", false, "no arranca el motor de Docker si está apagado")

	root.AddCommand(newVersionCmd(deps), newCompletionCmd())
	return root
}

func newVersionCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Muestra la versión de devutils",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(deps.Stdout, "devutils %s\n", deps.Version)
			return err
		},
	}
}

func newCompletionCmd() *cobra.Command {
	return &cobra.Command{
		Use:       "completion [bash|zsh|fish|powershell]",
		Short:     "Genera el script de autocompletado para tu shell",
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		ValidArgs: []string{"bash", "zsh", "fish", "powershell"},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			switch args[0] {
			case "bash":
				return cmd.Root().GenBashCompletionV2(out, true)
			case "zsh":
				return cmd.Root().GenZshCompletion(out)
			case "fish":
				return cmd.Root().GenFishCompletion(out, true)
			default:
				return cmd.Root().GenPowerShellCompletionWithDesc(out)
			}
		},
	}
}

// Execute runs the CLI with the process arguments, prints any error to
// stderr (except interruptions) and returns it so main can pick the exit code.
func Execute(ctx context.Context, deps Deps) error {
	return execute(ctx, deps, nil)
}

// execute is Execute with explicit args; nil means "use os.Args" (Cobra's default).
func execute(ctx context.Context, deps Deps, args []string) error {
	root := NewRootCmd(deps)
	if args != nil {
		root.SetArgs(args)
	}
	err := root.ExecuteContext(ctx)
	if err != nil && exitcode.Code(err) != exitcode.Interrupted {
		fmt.Fprintf(deps.Stderr, "Error: %v\n", err)
	}
	return err
}
