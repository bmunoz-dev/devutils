//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// detach gives cmd a session of its own. Otherwise Ctrl+C, or closing the
// terminal, would also end the browser if it was not running before.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
