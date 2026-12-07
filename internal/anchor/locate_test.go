package anchor

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// locateCases are the cases in testdata/locate-cases.json, which web/tests/locate.test.ts checks
// the annotation script's side of the rule against.
type locateCases struct {
	SameText []struct {
		Stored, Now string
		Same        bool
	}
	Locate []struct {
		Name     string
		Want     Element
		Elements []Element
		At       *int
		Expect   *int
	}
}

func readLocateCases(t *testing.T) locateCases {
	t.Helper()
	data, err := os.ReadFile("testdata/locate-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c locateCases
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.SameText) == 0 || len(c.Locate) == 0 {
		t.Fatal("no cases")
	}
	return c
}

func TestSameTextCases(t *testing.T) {
	for _, c := range readLocateCases(t).SameText {
		if got := sameText(c.Stored, c.Now); got != c.Same {
			t.Errorf("sameText(%q, %q) = %v, want %v", c.Stored, c.Now, got, c.Same)
		}
	}
}

func TestLocateElementCases(t *testing.T) {
	for _, c := range readLocateCases(t).Locate {
		all := make([]*Element, len(c.Elements))
		for i := range c.Elements {
			all[i] = &c.Elements[i]
		}
		var at *Element
		if c.At != nil {
			at = all[*c.At]
		}
		got, ok := locateElement(&c.Want, at, all,
			func(e *Element) string { return e.Tag }, func(e *Element) string { return e.Text }, func(e *Element) string { return e.CSS })
		want := -1
		if c.Expect != nil {
			want = *c.Expect
		}
		gotAt := -1
		for i, e := range all {
			if ok && e == got {
				gotAt = i
			}
		}
		if gotAt != want || ok != (want >= 0) {
			t.Errorf("%s: found %d (%v), want %d", c.Name, gotAt, ok, want)
		}
	}
}

// The rule on a page whose script put a paragraph before the one a comment is about, as the
// annotation script sees it: the path leads to the new paragraph, the rule to the one meant.
func TestLocateElementInAChangedPage(t *testing.T) {
	src := "<!doctype html>\n<body><main>\n<p>Keep the receipt.</p>\n<p>Tip what you like.</p>\n</main></body>\n"
	shown := strings.Replace(src, "<main>\n", "<main>\n<p>Added by the page script.</p>\n", 1)
	want, err := ElementAt(src, "body > main > p:nth-of-type(1)")
	if err != nil {
		t.Fatal(err)
	}
	p := parsePage(shown)
	n, ok := locateElement(want, p.query(want.CSS), p.order, func(n *html.Node) string { return n.Data }, p.fingerprint, p.cssPath)
	if !ok || p.cssPath(n) != "body > main > p:nth-of-type(2)" {
		t.Fatalf("found %v %v", ok, n)
	}
	// Gone from the page: nothing, not the paragraph at its path.
	gone := strings.Replace(src, "<p>Keep the receipt.</p>\n", "", 1)
	p = parsePage(gone)
	if n, ok := locateElement(want, p.query(want.CSS), p.order, func(n *html.Node) string { return n.Data }, p.fingerprint, p.cssPath); ok {
		t.Fatalf("found %s on a page without it", p.cssPath(n))
	}
}
