package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

// Engine is the Service backed by the official Moby Go SDK. It talks to the
// engine's HTTP API over the endpoint's socket (unix socket or Windows named
// pipe). Create it with NewEngine and Close it when done.
type Engine struct {
	cli *client.Client

	mu     sync.Mutex
	osType string // engine OS ("linux" | "windows"), cached once known
}

// Engine must satisfy Service; the compiler checks it here.
var _ Service = (*Engine)(nil)

// NewEngine builds a client for ep. It does not connect yet: the first call
// (normally Ping) does, and API-version negotiation happens then too (the
// SDK negotiates by default).
func NewEngine(ep Endpoint) (*Engine, error) {
	var opts []client.Opt
	if ep.Host != "" {
		opts = append(opts, client.WithHost(ep.Host))
	}
	cli, err := client.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("no se pudo preparar el cliente de Docker para «%s»: %w", ep.Host, err)
	}
	return &Engine{cli: cli}, nil
}

// Close releases the client's idle connections.
func (e *Engine) Close() error { return e.cli.Close() }

// Ping checks that the engine answers. The answer also tells the engine's
// OS, which is cached for platform().
func (e *Engine) Ping(ctx context.Context) error {
	res, err := e.cli.Ping(ctx, client.PingOptions{})
	if err != nil {
		return engineErr(err, "el motor de Docker no responde")
	}
	if res.OSType != "" {
		e.mu.Lock()
		e.osType = res.OSType
		e.mu.Unlock()
	}
	return nil
}

// platform returns the engine's OS, which is also the OS of its containers.
// It asks the engine once (unless Ping already told us) and falls back to
// "linux" without caching if that fails, so a later call can retry.
func (e *Engine) platform(ctx context.Context) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.osType != "" {
		return e.osType
	}
	res, err := e.cli.Info(ctx, client.InfoOptions{})
	if err != nil || res.Info.OSType == "" {
		return "linux"
	}
	e.osType = res.Info.OSType
	return e.osType
}

// shortID trims a container or image ID to the 12 characters docker shows,
// for error messages.
func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// ListContainers lists running containers, or all of them when all is true.
func (e *Engine) ListContainers(ctx context.Context, all bool) ([]Container, error) {
	res, err := e.cli.ContainerList(ctx, client.ContainerListOptions{All: all})
	if err != nil {
		return nil, engineErr(err, "no se pudieron listar los contenedores")
	}
	platform := e.platform(ctx)
	out := make([]Container, 0, len(res.Items)) // non-nil: --json prints []
	for _, s := range res.Items {
		out = append(out, containerFromSummary(s, platform))
	}
	return out, nil
}

// InspectContainer returns the full detail of one container.
func (e *Engine) InspectContainer(ctx context.Context, id string) (ContainerDetail, error) {
	res, err := e.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return ContainerDetail{}, engineErr(err, "no se pudo inspeccionar «%s»", shortID(id))
	}
	platform := res.Container.Platform // the container's own OS, when reported
	if platform == "" {
		platform = e.platform(ctx)
	}
	return detailFromInspect(res.Container, platform), nil
}

// StartContainer starts a stopped container.
func (e *Engine) StartContainer(ctx context.Context, id string) error {
	_, err := e.cli.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return engineErr(err, "no se pudo iniciar «%s»", shortID(id))
}

// StopContainer stops a container with the engine's default grace period
// (Timeout nil: the container's own stop timeout, else 10 s).
func (e *Engine) StopContainer(ctx context.Context, id string) error {
	_, err := e.cli.ContainerStop(ctx, id, client.ContainerStopOptions{})
	return engineErr(err, "no se pudo detener «%s»", shortID(id))
}

// RestartContainer restarts a container with the default grace period.
func (e *Engine) RestartContainer(ctx context.Context, id string) error {
	_, err := e.cli.ContainerRestart(ctx, id, client.ContainerRestartOptions{})
	return engineErr(err, "no se pudo reiniciar «%s»", shortID(id))
}

// RemoveContainer deletes a container (force also kills a running one). Its
// anonymous volumes are kept: volumes are only ever removed by the cleanup.
func (e *Engine) RemoveContainer(ctx context.Context, id string, force bool) error {
	_, err := e.cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: force, RemoveVolumes: false})
	return engineErr(err, "no se pudo eliminar «%s»", shortID(id))
}

