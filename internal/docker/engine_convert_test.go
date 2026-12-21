package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/jsonstream"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
)

func TestContainerFromSummary(t *testing.T) {
	s := container.Summary{
		ID:      "abc123",
		Names:   []string{"/shop-api-1"},
		Image:   "shop/api:1",
		State:   container.StateRunning,
		Status:  "Up 3 minutes",
		Created: 1700000000,
		Labels: map[string]string{
			"com.docker.compose.project": "shop",
			"com.docker.compose.service": "api",
		},
		Ports: []container.PortSummary{
			{IP: netip.MustParseAddr("0.0.0.0"), PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
			{PrivatePort: 9000, Type: "udp"}, // exposed but not published
		},
	}
	got := containerFromSummary(s, "linux")

	if got.Name != "shop-api-1" {
		t.Errorf("Name = %q, want leading slash removed", got.Name)
	}
	if got.Project != "shop" || got.Service != "api" {
		t.Errorf("Project/Service = %q/%q", got.Project, got.Service)
	}
	if got.State != StateRunning || got.Status != "Up 3 minutes" || got.Image != "shop/api:1" || got.ID != "abc123" {
		t.Errorf("basic fields wrong: %+v", got)
	}
	if !got.Created.Equal(time.Unix(1700000000, 0)) {
		t.Errorf("Created = %v", got.Created)
	}
	if got.Platform != "linux" {
		t.Errorf("Platform = %q", got.Platform)
	}
	want := []Port{
		{HostIP: "0.0.0.0", HostPort: 8080, ContainerPort: 80, Proto: "tcp"},
		{ContainerPort: 9000, Proto: "udp"},
	}
	if len(got.Ports) != len(want) {
		t.Fatalf("Ports = %+v, want %+v", got.Ports, want)
	}
	for i := range want {
		if got.Ports[i] != want[i] {
			t.Errorf("Ports[%d] = %+v, want %+v", i, got.Ports[i], want[i])
		}
	}
}

func TestContainerFromSummary_EmptyPortsNotNull(t *testing.T) {
	got := containerFromSummary(container.Summary{Names: []string{"/x"}}, "linux")
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"ports":[]`) {
		t.Errorf("JSON must carry an empty ports array, got %s", b)
	}
}

func TestDetailFromInspect(t *testing.T) {
	port80, _ := network.ParsePort("80/tcp")
	port443, _ := network.ParsePort("443/tcp")
	r := container.InspectResponse{
		ID:      "abc123",
		Name:    "/web",
		Created: "2026-12-01T10:00:00.5Z",
		Path:    "nginx",
		Args:    []string{"-g", "daemon off;"},
		State:   &container.State{Status: container.StateExited},
		Config: &container.Config{
			Image:  "nginx:1",
			Env:    []string{"DB_PASSWORD=hunter2", "PORT=80", "EMPTY"},
			Labels: map[string]string{"com.docker.compose.project": "site"},
		},
		Mounts: []container.MountPoint{{Type: "bind", Source: "/src", Destination: "/app", RW: false}},
		NetworkSettings: &container.NetworkSettings{
			Ports: network.PortMap{
				port80:  {{HostIP: netip.MustParseAddr("0.0.0.0"), HostPort: "8080"}},
				port443: nil,
			},
			Networks: map[string]*network.EndpointSettings{"site_default": {}, "bridge": {}},
		},
	}
	got := detailFromInspect(r, "linux")

	if got.Name != "web" || got.Image != "nginx:1" || got.State != StateExited || got.Project != "site" {
		t.Errorf("container fields wrong: %+v", got.Container)
	}
	if got.Command != "nginx -g daemon off;" {
		t.Errorf("Command = %q", got.Command)
	}
	if len(got.Env) != 3 || !got.Env[0].Secret || got.Env[1].Secret || got.Env[2].Key != "EMPTY" {
		t.Errorf("Env = %+v", got.Env)
	}
	if len(got.Mounts) != 1 || !got.Mounts[0].ReadOnly || got.Mounts[0].Destination != "/app" {
		t.Errorf("Mounts = %+v", got.Mounts)
	}
	if strings.Join(got.Networks, ",") != "bridge,site_default" {
		t.Errorf("Networks = %v, want sorted", got.Networks)
	}
	wantPorts := []Port{
		{HostIP: "0.0.0.0", HostPort: 8080, ContainerPort: 80, Proto: "tcp"},
		{ContainerPort: 443, Proto: "tcp"},
	}
	if len(got.Ports) != 2 || got.Ports[0] != wantPorts[0] || got.Ports[1] != wantPorts[1] {
		t.Errorf("Ports = %+v, want %+v", got.Ports, wantPorts)
	}
	if got.Created.IsZero() {
		t.Error("Created not parsed")
	}
}

func TestDetailFromInspect_NilPartsGiveEmptySlices(t *testing.T) {
	got := detailFromInspect(container.InspectResponse{Name: "/bare"}, "linux")
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"ports":[]`, `"env":[]`, `"mounts":[]`, `"networks":[]`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("JSON lacks %s: %s", key, b)
		}
	}
}

