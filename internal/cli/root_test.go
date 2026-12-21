package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

func testDeps() (Deps, *bytes.Buffer, *bytes.Buffer) {
	var out, errBuf bytes.Buffer
	return Deps{
		Stdout:  &out,
		Stderr:  &errBuf,
		Stdin:   strings.NewReader(""),
		Env:     func(string) string { return "" },
		Version: "1.2.3",
	}, &out, &errBuf
}

func TestRoot_Version(t *testing.T) {
	deps, out, _ := testDeps()
	root := NewRootCmd(deps)
	root.SetArgs([]string{"version"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "devutils 1.2.3\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestRoot_UnknownFlagIsUsageError(t *testing.T) {
	deps, _, _ := testDeps()
	root := NewRootCmd(deps)
	root.SetArgs([]string{"--nope"})
	err := root.Execute()
	if err == nil {
		t.Fatal("expected error")
	}
	if got := exitcode.Code(err); got != 2 {
		t.Errorf("Code = %d, want 2 (err: %v)", got, err)
	}
}

func TestExecute_PrintsErrorToStderr(t *testing.T) {
	deps, out, errBuf := testDeps()
	// Execute reads os.Args, so exercise the printing through a helper path:
	// an unknown flag must produce "Error: ..." on stderr and nothing on stdout.
	err := execute(context.Background(), deps, []string{"--nope"})
	if exitcode.Code(err) != 2 {
		t.Fatalf("Code = %d", exitcode.Code(err))
	}
	if !strings.HasPrefix(errBuf.String(), "Error: ") {
		t.Errorf("stderr = %q, want Error: prefix", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
}

func TestRoot_UsageErrorsExit2(t *testing.T) {
	for _, args := range [][]string{{"completion", "tcsh"}, {"completion"}, {"foo"}, {"version", "extra"}, {"help", "foo"}} {
		deps, _, errBuf := testDeps()
		err := execute(context.Background(), deps, args)
		if got := exitcode.Code(err); got != 2 {
			t.Errorf("%v: Code = %d, want 2 (err: %v)", args, got, err)
		}
		if strings.Contains(errBuf.String(), "unknown") || strings.Contains(errBuf.String(), "invalid") {
			t.Errorf("%v: English message: %q", args, errBuf.String())
		}
	}
}

func TestRoot_UnknownFlagMessageIsSpanish(t *testing.T) {
	deps, _, errBuf := testDeps()
	_ = execute(context.Background(), deps, []string{"--nope"})
	if got, want := errBuf.String(), "Error: opción desconocida: --nope\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestRoot_HelpIsSpanish(t *testing.T) {
	deps, out, _ := testDeps()
	if err := execute(context.Background(), deps, []string{"--help"}); err != nil {
		t.Fatal(err)
	}
	help := out.String()
	for _, want := range []string{"Uso:", "Comandos disponibles:", "Opciones:", "muestra la ayuda"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
	for _, bad := range []string{"Usage:", "Available Commands:", "Flags:", "help for", "Help about"} {
		if strings.Contains(help, bad) {
			t.Errorf("help contains English %q:\n%s", bad, help)
		}
	}
}

// The custom help command needs a Spanish -h too: Cobra would add "help for help".
func TestRoot_HelpCommandHelpIsSpanish(t *testing.T) {
	for _, args := range [][]string{{"help", "--help"}, {"help", "help"}} {
		deps, out, _ := testDeps()
		if err := execute(context.Background(), deps, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		help := out.String()
		if strings.Contains(help, "help for") || !strings.Contains(help, "muestra la ayuda") {
			t.Errorf("%v:\n%s", args, help)
		}
	}
}

// --verbose is kept for the future (ruling R17); its help must not promise
// output it does not give yet.
func TestRoot_VerboseSaysReserved(t *testing.T) {
	deps, out, _ := testDeps()
	if err := execute(context.Background(), deps, []string{"--help"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "reservado; aún no cambia la salida") {
		t.Errorf("help:\n%s", out)
	}
}
