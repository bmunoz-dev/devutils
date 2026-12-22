// Package preview shows Markdown documents in the browser and keeps the page
// up to date while they are edited.
//
// It is a web server that only this computer can reach. The pages come from
// the same conversion as the exported ones; see Server.render for what
// differs.
package preview

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bmunoz-dev/devutils/internal/markdown"
)

// Config tunes a Server.
type Config struct {
	// Poll is how often the open documents are checked; zero means 300 ms.
	Poll time.Duration
}

// Server shows the documents given to Open and those they link to.
//
// Addresses are /<key>/<n>/<path>: key is random, so that other programs and
// web pages cannot guess an address; n is the root of the document, because
// documents of several folders can be open at once; and path goes from that
// root, so relative links work by themselves.
type Server struct {
	poll     time.Duration
	key      string
	host     string // 127.0.0.1:port
	http     *http.Server
	watchers atomic.Int32 // pages listening for changes

	mu    sync.Mutex
	roots []*root
}

// root is a folder with open documents. mu of Server protects its maps.
type root struct {
	dir    string
	opened map[string]markdown.PageOptions // by path; the options given to Open
	images map[string]map[string]string    // the images each document showed last, and their versions then
}

// New starts a server on a free port of 127.0.0.1.
func New(c Config) (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("no se pudo iniciar la vista: %w", err)
	}
	key := make([]byte, 16)
	_, _ = rand.Read(key) // it never fails since Go 1.24
	s := &Server{poll: c.Poll, key: hex.EncodeToString(key), host: l.Addr().String()}
	if s.poll <= 0 {
		s.poll = 300 * time.Millisecond
	}
	s.http = &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.http.Serve(l) }() // it ends with Close
	return s, nil
}

// Close stops the server and its connections. The pages stay as they were.
func (s *Server) Close() error { return s.http.Close() }

// Open makes a document available and returns its address.
func (s *Server) Open(src markdown.Source, p markdown.PageOptions) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for n < len(s.roots) && s.roots[n].dir != src.Root {
		n++
	}
	if n == len(s.roots) {
		s.roots = append(s.roots, &root{
			dir: src.Root, opened: map[string]markdown.PageOptions{}, images: map[string]map[string]string{},
		})
	}
	s.roots[n].opened[src.Path] = p
	return "http://" + s.host + s.address(n, src.Path)
}

// address is the path of a file in the server.
func (s *Server) address(n int, file string) string {
	return (&url.URL{Path: fmt.Sprintf("/%s/%d/%s", s.key, n, file)}).EscapedPath()
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Host != s.host:
		// A web page can make its own domain point to 127.0.0.1 and read our
		// answers from the browser. It cannot fake the Host.
		http.Error(w, "origen no permitido", http.StatusForbidden)
		return
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		http.Error(w, "método no permitido", http.StatusMethodNotAllowed)
		return
	}
	n, src, ok := s.locate(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch {
	case !s.isDocument(n, src.Path):
		s.serveImage(w, r, src)
	case r.URL.Query().Has("events"):
		s.serveEvents(w, r, n, src)
	default:
		s.serveDocument(w, r, n, src)
	}
}

// locate turns the path of a request into a file of an open root. Source
// makes sure later that the file does not leave the root.
func (s *Server) locate(p string) (int, markdown.Source, bool) {
	parts := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 3)
	if len(parts) != 3 || subtle.ConstantTimeCompare([]byte(parts[0]), []byte(s.key)) != 1 {
		return 0, markdown.Source{}, false
	}
	n, err := strconv.Atoi(parts[1])
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil || n < 0 || n >= len(s.roots) || !filepath.IsLocal(filepath.FromSlash(parts[2])) {
		return 0, markdown.Source{}, false
	}
	return n, markdown.Source{Root: s.roots[n].dir, Path: path.Clean(parts[2])}, true
}

// isDocument tells whether a file is shown as a page. A document opened by
// the user is one whatever its name.
func (s *Server) isDocument(n int, file string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, opened := s.roots[n].opened[file]
	return opened || markdown.IsMarkdown(file)
}

func (s *Server) serveImage(w http.ResponseWriter, r *http.Request, src markdown.Source) {
	pic, warning := src.Image("/" + src.Path) // from the root
	if warning != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", pic.MIME)
	// An SVG opened by itself is a document, and could run scripts.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	_, _ = w.Write(pic.Data)
}

