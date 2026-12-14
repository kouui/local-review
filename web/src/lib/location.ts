// Reading comment locations (target + selector) and making new ones.
import { linesLabel } from './labels';
import { WORKTREE, type Anchor, type Location, type PageElement, type Place, type Quote } from './types';

/** The file a location is about, or null for a general comment. */
export function pathOf(l: Location): string | null {
  return l.target?.path ?? null;
}

/** A lines selector's anchor, or null for any other kind. */
export function linesOf(l: Location): Anchor | null {
  return l.selector?.type === 'lines' ? l.selector : null;
}

export function quoteOf(l: Location): Quote | null {
  return l.selector?.type === 'text-quote' ? l.selector : null;
}

export function elementOf(l: Location): PageElement | null {
  return l.selector?.type === 'html-element' ? l.selector : null;
}

/** Whether a file is shown as a page in the HTML preview (anchor.IsHTML). */
export function isHTML(path: string | null | undefined): boolean {
  return !!path && /\.html?$/i.test(path);
}

/** Whether a file is an SVG: an image that is text too, shown rendered or as source. */
export function isSVG(path: string | null | undefined): boolean {
  return !!path && /\.svg$/i.test(path);
}

/**
 * Whether the Snapshot view can show a file rendered (snap.render), where its lines aren't: an
 * HTML page or an SVG. Its source shows them.
 */
export function rendersOverLines(path: string | null | undefined): boolean {
  return isHTML(path) || isSVG(path);
}

/** A location on a commit (or the old side of a diff), which never moves. */
export function pinned(l: Location): boolean {
  return !!l.target && l.target.rev !== WORKTREE;
}

/** Whether a location sits on a line (or range) rather than on the whole file or a quote. */
export function onLines(l: Location): boolean {
  return l.selector?.type === 'lines';
}

/** A quote on one line, cut to n characters. */
export function shortQuote(exact: string, n = 40): string {
  const q = exact.split(/\s+/).filter(Boolean).join(' ');
  return q.length > n ? `${q.slice(0, n).trimEnd()}…` : q;
}

/** "@abcd1234" for a location on a commit, "" for the live files. */
export function revTag(rev: string | undefined | null): string {
  return rev && rev !== WORKTREE ? `@${rev.slice(0, 8)}` : '';
}

/** An element as the UI names it: its CSS path and (the start of) its text. */
export function elementText(css: string, text: string): string {
  return text ? `${css} "${shortQuote(text)}"` : css;
}

/**
 * A short text for where a location is now: "path:12", "path:10–12", `path "quote…"`,
 * `path body > p "text…"`.
 */
export function locText(l: Location, fileWord: string): string {
  const path = pathOf(l) ?? '';
  const q = quoteOf(l);
  const e = elementOf(l);
  if (l.selector?.type === 'file') return `${path} ${fileWord}`;
  if (q) return `${path} "${shortQuote(q.exact)}"`;
  if (e) return `${path} ${elementText(e.css, e.text)}`;
  const a = linesOf(l);
  return `${path}:${linesLabel(l.current_start ?? a?.line, l.current_line ?? a?.line)}`;
}

/** A short text for a new comment's place, like locText (a chat reference not sent yet). */
export function placeText(p: Place, fileWord: string): string {
  if (p.kind === 'file') return `${p.path}${fileWord}`;
  if (p.kind === 'element') return `${p.path} ${elementText(p.css ?? '', p.text ?? '')}`;
  if (p.kind === 'text') return `${p.path} "${shortQuote(p.quote?.exact ?? '')}"`;
  return `${p.path}:${linesLabel(p.start_line, p.line)}`;
}

function placeSelector(p: Place) {
  switch (p.kind) {
    case 'file':
      return { type: 'file' };
    case 'element':
      // What was picked goes along: the server finds the element with that tag and text in the
      // source (the page's scripts, or an edit since, may have put another at its path).
      return { type: 'html-element', css: p.css, tag: p.tag, text: p.text ?? '', picked: true };
    case 'text':
      // Text of the rendered page: the server quotes its source.
      return { type: 'text-quote', ...p.quote, rendered: true };
    default:
      return { type: 'lines', line: p.line, ...(p.start_line && p.line && p.start_line < p.line ? { start_line: p.start_line } : {}) };
  }
}

/** The request body for a new comment or chat reference at a place. */
export function placeRequest(p: Place) {
  return { target: { path: p.path, rev: p.rev, side: p.side }, selector: placeSelector(p) };
}

/** The request body that makes a new comment where a location is now (a chat reference, say). */
export function requestAt(l: Location) {
  const t = l.target!;
  const target = { path: t.path, rev: t.rev, side: t.side };
  const s = l.selector!;
  if (s.type === 'lines') {
    const line = l.current_line ?? s.line;
    const start = l.current_start ?? line;
    return { target, selector: { type: 'lines', line, ...(start < line ? { start_line: start } : {}) } };
  }
  // The context goes along so the server finds the same occurrence even after the file moved.
  if (s.type === 'text-quote') {
    return { target, selector: { type: 'text-quote', exact: s.exact, prefix: s.prefix, suffix: s.suffix, position: s.position } };
  }
  // An element goes whole: the server finds it as the file is now (another element may have its
  // old path), by its tag and text, else its fallback quote.
  if (s.type === 'html-element') {
    return { target, selector: { type: 'html-element', css: s.css, tag: s.tag, text: s.text, ...(s.fallback ? { fallback: s.fallback } : {}) } };
  }
  return { target, selector: { type: 'file' } };
}

/** Whether two places are the same lines (or the same file, element or text). */
export function samePlace(a: Place, b: Place): boolean {
  return a.path === b.path && a.rev === b.rev && a.side === b.side && a.kind === b.kind && (a.line ?? 0) === (b.line ?? 0)
    && (a.start_line ?? 0) === (b.start_line ?? 0) && (a.css ?? '') === (b.css ?? '')
    && JSON.stringify(a.quote ?? null) === JSON.stringify(b.quote ?? null);
}
