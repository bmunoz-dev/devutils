package cli

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

func TestPs_Human(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "ps", "--all"); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "ps", h.out.String())
}

func TestPs_JSON(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "ps", "--json"); err != nil {
		t.Fatal(err)
	}
	var got []docker.Container
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, h.out)
	}
	if len(got) != 2 || got[0].Name != "api" {
		t.Errorf("got %+v", got)
	}
}

func TestPs_JSONEmptyIsArray(t *testing.T) {
	h := newHarness(t)
	h.svc.Containers = nil
	if err := h.run("docker", "ps", "--json"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(h.out.String()); got != "[]" {
		t.Errorf("stdout = %q, want []", got)
	}
}

// Review focus 3: autostart progress must never pollute stdout.
func TestPs_JSONStdoutClean(t *testing.T) {
	h := newHarness(t)
	h.svc.PingFailures = 2
	if err := h.run("docker", "ps", "--json"); err != nil {
		t.Fatal(err)
	}
	var got []docker.Container
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n%q", err, h.out)
	}
	if !strings.Contains(h.errBuf.String(), "Iniciando Docker Desktop") {
		t.Errorf("progress missing from stderr: %q", h.errBuf)
	}
	if len(h.runner.runs) != 1 {
		t.Errorf("runner.Run calls = %v, want one `docker desktop start`", h.runner.runs)
	}
}

