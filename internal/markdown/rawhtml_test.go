package markdown

import (
	"strings"
	"testing"
)

func TestRawHTML(t *testing.T) {
	for name, tc := range map[string]struct {
		src         string
		want, avoid []string
		warnings    string
	}{
		"kept":            {"<details>\n<summary>Ver</summary>\n\n**hola**\n\n</details>\n\nUno<br>dos <kbd>Ctrl</kbd>\n", []string{"<details>", "<summary>Ver</summary>", "<strong>hola</strong>", "</details>", "<br>", "<kbd>Ctrl</kbd>"}, nil, ""},
		"script":          {"<script>\nalert(1)\n</script>\n\nfin\n", []string{"fin"}, []string{"script", "alert"}, ""},
		"script in a div": {"<div><script src=\"x.js\"></script>hola</div>\n", []string{"<div>hola</div>"}, []string{"script"}, ""},
		"style":           {"<style>body{display:none}</style>\n\nfin\n", []string{"fin"}, []string{"display"}, ""},
		"iframe":          {"uno\n\n<iframe src=\"https://e.com\"></iframe>\n", nil, []string{"iframe"}, "html_dropped"},
		"video":           {"uno\n\n<video src=\"a.mp4\" controls></video>\n", nil, []string{"video"}, "html_dropped"},
		"page tags":       {"<meta http-equiv=\"refresh\" content=\"0;url=https://e.com\">\n<base href=\"https://e.com\">\n<link rel=\"stylesheet\" href=\"x\">\n", nil, []string{"<meta", "<base", "<link"}, ""},
		"form":            {"<form action=\"https://e.com\"><b>Nombre</b></form>\n", []string{"&lt;form action", "<b>Nombre</b>"}, []string{"<form"}, ""},
		"events":          {"<p onclick=\"x()\" ONLOAD='y()' align=\"center\">a</p>\n", []string{`<p align="center">a</p>`}, []string{"x()", "y()"}, ""},
		"cut tag":         {"<div\n\nonclick=x>\n", nil, []string{"<div"}, ""},
		"script link":     {"uno\n\n<a href=\"javascript:x()\">Ir</a>\n", []string{"<a>Ir</a>"}, []string{"javascript"}, "link_unsafe"},
		"svg":             {"<svg viewBox=\"0 0 1 1\"><path d=\"M0 0\"/></svg>\n", []string{`<svg viewBox="0 0 1 1"><path d="M0 0"/></svg>`}, nil, ""},
	} {
		assertBody(t, name, tc.src, tc.want, tc.avoid)
		if got := warningTypes(convert(t, tc.src).Warnings); got != tc.warnings {
			t.Errorf("%s: warnings %q, want %q", name, got, tc.warnings)
		}
	}
}

// An image written as HTML must reach the reader like any other.
func TestExport_RawHTML(t *testing.T) {
	page, ws := export(t, "<p align=\"center\">\n<img src=\"../img/x.png\" width=\"80\" srcset=\"../img/x.png 2x\">\n<img src=\"no.png\" alt=\"Logo <1>\">\n<a href=\"b.md\">Otro</a>\n</p>\n\nEn línea <img src=\"../img/x.png\">\n", PageOptions{})
	body := page[strings.Index(page, "<body"):]
	if n := strings.Count(body, `src="data:image/png;base64,`); n != 2 {
		t.Errorf("%d embedded images, want 2", n)
	}
	for _, s := range []string{`width="80"`, "Logo &lt;1&gt;", "<a>Otro</a>"} {
		if !strings.Contains(body, s) {
			t.Errorf("no %q", s)
		}
	}
	for _, s := range []string{"../img", "srcset", "b.md", "no.png"} {
		if strings.Contains(body, s) {
			t.Errorf("unwanted %q", s)
		}
	}
	if warningTypes(ws) != "image_missing link_local" || ws[0].Line != 3 || ws[1].Line != 4 {
		t.Errorf("warnings: %+v", ws)
	}
}

func TestRawHTML_InAHeading(t *testing.T) {
	d := convert(t, "## Uno <kbd>F1</kbd> <!-- x --> & [[Dos]]\n")
	if len(d.Headings) != 1 || d.Headings[0].Text != "Uno F1  & Dos" && d.Headings[0].Text != "Uno F1 & Dos" {
		t.Errorf("got %+v", d.Headings)
	}
	if !strings.Contains(d.Body, "<kbd>F1</kbd>") || !strings.Contains(d.Body, "&amp;") || strings.Contains(d.Body, "&amp;amp;") {
		t.Errorf("body: %s", d.Body)
	}
}
