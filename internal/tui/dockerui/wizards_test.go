package dockerui

// The wizards embed huh forms. These tests drive them the way a user does:
// key presses go to the panel, which forwards them to the open *huh.Form,
// and drain feeds huh's own follow-up messages (next field, next group) back
// through Panel.Update, so a form completes exactly as in the real program.
// Assertions look at the values the form is bound to (cleanupWizard fields),
// at the rendered view and at the calls recorded by the fake engine.

import (
	"fmt"
	"image/color"
	"io"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// openWizard opens the cleanup wizard on a loaded cleanup tab.
func openWizard(t *testing.T, fake *dockertest.Fake) *Panel {
	t.Helper()
	p := cleanupPanel(t, fake)
	press(t, p, "enter")
	if p.wizard == nil || p.form == nil {
		t.Fatalf("enter on the cleanup tab should open the wizard:\n%s", view(p))
	}
	return p
}

// engineCalls returns the mutating calls of the fake (prunes and removals).
func engineCalls(f *dockertest.Fake) []string { return f.CallLog() }

func TestCleanupWizard_DefaultSelectionSafe(t *testing.T) {
	fake := cleanupFixture()
	p := openWizard(t, fake)

	safe := []docker.CleanCategory{docker.CleanContainers, docker.CleanDanglingImages, docker.CleanNetworks, docker.CleanBuildCache}
	if !reflect.DeepEqual(p.wizard.categories, safe) {
		t.Errorf("initial categories = %v, want the safe set %v", p.wizard.categories, safe)
	}
	out := view(p)
	for _, s := range []string{"Imágenes sin uso", "Volúmenes anónimos"} {
		if !strings.Contains(out, s) {
			t.Errorf("the wizard should offer %q:\n%s", s, out)
		}
	}

	press(t, p, "enter") // accept the categories: the named-volume step follows
	if p.wizard.step != stepVolumes || !strings.Contains(view(p), "pgdata (") {
		t.Fatalf("second step should list the free named volumes with size:\n%s", view(p))
	}
	if strings.Contains(view(p), "busy") {
		t.Errorf("a volume in use must not be offered:\n%s", view(p))
	}
	if len(p.wizard.volumes) != 0 {
		t.Errorf("no named volume may be preselected, got %v", p.wizard.volumes)
	}

	press(t, p, "enter") // no volume picked: the summary opens
	if p.modal == nil || !strings.Contains(view(p), "Se borrará") || !strings.Contains(view(p), "Total ~") {
		t.Fatalf("the summary confirmation should open:\n%s", view(p))
	}
	if strings.Contains(view(p), "pgdata") {
		t.Errorf("pgdata was not picked and must not be in the summary:\n%s", view(p))
	}
	if calls := engineCalls(fake); len(calls) != 0 {
		t.Fatalf("nothing may run before confirming, got %v", calls)
	}
	press(t, p, "y")
	want := []string{"PruneContainers", "PruneImages all=false", "PruneNetworks", "PruneBuildCache"}
	if got := engineCalls(fake); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
	if !strings.Contains(view(p), "✓ Liberados") {
		t.Errorf("status should report the space freed:\n%s", view(p))
	}
}

func TestCleanupWizard_NamedVolumeNeedsSecondConfirm(t *testing.T) {
	fake := cleanupFixture()
	p := openWizard(t, fake)
	press(t, p, "enter") // categories as they are
	press(t, p, "x")     // pick pgdata (the only free named volume)
	if !reflect.DeepEqual(p.wizard.volumes, []string{"pgdata"}) {
		t.Fatalf("x should pick pgdata, got %v", p.wizard.volumes)
	}
	press(t, p, "enter")
	if !strings.Contains(view(p), "pgdata") {
		t.Fatalf("the summary should list pgdata:\n%s", view(p))
	}

	press(t, p, "y") // general confirmation
	if p.modal == nil || !strings.Contains(view(p), "volúmenes con nombre") || !strings.Contains(view(p), "pgdata") {
		t.Fatalf("a second confirmation listing pgdata should open:\n%s", view(p))
	}
	if calls := engineCalls(fake); len(calls) != 0 {
		t.Fatalf("nothing may run before the second confirmation, got %v", calls)
	}
	press(t, p, "y")
	if !contains(engineCalls(fake), "RemoveVolume pgdata") {
		t.Errorf("pgdata should be removed after both confirmations, calls = %v", engineCalls(fake))
	}

	// Saying no to the second question cancels everything.
	fake2 := cleanupFixture()
	p2 := openWizard(t, fake2)
	press(t, p2, "enter")
	press(t, p2, "x")
	press(t, p2, "enter")
	press(t, p2, "y")
	press(t, p2, "n")
	if calls := engineCalls(fake2); len(calls) != 0 {
		t.Errorf("declining the volumes must not clean anything, got %v", calls)
	}
	if !strings.Contains(view(p2), "Limpieza cancelada") {
		t.Errorf("status should say the cleanup was cancelled:\n%s", view(p2))
	}
}

func TestCleanupWizard_EscCancels(t *testing.T) {
	for _, steps := range [][]string{{}, {"enter"}, {"enter", "enter"}} {
		fake := cleanupFixture()
		p := openWizard(t, fake)
		for _, k := range steps {
			press(t, p, k)
		}
		press(t, p, "esc")
		if p.form != nil || p.modal != nil || p.wizard != nil {
			t.Errorf("after %v, esc should close the wizard:\n%s", steps, view(p))
		}
		if !strings.Contains(view(p), "Limpieza cancelada") {
			t.Errorf("after %v, status should say the cleanup was cancelled:\n%s", steps, view(p))
		}
		if calls := engineCalls(fake); len(calls) != 0 {
			t.Errorf("after %v, nothing may run, got %v", steps, calls)
		}
	}
}

func TestCleanupWizard_ExtraCategories(t *testing.T) {
	fake := cleanupFixture()
	p := openWizard(t, fake)
	// Options: containers, dangling, unused images, networks, build cache,
	// anonymous volumes. Pick "unused images" (3rd) and "anonymous" (6th).
	press(t, p, "down")
	press(t, p, "down")
	press(t, p, "x")
	press(t, p, "down")
	press(t, p, "down")
	press(t, p, "down")
	press(t, p, "x")
	press(t, p, "enter")
	press(t, p, "enter")
	if !strings.Contains(view(p), "alpine:3") || !strings.Contains(view(p), "Volúmenes anónimos") {
		t.Fatalf("summary should include the unused image and the anonymous volume:\n%s", view(p))
	}
	press(t, p, "y")
	got := engineCalls(fake)
	for _, c := range []string{"PruneImages all=true", "RemoveVolume " + anonVolume} {
		if !contains(got, c) {
			t.Errorf("calls %v should include %q", got, c)
		}
	}
	if contains(got, "RemoveVolume pgdata") {
		t.Errorf("pgdata was not picked: %v", got)
	}
}

// ---- compose ----

// composeFixture has a running project (nexus_soft, from the containers)
// and a project that is down (legacy, only in the registry).
func composePanel(t *testing.T, runner *stubRunner) (*Panel, *dockertest.Fake) {
	t.Helper()
	fake := fixture()
	for i := range fake.Containers {
		if fake.Containers[i].Project == "nexus_soft" {
			fake.Containers[i].Labels = map[string]string{
				"com.docker.compose.project.working_dir": "/src/nexus_soft",
			}
		}
	}
	reg := docker.Registry{Path: filepath.Join(t.TempDir(), "projects.json")}
	p := NewPanel(Deps{
		Svc:      fake,
		Runner:   runner,
		Compose:  docker.Compose{Runner: runner, Registry: reg},
		Registry: []docker.Project{{Name: "legacy", WorkingDir: "/src/legacy"}},
		Refresh:  time.Millisecond,
		Theme:    tui.NewTheme("default", false),
	})
	t.Cleanup(p.Close)
	drain(t, p, p.Init())
	return p, fake
}

// selectProject moves the cursor to the header of project name.
func selectProject(t *testing.T, p *Panel, name string) {
	t.Helper()
	for i, r := range p.rows {
		if r.kind == rowGroup && r.group == name {
			p.cursor = i
			return
		}
	}
	t.Fatalf("project %q not in the tree", name)
}

func TestComposeDownProject_ShownAndOnlyUp(t *testing.T) {
	runner := &stubRunner{}
	p, _ := composePanel(t, runner)
	selectProject(t, p, "legacy")

	if l := lineWith(p, "legacy"); !strings.Contains(l, "(bajado)") {
		t.Errorf("down project should be listed with (bajado): %q", l)
	}
	help := ansi.Strip(p.helpBar())
	if !strings.Contains(help, "u levantar") || strings.Contains(help, "d bajar") {
		t.Errorf("a down project offers only u: %q", help)
	}
	press(t, p, "d")
	press(t, p, "R")
	press(t, p, "b")
	if p.modal != nil || p.form != nil || len(runner.commands) != 0 {
		t.Errorf("d/R/b must do nothing on a down project (modal=%v form=%v cmds=%v)", p.modal != nil, p.form != nil, runner.commands)
	}

	selectProject(t, p, "nexus_soft")
	if help := ansi.Strip(p.helpBar()); !strings.Contains(help, "d bajar") {
		t.Errorf("a running project offers d: %q", help)
	}
}

func TestComposeUp_WizardRunsDetached(t *testing.T) {
	runner := &stubRunner{}
	p, _ := composePanel(t, runner)
	selectProject(t, p, "legacy")

	press(t, p, "u")
	out := view(p)
	if p.form == nil || !strings.Contains(out, "¿Reconstruir imágenes (--build)?") || !strings.Contains(out, "¿Seguir logs al terminar?") {
		t.Fatalf("u should open the up wizard:\n%s", out)
	}
	press(t, p, "enter") // --build: no (default)
	press(t, p, "enter") // follow logs: no (default)
	want := [][]string{{"compose", "-p", "legacy", "up", "-d"}}
	if !reflect.DeepEqual(runner.commands, want) {
		t.Errorf("commands = %v, want %v", runner.commands, want)
	}

	runner.commands = nil
	press(t, p, "u")
	press(t, p, "y") // --build: yes
	press(t, p, "enter")
	want = [][]string{{"compose", "-p", "legacy", "up", "-d", "--build"}}
	if !reflect.DeepEqual(runner.commands, want) {
		t.Errorf("commands = %v, want %v", runner.commands, want)
	}
}

func TestComposeDone_RemembersAndFollowsLogs(t *testing.T) {
	runner := &stubRunner{}
	p, fake := composePanel(t, runner)
	fake.LogText = map[string]string{"api1": "listo\n"}
	proj := docker.Project{Name: "nexus_soft", WorkingDir: "/src/nexus_soft"}

	_, cmd := p.Update(composeDoneMsg{project: proj, action: docker.ActionUp, follow: true})
	drain(t, p, cmd)
	if p.status.text != "✓ Levantado nexus_soft" {
		t.Errorf("status = %q, want the up reported", p.status.text)
	}
	if p.logs == nil || p.logs.name != "nexus_soft-api-1" {
		t.Fatalf("follow logs should open the logs of the first running container, got %+v", p.logs)
	}
	known, err := p.deps.Compose.Registry.Load()
	if err != nil || len(known) != 1 || known[0].Name != "nexus_soft" {
		t.Errorf("the project should be remembered, registry = %v (%v)", known, err)
	}
}

func TestComposeDown_ConfirmThenRuns(t *testing.T) {
	runner := &stubRunner{}
	p, _ := composePanel(t, runner)
	selectProject(t, p, "nexus_soft")

	press(t, p, "d")
	out := view(p)
	if p.modal == nil || !strings.Contains(out, "¿Bajar el proyecto?") || !strings.Contains(out, "nexus_soft-db-1") {
		t.Fatalf("d should ask, listing the containers:\n%s", out)
	}
	press(t, p, "enter") // destructive: enter is "No"
	if len(runner.commands) != 0 {
		t.Fatalf("no command before confirming, got %v", runner.commands)
	}
	press(t, p, "d")
	press(t, p, "y")
	want := [][]string{{"compose", "-p", "nexus_soft", "down"}}
	if !reflect.DeepEqual(runner.commands, want) {
		t.Errorf("commands = %v, want %v", runner.commands, want)
	}
}

func TestComposeRestartAndBuild_RunDirectly(t *testing.T) {
	runner := &stubRunner{}
	p, _ := composePanel(t, runner)
	selectProject(t, p, "nexus_soft")
	press(t, p, "R")
	press(t, p, "b")
	want := [][]string{{"compose", "-p", "nexus_soft", "restart"}, {"compose", "-p", "nexus_soft", "build"}}
	if !reflect.DeepEqual(runner.commands, want) {
		t.Errorf("commands = %v, want %v", runner.commands, want)
	}
}

func TestCompose_NoDockerCLI(t *testing.T) {
	runner := &stubRunner{lookErr: errFake("not found")}
	p, _ := composePanel(t, runner)
	selectProject(t, p, "legacy")
	press(t, p, "u")
	if p.form != nil || !strings.Contains(view(p), "No se puede ejecutar Compose: se necesita el comando docker en el PATH") {
		t.Errorf("without the docker CLI the status should say so:\n%s", view(p))
	}
}

// The new tabs and overlays stay inside a small window, like the others
// (see TestModes_RenderFitsWindow).
func TestNewModes_RenderFitsWindow(t *testing.T) {
	check := func(t *testing.T, p *Panel) {
		t.Helper()
		lines := strings.Split(view(p), "\n")
		if len(lines) > 12 {
			t.Errorf("view has %d lines, window is 12:\n%s", len(lines), view(p))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > 60 {
				t.Errorf("line %q is %d cells wide, window is 60", l, w)
			}
		}
	}
	setup := func(t *testing.T) *Panel {
		p := loadedPanel(t, cleanupFixture())
		p.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
		return p
	}
	t.Run("images", func(t *testing.T) { p := setup(t); press(t, p, "2"); check(t, p) })
	t.Run("cleanup", func(t *testing.T) { p := setup(t); press(t, p, "3"); check(t, p) })
	t.Run("wizard", func(t *testing.T) {
		p := setup(t)
		press(t, p, "3")
		press(t, p, "enter")
		check(t, p)
		press(t, p, "enter")
		check(t, p)
		press(t, p, "x")
		press(t, p, "enter") // summary
		check(t, p)
		press(t, p, "y") // named volumes
		check(t, p)
	})
	t.Run("palette", func(t *testing.T) { p := setup(t); press(t, p, "/"); check(t, p) })
}

// runComposeCommand runs what runCompose would hand to tea.ExecProcess, the
// way the program would, and feeds the result back to the panel.
func runComposeCommand(t *testing.T, p *Panel, pr docker.Project, action docker.ComposeAction) {
	t.Helper()
	cmd, done := p.composeCommand(pr, action, docker.ComposeOpts{}, false)
	_, next := p.Update(done(cmd.Run()))
	drain(t, p, next)
}

func TestComposeFailure_ShowsLastStderrLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	runner := &stubRunner{script: func() *exec.Cmd {
		return exec.Command("sh", "-c",
			`echo "Network legacy_default  Creating" >&2; `+
				`printf "Error response from daemon: Bind for 0.0.0.0:5432 failed: port is already allocated\n\n" >&2; exit 1`)
	}}
	p, _ := composePanel(t, runner)
	p.termErr = io.Discard // keep the test output clean
	runComposeCommand(t, p, docker.Project{Name: "legacy", WorkingDir: "/src/legacy"}, docker.ActionUp)

	want := "No se pudo levantar legacy: Error response from daemon: Bind for 0.0.0.0:5432 failed: port is already allocated"
	if p.status.text != want || !p.status.err {
		t.Errorf("status = %q (err=%v), want %q", p.status.text, p.status.err, want)
	}

	// Without anything on stderr the exit code is all there is to say.
	runner.script = func() *exec.Cmd { return exec.Command("sh", "-c", "exit 3") }
	runComposeCommand(t, p, docker.Project{Name: "legacy", WorkingDir: "/src/legacy"}, docker.ActionDown)
	if want := "No se pudo bajar legacy: terminó con código 3"; p.status.text != want {
		t.Errorf("status = %q, want %q", p.status.text, want)
	}
}

