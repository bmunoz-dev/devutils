package preview

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bmunoz-dev/devutils/internal/markdown"
)

// events connects to the events of page the way live.js does. The function
// it returns waits for the next one; "" means that the server closed.
func events(t *testing.T, address, page string) func() string {
	t.Helper()
	resp, err := http.Get(follow(t, address, page, `data-events="([^"]+)"`))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	found := make(chan string)
	go func() {
		defer close(found)
		for sc := bufio.NewScanner(resp.Body); sc.Scan(); {
			if name, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				found <- name
			}
		}
	}()
	return func() string {
		t.Helper()
		select {
		case e := <-found:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no event in 5 s")
			return ""
		}
	}
}

func TestWatch(t *testing.T) {
	repo, address := start(t, "# Uno\n\n![x](../img/x.png)\n", markdown.PageOptions{})
	doc := filepath.Join(repo, "docs/doc.md")
	_, page, _ := get(t, address)
	next := events(t, address, page)
	step := func(name, want string, change func()) {
		t.Helper()
		change()
		if e := next(); e != want {
			t.Fatalf("%s: event %q, want %q", name, e, want)
		}
	}
	step("save", "change", func() { write(t, doc, "# Dos dos\n\n![x](../img/x.png)\n") })
	// Many editors write another file and rename it over the document.
	step("replace", "change", func() {
		write(t, doc+".tmp", "# Tres tres tres\n\n![x](../img/x.png)\n")
		if err := os.Rename(doc+".tmp", doc); err != nil {
			t.Fatal(err)
		}
	})
	step("image", "change", func() { write(t, filepath.Join(repo, "img/x.png"), string(pngData)+"más") })
	step("delete", "gone", func() {
		if err := os.Remove(doc); err != nil {
			t.Fatal(err)
		}
	})
	step("create again", "change", func() { write(t, doc, "# Cuatro") })
}

// A change between loading the page and connecting must not be lost.
func TestWatch_ChangeBeforeConnecting(t *testing.T) {
	repo, address := start(t, "# Uno\n", markdown.PageOptions{})
	_, page, _ := get(t, address)
	write(t, filepath.Join(repo, "docs/doc.md"), "# Dos dos\n")
	if e := events(t, address, page)(); e != "change" {
		t.Errorf("event = %q", e)
	}
}

func TestWatch_StopsWithTheConnection(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.md"), "# A")
	src, err := markdown.OpenSource(filepath.Join(dir, "a.md"), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{Poll: poll})
	if err != nil {
		t.Fatal(err)
	}
	address := s.Open(src, markdown.PageOptions{})
	_, page, _ := get(t, address)
	resp, err := http.Get(follow(t, address, page, `data-events="([^"]+)"`))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a watcher", func() bool { return s.watchers.Load() == 1 })
	resp.Body.Close()
	waitFor(t, "no watchers", func() bool { return s.watchers.Load() == 0 })

	next := events(t, address, page)
	began := time.Now()
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	if e := next(); e != "" || time.Since(began) > time.Second {
		t.Errorf("closing took %v (event %q)", time.Since(began), e)
	}
	waitFor(t, "no watchers", func() bool { return s.watchers.Load() == 0 })
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(poll) {
		if time.Now().After(end) {
			t.Fatalf("still waiting for %s", what)
		}
	}
}

// Showing a new image adds a file to watch, which is not a change by itself:
// the page would be drawn twice for every such save.
func TestWatch_NewImageIsOneChange(t *testing.T) {
	repo, address := start(t, "# Uno\n", markdown.PageOptions{})
	doc := filepath.Join(repo, "docs/doc.md")
	_, page, _ := get(t, address)
	next := events(t, address, page)
	write(t, doc, "# Dos\n\n![x](../img/x.png)\n")
	if e := next(); e != "change" {
		t.Fatalf("event = %q", e)
	}
	get(t, address+"?part=1") // what the page does then
	time.Sleep(20 * poll)
	if err := os.Remove(doc); err != nil {
		t.Fatal(err)
	}
	if e := next(); e != "gone" {
		t.Errorf("event = %q, want gone: the image counted as a change", e)
	}
}

// A hidden tab disconnects and connects again when it is seen, with what the
// last ?part=1 gave it: that must tell apart "nothing new" from a change of
// the document or of an image.
func TestWatch_Reconnecting(t *testing.T) {
	repo, address := start(t, "# Uno\n\n![x](../img/x.png)\n", markdown.PageOptions{})
	part := func() string {
		_, body, _ := get(t, address+"?part=1")
		var p struct{ Events string }
		if err := json.Unmarshal([]byte(body), &p); err != nil || p.Events == "" {
			t.Fatalf("%v: %s", err, body)
		}
		return `data-events="` + p.Events + `"`
	}
	had := part()
	write(t, filepath.Join(repo, "img/x.png"), string(pngData)+"más")
	if e := events(t, address, had)(); e != "change" {
		t.Errorf("image changed meanwhile: event %q", e)
	}
	next := events(t, address, part())
	time.Sleep(20 * poll)
	if err := os.Remove(filepath.Join(repo, "docs/doc.md")); err != nil {
		t.Fatal(err)
	}
	if e := next(); e != "gone" {
		t.Errorf("nothing had changed, but the event is %q", e)
	}
}