func TestPs_QuietSuppressesProgress(t *testing.T) {
	h := newHarness(t)
	h.svc.PingFailures = 2
	if err := h.run("docker", "ps", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if h.errBuf.Len() != 0 {
		t.Errorf("stderr = %q, want empty", h.errBuf)
	}
}

// Review focus 1: Docker off and no autostart → Spanish message, exit 1.
func TestPs_EngineDownNoStart(t *testing.T) {
	h := newHarness(t)
	h.svc.PingFailures = 100
	err := h.run("docker", "ps", "--no-start")
	if exitcode.Code(err) != 1 {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	msg := h.errBuf.String()
	for _, want := range []string{"Docker no está corriendo", "devutils docker engine start"} {
		if !strings.Contains(msg, want) {
			t.Errorf("stderr %q lacks %q", msg, want)
		}
	}
	if len(h.runner.runs) != 0 {
		t.Errorf("--no-start must not run anything, got %v", h.runner.runs)
	}
}

func TestStop_Partial(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "stop", "ap"); err != nil {
		t.Fatal(err)
	}
	if got := h.svc.CallLog(); len(got) != 1 || got[0] != "StopContainer aaa111" {
		t.Errorf("calls = %v", got)
	}
	if !strings.Contains(h.errBuf.String(), "✓ detenido api") {
		t.Errorf("stderr = %q", h.errBuf)
	}
}

// Review focus 2: never act on the first of several matches without a TTY.
func TestStop_AmbiguousNoTTY(t *testing.T) {
	h := newHarness(t)
	h.svc.Containers = append(h.svc.Containers, docker.Container{ID: "ddd444", Name: "api-worker", State: docker.StateRunning})
	err := h.run("docker", "stop", "ap")
	if exitcode.Code(err) != 2 {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	for _, name := range []string{"api", "api-worker"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("message %q lacks %q", err, name)
		}
	}
	if len(h.svc.CallLog()) != 0 {
		t.Errorf("calls = %v, want none", h.svc.CallLog())
	}
}

func TestStop_NoMatchIsUsageError(t *testing.T) {
	h := newHarness(t)
	err := h.run("docker", "stop", "zzz")
	if exitcode.Code(err) != 2 {
		t.Errorf("Code = %d, err = %v", exitcode.Code(err), err)
	}
}

func TestStartRestart(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "start", "old"); err != nil {
		t.Fatal(err)
	}
	if err := h.run("docker", "restart", "db", "api"); err != nil {
		t.Fatal(err)
	}
	want := []string{"StartContainer ccc333", "RestartContainer bbb222", "RestartContainer aaa111"}
	if got := h.svc.CallLog(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

func TestRm_NoTTYWithoutYes(t *testing.T) {
	h := newHarness(t)
	err := h.run("docker", "rm", "old")
	if exitcode.Code(err) != 2 || !strings.Contains(err.Error(), "añade --yes") {
		t.Fatalf("err = %v (code %d)", err, exitcode.Code(err))
	}
	if len(h.svc.CallLog()) != 0 {
		t.Errorf("calls = %v, want none", h.svc.CallLog())
	}
	if !strings.Contains(h.errBuf.String(), "old") {
		t.Errorf("names should be listed before confirming: %q", h.errBuf)
	}

	h.errBuf.Reset()
	if err := h.run("docker", "rm", "old", "--yes"); err != nil {
		t.Fatal(err)
	}
	if got := h.svc.CallLog(); len(got) != 1 || got[0] != "RemoveContainer ccc333" {
		t.Errorf("calls = %v", got)
	}
	if !strings.Contains(h.errBuf.String(), "✓ eliminado old") {
		t.Errorf("stderr = %q", h.errBuf)
	}
}

func TestLogs_Grep(t *testing.T) {
	h := newHarness(t)
	h.svc.LogText = map[string]string{"aaa111": "a\nERROR x\nb\n"}
	if err := h.run("docker", "logs", "api", "--grep", "error"); err != nil {
		t.Fatal(err)
	}
	if got := h.out.String(); got != "ERROR x\n" {
		t.Errorf("stdout = %q", got)
	}
}

func TestStats_Human(t *testing.T) {
	h := newHarness(t)
	h.svc.Stats = map[string][]docker.StatsSample{
		"aaa111": {{CPUPercent: 12.34, CPUAvailable: true, MemUsage: 300 << 20, MemLimit: 1 << 30, MemAvailable: true, NetRxBytes: 2048, NetTxBytes: 1024}},
		"bbb222": {{}}, // nothing available → n/d
	}
	if err := h.run("docker", "stats"); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "stats", h.out.String())
}

func TestStats_JSON(t *testing.T) {
	h := newHarness(t)
	h.svc.Stats = map[string][]docker.StatsSample{"aaa111": {{CPUPercent: 5, CPUAvailable: true}}}
	if err := h.run("docker", "stats", "api", "--json"); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["name"] != "api" || got[0]["cpu_percent"] != 5.0 {
		t.Errorf("got %v", got)
	}
}

// A restarting container is listed by the engine as "up" but has no stats:
// it is left out instead of failing the whole command.
func TestStats_SkipsNotRunning(t *testing.T) {
	h := newHarness(t)
	h.svc.Containers = append(h.svc.Containers, docker.Container{ID: "ddd444", Name: "flaky", Image: "x", State: docker.StateRestarting})
	h.svc.Stats = map[string][]docker.StatsSample{"aaa111": {{}}, "bbb222": {{}}}
	if err := h.run("docker", "stats"); err != nil {
		t.Fatalf("err = %v, stderr = %q", err, h.errBuf)
	}
	out := h.out.String()
	if !strings.Contains(out, "api") || !strings.Contains(out, "db") || strings.Contains(out, "flaky") {
		t.Errorf("stdout = %q", out)
	}
}

// Naming a stopped container is not an error: it is skipped with a note.
func TestStats_NamedNotRunning(t *testing.T) {
	h := newHarness(t)
	h.svc.Stats = map[string][]docker.StatsSample{"aaa111": {{}}}
	if err := h.run("docker", "stats", "api", "old"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.out.String(), "api") || !strings.Contains(h.errBuf.String(), "«old» no está en ejecución") {
		t.Errorf("stdout = %q, stderr = %q", h.out, h.errBuf)
	}
}

// When some readings fail the others are still printed (valid JSON too),
// and the command exits 1 naming the failed container.
func TestStats_PartialFailure(t *testing.T) {
	h := newHarness(t)
	h.svc.Stats = map[string][]docker.StatsSample{"aaa111": {{CPUPercent: 5, CPUAvailable: true}}} // none for db
	err := h.run("docker", "stats", "--json")
	if exitcode.Code(err) != 1 || !strings.Contains(err.Error(), "db") {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	var got []map[string]any
	if jerr := json.Unmarshal(h.out.Bytes(), &got); jerr != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", jerr, h.out)
	}
	if len(got) != 1 || got[0]["name"] != "api" {
		t.Errorf("got %v", got)
	}
}

func TestShell_RequiresTTY(t *testing.T) {
	h := newHarness(t)
	err := h.run("docker", "shell", "api")
	if exitcode.Code(err) != 2 {
		t.Errorf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	if len(h.runner.commands) != 0 {
		t.Errorf("commands = %v", h.runner.commands)
	}
}

func TestShell_SingleExecAutoShell(t *testing.T) {
	h := newHarness(t)
	h.deps.IsTTY = func() bool { return true }
	// Even if the session ends with 127 (mistyped command), nothing is retried.
	h.runner.commandFn = func([]string) *exec.Cmd { return exec.Command("sh", "-c", "exit 127") }
	if err := h.run("docker", "shell", "api"); err != nil {
		t.Fatal(err)
	}
	if len(h.runner.commands) != 1 {
		t.Fatalf("commands = %v, want exactly one exec", h.runner.commands)
	}
	if got, want := h.runner.commands[0], docker.ShellExecArgs("aaa111", ""); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %v, want %v", got, want)
	}
}

func TestShell_CmdFlag(t *testing.T) {
	h := newHarness(t)
	h.deps.IsTTY = func() bool { return true }
	if err := h.run("docker", "shell", "api", "--cmd", "zsh"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.runner.commands[0], " "); got != "exec -it aaa111 zsh" {
		t.Errorf("argv = %q", got)
	}
}

func TestShell_NoDockerCLI(t *testing.T) {
	h := newHarness(t)
	h.deps.IsTTY = func() bool { return true }
	h.runner.lookErr = docker.ErrNoDockerCLI
	err := h.run("docker", "shell", "api")
	if exitcode.Code(err) != 1 || !errors.Is(err, docker.ErrNoDockerCLI) ||
		err.Error() != "no se puede abrir la shell: se necesita el comando docker en el PATH" {
		t.Errorf("err = %v (code %d)", err, exitcode.Code(err))
	}
}

// closingService is a Fake that counts Close calls, like the real Engine
// whose HTTP client must be released after each command.
type closingService struct {
	*dockertest.Fake
	closed int
}

func (c *closingService) Close() error { c.closed++; return nil }

func TestDocker_ClosesServiceAfterCommand(t *testing.T) {
	for _, args := range [][]string{
		{"docker", "ps"},
		{"docker", "ps", "--no-start"},
		{"docker", "engine", "status"},
	} {
		h := newHarness(t)
		svc := &closingService{Fake: h.svc}
		h.deps.NewService = func(docker.Endpoint) (docker.Service, error) { return svc, nil }
		if args[len(args)-1] == "--no-start" {
			h.svc.PingFailures = 100 // error path must close too
		}
		_ = h.run(args...)
		if svc.closed != 1 {
			t.Errorf("%v: Close called %d times, want 1", args, svc.closed)
		}
	}
}

// ---- stop without names ----

func TestStop_All(t *testing.T) {
	for _, args := range [][]string{{"docker", "stop", "--all"}, {"dstop", "-a"}} {
		h := newHarness(t)
		if err := h.run(args...); err != nil {
			t.Fatal(err)
		}
		// "old" is already stopped, so it is left alone.
		want := "StopContainer aaa111|StopContainer bbb222"
		if got := strings.Join(h.svc.CallLog(), "|"); got != want {
			t.Errorf("%v: calls = %v, want %v", args, got, want)
		}
	}
}

func TestStop_AllKeepsGoingAfterAFailure(t *testing.T) {
	h := newHarness(t)
	h.svc.Errs = map[string]error{"StopContainer": errors.New("boom")}
	err := h.run("docker", "stop", "--all")
	if exitcode.Code(err) != 1 || len(h.svc.CallLog()) != 2 {
		t.Errorf("Code = %d, calls = %v", exitcode.Code(err), h.svc.CallLog())
	}
}

func TestStop_AllWithNamesIsUsageError(t *testing.T) {
	h := newHarness(t)
	err := h.run("docker", "stop", "api", "--all")
	if exitcode.Code(err) != 2 || len(h.svc.CallLog()) != 0 {
		t.Errorf("Code = %d, calls = %v", exitcode.Code(err), h.svc.CallLog())
	}
}

// A script that forgets the name must not stop anything, nor wait for a menu.
func TestStop_NoNamesNoTTY(t *testing.T) {
	h := newHarness(t)
	err := h.run("docker", "stop")
	if exitcode.Code(err) != 2 || len(h.svc.CallLog()) != 0 {
		t.Fatalf("Code = %d, calls = %v", exitcode.Code(err), h.svc.CallLog())
	}
	if !strings.Contains(err.Error(), "--all") {
		t.Errorf("the message should mention --all: %v", err)
	}
}

func TestStop_NothingRunning(t *testing.T) {
	h := newHarness(t)
	h.deps.IsTTY = func() bool { return true }
	h.svc.Containers = h.svc.Containers[2:] // only "old", stopped
	for _, args := range [][]string{{"docker", "stop"}, {"docker", "stop", "--all"}} {
		h.errBuf.Reset()
		if err := h.run(args...); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.errBuf.String(), "No hay contenedores en ejecución") {
			t.Errorf("%v: stderr = %q", args, h.errBuf)
		}
	}
}

// The menu itself, driven with real key presses through stdin.
func TestStop_Menu(t *testing.T) {
	const up, down, enter = "\x1b[A", "\x1b[B", "\r"
	for name, tc := range map[string]struct{ keys, want string }{
		"the first container is preselected": {enter, "StopContainer aaa111"},
		"another container":                  {down + enter, "StopContainer bbb222"},
		"all of them":                        {up + enter, "StopContainer aaa111|StopContainer bbb222"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.deps.IsTTY = func() bool { return true }
			h.deps.Stdin = strings.NewReader(tc.keys)
			if err := h.run("dstop"); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(h.svc.CallLog(), "|"); got != tc.want {
				t.Errorf("calls = %v, want %v", got, tc.want)
			}
		})
	}
}
