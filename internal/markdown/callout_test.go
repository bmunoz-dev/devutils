package markdown

import (
	"strings"
	"testing"
)

// assertBody checks what the body of src has and has not.
func assertBody(t *testing.T, name, src string, want, avoid []string) {
	t.Helper()
	body := convert(t, src).Body
	for _, s := range want {
		if !strings.Contains(body, s) {
			t.Errorf("%s: no %q in\n%s", name, s, body)
		}
	}
	for _, s := range avoid {
		if strings.Contains(body, s) {
			t.Errorf("%s: unwanted %q in\n%s", name, s, body)
		}
	}
}

func TestCallouts(t *testing.T) {
	for name, tc := range map[string]struct {
		src         string
		want, avoid []string
	}{
		"own title": {"> [!WARNING] Ojo con *esto*\n> Texto\n",
			[]string{`<div class="callout callout-warning">`, `<p class="callout-title">Ojo con <em>esto</em></p>`, "<p>Texto</p>"}, []string{"[!", "blockquote"}},
		"no title":       {"> [!warning]\n> Texto\n", []string{`class="callout-title">Advertencia</p>`, "<p>Texto</p>"}, []string{"[!"}},
		"folded":         {"> [!tip]- Truco\n> Texto\n", []string{`<details class="callout callout-tip">`, `<summary class="callout-title">Truco</summary>`, "</details>"}, []string{" open"}},
		"unfolded":       {"> [!tip]+\n> Texto\n", []string{`<details class="callout callout-tip" open>`, ">Consejo</summary>"}, nil},
		"unknown":        {"> [!inventado]\n> Texto\n", []string{"callout-note", ">Inventado</p>", "<p>Texto</p>"}, nil},
		"only title":     {"> [!note] Solo esto\n", []string{">Solo esto</p>"}, []string{"<p></p>"}},
		"several blocks": {"> [!note]\n> Uno\n>\n> - dos\n", []string{"<p>Uno</p>", "<li>dos</li>"}, nil},
		"nested":         {"> [!note] A\n> > [!danger] B\n> > C\n", []string{"callout-note", "callout-danger", "<p>C</p>"}, []string{"[!"}},
		"plain quote":    {"> Una cita [!note]\n", []string{"<blockquote>", "[!note]"}, []string{"callout"}},
	} {
		assertBody(t, name, tc.src, tc.want, tc.avoid)
	}
}

func TestHighlight(t *testing.T) {
	for name, tc := range map[string]struct {
		src         string
		want, avoid []string
	}{
		"simple":     {"Es ==muy *útil*== hoy\n", []string{"<mark>muy <em>útil</em></mark>"}, []string{"=="}},
		"comparison": {"si a == b y c == d\n", []string{"a == b y c == d"}, []string{"<mark>"}},
		"open":       {"a ==b\n", []string{"a ==b"}, []string{"<mark>"}},
		"code":       {"`==x==`\n", []string{"<code>==x==</code>"}, []string{"<mark>"}},
		"heading":    {"Título\n===\n", []string{"<h1"}, []string{"<mark>"}},
	} {
		assertBody(t, name, tc.src, tc.want, tc.avoid)
	}
}

func TestComments(t *testing.T) {
	for name, tc := range map[string]struct {
		src         string
		want, avoid []string
	}{
		"html inline":      {"Uno <!-- SECRETO --> dos\n", []string{"Uno", "dos"}, []string{"SECRETO", "<!--"}},
		"html block":       {"<!-- SECRETO -->\n\ndos\n", []string{"<p>dos</p>"}, []string{"SECRETO"}},
		"html many lines":  {"<!--\nSECRETO\n\n**SECRETO**\n-->\n\ndos\n", []string{"<p>dos</p>"}, []string{"SECRETO", "--&gt;"}},
		"html in a div":    {"<div>\n<!-- a\n\nSECRETO\n\n- SECRETO -->\n\ndos\n</div>\n", []string{"dos"}, []string{"SECRETO", "--&gt;"}},
		"html, text after": {"<!-- SECRETO --> dos\n", []string{"dos"}, []string{"SECRETO"}},
		"inline":           {"Uno %%SECRETO%% dos\n", []string{"Uno", "dos"}, []string{"SECRETO", "%%"}},
		"block":            {"uno\n\n%%\nSECRETO\n\nSECRETO\n%%\n\ndos\n", []string{"uno", "<p>dos</p>"}, []string{"SECRETO", "%%"}},
		"line":             {"%%SECRETO%%\n\ndos\n", []string{"<p>dos</p>"}, []string{"SECRETO", "%%"}},
		"line, text after": {"%%SECRETO%% dos\n", []string{"dos"}, []string{"SECRETO"}},
		"code":             {"`%%a%%` `<!--b-->`\n\n```\n%%c%%\n<!-- d -->\n```\n", []string{"%%a%%", "&lt;!--b--&gt;", "%%c%%", "&lt;!-- d --&gt;"}, nil},
		"percentages":      {"100%% seguro y 200%% más\n", []string{"100%% seguro y 200%% más"}, nil},
		"not closed":       {"%% abierto\n\ndos\n", []string{"%% abierto", "dos"}, nil},
	} {
		assertBody(t, name, tc.src, tc.want, tc.avoid)
	}
}

func TestMathWarning(t *testing.T) {
	d := convert(t, "Uno\n\n$$\na_1 * b_1 < *c*\n$$\n\n$$x$$\n")
	if warningTypes(d.Warnings) != "math math" || d.Warnings[0].Line != 3 || d.Warnings[1].Line != 7 {
		t.Errorf("warnings: %+v", d.Warnings)
	}
	if !strings.Contains(d.Body, "$$\na_1 * b_1 &lt; *c*\n$$") || !strings.Contains(d.Body, "$$x$$") {
		t.Errorf("a formula must stay as it was written:\n%s", d.Body)
	}
	d = convert(t, "Vale $5 y $10, en $total o $$ sueltos\n")
	if len(d.Warnings) > 0 || !strings.Contains(d.Body, "Vale $5 y $10, en $total o $$ sueltos") {
		t.Errorf("%+v\n%s", d.Warnings, d.Body)
	}
}
