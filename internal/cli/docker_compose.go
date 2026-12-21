package cli

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// newComposeCmd builds the `docker compose` group.
func newComposeCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "compose",
		Short: "Gestiona proyectos de Docker Compose",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageErrorf("comando desconocido «%s» para «%s»", args[0], cmd.CommandPath())
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(
		newComposeLsCmd(deps),
		newComposeActionCmd(deps, docker.ActionUp, "Levanta un proyecto (up -d)"),
		newComposeActionCmd(deps, docker.ActionDown, "Detiene y elimina un proyecto (pide confirmación)"),
		newComposeActionCmd(deps, docker.ActionRestart, "Reinicia un proyecto"),
		newComposeActionCmd(deps, docker.ActionBuild, "Construye las imágenes de un proyecto"),
		newComposeActionCmd(deps, docker.ActionLogs, "Muestra los logs de un proyecto"),
		newComposeAddCmd(deps),
	)
	return cmd
}

// composeFor builds the Compose helper with the registry from Deps.
func (e *dockerEnv) composeFor() (docker.Compose, error) {
	path := e.deps.RegistryPath
	if path == "" {
		p, err := docker.DefaultRegistryPath()
		if err != nil {
			return docker.Compose{}, err
		}
		path = p
	}
	return docker.Compose{Runner: e.runner, Registry: docker.Registry{Path: path}}, nil
}

// discover lists the projects from live containers, the registry and the
// config file.
func (e *dockerEnv) discover(ctx context.Context, svc docker.Service, comp docker.Compose) ([]docker.Project, error) {
	containers, err := svc.ListContainers(ctx, true)
	if err != nil {
		return nil, err
	}
	reg, err := comp.Registry.Load()
	if err != nil {
		return nil, err
	}
	return docker.DiscoverProjects(containers, reg, e.cfg.Compose.Projects), nil
}

// remember saves projects in the registry. Failing to save never fails the
// command: it only prints a warning.
func (e *dockerEnv) remember(comp docker.Compose, ps []docker.Project) {
	if err := comp.Remember(ps); err != nil {
		e.printer.Errorf("aviso: no se pudo guardar el registro de proyectos: %v\n", err)
	}
}

// findProject resolves a project by exact name or unique prefix. An empty,
// ambiguous or unknown name is a usage error (an empty one would be a
// prefix of every project).
func findProject(ps []docker.Project, query string) (docker.Project, error) {
	if strings.TrimSpace(query) == "" {
		return docker.Project{}, usageErrorf("falta el nombre del proyecto")
	}
	var prefixed []docker.Project
	for _, p := range ps {
		if p.Name == query {
			return p, nil
		}
		if strings.HasPrefix(p.Name, query) {
			prefixed = append(prefixed, p)
		}
	}
	switch len(prefixed) {
	case 0:
		return docker.Project{}, usageErrorf("no hay ningún proyecto que coincida con «%s»", query)
	case 1:
		return prefixed[0], nil
	}
	names := make([]string, len(prefixed))
	for i, p := range prefixed {
		names[i] = p.Name
	}
	return docker.Project{}, usageErrorf("nombre ambiguo, coincide con: %s; usa el nombre completo", strings.Join(names, ", "))
}

func newComposeLsCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "ls",
		Short: "Lista los proyectos de Compose conocidos",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			comp, err := e.composeFor()
			if err != nil {
				return err
			}
			ps, err := e.discover(ctx, svc, comp)
			if err != nil {
				return err
			}
			e.remember(comp, ps)
			if e.json {
				return e.printer.JSON(normalizeProjects(ps))
			}
			if len(ps) == 0 {
				e.info("No hay proyectos de Compose. Levanta uno desde su carpeta con «devutils docker up» o regístralo con «devutils docker compose add <carpeta>».")
				return nil
			}
			rows := make([][]string, len(ps))
			for i, p := range ps {
				rows[i] = []string{p.Name, docker.ProjectStateLabel(p.State), fmt.Sprint(len(p.Containers)), orDash(p.WorkingDir)}
			}
			e.printer.Table([]string{"PROYECTO", "ESTADO", "CONTENEDORES", "CARPETA"}, rows)
			return nil
		},
	}
}

