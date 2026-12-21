package components

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/charmbracelet/x/ansi"
)

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	}
	r := []rune(s)
	return tea.KeyPressMsg{Code: r[0], Text: s}
}

func TestSparkline(t *testing.T) {
	if got := Sparkline([]float64{0, 50, 100}, 3, 100); got != "▁▄█" {
		t.Errorf("got %q", got)
	}
	if got := Sparkline([]float64{0, 50, 100}, 5, 100); got != "  ▁▄█" {
		t.Errorf("padding: got %q", got)
	}
	if got := Sparkline([]float64{0, 0, 0}, 3, 0); got != "▁▁▁" {
		t.Errorf("zeros: got %q", got)
	}
	if got := Sparkline([]float64{100, 0, 50, 100}, 3, 100); got != "▁▄█" {
		t.Errorf("newest kept: got %q", got)
	}
	if got := Sparkline(nil, 3, 0); got != "   " {
		t.Errorf("empty: got %q", got)
	}
}

func TestHelpBar_Truncates(t *testing.T) {
	hints := []KeyHint{{"l", "logs"}, {"r", "reiniciar"}, {"s", "detener"}, {"d", "eliminar"}, {"q", "salir"}}
	out := HelpBar(hints, 20, tui.NewTheme("default", false))
	lines := strings.Split(out, "\n")
	if len(lines) > 2 {
		t.Fatalf("want ≤2 lines, got %d: %q", len(lines), out)
	}
	for _, l := range lines {
		if w := lipgloss.Width(l); w > 20 {
			t.Errorf("line %q is %d cells", l, w)
		}
	}
	if !strings.HasSuffix(lines[len(lines)-1], "…") {
		t.Errorf("expected truncation marker: %q", out)
	}
	wide := ansi.Strip(HelpBar(hints[:2], 80, tui.NewTheme("default", false)))
	if wide != "l logs · r reiniciar" {
		t.Errorf("single line: %q", wide)
	}
}

func TestConfirm_Keys(t *testing.T) {
	c := NewConfirm("¿Eliminar?", []string{"x"}, true)
	if _, r := c.Update(key("y")); r != ConfirmYes {
		t.Errorf("y: %v", r)
	}
	if _, r := c.Update(key("esc")); r != ConfirmNo {
		t.Errorf("esc: %v", r)
	}
	if _, r := c.Update(key("enter")); r != ConfirmNo {
		t.Errorf("danger default enter must be No, got %v", r)
	}
	c, _ = c.Update(key("left"))
	if _, r := c.Update(key("enter")); r != ConfirmYes {
		t.Errorf("after moving focus enter should be Yes, got %v", r)
	}
}

func TestConfirm_NonDangerDefaultsYes(t *testing.T) {
	c := NewConfirm("¿Seguir?", nil, false)
	if _, r := c.Update(key("enter")); r != ConfirmYes {
		t.Errorf("got %v", r)
	}
	v := c.View(tui.NewTheme("default", false), 60)
	if !strings.Contains(v, "¿Seguir?") || !strings.Contains(v, "Sí") || !strings.Contains(v, "No") {
		t.Errorf("view: %q", v)
	}
}

func TestPalette_FuzzyFilter(t *testing.T) {
	items := []PaletteItem{
		{Label: "Reiniciar nexus_soft-api", Action: "restart", Target: "a"},
		{Label: "Reiniciar portfolio-api", Action: "restart", Target: "b"},
		{Label: "Ver logs nexus_soft-api", Action: "logs", Target: "a"},
	}
	p := NewPalette(items)
	if len(p.results) != 3 || p.results[0].Label != items[0].Label {
		t.Fatalf("empty query should keep order: %v", p.results)
	}
	for _, r := range "reini nexus" {
		p, _, _ = p.Update(key(string(r)))
	}
	_, got, closed := p.Update(key("enter"))
	if closed || got == nil || got.Target != "a" || got.Action != "restart" {
		t.Fatalf("got %+v closed=%v", got, closed)
	}
}

func TestPalette_EscCloses(t *testing.T) {
	p := NewPalette([]PaletteItem{{Label: "x"}})
	if _, _, closed := p.Update(key("esc")); !closed {
		t.Error("esc should close")
	}
}

func TestPalette_ArrowsAndHeight(t *testing.T) {
	items := []PaletteItem{{Label: "uno"}, {Label: "dos"}, {Label: "tres"}, {Label: "cuatro"}}
	p := NewPalette(items)
	p, _, _ = p.Update(key("down"))
	_, got, _ := p.Update(key("enter"))
	if got == nil || got.Label != "dos" {
		t.Fatalf("got %+v", got)
	}
	v := p.View(tui.NewTheme("default", false), 40, 4) // input + blank + 2 results
	if strings.Contains(v, "tres") || !strings.Contains(v, "dos") {
		t.Errorf("view: %q", v)
	}
}

func TestWaitScreen(t *testing.T) {
	th := tui.NewTheme("default", false)
	w := NewWaitScreen("Iniciando Docker…")
	if !strings.Contains(w.View(th, 40, 5), "Iniciando Docker…") {
		t.Error("message missing")
	}
	w = w.SetError(errors.New("tiempo agotado"), "Abre Docker Desktop")
	v := w.View(th, 40, 5)
	for _, s := range []string{"tiempo agotado", "Abre Docker Desktop", "q para salir"} {
		if !strings.Contains(v, s) {
			t.Errorf("missing %q in %q", s, v)
		}
	}
}

func TestHelpBar_WidthSweep(t *testing.T) {
	th := tui.NewTheme("default", false)
	sets := [][]KeyHint{
		{{"cc", "dddddddddd"}, {"ee", "ffffffffff"}, {"gg", "hhhhhhhhhh"}, {"ii", "jjjjjjjjjj"}},
		{{"a", "b"}, {"c", "d"}, {"e", "f"}, {"g", "h"}, {"i", "j"}, {"k", "l"}},
		{{"l", "logs"}, {"r", "reiniciar"}, {"s", "detener"}, {"d", "eliminar"}, {"q", "salir"}},
		{{"x", "una etiqueta larguísima que no cabe"}, {"y", "otra"}},
	}
	for si, hints := range sets {
		for width := 1; width <= 40; width++ {
			out := ansi.Strip(HelpBar(hints, width, th))
			lines := strings.Split(out, "\n")
			if len(lines) > 2 {
				t.Errorf("set %d width %d: %d lines", si, width, len(lines))
			}
			for _, l := range lines {
				if w := lipgloss.Width(l); w > width {
					t.Errorf("set %d width %d: line %q is %d cells", si, width, l, w)
				}
			}
			if strings.Contains(out, "……") {
				t.Errorf("set %d width %d: double ellipsis %q", si, width, out)
			}
		}
	}
}
