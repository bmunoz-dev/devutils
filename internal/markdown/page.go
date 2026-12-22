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

// RenderPage wraps a document in a complete page with its styles and scripts
// inside, so it needs nothing else to be shown.
func RenderPage(d Document, o PageOptions) ([]byte, error) {
	title := cmp.Or(o.Title, d.Meta.Title)
	data := struct {
		Lang, Title, TitleID, Generator, CSP, Author, Date string
		Delivery                                           bool
		CSS                                                template.CSS
		Body                                               template.HTML
		Contents                                           []Heading
		Scripts                                            []template.JS
	}{
		Lang: cmp.Or(d.Meta.Lang, "es"), Title: title, Generator: generator,
		Delivery: o.Delivery, Author: o.author(d.Meta), Date: o.date(d.Meta),
		CSS: template.CSS(fontCSS() + codeCSS() + asset("style.css")),
	}
	body := d.Body
	if o.Delivery && title == d.h1Text {
		body = strings.Replace(body, d.h1HTML, "", 1)
		data.TitleID = d.h1ID // links to that heading go to the header now
	}
	data.Body = template.HTML(body)
	if len(d.Headings) >= tocFrom {
		data.Contents = d.Headings
	}
	scripts := []string{asset("page.js")}
	if d.Diagrams > 0 {
		scripts = append(scripts, mermaidJS(), asset("diagrams.js"))
	}
	for _, s := range scripts {
		data.Scripts = append(data.Scripts, template.JS(s))
	}
	data.CSP = contentPolicy(scripts)

	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// contentPolicy is the Content-Security-Policy of a page. It names each of
// our scripts by its hash, so the browser refuses any other: one written in
// the document, an onclick or a javascript: link.
func contentPolicy(scripts []string) string {
	hashes := make([]string, len(scripts))
	for i, s := range scripts {
		sum := sha256.Sum256([]byte(s))
		hashes[i] = "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return strings.Join([]string{
		"default-src 'none'",
		"base-uri 'none'",
		"form-action 'none'",
		"img-src data: https: http:",
		"font-src data:",
		// Styles cannot run code, and tables and diagrams use inline ones.
		"style-src 'unsafe-inline'",
		"script-src " + strings.Join(hashes, " "),
	}, "; ")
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
