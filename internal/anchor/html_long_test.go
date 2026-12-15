package anchor

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// inlineImage is base64 standing in for an image's data, of about n bytes.
func inlineImage(n int) string {
	const chunk = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg"
	return strings.Repeat(chunk, n/len(chunk)+1)[:n] + "=="
}

// pageOfImages is an HTML page of about size bytes: sections of a paragraph and an image inline,
// each image's data imgSize bytes.
func pageOfImages(size, imgSize int) string {
	img := inlineImage(imgSize)
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html><head><title>Figures</title></head>\n<body>\n")
	for i := 1; b.Len() < size; i++ {
		fmt.Fprintf(&b, "<section><p>Figure text %d</p>\n<img src=\"data:image/png;base64,%s\">\n</section>\n", i, img)
	}
	b.WriteString("</body></html>\n")
	return b.String()
}

// pageDump is everything a parse finds that selectors are made of and found by: the page's text
// and the source of each of its bytes, the ids, and each element (in order) with its attributes,
// where it is in the source and its lines, its CSS path, its text's fingerprint and its selector;
// and the tree as the parser built it.
func pageDump(p *page) string {
	var b strings.Builder
	fmt.Fprintf(&b, "text %q\nat %v\nids %v\n", p.text, p.textAt, p.ids)
	for _, n := range p.order {
		s, ok := p.at[n]
		start, end := 0, 0
		if ok {
			start, end = p.lines(s)
		}
		e := p.element(n)
		fmt.Fprintf(&b, "<%s ns=%q %q> at %v %v lines %d-%d css %q fp %q el %q %q %q", n.Data, n.Namespace, n.Attr, ok, s, start, end,
			p.cssPath(n), p.fingerprint(n), e.CSS, e.Tag, e.Text)
		if e.Fallback != nil {
			fmt.Fprintf(&b, " fallback %+v", *e.Fallback)
		}
		b.WriteByte('\n')
	}
	if p.html != nil {
		var r bytes.Buffer
		if err := html.Render(&r, p.html); err != nil {
			fmt.Fprintf(&b, "render: %v", err)
		}
		b.WriteString(r.String())
	}
	return b.String()
}

// sameParse checks that parsing src with quoted values of at least min bytes cut finds what
// parsing it in full does, with no mark of either parse in it. The page may have what looks like
// a mark (a fuzzed one, say): each parse's marks are its own, at random, so a mark of one parse
// in what it finds isn't in what the other finds, and a mark in both is the page's.
func sameParse(t *testing.T, name, src string, min int) {
	t.Helper()
	want, got := pageDump(parseLong(src, 0)), pageDump(parseLong(src, min))
	for _, d := range [][2]string{{want, got}, {got, want}} {
		for _, m := range markRe.FindAllString(d[0], -1) {
			if !strings.Contains(d[1], m) {
				t.Errorf("%s (values from %d bytes cut): a mark %s is in the parse:\n%.2000q", name, min, m, d[0])
				break
			}
		}
	}
	if got != want {
		i := 0
		for i < len(got) && i < len(want) && got[i] == want[i] {
			i++
		}
		t.Errorf("%s (values from %d bytes cut): the parses differ at byte %d:\ncut:  %.300q\nfull: %.300q\nsource %.500q",
			name, min, i, got[max(0, i-100):], want[max(0, i-100):], src)
	}
}

