package review

import (
	"encoding/json"
	"fmt"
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

// svgPage has an SVG the parser reads parts of otherwise than a tokenizer on its own: text in a
// CDATA section, and a <style> with tags in it.
const svgPage = `<!doctype html>
<html>
<body>
  <svg viewBox="0 0 100 20">
    <style><a title="</style><p>">.t{fill:red}</a></style>
    <text class="t"><![CDATA[1 > 0, <b>bold</b>]]></text>
  </svg>
  <p>Below the chart.</p>
</body>
</html>
`

// Comments on the elements and text of such a page are where they were on each look, not outdated.
func TestCommentsOnAPageWithSVG(t *testing.T) {
	f := setup(t)
	f.Write("site/chart.html", svgPage)
	text := f.add(at("Label", "site/chart.html", "", map[string]any{"type": "html-element", "css": "body > svg > text"}))
	eq(t, text.Selector.Element.Text, "1 > 0, <b>bold</b>")
	p := f.add(at("Caption", "site/chart.html", "", map[string]any{"type": "html-element", "css": "body > p"}))
	eq(t, p.Selector.Element.Text, "Below the chart.")
	quote := f.add(at("Bold?", "site/chart.html", "", map[string]any{"type": "text-quote", "exact": "0, <b>bold", "prefix": "1 > ",
		"suffix": "</b>", "rendered": true}))
	eq(t, quote.Selector.Quote.Exact, "0, <b>bold")
	var first []AnchorAt
	for range 3 {
		a := must[*Anchors](t)(f.repo.Anchors("site/chart.html", "")).Comments
		for _, x := range a {
			if x.Outdated {
				t.Fatalf("outdated: %+v", x)
			}
		}
		if first == nil {
			first = a
		}
		eq(t, a, first)
	}
	byID := map[string]AnchorAt{}
	for _, x := range first {
		byID[x.ID] = x
	}
	eq(t, byID[text.ID].Element, &anchor.Element{CSS: "body > svg > text", Tag: "text", Text: "1 > 0, <b>bold</b>"})
	eq(t, byID[p.ID].Element, &anchor.Element{CSS: "body > p", Tag: "p", Text: "Below the chart."})
	eq(t, byID[quote.ID].Text.Exact, "0, <b>bold")
	out := f.list(ListOptions{})
	if strings.Contains(out, "OUTDATED") || strings.Contains(out, "data-local-review-") {
		t.Fatalf("list:\n%s", out)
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

// bigPage is an HTML page of a few paragraphs and images inline, with about size bytes of image
// data in all: bigger than the source viewer shows (MaxFileSize).
func bigPage(size int) string {
	img := "data:image/png;base64," + strings.Repeat("iVBORw0KGgoAAAANSUhEUgAAAAEAAAAB", size/4/32)
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html>\n<body>\n")
	for i := 1; i <= 4; i++ {
		fmt.Fprintf(&b, "<section>\n<p>Figure %d shows the result.</p>\n<img alt=\"\" src=\"%s\">\n</section>\n", i, img)
	}
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

// An HTML page bigger than the source viewer shows, up to what the preview serves, has its
// comments placed in it as a smaller one has: on its elements and text, in the working tree and at
// a commit, following the file and outdated when what they are about is gone. Its content has a
// hash, the same as its anchors'. A page bigger than the preview serves is not read: its comments
// are listed, those on its elements and text outdated, as for any file too big to read.
func TestCommentsOnABigPage(t *testing.T) {
	f := setup(t)
	src := bigPage(5 << 20)
	if len(src) <= MaxFileSize || len(src) > MaxRawSize {
		t.Fatalf("%d bytes", len(src))
	}
	const path = "site/figures.html"
	f.Write(path, src)
	elem := f.add(at("Which result?", path, "", map[string]any{"type": "html-element", "css": "body > section:nth-of-type(3) > p"}))
	eq(t, elem.Selector.Element.Text, "Figure 3 shows the result.")
	// An image is known by the start of its data.
	data := src[strings.Index(src, "data:"):][:80]
	img := f.add(at("Blurry", path, "", map[string]any{"type": "html-element", "css": "body > section:nth-of-type(4) > img",
		"tag": "img", "text": data, "picked": true}))
	eq(t, img.Selector.Element, &anchor.Element{CSS: "body > section:nth-of-type(4) > img", Tag: "img", Text: data})
	picked := f.add(at("Which?", path, "", map[string]any{"type": "html-element", "css": "body > section:nth-of-type(5) > p",
		"tag": "p", "text": "Figure 2 shows the result.", "picked": true}))
	eq(t, picked.Selector.Element.CSS, "body > section:nth-of-type(2) > p")
	quote := f.add(at("Shows?", path, "", map[string]any{"type": "text-quote", "exact": "4 shows", "prefix": "Figure ", "suffix": " the",
		"rendered": true}))
	eq(t, quote.Selector.Quote.Exact, "4 shows")
	whole := f.add(at("Too big", path, "", fileSel))

	fc := must[*FileContent](t)(f.repo.SnapshotFile(path, ""))
	if !fc.TooLarge || fc.Text != nil || fc.Editable || fc.Hash != f.Git("hash-object", path) || fc.Size != int64(len(src)) {
		t.Fatalf("file: %+v", fc)
	}
	eq(t, f.repo.FileVersion(path), fc.Hash)
	placed := func(rev string) (*Anchors, map[string]AnchorAt) {
		t.Helper()
		a := must[*Anchors](t)(f.repo.Anchors(path, rev))
		out := map[string]AnchorAt{}
		for _, x := range a.Comments {
			out[x.ID] = x
		}
		return a, out
	}
	check := func(rev string) {
		t.Helper()
		a, got := placed(rev)
		eq(t, a.Hash, fc.Hash)
		eq(t, got[elem.ID].Element, &anchor.Element{CSS: "body > section:nth-of-type(3) > p", Tag: "p", Text: "Figure 3 shows the result."})
		eq(t, *got[elem.ID].CurrentLine, 13)
		eq(t, got[picked.ID].Element.CSS, "body > section:nth-of-type(2) > p")
		eq(t, got[img.ID].Element, img.Selector.Element)
		eq(t, *got[img.ID].CurrentLine, 18)
		eq(t, got[quote.ID].Text.Exact, "4 shows")
		eq(t, *got[quote.ID].CurrentLine, 17)
		if got[whole.ID].Annotation == nil || got[whole.ID].Outdated {
			t.Fatalf("file comment: %+v", got[whole.ID])
		}
	}
	check("")
	// Committed: the same content at the commit, so its comments are there too, and a comment
	// made at the commit is placed there.
	f.Git("add", path)
	f.Git("commit", "-qm", "figures")
	check("HEAD")
	head := f.Git("rev-parse", "HEAD")
	pinned := f.add(at("At the commit", path, head, map[string]any{"type": "html-element", "css": "body > section:nth-of-type(1) > p"}))
	_, got := placed(head)
	eq(t, *got[pinned.ID].CurrentLine, 5)

	// The agent adds a section first: the comments follow their element and text.
	f.Write(path, strings.Replace(src, "<body>\n", "<body>\n<section><p>Intro.</p></section>\n", 1))
	_, got = placed("")
	eq(t, got[elem.ID].Element.CSS, "body > section:nth-of-type(4) > p")
	eq(t, *got[elem.ID].CurrentLine, 14)
	eq(t, *got[quote.ID].CurrentLine, 18)
	if _, ok := got[pinned.ID]; ok {
		t.Fatal("the commit's comment on another content")
	}
	// The commit still has its own where it was, and not the live ones.
	_, got = placed(head)
	eq(t, *got[pinned.ID].CurrentLine, 5)
	if _, ok := got[elem.ID]; ok {
		t.Fatal("a live comment on the commit's other content")
	}

	// Their element and text are gone: outdated.
	f.Write(path, strings.Replace(strings.Replace(src, "Figure 3 shows", "Figure 3 has", 1), "Figure 4 shows", "Figure 4 has", 1))
	_, got = placed("")
	if !got[elem.ID].Outdated || got[elem.ID].Element != nil || !got[quote.ID].Outdated || got[quote.ID].Text != nil {
		t.Fatalf("gone: %+v %+v", got[elem.ID], got[quote.ID])
	}
	// And in the list of comments.
	for _, c := range f.repo.AnnotateComments(f.state().Comments) {
		if gone := c.ID == elem.ID || c.ID == quote.ID; c.Outdated != gone {
			t.Fatalf("%s outdated: %v", c.ID, c.Outdated)
		}
	}

	// Bigger than the preview serves: not read, as any file too big to read.
	f.Write(path, src+strings.Repeat(" ", MaxRawSize+1-len(src)))
	fc = must[*FileContent](t)(f.repo.SnapshotFile(path, ""))
	if !fc.TooLarge || fc.Text != nil || fc.Hash != "" || fc.Size != MaxRawSize+1 {
		t.Fatalf("too large: %+v", fc)
	}
	eq(t, f.repo.FileVersion(path), fmt.Sprintf("size:%d", MaxRawSize+1))
	a, got := placed("")
	eq(t, a.Hash, "")
	for _, id := range []string{elem.ID, img.ID, picked.ID, quote.ID} {
		if x := got[id]; !x.Outdated || x.Element != nil || x.Text != nil || x.CurrentLine != nil {
			t.Fatalf("%s: %+v", id, x)
		}
	}
	if got[whole.ID].Outdated {
		t.Fatal("the file comment is outdated")
	}

	// Any other file is read up to MaxFileSize only.
	f.Write("big.txt", strings.Repeat("x\n", MaxFileSize/2+1))
	big := f.add(at("Big", "big.txt", "", lines(3, 3)))
	fc = must[*FileContent](t)(f.repo.SnapshotFile("big.txt", ""))
	eq(t, fc.Hash, "")
	a = must[*Anchors](t)(f.repo.Anchors("big.txt", ""))
	if a.Hash != "" || len(a.Comments) != 1 || !a.Comments[0].Outdated || a.Comments[0].ID != big.ID {
		t.Fatalf("big.txt: %+v", a)
	}
}

// An HTML file with a NUL in its first 8000 bytes is binary, as git has it, at any size the
// preview serves: its content says so, as a small one's does, so that the Snapshot view shows it
// as a binary file rather than rendering it, and its comments are placed in it as in a small one.
func TestABinaryPageAtAnySize(t *testing.T) {
	f := setup(t)
	const path = "site/blob.html"
	src := "<!doctype html>\n<body>\n<p>Before\x00after.</p>\n</body>\n"
	for _, size := range []int{len(src), MaxFileSize + 1, 5 << 20} {
		f.Write(path, src+strings.Repeat(" ", size-len(src)))
		fc := must[*FileContent](t)(f.repo.SnapshotFile(path, ""))
		if !fc.Binary || fc.TooLarge || fc.Text != nil || fc.Editable || fc.Hash != f.Git("hash-object", path) || fc.Size != int64(size) {
			t.Fatalf("%d bytes: %+v", size, fc)
		}
		c := f.add(at("What?", path, "", map[string]any{"type": "html-element", "css": "body > p"}))
		a := must[*Anchors](t)(f.repo.Anchors(path, ""))
		eq(t, a.Hash, fc.Hash)
		var got *AnchorAt
		for i := range a.Comments {
			if a.Comments[i].ID == c.ID {
				got = &a.Comments[i]
			}
		}
		if got == nil || got.Outdated || got.Element == nil || got.Element.CSS != "body > p" || *got.CurrentLine != 3 {
			t.Fatalf("%d bytes: anchor %+v", size, got)
		}
	}
}
