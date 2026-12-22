// Package cli builds the devutils command tree.
package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// Deps groups everything commands need from the outside world, so tests can
// replace it. main fills it with real implementations; tests inject fakes.
type Deps struct {
	Stdout, Stderr io.Writer
	Stdin          io.Reader
	Env            func(string) string
	Version        string
	// Program is the name the user typed, "devutils" or "dvu" (see
	// ProgramName); empty means "devutils". Help and completion use it.
	Program string

	// NewService connects to the engine at ep.
	NewService func(ep docker.Endpoint) (docker.Service, error)
	// NewRunner returns the runner for the docker CLI bound to ep.
	NewRunner func(ep docker.Endpoint) docker.Runner
	// ResolveEP decides which engine socket to use.
	ResolveEP func() (docker.Endpoint, error)
	// IsTTY reports whether stdin and stdout are an interactive terminal.
	IsTTY func() bool
	// ConfigPath is the config file to load; a missing file means defaults.
	ConfigPath string
	// RegistryPath is the Compose project registry; empty means docker.DefaultRegistryPath.
	RegistryPath string
	// Home is the user's home folder. Empty means unknown.
	Home string
	// MarkdownStatePath remembers the folders of the Markdown screen. Empty
	// means "do not remember".
	MarkdownStatePath string
	// GOOS overrides runtime.GOOS (empty means the real one); tests use it.
	GOOS string
	// EngineTimeout and EnginePollEvery tune the engine autostart wait;
	// zero means the defaults (90 s and 1 s). Tests make them tiny.
	EngineTimeout, EnginePollEvery time.Duration
	// RunSettle is how long `docker run` watches a new container before
	// reporting it as running; zero means the default (1 s).
	RunSettle time.Duration
	// DesktopSettings are Docker Desktop's settings files, read before
	// autostarting it to warn when it will open its window (see
	// docker.DesktopSettingsFiles). Empty means "do not check"; tests leave
	// it empty or point it to a temporary file.
	DesktopSettings []string

	// OpenBrowser shows a file: or http: address in the user's browser. It
	// does not wait for it. Nil means there is no browser.
	OpenBrowser func(target string) error
}

// Names the binary answers to: the full one and its short form.
const (
	programFull  = "devutils"
	programShort = "dvu"
)

// ProgramName returns the name to show for the executable path argv0. dvu is
// the same binary installed under a second name, so argv0 is the only way to
// tell which one was typed. Any other name (a renamed copy, for example)
// counts as "devutils".
func ProgramName(argv0 string) string {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(argv0)), ".exe")
	if base == programShort {
		return programShort
	}
	return programFull
}

// NewRootCmd builds the root command and its subcommands.
func NewRootCmd(deps Deps) *cobra.Command {
	program := deps.Program
	if program == "" {
		program = programFull
	}
	root := &cobra.Command{
		Use:           program,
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
		// With a terminal, open the menu of utilities; otherwise print the help.
		RunE: func(cmd *cobra.Command, args []string) error {
			if isTTY(deps) {
				return runMenu(deps, cmd)
			}
			return cmd.Help()
		},
	}
	// Without this, <tab> offers file names wherever there is nothing to suggest.
	root.CompletionOptions.SetDefaultShellCompDirective(cobra.ShellCompDirectiveNoFileComp)
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetIn(deps.Stdin)
	// Turn Cobra's flag errors into usage errors (exit code 2).
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &exitcode.UsageError{Msg: translateFlagError(err)}
	})
	// Cobra's built-in help text is English; replace it with Spanish.
	root.SetUsageTemplate(usageTemplate)
	helpCmd := &cobra.Command{
		Use:   "help [comando]",
		Short: "Muestra la ayuda de un comando",
		RunE: func(cmd *cobra.Command, args []string) error {
			target, rest, err := cmd.Root().Find(args)
			if err != nil || target == nil || len(rest) > 0 {
				return usageErrorf("comando desconocido «%s»", strings.Join(args, " "))
			}
			return target.Help()
		},
	}
	root.SetHelpCommand(helpCmd)

	pf := root.PersistentFlags()
	pf.Bool("json", false, "salida en JSON")
	pf.Bool("no-color", false, "desactiva los colores")
	pf.BoolP("quiet", "q", false, "solo muestra errores")
	// No -v: in `docker run` it means --volume, as in Docker itself.
	pf.Bool("verbose", false, "salida detallada (reservado; aún no cambia la salida)")
	pf.BoolP("yes", "y", false, "responde sí a las confirmaciones")
	pf.Bool("no-start", false, "no arranca el motor de Docker si está apagado")

	root.AddCommand(newVersionCmd(deps), newCompletionCmd(), newDockerCmd(deps), newMarkdownCmd(deps))
	addDockerShortcuts(root, deps)
	addMarkdownShortcuts(root, deps)
	translateHelpFlags(root)
	// Cobra adds the help command to the tree only when it executes, so
	// translateHelpFlags(root) cannot reach it: give it its flag here.
	translateHelpFlags(helpCmd)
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

Comandos disponibles:{{range .Commands}}{{if and (not .GroupID) (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{range $group := .Groups}}

{{.Title}}{{range $.Commands}}{{if and (eq .GroupID $group.ID) .IsAvailableCommand}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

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
