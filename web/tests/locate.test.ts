// The annotation script finds a comment's element on the page by the server's rule: the cases of
// internal/anchor/testdata/locate-cases.json, which internal/anchor/locate_test.go checks the
// server's side against, give the same answers here.
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { locateElement, sameText, type Wanted } from '../src/preview/locate';

const cases: {
  sameText: { stored: string; now: string; same: boolean }[];
  locate: { name: string; want: Wanted; elements: Wanted[]; at: number | null; expect: number | null }[];
} = JSON.parse(readFileSync(resolve(__dirname, '../../internal/anchor/testdata/locate-cases.json'), 'utf8'));

describe('the locating rule agrees with the server', () => {
  it('has cases', () => {
    expect(cases.sameText.length).toBeGreaterThan(0);
    expect(cases.locate.length).toBeGreaterThan(0);
  });

  for (const c of cases.sameText) {
    it(`sameText(${JSON.stringify(c.stored)}, ${JSON.stringify(c.now)})`, () => {
      expect(sameText(c.stored, c.now)).toBe(c.same);
    });
  }

  for (const c of cases.locate) {
    it(c.name, () => {
      const found = locateElement(c.want, c.at === null ? null : c.elements[c.at], () => c.elements, {
        tag: (e) => e.tag, text: (e) => e.text, path: (e) => e.css,
      });
      expect(found === null ? null : c.elements.indexOf(found)).toBe(c.expect);
    });
  }

  it('reads a path only for elements with the tag and text', () => {
    const read: string[] = [];
    const els = [{ css: 'a', tag: 'p', text: 'x' }, { css: 'b', tag: 'h1', text: 'y' }, { css: 'c', tag: 'p', text: 'y' }];
    const found = locateElement({ css: 'c', tag: 'p', text: 'y' }, null, () => els, {
      tag: (e) => e.tag, text: (e) => e.text, path: (e) => (read.push(e.css), e.css),
    });
    expect(found).toBe(els[2]);
    expect(read).toEqual(['c']);
  });

  it("goes through the page's elements only when the path's element isn't it", () => {
    let asked = 0;
    const els = [{ css: 'a', tag: 'p', text: 'x' }, { css: 'b', tag: 'p', text: 'y' }];
    const all = () => (asked++, els);
    const read = { tag: (e: Wanted) => e.tag, text: (e: Wanted) => e.text, path: (e: Wanted) => e.css };
    expect(locateElement({ css: 'b', tag: 'p', text: 'y' }, els[1], all, read)).toBe(els[1]);
    expect(asked).toBe(0);
    // A script put an element before it: the path leads to another, so the page is looked through.
    expect(locateElement({ css: 'a', tag: 'p', text: 'y' }, els[0], all, read)).toBe(els[1]);
    expect(asked).toBe(1);
  });
});
