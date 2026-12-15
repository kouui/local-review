package anchor

// HTML pages, for html-element selectors and the preview: the element tree as a browser builds
// it, where each element sits in the source, CSS paths to elements, and the page's text as the
// browser shows it (so text selected on the rendered page can be found in the source).

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// FingerprintLen is how many characters of an element's text its selector stores.
const FingerprintLen = 80

// fallbackLen is how many characters of an element's first text its fallback quote takes at most:
// a short start of the text survives more edits than the whole of it.
const fallbackLen = 40

// IsHTML reports whether a file is shown as a page in the preview.
func IsHTML(p string) bool {
	ext := strings.ToLower(path.Ext(p))
	return ext == ".html" || ext == ".htm"
}

// newMarker names the attribute the parser carries from each start tag to its element, so an
// element knows where it starts in the source; it is removed again once the tree is built. The
// name is new for each parse, so a page can't have an attribute of that name itself (and make
// an element start somewhere else, or nowhere).
func newMarker() string {
	var b [8]byte
	rand.Read(b[:])
	return "data-local-review-" + hex.EncodeToString(b[:])
}

// unshown elements hold text that a page doesn't show (or not as text of the page).
var unshown = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "title": true,
	"textarea": true, "xmp": true, "iframe": true, "noembed": true, "noframes": true}

var voids = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true}

// span is a range of source bytes [from, to).
type span struct{ from, to int }

// page is a parsed HTML file.
type page struct {
	src   string
	html  *html.Node // the <html> element
	at    map[*html.Node]span
	order []*html.Node // elements in document order
	ids   map[string]int
	// text is the page's text, without what it doesn't show; textAt is the source of each byte.
	text   string
	textAt []span
	fps    map[*html.Node]string
}

type token struct {
	start      bool // a start tag that may have content
	name       string
	from, to   int
	end        bool
	selfClosed bool
}

// longValue is the length from which a quoted attribute value (an image's data: URI, say) is
// left out of what the tokenizer and the parser read (see parseLong).
const longValue = 1 << 10

// parsePage parses src as a browser would.
func parsePage(src string) *page { return parseLong(src, longValue) }

// parseLong parses src as parsePage does, reading quoted attribute values of at least min bytes
// as short placeholders: a page with many images inline is a few elements and megabytes of
// base64, and the tokenizer and the parser would go through every byte of it, and copy it, only
// to read it as one attribute. What it finds is what parsing all of src finds, to the byte: the
// values are put back in the elements, and the source positions are those in src.
//
// What may be a long quoted value is found by a quick scan (longValues), which doesn't know
// where tags are: it may be in a script, a comment or text. Each is checked to be read as a
// quoted attribute value, its placeholder as a whole, by both the tokenizer (one of its tag's
// attributes) and the parser (one of an element's); those that aren't are read in full on a new
// parse (and after a few tries, all are). A placeholder read as a whole quoted value has no quote
// in it, as the value it stands for has none, so what comes after is read the same either way:
// the tokens, the elements and the text are the same but for those values. (The parser looks at
// a value only to compare it with a few words, as for <input type=hidden>, which are not cut, or
// with another element's attributes, which our marks, different on each tag, always tell apart.)
func parseLong(src string, min int) *page {
	cuts := longValues(src, min)
	var readings map[int]reading
	for try, again := 1, 0; ; {
		p, bad, read := parseCut(src, cuts, readings)
		if read != nil && again < maxAgain {
			// The parser read parts of the page otherwise (see parseCut): read them as it did,
			// before judging the values, which it may have read otherwise for that.
			readings, again = read, again+1
			continue
		}
		if bad == nil {
			return p
		}
		kept := cuts[:0]
		for k, c := range cuts {
			if !bad[k] && try < 3 {
				kept = append(kept, c)
			}
		}
		cuts = kept
		try++
	}
}

// longValues finds what may be quoted attribute values of at least min bytes in src (none when
// min is 0 or less): what is in quotes after an = (and spaces), with no character reference, CR
// or NUL in it, so that its text is the value as the parser reads it, and not a word the parser
// compares values with. They are in order, apart.
func longValues(src string, min int) []span {
	var out []span
	if min <= 0 {
		return out
	}
	for i := 0; ; {
		k := strings.IndexByte(src[i:], '=')
		if k < 0 {
			return out
		}
		j := i + k + 1
		for j < len(src) && isSpaceByte(src[j]) {
			j++
		}
		if j == len(src) {
			return out
		}
		i = j
		q := src[j]
		if q != '"' && q != '\'' {
			continue
		}
		n := strings.IndexByte(src[j+1:], q)
		if n < 0 {
			return out
		}
		v := src[j+1 : j+1+n]
		if n < min || strings.IndexByte(v, '&') >= 0 || strings.IndexByte(v, '\r') >= 0 || strings.IndexByte(v, 0) >= 0 || compared(v) {
			// Short ones are looked in too: an = in a value, or a quote in text, may come
			// before a long value.
			i = j + 1
			continue
		}
		out = append(out, span{j + 1, j + 1 + n})
		i = j + 1 + n + 1
	}
}

