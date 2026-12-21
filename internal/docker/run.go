package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// RunOptions are the settings of a new container. Ports, Env and Volumes use
// the syntax of `docker run` and are passed on as given.
type RunOptions struct {
	Name    string   // empty: the engine invents one
	Ports   []string // "5433:5432"
	Env     []string // "KEY=value", or "KEY" to copy it from our environment
	Volumes []string // "data:/var/lib/data" or "./folder:/app"
	Remove  bool     // delete the container when it ends
	Command []string // replaces the image's default command
}

// RunArgs builds the docker argv that creates and starts a container of
// image. It is always detached: `docker shell` and `docker logs` get into it.
func RunArgs(image string, opts RunOptions) []string {
	args := []string{"run", "-d"}
	if opts.Name != "" {
		args = append(args, "--name", opts.Name)
	}
	for _, p := range opts.Ports {
		args = append(args, "-p", p)
	}
	for _, e := range opts.Env {
		args = append(args, "-e", e)
	}
	for _, v := range opts.Volumes {
		args = append(args, "-v", v)
	}
	if opts.Remove {
		args = append(args, "--rm")
	}
	args = append(args, image)
	return append(args, opts.Command...)
}

// RunContainer creates and starts a container and returns its ID. A missing
// image is downloaded, with the progress on stderr.
//
// It goes through the docker CLI instead of the SDK because the CLI already
// understands the port and volume syntax, relative paths and registry logins;
// with the SDK all of that would have to be written again here.
//
// The ID can be non-empty along with an error: the container was created but
// could not start (a busy port, for example), and it still exists.
func RunContainer(ctx context.Context, r Runner, image string, opts RunOptions, stderr io.Writer) (string, error) {
	if err := r.LookPath(); err != nil {
		return "", fmt.Errorf("no se puede crear el contenedor: %w", ErrNoDockerCLI)
	}
	var stdout bytes.Buffer // `docker run -d` prints only the ID
	err := r.Run(ctx, "", RunArgs(image, opts), &stdout, stderr)
	id := strings.TrimSpace(stdout.String())
	if ctx.Err() != nil {
		return id, ctx.Err()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		// docker already printed the reason on stderr; just add the code.
		return id, fmt.Errorf("docker run terminó con código %d", exitErr.ExitCode())
	}
	return id, err
}
