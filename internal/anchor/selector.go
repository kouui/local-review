package anchor

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/kouui/local-review/internal/textutil"
)

// Selector types.
const (
	// TypeLines is a line or range of lines, found again by its text and context (an Anchor).
	TypeLines = "lines"
	// TypeTextQuote is a quoted piece of text, found again by the text itself (a Quote).
	TypeTextQuote = "text-quote"
	// TypeHTMLElement is an element of a rendered HTML page, found again by its CSS path, its tag
	// and text, or a quote of its text (an Element).
	TypeHTMLElement = "html-element"
	// TypeFile is a whole file.
	TypeFile = "file"
)

// Selector is what part of a file a comment is about. Only the members of its type are set:
// Anchor for lines, Quote for text-quote, Element for html-element, none for file. In JSON they
// sit flat next to "type".
type Selector struct {
	Type     string `json:"type"`
	*Anchor         // lines: line, line_text, before, after, span, range_text
	*Quote          // text-quote: exact, prefix, suffix, position
	*Element        // html-element: css, tag, text, fallback
}

// Quote is a text-quote selector: the quoted text, a little of the text either side of it, and
// where it started when it was made (a character offset into the file, counted in Unicode code
// points). A quote may span lines.
type Quote struct {
	Exact    string `json:"exact"`
	Prefix   string `json:"prefix"`
	Suffix   string `json:"suffix"`
	Position int    `json:"position"`
}

// Element is an html-element selector: a CSS path to the element (see ElementAt), its tag, a
// fingerprint of its text, and a quote of the start of its text in the source to fall back on
// when the element itself can't be found.
type Element struct {
	CSS      string `json:"css"`
	Tag      string `json:"tag"`
	Text     string `json:"text"`
	Fallback *Quote `json:"fallback,omitempty"`
}

// QuoteContext is how many characters of prefix and suffix a quote stores.
const QuoteContext = 32

// Content is a file's text as a selector is looked for in it.
type Content struct {
	Text  string
	Lines []string
	pg    *page // the text parsed as an HTML page, once an element is looked for
}

// page is the content parsed as an HTML page, parsed once.
func (c *Content) page() *page {
	if c.pg == nil {
		c.pg = parsePage(c.Text)
	}
	return c.pg
}

// NewContent splits text into the lines selectors count (see textutil.SplitLines).
func NewContent(text string) *Content {
	return &Content{Text: text, Lines: textutil.SplitLines(text)}
}

// Lines builds a lines selector for lines start..line of a file (see At).
func Lines(lines []string, ok bool, path string, start, line int) (*Selector, error) {
	a, err := At(lines, ok, path, start, line)
	if err != nil {
		return nil, err
	}
	return &Selector{Type: TypeLines, Anchor: a}, nil
}

// File is the selector of a whole file.
func File() *Selector { return &Selector{Type: TypeFile} }

// Found is where a selector is in a file's content.
type Found struct {
	// Start and End are the first and last line it covers (both 0 for a whole file).
	Start, End int
	// From and To are the source bytes [From, To) of a quote or an element (0, 0 for others).
	From, To int
	// CSS is the path to an element found as an element, as it is now; Tag and Text are its tag
	// and its text's fingerprint now.
	CSS, Tag, Text string
	// ByText is set for an element that wasn't found itself, only the quote of its text.
	ByText bool
}

// Find finds a selector in a file's content, which is nil when the file doesn't exist. A selector
// that isn't found is outdated.
func Find(s *Selector, c *Content) (Found, bool) {
	if c == nil || s == nil {
		return Found{}, false
	}
	switch s.Type {
	case TypeLines:
		if s.Anchor == nil {
			return Found{}, false
		}
		end := Locate(c.Lines, s.Anchor)
		if end == 0 {
			return Found{}, false
		}
		return Found{Start: max(1, end-s.Anchor.Lines()+1), End: end}, true
	case TypeTextQuote:
		if s.Quote == nil {
			return Found{}, false
		}
		from, to, found := FindQuote(c.Text, s.Quote)
		if !found {
			return Found{}, false
		}
		return Found{Start: LineAt(c.Text, from), End: LineAt(c.Text, max(from, to-1)), From: from, To: to}, true
	case TypeHTMLElement:
		if s.Element == nil {
			return Found{}, false
		}
		return c.page().findElement(s.Element)
	case TypeFile:
		return Found{}, true
	}
	return Found{}, false
}