// compared reports whether v is a word the parser compares an attribute value with (as it reads
// an <input type=hidden>, or an <annotation-xml encoding=text/html> in MathML): the parse would
// differ with a placeholder in its place.
func compared(v string) bool {
	return strings.EqualFold(v, "hidden") || strings.EqualFold(v, "text/html") || strings.EqualFold(v, "application/xhtml+xml")
}

// isSpaceByte is the tokenizer's whitespace in tags.
func isSpaceByte(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' }

// leadingSpace is how long the whitespace text starts with is: whitespace, and character
// references to it (&#10; or &NewLine;), which the parser reads as the same.
func leadingSpace(text []byte) int {
	n := 0
	for n < len(text) {
		if isSpaceByte(text[n]) {
			n++
		} else if dec, m := charRef(text[n:]); m > 0 && strings.TrimLeft(dec, " \t\n\r\f") == "" {
			n += m
		} else {
			break
		}
	}
	return n
}

// placeholder is what the page's parse reads in place of the k-th cut value. The marker makes it
// one no page has.
func placeholder(marker string, k int) string { return marker + "-" + strconv.Itoa(k) }

// cutIndex is the cut whose placeholder v is, or -1.
func cutIndex(v, marker string, n int) int {
	if len(v) <= len(marker)+1 || !strings.HasPrefix(v, marker) {
		return -1
	}
	if k, err := strconv.Atoi(v[len(marker)+1:]); err == nil && k >= 0 && k < n && v == placeholder(marker, k) {
		return k
	}
	return -1
}

// maxAgain is how many times at most a page is parsed again to read it as the parser does (see
// parseCut). Each parse reads at least one more part of it so, and most pages need none.
const maxAgain = 8

// A reading is how the parser reads a <![CDATA[ section, or what follows a raw text tag.
type reading uint8

const (
	// As a tokenizer does on its own: a section as a bogus comment, raw text after a tag.
	asTokenizer reading = iota
	// As in an SVG or MathML element: a section as text, tags and text after a tag.
	asForeign
	// Tags and text after a tag the parser ignored (in a <select>): they are shown as what is in it.
	asIgnored
)

// guessed are the elements whose start and end tags tell, while parsing, how the parser will
// likely read a section or a raw text tag, before a parse tells (see parseCut): SVG and MathML
// elements, the elements in them that have HTML in them, and <select>.
var guessed = map[string]bool{"svg": true, "math": true, "select": true, "foreignobject": true, "desc": true, "title": true,
	"mi": true, "mo": true, "mn": true, "ms": true, "mtext": true, "annotation-xml": true}

// strays are the probes and marks of a parse (see parseCut) in a text. In an attribute value, a
// mark may end where the value does: <a title="<b data-...="1">"> is read as
// <a title="<b data-...=" 1"="">.
var strays = regexp.MustCompile(`<!--data-local-review-[0-9a-f]{16}\.(\d+)\.-->|data-local-review-[0-9a-f]{16}\.(\d+)\.| data-local-review-[0-9a-f]{16}=(?:"\d+")?`)

// rawText are the elements whose start tag a tokenizer reads raw text after: text up to their end
// tag (to the end of the page for plaintext), with no tags or comments in it.
var rawText = map[string]bool{"iframe": true, "noembed": true, "noframes": true, "noscript": true, "plaintext": true,
	"script": true, "style": true, "textarea": true, "title": true, "xmp": true}

// parseCut parses src with the values cuts (spans of src, in order) read as placeholders. It
// returns the page; or, when some of them aren't read as the quoted attribute values they seemed
// to be, which of them (and no page).
//
// The parser's tokenizer reads the page as ours does, but for what the parser tells it from the
// tree it builds: in an SVG or MathML element, a <![CDATA[ ]]> section is text (elsewhere it is
// a bogus comment, up to the first >); and what follows the start tag of a raw text element
// (<style>, <title>, <script> and the like) is not raw text but tags and text when the element is
// in one, or when a <select> ignores the tag. Read otherwise, our marks could end up in a text or
// an attribute value, and what follows would not be the elements and the text of the page.
// readings has how the parser reads those sections and tags, by where they start in src (a guess
// from the elements around one where it has none); ours reads them so too.
//
// It also finds out how the parser read each one. read has that, as readings has it, when it is
// not what was read (else read is nil, and the page is read as the parser reads it). An element
// made of a raw text tag tells it by its namespace. Else a probe does: a comment after the tag
// (after the whitespace after it, &#10; and the like too: the parser drops a <textarea>'s first
// newline, and keeps only the whitespace of some text) is a comment or raw text, which the parser
// may drop; text after <![CDATA[ is text or a bogus comment. The probes are taken out of what the
// parser built. Up to the first part readings has wrong, the page is read as the parser reads it,
// so read has that part right, and with read the page is read so further: a few parses read all
// of it so.
func parseCut(src string, cuts []span, readings map[int]reading) (*page, map[int]bool, map[int]reading) {
	p := &page{src: src, at: map[*html.Node]span{}, ids: map[string]int{}, fps: map[*html.Node]string{}}
	var toks []token
	var marked strings.Builder
	var text strings.Builder
	marker := newMarker()
	// The source the tokenizer reads: src with each cut value replaced by its placeholder, which
	// starts at short[at[k]].
	short := src
	at := make([]int, len(cuts))
	if len(cuts) > 0 {
		// Its length, not src's: the cut values may be nearly all of src.
		n := len(src)
		for k, c := range cuts {
			n += len(placeholder(marker, k)) - (c.to - c.from)
		}
		var b strings.Builder
		b.Grow(n)
		prev := 0
		for k, c := range cuts {
			b.WriteString(src[prev:c.from])
			at[k] = b.Len()
			b.WriteString(placeholder(marker, k))
			prev = c.to
		}
		b.WriteString(src[prev:])
		short = b.String()
	}
	// The sections and raw text tags, in order: where each is in src, its tag (-1 for a section),
	// how it is read, and whether it is still read so when the parse doesn't tell how the parser
	// read it (when not, the parser read raw text).
	type choice struct {
		from, tok int
		as        reading
		keep      bool
	}
	var choices []choice
	// The guessed elements open (in an SVG or MathML element, or not), for a guess.
	var open []string
	guess := func(from int, cdata bool) reading {
		if r, ok := readings[from]; ok {
			return r
		}
		top := ""
		if len(open) > 0 {
			top = open[len(open)-1]
		}
		switch {
		case top == "svg" || top == "math" || cdata && top != "select" && top != "":
			return asForeign
		case top == "select" && !cdata:
			return asIgnored
		}
		return asTokenizer
	}
	choiceOf := map[int]int{} // the choice of a tag
	probe := func(c int) string { return marker + "." + strconv.Itoa(c) + "." }
	bad := map[int]bool{}
	z := html.NewTokenizer(strings.NewReader(short))
	off, shortOff, next := 0, 0, 0 // where the token starts in src and in short; the first cut after it
	inUnshown, inTemplate := false, 0
	rawNext, probeNext := false, -1 // the tokenizer reads raw text next; the choice probed before the next token
	for {
		cdata := -1
		if !rawNext && strings.HasPrefix(short[shortOff:], "<![CDATA[") {
			cdata = len(choices)
			choices = append(choices, choice{off, -1, guess(off, true), true})
		}
		z.AllowCDATA(cdata >= 0 && choices[cdata].as == asForeign)
		tt := z.Next()
		rawNext = false
		if tt == html.ErrorToken {
			break
		}
		raw := z.Raw()
		from := off
		// The cuts in this token, which is that much longer in src.
		first := next
		for shortOff += len(raw); next < len(cuts) && at[next] < shortOff; next++ {
			off += cuts[next].to - cuts[next].from - len(placeholder(marker, next))
		}
		off += len(raw)
		written := 0 // what of raw is in marked
		if probeNext >= 0 {
			if tt == html.TextToken {
				written = leadingSpace(raw)
				marked.Write(raw[:written])
			}
			fmt.Fprintf(&marked, "<!--%s-->", probe(probeNext))
			choices[probeNext].keep = false
			probeNext = -1
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			n := string(name)
			k := len(toks)
			as := asTokenizer
			if rawText[n] {
				choiceOf[k] = len(choices)
				if n != "script" {
					// The parser reads a <script> as in <head> where it ignores the others.
					probeNext = len(choices)
				}
				as = guess(from, false)
				choices = append(choices, choice{from, k, as, n != "script"})
				if as == asTokenizer {
					rawNext = true
				} else {
					z.NextIsNotRawText()
				}
			}
			if top := len(open) - 1; guessed[n] && tt == html.StartTagToken && !rawNext &&
				(n == "svg" || n == "math" || n == "select" || top >= 0 && (open[top] == "svg" || open[top] == "math")) {
				open = append(open, n)
			}
			// Mark the tag right after its name: <div class=x> becomes <div data-...="7" class=x>.
			// A tag raw text follows has it as content, self-closed (<script src=x />) or not.
			toks = append(toks, token{start: tt == html.StartTagToken && !voids[n] || rawNext,
				selfClosed: tt == html.SelfClosingTagToken && !rawNext, name: n, from: from, to: off})
			marked.Write(raw[:1+len(name)])
			fmt.Fprintf(&marked, ` %s="%d"`, marker, k)
			marked.Write(raw[1+len(name):])
			if n == "template" && tt == html.StartTagToken {
				inTemplate++
			} else if unshown[n] && (tt == html.StartTagToken || rawNext) && as != asIgnored {
				inUnshown = true
			}
			if next > first {
				// Each cut in the tag must be one of its attribute values (read after raw is
				// copied: the tokenizer lowercases and unescapes them in place).
				read := map[int]bool{}
				for more := true; more; {
					var v []byte
					_, v, more = z.TagAttr()
					if c := cutIndex(string(v), marker, len(cuts)); c >= first && c < next {
						read[c] = true
					}
				}
				for c := first; c < next; c++ {
					if !read[c] {
						bad[c] = true
					}
				}
			}
			continue
		case html.EndTagToken:
			name, _ := z.TagName()
			n := string(name)
			toks = append(toks, token{end: true, name: n, from: from, to: off})
			for i := len(open) - 1; guessed[n] && i >= 0; i-- {
				if open[i] == n {
					open = open[:i]
					break
				}
			}
			if n == "template" && inTemplate > 0 {
				inTemplate--
			}
			inUnshown = false
		case html.TextToken:
			if !inUnshown && inTemplate == 0 {
				if cdata >= 0 {
					p.addText(&text, sectionText(raw), from+len("<![CDATA["))
				} else {
					p.addText(&text, raw, from)
				}
			}
		}
		// A cut anywhere else (in text, a comment, an end tag) was no attribute value.
		for c := first; c < next; c++ {
			bad[c] = true
		}
		// An empty section ends where its ]]> does (or the page), read either way, with no text
		// for the parser to add: it needs no probe, which would be text the parser adds where it
		// adds none (in <desc>, <mi> and the like, a text makes it reopen the formatting elements
		// a </p> closed: <p><b>x</p>).
		if cdata >= 0 && len(sectionText(raw)) > 0 {
			marked.Write(raw[:len("<![CDATA[")])
			marked.WriteString(probe(cdata))
			written = len("<![CDATA[")
		}
		marked.Write(raw[written:])
	}
	// Nor was one after the last token (in a tag the file ends in).
	for c := next; c < len(cuts); c++ {
		bad[c] = true
	}
	if len(bad) > 0 {
		return nil, bad, nil
	}
	p.text = text.String()

	root, err := html.Parse(strings.NewReader(marked.String()))
	if err != nil {
		return p, nil, nil
	}
	// How the parser read each choice: by the element it made of a raw text tag, else by its
	// probe. A <script> it made no element of (it never ignores one as it does the others), or a
	// probe it dropped, was followed by raw text; a tag the page ends after (with no probe), or a
	// section whose probe isn't found, is as it was read.
	made := map[int]bool{}
	read := make([]reading, len(choices))
	for c, ch := range choices {
		if ch.keep {
			read[c] = ch.as
		}
	}
	// clean takes the probes out of s, a text's (in a text node, an attribute value or a comment),
	// and our marks, which are in a text only where the parser read a tag otherwise than we did.
	// note is told of each probe.
	clean := func(s string, note func(c int)) string {
		if !strings.Contains(s, marker) {
			return s
		}
		var b strings.Builder
		prev := 0
		for _, m := range strays.FindAllStringSubmatchIndex(s, -1) {
			if !strings.Contains(s[m[0]:m[1]], marker) {
				continue // another parse's, which the page has
			}
			b.WriteString(s[prev:m[0]])
			prev = m[1]
			for g := 2; g <= 4; g += 2 {
				if c, err := strconv.Atoi(s[max(m[g], 0):max(m[g+1], 0)]); err == nil && c < len(choices) && note != nil {
					note(c)
				}
			}
		}
		b.WriteString(s[prev:])
		return b.String()
	}
	// A probe in a text was read as text; in a comment, as a comment: the section as a bogus
	// comment, what follows the tag as tags and text.
	inText := func(c int) {
		if choices[c].tok < 0 {
			read[c] = asForeign
		} else if !made[c] {
			read[c] = asTokenizer
		}
	}
	inComment := func(c int) {
		if choices[c].tok < 0 {
			read[c] = asTokenizer
		} else if !made[c] {
			read[c] = asIgnored
		}
	}
	// Each cut must be an element's attribute value for the parser too (its tokenizer may read
	// a part of the page as text where ours reads tags).
	restored := make([]bool, len(cuts))
	// Each element's start tag (the parser copies a formatting element's attributes to the
	// copies it makes, so a tag can start more than one element).
	start := map[*html.Node]int{}
	var marks func(n *html.Node)
	marks = func(n *html.Node) {
		if n.Type == html.ElementNode {
			p.order = append(p.order, n)
			if n.Data == "html" && p.html == nil {
				p.html = n
			}
			attrs := n.Attr[:0]
			marked := false
			for _, a := range n.Attr {
				if a.Key == marker && a.Namespace == "" {
					// Ours comes first, and names a start tag.
					if k, err := strconv.Atoi(a.Val); err == nil && !marked && k >= 0 && k < len(toks) && !toks[k].end {
						start[n] = k
						if c, ok := choiceOf[k]; ok {
							made[c] = true
							read[c] = asTokenizer
							if n.Namespace != "" {
								read[c] = asForeign
							}
						}
					}
					marked = true
					continue
				}
				if c := cutIndex(a.Val, marker, len(cuts)); c >= 0 {
					a.Val = src[cuts[c].from:cuts[c].to]
					restored[c] = true
				} else {
					a.Val = clean(a.Val, nil)
				}
				if a.Key == "id" && a.Namespace == "" {
					p.ids[a.Val]++
				}
				attrs = append(attrs, a)
			}
			n.Attr = attrs
		}
		joined := false // a probe between the child and the one before it was taken out
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			switch c.Type {
			case html.CommentNode:
				if k, ok := strings.CutPrefix(c.Data, marker+"."); ok {
					if k, err := strconv.Atoi(strings.TrimSuffix(k, ".")); err == nil && k >= 0 && k < len(choices) && c.Data == probe(k) {
						inComment(k)
						n.RemoveChild(c)
						c, joined = next, true
						continue
					}
				}
				c.Data = clean(c.Data, inComment)
			case html.TextNode:
				c.Data = clean(c.Data, inText)
				// Without the probe, the texts either side of it are one.
				if prev := c.PrevSibling; c.Data == "" || joined && prev != nil && prev.Type == html.TextNode {
					if c.Data != "" {
						prev.Data += c.Data
					}
					n.RemoveChild(c)
				}
			default:
				marks(c)
			}
			c, joined = next, false
		}
	}
	marks(root)
	for c, ok := range restored {
		if !ok {
			bad[c] = true
		}
	}
	var again map[int]reading
	for c, ch := range choices {
		if read[c] != ch.as {
			again = map[int]reading{}
			for c, ch := range choices {
				again[ch.from] = read[c]
			}
			break
		}
	}
	if len(bad) > 0 {
		return nil, bad, again
	}
	ends := p.endsOf(toks, start)
	texts := p.textSpans(root)

	var walk func(n *html.Node) span
	walk = func(n *html.Node) span {
		if n.Type == html.TextNode {
			if s, ok := texts[n]; ok {
				return s
			}
			return span{-1, -1}
		}
		s := span{-1, -1}
		_, explicit := start[n]
		if explicit {
			s = span{toks[start[n]].from, ends[n]}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			cs := walk(c)
			// An element the parser made up (html, head, body, tbody) spans its children, its
			// text included ("Intro<p>Body</p>Tail" without a <body> tag).
			if cs.from >= 0 && n.Type == html.ElementNode && (c.Type == html.ElementNode || !explicit) {
				if s.from < 0 || cs.from < s.from {
					s.from = cs.from
				}
				s.to = max(s.to, cs.to)
			}
		}
		if n.Type == html.ElementNode && s.from >= 0 {
			p.at[n] = s
		}
		return s
	}
	walk(root)
	return p, nil, again
}

