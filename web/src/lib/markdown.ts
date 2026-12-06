// GitHub-flavoured markdown for comment and chat bodies: fenced (highlighted) and indented code,
// headings, lists, quotes, tables and rules, with inline code, bold, italics, strikethrough and
// links. Text is escaped before any markup is added, and links only go to http(s) and mailto. Code
// blocks without a language (indented, or a bare ``` fence) are highlighted as `lang`, the
// language of the file being discussed.
import { esc, highlightLines, knownLanguage } from './highlight';

const MD_FENCE = /^ {0,3}(`{3,}|~{3,})\s*([\w+#.-]*)/;
const MD_INDENT = /^( {4}|\t)/;
const MD_HEADING = /^ {0,3}(#{1,6})\s+(.*?)(?:\s+#+)?\s*$/;
const MD_RULE = /^ {0,3}([-*_])(?:\s*\1){2,}\s*$/;
const MD_ITEM = /^( {0,3})([-*+]|\d{1,9}[.)])(\s+|$)/;
const MD_QUOTE = /^ {0,3}> ?/;
const MD_TABLE_SEP = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;

export function md(text: string, lang: string | null = null): string {
  const lines = String(text).replace(/\r\n?/g, '\n').replace(/\0/g, '').split('\n');
  const out: string[] = [];
  const blank = (l: string | undefined) => l === undefined || !l.trim();
  const isTable = (i: number) =>
    lines[i].includes('|') && MD_TABLE_SEP.test(lines[i + 1] || '') && (lines[i + 1] || '').includes('-');
  const startsBlock = (i: number) =>
    MD_FENCE.test(lines[i]) || MD_HEADING.test(lines[i]) || MD_RULE.test(lines[i]) ||
    MD_ITEM.test(lines[i]) || MD_QUOTE.test(lines[i]) || isTable(i);
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    let m: RegExpMatchArray | null;
    if (blank(line)) {
      i++;
      continue;
    }
    if ((m = line.match(MD_FENCE))) {
      const body: string[] = [];
      for (i++; i < lines.length && !lines[i].trim().startsWith(m[1]); i++) body.push(lines[i]);
      i++;
      out.push(mdCode(body, m[2] || lang));
    } else if (MD_INDENT.test(line)) {
      const body: string[] = [];
      while (i < lines.length && (MD_INDENT.test(lines[i]) || (blank(lines[i]) && MD_INDENT.test(lines[i + 1] || '')))) {
        body.push(lines[i++].replace(MD_INDENT, ''));
      }
      out.push(mdCode(body, lang));
    } else if ((m = line.match(MD_HEADING))) {
      out.push(`<h${m[1].length}>${mdInline(m[2])}</h${m[1].length}>`);
      i++;
    } else if (MD_RULE.test(line)) {
      out.push('<hr>');
      i++;
    } else if (MD_QUOTE.test(line)) {
      const body: string[] = [];
      while (i < lines.length && MD_QUOTE.test(lines[i])) body.push(lines[i++].replace(MD_QUOTE, ''));
      out.push(`<blockquote>${md(body.join('\n'), lang)}</blockquote>`);
    } else if (MD_ITEM.test(line)) {
      const ordered = /\d/.test(line.match(MD_ITEM)![2]);
      const items: string[] = [];
      while (i < lines.length) {
        const im = lines[i].match(MD_ITEM);
        if (!im || /\d/.test(im[2]) !== ordered) break;
        // An item's own lines: the rest of its first line, then anything indented past its marker
        // (nested lists and code included) or lazily continuing its paragraph.
        const width = im[0].length - (im[3] ? im[3].length - 1 : 0);
        const body = [lines[i].slice(im[0].length)];
        for (i++; i < lines.length; i++) {
          const l = lines[i];
          if (blank(l)) {
            if (!blank(lines[i + 1]) && /^\s/.test(lines[i + 1]) && lines[i + 1].search(/\S/) >= width) {
              body.push('');
              continue;
            }
            break;
          }
          const indent = l.search(/\S/);
          if (indent >= width) body.push(l.slice(Math.min(indent, width)));
          else if (!startsBlock(i)) body.push(l.trim());
          else break;
        }
        items.push(body.join('\n'));
        if (blank(lines[i]) && MD_ITEM.test(lines[i + 1] || '')) i++;
      }
      const start = ordered ? parseInt(line.match(MD_ITEM)![2], 10) : 1;
      const tag = ordered ? 'ol' : 'ul';
      out.push(`<${tag}${start !== 1 ? ` start="${start}"` : ''}>${items.map((b) => `<li>${md(b, lang)}</li>`).join('')}</${tag}>`);
    } else if (isTable(i)) {
      const cells = (l: string) =>
        l.trim().replace(/^\||\|$/g, '').split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, '|'));
      const align = cells(lines[i + 1]).map((c) =>
        c.endsWith(':') ? (c.startsWith(':') ? 'center' : 'right') : c.startsWith(':') ? 'left' : '');
      const row = (l: string, tag: string) =>
        `<tr>${cells(l).map((c, k) => `<${tag}${align[k] ? ` style="text-align:${align[k]}"` : ''}>${mdInline(c)}</${tag}>`).join('')}</tr>`;
      const head = row(lines[i], 'th');
      const rows: string[] = [];
      for (i += 2; i < lines.length && !blank(lines[i]) && lines[i].includes('|'); i++) rows.push(row(lines[i], 'td'));
      out.push(`<table><thead>${head}</thead><tbody>${rows.join('')}</tbody></table>`);
    } else {
      const para = [line.trim()];
      for (i++; i < lines.length && !blank(lines[i]) && !startsBlock(i) && !MD_INDENT.test(lines[i]); i++) para.push(lines[i].trim());
      out.push(`<p>${para.map(mdInline).join('<br>')}</p>`);
    }
  }
  return out.join('');
}

function mdCode(lines: string[], info: string | null): string {
  const lang = info && knownLanguage(info) ? info : null;
  return `<pre><code>${highlightLines(lines, lang).join('\n')}</code></pre>`;
}

export function mdInline(text: string): string {
  // Code spans and backslash escapes are set aside first, so nothing inside them becomes markup.
  const kept: string[] = [];
  const keep = (html: string) => `\0${kept.push(html) - 1}\0`;
  let s = text
    .replace(/(`+)(?!`)([\s\S]*?[^`])\1(?!`)/g, (_, _t, c: string) => keep(`<code>${esc(/^ .* $/.test(c) ? c.slice(1, -1) : c)}</code>`))
    .replace(/\\([\\`*_{}[\]()#+\-.!~|>])/g, (_, c: string) => keep(esc(c)));
  const link = (href: string, label: string) =>
    keep(`<a href="${href}" target="_blank" rel="noopener noreferrer">`) + label + keep('</a>');
  s = esc(s)
    .replace(/\[([^\]]+)\]\(((?:https?:\/\/|mailto:)[^\s)]+)\)/g, (_, label: string, href: string) => link(href, label))
    .replace(/(^|[\s(])(https?:\/\/[^\s<]*[^\s<.,:;!?"')\]])/g, (_, pre: string, href: string) => pre + link(href, href))
    .replace(/(\*\*|__)(?=\S)([\s\S]*?\S)\1/g, '<strong>$2</strong>')
    .replace(/(^|[^*\w])\*(?=[^\s*])([^*]*?[^\s*])\*(?![*\w])/g, '$1<em>$2</em>')
    .replace(/(^|[^_\w])_(?=[^\s_])([^_]*?[^\s_])_(?![_\w])/g, '$1<em>$2</em>')
    .replace(/~~(?=\S)([\s\S]*?\S)~~/g, '<del>$1</del>');
  return s.replace(/\0(\d+)\0/g, (_, n: string) => kept[+n]);
}