// longPages are pages with long attribute values where a tag has them, and where only
// something like a tag has them: in scripts, styles, comments, text and the like.
func longPages() map[string]string {
	img := "data:image/png;base64," + inlineImage(3000)
	svg := "data:image/svg+xml;utf8,<svg xmlns='http://www.w3.org/2000/svg'><rect width='10' height='10'/></svg>" + strings.Repeat(" ", 1200)
	long := strings.Repeat("Lorem ipsum dolor sit amet. ", 60)
	return map[string]string{
		"images": pageOfImages(40_000, 3000),
		"quotes and spaces": `<p>a</p><img src = "` + img + `" alt=''><img src='` + img + `'><img SRC  =  '` + img + `'/>` +
			`<img src="` + img + `"/><p>b</p><img src="` + img + `" / ><img/src="` + img + `">`,
		"attributes": `<body><a href="` + img + `">link</a><video poster="` + img + `"><source srcset="` + img + ` 2x"></video>` +
			`<div style="background: url('` + img + `')">styled</div><p data-x="` + long + `" title="` + long + `">t</p>` +
			`<img alt="` + long + `"><img title="  ` + long + `  "><input value="` + long + `"><span id="` + long + `">i</span>` +
			`<span class="` + long + ` k">c</span><span class="k">d</span><object data="` + svg + `"></object></body>`,
		"fingerprints": "<img src=\"  data:  " + strings.Repeat("a b\t\nc ", 400) + "\"><img src=\"" + strings.Repeat("\u00a0", 600) +
			"x\"><img src=\"" + strings.Repeat(" ", 1100) + "\"><img src='" + strings.Repeat("é", 700) + "'>",
		"in svg": `<svg><image href="` + img + `"/><image xlink:href="` + img + `"></image><style>.a{x:"` + long + `"}</style>` +
			`<title>T</title><foreignObject><img src="` + img + `"></foreignObject></svg><math><annotation-xml encoding="` + long +
			`"><p>m</p></annotation-xml></math>`,
		"cdata": `<svg><![CDATA[x><img src="` + img + `">]]><text>s</text></svg><p>after</p>` +
			`<svg><![CDATA[<img src="` + img + `">]]></svg>`,
		"svg style ends early": `<svg><style><x y="</style><img src="` + img + `"><p>z</p></svg>`,
		"in scripts and styles": `<script>var s = "` + long + `"; var t='` + img + `'; x="</script><img src='` + img + `'>"</script>` +
			`<style>a{b:url("` + img + `")}</style><p>p</p><textarea>q="` + long + `"</textarea><title>t='` + long + `'</title>` +
			`<noscript><img src="` + img + `"></noscript><xmp>a="` + long + `"</xmp><iframe x="` + long + `"></iframe>`,
		"in comments and text": `<!-- <img src="` + img + `"> --><p>x = "` + long + `" said</p><!doctype html x="` + long + `">` +
			`<? a="` + long + `" ?><p>y</p></p a="` + long + `"><p>z</p><!x="` + long + `">`,
		"not quite tags": `<p>it's a="` + long + `<img src="` + img + `">"</p><p>b='` + long + `'</p>`,
		"references and newlines": `<img src="` + img + `&amp;x"><img alt="` + long + "\r\n" + long + `"><img alt="` + long +
			"\x00" + `"><p>Fish &amp; chips` + "\r\n" + `caf&eacute;</p><img src="` + img + `">`,
		"unquoted": `<img src=` + img + `><img src=` + img + `/><p a=` + long[:5] + `>u</p><img alt="` + long + `"/>`,
		"odd tags": `<p a="x"b="` + long + `">1</p><a =x="` + long + `">2</a><p /a="` + long + `">3</p><p a=` +
			"\n\t" + `"` + long + `"` + "\f>4</p><img a=\"" + long + `"src="` + img + `">`,
		"tables and formatting": `<table><tr><td>c</td><img src="` + img + `"><td><input type="hidden" value="` + long + `">` +
			`<input type="` + long + `"></td></tr></table><a href="` + img + `"><b class="` + long + `">x<p>y</a>z</b>` +
			`<b title="` + long + `"><b title="` + long + `"><b title="` + long + `"><b title="` + long + `"><p>noah</b></b></b></b>`,
		"html and body twice": `<html lang="` + long + `"><body class="` + long + `"><p>x</p><html data-a="` + long + `">` +
			`<body data-b="` + img + `" id="b"><p>y</p></body></html>`,
		"values in values": `<p title='&amp; x="` + long + `"'>t</p><p title="&quot; y='` + img + `'">u</p><p title="a'b" c='` + img + `'>v</p>`,
		"compared values": `<table><input type="hidden">0</table><input type='HIDDEN'><math><annotation-xml encoding="text/html">` +
			`<p>x</p></annotation-xml><annotation-xml encoding="Application/XHTML+XML"><p>y</p></annotation-xml></math>`,
		"template":        `<template><img src="` + img + `"><p>t</p></template><p>u</p>`,
		"plaintext":       `<p>a</p><plaintext><img src="` + img + `">`,
		"ends in a tag":   `<p>x</p><img src="` + img + `"`,
		"ends in a value": `<p>x</p><img src="` + img,
		"select":          `<select><option>a<textarea x="` + long + `"></textarea><img src="` + img + `"></select>`,
		"non-ascii":       "<p>日本語のテキスト</p><img alt=\"画像" + strings.Repeat("あ", 500) + "\" src=\"" + img + "\"><p>✓ done</p>",
		"crlf":            strings.ReplaceAll(pageOfImages(20_000, 2000), "\n", "\r\n"),
	}
}

