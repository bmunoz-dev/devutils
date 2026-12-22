package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Default timings for starting the engine.
const (
	defaultStartTimeout = 90 * time.Second
	defaultPollEvery    = time.Second
	// pingTimeout bounds a single Ping so a hanging socket cannot stall the wait.
	pingTimeout = 3 * time.Second
)

var (
	// ErrEngineDown means the Docker engine does not answer.
	ErrEngineDown = errors.New("Docker no está corriendo")
	// ErrNeedsManualStart means devutils cannot start or stop the engine by
	// itself; the error message (see needsManual) says what to do instead.
	ErrNeedsManualStart = errors.New("devutils no puede gestionar Docker")
	// ErrEnginePermission means the engine's socket exists but the user may
	// not open it. It is not a stopped engine, so devutils never tries to
	// start one; the message says how to get the permission.
	ErrEnginePermission = errors.New("sin permiso para usar Docker")
)

// EngineStatus is the state reported by EngineController.Status.
type EngineStatus string

// Possible engine states; they are also the "status" values of
// `engine status --json`.
const (
	EngineRunning  EngineStatus = "running"
	EngineStopped  EngineStatus = "stopped"
	EngineNoAccess EngineStatus = "no_access" // the socket exists but the user may not open it
)

// EngineController starts, stops and checks the Docker engine, autostarting
// Docker Desktop when needed.
type EngineController struct {
	Endpoint  Endpoint
	Runner    Runner
	Pinger    interface{ Ping(context.Context) error }
	GOOS      string           // runtime.GOOS; injected for tests
	Timeout   time.Duration    // total time to start and wait; 0 means 90s
	PollEvery time.Duration    // interval between pings while waiting; 0 means 1s
	Progress  func(msg string) // optional; CLI writes to stderr, TUI shows it in the spinner
	// Warn receives a warning that should stay visible (the TUI keeps it
	// under the spinner while progress messages change). Optional: when nil,
	// warnings go to Progress.
	Warn func(msg string)
	// DesktopSettings are Docker Desktop's settings files (see
	// DesktopSettingsFiles), read before starting it to warn when it will
	// open its window. Empty means "do not check".
	DesktopSettings []string
}

func (c *EngineController) progress(msg string) {
	if c.Progress != nil {
		c.Progress(msg)
	}
}

func (c *EngineController) warn(msg string) {
	if c.Warn != nil {
		c.Warn(msg)
		return
	}
	c.progress(msg)
}

func (c *EngineController) timeout() time.Duration {
	if c.Timeout <= 0 {
		return defaultStartTimeout
	}
	return c.Timeout
}

func (c *EngineController) pollEvery() time.Duration {
	if c.PollEvery <= 0 {
		return defaultPollEvery
	}
	return c.PollEvery
}

// ping runs one Ping with its own short deadline.
func (c *EngineController) ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	return c.Pinger.Ping(ctx)
}

// Status reports "running" when the engine answers a ping, "no_access" when
// its socket may not be opened (see ErrEnginePermission) and "stopped"
// otherwise. We do not try to tell "stopped" from "unreachable for another
// reason": for the user both mean "devutils cannot use Docker right now".
func (c *EngineController) Status(ctx context.Context) EngineStatus {
	err := c.ping(ctx)
	switch {
	case err == nil:
		return EngineRunning
	case errors.Is(err, ErrEnginePermission):
		return EngineNoAccess
	}
	return EngineStopped
}

// desktopManaged reports whether `docker desktop start/stop` is the way to
// control this engine. On Windows the endpoint may be one of Docker Desktop's
// pipes without a Desktop context (no context at all, or DOCKER_HOST). Any
// other engine, e.g. docker-ce inside WSL2, is not ours to start or stop:
// doing it through Docker Desktop would act on a different engine.
func (c *EngineController) desktopManaged() bool {
	return c.Endpoint.IsDesktop || (c.GOOS == "windows" && isDesktopPipe(c.Endpoint.Host))
}

