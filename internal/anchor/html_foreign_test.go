package anchor

import (
	"bytes"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// foreignPages are pages the parser reads parts of otherwise than a tokenizer on its own does: a
// <![CDATA[ ]]> section is text in an SVG or MathML element (and a bogus comment elsewhere), a
// <style>, <title> or <script> in one has tags in it (not raw text), and a <select> ignores the
// raw text tags in it (and reads tags after them). And in HTML, a self-closed raw text tag
// (<script src=x />) has the raw text after it as content.
func foreignPages() map[string]string {
	img := "data:image/png;base64," + inlineImage(3000)
	return map[string]string{
		"svg cdata":         `<svg><text><![CDATA[x > <b>y</b> &amp; z]]></text></svg><p>after</p>`,
		"svg cdata tags":    "<p>a</p><svg viewBox=\"0 0 10 10\">\n<text id=t><![CDATA[1 < 2 <i class=\"k\">it</i>]]></text>\n</svg>\n<p id=b>b</p>",
		"cdata unclosed":    `<svg><text><![CDATA[<b>never</b> ends`,
		"cdata empty":       `<svg><![CDATA[]]><text>t</text><![CDATA[>]]></svg><p>x</p>`,
		"cdata in html":     `<p><![CDATA[x > <b>y</b>]]></p><div><![CDATA[<i>z</i>]]></div>`,
		"math cdata":        `<math><mi><![CDATA[<i>a</i>]]></mi><![CDATA[<b>b</b>]]></math><p>c</p>`,
		"desc cdata":        `<svg><desc><![CDATA[<p>d</p>]]></desc><foreignObject><![CDATA[<p>f</p>]]><p>g</p></foreignObject></svg>`,
		"cdata no text":     `<svg><desc><p><b>x</p><![CDATA[]]></desc></svg><math><mi><p><s>y</p><![CDATA[]]></mi></math><p>z</p>`,
		"cdata nul":         "<svg><foreignObject><p><b>x</p><![CDATA[\x00]]></foreignObject></svg><p>y</p>",
		"cdata no end":      `<math><mi><i><![CDATA[]]></i></mi></math><svg><desc><p><b>x</p><![CDATA[`,
		"svg style":         `<svg><style><a title="</style><p>x</p>"></a></style><text>t</text></svg><p>after</p>`,
		"svg style cdata":   `<svg><style><![CDATA[</style><b>x</b>]]></style><text>t</text></svg><p>after</p>`,
		"svg style closed":  `<svg><style/><text>Hi</text></svg><p>x</p>`,
		"svg title":         `<svg><title><tspan title="</title><b>">tip</tspan></title><text>t</text></svg><p>after</p>`,
		"svg script":        `<svg><script><![CDATA[if (a < b) { c("</script><p>") }]]></script><text>t</text></svg><p>after</p>`,
		"svg textarea":      `<svg><textarea><g title="</textarea><p>">x</g></textarea></svg><p>after</p>`,
		"svg plaintext":     `<svg><plaintext></plaintext><text>t</text></svg><p>after</p>`,
		"svg iframe xmp":    `<svg><iframe><g id="</iframe><p>"/></iframe><xmp><g id="</xmp><p>"/></xmp><noscript><g/></noscript></svg><p>z</p>`,
		"nested svg style":  `<svg><style><svg><style><svg><style><a title="</style><p>"></a></style></svg></style></svg></style></svg><p>x</p>`,
		"integration point": `<svg><foreignObject><style><a title="</style>"></style><p>f</p></foreignObject></svg><math><mi><style><i></style></mi><annotation-xml encoding="text/html"><title><b></title></annotation-xml></math>`,
		"select style":      `<select><style><option title="</style><option>">a</option></select><p>after</p>`,
		"select raw tags":   "<select><title><option>t</option></title><textarea>\n<option>u</option></textarea><xmp> <option>v</option></xmp><plaintext><option>w</option></select><p>after</p>",
		"select script":     `<select><script><option title="</script><option>">a</option></select><p>after</p>`,
		"svg with images": `<svg><style>.a{fill:red}</style><image href="` + img + `"/><![CDATA[<img src="` + img + `">]]>` +
			`<text><![CDATA[<b title="` + img + `">]]>t</text></svg><img src="` + img + `"><p>after</p>`,
		"textarea newline": "<textarea>&#10;x</textarea><textarea>&NewLine;&#x0A;y</textarea><textarea>&#x0a z</textarea><textarea>\n&#10;w</textarea>" +
			"<svg><textarea>&#10;v</textarea></svg><p>after</p>",
		"closed raw text": "<head><script src=a.js />var a;</script></head><p>x</p><textarea/>t</textarea><p>y</p>",
		"icons":           strings.Repeat(`<p>i</p><svg viewBox="0 0 8 8"><title>Icon</title><style>.s{stroke:#000}</style><path class="s" d="M0 0L8 8"/></svg>`, 20),
	}
}

// markRe matches a parse's marks (see newMarker), which are random: none may be in what a parse
// finds.
var markRe = regexp.MustCompile(`data-local-review-[0-9a-f]{16}`)

// The pages parse the same each time, with no mark of the parse in their text, fingerprints and
// selectors, and the elements as the parser builds them from the page itself.
func TestForeignContentParsesTheSameEachTime(t *testing.T) {
	for name, src := range foreignPages() {
		first := pageDump(parsePage(src))
		if again := pageDump(parsePage(src)); again != first {
			t.Errorf("%s: parsed twice, the parses differ:\n%s\n%s", name, first, again)
		}
		if markRe.MatchString(first) {
			t.Errorf("%s: a mark is in the parse:\n%s", name, first)
		}
		if got, want := render(t, parsePage(src).html), render(t, parsed(t, src)); got != want {
			t.Errorf("%s: the tree is not the parser's:\n%s\n%s", name, got, want)
		}
	}
}

// parsed is the <html> element of src as the parser builds it.
func parsed(t *testing.T, src string) *html.Node {
	t.Helper()
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	for n := root.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == html.ElementNode {
			return n
		}
	}
	return nil
}

