package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// newUpCmd builds `docker up`: `compose up` without having to register the
// folder first.
func newUpCmd(deps Deps) *cobra.Command {
	var opts docker.ComposeOpts
	cmd := &cobra.Command{
		Use:   "up [proyecto|carpeta]",
		Short: "Levanta el proyecto de Compose de esta carpeta, o el que indiques",
		Long: "Levanta un proyecto de Compose en segundo plano y lo registra.\n\n" +
			"Sin argumento usa la carpeta actual. Con uno, acepta el nombre de un proyecto\n" +
			"conocido (o su comienzo) o una carpeta con un archivo compose. Si un proyecto y\n" +
			"una carpeta se llaman igual gana el proyecto; escribe «./nombre» para la carpeta.",
		Args:              needArgs(0, 1),
		ValidArgsFunction: completeProjectsOrFolders(deps),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			query := "."
			if len(args) > 0 {
				query = args[0]
			}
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
			p, err := findUpTarget(ps, query)
			if err != nil {
				return err
			}
			return e.runCompose(ctx, comp, ps, p, docker.ActionUp, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.Build, "build", false, "reconstruye las imágenes antes de levantar")
	return cmd
}

// findUpTarget decides what `up <query>` means. An exact project name beats a
// folder, and a folder beats the beginning of a project name: what matches in
// full is more likely to be what the user meant.
func findUpTarget(ps []docker.Project, query string) (docker.Project, error) {
	if strings.TrimSpace(query) == "" {
		return docker.Project{}, usageErrorf("falta el nombre del proyecto o la carpeta")
	}
	if query == "." || query == ".." || strings.ContainsAny(query, `/\`) {
		return projectInFolder(ps, query)
	}
	for _, p := range ps {
		if p.Name == query {
			return p, nil
		}
	}
	if info, err := os.Stat(query); err == nil && info.IsDir() {
		return projectInFolder(ps, query)
	}
	return findProject(ps, query)
}

// projectInFolder returns the project of a folder, reusing what is already
// known about it. The name is what matters: Compose treats the same name as
// the same project, and a different one as a new project with empty volumes.
func projectInFolder(ps []docker.Project, dir string) (docker.Project, error) {
	folder, err := docker.ProjectFromDir(dir)
	if err != nil {
		return docker.Project{}, usageErrorf("%v", err)
	}
	for _, p := range ps {
		if p.Name != folder.Name || len(p.Containers) == 0 {
			continue
		}
		// Containers keep the files they were created with (`-f` included).
		if p.WorkingDir == "" || sameFolder(p.WorkingDir, folder.WorkingDir) {
			return knownOr(p, folder), nil
		}
		// Two folders with the same project name: `up` would replace the
		// containers of the other one.
		return docker.Project{}, usageErrorf("ya hay contenedores de otro proyecto «%s», creado desde %s; bájalo antes o usa otro nombre aquí (COMPOSE_PROJECT_NAME en el archivo .env)", p.Name, p.WorkingDir)
	}
	// The folder may be in use under another name, given with `-p` or in the
	// config: keep that name. Several candidates are ambiguous, so none wins.
	var named []docker.Project
	for _, p := range ps {
		if (len(p.Containers) > 0 || p.Source == "config") && sameFolder(p.WorkingDir, folder.WorkingDir) {
			named = append(named, p)
		}
	}
	if len(named) == 1 {
		return knownOr(named[0], folder), nil
	}
	return folder, nil
}

// knownOr returns the known project, completed with the folder's data when
// its own is missing.
func knownOr(known, folder docker.Project) docker.Project {
	if known.WorkingDir == "" {
		known.WorkingDir = folder.WorkingDir
	}
	if len(known.ConfigFiles) == 0 {
		known.ConfigFiles = folder.ConfigFiles
	}
	return known
}

// sameFolder compares two paths, following symbolic links when they exist. An
// empty path is an unknown folder, equal to none (filepath.Abs would turn it
// into the current one).
func sameFolder(a, b string) bool {
	return a != "" && b != "" && realPath(a) == realPath(b)
}

func realPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}
