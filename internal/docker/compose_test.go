package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// composeRunner is a Runner that records the working dir and args of Run.
type composeRunner struct {
	dir     string
	args    []string
	lookErr error
	runErr  error // returned by Run
	called  bool
}

func (f *composeRunner) Run(_ context.Context, dir string, args []string, _, _ io.Writer) error {
	f.called, f.dir, f.args = true, dir, args
	return f.runErr
}
func (f *composeRunner) LookPath() error                                 { return f.lookErr }
func (f *composeRunner) RunRaw(context.Context, string, ...string) error { return nil }
func (f *composeRunner) Command(ctx context.Context, _ string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "docker", args...)
}

var odoo = Project{
	Name: "odoo", WorkingDir: "/a",
	ConfigFiles: []string{"/a/docker-compose.yml", "/a/docker-compose.override.yml"},
}

func TestComposeArgs_UpWithOverride(t *testing.T) {
	got := ComposeArgs(odoo, ActionUp, ComposeOpts{Build: true})
	want := []string{"compose", "-p", "odoo", "-f", "/a/docker-compose.yml", "-f", "/a/docker-compose.override.yml", "up", "-d", "--build"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestComposeArgs_Variants(t *testing.T) {
	bare := Project{Name: "p"}
	tests := []struct {
		name   string
		action ComposeAction
		opts   ComposeOpts
		want   []string
	}{
		{"up without build", ActionUp, ComposeOpts{}, []string{"compose", "-p", "p", "up", "-d"}},
		{"down", ActionDown, ComposeOpts{}, []string{"compose", "-p", "p", "down"}},
		{"restart", ActionRestart, ComposeOpts{}, []string{"compose", "-p", "p", "restart"}},
		{"build", ActionBuild, ComposeOpts{}, []string{"compose", "-p", "p", "build"}},
		{"logs", ActionLogs, ComposeOpts{}, []string{"compose", "-p", "p", "logs"}},
		{"logs follow", ActionLogs, ComposeOpts{Follow: true}, []string{"compose", "-p", "p", "logs", "-f"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ComposeArgs(bare, tt.action, tt.opts); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestComposeRun_UsesWorkingDir(t *testing.T) {
	r := &composeRunner{}
	c := Compose{Runner: r}
	if err := c.Run(context.Background(), odoo, ActionDown, ComposeOpts{}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if r.dir != odoo.WorkingDir {
		t.Errorf("dir = %q, want %q", r.dir, odoo.WorkingDir)
	}
	if r.args[0] != "compose" || r.args[len(r.args)-1] != "down" {
		t.Errorf("args = %v", r.args)
	}
}

func TestComposeRun_NoDockerCLI(t *testing.T) {
	r := &composeRunner{lookErr: errors.New("not found")}
	err := Compose{Runner: r}.Run(context.Background(), odoo, ActionUp, ComposeOpts{}, &bytes.Buffer{}, &bytes.Buffer{})
	if !errors.Is(err, ErrNoDockerCLI) || err.Error() != "no se puede ejecutar Compose: se necesita el comando docker en el PATH" {
		t.Fatalf("err = %v, want ErrNoDockerCLI with context", err)
	}
	if r.called {
		t.Error("Run must not be called when the CLI is missing")
	}
}

// exitError returns a real *exec.ExitError with the given code by running a
// tiny shell; os/exec gives no other way to build one.
func exitError(t *testing.T, code int) error {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("sh exit %d: err = %v, want *exec.ExitError", code, err)
	}
	return err
}

func TestComposeRun_ExitCodeInSpanish(t *testing.T) {
	r := &composeRunner{runErr: exitError(t, 3)}
	err := Compose{Runner: r}.Run(context.Background(), odoo, ActionBuild, ComposeOpts{}, io.Discard, io.Discard)
	if err == nil || err.Error() != "docker compose build terminó con código 3" {
		t.Errorf("err = %v", err)
	}
}

// Ctrl+C cancels the context: whatever the process returned (killed, or 0
// because Compose handled SIGINT itself), Run reports the cancellation so
// the CLI exits with 130.
func TestComposeRun_CanceledWins(t *testing.T) {
	for _, runErr := range []error{nil, errors.New("signal: killed")} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r := &composeRunner{runErr: runErr}
		err := Compose{Runner: r}.Run(ctx, odoo, ActionLogs, ComposeOpts{Follow: true}, io.Discard, io.Discard)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("runErr %v: err = %v, want context.Canceled", runErr, err)
		}
	}
}

func TestComposeRemember_MergesAndDedupes(t *testing.T) {
	reg := Registry{Path: filepath.Join(t.TempDir(), "projects.json")}
	c := Compose{Registry: reg}

	if err := c.Remember([]Project{
		{Name: "odoo", WorkingDir: "/old"},
		{Name: "keep", WorkingDir: "/k"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.Remember([]Project{
		{Name: "odoo", WorkingDir: "/new", ConfigFiles: []string{"/new/compose.yaml"}},
		{Name: "nodir"}, // empty WorkingDir is skipped
	}); err != nil {
		t.Fatal(err)
	}
	got, err := reg.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v, want 2 projects", got)
	}
	if p := findProject(t, got, "odoo"); p.WorkingDir != "/new" || len(p.ConfigFiles) != 1 {
		t.Errorf("odoo = %+v, want updated dir and files", p)
	}
	findProject(t, got, "keep")
}
