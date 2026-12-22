package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/config"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
	"github.com/bmunoz-dev/devutils/internal/markdown"
)

// toStdout is the value of --output that writes the page to stdout.
const toStdout = "-"

// newMarkdownHTMLCmd builds `markdown html`.
func newMarkdownHTMLCmd(deps Deps) *cobra.Command {
	var (
		page   pageFlags
		target string
		open   bool
	)
	cmd := &cobra.Command{
		Use:   "html [archivo...]",
		Short: "Exporta documentos Markdown como páginas HTML",
		Long: "Exporta cada documento como un solo archivo HTML, con las imágenes y los estilos dentro, listo para enviar.\n\n" +
			"La página queda junto al documento, con el mismo nombre. Si allí hay un archivo que no creó devutils, pregunta antes de reemplazarlo.\n\n" +
			"Sin archivo, en una terminal, abre un buscador para elegirlo.",
		ValidArgsFunction: completeDocuments,
		RunE: func(cmd *cobra.Command, args []string) error {
			e := newMarkdownEnv(deps, cmd)
			switch {
			case len(args) == 0 && (e.json || !isTTY(deps)):
				return usageErrorf("«%s» necesita al menos un archivo", cmd.CommandPath())
			case target != "" && len(args) > 1:
				return usageErrorf("--output solo sirve con un archivo")
			case target == toStdout && (e.json || open):
				return usageErrorf("«--output -» no se puede combinar con --json ni con --open")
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
			return e.export(cmd.Context(), args, target, page, page.options(cfg), open)
		},
	}
	page.add(cmd)
	cmd.Flags().StringVarP(&target, "output", "o", "", "archivo o carpeta de destino; «-» escribe la página en stdout")
	cmd.Flags().BoolVar(&open, "open", false, "abre la página en el navegador")
	return cmd
}

// exported is the result of one document; its JSON form is a contract.
type exported struct {
	Input    string             `json:"input"`
	Output   string             `json:"output"`
	Bytes    int                `json:"bytes"`
	Warnings []markdown.Warning `json:"warnings"`
	Error    string             `json:"error"`

	source   markdown.Source
	diagrams int
	err      error
}

// export converts files. First it checks every target and asks what it has
// to ask, and only then it writes: a "no" or a mistake in the last file must
// not leave the job half done. A document that fails does not stop the rest,
// but Ctrl+C does.
func (e *markdownEnv) export(ctx context.Context, files []string, target string, flags pageFlags, page markdown.PageOptions, open bool) error {
	jobs := make([]*exported, len(files))
	for i, file := range files {
		job := &exported{Input: file, Output: outputFor(file, target), Warnings: []markdown.Warning{}}
		job.source, job.err = markdown.OpenSource(file, flags.root)
		jobs[i] = job
	}
	if target != toStdout {
		if err := e.checkTargets(jobs); err != nil {
			return err
		}
	}
	for i, job := range jobs {
		if ctx.Err() != nil {
			return e.interrupted(jobs, i)
		}
		e.exportOne(job, page)
		if job.err == nil && open {
			e.open(fileURL(job.Output))
		}
	}
	return e.report(jobs)
}

// interrupted reports the documents that were done before Ctrl+C. The JSON
// has the rest too, because it promises an element for every file.
func (e *markdownEnv) interrupted(jobs []*exported, done int) error {
	if e.json {
		for _, job := range jobs[done:] {
			if job.err == nil {
				job.err = exitcode.ErrInterrupted
			}
		}
		done = len(jobs)
	}
	if done > 0 {
		_ = e.report(jobs[:done]) // the interruption is what counts
	}
	return exitcode.ErrInterrupted
}

// outputFor is where file is exported to. A folder as target gets the file
// with its usual name.
func outputFor(file, target string) string {
	if target == "" {
		return markdown.DefaultOutput(file)
	}
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		return filepath.Join(target, filepath.Base(markdown.DefaultOutput(file)))
	}
	return target
}

// checkTargets refuses targets that would destroy a document or another
// page of the same run, and asks before replacing a file that is not ours.
func (e *markdownEnv) checkTargets(jobs []*exported) error {
	from := map[string]string{} // output -> its input
	inputs := make([]os.FileInfo, len(jobs))
	for i, job := range jobs {
		inputs[i], _ = os.Stat(job.Input) // nil if it does not exist
	}
	for _, job := range jobs {
		if job.err != nil {
			continue
		}
		if target, err := os.Stat(job.Output); err == nil {
			for i, input := range inputs {
				if input != nil && os.SameFile(target, input) {
					return usageErrorf("el destino %s es el propio documento %s", job.Output, jobs[i].Input)
				}
			}
		}
		target := targetKey(job.Output)
		if prev, ok := from[target]; ok && !sameFile(prev, job.Input) {
			return usageErrorf("%s y %s tienen el mismo destino: %s", prev, job.Input, job.Output)
		}
		from[target] = job.Input
	}
	for _, job := range jobs {
		if job.err != nil || e.yes {
			continue
		}
		ours, err := markdown.IsOurs(job.Output)
		switch {
		case errors.Is(err, fs.ErrNotExist) || ours:
			continue
		case err != nil:
			job.err = err
			continue
		}
		ok, err := confirm(e.deps, fmt.Sprintf("%s ya existe y no lo creó devutils. ¿Reemplazarlo?", job.Output))
		if err != nil {
			return err
		}
		if !ok {
			job.err = fmt.Errorf("no se reemplazó %s", job.Output)
		}
	}
	return nil
}

// targetKey is the same for two ways of writing the path of a file that may
// not exist yet. Taking two files for one only means that they have to be
// exported apart, so capitals are ignored everywhere and not only on Windows.
func targetKey(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return strings.ToLower(filepath.Clean(path))
}

// sameFile tells whether two paths are the same existing file.
func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

func (e *markdownEnv) exportOne(job *exported, page markdown.PageOptions) {
	if job.err != nil {
		return
	}
	out, err := markdown.Export(job.source, page)
	if err != nil {
		job.err = err
		return
	}
	if job.Output == toStdout {
		_, job.err = e.printer.Out().Write(out.HTML)
	} else {
		job.err = markdown.WriteFile(job.Output, out.HTML)
	}
	if job.err == nil {
		job.Bytes = len(out.HTML)
		job.Warnings = append(job.Warnings, out.Warnings...)
		job.diagrams = out.Diagrams
	}
}

// report writes the result of every document and returns the error of the
// whole run.
func (e *markdownEnv) report(jobs []*exported) error {
	failed := 0
	for _, job := range jobs {
		if job.err != nil {
			failed++
			job.Error = job.err.Error()
		}
	}
	if e.json {
		if err := e.printer.JSON(jobs); err != nil {
			return err
		}
	} else {
		for _, job := range jobs {
			switch {
			case job.err != nil && len(jobs) > 1:
				e.printer.Errorf("error: %v\n", job.err)
			case job.err == nil:
				if job.Output != toStdout {
					fmt.Fprintln(e.printer.Out(), job.Output)
				}
				e.warn(job.Warnings)
				if job.diagrams > 0 {
					e.info("Tiene diagramas, que dibuja el navegador: compruébalos con «markdown view %s» antes de enviarla.", job.Input)
				}
			}
		}
	}
	switch {
	case failed == 0:
		return nil
	case len(jobs) == 1:
		return jobs[0].err
	}
	return fmt.Errorf("no se exportaron %d de %d documentos", failed, len(jobs))
}

// fileURL is the file: address of path, for the browser.
func fileURL(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") { // C:/x on Windows
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}
