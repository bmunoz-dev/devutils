package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/config"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
	"github.com/bmunoz-dev/devutils/internal/markdown"
	"github.com/bmunoz-dev/devutils/internal/markdown/preview"
	"github.com/bmunoz-dev/devutils/internal/output"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/bmunoz-dev/devutils/internal/tui/markdownui"
)

// runMarkdown opens the interactive Markdown screen in dir ("" = the best
// guess, see markdown.StartDir) until the user quits. fromMenu says the root
// menu opened it: esc then goes back there, which is reported with toMenu.
func runMarkdown(deps Deps, cmd *cobra.Command, dir string, fromMenu bool) (toMenu bool, err error) {
	m, err := showFinder(deps, cmd, dir, func(d *markdownui.Deps) { d.FromMenu = fromMenu })
	if err != nil {
		return false, err
	}
	return m.BackToMenu(), nil
}

// pickDocument lets the user choose a document, for the commands that were
// given none. Leaving without choosing counts as an interruption, like in
// the other pickers.
func pickDocument(deps Deps, cmd *cobra.Command) (string, error) {
	m, err := showFinder(deps, cmd, "", func(d *markdownui.Deps) { d.PickOnly = true })
	if err != nil {
		return "", err
	}
	if m.Picked() == "" {
		return "", exitcode.ErrInterrupted
	}
	return m.Picked(), nil
}

// showFinder runs the screen and returns it once it has ended.
func showFinder(deps Deps, cmd *cobra.Command, dir string, adjust func(*markdownui.Deps)) (*markdownui.Model, error) {
	cfg, err := config.Load(deps.ConfigPath, deps.Env)
	if err != nil {
		return nil, err
	}
	recent := markdown.Recent{Path: deps.MarkdownStatePath}
	folders := recent.Load()
	start, err := filepath.Abs(dir) // of "", the current folder
	if err != nil {
		return nil, err
	}
	if dir == "" {
		start = markdown.StartDir(start, deps.Home, folders)
	}
	noColor, _ := cmd.Flags().GetBool("no-color")
	color := !noColor && output.NewWithEnv(deps.Stdout, deps.Stderr, deps.Env).ColorEnabled()

	actions := newMarkdownActions(deps, cfg)
	defer actions.close()
	d := markdownui.Deps{
		Dir: start, Recent: folders, Home: deps.Home,
		Find: markdown.Find, View: actions.view, Export: actions.export,
		Remember: func(dir string) {
			if recent.Path != "" {
				_ = recent.Add(dir) // only a convenience
			}
		},
		Theme: tui.NewTheme(cfg.UI.Theme, color),
	}
	adjust(&d)
	m := markdownui.New(d)
	defer m.Close()

	_, err = tea.NewProgram(m, tea.WithContext(cmd.Context())).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return nil, exitcode.ErrInterrupted
	}
	return m, err
}

// markdownActions is what the screen can do with a document. It keeps one
// server for all the documents, started with the first one that is viewed.
type markdownActions struct {
	deps Deps
	cfg  config.Config

	mu     sync.Mutex // the screen calls view from its commands
	server *preview.Server
	closed bool
}

func newMarkdownActions(deps Deps, cfg config.Config) *markdownActions {
	return &markdownActions{deps: deps, cfg: cfg}
}

func (a *markdownActions) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	if a.server != nil {
		_ = a.server.Close()
	}
}

// view shows a document in the browser; see markdownui.Deps.
func (a *markdownActions) view(file string) (string, error) {
	src, err := markdown.OpenSource(file, "")
	if err != nil {
		return "", err
	}
	address, err := a.serve(src)
	if err != nil {
		return "", err
	}
	if a.deps.OpenBrowser == nil {
		return address, errors.New("no hay navegador")
	}
	return address, a.deps.OpenBrowser(address)
}

func (a *markdownActions) serve(src markdown.Source) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return "", errors.New("la pantalla ya se cerró")
	}
	if a.server == nil {
		server, err := preview.New(preview.Config{})
		if err != nil {
			return "", err
		}
		a.server = server
	}
	return a.server.Open(src, markdown.PageOptions{}), nil
}

// export exports a document next to it; see markdownui.Deps.
func (a *markdownActions) export(file string, delivery, overwrite bool) (markdownui.ExportResult, error) {
	r := markdownui.ExportResult{Output: markdown.DefaultOutput(file)}
	src, err := markdown.OpenSource(file, "")
	if err != nil {
		return r, err
	}
	if sameFile(r.Output, file) { // it may be a link
		return r, fmt.Errorf("el destino %s es el propio documento", r.Output)
	}
	if !overwrite {
		ours, err := markdown.IsOurs(r.Output)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return r, err
		}
		if err == nil && !ours {
			r.NeedsConfirm = true
			return r, nil
		}
	}
	out, err := markdown.Export(src, markdown.PageOptions{Delivery: delivery, DefaultAuthor: a.cfg.Markdown.Author})
	if err != nil {
		return r, err
	}
	r.Warnings, r.Diagrams = out.Warnings, out.Diagrams
	return r, markdown.WriteFile(r.Output, out.HTML)
}
