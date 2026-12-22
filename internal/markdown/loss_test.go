package markdown

import (
	"path/filepath"
	"strings"
	"testing"
)

// Nothing the author wrote may disappear, or be shown against their will,
// without a warning. Every case here did once.
func TestNothingIsLostInSilence(t *testing.T) {
	const f = "```"
	for name, tc := range map[string]struct {
		src         string
		want, avoid []string
		warnings    string
	}{
		"text between comments":      {"%%nota a%% VISIBLE %%nota b%%\n", []string{"VISIBLE"}, []string{"nota"}, ""},
		"percentage after a comment": {"%%nota%% El plazo sube 10%% cada mes.\n", []string{"El plazo sube 10%% cada mes."}, []string{"nota"}, ""},
		"mark inside a diagram": {"%% sin cerrar\n\nPARRAFO\n\n" + f + "mermaid\ngraph TD\n%% nodo\nA-->B\n" + f + "\n\nFIN\n",
			[]string{"<p>PARRAFO</p>", "%% nodo", `class="diagram"`, "<p>FIN</p>"}, nil, "comment_visible"},
		"open in a quote":          {"> %% pendiente\n> CITA-UNO\n> CITA-DOS\n\n%%x%%\n", []string{"CITA-UNO", "CITA-DOS"}, []string{"%%x"}, "comment_visible"},
		"open in a list":           {"- %% pendiente\n  UNO\n  DOS\n\n%%x%%\n", []string{"UNO", "DOS"}, []string{"%%x"}, "comment_visible"},
		"closed in a quote":        {"> %%\n> SECRETO\n> %%\n>\n> dos\n", []string{"dos"}, []string{"SECRETO", "%%"}, ""},
		"open before another":      {"%% abierto\n\nTEXTO\n\n%%cerrado%%\n", []string{"abierto", "<p>TEXTO</p>"}, []string{"cerrado"}, "comment_visible"},
		"comment with code inside": {"%%\nSECRETO\n\n" + f + "\n%% x\n" + f + "\n\nSECRETO 2026%%\n\ndos\n", []string{"<p>dos</p>"}, []string{"SECRETO"}, ""},
		"comment on two blocks":    {"Texto %%nota\n\nsigue%%\n", []string{"nota", "sigue"}, nil, "comment_visible"},
		"comment after a letter":   {"palabra%%nota%%\n", []string{"palabra%%nota%%"}, nil, "comment_visible"},
		"html comment on two":      {"**Texto** <!-- nota\n\nsigue -->\n", []string{"nota", "sigue"}, nil, "comment_visible"},
		"html comment never ends":  {"<!-- nota\n\n# TITULO\n", []string{"TITULO"}, nil, "comment_visible"},
		"html comment as code":     {"`<!--` y \\<!-- y %%x%%\n", []string{"&lt;!--"}, nil, ""},

		"placeholders":     {"Usa List<String> y el <archivo> de <path>\n", []string{"List&lt;String&gt; y el &lt;archivo&gt; de &lt;path&gt;"}, nil, ""},
		"form controls":    {"Un <select> y un <textarea> y un <dialog>\n\nFIN\n", []string{"&lt;select&gt;", "&lt;textarea&gt;", "&lt;dialog&gt;", "<p>FIN</p>"}, nil, ""},
		"tags as words":    {"El <title>, el <body>, un <details>, un <table> y un <img>\n", []string{"&lt;title&gt;", "&lt;body&gt;", "&lt;details&gt;", "&lt;table&gt;", "&lt;img&gt;"}, nil, ""},
		"tag in a heading": {"## Usar <archivo>\n", []string{`id="usar-archivo"`, "Usar &lt;archivo&gt;"}, nil, ""},
		"open script":      {"# T\n\n<script> se pone al final.\n\nFIN\n", []string{"&lt;script&gt; se pone al final.", "FIN"}, nil, "html_open"},
		"script as a word": {"Un <script> no se ejecuta.\n", []string{"&lt;script&gt; no se ejecuta"}, nil, ""},
		"php and doctype":  {"Con <?php x ?> y <!DOCTYPE html>\n", []string{"&lt;?php x ?&gt;", "&lt;!DOCTYPE html&gt;"}, nil, ""},

		"closed only in code": {"Usa `</details>` para cerrar.\n\nEl <details> se pliega\n\ntexto\n",
			[]string{"El &lt;details&gt; se pliega", "<code>&lt;/details&gt;</code>"}, []string{"<details>"}, ""},
		"mention and a real one": {"El <details> se pliega\n\n<details>\n<summary>S</summary>\n\ndentro\n\n</details>\n\nUsa </details> al final\n",
			[]string{"El &lt;details&gt; se pliega", "<details>\n<summary>S</summary>", "<p>dentro</p>\n</details>", "Usa &lt;/details&gt; al final"}, nil, ""},
		"mention inside a real one": {"<details>\n<summary>S</summary>\n\nEl <details> se pliega\n\n</details>\n",
			[]string{"<details>\n<summary>S</summary>", "El &lt;details&gt; se pliega", "</details>"}, nil, ""},
		"closed in the last paragraph": {"<details><summary>S</summary>\n\ndentro </details>\n", []string{"<details><summary>S</summary>", "dentro </details>"}, nil, ""},
		"closed in a hidden comment":   {"<details> sin cerrar\n\n<!-- x\n\n</details>\n\n-->\n\nFIN\n", []string{"&lt;details&gt; sin cerrar", "FIN"}, []string{"x"}, ""},

		"shell conditions": {"if [[ -f a || -f b ]]; then [[ $x == a | $y ]] o ![[ a#b ]]\n",
			[]string{"if [[ -f a || -f b ]]; then [[ $x == a | $y ]] o ![[ a#b ]]"}, nil, ""},
		"shell condition in a table": {"| a |\n|---|\n| [[ a \\|\\| b#c ]] |\n", []string{"[[ a || b#c ]]"}, nil, ""},

		"comment in html":            {"<div>\n%% SECRETO %%\nuno %%SECRETO%% dos\n</div>\n", []string{"<div>", "uno  dos"}, []string{"SECRETO", "%%"}, ""},
		"unclear comments in html":   {"<div>\n%% <b>nota</b> %%\n</div>\n\n<div>\npalabra%%nota%%\n</div>\n", []string{"nota"}, nil, "comment_visible comment_visible"},
		"percentages in html":        {"<div>\n100%% y 200%%, sube 10%% ya\n</div>\n\n<pre>\n%% nodo %%\n</pre>\n", []string{"100%% y 200%%", "%% nodo %%"}, nil, ""},
		"comment after a digit":      {"Precio 100%%revisar con Ana%% listo.\n", []string{"100%%revisar"}, nil, "comment_visible"},
		"it ends in a digit too":     {"Precio 100%%desde 2026%% listo.\n", []string{"100%%desde"}, nil, "comment_visible"},
		"percentages":                {"Pasa de 100%% a 200%%, y 10%%, 20%%.\n", []string{"100%% a 200%%"}, nil, ""},
		"comment after a percentage": {"100%% seguro %%nota%% fin\n", []string{"100%% seguro"}, []string{"nota"}, ""},

		"parts of an svg": {"<svg viewBox=\"0 0 9 9\"><title>T</title><defs><g id=\"k\"/><filter id=\"f\"><feGaussianBlur stdDeviation=\"2\"/></filter></defs><use href=\"#k\"/><use xlink:href=\"#k\"/><g style=\"fill:url(#k)\"/></svg>\n",
			[]string{"<title>T</title>", `<use href="#k"/>`, `<use xlink:href="#k"/>`, `<feGaussianBlur stdDeviation="2"/>`, `style="fill:url(#k)"`}, []string{"&lt;"}, ""},
		"what an svg loses": {"<svg>\n<style>g{fill:red}</style><image href=\"x.png\"/><use href=\"https://e.com/x#k\"/><animate/><metadata><rdf:RDF/></metadata>\n<g/></svg>\n",
			[]string{"<g/></svg>"}, []string{"&lt;", "e.com", "x.png"}, "html_dropped html_dropped html_dropped html_dropped"},

		"tag hidden in a title": {"<svg><desc><title><b title=\"</title><meta http-equiv=refresh content='0;url=https://e.com'>\">x</b></svg> y</title></desc></svg> FIN\n",
			[]string{"<title>&lt;b title=&quot;", "x&lt;/b&gt;&lt;/svg&gt; y</title></desc></svg> FIN"}, []string{"<meta", "<b"}, ""},
		"title in another block": {"<svg>\n<title>uno\n\ndos</title>\n</svg>\n", []string{"dos"}, []string{"<title>"}, "html_dropped"},

		"comment that ends in a footnote": {"Uno[^a]\n\n<div>\n<!-- nota\n\n[^a]: secreto\n--></div>\n\nVISIBLE\n\n## T\n\nmas\n",
			[]string{"VISIBLE", "T</h2>", "<p>mas</p>"}, nil, "comment_visible"},
		"arrow in a footnote": {"Uno[^1]\n\n<div>\n<!-- nota\n\nVISIBLE\n\n[^1]: Flujo A --> B\n", []string{"VISIBLE", "Flujo A"}, nil, "comment_visible"},
		"arrow after a footnote": {"Uno[^1]\n\n<div>\n<!-- nota\n\n[^1]: Flujo A --> B\n\nVISIBLE\n\nC --> D\n",
			[]string{"VISIBLE", "Flujo A", "C --&gt; D"}, nil, "comment_visible"},
		"footnote in a comment": {"Uno[^1]\n\n<div>\n<!-- nota\n\n[^1]: dos\n\nSECRETO -->\n\nVISIBLE\n", []string{"VISIBLE", "dos"}, []string{"SECRETO"}, "comment_visible"},

		"spaced percentages":           {"El 20 %% de los casos y el 30\u00a0%% de otros\n", []string{"El 20 %% de los casos y el 30\u00a0%% de otros"}, nil, "comment_visible"},
		"spaced percentages in html":   {"<div>\nEl 20 %% de los casos y el 30 %% de otros\n</div>\n", []string{"El 20 %% de los casos y el 30 %% de otros"}, nil, "comment_visible"},
		"one spaced percentage":        {"El 20 %% de los casos\n", []string{"El 20 %% de los casos"}, nil, ""},
		"comment after a number":       {"A las 10 %%SECRETO%% y a las 11 %%[[SECRETO]]%% fin\n", []string{"A las 10  y a las 11 "}, []string{"SECRETO"}, ""},
		"percentage in a long comment": {"%%\nSECRETO\nsube 10 %% cada mes\n\nSECRETO\n%%\n\nfin\n", []string{"<p>fin</p>"}, []string{"SECRETO", "cada mes"}, ""},

		"comment marks in inline code": {"Usa <code>%% nodo %%</code> en Mermaid y %%SECRETO%% <samp>%%x</samp>\n",
			[]string{"<code>%% nodo %%</code>", "<samp>%%x</samp>"}, []string{"SECRETO"}, ""},
		"code as a word": {"El <code> y %%SECRETO%% fin\n", []string{"&lt;code&gt; y", "fin"}, []string{"SECRETO"}, ""},

		"media as words": {"La etiqueta <source> va en un <video>. Cierra con </audio> al final.\n",
			[]string{"La etiqueta &lt;source&gt; va en un &lt;video&gt;. Cierra con &lt;/audio&gt; al final."}, nil, ""},
		"sources": {"<picture><source srcset=\"a.webp\"><img src=\"a.png\"></picture> y <video controls><source src=\"a.mp4\"></video> fin\n",
			[]string{"<picture><img src=\"a.png\"></picture> y  fin"}, []string{"source"}, "html_dropped"},

		"repeated footnote":        {"Uno[^a] dos[^b]\n\n[^a]: Sí\n[^a]: PERDIDA\n[^b]:\n    Larga\n", []string{"Sí", "Larga"}, nil, "footnote_unused"},
		"note after a formula":     {"$$x$$ %%SECRETO%%\n\n$$y$$ <!-- SECRETO -->\n", []string{"$$x$$", "$$y$$"}, []string{"SECRETO", "%%", "&lt;!--"}, "math math"},
		"text after a formula":     {"$$a*b*c$$ donde ![foto](https://e.com/x.png) y **b**\n", []string{"$$a*b*c$$ donde <img", "<strong>b</strong>"}, nil, "math"},
		"formula in a sentence":    {"Uno $$a*b*c$$ dos\n", []string{"<p>Uno $$a*b*c$$ dos</p>"}, nil, "math"},
		"text after a long one":    {"$$\na*b*c\n\nd $$ donde **b** %%SECRETO%%\n", []string{"a*b*c\n\nd $$</pre>", "<strong>b</strong>"}, []string{"SECRETO"}, "math"},
		"text after its last line": {"$$\na*b*c\n$$ donde **b**\n", []string{"$$\na*b*c\n$$ donde <strong>b</strong>"}, nil, "math"},
		"not a formula":            {"El PID $$ y `kill $$` y **otro** $$\n", []string{"<code>kill $$</code>", "<strong>otro</strong>"}, nil, ""},
		"note inside a formula":    {"$$x %%SECRETO%% y$$ z\n", []string{"$$x"}, []string{"SECRETO"}, ""},

		"table tags as words": {"La etiqueta <p> es un párrafo, <li> una lista y <td> una celda\n", []string{"&lt;p&gt; es un", "&lt;li&gt; una lista", "&lt;td&gt; una celda"}, nil, ""},
		"tags that need no end": {"Uno<br>dos <p align=\"center\">tres\n\n<table>\n<tr><td>a<td>b\n</table>\n",
			[]string{"Uno<br>dos <p align=\"center\">tres", "<tr><td>a<td>b"}, []string{"&lt;"}, ""},

		"tags in the text of an image": {"![<b title='\"><meta http-equiv=\"refresh\">'>x</b> & \"z\" <archivo>](https://e.com/x.png)\n",
			[]string{`alt="x &amp; &quot;z&quot; &lt;archivo&gt;"`}, []string{"<meta", "<b"}, ""},
		"drawing from the internet": {"<svg width=\"9\" cursor=\"url(https://e.com/c.png), auto\"><a fill=\"url(https://e.com/f)\"><rect mask=\"url('https://e.com/m#a')\" fill=\"url(#k)\"/></a></svg>\n",
			[]string{`<rect fill="url(#k)"/>`}, []string{"e.com"}, "html_dropped html_dropped html_dropped"},
		"unsafe autolinks": {"<file:///home/ana/doc.pdf> y <javascript:alert(1)> y <https://e.com> y <ana@e.com> y https://f.com\n",
			[]string{"file:///home/ana/doc.pdf y javascript:alert(1) y", `<a href="https://e.com">`, `<a href="mailto:ana@e.com">`, `<a href="https://f.com">`}, []string{`href="file`, `href="java`}, "link_unsafe link_unsafe"},
		"spaces in an address": {"<a href=\" https://x.com\">hola</a> y <a href=\"\nhttps://y.\ncom \">z</a> y <a href=\"java&#10;script:x()\">w</a>\n",
			[]string{`<a href="https://x.com">hola</a>`, `<a href="https://y.com">z</a>`, "<a>w</a>"}, nil, "link_unsafe"},

		"heading as front matter": {"---\n# TITULO\n---\nTexto\n", []string{"TITULO", "Texto"}, nil, ""},
		"text as front matter":    {"---\n# Uno\nPARRAFO: cosa: otra\n\n- lista\n\n---\nTexto\n", []string{"Uno</h1>", "PARRAFO: cosa: otra", "<li>lista</li>"}, nil, ""},
		"broken front matter":     {"---\ntitle: a: b\n---\nTexto\n", []string{"Texto"}, []string{"a: b"}, "frontmatter"},

		"extra cells":      {"| a | b |\n|---|---|\n| 1 | x || EXTRA |\n| `c || d` | z |\n", nil, nil, "table_cells table_cells"},
		"right cells":      {"| a | b |\n|---|---|\n| `1 \\| 2` | x |\n| 1 |\n| 1 | 2 | |\n", nil, nil, ""},
		"unused footnote":  {"Uno[^1]\n\n[^1]: Sí\n[^2]: PERDIDA\n\n" + f + "\n[^3]: código\n" + f + "\n", []string{"Sí"}, nil, "footnote_unused"},
		"comparisons":      {"si a==1 y b==2, y ==esto== sí\n", []string{"a==1 y b==2", "<mark>esto</mark>"}, nil, ""},
		"unquoted formula": {"$$ sueltos\n\nTEXTO\n\n$$x$$\n", []string{"<p>TEXTO</p>"}, nil, "math"},
	} {
		assertBody(t, name, tc.src, tc.want, tc.avoid)
		if got := warningTypes(convert(t, tc.src).Warnings); got != tc.warnings {
			t.Errorf("%s: warnings %q, want %q", name, got, tc.warnings)
		}
	}
}