// sectionText is the text of a <![CDATA[ section read as raw: what is between <![CDATA[ and ]]>
// (or the end of the page, or of a bogus comment).
func sectionText(raw []byte) []byte {
	s := raw[len("<![CDATA["):]
	if bytes.HasSuffix(s, []byte("]]>")) {
		s = s[:len(s)-len("]]>")]
	}
	return s
}

// textSpans finds the source of the page's text nodes: in document order, each is the next
// place its text has in the page's text (p.text, read from the source in order). A text node
// the parser moved (out of a table, say) may not be found; it has no span then.
func (p *page) textSpans(root *html.Node) map[*html.Node]span {
	out := map[*html.Node]span{}
	at := 0
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode && c.Data != "":
				if i := strings.Index(p.text[at:], c.Data); i >= 0 {
					from, to := at+i, at+i+len(c.Data)
					out[c] = span{p.textAt[from].from, p.textAt[to-1].to}
					at = to
				}
			case c.Type == html.ElementNode && !unshown[c.Data]:
				walk(c)
			}
		}
	}
	walk(root)
	return out
}

// endsOf works out where each element ends in the source. An element ends after its end tag,
// or where an enclosing element's end tag ends it; and wherever its end tag is, it ends before
// the next element the parser didn't put in it: a block ends a <p>, the next <li> or <td> ends
// one, and so on, as HTML's rules for end tags left out have it.
func (p *page) endsOf(toks []token, start map[*html.Node]int) map[*html.Node]int {
	byTag := make([]int, len(toks))
	var open []int
	for k, t := range toks {
		switch {
		case t.end:
			for i := len(open) - 1; i >= 0; i-- {
				if toks[open[i]].name != t.name {
					continue
				}
				for _, j := range open[i+1:] {
					byTag[j] = t.from
				}
				byTag[open[i]] = t.to
				open = open[:i]
				break
			}
		case t.start:
			open = append(open, k)
		default:
			byTag[k] = t.to
		}
	}
	for _, j := range open {
		byTag[j] = len(p.src)
	}

	// The elements in source order, each with its start tag's offset.
	els := make([]*html.Node, 0, len(start))
	for _, n := range p.order {
		if _, ok := start[n]; ok {
			els = append(els, n)
		}
	}
	sort.SliceStable(els, func(i, j int) bool { return toks[start[els[i]]].from < toks[start[els[j]]].from })
	ends := map[*html.Node]int{}
	for i, n := range els {
		from := toks[start[n]].from
		end := byTag[start[n]]
		for _, m := range els[i+1:] {
			if at := toks[start[m]].from; at > from && !inside(m, n) {
				end = min(end, at)
				break
			}
		}
		ends[n] = end
	}
	return ends
}

