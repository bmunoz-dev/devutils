package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/jsonstream"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

// This file holds the pure functions that translate Moby SDK structs into
// our domain types, plus the small stream helpers used by Engine. Nothing
// here talks to the network, so all of it is unit-tested with hand-built
// API values.

// The Compose label of a container's service (the project labels are in
// projects.go), and the engine's label for anonymous volumes.
const (
	labelComposeService = "com.docker.compose.service"
	// labelAnonymousVolume is set by recent engines on volumes created
	// without a name (e.g. a VOLUME line in a Dockerfile).
	labelAnonymousVolume = "com.docker.volume.anonymous"
)

// containerFromSummary converts one item of the container list.
func containerFromSummary(s container.Summary, platform string) Container {
	name := ""
	if len(s.Names) > 0 {
		// The engine reports names with a leading slash: "/web".
		name = strings.TrimPrefix(s.Names[0], "/")
	}
	ports := make([]Port, 0, len(s.Ports))
	for _, p := range s.Ports {
		ports = append(ports, Port{
			HostIP:        addrString(p.IP),
			HostPort:      p.PublicPort,
			ContainerPort: p.PrivatePort,
			Proto:         p.Type,
		})
	}
	return Container{
		ID:       s.ID,
		Name:     name,
		Image:    s.Image,
		State:    ContainerState(s.State),
		Status:   s.Status,
		Project:  s.Labels[labelProject],
		Service:  s.Labels[labelComposeService],
		Ports:    ports,
		Created:  time.Unix(s.Created, 0),
		Labels:   s.Labels,
		Platform: platform,
	}
}

// detailFromInspect converts the answer of `docker inspect`. Fields the
// engine may omit (State, Config, NetworkSettings) are nil-checked, and every
// list is an empty, non-nil slice so `--json` never prints null.
func detailFromInspect(r container.InspectResponse, platform string) ContainerDetail {
	c := Container{
		ID:       r.ID,
		Name:     strings.TrimPrefix(r.Name, "/"),
		Platform: platform,
		Ports:    []Port{},
	}
	if t, err := time.Parse(time.RFC3339Nano, r.Created); err == nil {
		c.Created = t
	}
	if r.State != nil {
		c.State = ContainerState(r.State.Status)
		// Inspect has no human "Up 3 minutes" text; the state is the
		// closest equivalent.
		c.Status = string(r.State.Status)
	}

	d := ContainerDetail{
		Env:      []EnvVar{},
		Mounts:   make([]Mount, 0, len(r.Mounts)),
		Networks: []string{},
		Command:  strings.Join(append([]string{r.Path}, r.Args...), " "),
	}
	if r.Config != nil {
		c.Image = r.Config.Image
		c.Labels = r.Config.Labels
		c.Project = r.Config.Labels[labelProject]
		c.Service = r.Config.Labels[labelComposeService]
		d.Env = envFromList(r.Config.Env)
	}
	if r.NetworkSettings != nil {
		c.Ports = portsFromMap(r.NetworkSettings.Ports)
		d.Networks = slices.Sorted(maps.Keys(r.NetworkSettings.Networks))
		if d.Networks == nil {
			d.Networks = []string{}
		}
	}
	for _, m := range r.Mounts {
		d.Mounts = append(d.Mounts, Mount{
			Type:        string(m.Type),
			Source:      m.Source,
			Destination: m.Destination,
			ReadOnly:    !m.RW,
		})
	}
	d.Container = c
	return d
}

// portsFromMap flattens inspect's "port → host bindings" map. A port with no
// binding is exposed only, so it yields a Port without host side. The result
// is sorted by container port and protocol because map order is random.
func portsFromMap(pm network.PortMap) []Port {
	out := []Port{}
	for port, bindings := range pm {
		proto := string(port.Proto())
		if len(bindings) == 0 {
			out = append(out, Port{ContainerPort: port.Num(), Proto: proto})
			continue
		}
		for _, b := range bindings {
			hostPort, _ := strconv.ParseUint(b.HostPort, 10, 16)
			out = append(out, Port{
				HostIP:        addrString(b.HostIP),
				HostPort:      uint16(hostPort),
				ContainerPort: port.Num(),
				Proto:         proto,
			})
		}
	}
	slices.SortFunc(out, func(a, b Port) int {
		if a.ContainerPort != b.ContainerPort {
			return int(a.ContainerPort) - int(b.ContainerPort)
		}
		if a.Proto != b.Proto {
			return strings.Compare(a.Proto, b.Proto)
		}
		return strings.Compare(a.HostIP, b.HostIP)
	})
	return out
}

// secretKey matches variable names that usually hold credentials.
var secretKey = regexp.MustCompile(`(?i)PASS|SECRET|TOKEN|KEY|PWD|CREDENTIAL`)

