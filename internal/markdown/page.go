package markdown

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"strings"
	"sync"
	"time"
)

//go:embed assets
var assets embed.FS

// generator marks the pages written by devutils, which it may replace
// without asking.
const generator = "devutils"

// PageOptions says how to present a converted document.
type PageOptions struct {
	// Delivery adds a header with the title, the author and the date.
	Delivery bool
	// Title, Author and Date replace those of the document.
	Title, Author, Date string
	// DefaultAuthor is used if neither Author nor the document name one.
	DefaultAuthor string
	// Today is the date shown if there is no other; zero means now.
	Today time.Time
	// Live makes a page of the live view; nil, one to send.
	Live *Live
}

// Live connects a page with the server of the live view.
type Live struct {
	EventsURL string // where it hears that the document changed
}

// author is the one the delivery header shows, or "".
func (o PageOptions) author(m Meta) string { return cmp.Or(o.Author, m.Author, o.DefaultAuthor) }

// date is the one the delivery header shows.
func (o PageOptions) date(m Meta) string {
	if d := cmp.Or(o.Date, m.Date); d != "" {
		return longDate(d)
	}
	today := o.Today
	if today.IsZero() {
		today = time.Now()
	}
	return longDate(today.Format(time.DateOnly))
}

var months = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio",
	"agosto", "septiembre", "octubre", "noviembre", "diciembre"}

// longDate writes 2026-12-22 as "22 de diciembre de 2026". Any other text is
// left as the author wrote it.
func longDate(s string) string {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%d de %s de %d", t.Day(), months[t.Month()-1], t.Year())
}

// tocFrom is how many headings make a table of contents worth its space.
const tocFrom = 3

var pageTemplate = template.Must(template.New("page.html").ParseFS(assets, "assets/page.html"))

// pageData is what the templates of assets/page.html show.
type pageData struct {
	Lang, Title, TitleID, Generator, CSP, Author, Date string

	Heading  template.HTML // the title in the header of a delivery
	Delivery bool
	CSS      template.CSS
	Body     template.HTML
	Contents []Heading
	Scripts  []template.JS
	Live     *Live
	Warnings []Warning // only shown in the live view
}

// contentData fills what changes when the document does.
func contentData(d Document, o PageOptions) pageData {
	data := pageData{
		Title: cmp.Or(o.Title, d.Meta.Title), Body: template.HTML(d.Body),
		Delivery: o.Delivery, Author: o.author(d.Meta), Date: o.date(d.Meta),
		Live: o.Live, Warnings: d.Warnings,
	}
	data.Heading = template.HTML(escape(data.Title))
	if o.Delivery && data.Title == d.h1Text {
		// All of it goes to the header: it may have a logo or a link.
		if _, inner, ok := strings.Cut(d.h1HTML, ">"); ok {
			data.Heading = template.HTML(strings.TrimSuffix(strings.TrimSpace(inner), "</h1>"))
		}
		data.Body = template.HTML(strings.Replace(d.Body, d.h1HTML, "", 1))
		data.TitleID = d.h1ID // links to that heading go to the header now
	}
	if len(d.Headings) >= tocFrom {
		data.Contents = d.Headings
	}
	return data
}

// CheckDelivery warns about a delivery that nobody signs.
func (d *Document) CheckDelivery(o PageOptions) {
	if o.Delivery && o.author(d.Meta) == "" {
		d.Warnings = append(d.Warnings, Warning{
			Type:    "author_missing",
			Message: "la entrega no lleva autor: usa --author o pon tu nombre en markdown.author, en la configuración",
		})
	}
}

// RenderPage wraps a document in a complete page with its styles and scripts
// inside, so it needs nothing else to be shown.
func RenderPage(d Document, o PageOptions) ([]byte, error) {
	data := contentData(d, o)
	data.Lang, data.Generator = cmp.Or(d.Meta.Lang, "es"), generator
	data.CSS = template.CSS(fontCSS() + codeCSS() + asset("style.css"))

	scripts := []string{asset("page.js")}
	if d.Diagrams > 0 {
		scripts = append(scripts, mermaidJS(), asset("diagrams.js"))
	}
	if o.Live != nil {
		scripts = append(scripts, asset("live.js"))
		data.CSS += template.CSS(asset("live.css"))
	}
	for _, s := range scripts {
		data.Scripts = append(data.Scripts, template.JS(s))
	}
	data.CSP = contentPolicy(scripts, o.Live != nil)

	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Part is what a page of the live view replaces when the document changes.
type Part struct {
	Title    string `json:"title"`
	Contents string `json:"contents"`
	Main     string `json:"main"`
	Warnings string `json:"warnings"`
	Diagrams int    `json:"diagrams"`
	Events   string `json:"events"` // as Live.EventsURL, for this content
}

// RenderPart renders only the content of a page.
func RenderPart(d Document, o PageOptions) (Part, error) {
	data := contentData(d, o)
	p := Part{Title: data.Title, Diagrams: d.Diagrams}
	if o.Live != nil {
		p.Events = o.Live.EventsURL
	}
	for name, out := range map[string]*string{"contents": &p.Contents, "main": &p.Main, "warnings": &p.Warnings} {
		var b strings.Builder
		if err := pageTemplate.ExecuteTemplate(&b, name, data); err != nil {
			return Part{}, err
		}
		*out = b.String()
	}
	return p, nil
}

// contentPolicy is the Content-Security-Policy of a page. It names each of
// our scripts by its hash, so the browser refuses any other: one written in
// the document, an onclick or a javascript: link.
//
// Only a page of the live view may connect to somewhere: to its own server.
func contentPolicy(scripts []string, live bool) string {
	hashes := make([]string, len(scripts))
	for i, s := range scripts {
		sum := sha256.Sum256([]byte(s))
		hashes[i] = "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	policy := []string{
		"default-src 'none'",
		"base-uri 'none'",
		"form-action 'none'",
		"img-src data: https: http:",
		"font-src data:",
		// Styles cannot run code, and tables and diagrams use inline ones.
		"style-src 'unsafe-inline'",
		"script-src " + strings.Join(hashes, " "),
	}
	if live {
		policy = append(policy, "connect-src 'self'")
	}
	return strings.Join(policy, "; ")
}

// asset returns an embedded file with LF line ends. Git may check the files
// out with CRLF on Windows, and browsers hash scripts as if they had LF.
func asset(name string) string {
	data, err := assets.ReadFile("assets/" + name)
	if err != nil {
		panic(err) // the file is part of the binary: only a typo gets here
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// fontCSS declares the fonts of the page, Source Serif 4 (SIL Open Font
// License), with their files inside. They only have Latin letters: any other
// character uses the next font of the list.
var fontCSS = sync.OnceValue(func() string {
	var b strings.Builder
	for _, f := range []struct{ file, style string }{
		{"source-serif-4.woff2", "normal"}, {"source-serif-4-italic.woff2", "italic"},
	} {
		data, err := assets.ReadFile("assets/fonts/" + f.file)
		if err != nil {
			panic(err) // the file is part of the binary
		}
		fmt.Fprintf(&b, "@font-face { font-family: \"Source Serif 4\"; font-style: %s; font-weight: 200 900; src: url(data:font/woff2;base64,%s) format(\"woff2\"); }\n",
			f.style, base64.StdEncoding.EncodeToString(data))
	}
	return b.String()
})
