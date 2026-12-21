package dockerui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/charmbracelet/x/ansi"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"context"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
)

const sampleLog = "starting server\nGET /health ok\nerror: db timeout\nGET /users ok\nERROR: retry failed\n"

func logsFixture() *dockertest.Fake {
	f := fixture()
	f.LogText = map[string]string{"api1": sampleLog}
	return f
}

func TestLogsView_ShowsLinesAndEnd(t *testing.T) {
	p := loadedPanel(t, logsFixture())
	press(t, p, "l")
	out := view(p)
	for _, want := range []string{"starting server", "GET /users ok", "— fin del log —"} {
		if !strings.Contains(out, want) {
			t.Errorf("logs view misses %q:\n%s", want, out)
		}
	}
}

func TestLogsView_FilterAndPause(t *testing.T) {
	p := loadedPanel(t, logsFixture())
	press(t, p, "l")

	press(t, p, "/")
	for _, k := range "err" {
		press(t, p, string(k))
	}
	press(t, p, "enter")
	out := view(p)
	if !strings.Contains(out, "error: db timeout") || !strings.Contains(out, "ERROR: retry failed") {
		t.Errorf("both matches (any case) should show:\n%s", out)
	}
	if strings.Contains(out, "GET /users ok") || strings.Contains(out, "starting server") {
		t.Errorf("non-matching lines must be hidden:\n%s", out)
	}

	press(t, p, "space")
	if !p.logs.paused || !strings.Contains(view(p), "PAUSADO") {
		t.Errorf("space should pause and show the marker:\n%s", view(p))
	}
	press(t, p, "space")
	if p.logs.paused {
		t.Error("space again should resume")
	}

	// esc while editing clears the filter.
	press(t, p, "/")
	press(t, p, "esc")
	if !strings.Contains(view(p), "GET /users ok") {
		t.Errorf("esc in the filter box should clear it:\n%s", view(p))
	}
}

func TestLogsView_PausedStillBuffers(t *testing.T) {
	p := loadedPanel(t, logsFixture())
	press(t, p, "l")
	press(t, p, "space")
	_, _ = p.Update(logLinesMsg{gen: p.logs.gen, lines: []string{"late line"}})
	if !strings.Contains(strings.Join(p.logs.lines, "\n"), "late line") {
		t.Error("a paused view must still buffer new lines")
	}
	press(t, p, "G")
	if p.logs.paused || !strings.Contains(view(p), "late line") {
		t.Errorf("G should resume and show the end:\n%s", view(p))
	}
}

func TestLogsView_DropsStaleAndCapsLines(t *testing.T) {
	p := loadedPanel(t, logsFixture())
	press(t, p, "l")
	_, _ = p.Update(logLinesMsg{gen: p.logs.gen + 1, lines: []string{"from a closed stream"}})
	if strings.Contains(strings.Join(p.logs.lines, "\n"), "closed stream") {
		t.Error("lines of another generation must be dropped")
	}
	many := make([]string, maxLogLines+10)
	for i := range many {
		many[i] = "x"
	}
	_, _ = p.Update(logLinesMsg{gen: p.logs.gen, lines: many})
	if len(p.logs.lines) != maxLogLines {
		t.Errorf("kept %d lines, want %d", len(p.logs.lines), maxLogLines)
	}
}

// trackedSvc wraps the fake to observe the log stream.
type trackedSvc struct {
	*dockertest.Fake
	closed atomic.Bool
	opts   docker.LogOptions
	ctx    context.Context
}

type trackedReader struct {
	io.Reader
	closed *atomic.Bool
}

func (r trackedReader) Close() error { r.closed.Store(true); return nil }

func (s *trackedSvc) Logs(ctx context.Context, id string, o docker.LogOptions) (io.ReadCloser, error) {
	s.opts, s.ctx = o, ctx
	return trackedReader{Reader: strings.NewReader(sampleLog), closed: &s.closed}, nil
}

