package cli

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// completeTimeout bounds how long a <tab> may wait for the engine.
const completeTimeout = 2 * time.Second

// completeFrom builds the function Cobra calls on <tab> to suggest arguments.
// list returns the candidates; those already typed or not starting with the
// current word are dropped. maxArgs is how many arguments the command takes
// (< 0 = no limit).
//
// Completion runs while the user is typing, so it stays silent and never
// starts the engine: it uses connect, not ready, and on any failure list
// simply has nothing to suggest.
func completeFrom(deps Deps, maxArgs int, list func(ctx context.Context, e *dockerEnv) []string) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if maxArgs >= 0 && len(args) >= maxArgs {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		e := newDockerEnv(deps, cmd)
		defer e.close()
		if err := e.connect(); err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), completeTimeout)
		defer cancel()
		var out []string
		for _, name := range list(ctx, e) {
			if strings.HasPrefix(name, toComplete) && !slices.Contains(args, name) {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

// completeContainers suggests the names of the containers that keep accepts.
func completeContainers(deps Deps, maxArgs int, keep func(docker.Container) bool) cobra.CompletionFunc {
	return completeFrom(deps, maxArgs, func(ctx context.Context, e *dockerEnv) []string {
		all, err := e.svc.ListContainers(ctx, true)
		if err != nil {
			return nil
		}
		var names []string
		for _, c := range all {
			if keep(c) {
				names = append(names, containerName(c))
			}
		}
		return names
	})
}

// Filters for completeContainers: each command suggests only the containers
// it can act on.
func anyContainer(docker.Container) bool       { return true }
func runningContainer(c docker.Container) bool { return c.State == docker.StateRunning }
func stoppedContainer(c docker.Container) bool {
	return c.State == docker.StateExited || c.State == docker.StateCreated
}

// completeProjects suggests Compose projects. With the engine down it still
// offers those in the registry and the config, which need no engine.
func completeProjects(deps Deps) cobra.CompletionFunc {
	return completeFrom(deps, 1, func(ctx context.Context, e *dockerEnv) []string {
		comp, err := e.composeFor()
		if err != nil {
			return nil
		}
		reg, err := comp.Registry.Load()
		if err != nil {
			return nil
		}
		// On error containers is nil, which DiscoverProjects accepts.
		containers, _ := e.svc.ListContainers(ctx, true)
		var names []string
		for _, p := range docker.DiscoverProjects(containers, reg, e.cfg.Compose.Projects) {
			names = append(names, p.Name)
		}
		return names
	})
}

// completeProjectsOrFolders suggests projects and, when none fits what was
// typed, folders.
func completeProjectsOrFolders(deps Deps) cobra.CompletionFunc {
	projects := completeProjects(deps)
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if names, directive := projects(cmd, args, toComplete); len(names) > 0 {
			return names, directive
		}
		return completeFolders(cmd, args, toComplete)
	}
}

// completeImages suggests the tags of the local images.
func completeImages(deps Deps, maxArgs int) cobra.CompletionFunc {
	return completeFrom(deps, maxArgs, func(ctx context.Context, e *dockerEnv) []string {
		list, err := e.svc.ListImages(ctx)
		if err != nil {
			return nil
		}
		var tags []string
		for _, im := range list {
			tags = append(tags, im.Tags...)
		}
		return tags
	})
}

// completeFolders lets the shell suggest folders only.
func completeFolders(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return nil, cobra.ShellCompDirectiveFilterDirs
}
