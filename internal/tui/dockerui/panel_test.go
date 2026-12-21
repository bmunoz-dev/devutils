package dockerui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// fixture returns a fake engine with a two-container Compose project and one
// standalone container, all running.
func fixture() *dockertest.Fake {
	return &dockertest.Fake{Containers: []docker.Container{
		{ID: "api1", Name: "nexus_soft-api-1", Image: "node:22", State: docker.StateRunning,
			Project: "nexus_soft", Service: "api",
			Ports: []docker.Port{{HostPort: 3000, ContainerPort: 3000, Proto: "tcp"}}},
		{ID: "db1", Name: "nexus_soft-db-1", Image: "postgres:16", State: docker.StateRunning,
			Project: "nexus_soft", Service: "db"},
		{ID: "redis1", Name: "redis", Image: "redis:7", State: docker.StateRunning},
	}}
}

// newTestPanel builds a panel over fake with colors off and a tiny refresh
// interval (drain drops the tick messages, so it never loops).
func newTestPanel(t *testing.T, fake *dockertest.Fake) *Panel {
	t.Helper()
	p := NewPanel(Deps{Svc: fake, Refresh: time.Millisecond, Theme: tui.NewTheme("default", false)})
	t.Cleanup(p.Close)
	return p
}

// drain runs cmd and every command produced while handling its messages,
// synchronously, feeding each message back into p.Update. Batches and
// sequences are expanded; tick messages are dropped so the refresh loop does
// not run forever. It fails the test if the chain does not settle.
func drain(t *testing.T, p *Panel, cmd tea.Cmd) {
	t.Helper()
	cmdType := reflect.TypeOf(tea.Cmd(nil))
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0; steps++ {
		if steps > 1000 {
			t.Fatal("drain: too many messages, the command chain does not settle")
		}
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		switch m := msg.(type) {
		case nil, tickMsg, tea.QuitMsg:
			continue
		case tea.BatchMsg:
			queue = append(queue, m...)
			continue
		}
		// tea.Sequence produces an unexported []tea.Cmd type.
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == cmdType {
			for i := 0; i < v.Len(); i++ {
				queue = append(queue, v.Index(i).Interface().(tea.Cmd))
			}
			continue
		}
		_, next := p.Update(msg)
		queue = append(queue, next)
	}
}

// keyMsg builds a key press the way Bubble Tea reports it.
func keyMsg(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	r := []rune(s)
	return tea.KeyPressMsg{Code: r[0], Text: s}
}

// press sends one key and runs whatever it triggers.
func press(t *testing.T, p *Panel, k string) {
	t.Helper()
	_, cmd := p.Update(keyMsg(k))
	drain(t, p, cmd)
}

// view returns the rendered screen without ANSI styles.
func view(p *Panel) string { return ansi.Strip(p.View().Content) }

// lineWith returns the first view line that contains substr, or "".
func lineWith(p *Panel, substr string) string {
	for _, l := range strings.Split(view(p), "\n") {
		if strings.Contains(l, substr) {
			return l
		}
	}
	return ""
}

// lineIndex returns the index of the first view line containing substr, or -1.
func lineIndex(p *Panel, substr string) int {
	for i, l := range strings.Split(view(p), "\n") {
		if strings.Contains(l, substr) {
			return i
		}
	}
	return -1
}

func TestPanel_ViewModes(t *testing.T) {
	p := newTestPanel(t, fixture())
	v := p.View()
	if !v.AltScreen || v.MouseMode != tea.MouseModeCellMotion {
		t.Errorf("want alt screen and cell-motion mouse, got %v / %v", v.AltScreen, v.MouseMode)
	}
}

