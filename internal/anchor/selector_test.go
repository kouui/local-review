package anchor

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

const kt = `fun a() {
    return 1
}

fun b() {
    return 42 // magic
}
`

// lines builds the lines selector for start..line of text, failing the test if it can't.
func linesSel(t *testing.T, text string, start, line int) *Selector {
	t.Helper()
	c := NewContent(text)
	s, err := Lines(c.Lines, true, "f", start, line)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func quoteSel(t *testing.T, text, exact string, position int) *Selector {
	t.Helper()
	q, err := QuoteAt(text, exact, position)
	if err != nil {
		t.Fatal(err)
	}
	return &Selector{Type: TypeTextQuote, Quote: q}
}

type placeCase struct {
	name       string
	sel        *Selector
	now        *Content // nil: the file is gone
	start, end int
	ok         bool
}

func runPlace(t *testing.T, cases []placeCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			start, end, ok := Place(c.sel, c.now)
			if ok != c.ok || start != c.start || end != c.end {
				t.Fatalf("got %d-%d found=%v, want %d-%d found=%v", start, end, ok, c.start, c.end, c.ok)
			}
		})
	}
}

func TestPlaceLines(t *testing.T) {
	dup := "x = 1\na\nx = 1\nb\nx = 1\n" // three identical lines; only the middle one sits between a and b
	runPlace(t, []placeCase{
		{"unchanged", linesSel(t, kt, 6, 6), NewContent(kt), 6, 6, true},
		{"moved down", linesSel(t, kt, 6, 6), NewContent("// one\n// two\n// three\n" + kt), 9, 9, true},
		{"moved up", linesSel(t, kt, 6, 6), NewContent(strings.Replace(kt, "fun a() {\n    return 1\n}\n\n", "", 1)), 2, 2, true},
		{"context partly changed", linesSel(t, kt, 6, 6),
			NewContent(strings.Replace(strings.Replace(kt, "fun b() {", "fun bee() {", 1), "\n}\n", "\n} // end\n", 1)), 6, 6, true},
		{"trailing whitespace is ignored", linesSel(t, kt, 6, 6), NewContent(strings.Replace(kt, "// magic", "// magic   ", 1)), 6, 6, true},
		{"line itself changed: outdated", linesSel(t, kt, 6, 6), NewContent(strings.Replace(kt, "42 // magic", "ANSWER", 1)), 0, 0, false},
		{"file gone: outdated", linesSel(t, kt, 6, 6), nil, 0, 0, false},
		{"duplicates: context picks the right one", linesSel(t, dup, 3, 3), NewContent("x = 1\nzzz\n" + dup), 5, 5, true},
		{"duplicates without context: the nearest", &Selector{Type: TypeLines, Anchor: &Anchor{Line: 5, LineText: "x = 1", Before: []string{}, After: []string{}}},
			NewContent(dup), 5, 5, true},
		{"short line with matching context", linesSel(t, kt, 7, 7), NewContent("// new\n" + kt), 8, 8, true},
		{"short line without any matching context: outdated", &Selector{Type: TypeLines, Anchor: &Anchor{Line: 2, LineText: "}", Before: []string{"a"}, After: []string{"b"}}},
			NewContent("x\n}\ny\n"), 0, 0, false},
		{"range keeps its span", linesSel(t, kt, 5, 7), NewContent("// one\n// two\n" + kt), 7, 9, true},
		{"range at the top of the file is clipped to line 1", &Selector{Type: TypeLines, Anchor: &Anchor{Line: 2, LineText: "b", Before: []string{"a"}, After: []string{}, Span: 3}},
			NewContent("a\nb\n"), 1, 2, true},
	})
}

