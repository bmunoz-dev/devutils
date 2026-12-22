package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// fakeRunner records every invocation and returns configurable errors.
type fakeRunner struct {
	dockerCalls [][]string // args of Run
	rawCalls    [][]string // name + args of RunRaw
	runErr      error
	rawErr      error
	lookErr     error
	runOutput   string // written to stderr by Run, to test error excerpts
}

func (f *fakeRunner) Run(_ context.Context, _ string, args []string, _, stderr io.Writer) error {
	f.dockerCalls = append(f.dockerCalls, args)
	if f.runOutput != "" {
		_, _ = io.WriteString(stderr, f.runOutput)
	}
	return f.runErr
}

func (f *fakeRunner) LookPath() error { return f.lookErr }

func (f *fakeRunner) RunRaw(_ context.Context, name string, args ...string) error {
	f.rawCalls = append(f.rawCalls, append([]string{name}, args...))
	return f.rawErr
}

func (f *fakeRunner) Command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "docker", args...)
}

// fakePinger fails the first `failures` pings (forever if failures < 0).
type fakePinger struct {
	failures int
	calls    int
}

func (p *fakePinger) Ping(context.Context) error {
	p.calls++
	if p.failures < 0 || p.calls <= p.failures {
		return errors.New("connection refused")
	}
	return nil
}

func newController(r *fakeRunner, p *fakePinger, goos string, desktop bool) (*EngineController, *[]string) {
	var msgs []string
	return &EngineController{
		Endpoint:  Endpoint{Host: "unix:///x.sock", IsDesktop: desktop},
		Runner:    r,
		Pinger:    p,
		GOOS:      goos,
		Timeout:   time.Second,
		PollEvery: time.Millisecond,
		Progress:  func(m string) { msgs = append(msgs, m) },
	}, &msgs
}