// envFromList splits "KEY=value" entries and flags likely secrets. The value
// is kept: masking it is the renderer's decision.
func envFromList(env []string) []EnvVar {
	out := make([]EnvVar, 0, len(env))
	for _, kv := range env {
		key, value, _ := strings.Cut(kv, "=")
		out = append(out, EnvVar{Key: key, Value: value, Secret: secretKey.MatchString(key)})
	}
	return out
}

// rawFromAPI extracts the counters SampleFromRaw needs from one stats frame,
// following the docker CLI's choices.
func rawFromAPI(s container.StatsResponse) RawStats {
	r := RawStats{
		Read:         s.Read,
		CPUTotal:     s.CPUStats.CPUUsage.TotalUsage,
		PreCPUTotal:  s.PreCPUStats.CPUUsage.TotalUsage,
		SystemCPU:    s.CPUStats.SystemUsage,
		PreSystemCPU: s.PreCPUStats.SystemUsage,
		OnlineCPUs:   s.CPUStats.OnlineCPUs,
		MemUsage:     s.MemoryStats.Usage,
		MemLimit:     s.MemoryStats.Limit,
		Windows:      s.OSType == "windows",
	}
	// Old engines do not report online_cpus; without a CPU count the
	// percentage would always be 0.
	if r.OnlineCPUs == 0 {
		r.OnlineCPUs = uint32(len(s.CPUStats.CPUUsage.PercpuUsage))
	}
	if r.OnlineCPUs == 0 {
		r.OnlineCPUs = 1
	}

	// Page cache the kernel can reclaim: cgroup v1 reports it as
	// total_inactive_file, cgroup v2 as inactive_file.
	if v, ok := s.MemoryStats.Stats["total_inactive_file"]; ok {
		r.MemCache = v
	} else {
		r.MemCache = s.MemoryStats.Stats["inactive_file"]
	}

	// Windows has no cgroup memory usage; its equivalent is the private
	// working set.
	if r.Windows {
		r.MemUsage = s.MemoryStats.PrivateWorkingSet
	}

	// A container can be attached to several networks: add them all up.
	for _, n := range s.Networks {
		r.NetRx += n.RxBytes
		r.NetTx += n.TxBytes
	}

	// Bytes read/written per device; the op name's case varies by kernel.
	for _, e := range s.BlkioStats.IoServiceBytesRecursive {
		switch {
		case strings.EqualFold(e.Op, "read"):
			r.BlkRead += e.Value
		case strings.EqualFold(e.Op, "write"):
			r.BlkWrite += e.Value
		}
	}
	return r
}

// ErrNotRunning is returned by StatsOnce for a container that is not
// running: there is nothing to measure, and a zero reading would be a lie.
var ErrNotRunning = errors.New("no está en ejecución")

// stoppedFrame reports whether a stats frame is the empty placeholder the
// engine publishes for a container that is not running (or no longer
// exists): only id and name are set, and the read time is zero. Turning it
// into a sample would show a fake 0 % / 0 B.
func stoppedFrame(s container.StatsResponse) bool { return s.Read.IsZero() }

// streamStats decodes the engine's stats stream from body and sends one
// sample per frame to ch. It returns, closing ch and body, when the stream
// ends or fails, when the container stops (the engine does not end the
// stream then: it keeps sending empty frames until the container is
// removed), or when ctx is done. Engine.StatsStream runs it in a goroutine.
func streamStats(ctx context.Context, body io.ReadCloser, ch chan<- StatsSample) {
	defer close(ch)
	defer body.Close()
	dec := json.NewDecoder(body)
	for {
		var s container.StatsResponse
		if err := dec.Decode(&s); err != nil {
			return // io.EOF when the stream ends, or the body was closed
		}
		if stoppedFrame(s) {
			return
		}
		// Never block forever on a reader that went away.
		select {
		case ch <- SampleFromRaw(rawFromAPI(s)):
		case <-ctx.Done():
			return
		}
	}
}

// decodeOneSample reads a single stats frame (StatsOnce). An empty frame
// means the container is not running and yields ErrNotRunning.
func decodeOneSample(r io.Reader) (StatsSample, error) {
	var s container.StatsResponse
	if err := json.NewDecoder(r).Decode(&s); err != nil {
		return StatsSample{}, fmt.Errorf("respuesta de métricas inválida: %w", err)
	}
	if stoppedFrame(s) {
		return StatsSample{}, ErrNotRunning
	}
	return SampleFromRaw(rawFromAPI(s)), nil
}

// imageFromSummary converts one item of the image list. containers is the
// number of containers that use the image, counted by the caller because the
// list endpoint does not compute it (it reports -1).
func imageFromSummary(s image.Summary, containers int64) Image {
	tags := make([]string, 0, len(s.RepoTags))
	for _, t := range s.RepoTags {
		if t != "<none>:<none>" { // placeholder some engines use for untagged images
			tags = append(tags, t)
		}
	}
	return Image{
		ID:         s.ID,
		Tags:       tags,
		Size:       s.Size,
		Created:    time.Unix(s.Created, 0),
		Containers: containers,
		Dangling:   len(tags) == 0,
	}
}

