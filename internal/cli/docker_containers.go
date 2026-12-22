package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/output"
)

// ---- ps ----

func newPsCmd(deps Deps) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "ps",
		Short: "Lista los contenedores",
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return runPs(deps, cmd, all) },
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "incluye los contenedores detenidos")
	return cmd
}

// runPs lists the containers (only running ones unless all) as a table or
// JSON. `devutils docker` without a terminal uses it too.
func runPs(deps Deps, cmd *cobra.Command, all bool) error {
	e := newDockerEnv(deps, cmd)
	defer e.close()
	svc, err := e.ready(cmd.Context())
	if err != nil {
		return err
	}
	list, err := svc.ListContainers(cmd.Context(), all)
	if err != nil {
		return err
	}
	if e.json {
		return e.printer.JSON(normalizeContainers(list))
	}
	if len(list) == 0 {
		e.info("No hay contenedores.")
		return nil
	}
	rows := make([][]string, len(list))
	for i, c := range list {
		rows[i] = []string{containerName(c), orDash(c.Project), c.Status, c.Image, orDash(docker.PortsText(c.Ports))}
	}
	e.printer.Table([]string{"NOMBRE", "PROYECTO", "ESTADO", "IMAGEN", "PUERTOS"}, rows)
	return nil
}

// normalizeContainers makes the JSON contract stable: empty lists are []
// (never null), also for each container's ports.
func normalizeContainers(list []docker.Container) []docker.Container {
	out := make([]docker.Container, len(list))
	for i, c := range list {
		if c.Ports == nil {
			c.Ports = []docker.Port{}
		}
		out[i] = c
	}
	return out
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// ---- logs ----

func newLogsCmd(deps Deps) *cobra.Command {
	var opts docker.LogOptions
	var grep string
	cmd := &cobra.Command{
		Use:               "logs <contenedor>",
		ValidArgsFunction: completeContainers(deps, 1, anyContainer),
		Short:             "Muestra los logs de un contenedor",
		Args:              needArgs(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			cs, err := e.resolveAll(ctx, svc, args)
			if err != nil {
				return err
			}
			rc, err := svc.Logs(ctx, cs[0].ID, opts)
			if err != nil {
				return err
			}
			defer rc.Close()
			return copyLines(e.deps.Stdout, rc, grep)
		},
	}
	f := cmd.Flags()
	f.BoolVarP(&opts.Follow, "follow", "f", false, "sigue los logs en vivo")
	f.StringVar(&opts.Since, "since", "", "solo desde este momento (p. ej. 10m, 2h o una fecha)")
	f.StringVar(&opts.Tail, "tail", "200", "número de líneas finales («all» para todas)")
	f.StringVar(&grep, "grep", "", "solo líneas que contengan este texto (sin distinguir mayúsculas)")
	return cmd
}

// copyLines copies r to w line by line, keeping only lines that contain
// grep (case-insensitive) when it is not empty.
func copyLines(w io.Writer, r io.Reader, grep string) error {
	needle := strings.ToLower(grep)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024) // log lines can be long
	for sc.Scan() {
		line := sc.Text()
		if needle != "" && !strings.Contains(strings.ToLower(line), needle) {
			continue
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return sc.Err()
}

// ---- start / restart / stop ----

// lifecycleAction describes one of the simple container verbs. stop is not
// one of them: it can also act on every container, see newStopCmd.
type lifecycleAction struct {
	use, short string
	done       string                      // past participle for the ✓ line
	suggest    func(docker.Container) bool // which containers <tab> offers
	call       func(ctx context.Context, svc docker.Service, id string) error
}

var (
	lifecycleStart = lifecycleAction{"start", "Inicia contenedores", "iniciado", stoppedContainer,
		func(ctx context.Context, s docker.Service, id string) error { return s.StartContainer(ctx, id) }}
	lifecycleRestart = lifecycleAction{"restart", "Reinicia contenedores", "reiniciado", anyContainer,
		func(ctx context.Context, s docker.Service, id string) error { return s.RestartContainer(ctx, id) }}
)

func newLifecycleCmd(deps Deps, a lifecycleAction) *cobra.Command {
	return &cobra.Command{
		Use:               a.use + " <contenedor>...",
		ValidArgsFunction: completeContainers(deps, -1, a.suggest),
		Short:             a.short,
		Args:              needArgs(1, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			cs, err := e.resolveAll(ctx, svc, args)
			if err != nil {
				return err
			}
			return applyEach(e, cs, a.done, func(c docker.Container) error { return a.call(ctx, svc, c.ID) })
		},
	}
}

func newStopCmd(deps Deps) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:               "stop [contenedor]...",
		ValidArgsFunction: completeContainers(deps, -1, runningContainer),
		Short:             "Detiene uno, varios o todos los contenedores",
		Long: "Detiene los contenedores indicados.\n\n" +
			"Sin nombres abre una lista para elegir uno de los que están en ejecución, o todos.\n" +
			"Con --all los detiene todos sin preguntar.",
		Args: needArgs(0, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Checked before anything else, so a mistake does not start the engine.
			switch {
			case all && len(args) > 0:
				return usageErrorf("--all detiene todos los contenedores: no se combina con nombres")
			case !all && len(args) == 0 && !isTTY(deps):
				return usageErrorf("indica qué contenedores detener, o usa --all para detenerlos todos")
			}
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			cs, err := e.containersToStop(ctx, svc, args, all)
			if err != nil {
				return err
			}
			return applyEach(e, cs, "detenido", func(c docker.Container) error { return svc.StopContainer(ctx, c.ID) })
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "detiene todos los contenedores en ejecución")
	return cmd
}

// containersToStop returns the named containers or, without names, the
// running ones: all of them, or those chosen in the menu.
func (e *dockerEnv) containersToStop(ctx context.Context, svc docker.Service, names []string, all bool) ([]docker.Container, error) {
	if len(names) > 0 {
		return e.resolveAll(ctx, svc, names)
	}
	running, err := svc.ListContainers(ctx, false)
	if err != nil {
		return nil, err
	}
	if len(running) == 0 {
		e.info("No hay contenedores en ejecución.")
		return nil, nil
	}
	if all {
		return running, nil
	}
	return pickOneOrAll(e.deps, "¿Qué contenedor quieres detener?", running)
}

// applyEach runs fn on every container. A failure does not stop the others;
// all failures are returned together.
func applyEach(e *dockerEnv, cs []docker.Container, done string, fn func(docker.Container) error) error {
	var errs []error
	for _, c := range cs {
		if err := fn(c); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", containerName(c), err))
			continue
		}
		e.info("✓ %s %s", done, containerName(c))
	}
	return errors.Join(errs...)
}

