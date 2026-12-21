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
		Use:               "rm <imagen>...",
		ValidArgsFunction: completeImages(deps, -1),
		Short:             "Elimina imágenes (pide confirmación)",
		Args:              needArgs(1, -1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			e := newDockerEnv(deps, cmd)
			defer e.close()
			svc, err := e.ready(ctx)
			if err != nil {
				return err
			}
			list, err := svc.ListImages(ctx)
			if err != nil {
				return err
			}
			// Always show what is about to go, even with --quiet.
			lines, freed := describeImageRefs(list, args, force)
			e.printer.Infof("Se eliminarán:\n  %s\nSe liberarán ~%s\n", strings.Join(lines, "\n  "), output.Bytes(uint64(freed)))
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
					errs = append(errs, err) // it already names the image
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

// describeImageRefs explains what removing each reference would do, one
// line per ref ("app:1  100MiB"), and adds up the space it would free.
//
// It only informs the confirmation: the references still go to the engine
// as given, which has the last word. The cases it tells apart are the ones
// where "rm" frees less than the image size: a tag shared with other tags
// only removes the tag, and an image with several tags removed by ID needs
// --force. An image named twice is counted once.
func describeImageRefs(list []docker.Image, refs []string, force bool) (lines []string, freed int64) {
	counted := map[string]bool{}
	for _, ref := range refs {
		im, byTag, ok := findImage(list, ref)
		if !ok {
			lines = append(lines, ref+"  (no encontrada)")
			continue
		}
		size := max(im.Size, 0)
		var note string
		switch {
		case byTag && len(im.Tags) > 1:
			size, note = 0, fmt.Sprintf(" (también se llama %s: solo se quita esta etiqueta)", strings.Join(otherTags(im.Tags, ref), ", "))
		case !byTag && len(im.Tags) > 1 && !force:
			size, note = 0, " (tiene varias etiquetas: sin --force no se eliminará)"
		}
		lines = append(lines, fmt.Sprintf("%s  %s%s", ref, output.Bytes(uint64(size)), note))
		if size > 0 && !counted[im.ID] {
			counted[im.ID] = true
			freed += size
		}
	}
	return lines, freed
}

// findImage finds the image a reference names, the way the engine does: by
// tag ("app" means "app:latest") or by ID or ID prefix, with or without
// "sha256:". byTag reports which of the two matched.
func findImage(list []docker.Image, ref string) (im docker.Image, byTag, ok bool) {
	tag := ref
	if !strings.Contains(ref[strings.LastIndex(ref, "/")+1:], ":") {
		tag += ":latest"
	}
	for _, img := range list {
		for _, t := range img.Tags {
			if t == ref || t == tag {
				return img, true, true
			}
		}
	}
	id := strings.TrimPrefix(ref, "sha256:")
	if id == "" {
		return docker.Image{}, false, false
	}
	for _, img := range list {
		if strings.HasPrefix(strings.TrimPrefix(img.ID, "sha256:"), id) {
			return img, false, true
		}
	}
	return docker.Image{}, false, false
}

// otherTags returns tags without the one that was named.
func otherTags(tags []string, named string) []string {
	var out []string
	for _, t := range tags {
		if t != named && t != named+":latest" {
			out = append(out, t)
		}
	}
	return out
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
				return err // it already names the image
			}
			e.info("✓ descargada %s", args[0])
			return nil
		},
	}
}
