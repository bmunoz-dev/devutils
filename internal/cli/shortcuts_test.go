package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// dockerShortcuts is the public contract: shortcut -> `docker` subcommand.
var dockerShortcuts = map[string]string{
	"dps": "ps", "dlog": "logs", "dstart": "start", "dstop": "stop",
	"drestart": "restart", "drm": "rm", "dstat": "stats", "dsh": "shell",
	"dimg": "images", "dup": "up", "drun": "run", "dcomp": "compose", "dclean": "clean", "deng": "engine",
}

func child(t *testing.T, parent *cobra.Command, name string) *cobra.Command {
	t.Helper()
	for _, c := range parent.Commands() {
		if c.Name() == name {
			return c
		}
	}
	t.Fatalf("«%s» has no subcommand %q", parent.CommandPath(), name)
	return nil
}

// describe lists the flags and subcommands of cmd, to compare two commands.
func describe(cmd *cobra.Command) string {
	var b strings.Builder
	cmd.Flags().VisitAll(func(f *pflag.Flag) { b.WriteString("--" + f.Name + " -" + f.Shorthand + "\n") })
	for _, c := range cmd.Commands() {
		b.WriteString(c.Use + "\n" + describe(c))
	}
	return b.String()
}

func TestShortcuts_MatchFullCommands(t *testing.T) {
	root := NewRootCmd(newHarness(t).deps)
	dockerCmd := child(t, root, "docker")
	for short, full := range dockerShortcuts {
		s, f := child(t, root, short), child(t, dockerCmd, full)
		if got, want := describe(s), describe(f); got != want {
			t.Errorf("%s differs from docker %s:\n%s\nwant:\n%s", short, full, got, want)
		}
		if got, want := strings.TrimPrefix(s.Use, short), strings.TrimPrefix(f.Use, full); got != want {
			t.Errorf("%s: usage arguments %q, want %q", short, got, want)
		}
	}
	// A new docker subcommand must get its shortcut too.
	if got, want := len(dockerCmd.Commands()), len(dockerShortcuts); got != want {
		t.Errorf("docker has %d subcommands but there are %d shortcuts", got, want)
	}
}

func TestShortcuts_SameOutput(t *testing.T) {
	for _, tc := range []struct{ short, full []string }{
		{[]string{"dps", "-a"}, []string{"docker", "ps", "-a"}},
		{[]string{"dimg", "--json"}, []string{"docker", "images", "--json"}},
		{[]string{"deng", "status"}, []string{"docker", "engine", "status"}},
		{[]string{"dstatus"}, []string{"docker", "engine", "status"}},
		{[]string{"dstatus", "--json"}, []string{"docker", "engine", "status", "--json"}},
		{[]string{"dcomp", "ls", "--json"}, []string{"docker", "compose", "ls", "--json"}},
	} {
		a, b := newHarness(t), newHarness(t)
		if err := a.run(tc.short...); err != nil {
			t.Fatalf("%v: %v", tc.short, err)
		}
		if err := b.run(tc.full...); err != nil {
			t.Fatalf("%v: %v", tc.full, err)
		}
		if a.out.Len() == 0 || a.out.String() != b.out.String() {
			t.Errorf("%v = %q\n%v = %q", tc.short, a.out, tc.full, b.out)
		}
	}
}

// Shortcuts must keep the safety net: no terminal and no --yes means exit 2.
func TestShortcuts_RmStillAsks(t *testing.T) {
	h := newHarness(t)
	if err := h.run("drm", "old"); exitcode.Code(err) != 2 {
		t.Errorf("Code = %d, want 2 (err: %v)", exitcode.Code(err), err)
	}
}

func TestShortcuts_HelpHasOwnSection(t *testing.T) {
	h := newHarness(t)
	if err := h.run("--help"); err != nil {
		t.Fatal(err)
	}
	main, shortcuts, ok := strings.Cut(h.out.String(), "Atajos de Docker:")
	if !ok || strings.Contains(main, "dps") || !strings.Contains(shortcuts, "[docker ps]") {
		t.Errorf("help:\n%s", h.out)
	}
}

// Help and errors use the name the user typed, so they can be copied as is.
func TestProgram_NameInUsage(t *testing.T) {
	h := newHarness(t)
	h.deps.Program = "dvu"
	if err := h.run("dlog"); err == nil || !strings.Contains(err.Error(), "«dvu dlog»") {
		t.Errorf("err = %v", err)
	}
}

func TestProgramName(t *testing.T) {
	for in, want := range map[string]string{
		"dvu": "dvu", "/home/u/.local/bin/dvu": "dvu", "DVU.EXE": "dvu", "dvu.exe": "dvu",
		"devutils": "devutils", "./devutils": "devutils", "devutils-old": "devutils", "": "devutils",
	} {
		if got := ProgramName(in); got != want {
			t.Errorf("ProgramName(%q) = %q, want %q", in, got, want)
		}
	}
}