// inside reports whether m is n or in it.
func inside(m, n *html.Node) bool {
	for ; m != nil; m = m.Parent {
		if m == n {
			return true
		}
	}
	return false
}

// addText appends a text token's characters, as the page shows them, to the page's text: with
// character references decoded and CR LF read as LF. Each byte added maps back to its source.
func (p *page) addText(text *strings.Builder, raw []byte, at int) {
	emit := func(s string, from, to int) {
		text.WriteString(s)
		for range len(s) {
			p.textAt = append(p.textAt, span{from, to})
		}
	}
	for i := 0; i < len(raw); {
		c := raw[i]
		switch {
		case c == '\r':
			if i+1 < len(raw) && raw[i+1] == '\n' {
				i++
				continue
			}
			emit("\n", at+i, at+i+1)
			i++
			continue
		case c == 0:
			i++
			continue
		case c == '&':
			if dec, n := charRef(raw[i:]); n > 0 {
				emit(dec, at+i, at+i+n)
				i += n
				continue
			}
		}
		_, size := utf8.DecodeRune(raw[i:])
		emit(string(raw[i:i+size]), at+i, at+i+size)
		i += size
	}
}

// refRun is what a character reference can be made of: a name or a number, and a semicolon.
var refRun = regexp.MustCompile(`^&(?:#[xX]?[0-9A-Fa-f]{1,10}|[A-Za-z][A-Za-z0-9]{0,40});?`)