// authorMarks is a page with what looks like a parse's marks (see newMarker) in its own text,
// attributes and ids, which a parse finds as they are.
const authorMarks = `<p title="data-local-review-deadbeefdeadbeef">x</p><p>see data-local-review-0123456789abcdef here</p>` +
	`<p class="data-local-review-0123456789abcdef k" id="data-local-review-fedcba9876543210">y</p>` +
	`<p DATA-LOCAL-REVIEW-ABCDEF0123456789="1" data-local-review-abcdef0123456789.1.>z</p><!--data-local-review-deadbeefdeadbeef.0.-->` +
	`<svg><text><![CDATA[data-local-review-deadbeefdeadbeef.2.]]></text></svg><img alt="&#100;ata-local-review-deadbeefdeadbeef">`

// Parsing with long values cut finds exactly what parsing in full does, wherever values are,
// cut from 1 byte up (most values in the test pages then) and from the length pages use.
func TestCutValuesParseTheSame(t *testing.T) {
	pages := longPages()
	for name, src := range foreignPages() {
		pages[name] = src
	}
	pages["site"] = site
	pages["author marks"] = authorMarks
	for _, f := range []string{"../../web/index.html", "../../web/dist/index.html"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		pages[f] = string(data)
	}
	for name, src := range map[string]string{
		"spans":     "<ul>\n<li>one\n<li>two\n</ul>\n<p>a<br>b\n<div>x</div>",
		"ends":      "<p>A\n<div>B</div></p>\n<dl><dt>term<dd>def</dl>\n<table><tr><td>1<td>2<tr><td>3</table>\n<select><option>a<optgroup label=g><option>b</select>\n<p>x<ul><li>y</ul>",
		"made up":   "<title>T</title>\nHello <b>there</b>",
		"hostile":   "<body>\n<p data-local-review-at=\"-1\">a</p>\n<p data-local-review-at=\"0\" data-local-review-at=\"5\">d</p>\n</body>\n",
		"text":      "<p>Fish &amp; chips\r\n<b>to go</b></p><script>var x = '<b>';</script><p>caf&eacute; &copy;2026 &nope; a&b</p>",
		"odd names": "<!doctype html><html><body>\n<my_widget-box><p>Hello</p></my_widget-box>\n<a:b><p>Odd</p></a:b>\n<x-é><p>Accented</p></x-é>\n</body></html>\n",
	} {
		pages[name] = src
	}
	for name, src := range pages {
		for _, min := range []int{1, 2, 16, 100, longValue} {
			sameParse(t, name, src, min)
		}
	}
}

// The long values of ordinary pages are all cut on the first parse: none is read in full again.
func TestLongValuesAreCut(t *testing.T) {
	pages := longPages()
	for _, name := range []string{"images", "quotes and spaces", "attributes", "fingerprints", "in svg", "odd tags",
		"html and body twice", "template", "non-ascii", "crlf"} {
		src := pages[name]
		cuts := longValues(src, longValue)
		if len(cuts) == 0 {
			t.Errorf("%s: no long value", name)
		}
		if _, bad, _ := parseCut(src, cuts, nil); bad != nil {
			t.Errorf("%s: %d of %d values not cut", name, len(bad), len(cuts))
		}
	}
	src := pageOfImages(100_000, 5000)
	if cuts := longValues(src, longValue); len(cuts) != strings.Count(src, "<img") {
		t.Errorf("%d values cut, want one an image", len(cuts))
	}
}

// Random pages of tag-like pieces, quotes and long runs parse the same with values cut.
func TestCutValuesParseTheSameRandomly(t *testing.T) {
	pieces := []string{"<p>", "</p>", "<img src=", "<a href=", "<b>", "</b>", "<div class=", ">", "/>", "\"", "'", "=", " ",
		"\n", "\r\n", "<script>", "</script>", "<style>", "</style>", "<!--", "-->", "<![CDATA[", "]]>", "<svg>", "</svg>",
		"<math>", "<table>", "<tr>", "<td>", "<textarea>", "</textarea>", "<title>", "</title>", "<template>", "</template>",
		"<select>", "<option>", "<noscript>", "&amp;", "&", "é", "\x00", "text", "<", "</", "<!", "<?", "x=", "a", "id=", "alt=",
		"<html class=", "<body id=", "<input type=hidden value=", "<plaintext>"}
	rng := rand.New(rand.NewSource(63))
	for i := range 3000 {
		var b strings.Builder
		for range 1 + rng.Intn(40) {
			if rng.Intn(6) == 0 {
				b.WriteString(strings.Repeat(string("xé b<>/"[rng.Intn(7)]), 1+rng.Intn(30)))
			} else {
				b.WriteString(pieces[rng.Intn(len(pieces))])
			}
		}
		src := b.String()
		for _, min := range []int{1, 4, 12} {
			sameParse(t, fmt.Sprintf("random page %d", i), src, min)
		}
	}
}

