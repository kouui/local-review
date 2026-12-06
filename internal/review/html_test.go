package review

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/anchor"
)

const page = `<!doctype html>
<html>
<head><title>Tips</title></head>
<body>
  <h1 id="title">Tip calculator</h1>
  <p class="lead">Works out tips &amp; <b>splits</b> bills.</p>
  <p>Enter the bill below.</p>
</body>
</html>
`

func TestCommentsOnARenderedPage(t *testing.T) {
	f := setup(t)
	f.Write("site/index.html", page)
	elem := f.add(at("Shorter", "site/index.html", "", map[string]any{"type": "html-element", "css": "body > p:nth-of-type(2)"}))
	eq(t, elem.Selector.Element, &anchor.Element{CSS: "body > p:nth-of-type(2)", Tag: "p", Text: "Enter the bill below.",
		Fallback: &anchor.Quote{Exact: "Enter the bill below.", Prefix: "; <b>splits</b> bills.</p>\n  <p>", Suffix: "</p>\n</body>\n</html>\n", Position: 169}})
	// Text selected on the page is quoted from the source: entity and markup included.
	quote := f.add(at("And?", "site/index.html", "", map[string]any{"type": "text-quote", "exact": "& splits", "prefix": "Works out tips ",
		"suffix": " bills.", "rendered": true}))
	eq(t, quote.Selector.Quote.Exact, "&amp; <b>splits")
	for _, bad := range []Data{
		at("x", "site/index.html", "", map[string]any{"type": "html-element", "css": "body > div"}),
		at("x", "site/index.html", "", map[string]any{"type": "html-element"}),
		at("x", "Foo.kt", "", map[string]any{"type": "html-element", "css": "body"}),
		at("x", "site/index.html", "", map[string]any{"type": "text-quote", "exact": "Tips &", "rendered": true}),
	} {
		if _, err := f.repo.AddComment(bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	must[*ReviewRecord](t)(f.repo.Submit(""))
	out := f.list(ListOptions{})
	contains(t, out, elem.ID+` · open · site/index.html body > p:nth-of-type(2) "Enter the bill below."`+"\n\n```\n  4 | <body>")
	contains(t, out, "> 7 |   <p>Enter the bill below.</p>\n")
	contains(t, out, quote.ID+` · open · site/index.html "&amp; <b>splits"`+"\n")

	// Where they are on the page, for the preview.
	shown := func() map[string]AnchorAt {
		out := map[string]AnchorAt{}
		for _, x := range must[*Anchors](t)(f.repo.Anchors("site/index.html", "")).Comments {
			out[x.ID] = x
		}
		return out
	}
	a := shown()
	eq(t, a[elem.ID].Element, "body > p:nth-of-type(2)")
	eq(t, a[quote.ID].Text, &anchor.Quote{Exact: "& splits", Prefix: "Tip calculator\n  Works out tips ", Suffix: " bills.\n  Enter the bill below.\n", Position: 38})

	// The agent adds a paragraph before it: the comment follows its element.
	f.Write("site/index.html", strings.Replace(page, "  <p>Enter", "  <p>New.</p>\n  <p>Enter", 1))
	contains(t, f.list(ListOptions{}), elem.ID+` · open · site/index.html body > p:nth-of-type(3) "Enter the bill below."`+"\n\n```\n")
	eq(t, shown()[elem.ID].Element, "body > p:nth-of-type(3)")
	eq(t, *shown()[elem.ID].CurrentLine, 8)

	// Its text grows: found by the quote of its text, which the page shows as text.
	f.Write("site/index.html", strings.Replace(page, "Enter the bill below.", "Enter the bill below. Then the tip.", 1))
	contains(t, f.list(ListOptions{}), elem.ID+` · open · site/index.html body > p:nth-of-type(2) "Enter the bill below." (the element has changed; found by its text)`)
	a = shown()
	eq(t, a[elem.ID].Element, "")
	eq(t, a[elem.ID].Text.Exact, "Enter the bill below.")

	// Gone: outdated, with its text.
	f.Write("site/index.html", strings.Replace(page, "  <p>Enter the bill below.</p>\n", "", 1))
	contains(t, f.list(ListOptions{}), elem.ID+` · open · site/index.html body > p:nth-of-type(2) "Enter the bill below." (OUTDATED: that element has since changed or been removed)`+
		"\n\n```\n> Enter the bill below.\n```")
	a = shown()
	if !a[elem.ID].Outdated || a[elem.ID].Element != "" || a[elem.ID].Text != nil {
		t.Fatalf("gone: %+v", a[elem.ID])
	}

	// --json: the stored selector, which the JSON Schema describes.
	var js []map[string]any
	if err := json.Unmarshal([]byte(f.list(ListOptions{JSON: true})), &js); err != nil {
		t.Fatal(err)
	}
	for _, c := range js {
		if c["id"] == elem.ID {
			eq(t, c["selector"].(map[string]any)["css"], "body > p:nth-of-type(2)")
			eq(t, c["outdated"], true)
		}
	}
}