// ---- rm ----

func newRmCmd(deps Deps) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:               "rm <contenedor>...",
		ValidArgsFunction: completeContainers(deps, -1, anyContainer),
		Short:             "Elimina contenedores (pide confirmación)",
		Args:              needArgs(1, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			cs, err := e.resolveAll(ctx, svc, args)
			if err != nil {
				return err
			}
			names := candidateNames(cs)
			// Always show what is about to go, even with --quiet: it is the
			// information the confirmation is based on.
			e.printer.Infof("Se eliminarán: %s\n", names)
			if !e.yes {
				ok, err := confirm(deps, fmt.Sprintf("¿Eliminar %d contenedor(es)?", len(cs)))
				if err != nil {
					return err
				}
				if !ok {
					e.info("Cancelado.")
					return nil
				}
			}
			return applyEach(e, cs, "eliminado", func(c docker.Container) error {
				return svc.RemoveContainer(ctx, c.ID, force)
			})
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "elimina también los contenedores en ejecución")
	return cmd
}

// ---- stats ----

// statsRow is one container's reading in `stats --json`: the container's
// identity plus the flattened StatsSample fields.
type statsRow struct {
	Name string `json:"name"`
	ID   string `json:"id"`
	docker.StatsSample
}

func newStatsCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:               "stats [contenedor]...",
		ValidArgsFunction: completeContainers(deps, -1, runningContainer),
		Short:             "Muestra el uso de recursos de contenedores en ejecución",
		Long: "Muestra el uso de recursos de contenedores en ejecución.\n\n" +
			"Los contenedores que no están en ejecución se omiten. Si alguna lectura falla, " +
			"se muestran las demás y el comando termina con código 1.",
		Args: needArgs(0, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			var cs []docker.Container
			if len(args) == 0 {
				if cs, err = svc.ListContainers(ctx, false); err != nil {
					return err
				}
			} else if cs, err = e.resolveAll(ctx, svc, args); err != nil {
				return err
			}
			// Only running containers have stats. The engine also lists
			// restarting and paused ones as "up"; a container the user named
			// gets a note so it does not vanish silently.
			var running []docker.Container
			for _, c := range cs {
				switch {
				case c.State == docker.StateRunning:
					running = append(running, c)
				case len(args) > 0:
					e.info("«%s» no está en ejecución; se omite.", containerName(c))
				}
			}
			// A failed reading does not hide the others: the rows that
			// worked are printed and the error (exit code 1) comes after.
			rows, sampleErr := sampleAll(ctx, svc, running)
			if err := printStats(e, rows); err != nil {
				return err
			}
			return sampleErr
		},
	}
}

