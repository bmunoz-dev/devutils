package markdown

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestMermaid(t *testing.T) {
	const src = "# D\n\n```mermaid\nflowchart LR\n A[\"<b>x</b>\"] --> B\n```\n\n```Mermaid\npie\n```\n"
	d := convert(t, src)
	if d.Diagrams != 2 {
		t.Errorf("Diagrams = %d, want 2", d.Diagrams)
	}
	// The source stays in the page: it is what the browser draws, and what is
	// read if it cannot.
	if !strings.Contains(d.Body, "A[&quot;&lt;b&gt;x&lt;/b&gt;&quot;] --&gt; B") {
		t.Errorf("the page has no escaped source:\n%s", d.Body)
	}

	out := page(t, src, PageOptions{})
	if !strings.Contains(out, "mermaid.initialize(") || len(out) < 3_000_000 {
		t.Errorf("the page has no Mermaid (%d bytes)", len(out))
	}
	_, scriptSrc := policy(t, out)
	scripts := scriptTag.FindAllStringSubmatch(out, -1)
	if len(scripts) != 3 {
		t.Fatalf("%d scripts, want page, library and diagrams", len(scripts))
	}
	for i, s := range scripts {
		sum := sha256.Sum256([]byte(s[1]))
		if !strings.Contains(scriptSrc, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
			t.Errorf("script %d is not allowed by the CSP", i)
		}
	}
	if strings.Contains(scriptSrc, "unsafe") {
		t.Errorf("unsafe script policy: %s", scriptSrc)
	}
	if out := page(t, "```go\nx\n```\n", PageOptions{}); len(out) > 200_000 || strings.Contains(out, "mermaid.initialize(") {
		t.Errorf("a page without diagrams carries Mermaid (%d bytes)", len(out))
	}
}
