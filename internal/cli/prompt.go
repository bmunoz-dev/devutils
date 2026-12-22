package cli

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/huh/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

// isTTY reports whether prompts can be shown. A nil IsTTY means "no".
func isTTY(d Deps) bool { return d.IsTTY != nil && d.IsTTY() }

// confirm asks a yes/no question. Without a terminal it never blocks: it
// returns a usage error telling the user to pass --yes. Callers skip
// confirm entirely when --yes was given.
func confirm(d Deps, question string) (bool, error) {
	if !isTTY(d) {
		return false, usageErrorf("%s: no hay terminal interactiva, añade --yes para confirmar", question)
	}
	var ok bool
	form := confirmForm(question, &ok).WithInput(d.Stdin).WithOutput(d.Stdout)
	if err := form.Run(); err != nil {
		return false, promptError(err)
	}
	return ok, nil
}

// pickContainer lets the user choose among several containers that matched
// a partial name. Without a terminal it fails with a usage error listing
// the candidates, so a script never acts on a guess.
func pickContainer(d Deps, cands []docker.Container) (docker.Container, error) {
	if !isTTY(d) {
		return docker.Container{}, usageErrorf("nombre ambiguo, coincide con: %s; usa el nombre completo", candidateNames(cands))
	}
	var chosen int
	form := pickerForm(cands, &chosen).WithInput(d.Stdin).WithOutput(d.Stdout)
	if err := form.Run(); err != nil {
		return docker.Container{}, promptError(err)
	}
	return cands[chosen], nil
}

// allChosen is the value of the "Todos" option of oneOrAllForm; the other
// options are indexes, which are never negative.
const allChosen = -1

// pickOneOrAll lets the user choose one container or all of them. Callers
// check first that there is a terminal.
func pickOneOrAll(d Deps, question string, cands []docker.Container) ([]docker.Container, error) {
	chosen := 0 // start on a container: enter by accident must not mean "all"
	form := oneOrAllForm(question, cands, &chosen).WithInput(d.Stdin).WithOutput(d.Stdout)
	if err := form.Run(); err != nil {
		return nil, promptError(err)
	}
	if chosen == allChosen {
		return cands, nil
	}
	return cands[chosen : chosen+1], nil
}

// confirmForm builds the yes/no form of confirm, bound to ok.
//
// huh's help line is English ("toggle • submit • y Yes") and its texts can't
// be translated (the confirm rewrites them on every render), so it is hidden
// and the description explains the keys in Spanish instead.
func confirmForm(question string, ok *bool) *huh.Form {
	return huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title(question).
			Description("Responde s/n, o elige con ←/→ y pulsa enter").
			Affirmative("Sí").
			Negative("No").
			Value(ok),
	)).WithShowHelp(false).WithKeyMap(promptKeyMap())
}

// promptKeyMap is huh's default keymap where "s" (sí) also answers yes.
func promptKeyMap() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Confirm.Accept = key.NewBinding(key.WithKeys("s", "S", "y", "Y"))
	return km
}

// pickerForm builds the form of pickContainer; chosen receives the index
// of the chosen candidate.
func pickerForm(cands []docker.Container, chosen *int) *huh.Form {
	return selectForm("Varios contenedores coinciden, elige uno", containerOptions(cands), chosen)
}

// oneOrAllForm builds the form of pickOneOrAll; chosen receives the index of
// the chosen candidate or allChosen.
func oneOrAllForm(question string, cands []docker.Container, chosen *int) *huh.Form {
	all := huh.NewOption(fmt.Sprintf("Todos (%d)", len(cands)), allChosen)
	return selectForm(question, append([]huh.Option[int]{all}, containerOptions(cands)...), chosen)
}

// containerOptions turns containers into options whose value is their index.
func containerOptions(cands []docker.Container) []huh.Option[int] {
	options := make([]huh.Option[int], len(cands))
	for i, c := range cands {
		options[i] = huh.NewOption(fmt.Sprintf("%s (%s)", containerName(c), c.Image), i)
	}
	return options
}

// selectForm is a list to choose one option from. It starts on the option
// whose value chosen already has.
func selectForm(title string, options []huh.Option[int], chosen *int) *huh.Form {
	return huh.NewForm(huh.NewGroup(
		huh.NewSelect[int]().
			Title(title).
			Description("Muévete con ↑/↓, escribe / para filtrar y pulsa enter para elegir").
			Options(options...).
			Value(chosen),
	)).WithShowHelp(false) // English help, see confirmForm
}

// promptError maps huh's "user aborted" (Ctrl+C) to our interrupted error.
func promptError(err error) error {
	if errors.Is(err, huh.ErrUserAborted) {
		return exitcode.ErrInterrupted
	}
	return err
}

// candidateNames joins container names for messages: "api, api-worker".
func candidateNames(cs []docker.Container) string {
	names := make([]string, len(cs))
	for i, c := range cs {
		names[i] = containerName(c)
	}
	return strings.Join(names, ", ")
}

// containerName is the container name without the "/" the engine sometimes prefixes.
func containerName(c docker.Container) string { return strings.TrimPrefix(c.Name, "/") }