// printStats prints the readings as JSON or as a table.
func printStats(e *dockerEnv, rows []statsRow) error {
	if e.json {
		return e.printer.JSON(rows)
	}
	if len(rows) == 0 {
		e.info("No hay contenedores en ejecución.")
		return nil
	}
	table := make([][]string, len(rows))
	for i, r := range rows {
		table[i] = []string{r.Name, cpuText(r.StatsSample), memText(r.StatsSample),
			output.Bytes(r.NetRxBytes), output.Bytes(r.NetTxBytes)}
	}
	e.printer.Table([]string{"NOMBRE", "CPU", "MEM", "NET↓", "NET↑"}, table)
	return nil
}

// sampleAll takes one reading per container, in parallel because each
// StatsOnce can take about a second on a real engine. The rows keep the
// order of cs and leave out the containers whose reading failed. A
// container that stopped meanwhile (ErrNotRunning) is just left out; any
// other failure is returned, joined, next to the rows that worked.
func sampleAll(ctx context.Context, svc docker.Service, cs []docker.Container) ([]statsRow, error) {
	samples := make([]*statsRow, len(cs))
	errs := make([]error, len(cs))
	var wg sync.WaitGroup
	for i, c := range cs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := svc.StatsOnce(ctx, c.ID)
			switch {
			case errors.Is(err, docker.ErrNotRunning):
				// It stopped after the list was read: no row, and no error.
			case err != nil:
				errs[i] = fmt.Errorf("%s: %w", containerName(c), err)
			default:
				samples[i] = &statsRow{Name: containerName(c), ID: c.ID, StatsSample: s}
			}
		}()
	}
	wg.Wait()
	rows := make([]statsRow, 0, len(cs)) // non-nil: --json prints []
	for _, r := range samples {
		if r != nil {
			rows = append(rows, *r)
		}
	}
	return rows, errors.Join(errs...)
}

func cpuText(s docker.StatsSample) string {
	if !s.CPUAvailable {
		return output.NA
	}
	return output.Percent(s.CPUPercent)
}

func memText(s docker.StatsSample) string {
	if !s.MemAvailable {
		return output.NA
	}
	return output.Bytes(s.MemUsage) + " / " + output.Bytes(s.MemLimit)
}

// ---- shell ----

func newShellCmd(deps Deps) *cobra.Command {
	var shellCmd string
	cmd := &cobra.Command{
		Use:               "shell <contenedor>",
		ValidArgsFunction: completeContainers(deps, 1, runningContainer),
		Short:             "Abre una shell interactiva dentro de un contenedor",
		Args:              needArgs(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			// Check the terminal first: it needs no engine and fails fast in scripts.
			if !isTTY(deps) {
				return usageErrorf("«shell» necesita una terminal interactiva")
			}
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			if err := e.runner.LookPath(); err != nil {
				return fmt.Errorf("no se puede abrir la shell: %w", docker.ErrNoDockerCLI)
			}
			cs, err := e.resolveAll(ctx, svc, args)
			if err != nil {
				return err
			}
			if shellCmd == "" {
				shellCmd = e.cfg.UI.Shell
			}
			return e.execShell(ctx, cs[0], shellCmd)
		},
	}
	cmd.Flags().StringVar(&shellCmd, "cmd", "", "nombre de un único ejecutable de shell (por defecto bash si existe, si no sh)")
	return cmd
}

// execShell runs `docker exec -it` attached to our terminal. A single exec
// is used (see docker.ShellExecArgs); the shell's own exit status is the end
// of the user's session, not an error of ours.
func (e *dockerEnv) execShell(ctx context.Context, c docker.Container, shell string) error {
	cmd := e.runner.Command(ctx, "", docker.ShellExecArgs(c.ID, shell)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = e.deps.Stdin, e.deps.Stdout, e.deps.Stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil
	}
	return err
}