func TestPanel_GroupsByProject(t *testing.T) {
	p := newTestPanel(t, fixture())
	drain(t, p, p.Init())

	out := view(p)
	proj, loose, redis := strings.Index(out, "nexus_soft"), strings.Index(out, "sueltos"), strings.Index(out, "redis")
	if proj < 0 || loose < 0 || redis < 0 {
		t.Fatalf("missing tree entries in view:\n%s", out)
	}
	if !(proj < loose && loose < redis) {
		t.Errorf("want nexus_soft < sueltos < redis, got %d %d %d:\n%s", proj, loose, redis, out)
	}
	for _, tab := range []string{"CONTENEDORES", "IMÁGENES", "LIMPIEZA"} {
		if !strings.Contains(out, tab) {
			t.Errorf("tab %q missing", tab)
		}
	}
}

func TestPanel_DownProjectFromRegistry(t *testing.T) {
	p := NewPanel(Deps{
		Svc:      fixture(),
		Registry: []docker.Project{{Name: "odoo-custom", WorkingDir: "/srv/odoo"}},
		Refresh:  time.Millisecond,
		Theme:    tui.NewTheme("default", false),
	})
	t.Cleanup(p.Close)
	drain(t, p, p.Init())

	l := lineWith(p, "odoo-custom")
	if !strings.Contains(l, "(bajado)") {
		t.Errorf("down project should say (bajado): %q", l)
	}
	if strings.Index(view(p), "odoo-custom") > strings.Index(view(p), "sueltos") {
		t.Error("projects must come before sueltos")
	}
}

func TestPanel_Navigation(t *testing.T) {
	p := newTestPanel(t, fixture())
	drain(t, p, p.Init())

	press(t, p, "down")
	if !strings.Contains(view(p), "nexus_soft-api-1") {
		t.Errorf("detail should show the selected container:\n%s", view(p))
	}
	press(t, p, "j")
	if !strings.Contains(view(p), "nexus_soft-db-1") {
		t.Errorf("j should move down to db:\n%s", view(p))
	}
	press(t, p, "k")
	press(t, p, "k")
	press(t, p, "up") // already at the top: stays there
	if strings.Contains(view(p), "nexus_soft-api-1") {
		t.Errorf("back on the project header, the detail should not show a container:\n%s", view(p))
	}

	// enter on a project header collapses it, and expands it again.
	press(t, p, "enter")
	if lineIndex(p, " api ") >= 0 || !strings.Contains(lineWith(p, "nexus_soft"), "▶") {
		t.Errorf("collapsed project still shows children:\n%s", view(p))
	}
	press(t, p, "space")
	if lineIndex(p, " api ") < 0 || !strings.Contains(lineWith(p, "nexus_soft"), "▼") {
		t.Errorf("expanded project should show children:\n%s", view(p))
	}
}

func TestPanel_SelectionSurvivesReload(t *testing.T) {
	fake := fixture()
	p := newTestPanel(t, fake)
	drain(t, p, p.Init())
	press(t, p, "down")
	press(t, p, "down") // db

	// A new container appears before db in the tree: selection follows db.
	_, cmd := p.Update(containersLoadedMsg{list: append([]docker.Container{
		{ID: "aaa0", Name: "nexus_soft-aaa-1", Image: "x", State: docker.StateExited, Project: "nexus_soft", Service: "aaa"},
	}, fake.Containers...)})
	drain(t, p, cmd)
	if !strings.Contains(view(p), "nexus_soft-db-1") {
		t.Errorf("selection should stay on db after reload:\n%s", view(p))
	}
}