func TestEnvSecretMasking(t *testing.T) {
	cases := map[string]bool{
		"DB_PASSWORD":        true,
		"api_token":          true,
		"AWS_SECRET_KEY":     true,
		"MYSQL_ROOT_PWD":     true,
		"GIT_CREDENTIALS":    true,
		"PASSPHRASE":         true,
		"PORT":               false,
		"PATH":               false,
		"NODE_ENV":           false,
		"COMPOSE_PROJECT_ID": false,
	}
	for key, want := range cases {
		env := envFromList([]string{key + "=value"})
		if len(env) != 1 {
			t.Fatalf("%s: got %d vars", key, len(env))
		}
		if env[0].Secret != want {
			t.Errorf("%s: Secret = %v, want %v", key, env[0].Secret, want)
		}
		if env[0].Value != "value" {
			t.Errorf("%s: Value = %q (masking is the renderer's job)", key, env[0].Value)
		}
	}
}

func TestRawFromAPI(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	s := container.StatsResponse{
		Read: now,
		CPUStats: container.CPUStats{
			CPUUsage:    container.CPUUsage{TotalUsage: 3000},
			SystemUsage: 20000,
			OnlineCPUs:  4,
		},
		PreCPUStats: container.CPUStats{
			CPUUsage:    container.CPUUsage{TotalUsage: 1000},
			SystemUsage: 10000,
		},
		MemoryStats: container.MemoryStats{
			Usage: 500,
			Limit: 2000,
			Stats: map[string]uint64{"inactive_file": 100, "active_file": 7},
		},
		Networks: map[string]container.NetworkStats{
			"eth0": {RxBytes: 10, TxBytes: 20},
			"eth1": {RxBytes: 1, TxBytes: 2},
		},
		BlkioStats: container.BlkioStats{IoServiceBytesRecursive: []container.BlkioStatEntry{
			{Op: "read", Value: 5},
			{Op: "Read", Value: 6},
			{Op: "write", Value: 7},
			{Op: "WRITE", Value: 8},
			{Op: "discard", Value: 99},
		}},
	}
	got := rawFromAPI(s)
	want := RawStats{
		Read:     now,
		CPUTotal: 3000, PreCPUTotal: 1000, SystemCPU: 20000, PreSystemCPU: 10000,
		OnlineCPUs: 4,
		MemUsage:   500, MemCache: 100, MemLimit: 2000,
		NetRx: 11, NetTx: 22,
		BlkRead: 11, BlkWrite: 15,
	}
	if got != want {
		t.Errorf("rawFromAPI =\n %+v\nwant\n %+v", got, want)
	}
}

func TestRawFromAPI_CgroupV1CachePreferred(t *testing.T) {
	s := container.StatsResponse{MemoryStats: container.MemoryStats{
		Usage: 500,
		Stats: map[string]uint64{"total_inactive_file": 150, "inactive_file": 100},
	}}
	if got := rawFromAPI(s).MemCache; got != 150 {
		t.Errorf("MemCache = %d, want total_inactive_file (150) on cgroup v1", got)
	}
}

