package dockerui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
	"github.com/bmunoz-dev/devutils/internal/output"
	"github.com/bmunoz-dev/devutils/internal/tui"
)

// imagesFixture adds three images to the standard fixture: one used by a
// container, one free, and an untagged leftover.
func imagesFixture() *dockertest.Fake {
	f := fixture()
	created := time.Now().Add(-48 * time.Hour)
	f.Images = []docker.Image{
		{ID: "sha256:aaa", Tags: []string{"node:22"}, Size: 1_100_000_000, Created: created, Containers: 1},
		{ID: "sha256:bbb", Tags: []string{"redis:7", "redis:latest"}, Size: 120_000_000, Created: created},
		{ID: "sha256:ccc", Size: 5_000_000, Created: created, Dangling: true},
	}
	return f
}

// imagesPanel returns a panel with the images tab open and loaded.
func imagesPanel(t *testing.T, fake *dockertest.Fake) *Panel {
	t.Helper()
	p := newTestPanel(t, fake)
	drain(t, p, p.Init())
	press(t, p, "2")
	return p
}

// selectImage moves the images cursor to the row of ref.
func selectImage(t *testing.T, p *Panel, ref string) {
	t.Helper()
	for i, r := range p.imageRows {
		if r.ref == ref {
			p.imgCursor = i
			return
		}
	}
	t.Fatalf("image %q not in the list", ref)
}

func TestImagesTab_OneRowPerTag(t *testing.T) {
	p := imagesPanel(t, imagesFixture())
	out := view(p)
	for _, s := range []string{"REPOSITORIO:TAG", "TAMAÑO", "CREADA", "EN USO", "node:22", "redis:7", "redis:latest", "<none>"} {
		if !strings.Contains(out, s) {
			t.Errorf("images tab should show %q:\n%s", s, out)
		}
	}
	if l := lineWith(p, "node:22"); !strings.Contains(l, "1 contenedor") {
		t.Errorf("node:22 is used by one container: %q", l)
	}
}

func TestImagesTab_RemoveConfirm(t *testing.T) {
	fake := imagesFixture()
	p := imagesPanel(t, fake)
	selectImage(t, p, "node:22")

	press(t, p, "D")
	out := view(p)
	for _, s := range []string{"¿Eliminar la imagen?", "node:22", output.Bytes(1_100_000_000), "en uso por 1 contenedor"} {
		if !strings.Contains(out, s) {
			t.Errorf("confirmation should show %q:\n%s", s, out)
		}
	}
	press(t, p, "enter") // destructive: enter defaults to "No"
	if len(fake.Calls) != 0 {
		t.Fatalf("enter must not remove anything, got %v", fake.Calls)
	}

	press(t, p, "D")
	press(t, p, "y")
	if want := []string{"RemoveImage node:22"}; !reflect.DeepEqual(fake.Calls, want) {
		t.Errorf("calls = %v, want %v", fake.Calls, want)
	}
	if !strings.Contains(view(p), "✓ Eliminada node:22") {
		t.Errorf("status should report the removal:\n%s", view(p))
	}
}

func TestImagesTab_RemoveErrorShown(t *testing.T) {
	fake := imagesFixture()
	// Shaped like the Engine's error, which already names the image.
	fake.Errs = map[string]error{"RemoveImage": fmt.Errorf("no se pudo eliminar la imagen «node:22»: %w", errors.New("está en uso"))}
	p := imagesPanel(t, fake)
	selectImage(t, p, "node:22")
	press(t, p, "D")
	press(t, p, "y")
	if l := lineWith(p, "No se pudo eliminar la imagen «node:22»: está en uso"); l == "" || strings.Count(l, "se pudo eliminar") != 1 {
		t.Errorf("the engine error should reach the status line once:\n%s", view(p))
	}
}

// pullingFake writes a few progress lines while "pulling".
type pullingFake struct {
	*dockertest.Fake
}

func (f pullingFake) PullImage(ctx context.Context, ref string, w io.Writer) error {
	fmt.Fprintf(w, "latest: Pulling from library/%s\n", ref)
	fmt.Fprint(w, "abc123: Downloading\r")
	return f.Fake.PullImage(ctx, ref, w)
}

func TestImagesTab_Pull(t *testing.T) {
	fake := imagesFixture()
	p := NewPanel(Deps{Svc: pullingFake{fake}, Refresh: time.Millisecond, Theme: tui.NewTheme("default", false)})
	t.Cleanup(p.Close)
	drain(t, p, p.Init())
	press(t, p, "2")

	// The commands returned while the prompt opens and while typing only
	// make the text cursor blink (each waits half a second), so they are
	// not run here; enter is pressed normally.
	p.Update(keyMsg("p"))
	if p.form == nil || !strings.Contains(view(p), "Imagen a descargar") {
		t.Fatalf("p should open the pull prompt:\n%s", view(p))
	}
	for _, r := range "nginx" {
		p.Update(keyMsg(string(r)))
	}
	press(t, p, "enter")
	if p.form != nil {
		t.Fatalf("the prompt should close after enter:\n%s", view(p))
	}
	if !contains(fake.CallLog(), "PullImage nginx") {
		t.Errorf("calls = %v, want PullImage nginx", fake.CallLog())
	}
	if !strings.Contains(view(p), "✓ Descargada nginx") {
		t.Errorf("status should report the pull (late progress lines must not overwrite it):\n%s", view(p))
	}
}

func TestImagesTab_PullProgressUpdatesStatus(t *testing.T) {
	p := imagesPanel(t, imagesFixture())
	p.pullGen, p.pulling = 7, true

	p.Update(pullLineMsg{gen: 7, line: "abc123: Downloading"})
	if !strings.Contains(view(p), "abc123: Downloading") {
		t.Errorf("progress should show in the status line:\n%s", view(p))
	}
	p.Update(pullLineMsg{gen: 6, line: "old: stale"})
	if strings.Contains(view(p), "old: stale") {
		t.Errorf("a line from an older pull must be ignored:\n%s", view(p))
	}
}

func TestLineWriter(t *testing.T) {
	ch := make(chan string, 8)
	w := &lineWriter{out: ch}
	fmt.Fprint(w, "uno\ndos\r")
	fmt.Fprint(w, "tr")
	fmt.Fprint(w, "es\n\n")
	close(ch)
	var got []string
	for l := range ch {
		got = append(got, l)
	}
	if want := []string{"uno", "dos", "tres"}; !reflect.DeepEqual(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// contains reports whether list has s.
func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
