package cli

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/config"
	"github.com/bmunoz-dev/devutils/internal/markdown"
	"github.com/bmunoz-dev/devutils/internal/output"
)

// newMarkdownCmd builds the `markdown` command group.
func newMarkdownCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "markdown [carpeta]",
		Aliases: []string{"md"},
		Short:   "Muestra documentos Markdown en el navegador y los exporta a HTML",
		Long: "Sin subcomando abre una pantalla para buscar documentos en una carpeta, verlos en el navegador y exportarlos.\n\n" +
			"Sin carpeta busca en la actual; desde tu carpeta personal, en la última que usaste.",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usageErrorf("«%s» acepta una sola carpeta", cmd.CommandPath())
			}
			if len(args) == 1 {
				if info, err := os.Stat(args[0]); err != nil || !info.IsDir() {
					return usageErrorf("«%s» no es una carpeta ni un comando de «%s»; para un archivo usa «html» o «view»", args[0], cmd.CommandPath())
				}
			}
			return nil
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			// Not ShellCompDirectiveFilterDirs: bash then takes the first
			// suggestion as the folder to look in, and Cobra puts the
			// subcommands there.
			return foldersFrom(word), cobra.ShellCompDirectiveNoSpace
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if !isTTY(deps) {
				return cmd.Help()
			}
			dir := ""
			if len(args) == 1 {
				dir = args[0]
			}
			_, err := runMarkdown(deps, cmd, dir, false)
			return err
		},
	}
	cmd.AddCommand(newMarkdownHTMLCmd(deps), newMarkdownViewCmd(deps))
	return cmd
}

// markdownEnv is the context of a Markdown command: its global flags and the
// printer. It has nothing to do with Docker.
type markdownEnv struct {
	deps             Deps
	printer          *output.Printer
	json, quiet, yes bool
}

func newMarkdownEnv(deps Deps, cmd *cobra.Command) *markdownEnv {
	flags := cmd.Flags()
	e := &markdownEnv{deps: deps, printer: output.NewWithEnv(deps.Stdout, deps.Stderr, deps.Env)}
	e.json, _ = flags.GetBool("json")
	e.quiet, _ = flags.GetBool("quiet")
	e.yes, _ = flags.GetBool("yes")
	return e
}

// info writes a message to stderr unless --quiet was given.
func (e *markdownEnv) info(format string, a ...any) {
	if !e.quiet {
		e.printer.Infof(format+"\n", a...)
	}
}

// maxSameWarning is how many warnings of one type are written in full. A
// document with fifty local links would hide everything else.
const maxSameWarning = 5

// warn writes the warnings of a document to stderr.
func (e *markdownEnv) warn(ws []markdown.Warning) {
	seen := map[string]int{}
	for _, w := range ws {
		if seen[w.Type]++; seen[w.Type] <= maxSameWarning {
			e.info("%s", warningText(w))
		}
	}
	for _, w := range ws { // in order, unlike going through the map
		if more := seen[w.Type] - maxSameWarning; more > 0 {
			e.info("aviso: %d más como «%s» (con --json se ven todos)", more, w.Type)
			seen[w.Type] = 0
		}
	}
}

// warningText is a warning in one line. It quotes the document, which may be
// somebody else's.
func warningText(w markdown.Warning) string {
	message := output.Clean(w.Message)
	if w.Line == 0 {
		return "aviso: " + message
	}
	return fmt.Sprintf("aviso, línea %d: %s", w.Line, message)
}

// open shows target in the browser. Not being able to is not a failure: the
// user can still open it by hand.
func (e *markdownEnv) open(target string) {
	err := fmt.Errorf("no hay navegador")
	if e.deps.OpenBrowser != nil {
		err = e.deps.OpenBrowser(target)
	}
	if err != nil {
		e.info("aviso: no se pudo abrir el navegador (%v); abre %s", err, target)
	}
}

// pageFlags are the options shared by the commands that make a page.
type pageFlags struct {
	delivery                  bool
	author, date, title, root string
}

func (f *pageFlags) add(cmd *cobra.Command) {
	fs := cmd.Flags()
	fs.BoolVar(&f.delivery, "entrega", false, "añade un encabezado con título, autor y fecha")
	fs.StringVar(&f.author, "author", "", "autor de la entrega (implica --entrega)")
	fs.StringVar(&f.date, "date", "", "fecha de la entrega, como 2026-12-22 o un texto (implica --entrega)")
	fs.StringVar(&f.title, "title", "", "título de la página")
	fs.StringVar(&f.root, "root", "", "carpeta de la que no salen las imágenes y enlaces (por defecto, la del repositorio o la bóveda)")
}

// options combines the flags with the author of the config.
func (f *pageFlags) options(cfg config.Config) markdown.PageOptions {
	return markdown.PageOptions{
		Delivery: f.delivery || f.author != "" || f.date != "",
		Title:    f.title, Author: f.author, Date: f.date,
		DefaultAuthor: cfg.Markdown.Author,
	}
}

// foldersFrom returns the folders whose path begins with word, as the shell
// expects them: written like word, and with a separator at the end.
func foldersFrom(word string) []string {
	parent, name := filepath.Split(word)
	entries, err := os.ReadDir(cmp.Or(parent, "."))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), name) || strings.HasPrefix(e.Name(), ".") && name == "" {
			continue
		}
		// Stat, unlike the entry, follows links.
		if info, err := os.Stat(filepath.Join(parent, e.Name())); err == nil && info.IsDir() {
			out = append(out, parent+e.Name()+string(filepath.Separator))
		}
	}
	return out
}

// completeDocuments lets the shell suggest folders and Markdown files.
func completeDocuments(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return []string{"md", "markdown"}, cobra.ShellCompDirectiveFilterFileExt
}
