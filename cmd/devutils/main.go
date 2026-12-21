// Command devutils is a collection of developer utilities; the first one is a
// Docker helper.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/bmunoz-dev/devutils/internal/cli"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// version is injected at build time: -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	// Ctrl+C cancels the context instead of killing the process abruptly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	err := cli.Execute(ctx, cli.Deps{
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Stdin:   os.Stdin,
		Env:     os.Getenv,
		Version: version,
	})
	stop() // os.Exit skips deferred calls
	os.Exit(exitcode.Code(err))
}
