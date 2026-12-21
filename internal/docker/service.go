package docker

import (
	"context"
	"io"
)

// Service is everything the CLI and TUI need from a Docker engine. Real
// implementations talk to the engine; dockertest.Fake is the in-memory one.
type Service interface {
	// Ping checks that the engine answers.
	Ping(ctx context.Context) error

	ListContainers(ctx context.Context, all bool) ([]Container, error)
	InspectContainer(ctx context.Context, id string) (ContainerDetail, error)
	StartContainer(ctx context.Context, id string) error
	StopContainer(ctx context.Context, id string) error
	RestartContainer(ctx context.Context, id string) error
	RemoveContainer(ctx context.Context, id string, force bool) error

	// Logs returns demultiplexed plain-text lines. The caller must Close it.
	Logs(ctx context.Context, id string, opts LogOptions) (io.ReadCloser, error)
	// StatsStream closes the channel when ctx is done or the container stops.
	StatsStream(ctx context.Context, id string) (<-chan StatsSample, error)
	StatsOnce(ctx context.Context, id string) (StatsSample, error)

	ListImages(ctx context.Context) ([]Image, error)
	RemoveImage(ctx context.Context, id string, force bool) error
	PullImage(ctx context.Context, ref string, progress io.Writer) error

	ListVolumes(ctx context.Context) ([]Volume, error)
	RemoveVolume(ctx context.Context, name string) error

	// Prune methods return the number of bytes reclaimed where the engine reports it.
	PruneContainers(ctx context.Context) (reclaimed uint64, err error)
	PruneImages(ctx context.Context, all bool) (uint64, error) // all=false ⇒ dangling only
	PruneNetworks(ctx context.Context) error
	PruneBuildCache(ctx context.Context) (uint64, error)

	DiskUsage(ctx context.Context) (DiskUsage, error)
}