// Go and the browser disagree on what is text inside an <svg>. Whatever is
// not known to be harmless must come out as text.
func TestRawHTML_Smuggled(t *testing.T) {
	for _, src := range []string{
		`<div><svg><xmp><meta http-equiv="refresh" content="0;url=https://e.com"></xmp></svg></div>`,
		`<svg><textarea><p></p><meta http-equiv="refresh" content="0"></textarea></svg>`,
		`<svg><style><meta http-equiv="refresh"></style></svg>`,
		`<div><noscript><meta http-equiv="refresh"></noscript><plaintext><base href="x"></div>`,
		`<div style="background:url(https://e.com/x)"><svg><image href="https://e.com/x"/></svg><input type="image" src="https://e.com/x"></div>`,
		`<p><img src="https://e.com/x.png" referrerpolicy="unsafe-url"></p>`,
	} {
		assertBody(t, src, src+"\n", nil, []string{"<meta", "<base", "<image", "<input", "<xmp", "<textarea", "url(", "referrerpolicy"})
	}
}

func TestSVG_OnlyRealOnes(t *testing.T) {
	for src, want := range map[string]string{
		"<svg/>": "image/svg+xml", "\ufeff<?xml version=\"1.0\"?>\n<!-- x -->\n<svg></svg>": "image/svg+xml",
		"clave=secreta\n<svg/>": "", "<html><svg/></html>": "",
	} {
		if got := imageType([]byte(src)); got != want {
			t.Errorf("%q: %q, want %q", src, got, want)
		}
	}
}

