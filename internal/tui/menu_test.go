package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func testItems() []MenuItem {
	return []MenuItem{
		{ID: "docker", Title: "Docker", Desc: "Contenedores y motor", Enabled: true},
		{ID: "markdown", Title: "Markdown → HTML", Desc: "Convierte documentos"},
		{ID: "tests", Title: "Generador de tests"},
	}
}

func press(m Menu, k string) Menu {
	var msg tea.KeyPressMsg
	switch k {
	case "down":
		msg = tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		msg = tea.KeyPressMsg{Code: tea.KeyUp}
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	default:
		msg = tea.KeyPressMsg{Code: rune(k[0]), Text: k}
	}
	next, _ := m.Update(msg)
	return next.(Menu)
}

func TestMenu_EnterOnDockerReturnsID(t *testing.T) {
	m := press(NewMenu(testItems(), NewTheme("default", false)), "enter")
	if got := m.Selected(); got != "docker" {
		t.Errorf("Selected = %q, want docker", got)
	}
}

func TestMenu_DisabledItemsNotSelectable(t *testing.T) {
	m := NewMenu(testItems(), NewTheme("default", false))
	m = press(m, "down")
	m = press(m, "enter")
	if got := m.Selected(); got != "" {
		t.Errorf("Selected = %q, want none for a disabled item", got)
	}
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "Próximamente") {
		t.Errorf("selecting a disabled item should show a note:\n%s", out)
	}
	// The menu stays open: back on Docker, enter still works.
	m = press(m, "up")
	if m = press(m, "enter"); m.Selected() != "docker" {
		t.Errorf("Selected = %q after going back, want docker", m.Selected())
	}
}

func TestMenu_QuitWithoutSelection(t *testing.T) {
	for _, k := range []string{"q", "esc"} {
		m := NewMenu(testItems(), NewTheme("default", false))
		next, cmd := m.Update(map[string]tea.KeyPressMsg{
			"q":   {Code: 'q', Text: "q"},
			"esc": {Code: tea.KeyEscape},
		}[k])
		if cmd == nil {
			t.Errorf("%s should quit", k)
		}
		if next.(Menu).Selected() != "" {
			t.Errorf("%s should not select anything", k)
		}
	}
}

func TestMenu_ViewMarksDisabled(t *testing.T) {
	out := ansi.Strip(NewMenu(testItems(), NewTheme("default", false)).View().Content)
	for _, s := range []string{"devutils", "Docker", "Markdown → HTML", "(próximamente)"} {
		if !strings.Contains(out, s) {
			t.Errorf("view should contain %q:\n%s", s, out)
		}
	}
}
