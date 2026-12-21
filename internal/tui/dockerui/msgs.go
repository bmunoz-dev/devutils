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
