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
		RunE: func(cmd *cobra.Command, _ []string) error {
			e := newDockerEnv(deps, cmd)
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
				rows[i] = []string{containerName(c), orDash(c.Project), c.Status, c.Image, formatPorts(c.Ports)}
			}
			e.printer.Table([]string{"NOMBRE", "PROYECTO", "ESTADO", "IMAGEN", "PUERTOS"}, rows)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "incluye los contenedores detenidos")
	return cmd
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

// formatPorts renders "8080->80/tcp, 5432/tcp". Engines report the same
// mapping once per IP family, so duplicates are dropped.
func formatPorts(ports []docker.Port) string {
	var parts []string
	seen := map[string]bool{}
	for _, p := range ports {
		s := fmt.Sprintf("%d/%s", p.ContainerPort, p.Proto)
		if p.HostPort != 0 {
			s = fmt.Sprintf("%d->%s", p.HostPort, s)
		}
		if !seen[s] {
			seen[s] = true
			parts = append(parts, s)
		}
	}
	return orDash(strings.Join(parts, ", "))
}

// ---- logs ----

func newLogsCmd(deps Deps) *cobra.Command {
	var opts docker.LogOptions
	var grep string
	cmd := &cobra.Command{
		Use:   "logs <contenedor>",
		Short: "Muestra los logs de un contenedor",
		Args:  needArgs(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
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

// ---- start / stop / restart ----

// lifecycleAction describes one of the simple container verbs.
type lifecycleAction struct {
	use, short string
	done       string // past participle for the ✓ line
	call       func(ctx context.Context, svc docker.Service, id string) error
}

var (
	lifecycleStart = lifecycleAction{"start", "Inicia contenedores", "iniciado",
		func(ctx context.Context, s docker.Service, id string) error { return s.StartContainer(ctx, id) }}
	lifecycleStop = lifecycleAction{"stop", "Detiene contenedores", "detenido",
		func(ctx context.Context, s docker.Service, id string) error { return s.StopContainer(ctx, id) }}
	lifecycleRestart = lifecycleAction{"restart", "Reinicia contenedores", "reiniciado",
		func(ctx context.Context, s docker.Service, id string) error { return s.RestartContainer(ctx, id) }}
)

func newLifecycleCmd(deps Deps, a lifecycleAction) *cobra.Command {
	return &cobra.Command{
		Use:   a.use + " <contenedor>...",
		Short: a.short,
		Args:  needArgs(1, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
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
		Use:   "rm <contenedor>...",
		Short: "Elimina contenedores (pide confirmación)",
		Args:  needArgs(1, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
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
		Use:   "stats [contenedor]...",
		Short: "Muestra el uso de recursos de contenedores en ejecución",
		Args:  needArgs(0, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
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
			rows, err := sampleAll(ctx, svc, cs)
			if err != nil {
				return err
			}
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
		},
	}
}

// sampleAll takes one reading per container, in parallel because each
// StatsOnce can take about a second on a real engine. Order is preserved.
func sampleAll(ctx context.Context, svc docker.Service, cs []docker.Container) ([]statsRow, error) {
	rows := make([]statsRow, len(cs))
	errs := make([]error, len(cs))
	var wg sync.WaitGroup
	for i, c := range cs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := svc.StatsOnce(ctx, c.ID)
			if err != nil {
				errs[i] = fmt.Errorf("%s: %w", containerName(c), err)
				return
			}
			rows[i] = statsRow{Name: containerName(c), ID: c.ID, StatsSample: s}
		}()
	}
	wg.Wait()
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
		Use:   "shell <contenedor>",
		Short: "Abre una shell interactiva dentro de un contenedor",
		Args:  needArgs(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			// Check the terminal first: it needs no engine and fails fast in scripts.
			if !isTTY(deps) {
				return usageErrorf("«shell» necesita una terminal interactiva")
			}
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			if err := e.runner.LookPath(); err != nil {
				return errors.New("se necesita el comando docker en el PATH para abrir una shell")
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
	cmd.Flags().StringVar(&shellCmd, "cmd", "", "shell a ejecutar (por defecto bash y, si no existe, sh)")
	return cmd
}

// execShell runs `docker exec -it <id> <shell>` attached to our terminal.
// With no shell configured it tries bash first and falls back to sh when
// docker reports "cannot execute" or "not found" (exit 126/127).
// Any other exit status is the user's own shell ending, so it is not an error.
func (e *dockerEnv) execShell(ctx context.Context, c docker.Container, shell string) error {
	candidates := []string{shell}
	if shell == "" {
		candidates = []string{"bash", "sh"}
	}
	for i, sh := range candidates {
		cmd := e.runner.Command(ctx, "", "exec", "-it", c.ID, sh)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = e.deps.Stdin, e.deps.Stdout, e.deps.Stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return err // nil, or the process could not be started at all
		}
		code := exitErr.ExitCode()
		if code != 126 && code != 127 {
			return nil
		}
		if i == len(candidates)-1 {
			return fmt.Errorf("no se encontró la shell «%s» en %s", sh, containerName(c))
		}
	}
	return nil
}