func TestLastLine(t *testing.T) {
	var l lastLine
	fmt.Fprint(&l, "uno\ndos")
	if got := l.String(); got != "dos" {
		t.Errorf("unfinished line: got %q", got)
	}
	fmt.Fprint(&l, " y tres\r\n  \n")
	if got := l.String(); got != "dos y tres" {
		t.Errorf("blank lines must not replace the last one: got %q", got)
	}
}

// huh brings its own colours; none may leak into the black and white panel.
func TestHuhTheme_Monochrome(t *testing.T) {
	s := huhTheme(tui.NewTheme("default", true)).Theme(true)
	allowed := []color.Color{nil, lipgloss.NoColor{}, lipgloss.Color("240"), lipgloss.Color("245")}
	for name, f := range map[string]huh.FieldStyles{"focused": s.Focused, "blurred": s.Blurred} {
		for part, st := range map[string]lipgloss.Style{
			"title": f.Title, "description": f.Description, "error": f.ErrorMessage,
			"error mark": f.ErrorIndicator, "selector": f.SelectSelector,
			"multi selector": f.MultiSelectSelector, "option": f.Option,
			"selected": f.SelectedOption, "unselected": f.UnselectedOption,
			"selected prefix": f.SelectedPrefix, "unselected prefix": f.UnselectedPrefix,
			"button": f.FocusedButton, "other button": f.BlurredButton, "next": f.Next,
			"prompt": f.TextInput.Prompt, "placeholder": f.TextInput.Placeholder,
			"text": f.TextInput.Text, "cursor": f.TextInput.Cursor,
		} {
			for _, c := range []color.Color{st.GetForeground(), st.GetBackground()} {
				if !slices.Contains(allowed, c) {
					t.Errorf("%s %s is coloured: %v", name, part, c)
				}
			}
		}
	}
}
