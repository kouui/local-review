// Ported from test_highlight.js: language detection and splitting highlighted blocks into lines.
import { describe, expect, it } from 'vitest';
import { esc, highlightLines, hljs, langFor } from '../src/lib/highlight';

const strip = (h: string) =>
  h.replace(/<[^>]+>/g, '').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"')
    .replace(/&#x27;|&#39;/g, "'").replace(/&amp;/g, '&');

describe('langFor', () => {
  it('maps paths to highlight.js languages', () => {
    expect(langFor('a/B.kt')).toBe('kt');
    expect(langFor('build.gradle.kts')).toBe('kts');
    expect(langFor('x.gradle')).toBe('gradle');
    expect(langFor('res/values/strings.xml')).toBe('xml');
    expect(langFor('gradle.properties')).toBe('properties');
    expect(langFor('libs.versions.toml')).toBe('ini');
    expect(langFor('LICENSE')).toBe(null);
    expect(langFor('x.weird')).toBe(null);
    expect(langFor('Makefile')).toBe('makefile');
    expect(langFor(null)).toBe(null);
  });

  it('has the extra languages the old UI vendored', () => {
    for (const l of ['dart', 'gradle', 'groovy', 'properties', 'protobuf', 'kotlin', 'swift', 'xml', 'ini']) {
      expect(hljs.getLanguage(l), l).toBeTruthy();
    }
  });
});

describe('highlightLines', () => {
  const kt = ['/**', ' * multi-line <doc>', ' */', 'val x = "a<b" // c', 'fun f(): Int = 1'];
  const out = highlightLines(kt, 'kotlin');

  it('keeps one entry per line, with balanced spans', () => {
    expect(out).toHaveLength(5);
    for (const l of out) expect((l.match(/<span/g) || []).length, l).toBe((l.match(/<\/span>/g) || []).length);
  });

  it('carries multi-line tokens across lines and escapes text', () => {
    expect(out[1]).toContain('hljs-comment');
    expect(out[1]).toContain('&lt;doc&gt;');
    expect(out[3]).toContain('hljs-string');
    expect(out[3]).toContain('&lt;');
    out.forEach((l, i) => expect(strip(l)).toBe(kt[i]));
  });

  it('handles XML with entities', () => {
    const xml = highlightLines(['<string name="a">Hi &amp; bye</string>', ''], 'xml');
    expect(xml).toHaveLength(2);
    expect(strip(xml[0])).toBe('<string name="a">Hi &amp; bye</string>');
  });

  it('just escapes without a language', () => {
    expect(highlightLines(['<x>'], null)).toEqual(['&lt;x&gt;']);
    expect(highlightLines([], 'kotlin')).toEqual([]);
  });

  it('escapes quotes for attributes', () => {
    expect(esc(`<a href="x" title='y'>&`)).toBe('&lt;a href=&quot;x&quot; title=&#39;y&#39;&gt;&amp;');
  });
});
