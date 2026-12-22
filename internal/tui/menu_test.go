package tui

import (
	"fmt"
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
		{ID: "perf", Title: "Monitor de rendimiento", Desc: "CPU, memoria y disco en vivo"},
		{ID: "logs", Title: "Analizador de logs", Desc: "Filtra y resume archivos de log"},
	}
}

func newTestMenu(w, h int) Menu {
	m := NewMenu(testItems(), NewTheme("default", false), true)
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Menu)
}

// settle runs the walk to its end without waiting for the real ticks.
func settle(t *testing.T, m Menu) Menu {
	t.Helper()
	for range 200 {
		next, cmd := m.Update(menuTickMsg{gen: m.gen})
		m = next.(Menu)
		if cmd == nil {
			return m
		}
	}
	t.Fatal("the walk never ends")
	return m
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
	m := press(newTestMenu(80, 24), "enter")
	if got := m.Selected(); got != "docker" {
		t.Errorf("Selected = %q, want docker", got)
	}
}

func TestMenu_DisabledItemsNotSelectable(t *testing.T) {
	m := newTestMenu(80, 24)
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
		m := newTestMenu(80, 24)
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

// Every layout shows all the entries, the state of the highlighted one and
// the keys, and fills exactly the terminal.
func TestMenu_LayoutsFitTheTerminal(t *testing.T) {
	for _, tc := range []struct {
		w, h int
		want menuLayout
	}{
		{200, 50, layoutWeb}, {100, 30, layoutWeb}, {96, 24, layoutWeb}, {80, 24, layoutWeb},
		{60, 20, layoutList}, {120, 20, layoutList}, {60, 60, layoutList},
		{50, 12, layoutPlain},
	} {
		t.Run(fmt.Sprintf("%dx%d", tc.w, tc.h), func(t *testing.T) {
			m := newTestMenu(tc.w, tc.h)
			if got := m.layout(); got != tc.want {
				t.Fatalf("layout = %v, want %v", got, tc.want)
			}
			for cursor := range m.items {
				m = settle(t, press(m, fmt.Sprint(cursor+1)))
				out := ansi.Strip(m.View().Content)
				lines := strings.Split(out, "\n")
				if len(lines) != tc.h {
					t.Fatalf("%d lines, want %d", len(lines), tc.h)
				}
				for _, l := range lines {
					if w := ansi.StringWidth(l); w != tc.w {
						t.Fatalf("line of %d columns, want %d: %q", w, tc.w, l)
					}
				}
				for i, item := range m.items {
					sep := "  "
					if tc.want == layoutWeb {
						sep = " "
					}
					if s := fmt.Sprintf("%d%s%s", i+1, sep, item.Title); !strings.Contains(out, s) {
						t.Errorf("cursor %d: %q is missing:\n%s", cursor, s, out)
					}
				}
				if !strings.Contains(out, "enter abrir") {
					t.Errorf("the keys are missing:\n%s", out)
				}
				if cursor > 0 && !strings.Contains(out, "Próximamente") {
					t.Errorf("cursor %d should say it is not available:\n%s", cursor, out)
				}
			}
		})
	}
}

func TestMenu_WithoutArtIsPlainText(t *testing.T) {
	m := NewMenu(testItems(), NewTheme("default", false), false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	out := ansi.Strip(next.(Menu).View().Content)
	for _, s := range []string{"devutils", "Docker", "Markdown → HTML", "(próximamente)"} {
		if !strings.Contains(out, s) {
			t.Errorf("view should contain %q:\n%s", s, out)
		}
	}
	for _, r := range out {
		if r >= 0x2800 && r <= 0x28FF || r == '█' {
			t.Fatalf("drawing character %q in the plain menu:\n%s", r, out)
		}
	}
}

func TestMenu_NoItems(t *testing.T) {
	m := NewMenu(nil, NewTheme("default", false), true)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = press(press(next.(Menu), "down"), "enter")
	if m.View(); m.Selected() != "" {
		t.Errorf("Selected = %q in an empty menu", m.Selected())
	}
}

func TestMenu_SpiderFollowsCursor(t *testing.T) {
	m := press(newTestMenu(100, 30), "4")
	if m.cursor != 3 || !m.walking() {
		t.Fatalf("cursor = %d, walking = %v; the cursor moves at once and the spider follows", m.cursor, m.walking())
	}
	// A tick of a replaced walk does nothing.
	stale := menuTickMsg{gen: m.gen}
	m = press(m, "2")
	next, cmd := m.Update(stale)
	if cmd != nil || next.(Menu).pos != m.pos {
		t.Error("a stale tick should be ignored")
	}
	if m = settle(t, m); m.pos != 1 {
		t.Errorf("pos = %v at the end of the walk, want 1", m.pos)
	}
}

func TestMenu_Mouse(t *testing.T) {
	for _, size := range [][2]int{{100, 30}, {60, 20}, {50, 12}} {
		m := newTestMenu(size[0], size[1])
		click := func(i int) {
			l := m.labels()[i]
			next, _ := m.Update(tea.MouseClickMsg{X: l.x + 2, Y: l.y, Button: tea.MouseLeft})
			m = next.(Menu)
		}
		click(2)
		if m.cursor != 2 || m.note != "" {
			t.Errorf("%v: first click: cursor = %d, note = %q", size, m.cursor, m.note)
		}
		click(0)
		if m.Selected() != "" {
			t.Errorf("%v: the first click should only highlight", size)
		}
		if click(0); m.Selected() != "docker" {
			t.Errorf("%v: the second click should open Docker", size)
		}
	}
}

func TestMenu_Highlight(t *testing.T) {
	m := newTestMenu(80, 24).Highlight("tests")
	if m.cursor != 2 || m.walking() {
		t.Errorf("cursor = %d, walking = %v; want the entry 2 with the spider already there", m.cursor, m.walking())
	}
	if m = m.Highlight("unknown"); m.cursor != 2 {
		t.Errorf("an unknown ID should change nothing, cursor = %d", m.cursor)
	}
}
