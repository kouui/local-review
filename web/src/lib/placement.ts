// Where each comment shows on the diff page: under the line it anchors to, above a file's lines
// (when its line isn't on the page, or it is about the whole file or a quote), with the other
// files not in this diff, or with the general (file-less) threads.
//
// A comment on the live files (rev "worktree") belongs on the new side. A comment on a commit
// belongs on the side that shows that commit: the old side when it is the view's old revision,
// the new side when it is the view's new one (one commit's view); anywhere else the same line
// number is other code, so it goes with the files not in this diff.
import { shownLines } from './diffrows';
import { WORKTREE, type Comment, type FileDiff } from './types';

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
  files: FileDiff[], comments: Comment[], oldRev: string, newRev: string, rendered: (f: FileDiff) => boolean,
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
    const side = t.rev === WORKTREE || t.rev === newRev ? 'new' : t.rev === oldRev ? 'old' : null;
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
