package dockerui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// appView returns the app's screen without ANSI styles.
func appView(a *App) string { return ansi.Strip(a.View().Content) }

func TestWaitScreen_ThenPanel(t *testing.T) {
	panel := newTestPanel(t, fixture())
	app := NewApp(panel, func(ctx context.Context, progress, warn func(string)) error { return nil })
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	app.Update(engineProgressMsg("Iniciando Docker Desktop…"))
	if !strings.Contains(appView(app), "Iniciando Docker Desktop…") {
		t.Errorf("wait screen should show the progress:\n%s", appView(app))
	}
	app.Update(engineProgressMsg("Esperando al motor de Docker… (3s)"))
	if out := appView(app); !strings.Contains(out, "Esperando al motor de Docker… (3s)") || strings.Contains(out, "CONTENEDORES") {
		t.Errorf("wait screen should show the latest progress, not the panel:\n%s", out)
	}

	_, cmd := app.Update(engineReadyMsg{})
	if app.waiting {
		t.Fatal("after the ready message the app should show the panel")
	}
	drain(t, panel, cmd) // the panel's Init: loads the containers
	out := appView(app)
	if !strings.Contains(out, "CONTENEDORES") || !strings.Contains(out, "nexus_soft") {
		t.Errorf("the panel should be on screen with its data:\n%s", out)
	}
	// From now on keys reach the panel.
	app.Update(keyMsg("2"))
	if panel.tab != tabImages {
		t.Errorf("keys should go to the panel, tab = %v", panel.tab)
	}
	if app.Err() != nil {
		t.Errorf("Err = %v, want nil", app.Err())
	}
}

func TestWaitScreen_ErrorThenQuit(t *testing.T) {
	panel := newTestPanel(t, fixture())
	app := NewApp(panel, nil)
	startErr := errors.New("Docker no está corriendo: no respondió tras esperar 90 s")

	app.Update(engineReadyMsg{err: startErr})
	out := appView(app)
	for _, s := range []string{"no respondió tras esperar 90 s", "Prueba: devutils docker engine start", "q para salir"} {
		if !strings.Contains(out, s) {
			t.Errorf("error screen should show %q:\n%s", s, out)
		}
	}
	_, cmd := app.Update(keyMsg("q"))
	if cmd == nil {
		t.Fatal("q should quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q should return tea.Quit")
	}
	if !errors.Is(app.Err(), startErr) {
		t.Errorf("Err = %v, want the start error (exit 1)", app.Err())
	}
}

func TestWaitScreen_ManualStartHasNoExtraHint(t *testing.T) {
	app := NewApp(newTestPanel(t, fixture()), nil)
	manual := errors.Join(docker.ErrNeedsManualStart, errors.New("Ejecuta: sudo systemctl start docker"))
	app.Update(engineReadyMsg{err: manual})
	if out := appView(app); strings.Contains(out, "engine start") || !strings.Contains(out, "sudo systemctl start docker") {
		t.Errorf("a manual-start error already says what to run:\n%s", out)
	}
}

func TestWaitScreen_StartReportsProgress(t *testing.T) {
	app := NewApp(newTestPanel(t, fixture()), func(ctx context.Context, progress, warn func(string)) error {
		progress("Iniciando Docker Desktop…")
		return nil
	})
	// Run the start command by hand, then the progress listener.
	if msg, ok := app.startEngine()().(engineReadyMsg); !ok || msg.err != nil {
		t.Fatalf("start command returned %#v", msg)
	}
	if msg := app.listenProgress()(); msg != engineProgressMsg("Iniciando Docker Desktop…") {
		t.Errorf("listener returned %#v", msg)
	}
	if msg := app.listenProgress()(); msg != nil {
		t.Errorf("after the start finished the listener should stop, got %#v", msg)
	}
}

func TestWaitScreen_CtrlCWhileWaiting(t *testing.T) {
	app := NewApp(newTestPanel(t, fixture()), nil)
	_, cmd := app.Update(keyMsg("ctrl+c"))
	if cmd == nil {
		t.Fatal("ctrl+c should quit while waiting")
	}
	if !errors.Is(app.Err(), context.Canceled) {
		t.Errorf("Err = %v, want context.Canceled (exit 130)", app.Err())
	}
}

// A warning stays on the wait screen while the progress messages change.
func TestWaitScreen_WarningStaysVisible(t *testing.T) {
	app := NewApp(newTestPanel(t, fixture()), func(ctx context.Context, progress, warn func(string)) error {
		warn(docker.DashboardHint)
		progress("Iniciando Docker Desktop…")
		return nil
	})
	app.Update(tea.WindowSizeMsg{Width: 200, Height: 24})
	if msg, ok := app.startEngine()().(engineReadyMsg); !ok || msg.err != nil {
		t.Fatalf("start command returned %#v", msg)
	}
	for msg := app.listenProgress()(); msg != nil; msg = app.listenProgress()() {
		app.Update(msg)
	}
	app.Update(engineProgressMsg("Esperando al motor de Docker… (3s)"))
	out := appView(app)
	if !strings.Contains(out, "Esperando al motor de Docker… (3s)") || !strings.Contains(out, "Docker Desktop abrirá su ventana") {
		t.Errorf("progress and warning should both be on screen:\n%s", out)
	}
}

func TestWaitScreen_PermissionErrorHasNoExtraHint(t *testing.T) {
	app := NewApp(newTestPanel(t, fixture()), nil)
	app.Update(engineReadyMsg{err: fmt.Errorf("x: %w", docker.ErrEnginePermission)})
	if out := appView(app); strings.Contains(out, "engine start") {
		t.Errorf("starting the engine does not fix a permission problem:\n%s", out)
	}
}