func TestConvert_UTF16WithoutBOM(t *testing.T) {
	if _, err := Convert([]byte("#\x00 \x00H\x00"), Options{Name: "a.md"}); err == nil || !strings.Contains(err.Error(), "a.md") {
		t.Errorf("err = %v", err)
	}
}

// The IDs of the page itself must be out of reach of any heading.
func TestRenderPage_IDsOfItsOwn(t *testing.T) {
	d := convert(t, "# Content\n\n## Live\n\n## Live status\n\n## Live warnings\n\n## Diagram 1\n")
	p, err := RenderPage(d, PageOptions{Live: &Live{EventsURL: "?events=x"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"content", "live", "live-status", "live-warnings"} {
		if n := strings.Count(string(p), `id="`+id+`"`); n != 1 {
			t.Errorf("%d elements with the ID %s", n, id)
		}
	}
	if strings.Contains(asset("diagrams.js"), `"diagram-"`) {
		t.Error("Mermaid removes the element that has the ID it is given")
	}
}

// The header of a delivery takes the place of the first heading, with all
// that was in it.
func TestRenderPage_DeliveryKeepsTheHeading(t *testing.T) {
	d, err := Convert([]byte("# ![Logo](logo.png) [Informe](https://e.com) `x`[^1]\n\nHola\n\n[^1]: Nota\n"), Options{Name: "a.md"})
	if err != nil {
		t.Fatal(err)
	}
	o := PageOptions{Delivery: true, Date: "Hoy", Author: "Ana"}
	full, err := RenderPage(d, o)
	if err != nil {
		t.Fatal(err)
	}
	part, err := RenderPart(d, o)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"page": string(full), "part": part.Main} {
		for _, want := range []string{`<img src="logo.png"`, `<a href="https://e.com">Informe</a>`, "<code>x</code>", `id="fnref:1"`, "<h1"} {
			if n := strings.Count(out, want); n != 1 {
				t.Errorf("%s: %q is %d times", name, want, n)
			}
		}
	}
	if part.Title != "Logo Informe x" {
		t.Errorf("title = %q", part.Title)
	}
}

// The size that the author gives to an image counts. With both numbers the
// proportion is written apart, for when the image does not fit.
func TestImageSize(t *testing.T) {
	src := "<img src=\"a.png\" height=\"60\">\n\n<img src=\"b.png\" width=\"300\" height=\"100\" style=\"float:left\">\n\n<img src=\"c.png\" width=\"100%\" height=\"9\">\n\n![[d.png|50x20]]\n"
	d, err := Convert([]byte(src), Options{Name: "a.md", Wiki: func(n string) (string, bool) { return n, true }})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<img src="a.png" height="60">`, `float:left;aspect-ratio:300/100"`, `<img src="c.png" width="100%" height="9">`, `style="aspect-ratio:50/20"`} {
		if !strings.Contains(d.Body, want) {
			t.Errorf("no %s in\n%s", want, d.Body)
		}
	}
	if css := asset("style.css"); strings.Contains(css, "img, svg { max-width: 100%; height: auto; }") || !strings.Contains(css, "img:not([height])") {
		t.Error("the styles ignore the height of the images")
	}
}