func TestPlaceTextQuote(t *testing.T) {
	text := "alpha beta gamma\nbeta delta\nepsilon beta zeta\n"
	runPlace(t, []placeCase{
		{"unchanged", quoteSel(t, kt, "return 42", -1), NewContent(kt), 6, 6, true},
		{"moved", quoteSel(t, kt, "return 42", -1), NewContent("// one\n// two\n// three\n" + kt), 9, 9, true},
		{"moved within its line", quoteSel(t, kt, "42 // magic", -1), NewContent(strings.Replace(kt, "return 42", "return   42", 1)), 6, 6, true},
		{"several matches: prefix and suffix decide", quoteSel(t, text, "beta", 30),
			// Inserting text moves every "beta"; the one after "epsilon " and before " zeta" is still found.
			NewContent("zero beta\n" + strings.Replace(text, "epsilon beta zeta", "epsilon beta zeta", 1)), 4, 4, true},
		{"several matches after an insertion above", quoteSel(t, text, "beta", 17), NewContent("beta x\n" + text), 3, 3, true},
		{"several equal matches: the nearest to where it was", &Selector{Type: TypeTextQuote, Quote: &Quote{Exact: "beta", Position: 20}},
			NewContent(text), 2, 2, true},
		{"deleted: outdated", quoteSel(t, kt, "42 // magic", -1), NewContent(strings.Replace(kt, "42 // magic", "ANSWER", 1)), 0, 0, false},
		{"file gone: outdated", quoteSel(t, kt, "return 42", -1), nil, 0, 0, false},
		{"across lines", quoteSel(t, kt, "fun b() {\n    return 42", -1), NewContent("// new\n" + kt), 6, 7, true},
		{"across lines, ending with the newline", quoteSel(t, kt, "}\n\nfun b", -1), NewContent(kt), 3, 5, true},
		{"across lines, broken: outdated", quoteSel(t, kt, "fun b() {\n    return 42", -1), NewContent(strings.Replace(kt, "fun b() {\n", "fun b() {\n\n", 1)), 0, 0, false},
		{"non-ASCII", quoteSel(t, "é ü 🙂 é ü\n", "é ü", 6), NewContent("x\né ü 🙂 é ü\n"), 2, 2, true},
	})
}

func TestQuoteAtStoresTheChosenOccurrence(t *testing.T) {
	text := "é beta 🙂 beta\nbeta"
	q, err := QuoteAt(text, "beta", 9)
	if err != nil {
		t.Fatal(err)
	}
	want := &Quote{Exact: "beta", Prefix: "é beta 🙂 ", Suffix: "\nbeta", Position: 9}
	if !reflect.DeepEqual(q, want) {
		t.Fatalf("got %+v", q)
	}
	if q, _ := QuoteAt(text, "beta", -1); q.Position != 2 {
		t.Fatalf("first occurrence: %+v", q)
	}
	long := strings.Repeat("x", 40) + "Q" + strings.Repeat("y", 40)
	if q, _ := QuoteAt(long, "Q", -1); q.Prefix != strings.Repeat("x", QuoteContext) || q.Suffix != strings.Repeat("y", QuoteContext) {
		t.Fatalf("context: %+v", q)
	}
	for _, exact := range []string{"", "nope"} {
		if _, err := QuoteAt(text, exact, 0); err == nil {
			t.Fatalf("accepted %q", exact)
		}
	}
}

// A quote that occurs very often (a one-letter selection in a big file) is found in linear time:
// the characters before each occurrence are counted once, not again for every occurrence.
func TestQuoteAtManyOccurrences(t *testing.T) {
	text := strings.Repeat("é", 300_000)
	start := time.Now()
	q, err := QuoteAt(text, "é", 299_990)
	if err != nil || q.Position != 299_990 {
		t.Fatalf("got %+v, %v", q, err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestPlaceFile(t *testing.T) {
	runPlace(t, []placeCase{
		{"exists", File(), NewContent(kt), 0, 0, true},
		{"exists, empty", File(), NewContent(""), 0, 0, true},
		{"changed completely", File(), NewContent("something else\n"), 0, 0, true},
		{"gone", File(), nil, 0, 0, false},
	})
}

func TestReservedHTMLElementIsNeverPlaced(t *testing.T) {
	s := &Selector{Type: TypeHTMLElement, Element: &Element{CSS: "#x", Tag: "p"}}
	if _, _, ok := Place(s, NewContent("<p id=x>hi</p>")); ok {
		t.Fatal("html-element placed")
	}
}

func TestSelectorJSONIsFlat(t *testing.T) {
	for _, c := range []struct {
		sel  *Selector
		want string
	}{
		{File(), `{"type":"file"}`},
		{&Selector{Type: TypeLines, Anchor: &Anchor{Line: 3, LineText: "x", Before: []string{}, After: []string{"y"}}},
			`{"type":"lines","line":3,"line_text":"x","before":[],"after":["y"]}`},
		{&Selector{Type: TypeTextQuote, Quote: &Quote{Exact: "a\nb", Prefix: "", Suffix: "c", Position: 4}},
			`{"type":"text-quote","exact":"a\nb","prefix":"","suffix":"c","position":4}`},
	} {
		got, err := json.Marshal(c.sel)
		if err != nil || string(got) != c.want {
			t.Fatalf("got %s %v, want %s", got, err, c.want)
		}
		var back Selector
		if err := json.Unmarshal(got, &back); err != nil || !reflect.DeepEqual(&back, c.sel) {
			t.Fatalf("round trip of %s: %+v %v", got, back, err)
		}
	}
}
