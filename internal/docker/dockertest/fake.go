// Package dockertest provides an in-memory docker.Service for tests.
package dockertest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// Fake is an in-memory docker.Service. Fill the exported fields before use;
// it is safe for concurrent use (the TUI calls it from several goroutines).
// Mutating methods only record the call: they do not change the slices.
type Fake struct {
	Containers []docker.Container
	Images     []docker.Image
	Volumes    []docker.Volume
	Stats      map[string][]docker.StatsSample
	Details    map[string]docker.ContainerDetail // keyed by container ID
	LogText    map[string]string                 // keyed by container ID; returned by the Logs method
	Disk       docker.DiskUsage

	// PingFailures makes the next N Ping calls fail (simulates an engine that
	// is still starting); after that PingErr applies.
	PingFailures int
	PingErr      error

	// Errs injects an error per method name, e.g. Errs["ListImages"].
	Errs map[string]error

	// Reclaimed is returned by the Prune* methods that report a size.
	Reclaimed uint64

	// Calls records mutating calls as "<Method> <arg>". Read it directly only
	// when no other goroutine is using the fake; otherwise use CallLog.
	Calls []string

	mu sync.Mutex
}

var _ docker.Service = (*Fake)(nil)

// CallLog returns a copy of Calls, safe to use while other goroutines run.
func (f *Fake) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Calls...)
}

// record appends a call and returns the injected error for the method, if any.
func (f *Fake) record(method, arg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if arg == "" {
		f.Calls = append(f.Calls, method)
	} else {
		f.Calls = append(f.Calls, method+" "+arg)
	}
	return f.Errs[method]
}

// injected returns the injected error for a read-only method.
func (f *Fake) injected(method string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Errs[method]
}

// resolveID maps a container ID or name to its ID; unknown values pass
// through. Caller holds f.mu.
func (f *Fake) resolveID(idOrName string) string {
	for _, c := range f.Containers {
		if c.ID == idOrName || c.Name == idOrName {
			return c.ID
		}
	}
	return idOrName
}

// Ping fails PingFailures times, then returns PingErr.
func (f *Fake) Ping(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.PingFailures > 0 {
		f.PingFailures--
		return errors.New("dockertest: engine not ready")
	}
	return f.PingErr
}

// ListContainers returns running containers, or all of them when all is true.
func (f *Fake) ListContainers(ctx context.Context, all bool) ([]docker.Container, error) {
	if err := f.injected("ListContainers"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.Container
	for _, c := range f.Containers {
		if all || isUp(c.State) {
			out = append(out, c)
		}
	}
	return out, nil
}

// isUp reports whether the engine lists a container without all=true: like
// `docker ps`, that includes restarting and paused containers.
func isUp(s docker.ContainerState) bool {
	return s == docker.StateRunning || s == docker.StateRestarting || s == docker.StatePaused
}

// InspectContainer returns Details for the container (by ID or name), or a
// detail built from the container row when none was configured.
func (f *Fake) InspectContainer(ctx context.Context, id string) (docker.ContainerDetail, error) {
	if err := f.injected("InspectContainer"); err != nil {
		return docker.ContainerDetail{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	rid := f.resolveID(id)
	if d, ok := f.Details[rid]; ok {
		return d, nil
	}
	for _, c := range f.Containers {
		if c.ID == rid {
			return docker.ContainerDetail{Container: c}, nil
		}
	}
	return docker.ContainerDetail{}, fmt.Errorf("dockertest: no such container %q", id)
}

func (f *Fake) StartContainer(ctx context.Context, id string) error {
	return f.record("StartContainer", id)
}
func (f *Fake) StopContainer(ctx context.Context, id string) error {
	return f.record("StopContainer", id)
}
func (f *Fake) RestartContainer(ctx context.Context, id string) error {
	return f.record("RestartContainer", id)
}

func (f *Fake) RemoveContainer(ctx context.Context, id string, force bool) error {
	return f.record("RemoveContainer", id)
}

// Logs returns the text configured in Logs for the container.
func (f *Fake) Logs(ctx context.Context, id string, opts docker.LogOptions) (io.ReadCloser, error) {
	if err := f.injected("Logs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	text := f.LogText[f.resolveID(id)]
	f.mu.Unlock()
	return io.NopCloser(strings.NewReader(text)), nil
}

// StatsStream replays Stats[id] in order, then closes the channel. It also
// closes early (and its goroutine exits) when ctx is cancelled.
func (f *Fake) StatsStream(ctx context.Context, id string) (<-chan docker.StatsSample, error) {
	if err := f.injected("StatsStream"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	samples := append([]docker.StatsSample(nil), f.Stats[f.resolveID(id)]...)
	f.mu.Unlock()

	ch := make(chan docker.StatsSample)
	go func() {
		defer close(ch)
		for _, s := range samples {
			select {
			case ch <- s:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}

// StatsOnce returns the last configured sample, or an error if there is none.
func (f *Fake) StatsOnce(ctx context.Context, id string) (docker.StatsSample, error) {
	if err := f.injected("StatsOnce"); err != nil {
		return docker.StatsSample{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// Like the Engine, a container that exists but is not running has no stats.
	for _, c := range f.Containers {
		if (c.ID == id || c.Name == id) && c.State != docker.StateRunning {
			return docker.StatsSample{}, fmt.Errorf("dockertest: %q: %w", id, docker.ErrNotRunning)
		}
	}
	samples := f.Stats[f.resolveID(id)]
	if len(samples) == 0 {
		return docker.StatsSample{}, fmt.Errorf("dockertest: no stats for %q", id)
	}
	return samples[len(samples)-1], nil
}

func (f *Fake) ListImages(ctx context.Context) ([]docker.Image, error) {
	if err := f.injected("ListImages"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]docker.Image(nil), f.Images...), nil
}

func (f *Fake) RemoveImage(ctx context.Context, id string, force bool) error {
	return f.record("RemoveImage", id)
}

func (f *Fake) PullImage(ctx context.Context, ref string, progress io.Writer) error {
	return f.record("PullImage", ref)
}

func (f *Fake) ListVolumes(ctx context.Context) ([]docker.Volume, error) {
	if err := f.injected("ListVolumes"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]docker.Volume(nil), f.Volumes...), nil
}

func (f *Fake) RemoveVolume(ctx context.Context, name string) error {
	return f.record("RemoveVolume", name)
}

func (f *Fake) PruneContainers(ctx context.Context) (uint64, error) {
	return f.Reclaimed, f.record("PruneContainers", "")
}

func (f *Fake) PruneImages(ctx context.Context, all bool) (uint64, error) {
	return f.Reclaimed, f.record("PruneImages", fmt.Sprintf("all=%t", all))
}

func (f *Fake) PruneNetworks(ctx context.Context) error {
	return f.record("PruneNetworks", "")
}

func (f *Fake) PruneBuildCache(ctx context.Context) (uint64, error) {
	return f.Reclaimed, f.record("PruneBuildCache", "")
}

func (f *Fake) DiskUsage(ctx context.Context) (docker.DiskUsage, error) {
	if err := f.injected("DiskUsage"); err != nil {
		return docker.DiskUsage{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Disk, nil
}
