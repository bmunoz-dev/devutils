package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/exitcode"
)

func withImages(h *harness) {
	h.svc.Images = []docker.Image{
		{ID: "sha256:0123456789abcdef", Tags: []string{"app:1", "app:latest"}, Size: 100 << 20,
			Created: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), Containers: 1},
		{ID: "sha256:fedcba9876543210", Size: 5 << 20, Created: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), Dangling: true},
	}
}

func TestImages_Human(t *testing.T) {
	h := newHarness(t)
	withImages(h)
	if err := h.run("docker", "images"); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "images", h.out.String())
}

func TestImages_JSONEmptyIsArray(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "images", "--json"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(h.out.String()); got != "[]" {
		t.Errorf("stdout = %q, want []", got)
	}
}

func TestImages_JSONTagsNeverNull(t *testing.T) {
	h := newHarness(t)
	withImages(h)
	if err := h.run("docker", "images", "--json"); err != nil {
		t.Fatal(err)
	}
	var raw []map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw[1]["tags"] == nil {
		t.Errorf("tags is null: %v", raw[1])
	}
}

func TestImagesRm_NeedsYesNoTTY(t *testing.T) {
	h := newHarness(t)
	err := h.run("docker", "images", "rm", "app:1")
	if exitcode.Code(err) != 2 || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("Code = %d, err = %v", exitcode.Code(err), err)
	}
	if len(h.svc.CallLog()) != 0 {
		t.Errorf("calls = %v", h.svc.CallLog())
	}
}

func TestImagesRm_Yes(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "images", "rm", "--yes", "app:1", "abc123"); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(h.svc.CallLog(), "|")
	if got != "RemoveImage app:1|RemoveImage abc123" {
		t.Errorf("calls = %s", got)
	}
	if !strings.Contains(h.errBuf.String(), "✓ eliminada app:1") {
		t.Errorf("stderr = %q", h.errBuf)
	}
}

// Before confirming, rm lists each reference with the space it frees, and
// says when a reference matches nothing or is only one of several tags.
func TestImagesRm_ShowsSizes(t *testing.T) {
	h := newHarness(t)
	withImages(h)
	if err := h.run("docker", "images", "rm", "--yes", "app:1", "fedcba98", "zzz"); err != nil {
		t.Fatal(err)
	}
	stderr := h.errBuf.String()
	for _, want := range []string{
		"app:1  0B (también se llama app:latest: solo se quita esta etiqueta)",
		"fedcba98  5MiB",
		"zzz  (no encontrada)",
		"Se liberarán ~5MiB",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
}

func TestImagesPull(t *testing.T) {
	h := newHarness(t)
	if err := h.run("docker", "images", "pull", "alpine:3"); err != nil {
		t.Fatal(err)
	}
	if got := h.svc.CallLog(); len(got) != 1 || got[0] != "PullImage alpine:3" {
		t.Errorf("calls = %v", got)
	}
	if !strings.Contains(h.errBuf.String(), "✓ descargada alpine:3") || h.out.Len() != 0 {
		t.Errorf("stderr = %q stdout = %q", h.errBuf, h.out)
	}
}

// The Engine's error already names the image; the CLI must not prefix it again.
func TestImagesPull_ErrorNotDoubled(t *testing.T) {
	h := newHarness(t)
	engineErr := fmt.Errorf("no se pudo descargar «alpine:3»: %w", errors.New("sin red"))
	h.svc.Errs = map[string]error{"PullImage": engineErr}
	err := h.run("docker", "images", "pull", "alpine:3")
	if err == nil || err.Error() != engineErr.Error() {
		t.Errorf("err = %v, want %v", err, engineErr)
	}
}
