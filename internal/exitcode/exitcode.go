// Package exitcode maps errors to the process exit codes devutils documents:
// 0 ok, 1 general error, 2 usage error, 130 interrupted.
package exitcode

import (
	"context"
	"errors"
)

// Exit codes returned by Code.
const (
	OK          = 0
	General     = 1
	Usage       = 2
	Interrupted = 130
)

// ErrInterrupted signals that the user cancelled the operation (Ctrl+C).
var ErrInterrupted = errors.New("interrumpido")

// UsageError reports misuse of the CLI (bad flags, ambiguous names...).
// Message is shown to the user as is, so it must be in Spanish.
type UsageError struct {
	Msg string
}

func (e *UsageError) Error() string { return e.Msg }

// Code returns the exit code that corresponds to err. It unwraps err, so
// wrapped usage errors and cancellations are recognised too.
func Code(err error) int {
	var usage *UsageError
	switch {
	case err == nil:
		return OK
	case errors.Is(err, ErrInterrupted), errors.Is(err, context.Canceled):
		return Interrupted
	case errors.As(err, &usage):
		return Usage
	default:
		return General
	}
}
