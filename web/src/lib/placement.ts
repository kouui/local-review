// Where each comment shows on the diff page: under the line it anchors to, above a file's lines
// (when its line isn't on the page, or it is about the whole file or a quote), with the other
// files not in this diff, or with the general (file-less) threads.
//
// A comment belongs on the side of the diff that shows its revision (see sideFor); anywhere else
// the same line number is other code, so it goes with the files not in this diff.
import { shownLines } from './diffrows';
import { WORKTREE, type Comment, type FileDiff, type Side } from './types';

/** What sideFor needs of a diff view. */
export interface ViewRevs {
  mode: string;
  old_rev: string;
  new_rev: string;
}

/**
 * The side of a diff view that shows a revision, or null when neither does. A comment on a commit
 * is on the old side when that commit is the view's old revision, on the new side when it is the
 * new one (one commit's view). One on the live files (rev "worktree") is on the new side, which
 * shows them (or, for a stack branch, the branch's live content, where its comments were made),
 * except in one commit's view: that new side is history, where its line numbers are other code.
 */
export function sideFor(rev: string, v: ViewRevs): Side | null {
  if (rev === WORKTREE) return v.mode === 'commit' ? null : 'new';
  return rev === v.new_rev ? 'new' : rev === v.old_rev ? 'old' : null;
}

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
  files: FileDiff[], comments: Comment[], view: ViewRevs, rendered: (f: FileDiff) => boolean,
): Placement {
  const byNew = new Map<string, FileDiff>(), byOld = new Map<string, FileDiff>();
  for (const f of files) {
    if (f.new_path) byNew.set(f.new_path, f);
    if (f.old_path) byOld.set(f.old_path, f);
  }
  const out: Placement = { general: [], other: [], files: new Map() };
  const shown = new Map<FileDiff, ReturnType<typeof shownLines>>();
  for (const c of comments) {
    const t = c.target;
    if (!t || !c.selector) {
      out.general.push(c);
      continue;
    }
    const side = sideFor(t.rev, view);
    const f = side === 'new' ? byNew.get(t.path) : side === 'old' ? byOld.get(t.path) : undefined;
    if (!f || !side) {
      out.other.push(c);
      continue;
    }
    let fp = out.files.get(f.path);
    if (!fp) out.files.set(f.path, (fp = { lines: new Map(), outside: [] }));
    let onPage = false;
    if (c.selector.type === 'lines' && !c.outdated && c.current_line && rendered(f)) {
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
