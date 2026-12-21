package dockerui

import (
	"context"
	"errors"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"io"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// stubRunner is a docker.Runner that never starts docker. Command records
// the arguments and returns `true`, or what script builds (tests that need
// a command with some output or exit status).
type stubRunner struct {
	lookErr  error
	commands [][]string
	script   func() *exec.Cmd
}

func (r *stubRunner) Run(context.Context, string, []string, io.Writer, io.Writer) error { return nil }
func (r *stubRunner) LookPath() error                                                   { return r.lookErr }
func (r *stubRunner) RunRaw(context.Context, string, ...string) error                   { return nil }
func (r *stubRunner) Command(_ context.Context, _ string, args ...string) *exec.Cmd {
	r.commands = append(r.commands, args)
	if r.script != nil {
		return r.script()
	}
	return exec.Command("true")
}

// selectContainer moves the cursor to the row of the named container.
func selectContainer(t *testing.T, p *Panel, name string) {
	t.Helper()
	for i, r := range p.rows {
		if r.kind == rowContainer && r.container.Name == name {
			p.cursor = i
			return
		}
	}
	t.Fatalf("container %q not in the tree", name)
}

// loadedPanel returns a panel over fake with the list loaded and api1 selected.
func loadedPanel(t *testing.T, fake *dockertest.Fake) *Panel {
	t.Helper()
	p := newTestPanel(t, fake)
	drain(t, p, p.Init())
	selectContainer(t, p, "nexus_soft-api-1")
	return p
}

func TestRestart_ConfirmThenCall(t *testing.T) {
	fake := fixture()
	p := loadedPanel(t, fake)

	press(t, p, "r")
	if !strings.Contains(view(p), "Reiniciar") {
		t.Fatalf("r should open the confirmation:\n%s", view(p))
	}
	if len(fake.Calls) != 0 {
		t.Fatalf("nothing may run before answering, got %v", fake.Calls)
	}
	press(t, p, "y")
	if want := []string{"RestartContainer api1"}; !reflect.DeepEqual(fake.Calls, want) {
		t.Errorf("calls = %v, want %v", fake.Calls, want)
	}
	if !strings.Contains(view(p), "✓ Reiniciado nexus_soft-api-1") {
		t.Errorf("status should report the restart:\n%s", view(p))
	}

	fake2 := fixture()
	p2 := loadedPanel(t, fake2)
	press(t, p2, "r")
	press(t, p2, "n")
	if len(fake2.Calls) != 0 {
		t.Errorf("n must not call the engine, got %v", fake2.Calls)
	}
}

// The engine's errors already say what failed ("no se pudo reiniciar «id»:
// …"); the status line shows them once, capitalized, with no extra prefix.
func TestPanel_EngineErrorsNotDoubled(t *testing.T) {
	cases := []struct {
		method, verb string
		keys         []string
	}{
		{"RestartContainer", "no se pudo reiniciar", []string{"r", "y"}},
		{"StopContainer", "no se pudo detener", []string{"x", "y"}},
		{"InspectContainer", "no se pudo inspeccionar", []string{"i"}},
		{"Logs", "no se pudieron leer los logs de", []string{"l"}},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			fake := fixture()
			// The same shape as docker.engineErr.
			fake.Errs = map[string]error{tc.method: fmt.Errorf("%s «api1»: %w", tc.verb, errors.New("conflicto"))}
			p := loadedPanel(t, fake)
			for _, k := range tc.keys {
				press(t, p, k)
			}
			out := strings.ToLower(view(p))
			if n := strings.Count(out, tc.verb); n != 1 {
				t.Errorf("%q appears %d times, want once:\n%s", tc.verb, n, view(p))
			}
			if want := capitalize(tc.verb) + " «api1»: conflicto"; !strings.Contains(view(p), want) {
				t.Errorf("status should read %q:\n%s", want, view(p))
			}
		})
	}
}

func TestRemove_DefaultsToNo(t *testing.T) {
	fake := fixture()
	p := loadedPanel(t, fake)

	press(t, p, "D")
	if out := view(p); !strings.Contains(out, "nexus_soft-api-1") || !strings.Contains(out, "node:22") {
		t.Errorf("the question should name the container and its image:\n%s", out)
	}
	press(t, p, "enter")
	if len(fake.Calls) != 0 {
		t.Errorf("enter on the default (No) must not remove, got %v", fake.Calls)
	}

	press(t, p, "D")
	press(t, p, "y")
	if want := []string{"RemoveContainer api1"}; !reflect.DeepEqual(fake.Calls, want) {
		t.Errorf("calls = %v, want %v", fake.Calls, want)
	}
	if !strings.Contains(view(p), "✓ Eliminado") {
		t.Errorf("status should report the removal:\n%s", view(p))
	}
}

