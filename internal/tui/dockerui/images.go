package dockerui

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file holds the images tab: the list of local images, removing one
// and pulling a new one with its progress in the status line.

// untagged is how an image without tags is listed.
const untagged = "<none>"

// imageRow is one line of the images tab: one per tag, so an image with
// two tags shows twice (like `docker images`).
type imageRow struct {
	ref   string // "repo:tag", or untagged
	image docker.Image
}

// target is what to pass to RemoveImage: the tag (which removes the image
// when it is its last tag) or, for an untagged image, its ID.
func (r imageRow) target() string {
	if r.ref == untagged {
		return r.image.ID
	}
	return r.ref
}

// buildImageRows flattens the images, sorted by reference with the untagged
// ones last.
func buildImageRows(list []docker.Image) []imageRow {
	var rows []imageRow
	for _, im := range list {
		if len(im.Tags) == 0 {
			rows = append(rows, imageRow{ref: untagged, image: im})
		}
		for _, tag := range im.Tags {
			rows = append(rows, imageRow{ref: tag, image: im})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].ref == untagged, rows[j].ref == untagged
		if a != b {
			return b
		}
		return rows[i].ref < rows[j].ref
	})
	return rows
}

// loadImages lists the images in a command. The tab reloads when entered
// and after an action, not on every tick: images rarely change on their own.
func (p *Panel) loadImages() tea.Cmd {
	p.imagesGen++
	gen, ctx, svc := p.imagesGen, p.ctx, p.deps.Svc
	return func() tea.Msg {
		list, err := svc.ListImages(ctx)
		return imagesLoadedMsg{gen: gen, list: list, err: err}
	}
}

// onImagesLoaded applies a fresh image list, keeping the selected reference.
func (p *Panel) onImagesLoaded(msg imagesLoadedMsg) {
	if msg.gen != p.imagesGen {
		return
	}
	if msg.err != nil {
		p.status = status{text: capitalize(msg.err.Error()), err: true}
		return
	}
	prev, hadSel := p.selectedImage()
	p.imageRows, p.imagesLoaded = buildImageRows(msg.list), true
	if hadSel {
		for i, r := range p.imageRows {
			if r.ref == prev.ref && r.image.ID == prev.image.ID {
				p.imgCursor = i
				break
			}
		}
	}
	p.moveImage(0) // clamp to the new length
}

// selectedImage returns the image row under the cursor.
func (p *Panel) selectedImage() (imageRow, bool) {
	if p.imgCursor < 0 || p.imgCursor >= len(p.imageRows) {
		return imageRow{}, false
	}
	return p.imageRows[p.imgCursor], true
}

// moveImage shifts the image cursor by delta and keeps it on screen. The
// list has one header line above the rows.
func (p *Panel) moveImage(delta int) {
	p.imgCursor = min(max(p.imgCursor+delta, 0), max(len(p.imageRows)-1, 0))
	h := max(p.bodyHeight()-1, 1)
	switch {
	case p.imgCursor < p.imgOffset:
		p.imgOffset = p.imgCursor
	case p.imgCursor >= p.imgOffset+h:
		p.imgOffset = p.imgCursor - h + 1
	}
	p.imgOffset = max(min(p.imgOffset, len(p.imageRows)-h), 0)
}

// onImagesKey handles the keys of the images tab.
func (p *Panel) onImagesKey(k tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(k, p.keys.Up):
		p.moveImage(-1)
	case key.Matches(k, p.keys.Down):
		p.moveImage(1)
	case key.Matches(k, p.keys.Remove):
		if r, ok := p.selectedImage(); ok {
			p.askRemoveImage(r)
		}
	case key.Matches(k, p.keys.Pull):
		return p.askPull()
	}
	return nil
}

// askRemoveImage opens the removal confirmation (default answer: no). The
// removal is never forced: if a container uses the image, the engine
// refuses and its reason shows in the status line.
func (p *Panel) askRemoveImage(r imageRow) {
	body := []string{r.ref, "Tamaño: " + sizeText(r.image.Size)}
	if n := r.image.Containers; n > 0 {
		body = append(body, "", fmt.Sprintf("Está en uso por %s: el motor puede negarse a borrarla.", containersText(n)))
	}
	p.modal = &modal{
		confirm: components.NewConfirm("¿Eliminar la imagen?", body, true),
		onYes: func() tea.Cmd {
			return p.act("✓ Eliminada "+r.ref, "No se pudo eliminar "+r.ref,
				func() error { return p.deps.Svc.RemoveImage(p.ctx, r.target(), false) })
		},
	}
}

// containersText is "1 contenedor" or "N contenedores".
func containersText(n int64) string {
	if n == 1 {
		return "1 contenedor"
	}
	return fmt.Sprintf("%d contenedores", n)
}

// ---- pull ----

