// Command devutils is a collection of developer utilities; the first one is a
// Docker helper.
package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"runtime"

	"golang.org/x/term"

	"github.com/bmunoz-dev/devutils/internal/cli"
	"github.com/bmunoz-dev/devutils/internal/config"
	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
	"github.com/bmunoz-dev/devutils/internal/markdown"
)

// version is injected at build time: -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	// Ctrl+C cancels the context instead of killing the process abruptly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// A config path error just means "use the defaults".
	configPath, _ := config.DefaultPath()
	// Without a cache folder the Markdown screen just forgets its folders.
	recentPath, _ := markdown.DefaultRecentPath()
	// Without a home folder Docker Desktop's settings cannot be found; the
	// warning about its window is then just skipped.
	home, _ := os.UserHomeDir()

	err := cli.Execute(ctx, cli.Deps{
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Stdin:   os.Stdin,
		Env:     os.Getenv,
		Version: version,
		Program: cli.ProgramName(os.Args[0]),
		// The real engine client, over the official Moby SDK.
		NewService: func(ep docker.Endpoint) (docker.Service, error) { return docker.NewEngine(ep) },
		NewRunner:  docker.NewExecRunner,
		ResolveEP: func() (docker.Endpoint, error) {
			return docker.ResolveEndpoint(os.Getenv, docker.DefaultDockerConfigDir(os.Getenv), runtime.GOOS)
		},
		IsTTY: func() bool {
			return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
		},
		ConfigPath: configPath,
		// Read (never written) before autostarting Docker Desktop, to warn
		// when it is going to open its window.
		DesktopSettings:   docker.DesktopSettingsFiles(runtime.GOOS, home, os.Getenv("APPDATA")),
		OpenBrowser:       openBrowser,
		Home:              home,
		MarkdownStatePath: recentPath,
	})
	stop() // os.Exit skips deferred calls
	os.Exit(exitcode.Code(err))
}

// openBrowser shows target, a file: or http: address, in the default browser.
func openBrowser(target string) error {
	cmd := exec.Command("xdg-open", target)
	if runtime.GOOS == "windows" {
		// `start` belongs to cmd.exe, which would interpret the & of an address.
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	// The browser may outlive us: do not wait, only collect it if it ends.
	go func() { _ = cmd.Wait() }()
	return nil
}
