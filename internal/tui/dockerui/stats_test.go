package dockerui

import (
	"context"
	"errors"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
)

func running(id string) docker.Container {
	return docker.Container{ID: id, Name: id, State: docker.StateRunning}
}

func stopped(id string) docker.Container {
	return docker.Container{ID: id, Name: id, State: docker.StateExited}
}

func TestStatsManager_SyncStartsAndStops(t *testing.T) {
	m := newStatsManager(context.Background(), &dockertest.Fake{})
	defer m.stopAll()

	if cmd := m.sync([]docker.Container{running("a"), stopped("b")}); cmd == nil {
		t.Fatal("sync should return the command that opens a's stream")
	}
	if !m.active("a") || m.active("b") {
		t.Fatalf("want only running containers streamed: a=%v b=%v", m.active("a"), m.active("b"))
	}
	ctxA := m.streams["a"].ctx

	// Syncing again with the same list does not open a second stream.
	if cmd := m.sync([]docker.Container{running("a")}); cmd != nil {
		t.Error("an already streamed container must not get a new stream")
	}

	// a disappears: its stream is cancelled and its graph data dropped.
	m.rings["a"] = docker.NewRing[docker.StatsSample](statsWindow)
	m.sync(nil)
	if m.active("a") || ctxA.Err() == nil {
		t.Error("the stream of a vanished container must be cancelled")
	}
	if _, ok := m.rings["a"]; ok {
		t.Error("samples of a vanished container must be dropped")
	}
}

func TestStatsManager_StaleMessagesIgnored(t *testing.T) {
	m := newStatsManager(context.Background(), &dockertest.Fake{})
	defer m.stopAll()

	m.sync([]docker.Container{running("a")})
	oldGen := m.streams["a"].gen
	m.sync([]docker.Container{stopped("a")}) // stream cancelled…
	m.sync([]docker.Container{running("a")}) // …and a new one opened

	// The old stream's end must not unregister the new one.
	if cmd := m.handle(statsMsg{id: "a", gen: oldGen, ok: false}); cmd != nil || !m.active("a") {
		t.Fatal("a message from a replaced stream must be ignored")
	}

	ch := make(chan docker.StatsSample)
	cmd := m.handle(statsMsg{id: "a", gen: m.streams["a"].gen, src: ch, sample: docker.StatsSample{CPUPercent: 5}, ok: true})
	if cmd == nil {
		t.Error("a sample from the live stream must schedule the next read")
	}
	if last, ok := m.last("a"); !ok || last.CPUPercent != 5 {
		t.Errorf("sample not stored: %+v %v", last, ok)
	}
}

func TestStatsManager_OpenErrorEndsStream(t *testing.T) {
	fake := &dockertest.Fake{Errs: map[string]error{"StatsStream": errors.New("boom")}}
	m := newStatsManager(context.Background(), fake)
	defer m.stopAll()

	cmd := m.sync([]docker.Container{running("a")})
	msg, ok := cmd().(statsMsg)
	if !ok || msg.ok {
		t.Fatalf("a stream that cannot be opened reports ok=false, got %#v", msg)
	}
	m.handle(msg)
	if m.active("a") {
		t.Error("a stream that failed to open must be unregistered")
	}
}

func TestStatsManager_ReadsUntilClosed(t *testing.T) {
	fake := &dockertest.Fake{Stats: map[string][]docker.StatsSample{"a": {{CPUPercent: 1}, {CPUPercent: 2}}}}
	m := newStatsManager(context.Background(), fake)
	defer m.stopAll()

	cmd := m.sync([]docker.Container{running("a")})
	for i := 0; cmd != nil; i++ {
		if i > 10 {
			t.Fatal("stream did not end")
		}
		cmd = m.handle(cmd().(statsMsg))
	}
	if m.active("a") {
		t.Error("a closed stream must be unregistered")
	}
	if vals := m.samples("a"); len(vals) != 2 || vals[1].CPUPercent != 2 {
		t.Errorf("want both samples kept in order, got %+v", vals)
	}
}