// anonymousVolumeName is the shape of the names Docker generates for
// volumes created without one.
var anonymousVolumeName = regexp.MustCompile(`^[0-9a-f]{64}$`)

// volumeFromAPI converts one volume. usage comes from the disk-usage
// endpoint (keyed by volume name), because the volume list does not say
// whether a volume is in use or how big it is. Size is -1 when unknown.
func volumeFromAPI(v volume.Volume, usage map[string]*volume.UsageData) Volume {
	_, labelled := v.Labels[labelAnonymousVolume]
	out := Volume{
		Name:      v.Name,
		Anonymous: labelled || anonymousVolumeName.MatchString(v.Name),
		Size:      -1,
	}
	if u := usage[v.Name]; u != nil {
		out.Size = u.Size
		out.InUse = u.RefCount > 0
	}
	return out
}

// addrString renders an IP address, or "" when the engine sent none.
func addrString(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

// demuxLogs turns the engine's log body into plain text. With a TTY the
// stream is already raw. Without one, every chunk carries an 8-byte header
// saying whether it is stdout or stderr; stdcopy.StdCopy strips the headers
// in a goroutine and writes both streams, in order, into a pipe.
func demuxLogs(body io.ReadCloser, tty bool) io.ReadCloser {
	if tty {
		return body
	}
	pr, pw := io.Pipe()
	go func() {
		_, err := stdcopy.StdCopy(pw, pw, body)
		// A nil err makes the reader see io.EOF.
		pw.CloseWithError(err)
	}()
	return &demuxedLogs{PipeReader: pr, body: body}
}

// demuxedLogs is the reading end of the demux pipe.
type demuxedLogs struct {
	*io.PipeReader
	body io.Closer
}

// Close stops the demux goroutine whichever call it is blocked in: closing
// the body ends a pending Read on the HTTP stream, and closing the pipe
// reader ends a pending Write into the pipe.
func (d *demuxedLogs) Close() error {
	err := d.body.Close()
	_ = d.PipeReader.Close()
	return err
}

// writePullProgress prints the JSON progress of an image pull as plain
// lines: one per layer each time its status changes ("Downloading",
// "Pull complete"...), not one per progress tick. It returns the error the
// stream reports, if any.
func writePullProgress(w io.Writer, msgs iter.Seq2[jsonstream.Message, error]) error {
	last := map[string]string{} // layer id → last printed status
	for m, err := range msgs {
		if err != nil {
			return err
		}
		if m.Error != nil {
			return errors.New(m.Error.Message)
		}
		if m.Status == "" || last[m.ID] == m.Status {
			continue
		}
		last[m.ID] = m.Status
		if m.ID != "" {
			fmt.Fprintf(w, "%s: %s\n", m.ID, m.Status)
		} else {
			fmt.Fprintln(w, m.Status)
		}
	}
	return nil
}

// errEngineUnreachable replaces the SDK's English dial errors ("Cannot
// connect to the Docker daemon at unix://…"). It matches ErrEngineDown.
var errEngineUnreachable = wrapMsg{ErrEngineDown, "Docker no responde (¿se apagó el motor?)"}

// errEnginePermission replaces the SDK's "permission denied while trying to
// connect to the docker API". It matches ErrEnginePermission. On a native
// Linux engine the socket belongs to the docker group, and joining the
// group only takes effect in a new session.
var errEnginePermission = wrapMsg{ErrEnginePermission, "sin permiso para usar el socket de Docker: " +
	"añade tu usuario al grupo docker («sudo usermod -aG docker $USER») y vuelve a iniciar sesión"}

// engineErr adds Spanish context to an SDK error ("no se pudo detener «x»:
// <cause>"); %w keeps the cause reachable through errors.Is/As. A nil err
// stays nil so callers can wrap unconditionally.
//
// When the engine cannot be reached at all (socket missing, connection
// refused, Docker Desktop turned off), the cause becomes errEngineUnreachable
// (or errEnginePermission when the socket exists but may not be opened),
// so callers can test errors.Is(err, ErrEngineDown) without importing the SDK
// and users never see the raw dial error.
func engineErr(err error, format string, a ...any) error {
	if err == nil {
		return nil
	}
	if client.IsErrConnectionFailed(err) {
		// The SDK reports a socket it may not open as a connection failure
		// too, with this text (moby client v0.6.4, request.go); it does not
		// wrap os.ErrPermission, so the text is all there is to go on.
		if strings.Contains(err.Error(), "permission denied") {
			err = errEnginePermission
		} else {
			err = errEngineUnreachable
		}
	}
	return fmt.Errorf(format+": %w", append(a, err)...)
}
