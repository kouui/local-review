// Ported from test_highlight.js: GitHub's block and inline forms, escaped, with links only to
// http(s) and mailto.
import { describe, expect, it } from 'vitest';
import { md, mdInline } from '../src/lib/markdown';

describe('md', () => {
  it('renders inline forms', () => {
    expect(md('Hi `a<b>` and **bold**, *it*, _it_, ~~gone~~')).toBe(
      '<p>Hi <code>a&lt;b&gt;</code> and <strong>bold</strong>, <em>it</em>, <em>it</em>, <del>gone</del></p>');
    expect(md('snake_case_name and 2*3*4')).toBe('<p>snake_case_name and 2*3*4</p>');
  });

  it('keeps line breaks in a paragraph and splits paragraphs', () => {
    expect(md('line one\nline two\n\nnext')).toBe('<p>line one<br>line two</p><p>next</p>');
  });

  it('renders indented and fenced code', () => {
    expect(md('Text:\n\n    let x = 1\n    <y>\n\nafter')).toBe('<p>Text:</p><pre><code>let x = 1\n&lt;y&gt;</code></pre><p>after</p>');
    const fenced = md('```swift\nlet s = "<x>"\n```');
    expect(fenced.startsWith('<pre><code>')).toBe(true);
    expect(fenced).toContain('hljs-keyword');
    expect(fenced).toContain('&lt;x&gt;');
    expect(md('~~~\n**not bold**\n~~~')).toBe('<pre><code>**not bold**</code></pre>');
  });

  it('renders lists', () => {
    expect(md('- one\n- two `x`\n  continued\n- three')).toBe(
      '<ul><li><p>one</p></li><li><p>two <code>x</code><br>continued</p></li><li><p>three</p></li></ul>');
    expect(md('1. a\n2. b\n   - nested\n3. c')).toBe(
      '<ol><li><p>a</p></li><li><p>b</p><ul><li><p>nested</p></li></ul></li><li><p>c</p></li></ol>');
    expect(md('3) x')).toBe('<ol start="3"><li><p>x</p></li></ol>');
    expect(md('- item\n\n      code in item\n- next')).toBe(
      '<ul><li><p>item</p><pre><code>code in item</code></pre></li><li><p>next</p></li></ul>');
  });

  it('renders headings, quotes and rules', () => {
    expect(md('## Title #\n> quoted *x*\n> more\n\n---')).toBe(
      '<h2>Title</h2><blockquote><p>quoted <em>x</em><br>more</p></blockquote><hr>');
  });

  it('renders tables with alignment and escaped pipes', () => {
    expect(md('| a | b |\n|:--|--:|\n| `1\\|x` | **2** |')).toBe(
      '<table><thead><tr><th style="text-align:left">a</th><th style="text-align:right">b</th></tr></thead>' +
      '<tbody><tr><td style="text-align:left"><code>1|x</code></td><td style="text-align:right"><strong>2</strong></td></tr></tbody></table>');
  });

  it('links http(s) only, escaped', () => {
    expect(md('[docs](https://x.dev/a?b=1&c=2) and https://y.dev/p.')).toBe(
      '<p><a href="https://x.dev/a?b=1&amp;c=2" target="_blank" rel="noopener noreferrer">docs</a> and ' +
      '<a href="https://y.dev/p" target="_blank" rel="noopener noreferrer">https://y.dev/p</a>.</p>');
  });

  it('refuses javascript: links and raw HTML', () => {
    expect(md('[x](javascript:alert(1)) <img src=x onerror=alert(1)>')).toBe(
      '<p>[x](javascript:alert(1)) &lt;img src=x onerror=alert(1)&gt;</p>');
    expect(md('<script>alert(1)</script>')).toBe('<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>');
    expect(md('[x](JavaScript:alert(1))')).not.toContain('<a');
    expect(md('[x](data:text/html,<b>)')).not.toContain('<a');
  });

  it('keeps quotes out of link attributes', () => {
    const html = md('[a](https://x.dev/"onmouseover="alert(1))');
    expect(html).not.toContain('"onmouseover');
    expect(md("[a](https://x.dev/'onmouseover='alert(1))")).not.toContain("'onmouseover");
    expect(md('https://x.dev/"><img src=x>')).not.toContain('<img');
  });

  it('honours backslash escapes and double-backtick code', () => {
    expect(md('\\*not em\\* `` a`b ``')).toBe('<p>*not em* <code>a`b</code></p>');
  });

  it("highlights unlabelled code as the discussed file's language; a fence's label wins", () => {
    const swiftIndented = md('    let s = "x"', 'swift');
    expect(swiftIndented).toContain('hljs-keyword');
    expect(swiftIndented).toContain('hljs-string');
    expect(md('- a\n\n      let x = 1', 'swift')).toContain('hljs-keyword');
    expect(md('```\nval x = 1\n```', 'kotlin')).toContain('hljs-keyword');
    expect(md('```text\nlet x = 1\n```', 'swift')).not.toContain('hljs-');
    expect(md('    let x = 1')).not.toContain('hljs-');
  });

  it('drops NUL bytes and normalizes CRLF', () => {
    expect(md('a\r\nb\0c')).toBe('<p>a<br>bc</p>');
  });
});

describe('mdInline', () => {
  it('escapes everything that is not markup', () => {
    expect(mdInline('<b>x</b> & "q"')).toBe('&lt;b&gt;x&lt;/b&gt; &amp; &quot;q&quot;');
  });
});