func TestEnsureRunning_AlreadyUp(t *testing.T) {
	r, p := &fakeRunner{}, &fakePinger{}
	c, _ := newController(r, p, "linux", true)
	if err := c.EnsureRunning(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(r.dockerCalls)+len(r.rawCalls) != 0 {
		t.Fatalf("runner must not be used, got %v %v", r.dockerCalls, r.rawCalls)
	}
}

func TestEnsureRunning_AutostartDesktop(t *testing.T) {
	r, p := &fakeRunner{}, &fakePinger{failures: 3}
	c, msgs := newController(r, p, "linux", true)
	if err := c.EnsureRunning(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	want := []string{"desktop", "start", "--detach"}
	if len(r.dockerCalls) != 1 || strings.Join(r.dockerCalls[0], " ") != strings.Join(want, " ") {
		t.Fatalf("docker calls = %v, want [%v]", r.dockerCalls, want)
	}
	if (*msgs)[0] != "Iniciando Docker Desktop…" || (*msgs)[len(*msgs)-1] != "Docker listo" {
		t.Fatalf("unexpected progress: %v", *msgs)
	}
}

func TestEnsureRunning_NoAutostart(t *testing.T) {
	r, p := &fakeRunner{}, &fakePinger{failures: -1}
	c, _ := newController(r, p, "linux", true)
	err := c.EnsureRunning(context.Background(), false)
	if !errors.Is(err, ErrEngineDown) {
		t.Fatalf("err = %v, want ErrEngineDown", err)
	}
	if !strings.Contains(err.Error(), "devutils docker engine start") {
		t.Fatalf("message should say how to start: %v", err)
	}
	if len(r.dockerCalls)+len(r.rawCalls) != 0 {
		t.Fatal("runner must not be used without autostart")
	}
}

func TestEnsureRunning_Timeout(t *testing.T) {
	r, p := &fakeRunner{}, &fakePinger{failures: -1}
	c, _ := newController(r, p, "linux", true)
	c.Timeout, c.PollEvery = 50*time.Millisecond, 10*time.Millisecond
	begin := time.Now()
	err := c.EnsureRunning(context.Background(), true)
	if !errors.Is(err, ErrEngineDown) {
		t.Fatalf("err = %v, want ErrEngineDown", err)
	}
	if elapsed := time.Since(begin); elapsed > 500*time.Millisecond {
		t.Fatalf("took %v", elapsed)
	}
}

func TestEnsureRunning_ContextCanceled(t *testing.T) {
	r, p := &fakeRunner{}, &fakePinger{failures: -1}
	c, _ := newController(r, p, "linux", true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.EnsureRunning(ctx, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestStart_FallbackSystemctl(t *testing.T) {
	r, p := &fakeRunner{runErr: errors.New("boom")}, &fakePinger{failures: 1}
	c, _ := newController(r, p, "linux", true)
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.rawCalls) != 1 || strings.Join(r.rawCalls[0], " ") != "systemctl --user start docker-desktop" {
		t.Fatalf("raw calls = %v", r.rawCalls)
	}
}

func TestStart_NoDockerCLIOnLinuxUsesSystemctl(t *testing.T) {
	r, p := &fakeRunner{lookErr: errors.New("not found")}, &fakePinger{}
	c, _ := newController(r, p, "linux", true)
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.dockerCalls) != 0 || len(r.rawCalls) != 1 {
		t.Fatalf("docker=%v raw=%v", r.dockerCalls, r.rawCalls)
	}
}

func TestStart_NoDockerCLIOnWindows(t *testing.T) {
	r, p := &fakeRunner{lookErr: errors.New("not found")}, &fakePinger{}
	c, _ := newController(r, p, "windows", true)
	err := c.Start(context.Background())
	if !errors.Is(err, ErrNoDockerCLI) || !strings.Contains(err.Error(), "Docker Desktop") {
		t.Fatalf("err = %v", err)
	}
}

func TestStart_NativeEngineNeedsManual(t *testing.T) {
	r, p := &fakeRunner{}, &fakePinger{failures: -1}
	c, _ := newController(r, p, "linux", false)
	err := c.Start(context.Background())
	if !errors.Is(err, ErrNeedsManualStart) {
		t.Fatalf("err = %v, want ErrNeedsManualStart", err)
	}
	// It says the engine is down, not just that it is "managed manually".
	if want := "Docker no está corriendo y devutils no puede iniciarlo: ejecuta «sudo systemctl start docker»"; err.Error() != want {
		t.Fatalf("err = %q, want %q", err, want)
	}
	if len(r.dockerCalls)+len(r.rawCalls) != 0 {
		t.Fatal("must never run anything (no sudo)")
	}
}

// Without a context, or with DOCKER_HOST naming one of Docker Desktop's
// pipes, IsDesktop is false, yet Docker Desktop is what serves the engine.
func TestWindows_DesktopPipesUseDockerDesktop(t *testing.T) {
	for _, host := range []string{
		"npipe:////./pipe/docker_engine",
		"npipe:////./pipe/dockerDesktopLinuxEngine",
		"npipe:////./pipe/dockerDesktopWindowsEngine",
		"npipe:////./pipe/DOCKER_ENGINE", // pipe names are case-insensitive
		`npipe://\\.\pipe\docker_engine`,
	} {
		t.Run(host, func(t *testing.T) {
			r := &fakeRunner{}
			c, _ := newController(r, &fakePinger{}, "windows", false)
			c.Endpoint.Host = host
			if err := c.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := c.Stop(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(r.dockerCalls) != 2 ||
				strings.Join(r.dockerCalls[0], " ") != "desktop start --detach" ||
				strings.Join(r.dockerCalls[1], " ") != "desktop stop" {
				t.Fatalf("docker calls = %v", r.dockerCalls)
			}
		})
	}
}

// An engine that is not Docker Desktop's (e.g. docker-ce inside WSL2) must
// never start or stop Docker Desktop, which would be a different engine.
func TestWindows_OtherEnginesNeedManual(t *testing.T) {
	for _, host := range []string{
		"tcp://localhost:2375",
		"tcp://localhost:2375/docker_engine", // not a pipe, whatever its path
		"npipe:////./pipe/docker_wsl",
	} {
		t.Run(host, func(t *testing.T) {
			r := &fakeRunner{}
			c, _ := newController(r, &fakePinger{failures: -1}, "windows", false)
			c.Endpoint.Host = host

			err := c.EnsureRunning(context.Background(), true)
			want := "Docker no está corriendo y devutils no puede iniciarlo: inicia por tu cuenta el motor de «" + host + "»"
			if !errors.Is(err, ErrNeedsManualStart) || err.Error() != want {
				t.Errorf("start: err = %v, want %q", err, want)
			}
			err = c.Stop(context.Background())
			want = "devutils no puede detener Docker: detén por tu cuenta el motor de «" + host + "»"
			if !errors.Is(err, ErrNeedsManualStart) || err.Error() != want {
				t.Errorf("stop: err = %v, want %q", err, want)
			}
			if len(r.dockerCalls)+len(r.rawCalls) != 0 {
				t.Errorf("must not run anything, got %v %v", r.dockerCalls, r.rawCalls)
			}
		})
	}
}

// Once such an engine is up, devutils uses it like any other.
func TestWindows_OtherEngineAlreadyUp(t *testing.T) {
	r := &fakeRunner{}
	c, _ := newController(r, &fakePinger{}, "windows", false)
	c.Endpoint.Host = "tcp://localhost:2375"
	if err := c.EnsureRunning(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(r.dockerCalls)+len(r.rawCalls) != 0 {
		t.Fatalf("runner must not be used, got %v %v", r.dockerCalls, r.rawCalls)
	}
}

func TestStart_WindowsFailureNeedsManual(t *testing.T) {
	r := &fakeRunner{runErr: errors.New("exit 1"), runOutput: "  no such command  \n"}
	c, _ := newController(r, &fakePinger{}, "windows", false)
	c.Endpoint.Host = "npipe:////./pipe/docker_engine"
	err := c.Start(context.Background())
	if !errors.Is(err, ErrNeedsManualStart) {
		t.Fatalf("err = %v", err)
	}
	if !strings.HasPrefix(err.Error(), "Docker no está corriendo y devutils no puede iniciarlo: inicia Docker Desktop") ||
		!strings.Contains(err.Error(), "no such command") {
		t.Fatalf("message = %v", err)
	}
	if len(r.rawCalls) != 0 {
		t.Fatal("no systemctl on Windows")
	}
}

func TestStop(t *testing.T) {
	r := &fakeRunner{}
	c, _ := newController(r, &fakePinger{}, "linux", true)
	if err := c.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.dockerCalls[0], " ") != "desktop stop" {
		t.Fatalf("calls = %v", r.dockerCalls)
	}

	r2 := &fakeRunner{}
	c2, _ := newController(r2, &fakePinger{}, "linux", false)
	err := c2.Stop(context.Background())
	if want := "devutils no puede detener Docker: ejecuta «sudo systemctl stop docker»"; !errors.Is(err, ErrNeedsManualStart) || err.Error() != want {
		t.Fatalf("err = %q, want %q", err, want)
	}
}

func TestStatus(t *testing.T) {
	c, _ := newController(&fakeRunner{}, &fakePinger{}, "linux", true)
	if got := c.Status(context.Background()); got != EngineRunning {
		t.Fatalf("got %s", got)
	}
	c, _ = newController(&fakeRunner{}, &fakePinger{failures: -1}, "linux", true)
	if got := c.Status(context.Background()); got != EngineStopped {
		t.Fatalf("got %s", got)
	}
}

func TestExecRunner_CommandSetsEnvDirArgs(t *testing.T) {
	r := NewExecRunner(Endpoint{Host: "unix:///x.sock"})
	cmd := r.Command(context.Background(), "/tmp", "ps", "-a")
	if cmd.Dir != "/tmp" || cmd.Args[len(cmd.Args)-1] != "-a" {
		t.Fatalf("dir=%q args=%v", cmd.Dir, cmd.Args)
	}
	if cmd.WaitDelay <= 0 {
		t.Fatal("WaitDelay must be set so a cancelled command cannot hang on inherited pipes")
	}
	last := cmd.Env[len(cmd.Env)-1]
	if last != "DOCKER_HOST=unix:///x.sock" {
		t.Fatalf("last env = %q", last)
	}
}

func TestStart_WarnsWhenDesktopWillOpenItsWindow(t *testing.T) {
	dir := t.TempDir()
	settings := writeSettings(t, dir, "settings-store.json", `{}`)
	r, p := &fakeRunner{}, &fakePinger{failures: 1}
	c, msgs := newController(r, p, "linux", true)
	var warnings []string
	c.DesktopSettings = []string{settings}
	c.Warn = func(m string) { warnings = append(warnings, m) }
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0] != DashboardHint {
		t.Fatalf("warnings = %q, want [%q]", warnings, DashboardHint)
	}
	for _, m := range *msgs {
		if m == DashboardHint {
			t.Fatal("with Warn set, the hint must not also go to Progress")
		}
	}
}

func TestStart_NoWarningWhenWindowDisabledOrUnknown(t *testing.T) {
	dir := t.TempDir()
	off := writeSettings(t, dir, "settings-store.json", `{"OpenUIOnStartupDisabled": true}`)
	for _, files := range [][]string{{off}, nil} {
		c, msgs := newController(&fakeRunner{}, &fakePinger{failures: 1}, "linux", true)
		c.DesktopSettings = files
		if err := c.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		for _, m := range *msgs {
			if m == DashboardHint {
				t.Fatalf("files %v: unexpected hint", files)
			}
		}
	}
}

func TestStart_WarningFallsBackToProgress(t *testing.T) {
	settings := writeSettings(t, t.TempDir(), "settings-store.json", `{}`)
	c, msgs := newController(&fakeRunner{}, &fakePinger{failures: 1}, "linux", true)
	c.DesktopSettings = []string{settings}
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range *msgs {
		found = found || m == DashboardHint
	}
	if !found {
		t.Fatalf("progress %q should carry the hint when Warn is nil", *msgs)
	}
}

func TestEnsureRunning_PermissionDeniedDoesNotAutostart(t *testing.T) {
	r := &fakeRunner{}
	c, _ := newController(r, &fakePinger{}, "linux", false)
	c.Pinger = pingerFunc(func(context.Context) error {
		return fmt.Errorf("no se pudo conectar con Docker: %w", errEnginePermission)
	})
	err := c.EnsureRunning(context.Background(), true)
	if !errors.Is(err, ErrEnginePermission) {
		t.Fatalf("err = %v, want ErrEnginePermission", err)
	}
	if len(r.dockerCalls)+len(r.rawCalls) != 0 {
		t.Fatal("a permission problem is not a stopped engine: nothing to start")
	}
}

// pingerFunc adapts a function to the Pinger interface.
type pingerFunc func(context.Context) error

func (f pingerFunc) Ping(ctx context.Context) error { return f(ctx) }
