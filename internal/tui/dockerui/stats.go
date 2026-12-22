package dockerui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// statsWindow is how many samples the charts of a container show (about 60 s).
const statsWindow = 60

// stream is one open stats subscription.
type stream struct {
	gen    uint64          // unique per opened stream; tells stale messages apart
	ctx    context.Context // cancelled to close the stream
	cancel context.CancelFunc
}

// statsManager keeps one stats stream per running container and the recent
// samples of each one.
//
// It starts no goroutines of its own: reading a stream is a tea.Cmd that
// waits for the next sample and returns it as a statsMsg; handling that
// message stores the sample and issues the same command again. When the
// stream's channel closes, the last statsMsg has ok=false and the chain
// stops. Bubble Tea runs each command in its own goroutine, and the service
// closes the channel when the stream's context is cancelled, so cancelling a
// stream always lets its pending read finish: nothing leaks.
//
// All methods are called from the panel's Update, on one goroutine, so the
// maps need no locking.
type statsManager struct {
	svc     docker.Service
	root    context.Context // every stream context derives from it
	lastGen uint64
	streams map[string]*stream                          // by container ID
	rings   map[string]*docker.Ring[docker.StatsSample] // by container ID
}

// newStatsManager creates a manager whose streams all derive from root.
func newStatsManager(root context.Context, svc docker.Service) *statsManager {
	return &statsManager{
		svc:     svc,
		root:    root,
		streams: map[string]*stream{},
		rings:   map[string]*docker.Ring[docker.StatsSample]{},
	}
}

// active reports whether a stream is open for the container.
func (m *statsManager) active(id string) bool {
	_, ok := m.streams[id]
	return ok
}

// sync matches the open streams to a fresh container list: running
// containers without a stream get one, and streams of containers that are
// gone or no longer running are cancelled. Samples are kept only for running
// containers. It returns the commands that open the new streams (nil if
// there are none).
func (m *statsManager) sync(list []docker.Container) tea.Cmd {
	running := map[string]bool{}
	for _, c := range list {
		if c.State == docker.StateRunning {
			running[c.ID] = true
		}
	}
	for id := range m.streams {
		if !running[id] {
			m.stop(id)
		}
	}
	for id := range m.rings {
		if !running[id] {
			delete(m.rings, id)
		}
	}
	var cmds []tea.Cmd
	for _, c := range list {
		if running[c.ID] && !m.active(c.ID) {
			cmds = append(cmds, m.start(c.ID))
		}
	}
	return tea.Batch(cmds...)
}

// start registers a new stream for id and returns the command that opens it
// and waits for the first sample.
func (m *statsManager) start(id string) tea.Cmd {
	m.lastGen++
	ctx, cancel := context.WithCancel(m.root)
	s := &stream{gen: m.lastGen, ctx: ctx, cancel: cancel}
	m.streams[id] = s

	svc, gen := m.svc, s.gen
	return func() tea.Msg {
		ch, err := svc.StatsStream(ctx, id)
		if err != nil {
			// Usually the container stopped meanwhile; the next reload
			// tries again if it is still running.
			return statsMsg{id: id, gen: gen, ok: false}
		}
		return readSample(id, gen, ch)()
	}
}

// readSample returns the command that waits for the next sample on ch.
func readSample(id string, gen uint64, ch <-chan docker.StatsSample) tea.Cmd {
	return func() tea.Msg {
		sample, ok := <-ch
		return statsMsg{id: id, gen: gen, src: ch, sample: sample, ok: ok}
	}
}

// handle stores a sample and returns the command that reads the next one.
// When the stream ended it unregisters it and returns nil. Messages from a
// stream that was already stopped or replaced are ignored.
func (m *statsManager) handle(msg statsMsg) tea.Cmd {
	s, ok := m.streams[msg.id]
	if !ok || s.gen != msg.gen {
		return nil
	}
	if !msg.ok {
		m.stop(msg.id)
		return nil
	}
	ring, ok := m.rings[msg.id]
	if !ok {
		ring = docker.NewRing[docker.StatsSample](statsWindow)
		m.rings[msg.id] = ring
	}
	ring.Push(msg.sample)
	return readSample(msg.id, msg.gen, msg.src)
}

// stop cancels and unregisters the stream of id, if any.
func (m *statsManager) stop(id string) {
	if s, ok := m.streams[id]; ok {
		s.cancel()
		delete(m.streams, id)
	}
}

// stopAll cancels every stream (on quit).
func (m *statsManager) stopAll() {
	for id := range m.streams {
		m.stop(id)
	}
}

// samples returns the stored samples of id, oldest first (nil if none).
func (m *statsManager) samples(id string) []docker.StatsSample {
	if ring, ok := m.rings[id]; ok {
		return ring.Values()
	}
	return nil
}

// last returns the newest sample of id.
func (m *statsManager) last(id string) (docker.StatsSample, bool) {
	if ring, ok := m.rings[id]; ok {
		return ring.Last()
	}
	return docker.StatsSample{}, false
}