// Logs returns the container's stdout and stderr as plain text. The engine
// only multiplexes the two streams when the container has no TTY, so we
// inspect it first to know whether to demultiplex.
func (e *Engine) Logs(ctx context.Context, id string, opts LogOptions) (io.ReadCloser, error) {
	insp, err := e.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return nil, engineErr(err, "no se pudieron leer los logs de «%s»", shortID(id))
	}
	tty := insp.Container.Config != nil && insp.Container.Config.Tty

	body, err := e.cli.ContainerLogs(ctx, id, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Follow:     opts.Follow,
		Since:      opts.Since,
		Tail:       opts.Tail,
		// opts.Grep is applied by the CLI, line by line.
	})
	if err != nil {
		return nil, engineErr(err, "no se pudieron leer los logs de «%s»", shortID(id))
	}
	return demuxLogs(body, tty), nil
}

// StatsStream streams one sample per engine tick (about every second). The
// channel closes when the stream ends (the container stopped or was
// removed), on a decode error, or when ctx is done; the HTTP body is closed
// with it. The engine's first frame has no previous CPU reading, so its CPU %
// is the average since the container started, as in `docker stats`.
func (e *Engine) StatsStream(ctx context.Context, id string) (<-chan StatsSample, error) {
	res, err := e.cli.ContainerStats(ctx, id, client.ContainerStatsOptions{Stream: true})
	if err != nil {
		return nil, engineErr(err, "no se pudieron leer las métricas de «%s»", shortID(id))
	}
	ch := make(chan StatsSample)
	go func() {
		defer close(ch)
		defer res.Body.Close()
		dec := json.NewDecoder(res.Body)
		for {
			var s container.StatsResponse
			if err := dec.Decode(&s); err != nil {
				return // io.EOF when the stream ends, or the body was closed
			}
			// Never block forever on a reader that went away.
			select {
			case ch <- SampleFromRaw(rawFromAPI(s)):
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}

// StatsOnce takes a single sample. With IncludePreviousSample the engine
// reads the counters twice, one second apart, and fills PreCPUStats, which
// the CPU % needs; a plain one-shot answer has no previous reading and would
// give a meaningless CPU %. The price is about one second per call.
func (e *Engine) StatsOnce(ctx context.Context, id string) (StatsSample, error) {
	res, err := e.cli.ContainerStats(ctx, id, client.ContainerStatsOptions{Stream: false, IncludePreviousSample: true})
	if err != nil {
		return StatsSample{}, engineErr(err, "no se pudieron leer las métricas de «%s»", shortID(id))
	}
	defer res.Body.Close()
	var s container.StatsResponse
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		return StatsSample{}, engineErr(err, "respuesta de métricas inválida para «%s»", shortID(id))
	}
	return SampleFromRaw(rawFromAPI(s)), nil
}

// ListImages lists local images. The image list does not count the
// containers using each image (it reports -1), and the cleanup relies on
// that count, so it is computed here from the list of all containers.
func (e *Engine) ListImages(ctx context.Context) ([]Image, error) {
	res, err := e.cli.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, engineErr(err, "no se pudieron listar las imágenes")
	}
	cs, err := e.cli.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, engineErr(err, "no se pudieron listar los contenedores")
	}
	uses := map[string]int64{} // image ID → containers (running or stopped)
	for _, c := range cs.Items {
		uses[c.ImageID]++
	}
	out := make([]Image, 0, len(res.Items))
	for _, s := range res.Items {
		out = append(out, imageFromSummary(s, uses[s.ID]))
	}
	return out, nil
}

// RemoveImage deletes an image and, like `docker rmi`, its untagged parents.
func (e *Engine) RemoveImage(ctx context.Context, id string, force bool) error {
	_, err := e.cli.ImageRemove(ctx, id, client.ImageRemoveOptions{Force: force, PruneChildren: true})
	return engineErr(err, "no se pudo eliminar la imagen «%s»", shortID(id))
}

