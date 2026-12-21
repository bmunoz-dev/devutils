package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// Spanish users answer "s" (sí): the confirmation must accept it, and "y" too.
func TestConfirmForm_AcceptsSAndY(t *testing.T) {
	for _, k := range []rune{'s', 'S', 'y'} {
		ok := false
		f := confirmForm("¿Seguro?", &ok)
		f.Init()
		f.Update(tea.KeyPressMsg{Code: k, Text: string(k)})
		if !ok {
			t.Errorf("%q: ok = false, want true", k)
		}
	}
}

// huh's built-in help line is English ("toggle", "submit", "filter"...);
// neither form may show it, and the keys are explained in Spanish instead.
func TestPromptForms_NoEnglishHelp(t *testing.T) {
	ok := false
	confirmView := render(confirmForm("¿Seguro?", &ok))
	chosen := 0
	cands := []docker.Container{{Name: "api", Image: "app:1"}, {Name: "api-worker", Image: "app:1"}}
	pickView := render(pickerForm(cands, &chosen))
	for name, view := range map[string]string{"confirm": confirmView, "picker": pickView} {
		for _, english := range []string{"toggle", "submit", "Yes", "filter", "up", "down"} {
			if strings.Contains(view, english) {
				t.Errorf("%s view contains %q:\n%s", name, english, view)
			}
		}
	}
	if !strings.Contains(confirmView, "Sí") || !strings.Contains(confirmView, "s/n") {
		t.Errorf("confirm view lacks Spanish buttons or keys:\n%s", confirmView)
	}
	if !strings.Contains(pickView, "enter") {
		t.Errorf("picker view lacks the Spanish key hint:\n%s", pickView)
	}
}

// render starts f on an 80x24 terminal and returns its view without colors.
func render(f *huh.Form) string {
	f.Init()
	f.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return ansi.Strip(f.View())
}
