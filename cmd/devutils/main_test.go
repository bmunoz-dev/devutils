package main

import (
	"os/exec"
	"reflect"
	"testing"
)

// Ctrl+C in the terminal must not reach the browser: if devutils is what
// started it, the user would lose their tabs.
func TestDetach(t *testing.T) {
	cmd := exec.Command("x")
	detach(cmd)
	if cmd.SysProcAttr == nil || reflect.ValueOf(*cmd.SysProcAttr).IsZero() {
		t.Error("the browser would share the terminal's signals")
	}
}
