package anchor

import (
	"strings"
	"testing"
)

const site = `<!doctype html>
<html>
<head>
  <title>Tips</title>
  <link rel="stylesheet" href="css/site.css">
</head>
<body>
  <header id="top">
    <h1>Tip calculator</h1>
  </header>
  <main>
    <p class="lead intro">Works out tips &amp; splits
      bills.</p>
    <p>Enter the bill below.</p>
    <ul>
      <li>Fast</li>
      <li class="x">Fair</li>
    </ul>
    <table><tr><td>Bill</td><td>50.00</td></tr></table>
    <img src="img/logo.png">
  </main>
</body>
</html>
`

func mustElement(t *testing.T, src, css string) *Element {
	t.Helper()
	e, err := ElementAt(src, css)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestElementSelectors(t *testing.T) {
	for _, c := range []struct{ css, want, tag, text, fallback string }{
		{"#top > h1", "#top > h1", "h1", "Tip calculator", "Tip calculator"},
		{"body > main > p.lead", "body > main > p.lead", "p", "Works out tips & splits bills.", "Works out tips &amp; splits"},
		{"body > main > p:nth-of-type(1)", "body > main > p.lead", "p", "Works out tips & splits bills.", "Works out tips &amp; splits"},
		{"body > main > p:nth-of-type(2)", "body > main > p:nth-of-type(2)", "p", "Enter the bill below.", "Enter the bill below."},
		{"body > main > ul > li:nth-of-type(2)", "body > main > ul > li.x", "li", "Fair", "Fair"},
		// The parser adds a tbody the source doesn't have, as a browser does.
		{"body > main > table > tbody > tr > td:nth-of-type(2)", "body > main > table > tbody > tr > td:nth-of-type(2)", "td", "50.00", "50.00"},
		{"body > main > img", "body > main > img", "img", "img/logo.png", ""},
		{"body", "body", "body", "Tip calculator Works out tips & splits bills. Enter the bill below. Fast Fair Bi", "Tip calculator"},
	} {
		e := mustElement(t, site, c.css)
		fb := ""
		if e.Fallback != nil {
			fb = e.Fallback.Exact
		}
		if e.CSS != c.want || e.Tag != c.tag || e.Text != c.text || fb != c.fallback {
			t.Errorf("%s: got %q %q %q %q", c.css, e.CSS, e.Tag, e.Text, fb)
		}
	}
	for _, bad := range []string{"body > main > p:nth-of-type(3)", "#nope", "div", "p[x]", "body >", ""} {
		if _, err := ElementAt(site, bad); err == nil {
			t.Errorf("%q: found", bad)
		}
	}
}

// A tag a CSS path can name as it is (a custom element with an underscore) is in the path; one
// that isn't a CSS identifier (a:b) is * at its place among its parent's elements. Either way the
// path reads back to the element.
func TestElementOddTagNames(t *testing.T) {
	const src = `<!doctype html><html><body>
<my_widget-box><p>Hello</p></my_widget-box>
<h1>Title</h1>
<a:b><p>Odd</p></a:b>
<a:b><p>Odder</p></a:b>
<x-é><p>Accented</p></x-é>
</body></html>
`
	for _, c := range []struct{ css, text string }{
		{"body > my_widget-box > p", "Hello"},
		{"body > *:nth-child(3) > p", "Odd"},
		{"body > *:nth-child(4) > p", "Odder"},
		{"body > *:nth-child(5) > p", "Accented"},
		{"body > *:nth-child(4)", "Odder"},
	} {
		e := mustElement(t, src, c.css)
		if e.CSS != c.css || e.Text != c.text {
			t.Errorf("%s: got %q %q", c.css, e.CSS, e.Text)
		}
	}
	if e := mustElement(t, src, "body > *:nth-child(3)"); e.Tag != "a:b" {
		t.Errorf("tag %q", e.Tag)
	}
	for _, bad := range []string{"body > *:nth-child(6)", "body > *:nth-child(0)", "body > a:b > p", "body > *.x"} {
		if _, err := ElementAt(src, bad); err == nil {
			t.Errorf("%q: found", bad)
		}
	}
}

func TestFindElement(t *testing.T) {
	lead := mustElement(t, site, "body > main > p.lead")
	enter := mustElement(t, site, "body > main > p:nth-of-type(2)")
	cell := mustElement(t, site, "body > main > table > tbody > tr > td:nth-of-type(2)")
	logo := mustElement(t, site, "body > main > img")
	for _, c := range []struct {
		name string
		e    *Element
		src  string
		// where it is found: lines, the path now, found only by its text; or not found
		start, end int
		css        string
		byText, ok bool
	}{
		{"unchanged", enter, site, 14, 14, "body > main > p:nth-of-type(2)", false, true},
		{"over two lines", lead, site, 12, 13, "body > main > p.lead", false, true},
		{"in a table", cell, site, 19, 19, "body > main > table > tbody > tr > td:nth-of-type(2)", false, true},
		{"an image", logo, site, 20, 20, "body > main > img", false, true},
		{"a sibling inserted before it", enter,
			strings.Replace(site, "    <p>Enter", "    <p>New first paragraph.</p>\n    <p>Enter", 1),
			15, 15, "body > main > p:nth-of-type(3)", false, true},
		{"its class changed", lead, strings.Replace(site, `class="lead intro"`, `class="summary"`, 1),
			12, 13, "body > main > p.summary", false, true},
		{"an id added", enter, strings.Replace(site, "<p>Enter", `<p id="enter" data-x="1">Enter`, 1),
			14, 14, "#enter", false, true},
		{"moved into another element", enter,
			strings.Replace(strings.Replace(site, "    <p>Enter the bill below.</p>\n", "", 1), "<h1>Tip calculator</h1>", "<h1>Tip calculator</h1><p>Enter the bill below.</p>", 1),
			9, 9, "#top > p", false, true},
		{"its text changed: found by its fallback quote", enter,
			strings.Replace(site, "Enter the bill below.", "Enter the bill below. Then press Tip.", 1),
			14, 14, "", true, true},
		{"its text changed completely", enter, strings.Replace(site, "Enter the bill below.", "Type an amount.", 1), 0, 0, "", false, false},
		{"deleted", enter, strings.Replace(site, "    <p>Enter the bill below.</p>\n", "", 1), 0, 0, "", false, false},
		{"inline markup added", enter, strings.Replace(site, "Enter the bill below.", "Enter the <b>bill below</b>.", 1),
			14, 14, "body > main > p:nth-of-type(2)", false, true},
		{"its image changed", logo, strings.Replace(site, "img/logo.png", "img/logo.svg", 1), 0, 0, "", false, false},
	} {
		f, ok := Find(&Selector{Type: TypeHTMLElement, Element: c.e}, NewContent(c.src))
		if ok != c.ok || f.Start != c.start || f.End != c.end || f.CSS != c.css || f.ByText != c.byText {
			t.Errorf("%s: got %+v %v", c.name, f, ok)
		}
	}
}

// An element's text is its text nodes' together: tags between words add no space.
func TestFingerprintIsTheTextAsShown(t *testing.T) {
	src := "<p>Hello <b>world</b>.</p>\n<div><span>a</span>\n  <span>b</span><script>x</script>c</div>\n<p>" + strings.Repeat("ab <i>c</i>d ", 20) + "</p>"
	for css, want := range map[string]string{
		"body > p:nth-of-type(1)": "Hello world.",
		"body > div":              "a bc",
		"body > p:nth-of-type(2)": strings.Repeat("ab cd ", 14)[:80],
	} {
		if e := mustElement(t, src, css); e.Text != want {
			t.Errorf("%s: %q, want %q", css, e.Text, want)
		}
	}
	// Fingerprints stored by the earlier rule, with a space for each tag, still match.
	for css, old := range map[string]string{
		"body > p:nth-of-type(1)": "Hello world .",
		"body > p:nth-of-type(2)": strings.Repeat("ab c d ", 12)[:80],
	} {
		f, ok := Find(&Selector{Type: TypeHTMLElement, Element: &Element{CSS: css, Tag: "p", Text: old}}, NewContent(src))
		if !ok || f.ByText || f.CSS != css {
			t.Errorf("%s by %q: %+v %v", css, old, f, ok)
		}
	}
}

// The fingerprint's rules, which the annotation script follows too (so that a picked element is
// found in the source by its text): whitespace is unicode.IsSpace's (U+00A0 and U+0085 are
// spaces, U+FEFF is not), and the text is cut to 80 code points with nothing added.
func TestFingerprintRules(t *testing.T) {
	long := strings.Repeat("é", 70) + " " + strings.Repeat("x", 30)
	src := "<p>a\u00a0\u00a0b\u0085c\u3000d</p><p>a\ufeffb</p><p>\n  " + long + "  </p><p>" + strings.Repeat("y", 79) + "  z</p>" +
		`<img alt="  the   logo "><p></p>`
	for css, want := range map[string]string{
		"body > p:nth-of-type(1)": "a b c d",
		"body > p:nth-of-type(2)": "a\ufeffb",
		"body > p:nth-of-type(3)": strings.Repeat("é", 70) + " " + strings.Repeat("x", 9),
		// Cut right after a space: the space stays (the script cuts the same text the same way).
		"body > p:nth-of-type(4)": strings.Repeat("y", 79) + " ",
		"body > img":              "the logo",
		"body > p:nth-of-type(5)": "",
	} {
		if e := mustElement(t, src, css); e.Text != want {
			t.Errorf("%s: %q, want %q", css, e.Text, want)
		}
	}
}

// A picked element is found by what the page showed: its path may lead elsewhere in the source
// (a script put a paragraph before it, or the file changed since it was picked).
func TestElementPicked(t *testing.T) {
	src := "<!doctype html><html><body><main>\n<p>First.</p>\n<p>Second.</p>\n<p>" + strings.Repeat("Long text ", 12) + "</p>\n</main></body></html>\n"
	long := strings.Repeat("Long text ", 8)
	for _, c := range []struct{ css, tag, text, want string }{
		{"body > main > p:nth-of-type(1)", "p", "First.", "body > main > p:nth-of-type(1)"},
		// The page's script put a paragraph first: the path leads to "First.", the text to "Second.".
		{"body > main > p:nth-of-type(3)", "p", "Second.", "body > main > p:nth-of-type(2)"},
		{"body > main > p:nth-of-type(2)", "p", "First.", "body > main > p:nth-of-type(1)"},
		// A long text, as the script cuts it.
		{"body > main > p:nth-of-type(4)", "p", long, "body > main > p:nth-of-type(3)"},
		{"body > main", "main", "First. Second. " + long[:65], "body > main"},
	} {
		e, err := ElementPicked(src, c.css, c.tag, c.text)
		if err != nil {
			t.Errorf("%s %q: %v", c.css, c.text, err)
			continue
		}
		if e.CSS != c.want {
			t.Errorf("%s %q: at %s, want %s", c.css, c.text, e.CSS, c.want)
		}
	}
	// What the source doesn't have (a script made it, or changed its text) is refused, not put on
	// the element at its path.
	for _, c := range []struct{ css, tag, text string }{
		{"body > main > p:nth-of-type(1)", "p", "Made by a script."},
		{"body > main > p:nth-of-type(1)", "div", "First."},
		{"body > main > p:nth-of-type(2)", "p", "Second, as the script changed it."},
		// The old rule's ellipsis isn't in the page's text.
		{"body > main > p:nth-of-type(3)", "p", long[:79] + "…"},
	} {
		if e, err := ElementPicked(src, c.css, c.tag, c.text); err == nil {
			t.Errorf("%s %q: found %s", c.css, c.text, e.CSS)
		} else if !strings.Contains(err.Error(), "not in the file as written") {
			t.Errorf("%s %q: %v", c.css, c.text, err)
		}
	}
}

func TestElementSpansTheSource(t *testing.T) {
	src := "<ul>\n<li>one\n<li>two\n</ul>\n<p>a<br>b\n<div>x</div>"
	p := parsePage(src)
	for css, want := range map[string]string{
		"body > ul > li:nth-of-type(1)": "<li>one\n",
		"body > ul > li:nth-of-type(2)": "<li>two\n",
		"body > ul":                     "<ul>\n<li>one\n<li>two\n</ul>",
		"body > p > br":                 "<br>",
		"body > div":                    "<div>x</div>",
		"body > p":                      "<p>a<br>b\n",
		"body":                          src,
	} {
		n := p.query(css)
		if n == nil {
			t.Fatalf("%s: not found", css)
		}
		if s := p.at[n]; src[s.from:s.to] != want {
			t.Errorf("%s: %q, want %q", css, src[s.from:s.to], want)
		}
	}
}

// Elements whose end tag is left out end where a browser ends them, not where a same-named end
// tag is, or at the end of the file.
func TestElementsEndAsTheBrowserEndsThem(t *testing.T) {
	src := "<p>A\n<div>B</div></p>\n<dl><dt>term<dd>def</dl>\n<table><tr><td>1<td>2<tr><td>3</table>\n" +
		"<select><option>a<optgroup label=g><option>b</select>\n<p>x<ul><li>y</ul>"
	p := parsePage(src)
	for css, want := range map[string]string{
		"body > p:nth-of-type(1)": "<p>A\n",
		"body > div":              "<div>B</div>",
		"body > dl > dt":          "<dt>term",
		"body > dl > dd":          "<dd>def",
		"body > table > tbody > tr:nth-of-type(1) > td:nth-of-type(1)": "<td>1",
		"body > table > tbody > tr:nth-of-type(1)":                     "<tr><td>1<td>2",
		"body > table > tbody > tr:nth-of-type(2)":                     "<tr><td>3",
		"body > select > option":                                       "<option>a",
		"body > p:nth-of-type(3)":                                      "<p>x",
		"body > ul > li":                                               "<li>y",
	} {
		n := p.query(css)
		if n == nil {
			t.Errorf("%s: not found", css)
			continue
		}
		if s := p.at[n]; src[s.from:s.to] != want {
			t.Errorf("%s: %q, want %q", css, src[s.from:s.to], want)
		}
	}
}

// Elements the parser makes up (html, head, body) span their text too, not just their elements.
func TestMadeUpElementsSpanTheirText(t *testing.T) {
	for _, c := range []struct{ src, css, want, fallback string }{
		{"Intro\n<p>Body</p>\nTail", "body", "Intro\n<p>Body</p>\nTail", "Intro"},
		{"Intro\n<p>Body</p>\nTail", "html", "Intro\n<p>Body</p>\nTail", "Intro"},
		{"Just text", "body", "Just text", "Just text"},
		{"<title>T</title>\nHello <b>there</b>", "body", "Hello <b>there</b>", "Hello"},
	} {
		p := parsePage(c.src)
		n := p.query(c.css)
		if n == nil {
			t.Fatalf("%q %s: not found", c.src, c.css)
		}
		s, ok := p.at[n]
		if !ok || c.src[s.from:s.to] != c.want {
			t.Errorf("%q %s: %v %q", c.src, c.css, ok, c.src[max(s.from, 0):max(s.to, 0)])
			continue
		}
		e := mustElement(t, c.src, c.css)
		if e.Fallback == nil || e.Fallback.Exact != c.fallback {
			t.Errorf("%q %s: fallback %+v", c.src, c.css, e.Fallback)
		}
	}
	f, ok := Find(&Selector{Type: TypeHTMLElement, Element: mustElement(t, "Intro\n<p>Body</p>\nTail", "body")}, NewContent("Intro\n<p>Body</p>\nTail"))
	if !ok || f.Start != 1 || f.End != 3 {
		t.Errorf("body found at %+v %v", f, ok)
	}
}

// A page's own attributes can't pass for the marks the parse puts on its elements.
func TestHostileAttributes(t *testing.T) {
	src := "<body>\n<p data-local-review-at=\"-1\">a</p>\n<p data-local-review-at=\"99999999999999999999\">b</p>\n" +
		"<p data-local-review-at=\"x\">c</p>\n<p data-local-review-at=\"0\" data-local-review-at=\"5\">d</p>\n" +
		"<p data-local-review-at=\"1\">e</p>\n</body>\n"
	for i, css := range []string{"body > p:nth-of-type(1)", "body > p:nth-of-type(2)", "body > p:nth-of-type(3)", "body > p:nth-of-type(4)", "body > p:nth-of-type(5)"} {
		e := mustElement(t, src, css)
		if want := string(rune('a' + i)); e.Text != want || e.Fallback == nil || e.Fallback.Exact != want {
			t.Errorf("%s: %+v", css, e)
		}
		f, ok := Find(&Selector{Type: TypeHTMLElement, Element: e}, NewContent(src))
		if !ok || f.Start != i+2 || f.End != i+2 {
			t.Errorf("%s found at %+v %v", css, f, ok)
		}
	}
}

func TestPageText(t *testing.T) {
	src := "<p>Fish &amp; chips\r\n<b>to go</b></p><script>var x = '<b>';</script><p>caf&eacute; &copy;2026 &nope; a&b</p>" +
		"<p>&copy2026 x &#169 y &#128 &notit; &ampamp &#59;</p>"
	p := parsePage(src)
	if want := "Fish & chips\nto gocafé ©2026 &nope; a&b©2026 x © y € ¬it; &amp ;"; p.text != want {
		t.Fatalf("text %q, want %q", p.text, want)
	}
	for i := range p.text {
		if s := p.textAt[i]; s.from < 0 || s.to > len(src) || s.from >= s.to {
			t.Fatalf("byte %d maps to %v", i, s)
		}
	}
	// Text selected on the page is quoted from the source.
	for _, c := range []struct{ exact, prefix, want string }{
		{"chips\nto go", "", "chips\r\n<b>to go"},
		{"& chips", "", "&amp; chips"},
		{"café", "", "caf&eacute;"},
		{"a&b", "", "a&b"},
		{"©2026", "a&b", "&copy2026"},
		{"x © y", "", "x &#169 y"},
		{"€ ¬it;", "", "&#128 &notit;"},
		{"&amp", "", "&ampamp"},
	} {
		q, err := PageQuote(src, &Quote{Exact: c.exact, Prefix: c.prefix})
		if err != nil || q.Exact != c.want {
			t.Errorf("%q: %+v %v", c.exact, q, err)
			continue
		}
		// And back: the source shows the same text.
		from, to, _ := FindQuote(src, q)
		if back := ShownQuote(NewContent(src), from, to); back == nil || back.Exact != c.exact {
			t.Errorf("%q shows %+v", q.Exact, back)
		}
	}
	if _, err := PageQuote(src, &Quote{Exact: "var x"}); err == nil {
		t.Error("found a script's text")
	}
	// Several occurrences: the context decides.
	two := "<p>tip</p><p>no tip here</p>"
	q, err := PageQuote(two, &Quote{Exact: "tip", Prefix: "no ", Suffix: " here"})
	if err != nil || q.Position != 16 {
		t.Errorf("second tip: %+v %v", q, err)
	}
	if ShownQuote(NewContent(src), strings.Index(src, "<script>"), strings.Index(src, "</script>")) != nil {
		t.Error("a script shows text")
	}
}

func TestIsHTML(t *testing.T) {
	for p, want := range map[string]bool{"index.html": true, "a/b.HTM": true, "x.xhtml": false, "html": false, "a.html.txt": false} {
		if IsHTML(p) != want {
			t.Errorf("%s", p)
		}
	}
}