func TestPanel_StatsUpdateSparkline(t *testing.T) {
	fake := fixture()
	t0 := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	sample := func(i int, cpu float64) docker.StatsSample {
		return docker.StatsSample{
			At: t0.Add(time.Duration(i) * time.Second), CPUPercent: cpu, CPUAvailable: true,
			MemUsage: uint64(100+i) << 20, MemLimit: 2 << 30, MemAvailable: true,
			NetRxBytes: uint64(i) * 1024, BlkAvailable: true,
		}
	}
	fake.Stats = map[string][]docker.StatsSample{"api1": {sample(0, 10), sample(1, 20), sample(2, 42.5)}}
	p := newTestPanel(t, fake)
	drain(t, p, p.Init()) // the fake replays the three samples, then ends the stream

	press(t, p, "down") // select api
	cpu := lineWith(p, "CPU")
	if !strings.Contains(cpu, "42.5%") {
		t.Errorf("CPU line should show the last sample: %q", cpu)
	}
	if !strings.ContainsAny(cpu, "▁▂▃▄▅▆▇█") {
		t.Errorf("CPU line should have a sparkline: %q", cpu)
	}
	if mem := lineWith(p, "MEM"); !strings.Contains(mem, "102MiB") || !strings.Contains(mem, "2GiB") {
		t.Errorf("MEM line should show used/limit: %q", mem)
	}
	if net := lineWith(p, "NET"); !strings.Contains(net, "1KiB/s") {
		t.Errorf("NET line should show the rx rate: %q", net)
	}
	if !strings.Contains(lineWith(p, "Puertos"), "3000→3000") || !strings.Contains(view(p), "node:22") {
		t.Errorf("detail should show ports and image:\n%s", view(p))
	}
}

func TestPanel_WaitingForData(t *testing.T) {
	p := newTestPanel(t, fixture()) // no stats configured
	drain(t, p, p.Init())
	press(t, p, "down")
	if !strings.Contains(view(p), "esperando datos…") {
		t.Errorf("without samples the detail should say it is waiting:\n%s", view(p))
	}
}

func TestPanel_StatsStreamEndsOnStop(t *testing.T) {
	fake := fixture()
	p := newTestPanel(t, fake)

	// The first list arrives: one stream per running container.
	p.Update(containersLoadedMsg{list: fake.Containers})
	for _, id := range []string{"api1", "db1", "redis1"} {
		if !p.stats.active(id) {
			t.Fatalf("stream for %s should be registered", id)
		}
	}
	dbCtx := p.stats.streams["db1"].ctx
	dbGen := p.stats.streams["db1"].gen

	// api's stream ends on its own (the container stopped).
	p.Update(statsMsg{id: "api1", gen: p.stats.streams["api1"].gen, ok: false})
	if p.stats.active("api1") {
		t.Error("an ended stream must be unregistered")
	}

	// The next reload sees api and db exited.
	fake.Containers[0].State = docker.StateExited
	fake.Containers[1].State = docker.StateExited
	_, cmd := p.Update(tickMsg(time.Now()))
	drain(t, p, cmd)

	if p.stats.active("api1") || p.stats.active("db1") {
		t.Error("stopped containers must not have a stream")
	}
	if dbCtx.Err() == nil {
		t.Error("the open stream of a stopped container must be cancelled")
	}
	if l := lineWith(p, " api "); !strings.Contains(l, "○") {
		t.Errorf("stopped container row should show ○: %q", l)
	}

	// A late sample from the cancelled stream is ignored, without panicking.
	_, next := p.Update(statsMsg{id: "db1", gen: dbGen, sample: docker.StatsSample{CPUAvailable: true}, ok: true})
	if next != nil {
		t.Error("a stale stream must not be read again")
	}
	press(t, p, "down") // api, stopped and with no samples
	if out := view(p); !strings.Contains(out, "nexus_soft-api-1") || strings.Contains(out, "esperando datos…") {
		t.Errorf("a stopped container shows no metrics wait:\n%s", out)
	}
}