func render(t *testing.T, n *html.Node) string {
	t.Helper()
	var b bytes.Buffer
	if n != nil {
		if err := html.Render(&b, n); err != nil {
			return "render: " + err.Error()
		}
	}
	return b.String()
}

// The page's text is what the parser has as its text, from where the source has it: the text of a
// CDATA section in an SVG, the elements after one, an SVG's <style> or <plaintext> that has tags.
func TestForeignContentText(t *testing.T) {
	pages := foreignPages()
	for _, c := range []struct {
		page, text string
		// The element at css has text fp, and its source is at.
		css, fp, at string
	}{
		{"svg cdata", "x > <b>y</b> & zafter", "body > svg > text", "x > <b>y</b> & z", "<text><![CDATA[x > <b>y</b> &amp; z]]></text>"},
		{"svg cdata", "x > <b>y</b> & zafter", "body > p", "after", "<p>after</p>"},
		{"svg cdata tags", "a\n1 < 2 <i class=\"k\">it</i>\n\nb", "#t", `1 < 2 <i class="k">it</i>`, `<text id=t><![CDATA[1 < 2 <i class="k">it</i>]]></text>`},
		{"svg cdata tags", "a\n1 < 2 <i class=\"k\">it</i>\n\nb", "#b", "b", "<p id=b>b</p>"},
		{"cdata unclosed", "<b>never</b> ends", "body > svg > text", "<b>never</b> ends", "<text><![CDATA[<b>never</b> ends"},
		{"cdata in html", " y]]>z]]>", "body > div", "z]]>", "<div><![CDATA[<i>z</i>]]></div>"},
		{"math cdata", "<i>a</i><b>b</b>c", "body > math > mi", "<i>a</i>", "<mi><![CDATA[<i>a</i>]]></mi>"},
		{"svg style", "tafter", "body > svg > text", "t", "<text>t</text>"},
		{"svg style", "tafter", "body > p", "after", "<p>after</p>"},
		{"svg style cdata", "tafter", "body > svg > style", "</style><b>x</b>", "<style><![CDATA[</style><b>x</b>]]></style>"},
		{"svg style closed", "Hix", "body > svg > text", "Hi", "<text>Hi</text>"},
		{"svg style closed", "Hix", "body > p", "x", "<p>x</p>"},
		{"svg title", "tafter", "body > svg > text", "t", "<text>t</text>"},
		{"svg script", "tafter", "body > p", "after", "<p>after</p>"},
		{"svg textarea", "after", "body > p", "after", "<p>after</p>"},
		{"svg plaintext", "tafter", "body > svg > text", "t", "<text>t</text>"},
		{"svg plaintext", "tafter", "body > p", "after", "<p>after</p>"},
		{"nested svg style", "x", "body > p", "x", "<p>x</p>"},
		{"select style", "aafter", "body > select > option", "a", "<option title=\"</style><option>\">a</option>"},
		{"select style", "aafter", "body > p", "after", "<p>after</p>"},
		{"closed raw text", "xy", "head > script", "var a;", "<script src=a.js />var a;</script>"},
		{"closed raw text", "xy", "body > textarea", "t", "<textarea/>t</textarea>"},
	} {
		p := parsePage(pages[c.page])
		if p.text != c.text {
			t.Errorf("%s: text %q, want %q", c.page, p.text, c.text)
		}
		n := p.query(c.css)
		if n == nil {
			t.Errorf("%s: no %s", c.page, c.css)
			continue
		}
		s, ok := p.at[n]
		if fp := p.fingerprint(n); fp != c.fp || !ok || p.src[s.from:s.to] != c.at {
			t.Errorf("%s: %s is %q at %v %q, want %q at %q", c.page, c.css, fp, ok, p.src[s.from:s.to], c.fp, c.at)
		}
	}
}

