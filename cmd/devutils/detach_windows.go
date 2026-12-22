package main

import (
	"os/exec"
	"syscall"
)

// detach takes cmd out of the group of processes that receives Ctrl+C.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
