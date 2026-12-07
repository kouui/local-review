// The rule that says which element of the page a comment on an element is about: the server's
// rule (internal/anchor/locate.go, where it is described), here for the annotation script, which
// draws the comment's mark on the element this finds. The page's scripts may have put elements
// before it or moved it, so its path (the path the file has it at) can lead to another element:
//
//  1. the element the path leads to, while it has the tag and the text;
//  2. else, of the elements with the tag and the text, the one whose path is most like the
//     stored one (shares the longest start with it, in code points), the first in the page's
//     order of those that are equally like it;
//  3. else none: the page doesn't have that element (its card says so, and no mark is drawn).
//
// The cases in internal/anchor/testdata/locate-cases.json are checked against both sides
// (web/tests/locate.test.ts, internal/anchor/locate_test.go). Only the annotation script imports
// this module, so it is built into that script.

/** An element as a comment stores it: its CSS path, tag and text's fingerprint. */
export interface Wanted {
  css: string;
  tag: string;
  text: string;
}

/** How many characters of an element's text its fingerprint has (anchor.FingerprintLen). */
export const FINGERPRINT_LEN = 80;

/**
 * Whitespace, as Go's unicode.IsSpace has it (which is not quite \s: that has U+FEFF and lacks
 * U+0085). Fingerprints are made and compared with it, as the server's are.
 */
export const SPACES = /[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+/;

const codePoints = (s: string) => Array.from(s);

/** How many code points the two strings start with alike. */
function commonStart(a: string, b: string): number {
  const x = codePoints(a), y = codePoints(b);
  let n = 0;
  while (n < x.length && n < y.length && x[n] === y[n]) n++;
  return n;
}

const noSpace = (s: string) => s.split(SPACES).join('');

/**
 * Whether a stored fingerprint is an element's now: the same text, whitespace aside. Fingerprints
 * made before whitespace was counted over the whole element have a space where a tag was, and so
 * may stop sooner when cut (anchor.sameText).
 */
export function sameText(stored: string, now: string): boolean {
  if (stored === now) return true;
  const a = noSpace(stored), b = noSpace(now);
  return a === b || (codePoints(stored).length === FINGERPRINT_LEN && b.startsWith(a));
}

/**
 * The element the rule finds, or null: at is the element the path leads to (or null), all gives
 * the page's elements in order; tag, text and path read an element's tag, its text's fingerprint
 * and its CSS path. The page's elements are asked for only when the path's element isn't it (a
 * page of many elements, with many marks, is then not gone through for each), and a path is read
 * only for elements that have the tag and the text.
 */
export function locateElement<E>(want: Wanted, at: E | null, all: () => Iterable<E>, read: {
  tag: (e: E) => string;
  text: (e: E) => string;
  path: (e: E) => string;
}): E | null {
  const tag = want.tag.toLowerCase();
  const is = (e: E) => read.tag(e).toLowerCase() === tag && sameText(want.text, read.text(e));
  if (at !== null && is(at)) return at;
  let best: E | null = null;
  let bestScore = -1;
  for (const e of all()) {
    if (!is(e)) continue;
    const score = commonStart(read.path(e), want.css);
    if (score > bestScore) [best, bestScore] = [e, score];
  }
  return best;
}