func TestPanel_WindowsContainerShowsNA(t *testing.T) {
	fake := fixture()
	t0 := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	win := func(i int) docker.StatsSample {
		return docker.StatsSample{At: t0.Add(time.Duration(i) * time.Second),
			MemUsage: 50 << 20, MemLimit: 1 << 30, MemAvailable: true, NetRxBytes: uint64(i) * 2048}
	}
	fake.Stats = map[string][]docker.StatsSample{"api1": {win(0), win(1)}}
	p := newTestPanel(t, fake)
	drain(t, p, p.Init())
	press(t, p, "down")

	if disk := lineWith(p, "DISK"); !strings.Contains(disk, "n/d") || strings.Contains(disk, "0B/s") {
		t.Errorf("DISK should be n/d, never a fake 0: %q", disk)
	}
	if cpu := lineWith(p, "CPU"); !strings.Contains(cpu, "n/d") {
		t.Errorf("CPU should be n/d: %q", cpu)
	}
	if mem := lineWith(p, "MEM"); !strings.Contains(mem, "50MiB") {
		t.Errorf("MEM is available on Windows: %q", mem)
	}
}

func TestPanel_QuitCancelsStreams(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		t.Run(k, func(t *testing.T) {
			fake := fixture()
			p := newTestPanel(t, fake)
			p.Update(containersLoadedMsg{list: fake.Containers})
			var streams []*stream
			for _, s := range p.stats.streams {
				streams = append(streams, s)
			}
			if len(streams) != 3 {
				t.Fatalf("want 3 open streams, got %d", len(streams))
			}

			_, cmd := p.Update(keyMsg(k))
			if cmd == nil {
				t.Fatal("quit key returned no command")
			}
			if _, ok := cmd().(tea.QuitMsg); !ok {
				t.Error("quit key must return tea.Quit")
			}
			for _, s := range streams {
				if s.ctx.Err() == nil {
					t.Error("every stream context must be cancelled on quit")
				}
			}
			if len(p.stats.streams) != 0 {
				t.Error("no stream may stay registered after quit")
			}
		})
	}
}

func TestPanel_MouseClickSelectsRow(t *testing.T) {
	p := newTestPanel(t, fixture())
	p.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	drain(t, p, p.Init())

	y := lineIndex(p, "redis")
	if y < 0 {
		t.Fatalf("redis row not found:\n%s", view(p))
	}
	_, cmd := p.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
	drain(t, p, cmd)
	if !strings.Contains(view(p), "redis:7") {
		t.Errorf("click should select redis and show its image:\n%s", view(p))
	}

	// The wheel moves the selection.
	_, cmd = p.Update(tea.MouseWheelMsg{X: 3, Y: y, Button: tea.MouseWheelUp})
	drain(t, p, cmd)
	if strings.Contains(view(p), "redis:7") {
		t.Errorf("wheel up should move the selection off redis:\n%s", view(p))
	}

	// A click on a tab label switches tabs.
	tabs := lineWith(p, "IMÁGENES")
	x := ansi.StringWidth(tabs[:strings.Index(tabs, "IMÁGENES")]) + 1
	_, cmd = p.Update(tea.MouseClickMsg{X: x, Y: lineIndex(p, "IMÁGENES"), Button: tea.MouseLeft})
	drain(t, p, cmd)
	if !strings.Contains(view(p), "REPOSITORIO:TAG") {
		t.Errorf("click on IMÁGENES should switch tab:\n%s", view(p))
	}
}

func TestPanel_TabsAndHelp(t *testing.T) {
	p := newTestPanel(t, fixture())
	drain(t, p, p.Init())

	press(t, p, "2")
	if !strings.Contains(view(p), "REPOSITORIO:TAG") {
		t.Errorf("tab 2 should show the images:\n%s", view(p))
	}
	press(t, p, "tab") // 2 → 3
	if !strings.Contains(view(p), "Limpieza segura") {
		t.Errorf("tab 3 should show the cleanup totals:\n%s", view(p))
	}
	press(t, p, "tab") // 3 → 1 (wraps)
	if strings.Contains(view(p), "REPOSITORIO:TAG") || !strings.Contains(view(p), "sueltos") {
		t.Errorf("tab should wrap back to the containers tab:\n%s", view(p))
	}

	press(t, p, "?")
	if !strings.Contains(view(p), "Ayuda") {
		t.Errorf("? should open the full help:\n%s", view(p))
	}
	press(t, p, "?")
	if strings.Contains(view(p), "Ayuda") {
		t.Errorf("? again should close the help:\n%s", view(p))
	}
	if !strings.Contains(view(p), "q salir") {
		t.Errorf("the help bar is always visible:\n%s", view(p))
	}
}

