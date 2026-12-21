// Package output centralises everything devutils writes to the terminal:
// data goes to stdout, messages and errors go to stderr, so that
// `devutils ... --json | jq` stays valid.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"
)

// Mode selects how results are rendered.
type Mode int

const (
	// ModeHuman renders tables and text for people.
	ModeHuman Mode = iota
	// ModeJSON renders machine-readable JSON.
	ModeJSON
)

// Printer writes results to stdout and messages to stderr.
type Printer struct {
	stdout, stderr io.Writer
	mode           Mode
	env            func(string) string
}

// New creates a Printer that reads the process environment.
func New(stdout, stderr io.Writer, json bool) *Printer {
	return NewWithEnv(stdout, stderr, json, os.Getenv)
}

// NewWithEnv is like New but with an injectable environment lookup (for tests).
func NewWithEnv(stdout, stderr io.Writer, json bool, env func(string) string) *Printer {
	mode := ModeHuman
	if json {
		mode = ModeJSON
	}
	return &Printer{stdout: stdout, stderr: stderr, mode: mode, env: env}
}

// Mode returns the active output mode.
func (p *Printer) Mode() Mode { return p.mode }

// Out returns the stdout writer.
func (p *Printer) Out() io.Writer { return p.stdout }

// ErrOut returns the stderr writer, for messages longer than one line.
func (p *Printer) ErrOut() io.Writer { return p.stderr }

// IsTTY reports whether stdout is an interactive terminal.
func (p *Printer) IsTTY() bool {
	f, ok := p.stdout.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// ColorEnabled applies the colour rules: NO_COLOR and TERM=dumb disable,
// FORCE_COLOR forces, otherwise colour is used only on a TTY.
func (p *Printer) ColorEnabled() bool {
	switch {
	case p.env("NO_COLOR") != "", p.env("TERM") == "dumb":
		return false
	case p.env("FORCE_COLOR") != "":
		return true
	default:
		return p.IsTTY()
	}
}

// JSON writes v as a single compact line to stdout.
func (p *Printer) JSON(v any) error {
	return json.NewEncoder(p.stdout).Encode(v)
}

// Infof writes an informational message to stderr.
func (p *Printer) Infof(format string, a ...any) {
	fmt.Fprintf(p.stderr, format, a...)
}

// Errorf writes an error message to stderr.
func (p *Printer) Errorf(format string, a ...any) {
	fmt.Fprintf(p.stderr, format, a...)
}

// Table writes an aligned table to stdout.
func (p *Printer) Table(headers []string, rows [][]string) {
	tw := tabwriter.NewWriter(p.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(headers, "\t"))
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}