// charRef decodes the character reference at the start of b, if there is one, as a browser does
// in text: with or without its semicolon (&copy2026 is ©2026, &#169 is ©), the longest name that
// is one. n is how many bytes it takes; 0 if b doesn't start with a reference.
func charRef(b []byte) (dec string, n int) {
	run := string(refRun.Find(b))
	all := html.UnescapeString(run)
	if all == run {
		return "", 0
	}
	// The reference is the shortest start of the run that decodes to what the whole run does,
	// the rest of the run being text after it.
	for n = 2; n <= len(run); n++ {
		if d := html.UnescapeString(run[:n]); d != run[:n] && d+run[n:] == all {
			return d, n
		}
	}
	return "", 0
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}

// plainName is an id or class a CSS path uses as it is; others would need escaping, and the
// path uses the element's position instead. The preview's annotation script follows the same rule.
var plainName = regexp.MustCompile(`^-?[A-Za-z_][A-Za-z0-9_-]*$`)

// plainTag is a tag name a CSS path uses as it is. Others (a:b, x-é) are not CSS identifiers, and
// the path has * in their place, with the element's position among its parent's elements. The
// preview's annotation script follows the same rule.
var plainTag = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

func elementChildren(n *html.Node, tag string) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (tag == "" || c.Data == tag) {
			out = append(out, c)
		}
	}
	return out
}

