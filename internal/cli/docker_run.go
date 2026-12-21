package cli

import (
	"context"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// defaultRunSettle is how long `run` watches a new container before saying
// that it is running. Many fail right after starting (Postgres without a
// password, for example), and "✓" would be misleading then.
const defaultRunSettle = time.Second

func newRunCmd(deps Deps) *cobra.Command {
	var opts docker.RunOptions
	cmd := &cobra.Command{
		Use:   "run <imagen> [-- comando...]",
		Short: "Crea y arranca un contenedor a partir de una imagen",
		Long: "Crea un contenedor a partir de una imagen y lo arranca en segundo plano.\n" +
			"Si la imagen no está en el equipo, la descarga.\n\n" +
			"Las opciones pueden ir antes o después de la imagen. Para cambiar el comando\n" +
			"que ejecuta el contenedor, escríbelo después de «--».",
		Args:              runArgs,
		ValidArgsFunction: completeImages(deps, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			image := args[0]
			opts.Command = args[1:]
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			id, err := docker.RunContainer(ctx, e.runner, image, opts, deps.Stderr)
			if err != nil {
				e.warnLeftover(ctx, svc, id)
				return err
			}
			c, found, err := e.settle(ctx, svc, id)
			if err != nil {
				return err
			}
			switch {
			// With --rm a container that ended is gone, or about to be: the
			// engine may still list it for an instant while deleting it.
			case !found || opts.Remove && c.State != docker.StateRunning:
				if !found {
					c = docker.Container{ID: id, Name: opts.Name, Image: image}
				}
				c.State = docker.StateExited
				e.info("El contenedor ya terminó y se eliminó (--rm).")
			case c.State != docker.StateRunning:
				e.info("El contenedor «%s» se creó, pero ya no está en ejecución (%s). Mira su salida con: devutils docker logs %s", containerName(c), c.Status, containerName(c))
			default:
				ports := docker.PortsText(c.Ports)
				if ports != "" {
					ports = " (" + ports + ")"
				}
				e.info("✓ en ejecución %s%s", containerName(c), ports)
			}
			if e.json {
				return e.printer.JSON(normalizeContainers([]docker.Container{c})[0])
			}
			return nil
		},
	}
	f := cmd.Flags()
	// The words in backquotes are the value names shown in the help.
	// StringArray, unlike StringSlice, does not split values at commas.
	f.StringVar(&opts.Name, "name", "", "`nombre` del contenedor (si falta, Docker inventa uno)")
	f.StringArrayVarP(&opts.Ports, "publish", "p", nil, "publica un puerto, `equipo:contenedor` (se puede repetir)")
	f.StringArrayVarP(&opts.Env, "env", "e", nil, "variable de entorno, `CLAVE=valor` (se puede repetir)")
	f.StringArrayVarP(&opts.Volumes, "volume", "v", nil, "monta un volumen o una carpeta, `origen:destino` (se puede repetir)")
	f.BoolVar(&opts.Remove, "rm", false, "elimina el contenedor cuando termine")
	return cmd
}

// runArgs accepts one image and, after "--", the container's command.
// Without the "--" an option meant for the command ("ls -l") would be taken
// as one of ours, so it is required.
func runArgs(cmd *cobra.Command, args []string) error {
	own := cmd.ArgsLenAtDash() // arguments before "--"; -1 without it
	if own < 0 {
		own = len(args)
	}
	switch {
	case own == 0 || strings.TrimSpace(args[0]) == "":
		return usageErrorf("«%s» necesita una imagen; mira «%s --help»", cmd.CommandPath(), cmd.CommandPath())
	case own > 1:
		return usageErrorf("«%s» acepta una sola imagen (sobra «%s»); el comando del contenedor va después de «--»", cmd.CommandPath(), args[1])
	}
	return nil
}

// settle waits a moment and returns the container as it is then. It returns
// early if it stops running; found is false if it no longer exists.
func (e *dockerEnv) settle(ctx context.Context, svc docker.Service, id string) (c docker.Container, found bool, err error) {
	total := e.deps.RunSettle
	if total == 0 {
		total = defaultRunSettle
	}
	const checks = 5
	for range checks {
		select {
		case <-ctx.Done():
			return c, found, ctx.Err()
		case <-time.After(total / checks):
		}
		c, found, err = findByID(ctx, svc, id)
		if err != nil || !found || c.State != docker.StateRunning {
			break
		}
	}
	return c, found, err
}

func findByID(ctx context.Context, svc docker.Service, id string) (docker.Container, bool, error) {
	all, err := svc.ListContainers(ctx, true)
	if err != nil {
		return docker.Container{}, false, err
	}
	for _, c := range all {
		if c.ID == id {
			return c, true, nil
		}
	}
	return docker.Container{}, false, nil
}

// warnLeftover tells the user when a failed `run` left its container behind:
// it keeps the name, so trying again with the same one would fail.
func (e *dockerEnv) warnLeftover(ctx context.Context, svc docker.Service, id string) {
	if id == "" || ctx.Err() != nil {
		return
	}
	if c, found, err := findByID(ctx, svc, id); err == nil && found {
		e.printer.Infof("El contenedor «%s» quedó creado, pero sin arrancar. Elimínalo con: devutils docker rm %s\n", containerName(c), containerName(c))
	}
}
