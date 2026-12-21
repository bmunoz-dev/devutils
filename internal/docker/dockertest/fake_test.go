package dockertest_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
)

var _ docker.Service = (*dockertest.Fake)(nil)

func TestFakeImplementsService(t *testing.T) {
	var s docker.Service = &dockertest.Fake{}
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("Ping on empty fake: %v", err)
	}
}

func TestFake_RecordsCalls(t *testing.T) {
	f := &dockertest.Fake{}
	ctx := context.Background()
	if err := f.StopContainer(ctx, "abc"); err != nil {
		t.Fatal(err)
	}
	if err := f.RemoveContainer(ctx, "abc", true); err != nil {
		t.Fatal(err)
	}
	want := []string{"StopContainer abc", "RemoveContainer abc"}
	got := f.CallLog()
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	if len(f.Calls) != 2 {
		t.Fatalf("exported Calls = %v", f.Calls)
	}
}

func TestFake_StatsStreamReplaysThenCloses(t *testing.T) {
	f := &dockertest.Fake{Stats: map[string][]docker.StatsSample{
		"abc": {{CPUPercent: 1}, {CPUPercent: 2}},
	}}
	ch, err := f.StatsStream(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	var got []float64
	for s := range ch {
		got = append(got, s.CPUPercent)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestFake_StatsStreamStopsOnCancel(t *testing.T) {
	many := make([]docker.StatsSample, 100)
	f := &dockertest.Fake{Stats: map[string][]docker.StatsSample{"abc": many}}
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := f.StatsStream(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return // closed: goroutine finished
			}
		case <-deadline:
			t.Fatal("channel not closed after cancel")
		}
	}
}

func TestFake_StatsOnce(t *testing.T) {
	f := &dockertest.Fake{Stats: map[string][]docker.StatsSample{
		"abc": {{CPUPercent: 1}, {CPUPercent: 7}},
	}}
	s, err := f.StatsOnce(context.Background(), "abc")
	if err != nil || s.CPUPercent != 7 {
		t.Fatalf("got %v, %v", s, err)
	}
	if _, err := f.StatsOnce(context.Background(), "nope"); err == nil {
		t.Fatal("expected error for no samples")
	}
}

func TestFake_PingFailuresThenPingErr(t *testing.T) {
	boom := errors.New("boom")
	f := &dockertest.Fake{PingFailures: 2, PingErr: boom}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := f.Ping(ctx); err == nil {
			t.Fatalf("ping %d should fail", i)
		}
	}
	if err := f.Ping(ctx); !errors.Is(err, boom) {
		t.Fatalf("got %v, want PingErr", err)
	}
	f.PingErr = nil
	if err := f.Ping(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestFake_LookupByIDOrNameAndLogs(t *testing.T) {
	f := &dockertest.Fake{
		Containers: []docker.Container{{ID: "abc123", Name: "web", State: docker.StateRunning}},
		Details:    map[string]docker.ContainerDetail{"abc123": {Command: "nginx"}},
		LogText:    map[string]string{"abc123": "hello\n"},
	}
	ctx := context.Background()
	d, err := f.InspectContainer(ctx, "web")
	if err != nil || d.Command != "nginx" {
		t.Fatalf("inspect by name: %v %v", d, err)
	}
	rc, err := f.Logs(ctx, "web", docker.LogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "hello\n" {
		t.Fatalf("logs = %q", b)
	}
	if _, err := f.InspectContainer(ctx, "missing"); err == nil {
		t.Fatal("expected not found")
	}
}

func TestFake_ListContainersFiltersAndInjectedErrors(t *testing.T) {
	f := &dockertest.Fake{
		Containers: []docker.Container{
			{ID: "1", State: docker.StateRunning},
			{ID: "2", State: docker.StateExited},
		},
		Errs: map[string]error{"ListImages": errors.New("bad")},
	}
	ctx := context.Background()
	run, _ := f.ListContainers(ctx, false)
	all, _ := f.ListContainers(ctx, true)
	if len(run) != 1 || len(all) != 2 {
		t.Fatalf("run=%d all=%d", len(run), len(all))
	}
	if _, err := f.ListImages(ctx); err == nil {
		t.Fatal("expected injected error")
	}
}