func TestLogsView_EscStopsStream(t *testing.T) {
	svc := &trackedSvc{Fake: logsFixture()}
	p := NewPanel(Deps{Svc: svc, Refresh: 1, Theme: newTestPanel(t, svc.Fake).theme})
	t.Cleanup(p.Close)
	drain(t, p, p.Init())
	selectContainer(t, p, "nexus_soft-api-1")

	press(t, p, "l")
	if !svc.opts.Follow || svc.opts.Tail != "500" {
		t.Errorf("options = %+v, want Follow and Tail 500", svc.opts)
	}
	press(t, p, "esc")
	if p.logs != nil {
		t.Error("esc should leave the logs view")
	}
	if !svc.closed.Load() {
		t.Error("the log reader must be closed")
	}
	if svc.ctx.Err() == nil {
		t.Error("the log stream context must be cancelled")
	}
	if p.ctx.Err() != nil {
		t.Error("leaving the logs must not cancel the panel")
	}
}

func TestLogsView_OpenError(t *testing.T) {
	fake := logsFixture()
	fake.Errs = map[string]error{"Logs": io.ErrUnexpectedEOF}
	p := loadedPanel(t, fake)
	press(t, p, "l")
	if p.logs != nil || !strings.Contains(view(p), "unexpected EOF") {
		t.Errorf("a failed open should return to the tree with a status:\n%s", view(p))
	}
}

// Every mode must keep the screen inside the window.
func TestModes_RenderFitsWindow(t *testing.T) {
	check := func(t *testing.T, p *Panel) {
		t.Helper()
		lines := strings.Split(view(p), "\n")
		if len(lines) > 12 {
			t.Errorf("view has %d lines, window is 12:\n%s", len(lines), view(p))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > 60 {
				t.Errorf("line %q is %d cells wide, window is 60", l, w)
			}
		}
	}
	setup := func(t *testing.T) *Panel {
		p := loadedPanel(t, logsFixture())
		p.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
		return p
	}
	t.Run("logs", func(t *testing.T) {
		p := setup(t)
		press(t, p, "l")
		check(t, p)
		press(t, p, "/")
		check(t, p)
	})
	t.Run("inspect", func(t *testing.T) { p := setup(t); press(t, p, "i"); check(t, p) })
	t.Run("confirm", func(t *testing.T) { p := setup(t); press(t, p, "D"); check(t, p) })
}

// failingReader returns its text and then an error, like a dropped connection.
type failingReader struct {
	r   io.Reader
	err error
}

func (f *failingReader) Read(b []byte) (int, error) {
	n, err := f.r.Read(b)
	if err == io.EOF {
		return n, f.err
	}
	return n, err
}
func (f *failingReader) Close() error { return nil }

type failingSvc struct{ *dockertest.Fake }

func (s failingSvc) Logs(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
	return &failingReader{r: strings.NewReader("one\ntwo\n"), err: errors.New("conexión cortada")}, nil
}

func TestLogsView_ReadErrorIsReported(t *testing.T) {
	p := NewPanel(Deps{Svc: failingSvc{logsFixture()}, Refresh: 1, Theme: newTestPanel(t, logsFixture()).theme})
	t.Cleanup(p.Close)
	drain(t, p, p.Init())
	selectContainer(t, p, "nexus_soft-api-1")
	press(t, p, "l")
	out := view(p)
	if !strings.Contains(out, "two") || !strings.Contains(out, "Se interrumpió la lectura de los logs: conexión cortada") {
		t.Errorf("a read error should reach the status line after the lines:\n%s", out)
	}
}

func TestLogsView_TooLongLineIsReported(t *testing.T) {
	fake := logsFixture()
	fake.LogText = map[string]string{"api1": "ok\n" + strings.Repeat("x", maxLogLineSize+10) + "\n"}
	p := loadedPanel(t, fake)
	press(t, p, "l")
	if !strings.Contains(view(p), "Se interrumpió la lectura") {
		t.Errorf("bufio.ErrTooLong must not look like a normal end:\n%s", view(p))
	}
}