func TestRawFromAPI_OnlineCPUsFallback(t *testing.T) {
	percpu := container.StatsResponse{CPUStats: container.CPUStats{
		CPUUsage: container.CPUUsage{PercpuUsage: []uint64{1, 2}},
	}}
	if got := rawFromAPI(percpu).OnlineCPUs; got != 2 {
		t.Errorf("OnlineCPUs = %d, want len(percpu_usage) = 2", got)
	}
	if got := rawFromAPI(container.StatsResponse{}).OnlineCPUs; got != 1 {
		t.Errorf("OnlineCPUs = %d, want fallback 1", got)
	}
	// With the fallback, CPU % is not stuck at 0.
	s := container.StatsResponse{
		CPUStats:    container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 200}, SystemUsage: 1000},
		PreCPUStats: container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 100}, SystemUsage: 500},
	}
	if pct := SampleFromRaw(rawFromAPI(s)).CPUPercent; pct != 20 {
		t.Errorf("CPUPercent = %v, want 20", pct)
	}
}

func TestRawFromAPI_Windows(t *testing.T) {
	s := container.StatsResponse{
		OSType:      "windows",
		MemoryStats: container.MemoryStats{PrivateWorkingSet: 4096},
	}
	r := rawFromAPI(s)
	if !r.Windows {
		t.Fatal("Windows = false for os_type windows")
	}
	if r.MemUsage != 4096 {
		t.Errorf("MemUsage = %d, want private working set", r.MemUsage)
	}
	sample := SampleFromRaw(r)
	if sample.CPUAvailable || sample.BlkAvailable {
		t.Errorf("Windows sample must mark CPU/blk as unavailable: %+v", sample)
	}
}

func TestImageFromSummary(t *testing.T) {
	tagged := imageFromSummary(image.Summary{
		ID: "sha256:aaa", RepoTags: []string{"app:1", "app:latest"}, Size: 1234, Created: 1700000000,
	}, 2)
	if tagged.Dangling || len(tagged.Tags) != 2 || tagged.Containers != 2 || tagged.Size != 1234 {
		t.Errorf("tagged = %+v", tagged)
	}
	dangling := imageFromSummary(image.Summary{ID: "sha256:bbb", RepoTags: []string{"<none>:<none>"}}, 0)
	if !dangling.Dangling || dangling.Tags == nil || len(dangling.Tags) != 0 {
		t.Errorf("dangling = %+v (Tags must be empty, non-nil)", dangling)
	}
}

func TestVolumeFromAPI(t *testing.T) {
	anonName := strings.Repeat("ab", 32)
	usage := map[string]*volume.UsageData{
		"pgdata": {RefCount: 1, Size: 2048},
		anonName: {RefCount: 0, Size: 10},
	}
	named := volumeFromAPI(volume.Volume{Name: "pgdata"}, usage)
	if named.Anonymous || !named.InUse || named.Size != 2048 {
		t.Errorf("named = %+v", named)
	}
	anon := volumeFromAPI(volume.Volume{Name: anonName}, usage)
	if !anon.Anonymous || anon.InUse || anon.Size != 10 {
		t.Errorf("anon = %+v", anon)
	}
	labelled := volumeFromAPI(volume.Volume{Name: "custom", Labels: map[string]string{"com.docker.volume.anonymous": ""}}, usage)
	if !labelled.Anonymous {
		t.Errorf("anonymous label ignored: %+v", labelled)
	}
	unknown := volumeFromAPI(volume.Volume{Name: "nousage"}, usage)
	if unknown.Size != -1 || unknown.InUse {
		t.Errorf("volume without usage data = %+v, want Size -1", unknown)
	}
	if volumeFromAPI(volume.Volume{Name: strings.Repeat("AB", 32)}, nil).Anonymous {
		t.Error("upper-case hex is not a docker-generated name")
	}
}

// multiplexed builds a stream framed like the engine's non-TTY logs: each
// frame is an 8-byte header (stream type, 3 zero bytes, big-endian payload
// size) followed by the payload.
func multiplexed(stdout, stderr string) []byte {
	var buf bytes.Buffer
	frame := func(stream stdcopy.StdType, payload string) {
		header := make([]byte, 8)
		header[0] = byte(stream)
		binary.BigEndian.PutUint32(header[4:], uint32(len(payload)))
		buf.Write(header)
		buf.WriteString(payload)
	}
	frame(stdcopy.Stdout, stdout)
	frame(stdcopy.Stderr, stderr)
	return buf.Bytes()
}