func (s *Server) serveDocument(w http.ResponseWriter, r *http.Request, n int, src markdown.Source) {
	// Taken before reading: if the document changes meanwhile, the page
	// finds out as soon as it connects.
	version := fileVersion(src.Root, src.Path)
	doc, options, images, err := s.convert(n, src)
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		// The page keeps listening, so it recovers when the file is fixed.
		doc = markdown.Document{
			Meta: markdown.Meta{Title: path.Base(src.Path)},
			Body: "<p>No se pudo convertir el documento: " + html.EscapeString(err.Error()) + "</p>\n",
		}
	}
	options.Live = &markdown.Live{EventsURL: "?events=" + url.QueryEscape(encodeVersions(version, images))}
	if r.URL.Query().Has("part") {
		part, err := markdown.RenderPart(doc, options)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(part)
		return
	}
	page, err := markdown.RenderPage(doc, options)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

// convert converts a document for the browser. Unlike in an exported page,
// images are asked to this server, and links to other documents open them.
// It also returns the version of every image, by path. Those that could not be
// shown are there too, and the documents of the links that lead nowhere, with every path they may have: when the file appears,
// or is fixed, the page has to change.
func (s *Server) convert(n int, src markdown.Source) (markdown.Document, markdown.PageOptions, map[string]string, error) {
	s.mu.Lock()
	options := s.roots[n].opened[src.Path]
	s.mu.Unlock()

	// A document linked from another is resolved like any reference, which
	// refuses links that leave the root.
	if _, err := src.Resolve("/" + src.Path); err != nil {
		return markdown.Document{}, options, nil, fs.ErrNotExist
	}
	data, err := src.ReadFile(src.Path)
	if err != nil {
		return markdown.Document{}, options, nil, err
	}
	images := map[string]string{}
	// The versions are taken before looking for the file, so one that is
	// created right after is a change.
	candidates := func(refs ...string) map[string]string {
		out := map[string]string{}
		for _, ref := range refs {
			for _, file := range src.Candidates(ref) {
				out[file] = fileVersion(src.Root, file)
			}
		}
		return out
	}
	findWiki := markdown.NewWikiIndex(src) // a new one, to find the notes created since
	doc, err := markdown.Convert(data, markdown.Options{
		Name: path.Base(src.Path),
		Wiki: func(name string) (string, bool) {
			// It could appear in any folder; these are the usual ones.
			missing := candidates(name, "/"+name, name+".md", "/"+name+".md", name+".markdown", "/"+name+".markdown")
			file, ok := findWiki(name)
			if !ok {
				maps.Copy(images, missing)
			}
			return file, ok
		},
		Image: func(ref string) markdown.Ref {
			missing, shown := candidates(ref), false
			defer func() {
				if !shown {
					maps.Copy(images, missing)
				}
			}()
			return src.ResolveImage(ref, func(p markdown.Picture) string {
				shown = true
				images[p.Path] = fileVersion(src.Root, p.Path)
				// The version makes the browser ask again for an image that
				// changed; the address alone would show the old one.
				return s.address(n, p.Path) + "?v=" + url.QueryEscape(images[p.Path])
			})
		},
		Link: func(ref string) markdown.Ref {
			missing := candidates(ref)
			answer := s.link(n, src, ref)
			if answer.Warning != nil && answer.Warning.Type == "link_missing" {
				maps.Copy(images, missing)
			}
			return answer
		},
	})
	if err != nil {
		images = nil
	}
	s.mu.Lock()
	s.roots[n].images[src.Path] = images
	s.mu.Unlock()
	if err != nil {
		return doc, options, nil, err
	}
	doc.CheckDelivery(options)
	return doc, options, images, nil
}

// link answers where a link to a local file goes.
func (s *Server) link(n int, src markdown.Source, ref string) markdown.Ref {
	file, err := src.Resolve(ref)
	switch {
	case err != nil:
		return markdown.Ref{Warning: &markdown.Warning{Type: "link_missing", Message: fmt.Sprintf("no se encontró «%s»", ref)}}
	case !markdown.IsMarkdown(file):
		return markdown.Ref{Warning: &markdown.Warning{Type: "link_local", Message: fmt.Sprintf("«%s» no es un documento Markdown y no se puede abrir aquí", ref)}}
	}
	address := s.address(n, file)
	if _, fragment, ok := strings.Cut(ref, "#"); ok {
		address += "#" + fragment
	}
	return markdown.Ref{URL: address}
}
