package dockerui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
	"github.com/bmunoz-dev/devutils/internal/output"
)

// anonVolume is a 64-hex volume name, the kind the engine makes up.
const anonVolume = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// cleanupFixture adds something to clean in every category: a stopped
// container, a dangling image, an unused image, the build cache, an
// anonymous volume, a free named volume and one in use.
func cleanupFixture() *dockertest.Fake {
	f := fixture()
	f.Containers = append(f.Containers, docker.Container{ID: "old1", Name: "old", Image: "busybox", State: docker.StateExited})
	f.Images = []docker.Image{
		{ID: "sha256:dang", Size: 300_000_000, Dangling: true},
		{ID: "sha256:unused", Tags: []string{"alpine:3"}, Size: 8_000_000},
		{ID: "sha256:redis", Tags: []string{"redis:7"}, Size: 100_000_000, Containers: 1},
	}
	f.Volumes = []docker.Volume{
		{Name: "pgdata", Size: 2_000_000_000},
		{Name: anonVolume, Anonymous: true, Size: 1_000},
		{Name: "busy", InUse: true, Size: 5_000},
	}
	f.Disk = docker.DiskUsage{BuildCacheSize: 500_000_000}
	f.Reclaimed = 1_000_000
	return f
}

// cleanupPanel returns a panel with the cleanup tab open and its plan loaded.
func cleanupPanel(t *testing.T, fake *dockertest.Fake) *Panel {
	t.Helper()
	p := newTestPanel(t, fake)
	drain(t, p, p.Init())
	press(t, p, "3")
	return p
}

func TestCleanupTab_ShowsDefaultTotals(t *testing.T) {
	p := cleanupPanel(t, cleanupFixture())
	out := view(p)
	for _, s := range []string{
		"Contenedores detenidos", "Imágenes colgantes", "Redes sin uso", "Caché de build",
		output.Bytes(300_000_000), output.Bytes(500_000_000), "Total ~" + output.Bytes(800_000_000),
		"Hay 1 volumen(es) con nombre sin uso",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("cleanup tab should show %q:\n%s", s, out)
		}
	}
	// The default plan never lists named volumes, nor unused tagged images.
	if strings.Contains(out, "pgdata") || strings.Contains(out, "alpine:3") {
		t.Errorf("default totals must not include pgdata or alpine:3:\n%s", out)
	}
}

func TestCleanupTab_LoadErrorShown(t *testing.T) {
	fake := cleanupFixture()
	fake.Errs = map[string]error{"DiskUsage": errFake("disco ocupado")}
	p := cleanupPanel(t, fake)
	if !strings.Contains(view(p), "disco ocupado") {
		t.Errorf("a failed plan should say why:\n%s", view(p))
	}
}

func TestOnlyCategories(t *testing.T) {
	plan := docker.CleanPlan{
		Items: []docker.CleanItem{
			{Category: docker.CleanContainers, Name: "old"},
			{Category: docker.CleanDanglingImages, Name: "x", Size: 10},
			{Category: docker.CleanBuildCache, Name: "build cache", Size: 5},
		},
		TotalSize:  15,
		Categories: []docker.CleanCategory{docker.CleanContainers, docker.CleanDanglingImages, docker.CleanNetworks, docker.CleanBuildCache},
	}
	got := onlyCategories(plan, map[docker.CleanCategory]bool{docker.CleanDanglingImages: true, docker.CleanNetworks: true})
	if got.TotalSize != 10 || len(got.Items) != 1 || len(got.Categories) != 2 {
		t.Errorf("filtered plan = %+v", got)
	}
}

// errFake is a plain error type for injected failures.
type errFake string

func (e errFake) Error() string { return string(e) }

func TestPlanSummary_FitsTheRoom(t *testing.T) {
	plan := docker.CleanPlan{Categories: []docker.CleanCategory{docker.CleanContainers, docker.CleanNetworks}}
	for i := 0; i < 10; i++ {
		plan.Items = append(plan.Items, docker.CleanItem{Category: docker.CleanContainers, Name: fmt.Sprintf("c%d", i)})
	}
	roomy := planSummary(plan, 40)
	if !strings.Contains(strings.Join(roomy, "\n"), "… y 6 más") {
		t.Errorf("with room, 4 items and the rest counted:\n%s", strings.Join(roomy, "\n"))
	}
	// "Se borrará:", two category lines, a blank line and the total always
	// show (5 lines); items only use what is left.
	for _, limit := range []int{3, 6, 9} {
		got := planSummary(plan, limit)
		if len(got) > max(limit, 5) {
			t.Errorf("maxLines %d: %d lines:\n%s", limit, len(got), strings.Join(got, "\n"))
		}
		joined := strings.Join(got, "\n")
		if !strings.Contains(joined, "Contenedores detenidos (10)") || !strings.Contains(joined, "Total ~") {
			t.Errorf("maxLines %d: headers and total must stay:\n%s", limit, joined)
		}
	}
}
