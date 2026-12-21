// Package cli builds the devutils command tree.
package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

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
		// Stray words at the root are unknown commands (subcommands are matched first).
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageErrorf("comando desconocido «%s» para «%s»", args[0], cmd.CommandPath())
			}
			return nil
		},
		// Placeholder until the interactive menu exists.
		RunE: func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetIn(deps.Stdin)
	// Turn Cobra's flag errors into usage errors (exit code 2).
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &exitcode.UsageError{Msg: translateFlagError(err)}
	})
	// Cobra's built-in help text is English; replace it with Spanish.
	root.SetUsageTemplate(usageTemplate)
	root.SetHelpCommand(&cobra.Command{
		Use:   "help [comando]",
		Short: "Muestra la ayuda de un comando",
		RunE: func(cmd *cobra.Command, args []string) error {
			target, rest, err := cmd.Root().Find(args)
			if err != nil || target == nil || len(rest) > 0 {
				return usageErrorf("comando desconocido «%s»", strings.Join(args, " "))
			}
			return target.Help()
		},
	})

	pf := root.PersistentFlags()
	pf.Bool("json", false, "salida en JSON")
	pf.Bool("no-color", false, "desactiva los colores")
	pf.BoolP("quiet", "q", false, "solo muestra errores")
	pf.BoolP("verbose", "v", false, "salida detallada")
	pf.BoolP("yes", "y", false, "responde sí a las confirmaciones")
	pf.Bool("no-start", false, "no arranca el motor de Docker si está apagado")

	root.AddCommand(newVersionCmd(deps), newCompletionCmd())
	translateHelpFlags(root)
	return root
}

func newVersionCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Muestra la versión de devutils",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(deps.Stdout, "devutils %s\n", deps.Version)
			return err
		},
	}
}

func newCompletionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "completion [bash|zsh|fish|powershell]",
		Short: "Genera el script de autocompletado para tu shell",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("«%s» necesita exactamente un argumento: bash, zsh, fish o powershell", cmd.CommandPath())
			}
			switch args[0] {
			case "bash", "zsh", "fish", "powershell":
				return nil
			}
			return usageErrorf("argumento inválido «%s» para «%s» (usa bash, zsh, fish o powershell)", args[0], cmd.CommandPath())
		},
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

// usageTemplate is Cobra's default usage template translated to Spanish.
// Cobra renders it for `--help` and for the help command.
const usageTemplate = `Uso:{{if .Runnable}}
  {{translateUseLine .UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [comando]{{end}}{{if gt (len .Aliases) 0}}

Alias:
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

Ejemplos:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}

Comandos disponibles:{{range .Commands}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Opciones:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

Opciones globales:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}

Temas de ayuda adicionales:{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

Usa "{{.CommandPath}} [comando] --help" para más información sobre un comando.{{end}}
`

func init() {
	// UseLine appends a hard-coded "[flags]"; show "[opciones]" instead.
	cobra.AddTemplateFunc("translateUseLine", func(s string) string {
		return strings.ReplaceAll(s, "[flags]", "[opciones]")
	})
}

// translateHelpFlags gives every command (recursively) a Spanish -h/--help
// flag; Cobra would otherwise add "help for <name>" lazily.
// Call it after all subcommands have been added.
func translateHelpFlags(cmd *cobra.Command) {
	cmd.InitDefaultHelpFlag()
	cmd.Flags().Lookup("help").Usage = "muestra la ayuda"
	for _, c := range cmd.Commands() {
		translateHelpFlags(c)
	}
}

// usageErrorf builds a *exitcode.UsageError (exit code 2) with a Spanish message.
func usageErrorf(format string, a ...any) error {
	return &exitcode.UsageError{Msg: fmt.Sprintf(format, a...)}
}

// noArgs rejects any positional argument; use it as Args for commands that take none.
func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usageErrorf("«%s» no acepta argumentos (recibió «%s»)", cmd.CommandPath(), args[0])
	}
	return nil
}

// translateFlagError turns pflag's English parse errors into Spanish.
func translateFlagError(err error) string {
	msg := err.Error()
	switch {
	case strings.HasPrefix(msg, "unknown flag: "):
		return "opción desconocida: " + strings.TrimPrefix(msg, "unknown flag: ")
	case strings.HasPrefix(msg, "unknown shorthand flag: "):
		return "opción abreviada desconocida: " + strings.TrimPrefix(msg, "unknown shorthand flag: ")
	case strings.HasPrefix(msg, "flag needs an argument: "):
		return "la opción necesita un valor: " + strings.TrimPrefix(msg, "flag needs an argument: ")
	default:
		return "opción inválida: " + msg
	}
}