func FuzzCutValues(f *testing.F) {
	for _, src := range longPages() {
		f.Add(src[:min(len(src), 5000)])
	}
	for _, src := range foreignPages() {
		f.Add(src[:min(len(src), 5000)])
	}
	f.Add(site)
	f.Add(authorMarks)
	f.Fuzz(func(t *testing.T, src string) {
		for _, min := range []int{1, 3} {
			sameParse(t, "fuzzed", src, min)
		}
	})
}

// firstWords is the fingerprint of an attribute's text by the rule's own words, read only as far
// as it takes.
func TestFirstWords(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	runes := []string{"a", "é", " ", "\t", "\n", "\u00a0", "\u0085", "\u3000", "\ufeff", "\xe2\x82", "\xff", "x", "日"}
	for range 5000 {
		var b strings.Builder
		for range rng.Intn(30) {
			b.WriteString(runes[rng.Intn(len(runes))])
		}
		s := b.String()
		for _, n := range []int{1, 3, 10, FingerprintLen} {
			if got, want := firstWords(s, n), firstRunes(strings.Join(strings.Fields(s), " "), n); got != want {
				t.Fatalf("%q %d: %q, want %q", s, n, got, want)
			}
		}
	}
}

// Selectors made in a page with images inline are found again in it, and the text quoted from it.
func TestSelectorsInPageOfImages(t *testing.T) {
	src := pageOfImages(200_000, 20_000)
	c := NewContent(src)
	for _, css := range []string{"body > section:nth-of-type(3) > p", "body > section:nth-of-type(5) > img", "body > section:nth-of-type(2)"} {
		e := mustElement(t, src, css)
		f, ok := Find(&Selector{Type: TypeHTMLElement, Element: e}, c)
		if !ok || f.CSS != css || f.ByText {
			t.Errorf("%s: found %+v %v", css, f, ok)
		}
		full := parseLong(src, 0)
		if n := full.query(css); !reflect.DeepEqual(*e, *full.element(n)) {
			t.Errorf("%s: %+v", css, e)
		}
	}
	img := mustElement(t, src, "body > section:nth-of-type(5) > img")
	if img.Text != firstRunes("data:image/png;base64,"+inlineImage(20_000), FingerprintLen) {
		t.Errorf("image fingerprint %q", img.Text)
	}
	q, err := PageQuote(src, &Quote{Exact: "Figure text 4"})
	if err != nil || q.Exact != "Figure text 4" {
		t.Fatalf("quote %+v %v", q, err)
	}
	from, to, _ := FindQuote(src, q)
	if from != strings.Index(src, "Figure text 4") || LineAt(src, from) != 4+3*3 {
		t.Errorf("quote at %d-%d line %d", from, to, LineAt(src, from))
	}
	if back := ShownQuote(c, from, to); back == nil || back.Exact != "Figure text 4" {
		t.Errorf("shown %+v", back)
	}
}

// BenchmarkParseInlineImages makes the selector of an element in pages of 2, 20 and 60 MB, most of
// it images inline of 1 MB each, as ElementAt does: with long values cut, and read in full.
func BenchmarkParseInlineImages(b *testing.B) {
	for _, mb := range []int{2, 20, 60} {
		src := pageOfImages(mb<<20, 1<<20)
		for _, c := range []struct {
			name string
			min  int
		}{{"cut", longValue}, {"full", 0}} {
			b.Run(fmt.Sprintf("%dMB/%s", mb, c.name), func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					p := parseLong(src, c.min)
					n := p.query("body > section:nth-of-type(2) > p")
					if n == nil {
						b.Fatal("no element")
					}
					p.element(n)
				}
			})
		}
	}
}

// Parsing a page of images inline takes memory for its tags and text, not for its images: the
// shortened source the parse reads isn't sized by the page.
func TestCutParseMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("parses a 40 MB page")
	}
	src := pageOfImages(40<<20, 1<<20)
	if _, err := ElementAt(src, "body > section:nth-of-type(2) > p"); err != nil { // warm up
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := ElementAt(src, "body > section:nth-of-type(2) > p"); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > uint64(len(src)/10) {
		t.Errorf("parsing a page of %d bytes allocated %d bytes", len(src), n)
	}
}
