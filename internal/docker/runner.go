package docker

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// ErrNoDockerCLI means an operation needs the docker CLI and it is not on
// PATH. It says nothing about the operation: callers wrap it once with
// their context ("no se puede abrir la shell: …").
var ErrNoDockerCLI = errors.New("se necesita el comando docker en el PATH")

// Runner executes the docker CLI (and a few other binaries) against the
// resolved Endpoint. It is an interface so tests never spawn real processes.
type Runner interface {
	// Run executes "docker <args...>" with the endpoint's environment.
	Run(ctx context.Context, dir string, args []string, stdout, stderr io.Writer) error
	// LookPath returns nil if the docker CLI is on PATH.
	LookPath() error
	// RunRaw executes another binary (e.g. systemctl) with the same environment.
	RunRaw(ctx context.Context, name string, args ...string) error
	// Command returns a prepared "docker <args...>" with env and dir set but
	// stdio unset, for tea.ExecProcess or other interactive use.
	Command(ctx context.Context, dir string, args ...string) *exec.Cmd
}

// killWaitDelay bounds how long Wait lingers after the context is canceled
// (the process is killed) or the process exits. Without it, a descendant that
// inherits our stdout/stderr pipes (e.g. the Docker Desktop backend launched
// by "docker desktop start --detach") would keep Run blocked until it closes
// them, possibly past the engine start deadline.
const killWaitDelay = 3 * time.Second

// execRunner is the real Runner, backed by os/exec.
type execRunner struct {
	endpoint Endpoint
}

// NewExecRunner returns a Runner that starts real processes. Every process
// inherits our environment plus DOCKER_HOST pinned to ep (see Endpoint.CLIEnv).
func NewExecRunner(ep Endpoint) Runner {
	return execRunner{endpoint: ep}
}

func (r execRunner) Run(ctx context.Context, dir string, args []string, stdout, stderr io.Writer) error {
	cmd := r.Command(ctx, dir, args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

func (r execRunner) LookPath() error {
	_, err := exec.LookPath("docker")
	return err
}

func (r execRunner) RunRaw(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = r.env()
	cmd.WaitDelay = killWaitDelay
	return cmd.Run()
}

func (r execRunner) Command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = r.env()
	cmd.WaitDelay = killWaitDelay
	return cmd
}

func (r execRunner) env() []string {
	return append(os.Environ(), r.endpoint.CLIEnv()...)
}
