package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// groupDockerShortcuts is the Cobra group that keeps the Docker shortcuts in
// their own section of the root help.
const groupDockerShortcuts = "docker-shortcuts"

// groupMarkdownShortcuts is the same for the Markdown ones.
const groupMarkdownShortcuts = "markdown-shortcuts"

// addDockerShortcuts hangs a short form of each `docker` subcommand from the
// root: `dps` is `docker ps`. `docker engine status` also gets its own,
// `dstatus`, so checking the engine takes a single word.
//
// Every utility gets its own prefix letter (d = Docker, m = Markdown), so a future `gps`
// or `kps` cannot collide with these.
//
// A Cobra command can only have one parent, so the same *cobra.Command cannot
// be in both places. Calling the constructor again gives a second command
// with the same flags, validation and RunE: no logic is duplicated, and an
// option added to `docker ps` shows up in `dps` by itself.
func addDockerShortcuts(root *cobra.Command, deps Deps) {
	root.AddGroup(&cobra.Group{ID: groupDockerShortcuts, Title: "Atajos de Docker:"})
	for _, s := range []struct {
		name string
		cmd  *cobra.Command
	}{
		{"dps", newPsCmd(deps)},
		{"dlog", newLogsCmd(deps)},
		{"dstart", newLifecycleCmd(deps, lifecycleStart)},
		{"dstop", newStopCmd(deps)},
		{"drestart", newLifecycleCmd(deps, lifecycleRestart)},
		{"drm", newRmCmd(deps)},
		{"dstat", newStatsCmd(deps)},
		{"dsh", newShellCmd(deps)},
		{"dimg", newImagesCmd(deps)},
		{"dup", newUpCmd(deps)},
		{"drun", newRunCmd(deps)},
		{"dcomp", newComposeCmd(deps)},
		{"dclean", newCleanCmd(deps)},
		{"deng", newEngineCmd(deps)},
	} {
		root.AddCommand(asShortcut(s.cmd, s.name, "docker "+s.cmd.Name(), groupDockerShortcuts))
	}
	root.AddCommand(asShortcut(newEngineStatusCmd(deps), "dstatus", "docker engine status", groupDockerShortcuts))
}

// addMarkdownShortcuts does the same for `markdown`, with the letter m.
func addMarkdownShortcuts(root *cobra.Command, deps Deps) {
	root.AddGroup(&cobra.Group{ID: groupMarkdownShortcuts, Title: "Atajos de Markdown:"})
	root.AddCommand(asShortcut(newMarkdownHTMLCmd(deps), "mhtml", "markdown html", groupMarkdownShortcuts),
		asShortcut(newMarkdownViewCmd(deps), "mview", "markdown view", groupMarkdownShortcuts))
}

// asShortcut renames cmd, keeping the arguments of its usage line
// ("logs <contenedor>" becomes "dlog <contenedor>"), and makes its help say
// that it stands for the command full, in the section group.
func asShortcut(cmd *cobra.Command, name, full, group string) *cobra.Command {
	cmd.Use = name + strings.TrimPrefix(cmd.Use, cmd.Name())
	cmd.Short = fmt.Sprintf("%s [%s]", cmd.Short, full)
	cmd.GroupID = group
	return cmd
}