// closeTracker records whether the SDK body was closed.
type closeTracker struct {
	io.Reader
	closed bool
}

func (c *closeTracker) Close() error { c.closed = true; return nil }

func TestDemuxLogs_NonTTY(t *testing.T) {
	body := &closeTracker{Reader: bytes.NewReader(multiplexed("out line\n", "err line\n"))}
	rc := demuxLogs(body, false)
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "out line\nerr line\n" {
		t.Errorf("demuxed = %q", got)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	if !body.closed {
		t.Error("Close did not close the SDK body")
	}
}

func TestDemuxLogs_TTYIsRaw(t *testing.T) {
	body := &closeTracker{Reader: strings.NewReader("raw tty output\n")}
	rc := demuxLogs(body, true)
	got, _ := io.ReadAll(rc)
	if string(got) != "raw tty output\n" {
		t.Errorf("tty logs = %q", got)
	}
	_ = rc.Close()
	if !body.closed {
		t.Error("Close did not close the SDK body")
	}
}

// blockingBody never returns from Read until it is closed, like a followed
// log stream with no new lines.
type blockingBody struct{ done chan struct{} }

func (b *blockingBody) Read([]byte) (int, error) { <-b.done; return 0, io.ErrClosedPipe }
func (b *blockingBody) Close() error             { close(b.done); return nil }

func TestDemuxLogs_CloseStopsGoroutine(t *testing.T) {
	body := &blockingBody{done: make(chan struct{})}
	rc := demuxLogs(body, false)
	finished := make(chan struct{})
	go func() {
		_, _ = io.ReadAll(rc) // blocks until Close
		close(finished)
	}()
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("reader still blocked after Close")
	}
}

// messages turns a slice into the iterator shape ImagePull returns.
func messages(msgs []jsonstream.Message, tail error) iter.Seq2[jsonstream.Message, error] {
	return func(yield func(jsonstream.Message, error) bool) {
		for _, m := range msgs {
			if !yield(m, nil) {
				return
			}
		}
		if tail != nil {
			yield(jsonstream.Message{}, tail)
		}
	}
}

