package preview

import (
	"fmt"
	"hash/fnv"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bmunoz-dev/devutils/internal/markdown"
)

// Changes are found by looking at the date and size of the files every
// moment. The notifications of the system would be quicker, but they follow
// a file and not its name, and many editors save by putting a new file in
// place of the old one. Looking at a few files costs nothing.

// gone is the version of a document that does not exist.
const gone = ""

// fileVersion changes when the file does; it is gone if there is no file.
func fileVersion(dir, file string) string {
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file)))
	if err != nil {
		return gone
	}
	return fmt.Sprintf("%x-%x", info.ModTime().UnixNano(), info.Size())
}

// versions returns the version of the document and of each image it showed
// the last time, by path.
func (s *Server) versions(n int, src markdown.Source) map[string]string {
	s.mu.Lock()
	images := s.roots[n].images[src.Path]
	s.mu.Unlock()
	out := map[string]string{src.Path: fileVersion(src.Root, src.Path)}
	for image := range images {
		out[image] = fileVersion(src.Root, image)
	}
	return out
}

// encodeVersions writes, for the address of the events, which version of the
// document and of its images a page has.
func encodeVersions(document string, images map[string]string) string {
	return document + "," + imagesVersion(images)
}

func imagesVersion(images map[string]string) string {
	h := fnv.New64a()
	for _, image := range slices.Sorted(maps.Keys(images)) {
		fmt.Fprintf(h, "%s\x00%s\x00", image, images[image])
	}
	return fmt.Sprintf("%x", h.Sum64())
}

// decodeVersions returns what a page that connects has. If its images are
// not the ones of the last conversion, it counts as having none of them right.
func (s *Server) decodeVersions(n int, src markdown.Source, encoded string) map[string]string {
	document, images, _ := strings.Cut(encoded, ",")
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{src.Path: document}
	last := s.roots[n].images[src.Path]
	same := imagesVersion(last) == images
	for image, version := range last {
		if out[image] = version; !same {
			out[image] = "?"
		}
	}
	return out
}

// changed tells whether a file that was already being watched is different.
// One that is only in now is an image that the document has just added: the
// page already shows it.
func changed(told, now map[string]string) bool {
	for file, version := range now {
		if before, ok := told[file]; ok && before != version {
			return true
		}
	}
	return false
}

// serveEvents tells a page about the changes of its document, as server-sent
// events: "change", or "gone" if the file disappears. The page says which
// version it has, so nothing is lost between loading it and connecting.
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request, n int, src markdown.Source) {
	s.watchers.Add(1)
	defer s.watchers.Add(-1)
	out := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	if out.Flush() != nil {
		return
	}
	tick := time.NewTicker(s.poll)
	defer tick.Stop()

	told := s.decodeVersions(n, src, r.URL.Query().Get("events"))
	seen := told
	for {
		select {
		case <-r.Context().Done(): // the page or the server closed
			return
		case <-tick.C:
		}
		now := s.versions(n, src)
		// A file being written passes through several versions, even through
		// being empty: wait until two looks in a row agree.
		settled := maps.Equal(now, seen)
		seen = now
		if !settled {
			continue
		}
		tell := changed(told, now)
		told = now
		if !tell {
			continue
		}
		event := "change"
		if now[src.Path] == gone {
			event = "gone"
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata:\n\n", event); err != nil || out.Flush() != nil {
			return
		}
	}
}