// PullImage downloads ref, writing readable progress lines to progress
// (which may be nil).
func (e *Engine) PullImage(ctx context.Context, ref string, progress io.Writer) error {
	if progress == nil {
		progress = io.Discard
	}
	resp, err := e.cli.ImagePull(ctx, ref, client.ImagePullOptions{})
	if err != nil {
		return engineErr(err, "no se pudo descargar «%s»", ref)
	}
	// JSONMessages closes the response when the iteration ends.
	return engineErr(writePullProgress(progress, resp.JSONMessages(ctx)), "no se pudo descargar «%s»", ref)
}

// ListVolumes lists volumes with their size and whether a container uses
// them. The volume list has neither, so this also calls the disk-usage
// endpoint, which can take a few seconds on hosts with many or large volumes
// because the engine measures each one. If that call fails, the whole list
// fails: assuming "not in use" could let the cleanup delete live data.
func (e *Engine) ListVolumes(ctx context.Context) ([]Volume, error) {
	res, err := e.cli.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return nil, engineErr(err, "no se pudieron listar los volúmenes")
	}
	du, err := e.cli.DiskUsage(ctx, client.DiskUsageOptions{Volumes: true, Verbose: true})
	if err != nil {
		return nil, engineErr(err, "no se pudo calcular el uso de los volúmenes")
	}
	usage := make(map[string]*volume.UsageData, len(du.Volumes.Items))
	for _, v := range du.Volumes.Items {
		usage[v.Name] = v.UsageData
	}
	out := make([]Volume, 0, len(res.Items))
	for _, v := range res.Items {
		out = append(out, volumeFromAPI(v, usage))
	}
	return out, nil
}

// RemoveVolume deletes a volume; the engine refuses if a container uses it.
func (e *Engine) RemoveVolume(ctx context.Context, name string) error {
	_, err := e.cli.VolumeRemove(ctx, name, client.VolumeRemoveOptions{})
	return engineErr(err, "no se pudo eliminar el volumen «%s»", name)
}

// PruneContainers removes every stopped container.
func (e *Engine) PruneContainers(ctx context.Context) (uint64, error) {
	res, err := e.cli.ContainerPrune(ctx, client.ContainerPruneOptions{})
	if err != nil {
		return 0, engineErr(err, "no se pudieron limpiar los contenedores detenidos")
	}
	return res.Report.SpaceReclaimed, nil
}

// PruneImages removes dangling images, or every image no container uses
// when all is true (the "dangling=false" filter, like `docker image prune -a`).
func (e *Engine) PruneImages(ctx context.Context, all bool) (uint64, error) {
	var opts client.ImagePruneOptions
	if all {
		opts.Filters = make(client.Filters).Add("dangling", "false")
	}
	res, err := e.cli.ImagePrune(ctx, opts)
	if err != nil {
		return 0, engineErr(err, "no se pudieron limpiar las imágenes")
	}
	return res.Report.SpaceReclaimed, nil
}

// PruneNetworks removes networks no container uses.
func (e *Engine) PruneNetworks(ctx context.Context) error {
	_, err := e.cli.NetworkPrune(ctx, client.NetworkPruneOptions{})
	return engineErr(err, "no se pudieron limpiar las redes")
}

// PruneBuildCache removes all build cache that is not in use. All is set so
// the space freed matches the build cache size the cleanup plan shows; the
// cache is always regenerable by building again.
func (e *Engine) PruneBuildCache(ctx context.Context) (uint64, error) {
	res, err := e.cli.BuildCachePrune(ctx, client.BuildCachePruneOptions{All: true})
	if err != nil {
		return 0, engineErr(err, "no se pudo limpiar la caché de build")
	}
	return res.Report.SpaceReclaimed, nil
}

// DiskUsage reports the space used by the build cache, the one figure the
// list calls cannot give.
func (e *Engine) DiskUsage(ctx context.Context) (DiskUsage, error) {
	du, err := e.cli.DiskUsage(ctx, client.DiskUsageOptions{BuildCache: true})
	if err != nil {
		return DiskUsage{}, engineErr(err, "no se pudo calcular el uso de disco")
	}
	return DiskUsage{BuildCacheSize: du.BuildCache.TotalSize}, nil
}