// cssPath is the path to an element from the page's <html>, the way the annotation script makes
// it: each step is the element's #id when that is unique in the page (and the path starts
// there), otherwise its tag, made unique among same-tag siblings by a class only it has or else
// by :nth-of-type; or, for a tag that isn't plain, * and its :nth-child. Steps are joined by " > ".
func (p *page) cssPath(e *html.Node) string {
	var parts []string
	for n := e; n != nil && n.Type == html.ElementNode && n != p.html; n = n.Parent {
		if id := attr(n, "id"); plainName.MatchString(id) && p.ids[id] == 1 {
			parts = append(parts, "#"+id)
			break
		}
		step := n.Data
		if !plainTag.MatchString(n.Data) {
			step = "*"
			if n.Parent != nil {
				for i, s := range elementChildren(n.Parent, "") {
					if s == n {
						step += fmt.Sprintf(":nth-child(%d)", i+1)
					}
				}
			}
		} else if n.Parent != nil {
			if sibs := elementChildren(n.Parent, n.Data); len(sibs) > 1 {
				if cls := uniqueClass(n, sibs); cls != "" {
					step += "." + cls
				} else {
					for i, s := range sibs {
						if s == n {
							step += fmt.Sprintf(":nth-of-type(%d)", i+1)
						}
					}
				}
			}
		}
		parts = append(parts, step)
	}
	if len(parts) == 0 {
		return "html"
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, " > ")
}

// uniqueClass is the first plain class of n that none of its same-tag siblings has.
func uniqueClass(n *html.Node, sibs []*html.Node) string {
	for _, cls := range strings.Fields(attr(n, "class")) {
		if !plainName.MatchString(cls) {
			continue
		}
		shared := false
		for _, s := range sibs {
			if s != n && hasClass(s, cls) {
				shared = true
				break
			}
		}
		if !shared {
			return cls
		}
	}
	return ""
}

func hasClass(n *html.Node, cls string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == cls {
			return true
		}
	}
	return false
}

// step is one part of a CSS path: #id, tag[.class...][:nth-of-type(n)], or *[:nth-child(n)].
type step struct {
	id, tag string
	classes []string
	nth     int
	child   int
}

var stepRe = regexp.MustCompile(`^(?:#(-?[A-Za-z_][A-Za-z0-9_-]*)|([A-Za-z][A-Za-z0-9_-]*)((?:\.-?[A-Za-z_][A-Za-z0-9_-]*)*)(?::nth-of-type\(([1-9][0-9]*)\))?|\*(?::nth-child\(([1-9][0-9]*)\))?)$`)