func TestPanel_ListErrorGoesToStatus(t *testing.T) {
	fake := fixture()
	// The real service already adds the Spanish context to its errors.
	fake.Errs = map[string]error{"ListContainers": errors.New("no se pudieron listar los contenedores: permiso denegado")}
	p := newTestPanel(t, fake)
	drain(t, p, p.Init())

	l := lineWith(p, "permiso denegado")
	if !strings.Contains(l, "No se pudieron listar los contenedores: permiso denegado") {
		t.Errorf("list error should be shown as the service reports it:\n%s", view(p))
	}
	if n := strings.Count(strings.ToLower(view(p)), "no se pudieron listar"); n != 1 {
		t.Errorf("the context must appear once, got %d times:\n%s", n, view(p))
	}

	// The engine answers again: the error goes away and the tree appears.
	fake.Errs = nil
	_, cmd := p.Update(tickMsg(time.Now()))
	drain(t, p, cmd)
	if strings.Contains(view(p), "permiso denegado") || !strings.Contains(view(p), "sueltos") {
		t.Errorf("a successful reload should clear the error:\n%s", view(p))
	}
}

// Docker Desktop turned off while the panel is open: a short Spanish notice,
// never the dial error, and the panel keeps reloading.
func TestPanel_EngineDownWhileOpen(t *testing.T) {
	fake := fixture()
	p := newTestPanel(t, fake)
	drain(t, p, p.Init())

	fake.Errs = map[string]error{"ListContainers": fmt.Errorf("no se pudieron listar los contenedores: %w", docker.ErrEngineDown)}
	_, cmd := p.Update(tickMsg(time.Now()))
	drain(t, p, cmd)
	if l := lineWith(p, "reintentando"); !strings.Contains(l, "Docker dejó de responder; reintentando…") {
		t.Errorf("engine down should be reported as a retry notice:\n%s", view(p))
	}
	if strings.Contains(view(p), "no se pudieron listar") {
		t.Errorf("the notice replaces the wrapped error:\n%s", view(p))
	}

	_, cmd = p.Update(tickMsg(time.Now()))
	if cmd == nil {
		t.Fatal("the panel must keep reloading while the engine is down")
	}
	fake.Errs = nil
	drain(t, p, cmd)
	if strings.Contains(view(p), "reintentando") {
		t.Errorf("the notice should clear once the engine answers:\n%s", view(p))
	}
}

func TestPanel_ActionDoneReportsAndReloads(t *testing.T) {
	p := newTestPanel(t, fixture())
	drain(t, p, p.Init())

	_, cmd := p.Update(actionDoneMsg{label: "api reiniciado"})
	if cmd == nil {
		t.Error("a finished action should trigger a reload")
	}
	drain(t, p, cmd)
	if !strings.Contains(view(p), "api reiniciado") {
		t.Errorf("status should show the action result:\n%s", view(p))
	}
	_, _ = p.Update(actionDoneMsg{label: "reiniciar api", err: errors.New("falló")})
	if !strings.Contains(view(p), "Falló") {
		t.Errorf("status should show the action error:\n%s", view(p))
	}
}

func TestPanel_RenderFitsWindow(t *testing.T) {
	p := newTestPanel(t, fixture())
	p.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	drain(t, p, p.Init())
	press(t, p, "down")

	lines := strings.Split(view(p), "\n")
	if len(lines) > 12 {
		t.Errorf("view has %d lines, window is 12", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 60 {
			t.Errorf("line %q is %d cells wide, window is 60", l, w)
		}
	}
}