// askPull opens the prompt for the image to download.
func (p *Panel) askPull() tea.Cmd {
	if p.pulling {
		p.status = status{text: "Ya hay una descarga en curso"}
		return nil
	}
	ref := new(string)
	input := huh.NewInput().
		Title("Imagen a descargar").
		Placeholder("p. ej. nginx:latest").
		Value(ref).
		Validate(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errors.New("escribe el nombre de una imagen")
			}
			return nil
		})
	return p.openForm("Descargar imagen", huh.NewForm(huh.NewGroup(input)),
		func() tea.Cmd { return p.startPull(strings.TrimSpace(*ref)) },
		func() { p.status = status{text: "Descarga cancelada"} })
}

// pullLineBuffer is how many progress lines may wait for the UI; beyond
// that, lines are dropped (only the latest one matters).
const pullLineBuffer = 64

// startPull downloads ref in one command while another one relays its
// progress lines to the status line.
func (p *Panel) startPull(ref string) tea.Cmd {
	p.pullGen++
	p.pulling = true
	p.status = status{text: "Descargando " + ref + "…"}
	gen, ctx, svc := p.pullGen, p.ctx, p.deps.Svc
	lines := make(chan string, pullLineBuffer)
	pull := func() tea.Msg {
		w := &lineWriter{out: lines}
		err := svc.PullImage(ctx, ref, w)
		w.Flush()
		close(lines) // ends readPullLine
		return pullDoneMsg{gen: gen, ref: ref, err: err}
	}
	return tea.Batch(pull, readPullLine(gen, lines))
}

// readPullLine waits for the next progress line of pull gen.
func readPullLine(gen uint64, src <-chan string) tea.Cmd {
	return func() tea.Msg {
		line, ok := <-src
		if !ok {
			return nil
		}
		return pullLineMsg{gen: gen, line: line, src: src}
	}
}

// onPullLine shows a progress line and waits for the next one. Lines of an
// older pull, or arriving after the pull finished, are dropped so they do
// not overwrite the final status.
func (p *Panel) onPullLine(msg pullLineMsg) tea.Cmd {
	if msg.gen != p.pullGen || !p.pulling {
		return nil
	}
	p.status = status{text: msg.line}
	return readPullLine(msg.gen, msg.src)
}

// onPullDone reports the end of a pull and reloads the images.
func (p *Panel) onPullDone(msg pullDoneMsg) tea.Cmd {
	if msg.gen != p.pullGen {
		return nil
	}
	p.pulling = false
	if msg.err != nil {
		p.status = status{text: capitalize(msg.err.Error()), err: true}
	} else {
		p.status = status{text: "✓ Descargada " + msg.ref}
	}
	return p.loadImages()
}

// lineWriter is the io.Writer given to PullImage. It cuts what it gets
// into lines (at "\n" or "\r", since progress bars redraw with "\r") and
// sends every non-empty one to out without blocking: when the UI falls
// behind, lines are dropped instead of slowing the download.
type lineWriter struct {
	mu      sync.Mutex
	out     chan<- string
	partial []byte
}

func (w *lineWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range b {
		if c == '\n' || c == '\r' {
			w.send()
			continue
		}
		w.partial = append(w.partial, c)
	}
	return len(b), nil
}

// Flush sends the last line when it did not end in a newline.
func (w *lineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.send()
}

// send emits the pending line, if any. The caller holds w.mu.
func (w *lineWriter) send() {
	line := strings.TrimSpace(string(w.partial))
	w.partial = w.partial[:0]
	if line == "" {
		return
	}
	select {
	case w.out <- line:
	default: // the UI is behind: drop it
	}
}

// ---- view ----

// imagesBody renders the image table, with a header line.
func (p *Panel) imagesBody() []string {
	t := p.theme
	h := p.bodyHeight()
	lines := make([]string, 0, h)
	// Columns: reference (what is left), size, created date, use.
	refW := max(p.width-2-10-2-10-2-16, 12)
	row := func(ref, size, created, use string) string {
		return fmt.Sprintf(" %-*s  %10s  %-10s  %s", refW, fit(ref, refW), size, created, use)
	}
	lines = append(lines, t.Muted.Render(fit(row("REPOSITORIO:TAG", "TAMAÑO", "CREADA", "EN USO"), p.width)))
	switch {
	case !p.imagesLoaded:
		lines = append(lines, t.Dim.Render(fit(" Cargando imágenes…", p.width)))
	case len(p.imageRows) == 0:
		lines = append(lines, t.Dim.Render(fit(" No hay imágenes.", p.width)))
	}
	for i := p.imgOffset; i < len(p.imageRows) && len(lines) < h; i++ {
		r := p.imageRows[i]
		use := "no"
		if n := r.image.Containers; n > 0 {
			use = containersText(n)
		}
		created := ""
		if !r.image.Created.IsZero() {
			created = r.image.Created.Format("2006-01-02")
		}
		text := fit(row(r.ref, sizeText(r.image.Size), created, use), p.width)
		switch {
		case i == p.imgCursor:
			text = t.Selected.Render(text)
		case r.ref == untagged:
			text = t.Dim.Render(text)
		}
		lines = append(lines, text)
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}