func parseCSS(css string) ([]step, bool) {
	var out []step
	for _, part := range strings.Split(css, ">") {
		m := stepRe.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return nil, false
		}
		s := step{id: m[1], tag: strings.ToLower(m[2])}
		if m[3] != "" {
			s.classes = strings.Split(m[3][1:], ".")
		}
		if m[4] != "" {
			s.nth, _ = strconv.Atoi(m[4])
		}
		if m[1] == "" && m[2] == "" {
			s.tag = "*"
			s.child, _ = strconv.Atoi(m[5])
		}
		out = append(out, s)
	}
	return out, len(out) > 0
}

func (s step) matches(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if s.tag == "*" {
		if s.child == 0 {
			return true
		}
		sibs := elementChildren(n.Parent, "")
		return s.child <= len(sibs) && sibs[s.child-1] == n
	}
	if !strings.EqualFold(n.Data, s.tag) {
		return false
	}
	for _, c := range s.classes {
		if !hasClass(n, c) {
			return false
		}
	}
	if s.nth > 0 {
		sibs := elementChildren(n.Parent, n.Data)
		return s.nth <= len(sibs) && sibs[s.nth-1] == n
	}
	return true
}

// query finds the element a CSS path (of the form cssPath makes) points to, or nil.
func (p *page) query(css string) *html.Node {
	steps, ok := parseCSS(css)
	if !ok || p.html == nil {
		return nil
	}
	var cur []*html.Node
	first := steps[0]
	switch {
	case first.id != "":
		if p.ids[first.id] != 1 {
			return nil
		}
		for _, n := range p.order {
			if attr(n, "id") == first.id {
				cur = []*html.Node{n}
			}
		}
	case first.tag == "html":
		cur = []*html.Node{p.html}
	default:
		for _, c := range elementChildren(p.html, "") {
			if first.matches(c) {
				cur = append(cur, c)
			}
		}
	}
	for _, s := range steps[1:] {
		var next []*html.Node
		for _, n := range cur {
			for _, c := range elementChildren(n, "") {
				if s.matches(c) {
					next = append(next, c)
				}
			}
		}
		cur = next
	}
	if len(cur) == 0 {
		return nil
	}
	return cur[0]
}

// fingerprint is an element's text as the page shows it, with each run of whitespace as one space
// and none at either end, cut to its first FingerprintLen characters (code points, with nothing
// added where it is cut). Whitespace is what unicode.IsSpace says it is. An element without text
// (an image, say) is known by its first descriptive attribute instead, read the same way. The
// annotation script makes a picked element's fingerprint by the same rules (fingerprint in
// web/src/preview/annotate.ts), so a page shown without its scripts gives the server's.
func (p *page) fingerprint(e *html.Node) string {
	if fp, ok := p.fps[e]; ok {
		return fp
	}
	// The text of its text nodes put together, as textContent has it, then each run of
	// whitespace as one space: tags between words don't add spaces ("Hello <b>world</b>.").
	var b strings.Builder
	n, space := 0, false
	var walk func(*html.Node) bool
	walk = func(x *html.Node) bool {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				for _, r := range c.Data {
					if unicode.IsSpace(r) {
						space = n > 0
						continue
					}
					if space {
						b.WriteByte(' ')
						n, space = n+1, false
					}
					b.WriteRune(r)
					if n++; n >= FingerprintLen {
						return false
					}
				}
			case c.Type == html.ElementNode && !unshown[c.Data]:
				if !walk(c) {
					return false
				}
			}
		}
		return true
	}
	walk(e)
	fp := firstRunes(b.String(), FingerprintLen)
	if fp == "" {
		for _, k := range []string{"alt", "title", "aria-label", "src", "href", "placeholder", "value", "name"} {
			if fp = firstWords(attr(e, k), FingerprintLen); fp != "" {
				break
			}
		}
	}
	p.fps[e] = fp
	return fp
}

// firstWords is the first n characters of s with each run of whitespace as one space and none at
// either end: firstRunes(strings.Join(strings.Fields(s), " "), n), read only as far as that takes
// (an image's src may be megabytes of data).
func firstWords(s string, n int) string {
	var b strings.Builder
	count, space := 0, false
	for i := 0; i < len(s) && count < n; {
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			space = count > 0
		} else {
			if space {
				b.WriteByte(' ')
				count, space = count+1, false
			}
			if count < n {
				b.WriteString(s[i : i+size])
				count++
			}
		}
		i += size
	}
	return b.String()
}

// lines is the first and last line of a source span.
func (p *page) lines(s span) (int, int) {
	return LineAt(p.src, s.from), LineAt(p.src, max(s.from, s.to-1))
}

// textIn is the range [i, j) of the page's text whose source lies within [from, to).
func (p *page) textIn(from, to int) (int, int) {
	i := sort.Search(len(p.textAt), func(k int) bool { return p.textAt[k].from >= from })
	j := sort.Search(len(p.textAt), func(k int) bool { return p.textAt[k].to > to })
	return i, max(i, j)
}

