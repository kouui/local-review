// Turns a file's hunks into table rows, highlighted, for the one-column and side-by-side layouts.
// Each hunk's old side (context + deletions) and new side (context + additions) are highlighted
// as one block each, so multi-line strings and comments come out right.
import { highlightLines, langFor } from './highlight';
import type { FileDiff, Hunk, Line, Side } from './types';

export interface HunkRow {
  kind: 'hunk';
  key: string;
  header: string;
}

/** One line of the one-column layout. `side`/`line` are where a comment on it anchors. */
export interface UnifiedRow {
  kind: 'line';
  key: string;
  t: Line['t'];
  o: number | null;
  n: number | null;
  side: Side;
  line: number;
  code: string;
}

/** One side of a side-by-side row; null when that side has no line there. */
export interface Half {
  t: Line['t'];
  num: number | null;
  code: string;
}

/**
 * One row of the side-by-side layout: old on the left, new on the right. Context lines fill both
 * halves; within a change, deletions and additions pair up row by row and a side with nothing
 * left is blank. A row keeps the same o/n as in one column, so anchoring and ranges work alike.
 */
export interface SplitRow {
  kind: 'line';
  key: string;
  change: 'ctx' | 'change';
  o: number | null;
  n: number | null;
  side: Side;
  old: Half | null;
  new: Half | null;
}

function sides(h: Hunk, oldLang: string | null, newLang: string | null) {
  const oldHtml = highlightLines(h.lines.filter((l) => l.t !== 'add').map((l) => l.s), oldLang);
  const newHtml = highlightLines(h.lines.filter((l) => l.t !== 'del').map((l) => l.s), newLang);
  return { oldHtml, newHtml };
}

export function unifiedRows(f: Pick<FileDiff, 'old_path' | 'new_path' | 'hunks'>): (HunkRow | UnifiedRow)[] {
  const rows: (HunkRow | UnifiedRow)[] = [];
  const oldLang = langFor(f.old_path), newLang = langFor(f.new_path);
  f.hunks.forEach((h, hi) => {
    rows.push({ kind: 'hunk', key: `h${hi}`, header: h.header });
    const { oldHtml, newHtml } = sides(h, oldLang, newLang);
    let oi = 0, ni = 0;
    for (const l of h.lines) {
      let code: string;
      if (l.t === 'del') code = oldHtml[oi++];
      else if (l.t === 'add') code = newHtml[ni++];
      else {
        oi++;
        code = newHtml[ni++];
      }
      const side: Side = l.t === 'del' ? 'old' : 'new';
      rows.push({
        kind: 'line', key: `${l.o ?? ''}:${l.n ?? ''}`, t: l.t, o: l.o, n: l.n, side,
        line: (side === 'old' ? l.o : l.n) ?? 0, code,
      });
    }
  });
  return rows;
}

export function splitRows(f: Pick<FileDiff, 'old_path' | 'new_path' | 'hunks'>): (HunkRow | SplitRow)[] {
  const rows: (HunkRow | SplitRow)[] = [];
  const oldLang = langFor(f.old_path), newLang = langFor(f.new_path);
  const half = (l: Line | undefined, side: Side, code: string): Half | null =>
    l ? { t: l.t, num: side === 'old' ? l.o : l.n, code } : null;
  const row = (o: Line | undefined, n: Line | undefined, oCode: string, nCode: string) => {
    rows.push({
      kind: 'line', key: `${o?.o ?? ''}:${n?.n ?? ''}`, change: o && n && o === n ? 'ctx' : 'change',
      o: o?.o ?? null, n: n?.n ?? null, side: n ? 'new' : 'old',
      old: half(o, 'old', oCode), new: half(n, 'new', nCode),
    });
  };
  f.hunks.forEach((h, hi) => {
    rows.push({ kind: 'hunk', key: `h${hi}`, header: h.header });
    const { oldHtml, newHtml } = sides(h, oldLang, newLang);
    let oi = 0, ni = 0;
    for (let k = 0; k < h.lines.length;) {
      const l = h.lines[k];
      if (l.t !== 'add' && l.t !== 'del') {
        row(l, l, oldHtml[oi++], newHtml[ni++]);
        k++;
        continue;
      }
      const dels: Line[] = [], adds: Line[] = [];
      while (k < h.lines.length && h.lines[k].t === 'del') dels.push(h.lines[k++]);
      while (k < h.lines.length && h.lines[k].t === 'add') adds.push(h.lines[k++]);
      for (let j = 0; j < Math.max(dels.length, adds.length); j++) {
        row(dels[j], adds[j], dels[j] ? oldHtml[oi++] : '', adds[j] ? newHtml[ni++] : '');
      }
    }
  });
  return rows;
}

/** A row's line number on one side, or 0 when it has no line there. */
export function lineOn(row: { o: number | null; n: number | null }, side: Side): number {
  return (side === 'old' ? row.o : row.n) || 0;
}

/** The line numbers a file's hunks show on each side, to tell whether a comment has a row. */
export function shownLines(f: Pick<FileDiff, 'hunks'>): { old: Set<number>; new: Set<number> } {
  const out = { old: new Set<number>(), new: new Set<number>() };
  for (const h of f.hunks) {
    for (const l of h.lines) {
      if (l.o != null) out.old.add(l.o);
      if (l.n != null) out.new.add(l.n);
    }
  }
  return out;
}