// normalizeProjects makes empty slices [] (never null) in the JSON output.
func normalizeProjects(ps []docker.Project) []docker.Project {
	out := make([]docker.Project, len(ps))
	for i, p := range ps {
		if p.ConfigFiles == nil {
			p.ConfigFiles = []string{}
		}
		if p.Containers == nil {
			p.Containers = []docker.Container{}
		}
		p.Containers = normalizeContainers(p.Containers)
		out[i] = p
	}
	return out
}

// newComposeActionCmd builds up/down/restart/build/logs, which differ only
// in the action, a confirmation for down and one flag each.
func newComposeActionCmd(deps Deps, action docker.ComposeAction, short string) *cobra.Command {
	var opts docker.ComposeOpts
	cmd := &cobra.Command{
		Use:               string(action) + " <proyecto>",
		ValidArgsFunction: completeProjects(deps),
		Short:             short,
		Args:              needArgs(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			comp, err := e.composeFor()
			if err != nil {
				return err
			}
			ps, err := e.discover(ctx, svc, comp)
			if err != nil {
				return err
			}
			p, err := findProject(ps, args[0])
			if err != nil {
				return err
			}
			if action == docker.ActionDown && !e.yes {
				e.printer.Infof("Se detendrá y eliminará el proyecto «%s» (contenedores: %s)\n", p.Name, containerList(p.Containers))
				ok, err := confirm(deps, fmt.Sprintf("¿Ejecutar «down» en «%s»?", p.Name))
				if err != nil {
					return err
				}
				if !ok {
					e.info("Cancelado.")
					return nil
				}
			}
			return e.runCompose(ctx, comp, ps, p, action, opts)
		},
	}
	switch action {
	case docker.ActionUp:
		cmd.Flags().BoolVar(&opts.Build, "build", false, "reconstruye las imágenes antes de levantar")
	case docker.ActionLogs:
		cmd.Flags().BoolVarP(&opts.Follow, "follow", "f", false, "sigue los logs en vivo")
	}
	return cmd
}

// runCompose runs an action on p and, if it works, remembers p along with the
// other known projects ps. `docker up` and `docker compose ...` share it.
func (e *dockerEnv) runCompose(ctx context.Context, comp docker.Compose, ps []docker.Project, p docker.Project, action docker.ComposeAction, opts docker.ComposeOpts) error {
	// Compose prints its own progress on stderr, so stdout stays for data (logs).
	if err := comp.Run(ctx, p, action, opts, e.deps.Stdout, e.deps.Stderr); err != nil {
		return err
	}
	// p goes last because the newer value wins.
	e.remember(comp, append(slices.Clone(ps), p))
	// Logs are their own result: a "✓" line after them adds nothing.
	if done, ok := composeDone[action]; ok {
		e.info("✓ %s «%s»", done, p.Name)
	}
	return nil
}

// composeDone is the past participle shown in the ✓ line. logs has none:
// the logs themselves are the output.
var composeDone = map[docker.ComposeAction]string{
	docker.ActionUp:      "levantado",
	docker.ActionDown:    "eliminado",
	docker.ActionRestart: "reiniciado",
	docker.ActionBuild:   "construido",
}

// containerList names a project's containers for the confirmation text.
func containerList(cs []docker.Container) string {
	if len(cs) == 0 {
		return "ninguno"
	}
	names := make([]string, len(cs))
	for i, c := range cs {
		names[i] = containerName(c)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func newComposeAddCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:               "add <carpeta>",
		ValidArgsFunction: completeFolders,
		Short:             "Registra la carpeta de un proyecto de Compose",
		Args:              needArgs(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e := newDockerEnv(deps, cmd)
			// No engine needed: this only reads the folder and writes the registry.
			p, err := docker.ProjectFromDir(args[0])
			if err != nil {
				return err
			}
			comp, err := e.composeFor()
			if err != nil {
				return err
			}
			if err := comp.Remember([]docker.Project{p}); err != nil {
				return err
			}
			e.info("✓ Proyecto «%s» registrado", p.Name)
			return nil
		},
	}
}
