package dockerui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// newMenuPanel is newTestPanel for a panel opened from the root menu.
func newMenuPanel(t *testing.T, fake *dockertest.Fake) *Panel {
	t.Helper()
	p := NewPanel(Deps{Svc: fake, Refresh: time.Millisecond, Theme: tui.NewTheme("default", false), FromMenu: true})
	t.Cleanup(p.Close)
	p.Update(containersLoadedMsg{list: fake.Containers})
	return p
}

// quits tells whether cmd ends the program.
func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestPanel_EscGoesBackToMenu(t *testing.T) {
	for _, tabKey := range []string{"1", "2", "3"} {
		p := newMenuPanel(t, fixture())
		press(t, p, tabKey)
		if !strings.Contains(view(p), "esc menú") {
			t.Errorf("tab %s: the help bar should show esc:\n%s", tabKey, view(p))
		}
		_, cmd := p.Update(keyMsg("esc"))
		if !quits(cmd) || !p.BackToMenu() {
			t.Errorf("tab %s: esc should end the panel and ask for the menu", tabKey)
		}
		if p.ctx.Err() == nil {
			t.Errorf("tab %s: going back must stop the panel's work", tabKey)
		}
	}
}

// Without a menu behind (`devutils docker`) esc keeps doing nothing there.
func TestPanel_EscWithoutMenu(t *testing.T) {
	p := newTestPanel(t, fixture())
	p.Update(containersLoadedMsg{list: fixture().Containers})
	if _, cmd := p.Update(keyMsg("esc")); quits(cmd) || p.BackToMenu() {
		t.Error("esc should do nothing when there is no menu to go back to")
	}
	if strings.Contains(view(p), "esc menú") {
		t.Error("the help bar should not offer the menu")
	}
	press(t, p, "?")
	if strings.Contains(view(p), "volver al menú") {
		t.Error("the full help should not offer the menu")
	}
}

func TestPanel_QuitIsNotBackToMenu(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		p := newMenuPanel(t, fixture())
		if _, cmd := p.Update(keyMsg(k)); !quits(cmd) || p.BackToMenu() {
			t.Errorf("%s should leave devutils, not go to the menu", k)
		}
	}
}

// esc takes one step at a time: what is open closes first.
func TestPanel_EscClosesTheInnermostFirst(t *testing.T) {
	for name, open := range map[string]string{"help": "?", "palette": "/", "logs": "l", "inspect": "i", "confirm": "D"} {
		t.Run(name, func(t *testing.T) {
			p := newMenuPanel(t, fixture())
			press(t, p, "down") // the first container of the project
			press(t, p, open)
			if !p.overlayOpen() {
				t.Fatalf("%q should open something", open)
			}
			if _, cmd := p.Update(keyMsg("esc")); quits(cmd) || p.BackToMenu() || p.overlayOpen() {
				t.Fatal("the first esc should only close what is open")
			}
			if _, cmd := p.Update(keyMsg("esc")); !quits(cmd) || !p.BackToMenu() {
				t.Error("the second esc should go back to the menu")
			}
		})
	}
}

// Going back cancels the panel's work, so it asks while there is some.
func TestPanel_EscAsksWhileBusy(t *testing.T) {
	start := map[string]func(p *Panel) (tea.Cmd, tea.Msg){
		"pull": func(p *Panel) (tea.Cmd, tea.Msg) {
			cmd := p.startPull("alpine")
			return cmd, pullDoneMsg{gen: p.pullGen, ref: "alpine"}
		},
		"cleanup": func(p *Panel) (tea.Cmd, tea.Msg) { return p.runCleanup(p.clean.plan), cleanDoneMsg{} },
		"action": func(p *Panel) (tea.Cmd, tea.Msg) {
			return p.act("✓", func() error { return nil }), actionDoneMsg{}
		},
	}
	for name, run := range start {
		t.Run(name, func(t *testing.T) {
			p := newMenuPanel(t, fixture())
			run(p)
			if _, cmd := p.Update(keyMsg("esc")); quits(cmd) || p.modal == nil {
				t.Fatal("esc should ask first")
			}
			press(t, p, "n")
			if p.BackToMenu() || p.ctx.Err() != nil {
				t.Fatal("answering no should keep the panel and its work")
			}
			p.Update(keyMsg("esc"))
			if _, cmd := p.Update(keyMsg("s")); !quits(cmd) || !p.BackToMenu() {
				t.Error("answering yes should go back to the menu")
			}

			// Once the work is over there is nothing to ask.
			p = newMenuPanel(t, fixture())
			_, done := run(p)
			p.Update(done)
			if _, cmd := p.Update(keyMsg("esc")); !quits(cmd) {
				t.Error("esc should not ask when the work is over")
			}
		})
	}
}

func TestWaitScreen_EscGoesBackToMenu(t *testing.T) {
	for _, failed := range []bool{false, true} {
		p := newMenuPanel(t, fixture())
		app := NewApp(p, nil)
		if failed {
			app.Update(engineReadyMsg{err: errors.New("no respondió")})
		}
		if !strings.Contains(appView(app), "esc para volver al menú") {
			t.Errorf("failed=%v: the screen should say how to go back:\n%s", failed, appView(app))
		}
		if _, cmd := app.Update(keyMsg("esc")); !quits(cmd) || !p.BackToMenu() || app.Err() != nil {
			t.Errorf("failed=%v: esc should go to the menu without an error, Err = %v", failed, app.Err())
		}
		if app.ctx.Err() == nil {
			t.Errorf("failed=%v: the start should be cancelled", failed)
		}
	}
}

func TestWaitScreen_EscWithoutMenuQuits(t *testing.T) {
	p := newTestPanel(t, fixture())
	app := NewApp(p, nil)
	if _, cmd := app.Update(keyMsg("esc")); !quits(cmd) || p.BackToMenu() || !errors.Is(app.Err(), context.Canceled) {
		t.Errorf("esc should give up as before, Err = %v", app.Err())
	}
}
