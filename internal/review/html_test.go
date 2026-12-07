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
	eq(t, a[elem.ID].Element, &anchor.Element{CSS: "body > p:nth-of-type(2)", Tag: "p", Text: "Enter the bill below."})
	eq(t, a[quote.ID].Text, &anchor.Quote{Exact: "& splits", Prefix: "Tip calculator\n  Works out tips ", Suffix: " bills.\n  Enter the bill below.\n", Position: 38})

	// The agent adds a paragraph before it: the comment follows its element.
	f.Write("site/index.html", strings.Replace(page, "  <p>Enter", "  <p>New.</p>\n  <p>Enter", 1))
	contains(t, f.list(ListOptions{}), elem.ID+` · open · site/index.html body > p:nth-of-type(3) "Enter the bill below."`+"\n\n```\n")
	eq(t, shown()[elem.ID].Element, &anchor.Element{CSS: "body > p:nth-of-type(3)", Tag: "p", Text: "Enter the bill below."})
	eq(t, *shown()[elem.ID].CurrentLine, 8)

	// Its text grows: found by the quote of its text, which the page shows as text.
	f.Write("site/index.html", strings.Replace(page, "Enter the bill below.", "Enter the bill below. Then the tip.", 1))
	contains(t, f.list(ListOptions{}), elem.ID+` · open · site/index.html body > p:nth-of-type(2) "Enter the bill below." (the element has changed; found by its text)`)
	a = shown()
	eq(t, a[elem.ID].Element, (*anchor.Element)(nil))
	eq(t, a[elem.ID].Text.Exact, "Enter the bill below.")

	// A reference to it made into a comment (from the chat, say) brings its stored element: the
	// new comment is on that element, not on the one that has its old path now.
	f.Write("site/index.html", strings.Replace(page, "  <p>Enter", "  <p>New.</p>\n  <p>Enter", 1))
	ref := map[string]any{"type": "html-element", "css": elem.Selector.Element.CSS, "tag": "p", "text": elem.Selector.Element.Text,
		"fallback": map[string]any{"exact": "Enter the bill below.", "prefix": "<p>", "suffix": "</p>", "position": 169}}
	again := f.add(at("Again", "site/index.html", "", ref))
	eq(t, again.Selector.Element.CSS, "body > p:nth-of-type(3)")
	eq(t, again.Selector.Element.Text, "Enter the bill below.")
	// Its text grew: found by its fallback quote, then the paragraph around it.
	f.Write("site/index.html", strings.Replace(page, "Enter the bill below.", "Enter the bill below. Then the tip.", 1))
	eq(t, f.add(at("Grown", "site/index.html", "", ref)).Selector.Element.Text, "Enter the bill below. Then the tip.")
	f.Write("site/index.html", strings.Replace(page, "  <p>Enter the bill below.</p>\n", "", 1))
	if _, err := f.repo.AddComment(at("Gone", "site/index.html", "", ref)); err == nil {
		t.Fatal("a comment on an element no longer in the file")
	}

	// Gone: outdated, with its text.
	f.Write("site/index.html", strings.Replace(page, "  <p>Enter the bill below.</p>\n", "", 1))
	contains(t, f.list(ListOptions{}), elem.ID+` · open · site/index.html body > p:nth-of-type(2) "Enter the bill below." (OUTDATED: that element has since changed or been removed)`+
		"\n\n```\n> Enter the bill below.\n```")
	a = shown()
	if !a[elem.ID].Outdated || a[elem.ID].Element != nil || a[elem.ID].Text != nil {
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

// An element picked on the rendered page comes with its tag and text: the comment goes on the
// element of the source that has them, not on whatever its path leads to there (the page's
// scripts may have put another element before it); one the source doesn't have is refused.
func TestCommentOnAPickedElement(t *testing.T) {
	f := setup(t)
	f.Write("site/index.html", page)
	pick := func(css, tag, text string) Data {
		return at("x", "site/index.html", "", map[string]any{"type": "html-element", "css": css, "tag": tag, "text": text, "picked": true})
	}
	// A script put a paragraph first: on the page, "Enter the bill below." is the third.
	c := f.add(pick("body > p:nth-of-type(3)", "p", "Enter the bill below."))
	eq(t, c.Selector.Element.CSS, "body > p:nth-of-type(2)")
	eq(t, c.Selector.Element.Text, "Enter the bill below.")
	// The file changed while the form was open: the paragraph moved down.
	f.Write("site/index.html", strings.Replace(page, "  <p class", "  <p>New.</p>\n  <p class", 1))
	c = f.add(pick("body > p.lead", "p", "Works out tips & splits bills."))
	eq(t, c.Selector.Element.CSS, "body > p.lead")
	c = f.add(pick("body > p:nth-of-type(2)", "p", "Enter the bill below."))
	eq(t, c.Selector.Element.CSS, "body > p:nth-of-type(3)")
	// Made, or changed, by a script: refused, and the error says why.
	for _, bad := range []Data{
		pick("body > p:nth-of-type(1)", "p", "Added by the page's script."),
		pick("body > p:nth-of-type(3)", "p", "Enter the bill below, as the script says it."),
	} {
		_, err := f.repo.AddComment(bad)
		if err == nil || !strings.Contains(err.Error(), "not in the file as written") || !strings.Contains(err.Error(), "page JS off") {
			t.Fatalf("%v: %v", bad, err)
		}
	}
}
