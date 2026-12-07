package anchor

import (
	"strings"
	"unicode/utf8"
)

// The rule that says which element of a page an html-element selector is about. It is the one
// rule for both sides of the HTML preview: the server finds a comment's element in the file's
// source with it (findElement), and the annotation script finds the element on the page the
// browser shows with it, to draw the comment's mark there (locateElement in
// web/src/preview/locate.ts). The page's scripts may have put elements before it or moved it, so
// a path can lead to another element; the element is known by what it is (its tag and text), and
// the path only tells apart elements that are alike:
//
//  1. the element the path leads to, while it has the tag and the text;
//  2. else, of the elements with the tag and the text, the one whose path is most like the
//     stored one (shares the longest start with it, in code points), the first in the page's
//     order of those that are equally like it;
//  3. else none: the page doesn't have that element.
//
// The tag is the same in any case; the text is the same as sameText says. The cases in
// testdata/locate-cases.json are checked against both sides (locate_test.go,
// web/tests/locate.test.ts).

// locateElement applies the rule to a page's elements: at is the element the path leads to (or
// none), all the page's elements in order; tag, text and path read an element's tag, its text's
// fingerprint and its CSS path. A path is read only for elements that have the tag and the text.
func locateElement[E comparable](want *Element, at E, all []E, tag, text, path func(E) string) (E, bool) {
	var none E
	is := func(e E) bool { return strings.EqualFold(tag(e), want.Tag) && sameText(want.Text, text(e)) }
	if at != none && is(at) {
		return at, true
	}
	best, bestScore := none, -1
	for _, e := range all {
		if !is(e) {
			continue
		}
		if score := commonPrefix(path(e), want.CSS); score > bestScore {
			best, bestScore = e, score
		}
	}
	return best, bestScore >= 0
}

// sameText reports whether a stored fingerprint is an element's now: the same text, whitespace
// aside. Fingerprints made before whitespace was counted over the whole element have a space
// where a tag was ("Hello world ." for "Hello <b>world</b>."), and so may stop sooner when cut.
func sameText(stored, now string) bool {
	if stored == now {
		return true
	}
	a, b := noSpace(stored), noSpace(now)
	return a == b || (utf8.RuneCountInString(stored) == FingerprintLen && strings.HasPrefix(b, a))
}

func noSpace(s string) string { return strings.Join(strings.Fields(s), "") }
