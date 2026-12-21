package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/output"
)

// newImagesCmd builds `docker images`: with no subcommand it lists images;
// `rm` and `pull` are its subcommands.
func newImagesCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "images",
		Short: "Lista, descarga y elimina imágenes",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(cmd.Context())
			if err != nil {
				return err
			}
			list, err := svc.ListImages(cmd.Context())
			if err != nil {
				return err
			}
			if e.json {
				return e.printer.JSON(normalizeImages(list))
			}
			if len(list) == 0 {
				e.info("No hay imágenes.")
				return nil
			}
			e.printer.Table([]string{"REPOSITORIO:TAG", "ID", "TAMAÑO", "CREADA", "EN USO"}, imageRows(list))
			return nil
		},
	}
	cmd.AddCommand(newImagesRmCmd(deps), newImagesPullCmd(deps))
	return cmd
}

// normalizeImages makes the JSON contract stable: tags are [] never null.
func normalizeImages(list []docker.Image) []docker.Image {
	out := make([]docker.Image, len(list))
	for i, im := range list {
		if im.Tags == nil {
			im.Tags = []string{}
		}
		out[i] = im
	}
	return out
}

// imageRows renders one row per tag (an image with two tags shows twice);
// untagged images show "<none>".
func imageRows(list []docker.Image) [][]string {
	var rows [][]string
	for _, im := range list {
		tags := im.Tags
		if len(tags) == 0 {
			tags = []string{"<none>"}
		}
		inUse := "no"
		if im.Containers > 0 {
			inUse = "sí"
		}
		for _, tag := range tags {
			rows = append(rows, []string{
				tag, shortImageID(im.ID), output.Bytes(uint64(max(im.Size, 0))),
				im.Created.Format("2006-01-02"), inUse,
			})
		}
	}
	return rows
}

// shortImageID drops the "sha256:" prefix and keeps 12 characters.
func shortImageID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	return id
}

func newImagesRmCmd(deps Deps) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "rm <imagen>...",
		Short: "Elimina imágenes (pide confirmación)",
		Args:  needArgs(1, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			// Always show what is about to go, even with --quiet.
			e.printer.Infof("Se eliminarán: %s\n", strings.Join(args, ", "))
			if !e.yes {
				ok, err := confirm(deps, fmt.Sprintf("¿Eliminar %d imagen(es)?", len(args)))
				if err != nil {
					return err
				}
				if !ok {
					e.info("Cancelado.")
					return nil
				}
			}
			// The engine accepts a tag or an ID, so references go through as given.
			var errs []error
			for _, ref := range args {
				if err := svc.RemoveImage(ctx, ref, force); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", ref, err))
					continue
				}
				e.info("✓ eliminada %s", ref)
			}
			return errors.Join(errs...)
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "elimina aunque esté en uso o tenga varias etiquetas")
	return cmd
}

func newImagesPullCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "pull <imagen>",
		Short: "Descarga una imagen",
		Args:  needArgs(1, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			// Engine progress goes to stderr so stdout stays clean.
			if err := svc.PullImage(ctx, args[0], deps.Stderr); err != nil {
				return fmt.Errorf("%s: %w", args[0], err)
			}
			e.info("✓ descargada %s", args[0])
			return nil
		},
	}
}