func TestRemove_RunningSaysSo(t *testing.T) {
	p := loadedPanel(t, fixture())
	press(t, p, "D")
	if !strings.Contains(view(p), "en ejecución") {
		t.Errorf("removing a running container should warn about it:\n%s", view(p))
	}
}

func TestStopStart_ToggleByState(t *testing.T) {
	fake := fixture()
	fake.Containers[0].State = docker.StateExited
	p := loadedPanel(t, fake)

	// Stopped: x starts it, with no confirmation.
	press(t, p, "x")
	if want := []string{"StartContainer api1"}; !reflect.DeepEqual(fake.Calls, want) {
		t.Errorf("calls = %v, want %v", fake.Calls, want)
	}
	if !strings.Contains(view(p), "✓ Iniciado") {
		t.Errorf("status should report the start:\n%s", view(p))
	}

	// Running: x asks first, then stops.
	fake.Calls = nil
	selectContainer(t, p, "nexus_soft-db-1")
	press(t, p, "x")
	if len(fake.Calls) != 0 {
		t.Fatalf("stop must ask first, got %v", fake.Calls)
	}
	press(t, p, "y")
	if want := []string{"StopContainer db1"}; !reflect.DeepEqual(fake.Calls, want) {
		t.Errorf("calls = %v, want %v", fake.Calls, want)
	}
}

func TestActions_ErrorShownAsReported(t *testing.T) {
	fake := fixture()
	fake.Errs = map[string]error{"RestartContainer": errors.New("no se pudo contactar con el motor")}
	p := loadedPanel(t, fake)
	press(t, p, "r")
	press(t, p, "y")
	if !strings.Contains(view(p), "No se pudo contactar con el motor") {
		t.Errorf("the service error should reach the status line:\n%s", view(p))
	}
}

func TestActions_IgnoredOnProjectRow(t *testing.T) {
	fake := fixture()
	p := newTestPanel(t, fake)
	drain(t, p, p.Init()) // cursor on the project header
	for _, k := range []string{"r", "x", "D", "l", "i", "s"} {
		press(t, p, k)
	}
	if len(fake.Calls) != 0 || p.modal != nil || p.logs != nil || p.inspect != nil {
		t.Errorf("container keys must do nothing on a project row (calls %v)", fake.Calls)
	}
}

func TestShell_NoDockerCLI(t *testing.T) {
	runner := &stubRunner{lookErr: docker.ErrNoDockerCLI}
	p := NewPanel(Deps{Svc: fixture(), Runner: runner, Refresh: time.Millisecond, Theme: tui.NewTheme("default", false)})
	t.Cleanup(p.Close)
	drain(t, p, p.Init())
	selectContainer(t, p, "nexus_soft-api-1")

	press(t, p, "s")
	if !strings.Contains(view(p), "No se puede abrir la shell: se necesita el comando docker en el PATH") {
		t.Errorf("status should explain the missing docker CLI:\n%s", view(p))
	}
	if len(runner.commands) != 0 {
		t.Errorf("no command may be built, got %v", runner.commands)
	}
}

func TestShell_StoppedContainer(t *testing.T) {
	fake := fixture()
	fake.Containers[0].State = docker.StateExited
	runner := &stubRunner{}
	p := NewPanel(Deps{Svc: fake, Runner: runner, Refresh: time.Millisecond, Theme: tui.NewTheme("default", false)})
	t.Cleanup(p.Close)
	drain(t, p, p.Init())
	selectContainer(t, p, "nexus_soft-api-1")

	press(t, p, "s")
	if !strings.Contains(view(p), "El contenedor no está en ejecución") {
		t.Errorf("status should say the container is not running:\n%s", view(p))
	}
	if len(runner.commands) != 0 {
		t.Errorf("no command may be built, got %v", runner.commands)
	}
}

func TestShell_BuildsExecCommand(t *testing.T) {
	runner := &stubRunner{}
	p := NewPanel(Deps{Svc: fixture(), Runner: runner, Shell: "zsh", Refresh: time.Millisecond, Theme: tui.NewTheme("default", false)})
	t.Cleanup(p.Close)
	drain(t, p, p.Init())
	selectContainer(t, p, "nexus_soft-api-1")

	_, cmd := p.Update(keyMsg("s"))
	if cmd == nil {
		t.Fatal("s should return the exec command")
	}
	if want := [][]string{{"exec", "-it", "api1", "zsh"}}; !reflect.DeepEqual(runner.commands, want) {
		t.Errorf("commands = %v, want %v", runner.commands, want)
	}
}

