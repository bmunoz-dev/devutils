package dockerui

import (
	"time"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// Messages the panel receives from its own commands. Bubble Tea runs every
// tea.Cmd in a goroutine and hands the message it returns to Update, so these
// are the only way background work (engine calls, stats streams, timers)
// reaches the model.

// containersLoadedMsg carries the result of listing all containers.
type containersLoadedMsg struct {
	list []docker.Container
	err  error
}

// statsMsg is one reading from a container's stats stream. ok=false means
// the stream ended (the container stopped, or the stream was cancelled or
// could not be opened).
//
// gen and src are not in the original design: gen identifies the stream the
// message came from, so a late message from a stream that was already
// replaced is ignored instead of touching the new one; src is the channel to
// read the next sample from.
type statsMsg struct {
	id     string
	gen    uint64
	src    <-chan docker.StatsSample
	sample docker.StatsSample
	ok     bool
}

// actionDoneMsg reports that an action on a container or project finished.
// label is the Spanish text shown in the status line on success; on failure
// the status reads "<failLabel>: <err>" (or "<label>: <err>" when failLabel
// is empty).
type actionDoneMsg struct {
	label     string
	failLabel string
	err       error
}

// tickMsg fires every refresh interval to reload the container list.
type tickMsg time.Time

// imagesLoadedMsg carries the result of listing the images. gen is the
// request it answers; an older request that finishes late is ignored.
type imagesLoadedMsg struct {
	gen  uint64
	list []docker.Image
	err  error
}

// pullLineMsg is the latest progress line of the pull with generation gen.
// src is the channel to read the next line from.
type pullLineMsg struct {
	gen  uint64
	line string
	src  <-chan string
}

// pullDoneMsg reports the end of the pull with generation gen.
type pullDoneMsg struct {
	gen uint64
	ref string
	err error
}

// cleanupLoadedMsg carries the default cleanup plan shown in the cleanup tab
// and the unused named volumes the wizard may offer. gen works as in
// imagesLoadedMsg.
type cleanupLoadedMsg struct {
	gen   uint64
	plan  docker.CleanPlan
	named []docker.CleanItem
	err   error
}

// wizardPlanMsg carries the plan built from the wizard's choices.
type wizardPlanMsg struct {
	plan docker.CleanPlan
	err  error
}

// cleanDoneMsg reports the end of a cleanup: what was freed and, if some
// step failed, the joined errors.
type cleanDoneMsg struct {
	reclaimed uint64
	err       error
}

// composeDoneMsg reports that a docker compose command (run on the terminal
// with tea.ExecProcess) finished. follow asks to open the logs of the
// project afterwards (up wizard); stderr is the last line Compose wrote to
// stderr, shown when it failed.
type composeDoneMsg struct {
	project docker.Project
	action  docker.ComposeAction
	follow  bool
	err     error
	stderr  string
}

// registryMsg carries the project registry after remembering a project; err
// is a failure to save or read it, shown as a warning.
type registryMsg struct {
	list []docker.Project
	err  error
}
