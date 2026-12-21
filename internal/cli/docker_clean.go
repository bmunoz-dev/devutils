package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/output"
)

// categoryLabels are the Spanish titles of the cleanup categories.
var categoryLabels = map[docker.CleanCategory]string{
	docker.CleanContainers:       "Contenedores detenidos",
	docker.CleanDanglingImages:   "Imágenes colgantes",
	docker.CleanUnusedImages:     "Imágenes sin uso",
	docker.CleanNetworks:         "Redes sin uso",
	docker.CleanBuildCache:       "Caché de build",
	docker.CleanAnonymousVolumes: "Volúmenes anónimos",
	docker.CleanNamedVolumes:     "Volúmenes con nombre",
}

func newCleanCmd(deps Deps) *cobra.Command {
	var opts docker.CleanOptions
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "clean",
		Short: "Libera espacio: contenedores detenidos, imágenes colgantes, redes y caché",
		Long: "Libera espacio de forma conservadora. Por defecto solo toca contenedores detenidos,\n" +
			"imágenes colgantes, redes sin uso y caché de build. Las imágenes sin uso y los\n" +
			"volúmenes necesitan una opción explícita; los volúmenes con nombre (donde viven\n" +
			"las bases de datos) piden además una segunda confirmación.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			plan, err := docker.BuildCleanPlan(ctx, svc, opts)
			if err != nil {
				return err
			}
			if dryRun && e.json {
				return e.printer.JSON(normalizePlan(plan))
			}
			if len(plan.Items) == 0 {
				e.info("Nada que limpiar.")
				return nil
			}
			if !e.json {
				printPlan(e, plan)
			}
			if dryRun {
				return nil
			}
			if ok, err := confirmClean(e, plan); err != nil || !ok {
				return err
			}
			reclaimed, execErr := docker.ExecuteCleanPlan(ctx, svc, plan)
			// Report what was freed even when some step failed.
			e.info("✓ Liberados %s", output.Bytes(reclaimed))
			return execErr
		},
	}
	f := cmd.Flags()
	f.BoolVar(&opts.Images, "images", false, "incluye todas las imágenes sin uso, no solo las colgantes")
	f.BoolVar(&opts.Volumes, "volumes", false, "incluye los volúmenes anónimos sin uso")
	f.BoolVar(&opts.NamedVolumes, "named-volumes", false, "incluye los volúmenes con nombre sin uso (¡pueden contener datos!)")
	f.BoolVar(&opts.BuildCache, "build-cache", false, "incluye la caché de build (ya forma parte de la limpieza por defecto)")
	f.BoolVar(&dryRun, "dry-run", false, "solo muestra el plan, sin borrar nada")
	return cmd
}

// normalizePlan makes the JSON contract stable: empty lists are [].
func normalizePlan(p docker.CleanPlan) docker.CleanPlan {
	if p.Items == nil {
		p.Items = []docker.CleanItem{}
	}
	if p.Categories == nil {
		p.Categories = []docker.CleanCategory{}
	}
	return p
}

// printPlan shows the plan on stdout, grouped by category.
func printPlan(e *dockerEnv, plan docker.CleanPlan) {
	out := e.printer.Out()
	for _, cat := range plan.Categories {
		var items []docker.CleanItem
		var size int64
		for _, it := range plan.Items {
			if it.Category == cat {
				items = append(items, it)
				size += it.Size
			}
		}
		switch {
		case cat == docker.CleanNetworks:
			// Networks are pruned by the engine and cannot be listed or sized.
			fmt.Fprintf(out, "%s (sin tamaño)\n", categoryLabels[cat])
		case len(items) == 0:
			continue
		default:
			header := fmt.Sprintf("%s (%d", categoryLabels[cat], len(items))
			if size > 0 { // containers have no known size
				header += ", " + output.Bytes(uint64(size))
			}
			fmt.Fprintln(out, header+")")
			for _, it := range items {
				fmt.Fprintf(out, "  %s\n", itemText(it))
			}
		}
	}
	fmt.Fprintf(out, "\nSe liberarán ~%s\n", output.Bytes(uint64(plan.TotalSize)))
}

func itemText(it docker.CleanItem) string {
	if it.Size > 0 {
		return fmt.Sprintf("%s  %s", it.Name, output.Bytes(uint64(it.Size)))
	}
	return it.Name
}

// confirmClean asks for the general confirmation and, when the plan removes
// named volumes, a second one that lists each of them. --yes skips both.
// It reports false when the user declined.
func confirmClean(e *dockerEnv, plan docker.CleanPlan) (bool, error) {
	if e.yes {
		return true, nil
	}
	ok, err := confirm(e.deps, fmt.Sprintf("¿Limpiar ~%s?", output.Bytes(uint64(plan.TotalSize))))
	if err != nil || !ok {
		if err == nil {
			e.info("Cancelado.")
		}
		return false, err
	}
	var named []string
	for _, it := range plan.Items {
		if it.Category == docker.CleanNamedVolumes {
			named = append(named, it.Name)
		}
	}
	if len(named) == 0 {
		return true, nil
	}
	e.printer.Infof("Volúmenes con nombre que se eliminarán (los datos no se pueden recuperar):\n  %s\n", strings.Join(named, "\n  "))
	ok, err = confirm(e.deps, fmt.Sprintf("¿Eliminar definitivamente %d volumen(es) con nombre?", len(named)))
	if err == nil && !ok {
		e.info("Cancelado.")
	}
	return ok, err
}
