package cli

import (
	"bytes"
	"context"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
)

// update regenerates the golden files: go test ./internal/cli/ -update
var update = flag.Bool("update", false, "rewrite golden files")

// assertGolden compares got with testdata/<name>.golden (or rewrites it).
func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden (run with -update): %v", err)
	}
	if got != string(want) {
		t.Errorf("output differs from %s\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}

// fakeRunner is a docker.Runner that never starts real processes by itself;
// Command returns whatever commandFn builds.
type fakeRunner struct {
	mu        sync.Mutex
	runs      [][]string
	runDirs   []string // working dir of each Run, parallel to runs
	commands  [][]string
	lookErr   error
	commandFn func(args []string) *exec.Cmd
	runFn     func(args []string, stdout io.Writer) error // optional behavior of Run
}

func (r *fakeRunner) Run(_ context.Context, dir string, args []string, stdout, _ io.Writer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runDirs = append(r.runDirs, dir)
	r.runs = append(r.runs, args)
	if r.runFn != nil {
		return r.runFn(args, stdout)
	}
	return nil
}
func (r *fakeRunner) LookPath() error { return r.lookErr }
func (r *fakeRunner) RunRaw(context.Context, string, ...string) error {
	return nil
}
func (r *fakeRunner) Command(_ context.Context, _ string, args ...string) *exec.Cmd {
	r.mu.Lock()
	r.commands = append(r.commands, args)
	r.mu.Unlock()
	if r.commandFn != nil {
		return r.commandFn(args)
	}
	return exec.Command("true")
}

// harness bundles the buffers, fakes and Deps of one CLI invocation.
type harness struct {
	deps   Deps
	out    *bytes.Buffer
	errBuf *bytes.Buffer
	svc    *dockertest.Fake
	runner *fakeRunner
}

// newHarness builds Deps wired to fakes. The config path points to a file
// that does not exist, so defaults apply and nothing real is read.
func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		out:    &bytes.Buffer{},
		errBuf: &bytes.Buffer{},
		svc: &dockertest.Fake{
			Containers: []docker.Container{
				{ID: "aaa111", Name: "api", Image: "app:1", State: docker.StateRunning, Status: "Up 3 minutes", Project: "shop",
					Ports: []docker.Port{{HostPort: 8080, ContainerPort: 80, Proto: "tcp"}}},
				{ID: "bbb222", Name: "db", Image: "postgres:16", State: docker.StateRunning, Status: "Up 3 minutes", Project: "shop"},
				{ID: "ccc333", Name: "old", Image: "busybox", State: docker.StateExited, Status: "Exited (0) 2 days ago"},
			},
		},
		runner: &fakeRunner{},
	}
	h.deps = Deps{
		Stdout:     h.out,
		Stderr:     h.errBuf,
		Stdin:      strings.NewReader(""),
		Env:        func(string) string { return "" },
		Version:    "test",
		NewService: func(docker.Endpoint) (docker.Service, error) { return h.svc, nil },
		NewRunner:  func(docker.Endpoint) docker.Runner { return h.runner },
		ResolveEP: func() (docker.Endpoint, error) {
			return docker.Endpoint{Host: "unix:///test.sock", ContextName: "desktop-linux", Source: docker.SourceContext, IsDesktop: true}, nil
		},
		IsTTY:             func() bool { return false },
		ConfigPath:        filepath.Join(t.TempDir(), "absent.toml"),
		RegistryPath:      filepath.Join(t.TempDir(), "projects.json"),
		MarkdownStatePath: filepath.Join(t.TempDir(), "markdown.json"),
		GOOS:              "linux",
		EngineTimeout:     2 * time.Second,
		EnginePollEvery:   time.Millisecond,
		RunSettle:         time.Millisecond,
	}
	return h
}

// run executes the CLI with args and returns the error.
func (h *harness) run(args ...string) error {
	return execute(context.Background(), h.deps, args)
}