// The addresses of a document may have escapes of Markdown, and the files
// have to be found all the same.
func TestExport_EscapedAddresses(t *testing.T) {
	dir := tree(t, map[string]string{
		".git/": "", "foto_1.png": string(pngData), "a&b.png": string(pngData), "img/_x.png": string(pngData), "nota_1.md": "",
		"a.md": "![a](foto\\_1.png) ![b](a&amp;b.png) ![c](img\\_x.png) ![d](https://e.com/a\\_b?x&amp;lt;) ![e](no\\_hay.png)\n\n[f](nota\\_1.md)\n\n" +
			"<svg><a xlink:href=\"nota_1.md\"><text>t</text></a></svg>\n",
	})
	s := open(t, filepath.Join(dir, "a.md"), "")
	var links []string
	d, err := Convert([]byte(readTree(t, s)), Options{Name: "a.md", Image: s.embedImage, Link: func(ref string) Ref {
		links = append(links, ref)
		return Ref{URL: "L:" + ref}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(d.Body, "data:image/png"); n != 3 {
		t.Errorf("%d images, want 3:\n%s", n, d.Body)
	}
	if !strings.Contains(d.Body, `src="https://e.com/a_b?x&amp;lt;"`) {
		t.Errorf("the address of the web changed:\n%s", d.Body)
	}
	if got := warningTypes(d.Warnings); got != "image_remote image_missing" || !strings.Contains(d.Warnings[1].Message, "«no_hay.png»") {
		t.Errorf("warnings: %+v", d.Warnings)
	}
	if strings.Join(links, " ") != "nota_1.md nota_1.md" || !strings.Contains(d.Body, `xlink:href="L:nota_1.md"`) {
		t.Errorf("links: %v\n%s", links, d.Body)
	}
}

func readTree(t *testing.T, s Source) string {
	t.Helper()
	data, err := s.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
