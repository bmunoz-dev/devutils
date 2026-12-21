package cli

import (
	"errors"
	"fmt"
	"strings"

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
	form := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title(question).
			Affirmative("Sí").
			Negative("No").
			Value(&ok),
	)).WithInput(d.Stdin).WithOutput(d.Stdout)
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
	options := make([]huh.Option[int], len(cands))
	for i, c := range cands {
		options[i] = huh.NewOption(fmt.Sprintf("%s (%s)", containerName(c), c.Image), i)
	}
	var chosen int
	form := huh.NewForm(huh.NewGroup(
		huh.NewSelect[int]().
			Title("Varios contenedores coinciden, elige uno").
			Options(options...).
			Value(&chosen),
	)).WithInput(d.Stdin).WithOutput(d.Stdout)
	if err := form.Run(); err != nil {
		return docker.Container{}, promptError(err)
	}
	return cands[chosen], nil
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