// Place is where Find finds a selector: its first and last line (both 0 for a whole file), and
// whether it was found.
func Place(s *Selector, c *Content) (start, end int, ok bool) {
	f, ok := Find(s, c)
	return f.Start, f.End, ok
}

// LineAt is the 1-based line of the byte offset off in text.
func LineAt(text string, off int) int {
	return strings.Count(text[:min(off, len(text))], "\n") + 1
}

// QuoteAt builds the quote of exact in text: the occurrence nearest the character offset
// position, or the first one when position is negative. Its prefix and suffix are taken from
// the text around that occurrence.
func QuoteAt(text, exact string, position int) (*Quote, error) {
	if exact == "" {
		return nil, errors.New("the quote is empty")
	}
	best, bestRune, bestDist := -1, 0, 0
	runeAt, runeOff := 0, 0 // character offset of byte offset runeAt, counted incrementally
	for _, at := range occurrences(text, exact) {
		runeOff += utf8.RuneCountInString(text[runeAt:at])
		runeAt = at
		d := abs(runeOff - position)
		if best < 0 || d < bestDist {
			best, bestRune, bestDist = at, runeOff, d
		}
		if position < 0 {
			break
		}
	}
	if best < 0 {
		return nil, fmt.Errorf("the quoted text is not in the file")
	}
	end := best + len(exact)
	return &Quote{
		Exact:    exact,
		Prefix:   lastRunes(text[:best], QuoteContext),
		Suffix:   firstRunes(text[end:], QuoteContext),
		Position: bestRune,
	}, nil
}

// FindQuote finds a quote in text and returns the byte offsets [from, to) of its exact text. With
// one occurrence that is it; with several, the one whose surroundings agree with the stored
// prefix and suffix over the most characters wins, and of those the one nearest the position the
// quote was made at. A quote whose exact text is gone is not found.
func FindQuote(text string, q *Quote) (from, to int, ok bool) {
	if q == nil || q.Exact == "" {
		return 0, 0, false
	}
	all := occurrences(text, q.Exact)
	if len(all) == 0 {
		return 0, 0, false
	}
	best, bestScore, bestDist := -1, 0, 0
	runeAt, runeOff := 0, 0 // character offset of byte offset runeAt, counted incrementally
	for _, at := range all {
		runeOff += utf8.RuneCountInString(text[runeAt:at])
		runeAt = at
		score := commonSuffix(text[:at], q.Prefix) + commonPrefix(text[at+len(q.Exact):], q.Suffix)
		dist := abs(runeOff - q.Position)
		if best < 0 || score > bestScore || (score == bestScore && dist < bestDist) {
			best, bestScore, bestDist = at, score, dist
		}
	}
	return best, best + len(q.Exact), true
}

// occurrences is every byte offset where sub starts in text, overlapping ones included.
func occurrences(text, sub string) []int {
	var out []int
	for i := 0; i <= len(text)-len(sub); {
		k := strings.Index(text[i:], sub)
		if k < 0 {
			break
		}
		out = append(out, i+k)
		_, size := utf8.DecodeRuneInString(text[i+k:])
		i += k + max(size, 1)
	}
	return out
}

// commonSuffix is how many characters a and b agree on, counting back from their ends.
func commonSuffix(a, b string) int {
	n := 0
	for a != "" && b != "" {
		ra, sa := utf8.DecodeLastRuneInString(a)
		rb, sb := utf8.DecodeLastRuneInString(b)
		if ra != rb {
			break
		}
		a, b, n = a[:len(a)-sa], b[:len(b)-sb], n+1
	}
	return n
}

// commonPrefix is how many characters a and b agree on from their starts.
func commonPrefix(a, b string) int {
	n := 0
	for a != "" && b != "" {
		ra, sa := utf8.DecodeRuneInString(a)
		rb, sb := utf8.DecodeRuneInString(b)
		if ra != rb {
			break
		}
		a, b, n = a[sa:], b[sb:], n+1
	}
	return n
}

func lastRunes(s string, n int) string {
	i := len(s)
	for k := 0; k < n && i > 0; k++ {
		_, size := utf8.DecodeLastRuneInString(s[:i])
		i -= size
	}
	return s[i:]
}

func firstRunes(s string, n int) string {
	i := 0
	for k := 0; k < n && i < len(s); k++ {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return s[:i]
}
