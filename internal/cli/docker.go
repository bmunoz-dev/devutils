package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/config"
	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/output"
)

// newDockerCmd builds the `docker` command group.
func newDockerCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "docker",
		Short: "Gestiona contenedores y el motor de Docker",
		Long: "Gestiona contenedores y el motor de Docker.\n\n" +
			"Sin subcomando abre el panel interactivo; sin terminal (o con --json) lista los contenedores como «ps».",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageErrorf("comando desconocido «%s» para «%s»", args[0], cmd.CommandPath())
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut || !isTTY(deps) {
				return runPs(deps, cmd, false)
			}
			_, err := runPanel(deps, cmd, false)
			return err
		},
	}
	cmd.AddCommand(
		newPsCmd(deps),
		newLogsCmd(deps),
		newLifecycleCmd(deps, lifecycleStart),
		newStopCmd(deps),
		newLifecycleCmd(deps, lifecycleRestart),
		newRmCmd(deps),
		newStatsCmd(deps),
		newShellCmd(deps),
		newImagesCmd(deps),
		newUpCmd(deps),
		newRunCmd(deps),
		newComposeCmd(deps),
		newCleanCmd(deps),
		newEngineCmd(deps),
	)
	return cmd
}

// dockerEnv is the per-invocation context of a docker command: it knows the
// flags, prints messages, and lazily connects to the engine.
type dockerEnv struct {
	deps    Deps
	printer *output.Printer
	json    bool
	quiet   bool
	yes     bool
	noStart bool

	// Filled in by connect/ready.
	cfg      config.Config
	endpoint docker.Endpoint
	svc      docker.Service
	runner   docker.Runner
}

// newDockerEnv reads the global flags of cmd.
func newDockerEnv(deps Deps, cmd *cobra.Command) *dockerEnv {
	flags := cmd.Flags()
	e := &dockerEnv{deps: deps}
	e.json, _ = flags.GetBool("json")
	e.quiet, _ = flags.GetBool("quiet")
	e.yes, _ = flags.GetBool("yes")
	e.noStart, _ = flags.GetBool("no-start")
	e.printer = output.NewWithEnv(deps.Stdout, deps.Stderr, deps.Env)
	return e
}

// info prints a progress or success line to stderr unless --quiet.
func (e *dockerEnv) info(format string, a ...any) {
	if !e.quiet {
		e.printer.Infof(format+"\n", a...)
	}
}

// connect loads the config, resolves the endpoint and builds the Service
// and Runner, without checking that the engine is up.
func (e *dockerEnv) connect() error {
	d := e.deps
	cfg, err := config.Load(d.ConfigPath, d.Env)
	if err != nil {
		return err
	}
	ep, err := d.ResolveEP()
	if err != nil {
		return err
	}
	svc, err := d.NewService(ep)
	if err != nil {
		return err
	}
	e.cfg, e.endpoint, e.svc, e.runner = cfg, ep, svc, d.NewRunner(ep)
	return nil
}

// close releases the Service when it holds resources (the real Engine keeps
// an HTTP client); commands defer it right after newDockerEnv.
func (e *dockerEnv) close() {
	if c, ok := e.svc.(io.Closer); ok {
		_ = c.Close()
	}
}

// controller returns the engine controller; call after connect. Its progress
// goes to stderr so stdout stays clean for --json.
func (e *dockerEnv) controller() *docker.EngineController {
	goos := e.deps.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	return &docker.EngineController{
		Endpoint:  e.endpoint,
		Runner:    e.runner,
		Pinger:    e.svc,
		GOOS:      goos,
		Timeout:   e.deps.EngineTimeout,
		PollEvery: e.deps.EnginePollEvery,
		Progress:  func(msg string) { e.info("%s", msg) },
		// Warnings go to stderr like progress (Warn nil), but even with
		// --quiet: they explain something the user will see happen.
		Warn:            func(msg string) { e.printer.Infof("%s\n", msg) },
		DesktopSettings: e.deps.DesktopSettings,
	}
}

// ready connects and makes sure the engine answers, starting Docker Desktop
// when the config allows it and --no-start was not given. If the engine is
// down and may not be started, the error tells the user how to start it.
func (e *dockerEnv) ready(ctx context.Context) (docker.Service, error) {
	if err := e.connect(); err != nil {
		return nil, err
	}
	if err := e.controller().EnsureRunning(ctx, e.autostart()); err != nil {
		return nil, err
	}
	return e.svc, nil
}

// autostart reports whether a stopped engine may be started: the config
// allows it and --no-start was not given. Call after connect.
func (e *dockerEnv) autostart() bool {
	return e.cfg.Engine.Autostart && !e.noStart
}

// needArgs validates the number of positional arguments (max < 0 = no limit).
func needArgs(min, max int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		switch {
		case len(args) < min:
			return usageErrorf("«%s» necesita al menos %d argumento(s); mira «%s --help»", cmd.CommandPath(), min, cmd.CommandPath())
		case max >= 0 && len(args) > max:
			return usageErrorf("«%s» acepta como máximo %d argumento(s) (recibió %d)", cmd.CommandPath(), max, len(args))
		}
		return nil
	}
}

// resolveOne turns a (partial) name into one container. Several matches
// open a picker on a TTY and a usage error otherwise; no match is a usage
// error too.
func (e *dockerEnv) resolveOne(all []docker.Container, query string) (docker.Container, error) {
	res, err := docker.ResolveContainer(all, query)
	if err != nil {
		if errors.Is(err, docker.ErrNoMatch) {
			return docker.Container{}, usageErrorf("%v", err)
		}
		return docker.Container{}, err
	}
	if res.Match != nil {
		return *res.Match, nil
	}
	c, err := pickContainer(e.deps, res.Candidates)
	if err != nil {
		return docker.Container{}, fmt.Errorf("«%s»: %w", query, err)
	}
	return c, nil
}

// resolveAll resolves every query before anything is touched, so an
// ambiguous or unknown name aborts the whole command. Duplicates collapse.
func (e *dockerEnv) resolveAll(ctx context.Context, svc docker.Service, queries []string) ([]docker.Container, error) {
	all, err := svc.ListContainers(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []docker.Container
	seen := map[string]bool{}
	for _, q := range queries {
		c, err := e.resolveOne(all, q)
		if err != nil {
			return nil, err
		}
		if !seen[c.ID] {
			seen[c.ID] = true
			out = append(out, c)
		}
	}
	return out, nil
}