// isDesktopPipe reports whether host is a named pipe Docker Desktop serves:
// the standard docker_engine or its own dockerDesktop* ones. Another engine
// could also listen on docker_engine and the address alone cannot tell them
// apart; Docker Desktop is by far the usual owner.
func isDesktopPipe(host string) bool {
	// Windows ignores case in pipe names and accepts both kinds of slash.
	host = strings.ToLower(strings.ReplaceAll(host, `\`, "/"))
	pipe, ok := strings.CutPrefix(host, "npipe:////./pipe/")
	return ok && (pipe == "docker_engine" || strings.HasPrefix(pipe, "dockerdesktop"))
}

// manualHint is the Spanish instruction for starting or stopping the engine
// by hand. action is "start" or "stop".
func (c *EngineController) manualHint(action string) string {
	if c.GOOS == "windows" {
		if !c.desktopManaged() {
			verb := "inicia"
			if action == "stop" {
				verb = "detén"
			}
			return verb + " por tu cuenta el motor de «" + c.Endpoint.Host + "»"
		}
		if action == "stop" {
			return "cierra Docker Desktop"
		}
		return "inicia Docker Desktop"
	}
	return "ejecuta «sudo systemctl " + action + " docker»"
}

// needsManual builds the ErrNeedsManualStart error for action ("start" or
// "stop"): what devutils cannot do, the hint, and the detail of what failed
// (if anything was tried). Start is only reached with the engine down, so
// its message says so first.
func (c *EngineController) needsManual(action, detail string) error {
	msg := "devutils no puede detener Docker: " + c.manualHint(action)
	if action == "start" {
		msg = "Docker no está corriendo y devutils no puede iniciarlo: " + c.manualHint(action)
	}
	if detail != "" {
		msg += " (" + detail + ")"
	}
	return wrapMsg{ErrNeedsManualStart, msg}
}

// wrapMsg is an error with a custom message that still matches a sentinel
// through errors.Is.
type wrapMsg struct {
	sentinel error
	msg      string
}

func (e wrapMsg) Error() string { return e.msg }
func (e wrapMsg) Unwrap() error { return e.sentinel }

// EnsureRunning returns nil once the engine answers. If it is down and
// autostart is true it tries Start; otherwise it fails with ErrEngineDown and
// the command to start it.
func (c *EngineController) EnsureRunning(ctx context.Context, autostart bool) error {
	err := c.ping(ctx)
	if err == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if errors.Is(err, ErrEnginePermission) {
		return err // the engine may well be running; starting it would not help
	}
	if !autostart {
		return wrapMsg{ErrEngineDown, ErrEngineDown.Error() + ". Inícialo con: devutils docker engine start"}
	}
	return c.Start(ctx)
}

// Start launches Docker Desktop and waits until the engine answers, at most
// Timeout. It never runs sudo.
func (c *EngineController) Start(ctx context.Context) error {
	if !c.desktopManaged() {
		return c.needsManual("start", "")
	}

	// One deadline for launching plus waiting.
	total := c.timeout()
	ctx, cancel := context.WithTimeout(ctx, total)
	defer cancel()

	if DashboardOpensOnStart(c.DesktopSettings) {
		c.warn(DashboardHint)
	}
	c.progress("Iniciando Docker Desktop…")
	if err := c.launchDesktop(ctx); err != nil {
		return err
	}
	return c.waitUntilUp(ctx, total)
}

// launchDesktop runs `docker desktop start --detach`, falling back to the
// systemd user unit on Linux.
func (c *EngineController) launchDesktop(ctx context.Context) error {
	var detail string
	if err := c.Runner.LookPath(); err != nil {
		if c.GOOS != "linux" {
			return fmt.Errorf("no se puede iniciar Docker Desktop: %w", ErrNoDockerCLI)
		}
		detail = "no se encontró el CLI de Docker"
	} else {
		var out bytes.Buffer
		err := c.Runner.Run(ctx, "", []string{"desktop", "start", "--detach"}, &out, &out)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return c.ctxError(ctx)
		}
		detail = fmt.Sprintf("docker desktop start falló: %v", err)
		if excerpt := excerpt(out.String()); excerpt != "" {
			detail += ": " + excerpt
		}
	}

	if c.GOOS != "linux" {
		return c.needsManual("start", detail)
	}
	if err := c.Runner.RunRaw(ctx, "systemctl", "--user", "start", "docker-desktop"); err != nil {
		if ctx.Err() != nil {
			return c.ctxError(ctx)
		}
		return c.needsManual("start", detail+"; systemctl --user start docker-desktop falló: "+err.Error())
	}
	return nil
}

// waitUntilUp polls Ping until it succeeds, ctx is canceled, or the deadline
// passes.
func (c *EngineController) waitUntilUp(ctx context.Context, total time.Duration) error {
	begin := time.Now()
	tick := time.NewTicker(c.pollEvery())
	defer tick.Stop()
	for {
		if c.ping(ctx) == nil {
			c.progress("Docker listo")
			return nil
		}
		if ctx.Err() != nil {
			return c.ctxError(ctx)
		}
		c.progress(fmt.Sprintf("Esperando al motor de Docker… (%ds)", int(time.Since(begin).Seconds())))
		select {
		case <-ctx.Done():
			return c.ctxError(ctx)
		case <-tick.C:
		}
	}
}

// ctxError turns a finished start context into the right error: the caller's
// cancellation passes through (so Ctrl+C maps to exit 130); our own deadline
// becomes ErrEngineDown. The deadline error is recognised by DeadlineExceeded.
func (c *EngineController) ctxError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return wrapMsg{ErrEngineDown, fmt.Sprintf(
			"%v: no respondió tras esperar %d s", ErrEngineDown, int(c.timeout().Seconds()))}
	}
	return ctx.Err()
}

// Stop shuts Docker Desktop down. Any other engine must be stopped by the user.
func (c *EngineController) Stop(ctx context.Context) error {
	if !c.desktopManaged() {
		return c.needsManual("stop", "")
	}
	if err := c.Runner.LookPath(); err != nil {
		return errors.New("se necesita el CLI de Docker (docker) en el PATH para detener Docker Desktop")
	}
	var out bytes.Buffer
	if err := c.Runner.Run(ctx, "", []string{"desktop", "stop"}, &out, &out); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := fmt.Sprintf("no se pudo detener Docker Desktop: %v", err)
		if e := excerpt(out.String()); e != "" {
			msg += ": " + e
		}
		return errors.New(msg)
	}
	return nil
}

// excerpt trims command output to something that fits in an error message.
func excerpt(s string) string {
	s = strings.TrimSpace(s)
	const max = 300
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}