// Text selected in an SVG's CDATA section is quoted from its source, and the quote's source shows
// that text again.
func TestForeignContentQuotes(t *testing.T) {
	src := foreignPages()["svg cdata tags"]
	q, err := PageQuote(src, &Quote{Exact: "2 <i class"})
	if err != nil || q.Exact != "2 <i class" {
		t.Fatalf("quote %+v %v", q, err)
	}
	from, to, _ := FindQuote(src, q)
	if back := ShownQuote(NewContent(src), from, to); back == nil || back.Exact != "2 <i class" {
		t.Errorf("shown %+v", back)
	}
}

// Random pages of SVG, MathML, <select>, raw text elements and CDATA sections, one in another,
// parse as the parser builds them, with no mark of the parse in them.
func TestForeignContentRandomly(t *testing.T) {
	pieces := []string{"<svg>", "</svg>", "<math>", "</math>", "<select>", "</select>", "<style>", "</style>", "<title>",
		"</title>", "<script>", "</script>", "<textarea>", "</textarea>", "<xmp>", "<iframe>", "<noscript>", "<noembed>",
		"<noframes>", "<plaintext>", "<style/>", "<title/>", "<![CDATA[", "]]>", "<foreignObject>", "</foreignObject>",
		"<desc>", "<mi>", "<mtext>", "<annotation-xml encoding=text/html>", "</annotation-xml>", "<text>", "</text>",
		"<p>", "</p>", "<div>", "<option>", "<table>", "<td>", "<template>", "</template>", "<colgroup>", "<col>",
		"<frameset>", "<!--", "-->", "<a title=\"", "\">", "\"", "'", ">", "<", "</", "x", " ", "\n", "&amp;", "<img alt=x>"}
	rng := rand.New(rand.NewSource(65))
	for i := range 4000 {
		var b strings.Builder
		for range 1 + rng.Intn(30) {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		src := b.String()
		p := parsePage(src)
		dump := pageDump(p)
		if markRe.MatchString(dump) || dump != pageDump(parsePage(src)) {
			t.Fatalf("random page %d %q: a mark is in the parse, or parsed twice the parses differ:\n%s", i, src, dump)
		}
		// (A <frameset> the parser reads takes the place of the body, with what the parser read
		// in it: what is read otherwise in it can't be found out, nor does it show.)
		if got, want := render(t, p.html), render(t, parsed(t, src)); got != want && !strings.Contains(want, "<frameset") {
			t.Fatalf("random page %d %q: the tree is not the parser's:\n%s\n%s", i, src, got, want)
		}
	}
}
