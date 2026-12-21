package docker

import (
	"reflect"
	"testing"
)

func TestShellExecArgs(t *testing.T) {
	if got, want := ShellExecArgs("abc", "zsh"), []string{"exec", "-it", "abc", "zsh"}; !reflect.DeepEqual(got, want) {
		t.Errorf("configured shell: got %v, want %v", got, want)
	}
	want := []string{"exec", "-it", "abc", "sh", "-c",
		"if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi"}
	if got := ShellExecArgs("abc", ""); !reflect.DeepEqual(got, want) {
		t.Errorf("auto shell: got %v, want %v", got, want)
	}
}