func TestShellDone_ExitStatusIsNotAFailure(t *testing.T) {
	p := loadedPanel(t, fixture())
	exitErr := &exec.ExitError{}
	if msg := shellDone(exitErr); msg.(actionDoneMsg).err != nil {
		t.Errorf("a shell exit status is the end of the session, not a failure: %v", msg)
	}
	startErr := errors.New("boom")
	_, _ = p.Update(shellDone(startErr))
	if !strings.Contains(view(p), "boom") {
		t.Errorf("a start failure should be shown:\n%s", view(p))
	}
}

func TestInspect_MasksSecrets(t *testing.T) {
	fake := fixture()
	fake.Details = map[string]docker.ContainerDetail{"api1": {
		Container: fake.Containers[0],
		Env: []docker.EnvVar{
			{Key: "NODE_ENV", Value: "production"},
			{Key: "DB_PASSWORD", Value: "x-hunter2", Secret: true},
		},
		Mounts:   []docker.Mount{{Type: "bind", Source: "/srv/app", Destination: "/app"}},
		Networks: []string{"nexus_default"},
		Command:  "node server.js",
	}}
	p := loadedPanel(t, fake)

	press(t, p, "i")
	out := view(p)
	for _, want := range []string{"Puertos", "Variables", "Volúmenes", "Redes", "Comando",
		"NODE_ENV=production", "DB_PASSWORD=••••", "/srv/app", "nexus_default", "node server.js"} {
		if !strings.Contains(out, want) {
			t.Errorf("inspect view misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "hunter2") {
		t.Errorf("the secret value must not be shown:\n%s", out)
	}

	press(t, p, "down") // NODE_ENV -> DB_PASSWORD
	press(t, p, "v")
	if !strings.Contains(view(p), "DB_PASSWORD=x-hunter2") {
		t.Errorf("v should reveal the selected variable:\n%s", view(p))
	}
	press(t, p, "v")
	if strings.Contains(view(p), "hunter2") {
		t.Errorf("v again should hide it:\n%s", view(p))
	}

	press(t, p, "q") // back, not quit
	if p.inspect != nil || strings.Contains(view(p), "Variables") {
		t.Errorf("q should go back to the tree:\n%s", view(p))
	}
}

func TestInspect_ErrorGoesToStatus(t *testing.T) {
	fake := fixture()
	fake.Errs = map[string]error{"InspectContainer": errors.New("sin respuesta")}
	p := loadedPanel(t, fake)
	press(t, p, "i")
	if p.inspect != nil || !strings.Contains(view(p), "Sin respuesta") {
		t.Errorf("an inspect error should return to the tree with a status:\n%s", view(p))
	}
}

func TestQuit_CtrlCWorksInModes(t *testing.T) {
	p := loadedPanel(t, fixture())
	press(t, p, "r")
	_, cmd := p.Update(keyMsg("ctrl+c"))
	if cmd == nil {
		t.Fatal("ctrl+c should quit from the modal")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("want tea.QuitMsg, got %T", cmd())
	}
}

func TestInspect_PagingReachesEndAndClipsLines(t *testing.T) {
	fake := fixture()
	env := make([]docker.EnvVar, 40)
	for i := range env {
		env[i] = docker.EnvVar{Key: fmt.Sprintf("VAR_%02d", i), Value: "v"}
	}
	env[0].Value = strings.Repeat("/usr/local/bin:", 20) // PATH-like, far wider than 60
	fake.Details = map[string]docker.ContainerDetail{"api1": {
		Container: fake.Containers[0], Env: env, Networks: []string{"net"},
		Command: strings.Repeat("node --flag ", 20),
	}}
	p := loadedPanel(t, fake)
	p.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	press(t, p, "i")
	for i := 0; i < 20 && !strings.Contains(view(p), "Comando"); i++ {
		press(t, p, "pgdown")
		lines := strings.Split(view(p), "\n")
		if len(lines) > 12 {
			t.Fatalf("view has %d lines, window is 12", len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > 60 {
				t.Fatalf("line %q is %d cells wide", l, w)
			}
		}
	}
	if !strings.Contains(view(p), "Comando") {
		t.Errorf("paging down should reach the last section:\n%s", view(p))
	}
}
