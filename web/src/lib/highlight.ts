// Syntax highlighting: the same languages the old UI vendored (highlight.js's common set plus
// Dart, Gradle, Groovy, .properties and protobuf), and helpers that keep multi-line tokens right.
import hljs from 'highlight.js/lib/common';
import dart from 'highlight.js/lib/languages/dart';
import gradle from 'highlight.js/lib/languages/gradle';
import groovy from 'highlight.js/lib/languages/groovy';
import properties from 'highlight.js/lib/languages/properties';
import protobuf from 'highlight.js/lib/languages/protobuf';

hljs.registerLanguage('groovy', groovy);
hljs.registerLanguage('gradle', gradle);
hljs.registerLanguage('properties', properties);
hljs.registerLanguage('protobuf', protobuf);
hljs.registerLanguage('dart', dart);

export { hljs };

const ESC: Record<string, string> = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };

/** Escapes text for HTML content and attribute values. */
export function esc(s: unknown): string {
  return String(s).replace(/[&<>"']/g, (c) => ESC[c]);
}

const LANG_ALIASES: Record<string, string> = { toml: 'ini', cfg: 'ini', conf: 'ini', pro: 'properties', mdx: 'markdown' };

/** The highlight.js language for a path, from its extension (or name), or null. */
export function langFor(path: string | null | undefined): string | null {
  if (!path) return null;
  const name = path.split('/').pop()!.toLowerCase();
  if (name === 'dockerfile' || name === 'makefile') return hljs.getLanguage(name) ? name : null;
  const ext = name.includes('.') ? name.split('.').pop()! : '';
  const lang = LANG_ALIASES[ext] || ext;
  return lang && hljs.getLanguage(lang) ? lang : null;
}

/** Whether highlight.js knows a language name or alias. */
export function knownLanguage(name: string | null | undefined): boolean {
  return !!name && !!hljs.getLanguage(name);
}

/**
 * Highlights a block of lines together (so multi-line strings and comments are tokenized right)
 * and splits the result back into per-line HTML, closing and reopening spans that cross line
 * breaks. Without a language each line is just escaped.
 */
export function highlightLines(lines: string[], lang: string | null): string[] {
  if (!lang || !lines.length) return lines.map(esc);
  let html: string;
  try {
    html = hljs.highlight(lines.join('\n'), { language: lang, ignoreIllegals: true }).value;
  } catch {
    return lines.map(esc);
  }
  const out: string[] = [];
  const open: string[] = [];
  let cur = '';
  const re = /(<span[^>]*>)|(<\/span>)|([^<]+)/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(html))) {
    if (m[1]) {
      open.push(m[1]);
      cur += m[1];
    } else if (m[2]) {
      open.pop();
      cur += m[2];
    } else {
      m[3].split('\n').forEach((part, i) => {
        if (i > 0) {
          out.push(cur + '</span>'.repeat(open.length));
          cur = open.join('');
        }
        cur += part;
      });
    }
  }
  out.push(cur);
  return out.length === lines.length ? out : lines.map(esc);
}
