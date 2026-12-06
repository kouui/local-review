// Where each comment shows on the diff page: under the line it anchors to, above a file's lines
// (when its line isn't on the page), with the other files not in this diff, or with the general
// (file-less) threads.
import { shownLines } from './diffrows';
import type { Comment, FileDiff } from './types';

export interface FilePlacement {
  /** Threads under a line, by slot: "o:<old line>" or "n:<new line>". */
  lines: Map<string, Comment[]>;
  /** Threads whose line isn't on the page (outdated, collapsed, outside the hunks). */
  outside: Comment[];
}

export interface Placement {
  general: Comment[];
  other: Comment[];
  files: Map<string, FilePlacement>;
}

export function slotKey(side: 'old' | 'new', line: number): string {
  return `${side === 'old' ? 'o' : 'n'}:${line}`;
}

export function placeComments(
  files: FileDiff[], comments: Comment[], oldRev: string, rendered: (f: FileDiff) => boolean,
): Placement {
  const byNew = new Map<string, FileDiff>(), byOld = new Map<string, FileDiff>();
  for (const f of files) {
    if (f.new_path) byNew.set(f.new_path, f);
    if (f.old_path) byOld.set(f.old_path, f);
  }
  const out: Placement = { general: [], other: [], files: new Map() };
  const shown = new Map<FileDiff, ReturnType<typeof shownLines>>();
  for (const c of comments) {
    if (!c.file) {
      out.general.push(c);
      continue;
    }
    const f = c.side === 'old' ? (c.old_rev === oldRev ? byOld.get(c.file) : undefined) : byNew.get(c.file);
    if (!f) {
      out.other.push(c);
      continue;
    }
    let fp = out.files.get(f.path);
    if (!fp) out.files.set(f.path, (fp = { lines: new Map(), outside: [] }));
    const side = c.side === 'old' ? 'old' : 'new';
    let onPage = false;
    if (!c.outdated && c.current_line && rendered(f)) {
      if (!shown.has(f)) shown.set(f, shownLines(f));
      onPage = shown.get(f)![side].has(c.current_line);
    }
    if (onPage) {
      const k = slotKey(side, c.current_line!);
      const list = fp.lines.get(k);
      if (list) list.push(c);
      else fp.lines.set(k, [c]);
    } else fp.outside.push(c);
  }
  return out;
}

/** Comments belong to the branch they were left on (stack comments to their stack branch). */
export function visibleOn(c: { branch?: string | null }, branch: string): boolean {
  return !c.branch || c.branch === branch;
}