func TestWritePullProgress(t *testing.T) {
	var out bytes.Buffer
	err := writePullProgress(&out, messages([]jsonstream.Message{
		{Status: "Pulling from library/alpine", ID: "3.20"},
		{Status: "Pulling fs layer", ID: "l1"},
		{Status: "Downloading", ID: "l1", Progress: &jsonstream.Progress{Current: 10, Total: 100}},
		{Status: "Downloading", ID: "l1", Progress: &jsonstream.Progress{Current: 50, Total: 100}},
		{Status: "Pull complete", ID: "l1"},
		{Status: "Status: Downloaded newer image for alpine:3.20"},
	}, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := "3.20: Pulling from library/alpine\n" +
		"l1: Pulling fs layer\n" +
		"l1: Downloading\n" +
		"l1: Pull complete\n" +
		"Status: Downloaded newer image for alpine:3.20\n"
	if out.String() != want {
		t.Errorf("progress =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestWritePullProgress_Errors(t *testing.T) {
	err := writePullProgress(io.Discard, messages([]jsonstream.Message{
		{Status: "Pulling fs layer", ID: "l1"},
		{Error: &jsonstream.Error{Message: "manifest unknown"}},
	}, nil))
	if err == nil || !strings.Contains(err.Error(), "manifest unknown") {
		t.Errorf("err = %v, want the stream's error", err)
	}

	boom := errors.New("connection reset")
	if err := writePullProgress(io.Discard, messages(nil, boom)); !errors.Is(err, boom) {
		t.Errorf("err = %v, want transport error", err)
	}
}

func TestEngineError_KeepsCause(t *testing.T) {
	cause := errors.New("daemon said no")
	err := engineErr(cause, "no se pudo detener «%s»", "web")
	if !errors.Is(err, cause) {
		t.Error("engine error must unwrap to the SDK error")
	}
	if !strings.HasPrefix(err.Error(), "no se pudo detener «web»: ") {
		t.Errorf("message = %q", err.Error())
	}
}

// statsFrame encodes one stats frame as the engine sends it. A zero read
// time is what the daemon publishes for a container that is not running.
func statsFrame(t *testing.T, read time.Time) []byte {
	t.Helper()
	b, err := json.Marshal(container.StatsResponse{
		ID: "abc", Name: "/web", Read: read,
		CPUStats:    container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 200}, SystemUsage: 1000, OnlineCPUs: 1},
		PreCPUStats: container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 100}, SystemUsage: 500},
		MemoryStats: container.MemoryStats{Usage: 10, Limit: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// pipeBody is the reading end of an io.Pipe that records Close, standing in
// for the SDK's HTTP body.
type pipeBody struct {
	*io.PipeReader
	closed chan struct{}
}

func newPipeBody() (*pipeBody, *io.PipeWriter) {
	pr, pw := io.Pipe()
	return &pipeBody{PipeReader: pr, closed: make(chan struct{})}, pw
}

func (b *pipeBody) Close() error {
	close(b.closed)
	return b.PipeReader.Close()
}

// waitClosed fails unless ch is closed (after draining it) within a second.
func waitClosed(t *testing.T, ch <-chan StatsSample) []StatsSample {
	t.Helper()
	var got []StatsSample
	timeout := time.After(time.Second)
	for {
		select {
		case s, ok := <-ch:
			if !ok {
				return got
			}
			got = append(got, s)
		case <-timeout:
			t.Fatal("stats channel still open")
		}
	}
}

func assertBodyClosed(t *testing.T, b *pipeBody) {
	t.Helper()
	select {
	case <-b.closed:
	case <-time.After(time.Second):
		t.Fatal("body not closed")
	}
}

func TestStreamStats_EmptyFrameMeansStopped(t *testing.T) {
	body, pw := newPipeBody()
	ch := make(chan StatsSample)
	go streamStats(context.Background(), body, ch)
	go func() {
		_, _ = pw.Write(statsFrame(t, time.Now()))
		_, _ = pw.Write(statsFrame(t, time.Time{})) // container stopped
		_, _ = pw.Write(statsFrame(t, time.Time{})) // the daemon keeps going; nobody reads it
	}()
	got := waitClosed(t, ch)
	if len(got) != 1 || !got[0].CPUAvailable || got[0].CPUPercent != 20 {
		t.Errorf("samples = %+v, want exactly the one real frame", got)
	}
	assertBodyClosed(t, body)
}

func TestStreamStats_EOFClosesChannel(t *testing.T) {
	body, pw := newPipeBody()
	ch := make(chan StatsSample)
	go streamStats(context.Background(), body, ch)
	_ = pw.Close()
	if got := waitClosed(t, ch); len(got) != 0 {
		t.Errorf("samples = %+v", got)
	}
	assertBodyClosed(t, body)
}

func TestStreamStats_CancelWhileConsumerAway(t *testing.T) {
	body, pw := newPipeBody()
	ch := make(chan StatsSample)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		streamStats(ctx, body, ch)
		close(done)
	}()
	// The frame is decoded, then the send blocks because nobody reads ch.
	if _, err := pw.Write(statsFrame(t, time.Now())); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("streamStats did not return after cancel (goroutine leak)")
	}
	assertBodyClosed(t, body)
	if _, ok := <-ch; ok {
		t.Error("channel must be closed after cancel")
	}
}

func TestDecodeOneSample(t *testing.T) {
	s, err := decodeOneSample(bytes.NewReader(statsFrame(t, time.Now())))
	if err != nil || s.CPUPercent != 20 {
		t.Errorf("sample = %+v, err = %v", s, err)
	}
	_, err = decodeOneSample(bytes.NewReader(statsFrame(t, time.Time{})))
	if !errors.Is(err, ErrNotRunning) {
		t.Errorf("empty frame: err = %v, want ErrNotRunning", err)
	}
}
