package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
)

// ComposeAction is an operation on a Compose project.
type ComposeAction string

// Supported Compose actions.
const (
	ActionUp      ComposeAction = "up"
	ActionDown    ComposeAction = "down"
	ActionRestart ComposeAction = "restart"
	ActionBuild   ComposeAction = "build"
	ActionLogs    ComposeAction = "logs"
)

// ComposeOpts tunes ComposeArgs. `up` is always detached (`up -d`); following
// logs is a separate step.
type ComposeOpts struct {
	Build  bool // up: add --build
	Follow bool // logs: add -f
}

// ComposeArgs builds the docker argv for an action:
//
//	compose -p <name> [-f <file>]... <action> [flags]
//
// Without ConfigFiles no -f is passed and Compose uses the working dir's
// default files.
func ComposeArgs(p Project, action ComposeAction, opts ComposeOpts) []string {
	args := []string{"compose", "-p", p.Name}
	for _, f := range p.ConfigFiles {
		args = append(args, "-f", f)
	}
	args = append(args, string(action))
	switch action {
	case ActionUp:
		args = append(args, "-d")
		if opts.Build {
			args = append(args, "--build")
		}
	case ActionLogs:
		if opts.Follow {
			args = append(args, "-f")
		}
	}
	return args
}

// Compose runs Compose actions through the docker CLI and remembers projects.
type Compose struct {
	Runner   Runner
	Registry Registry
}

// Run executes the action in the project's working directory. It returns
// ErrNoDockerCLI if the docker CLI is not installed, ctx.Err() if ctx was
// canceled while Compose ran (Ctrl+C), and a Spanish "terminó con código N"
// error if Compose itself failed.
func (c Compose) Run(ctx context.Context, p Project, action ComposeAction, opts ComposeOpts, stdout, stderr io.Writer) error {
	if err := c.Runner.LookPath(); err != nil {
		return fmt.Errorf("no se puede ejecutar Compose: %w", ErrNoDockerCLI)
	}
	err := c.Runner.Run(ctx, p.WorkingDir, ComposeArgs(p, action, opts), stdout, stderr)
	// The cancellation is checked first: when Ctrl+C stops `logs -f`, the
	// process ends with "signal: killed" (or even 0, if Compose caught the
	// signal itself), and that is an interruption, not a failure or success.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		// Compose already printed the reason on stderr; just add the code.
		return fmt.Errorf("docker compose %s terminó con código %d", action, exitErr.ExitCode())
	}
	return err
}

// Remember merges ps into the registry: projects are deduplicated by name and
// the newer value wins. Projects without a working dir cannot be found again,
// so they are skipped.
func (c Compose) Remember(ps []Project) error {
	known, err := c.Registry.Load()
	if err != nil {
		return err
	}
	index := map[string]int{}
	for i, p := range known {
		index[p.Name] = i
	}
	for _, p := range ps {
		if p.WorkingDir == "" {
			continue
		}
		if i, ok := index[p.Name]; ok {
			known[i] = p
			continue
		}
		index[p.Name] = len(known)
		known = append(known, p)
	}
	return c.Registry.Save(known)
}
