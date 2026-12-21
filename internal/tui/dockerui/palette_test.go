package dockerui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// pick opens the palette, types query and chooses the best match.
func pick(t *testing.T, p *Panel, query string) {
	t.Helper()
	press(t, p, "/")
	if p.palette == nil {
		t.Fatalf("/ should open the palette:\n%s", view(p))
	}
	for _, r := range query {
		press(t, p, string(r))
	}
	press(t, p, "enter")
	if p.palette != nil {
		t.Fatalf("choosing an item should close the palette:\n%s", view(p))
	}
}

func TestPalette_ItemsFromState(t *testing.T) {
	p := loadedPanel(t, fixture())
	labels := map[string]components.PaletteItem{}
	for _, it := range p.paletteItems() {
		labels[it.Label] = it
	}
	for _, want := range []components.PaletteItem{
		{Label: "Ver logs nexus_soft-api-1", Action: actLogs, Target: "api1"},
		{Label: "Reiniciar redis", Action: actRestart, Target: "redis1"},
		{Label: "Detener nexus_soft-db-1", Action: actToggle, Target: "db1"},
		{Label: "Abrir shell en redis", Action: actShell, Target: "redis1"},
		{Label: "Inspeccionar redis", Action: actInspect, Target: "redis1"},
		{Label: "Levantar nexus_soft", Action: actUp, Target: "nexus_soft"},
		{Label: "Bajar nexus_soft", Action: actDown, Target: "nexus_soft"},
		{Label: "Limpieza", Action: actCleanup},
		{Label: "Ir a imágenes", Action: actImages},
	} {
		if got, ok := labels[want.Label]; !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("item %q = %+v (present %v), want %+v", want.Label, got, ok, want)
		}
	}
}

func TestPalette_DispatchRestart(t *testing.T) {
	fake := fixture()
	p := loadedPanel(t, fake)
	selectContainer(t, p, "redis") // start somewhere else

	pick(t, p, "Reiniciar nexus_soft-api-1")
	if p.modal == nil || !strings.Contains(view(p), "¿Reiniciar el contenedor?") || !strings.Contains(view(p), "nexus_soft-api-1") {
		t.Fatalf("the restart confirmation should open for nexus_soft-api-1:\n%s", view(p))
	}
	if r, _ := p.selected(); r.container.ID != "api1" {
		t.Errorf("the palette should select the target row, got %q", r.container.Name)
	}
	press(t, p, "y")
	if want := []string{"RestartContainer api1"}; !reflect.DeepEqual(fake.Calls, want) {
		t.Errorf("calls = %v, want %v", fake.Calls, want)
	}
}

func TestPalette_ViewLogsOpensLogs(t *testing.T) {
	fake := fixture()
	fake.LogText = map[string]string{"db1": "ready to accept connections\n"}
	p := loadedPanel(t, fake)
	selectProject(t, p, "nexus_soft")
	press(t, p, "enter") // collapse nexus_soft: the palette must still reach db

	pick(t, p, "Ver logs nexus_soft-db-1")
	if p.logs == nil || p.logs.id != "db1" {
		t.Fatalf("the logs of db should open, got %+v", p.logs)
	}
	if !strings.Contains(view(p), "ready to accept connections") {
		t.Errorf("logs view should show the lines:\n%s", view(p))
	}
}

func TestPalette_GlobalsSwitchTabs(t *testing.T) {
	p := loadedPanel(t, cleanupFixture())
	pick(t, p, "Ir a imágenes")
	if p.tab != tabImages {
		t.Errorf("tab = %v, want images", p.tab)
	}
	pick(t, p, "Limpieza")
	if p.tab != tabCleanup || p.wizard == nil {
		t.Errorf("Limpieza should open the cleanup wizard (tab=%v wizard=%v)", p.tab, p.wizard != nil)
	}
}

func TestPalette_EscCloses(t *testing.T) {
	p := loadedPanel(t, fixture())
	press(t, p, "/")
	press(t, p, "esc")
	if p.palette != nil {
		t.Error("esc should close the palette")
	}
}
