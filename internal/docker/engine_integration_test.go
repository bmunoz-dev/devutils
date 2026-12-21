//go:build integration

package docker

// Integration test against a real engine. It is excluded from `go test ./...`
// by the build tag; run it with Docker up:
//
//	go test -tags integration ./internal/docker/
//
// It pulls alpine, runs a short-lived container, and removes it at the end.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func TestEngine_Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	ep, err := ResolveEndpoint(os.Getenv, DefaultDockerConfigDir(os.Getenv), runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := NewEngine(ep)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	if err := eng.Ping(ctx); err != nil {
		t.Skipf("engine at %s is not running: %v", ep.Host, err)
	}

	const ref = "alpine:3.20"
	var progress strings.Builder
	if err := eng.PullImage(ctx, ref, &progress); err != nil {
		t.Fatalf("PullImage: %v\n%s", err, progress.String())
	}

	// Create the container with the raw client: Service has no "run".
	name := fmt.Sprintf("devutils-it-%d", time.Now().UnixNano())
	created, err := eng.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: name,
		Config: &container.Config{
			Image: ref,
			Cmd:   []string{"sh", "-c", "echo hola; echo fallo >&2; sleep 30"},
		},
	})
	if err != nil {
		t.Fatalf("ContainerCreate: %v", err)
	}
	id := created.ID
	t.Cleanup(func() {
		// Best effort, in case an assertion failed before the removal step.
		_ = eng.RemoveContainer(context.Background(), id, true)
	})
	if err := eng.StartContainer(ctx, id); err != nil {
		t.Fatal(err)
	}

	// It shows up in the list, with its name and platform.
	list, err := eng.ListContainers(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	var found *Container
	for i := range list {
		if list[i].ID == id {
			found = &list[i]
		}
	}
	if found == nil {
		t.Fatalf("container %s not listed", name)
	}
	if found.Name != name || found.State != StateRunning || found.Platform == "" {
		t.Errorf("listed container = %+v", *found)
	}

	// At least two stats samples arrive, with CPU and memory available.
	statsCtx, stopStats := context.WithTimeout(ctx, 15*time.Second)
	ch, err := eng.StatsStream(statsCtx, id)
	if err != nil {
		t.Fatal(err)
	}
	var samples []StatsSample
	for s := range ch {
		samples = append(samples, s)
		if len(samples) == 2 {
			break
		}
	}
	stopStats() // the stream goroutine must exit and close ch
	for range ch {
	}
	if len(samples) < 2 {
		t.Fatalf("got %d stats samples, want ≥2", len(samples))
	}
	if !samples[1].CPUAvailable || !samples[1].MemAvailable || samples[1].MemUsage == 0 {
		t.Errorf("sample = %+v", samples[1])
	}

	// Logs come demultiplexed: both streams, no frame headers.
	rc, err := eng.Logs(ctx, id, LogOptions{Tail: "all"})
	if err != nil {
		t.Fatal(err)
	}
	logs, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(logs) != "hola\nfallo\n" && string(logs) != "fallo\nhola\n" {
		t.Errorf("logs = %q", logs)
	}

	detail, err := eng.InspectContainer(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Name != name || detail.Image != ref {
		t.Errorf("detail = %+v", detail.Container)
	}

	// Stopping the container ends an open stats stream. sh as PID 1 ignores
	// SIGTERM, so the stop takes the engine's 10 s grace period.
	stopCtx, cancelStop := context.WithTimeout(ctx, 30*time.Second)
	defer cancelStop()
	live, err := eng.StatsStream(stopCtx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.StopContainer(ctx, id); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		for range live {
		}
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("stats stream still open 5 s after the container stopped")
	}
	if _, err := eng.StatsOnce(ctx, id); !errors.Is(err, ErrNotRunning) {
		t.Errorf("StatsOnce on a stopped container: err = %v, want ErrNotRunning", err)
	}
	if err := eng.RemoveContainer(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	all, err := eng.ListContainers(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		if c.ID == id {
			t.Errorf("container %s still listed after removal", name)
		}
	}
}
