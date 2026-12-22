package markdown

import (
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
