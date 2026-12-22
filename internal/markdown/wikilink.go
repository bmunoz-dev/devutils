package markdown

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/yuin/goldmark/ast"
	"go.abhg.dev/goldmark/wikilink"
)

// imageSize is what Obsidian accepts instead of a text in ![[foto.png|300]].
var imageSize = regexp.MustCompile(`^(\d+)(?:x(\d+))?$`)

// convertWikilinks turns [[note]] and ![[image]] into ordinary links and
// images, which resolveRefs treats later like the rest.
func (d *Document) convertWikilinks(root ast.Node, src []byte, o Options) {
	for n := range nodes[*wikilink.Node](root) {
		label := plainText(n, src)
		// In a table the "|" is written "\|", and the "\" stays.
		target := strings.TrimSpace(strings.TrimSuffix(string(n.Target), `\`))
		fragment := strings.TrimSuffix(string(n.Fragment), `\`)
		switch {
		// [[ -f x ]] is a condition of the shell, not a link.
		case strings.HasPrefix(string(n.Target), " "):
			replaceWithText(n, wikiSource(n, src))
		case target == "":
			d.wikiLink(n, "", fragment, label)
		case n.Embed && !isNote(target):
			d.wikiImage(n, src, target, label, o)
		case n.Embed:
			d.wikiWarn(n, src, "embed_note", fmt.Sprintf("la nota «%s» no se incluyó: solo se incrustan imágenes", target))
			replaceWithText(n, label)
		default:
			file, ok := findWiki(o, target)
			if !ok {
				d.wikiWarn(n, src, "link_missing", "no se encontró la nota "+quoteWiki(target))
				replaceWithText(n, label)
				continue
			}
			d.wikiLink(n, "/"+file, fragment, label)
		}
	}
}

// wikiSource is n as it was written. The parser only keeps the position of
// the label, so the start is counted back from there.
func wikiSource(n *wikilink.Node, src []byte) string {
	label := n.FirstChild().(*ast.Text).Segment
	start := label.Start
	if src[start-1] == '|' {
		start -= 1 + len(n.Fragment)
		if src[start-1] == '#' {
			start--
		}
		start -= len(n.Target)
	}
	start -= len("[[")
	if n.Embed {
		start -= len("!")
	}
	// In a table every "|" is written "\|".
	return strings.ReplaceAll(string(src[start:label.Stop+len("]]")]), `\|`, "|")
}

func findWiki(o Options, name string) (string, bool) {
	if o.Wiki == nil {
		return "", false
	}
	return o.Wiki(name)
}

// isNote tells a note from an image or any other attachment by its name.
func isNote(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".bmp":
		return false
	}
	return true
}

func (d *Document) wikiWarn(n ast.Node, src []byte, kind, message string) {
	d.Warnings = append(d.Warnings, Warning{Type: kind, Message: message, Line: lineOf(n, src)})
}

// quoteWiki quotes the name of something that was not found. It may be in a
// folder that is not searched.
func quoteWiki(name string) string {
	if strings.Contains(name, "/") {
		return "«" + name + "»"
	}
	return "«" + name + "»; si está en una carpeta oculta o de resultados, como build, escribe su ruta"
}

func replaceWithText(n ast.Node, text string) {
	n.Parent().ReplaceChild(n.Parent(), n, textNode(text))
}

// wikiLink replaces n with a link to file, or to a section of this same
// document if file is empty. The path begins with "/": it goes from the root.
func (d *Document) wikiLink(n *wikilink.Node, file, fragment, label string) {
	link := ast.NewLink()
	link.Destination = []byte(file)
	if fragment != "" {
		link.Destination = []byte(file + "#" + slug(fragment))
		// Without a text of its own, [[note#Part]] reads "note > Part".
		if label == string(n.Target)+"#"+fragment {
			label = strings.TrimPrefix(string(n.Target)+" > "+fragment, " > ")
		}
	}
	link.AppendChild(link, textNode(label))
	n.Parent().ReplaceChild(n.Parent(), n, link)
}

func (d *Document) wikiImage(n *wikilink.Node, src []byte, target, label string, o Options) {
	file, ok := findWiki(o, target)
	if !ok {
		d.wikiWarn(n, src, "image_missing", "no se encontró la imagen "+quoteWiki(target))
		replaceWithText(n, target)
		return
	}
	link := ast.NewLink()
	link.Destination = []byte("/" + file)
	img := ast.NewImage(link)
	if m := imageSize.FindStringSubmatch(label); m != nil {
		label = target
		img.SetAttributeString("width", []byte(m[1]))
		if m[2] != "" {
			img.SetAttributeString("height", []byte(m[2]))
			if ratio := aspectRatio(m[1], m[2]); ratio != "" {
				img.SetAttributeString("style", []byte(ratio))
			}
		}
	}
	img.AppendChild(img, textNode(label))
	n.Parent().ReplaceChild(n.Parent(), n, img)
}

// NewWikiIndex returns the function that finds notes and attachments by name
// under the root of s, for Options.Wiki. Obsidian writes only the name, so
// the whole folder has to be walked; that happens on the first search, and
// never for a document without wikilinks.
//
// Some folders are not walked (see skipDir). What is there is found by its
// path from the root, or by its name from a document beside it.
func NewWikiIndex(s Source) func(name string) (path string, ok bool) {
	index := sync.OnceValue(func() map[string][]string { return indexNames(s.Root) })
	resolve := func(ref string) (string, bool) {
		for _, ext := range []string{"", ".md", ".markdown"} {
			if file, err := s.Resolve(ref + ext); err == nil {
				return file, true
			}
		}
		return "", false
	}
	return func(name string) (string, bool) {
		switch full := filepath.ToSlash(name); {
		case strings.HasPrefix(full, "./") || strings.HasPrefix(full, "../"):
			return resolve(name)
		case strings.Contains(full, "/"):
			if file, ok := resolve("/" + strings.TrimPrefix(full, "/")); ok {
				return file, true
			}
		}
		want := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(name), "/"))
		best := ""
		for _, p := range index()[path.Base(want)] {
			lower := strings.ToLower(p)
			// "folder/note" must match the folder too.
			if !hasPathSuffix(lower, want) && !hasPathSuffix(strings.TrimSuffix(lower, path.Ext(lower)), want) {
				continue
			}
			if best == "" || len(p) < len(best) || (len(p) == len(best) && p < best) {
				best = p
			}
		}
		if best == "" {
			return resolve(name)
		}
		return best, true
	}
}

func hasPathSuffix(p, suffix string) bool { return p == suffix || strings.HasSuffix(p, "/"+suffix) }

// indexNames lists the files under root by name, in lower case. Notes are
// also listed without their extension.
func indexNames(root string) map[string][]string {
	index := map[string][]string{}
	_ = filepath.WalkDir(root, func(file string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil // a folder that cannot be read has nothing to offer
		}
		if e.IsDir() {
			if file != root && skipDir(e.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, ok := within(root, file)
		if !ok {
			return nil
		}
		name := strings.ToLower(e.Name())
		index[name] = append(index[name], rel)
		if IsMarkdown(name) {
			short := strings.TrimSuffix(name, path.Ext(name))
			index[short] = append(index[short], rel)
		}
		return nil
	})
	return index
}

// skipDir tells the folders that never have documents of the user: hidden
// ones, dependencies and build output.
func skipDir(name string) bool {
	switch name {
	case "node_modules", "vendor", "dist", "build", "target", "__pycache__":
		return true
	}
	return strings.HasPrefix(name, ".")
}

// IsMarkdown tells whether name is that of a Markdown document.
func IsMarkdown(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".md" || ext == ".markdown"
}