// ElementAt builds the selector of the element a CSS path finds in an HTML page: the path as
// cssPath makes it, its tag, its text's fingerprint, and a quote of the start of its first text
// in the source to fall back on.
func ElementAt(src, css string) (*Element, error) {
	p := parsePage(src)
	n := p.query(css)
	if n == nil {
		return nil, fmt.Errorf("no element at %s in the file (the page's scripts may have made it)", css)
	}
	return p.element(n), nil
}

// ElementNow finds a stored element in the page as it is now (as Find does: by its path, its
// tag and text, else its fallback quote, then the element of that tag around it) and returns
// the element's selector there.
func ElementNow(src string, e *Element) (*Element, error) {
	p := parsePage(src)
	f, ok := p.findElement(e)
	var n *html.Node
	switch {
	case ok && !f.ByText:
		n = p.query(f.CSS)
	case ok:
		// Found by its text: the smallest element of its tag around that text.
		for _, m := range p.order {
			s, in := p.at[m]
			if in && strings.EqualFold(m.Data, e.Tag) && s.from <= f.From && f.To <= s.to && (n == nil || s.to-s.from < p.at[n].to-p.at[n].from) {
				n = m
			}
		}
	}
	if n == nil {
		return nil, fmt.Errorf("the element at %s is no longer in the file", e.CSS)
	}
	return p.element(n), nil
}

// ElementPicked finds an element picked on the rendered page (its CSS path, tag and text, as the
// annotation script reads them) in the page's source, by what it is rather than only where: the
// element at its path while that has its tag and text; else the element with its tag and text
// (the one whose path is most like it, when there are several). The page's scripts may have put
// elements before it, or the file may have changed since it was picked, so the path alone could
// lead to another element. An element that isn't in the source as the page showed it (a script
// made it, or changed its text) is refused.
func ElementPicked(src, css, tag, text string) (*Element, error) {
	e, err := ElementNow(src, &Element{CSS: css, Tag: tag, Text: text})
	if err != nil {
		return nil, fmt.Errorf("the picked element (<%s> at %s) is not in the file as written: the page's scripts may have made or changed it, or the file changed; turn page JS off and pick it again", tag, css)
	}
	return e, nil
}

// element is the selector of an element of the page.
func (p *page) element(n *html.Node) *Element {
	src := p.src
	e := &Element{CSS: p.cssPath(n), Tag: n.Data, Text: p.fingerprint(n)}
	s := p.at[n]
	i, j := p.textIn(s.from, s.to)
	for ; i < j; i++ {
		if r, _ := utf8.DecodeRuneInString(p.text[i:]); !isSpace(r) {
			break
		}
	}
	if i < j {
		// The source of the first text from there, up to the next tag or the end of the line.
		from, end := p.textAt[i].from, s.to
		if k := strings.IndexAny(src[from:end], "<\n"); k >= 0 {
			end = from + k
		}
		if exact := strings.TrimRightFunc(firstRunes(src[from:end], fallbackLen), isSpace); exact != "" {
			if q, err := QuoteAt(src, exact, utf8.RuneCountInString(src[:from])); err == nil {
				e.Fallback = q
			}
		}
	}
	return e
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }

// findElement finds an element selector in a page: the element as the locating rule finds it
// (see locate.go), which follows an element that moved or whose attributes changed; else, when
// its text changed, the fallback quote.
func (p *page) findElement(e *Element) (Found, bool) {
	if n, ok := locateElement(e, p.query(e.CSS), p.order,
		func(n *html.Node) string { return n.Data }, p.fingerprint, p.cssPath); ok {
		s := p.at[n]
		start, end := p.lines(s)
		return Found{Start: start, End: end, From: s.from, To: s.to, CSS: p.cssPath(n), Tag: n.Data, Text: p.fingerprint(n)}, true
	}
	if from, to, ok := FindQuote(p.src, e.Fallback); ok {
		start, end := p.lines(span{from, to})
		return Found{Start: start, End: end, From: from, To: to, ByText: true}, true
	}
	return Found{}, false
}

// PageQuote turns a quote of a page's text, as the browser shows it (selected on the rendered
// page), into the quote of its source in the HTML file.
func PageQuote(src string, q *Quote) (*Quote, error) {
	p := parsePage(src)
	from, to, ok := FindQuote(p.text, q)
	if !ok {
		return nil, fmt.Errorf("the selected text is not in the file (the page's scripts may have made it)")
	}
	s := p.textAt[from].from
	return QuoteAt(src, src[s:p.textAt[to-1].to], utf8.RuneCountInString(src[:s]))
}

// ShownQuote is the text a page shows for the source bytes [from, to) of content, as a quote of
// the page's text (with the shown text around it), or nil when that source shows no text.
func ShownQuote(c *Content, from, to int) *Quote {
	p := c.page()
	i, j := p.textIn(from, to)
	if i >= j {
		return nil
	}
	return &Quote{Exact: p.text[i:j], Prefix: lastRunes(p.text[:i], QuoteContext), Suffix: firstRunes(p.text[j:], QuoteContext),
		Position: utf8.RuneCountInString(p.text[:i])}
}
