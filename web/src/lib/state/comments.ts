// Opening comment forms on diff lines, shared by the tables and the file headers.
import { slotKey } from '../placement';
import { WORKTREE, type FileDiff, type Side } from '../types';
import type { App } from './app.svelte';

/**
 * The revision a comment on one side of the diff is about: the old side's commit; on the new
 * side the commit of the one-commit view, otherwise the live files (for a stack branch, the
 * branch's live content).
 */
function revOf(app: App, side: Side): string | null {
  const v = app.diff.view;
  if (!v) return null;
  if (side === 'old') return v.old_rev;
  return v.mode === 'commit' ? v.new_rev : WORKTREE;
}

/** Opens a form under the last line of start..end on one side of a file. */
export function openLineForm(app: App, f: FileDiff, side: Side, start: number, end: number) {
  const path = side === 'old' ? f.old_path : f.new_path;
  const rev = revOf(app, side);
  if (!path || !end || !rev) return;
  app.ui.lastLine = { file: f.path, side, line: end };
  app.ui.openForm(f.path, slotKey(side, end), {
    path, rev, side, kind: 'lines', line: end, ...(start < end ? { start_line: start } : {}),
  }, app.diff.viewKey, app.diff.reviewBranch);
}

/** A comment on the whole (new) file. */
export function openFileForm(app: App, f: FileDiff) {
  const rev = revOf(app, 'new');
  if (!f.new_path || !rev) return;
  app.diff.ui(f).collapsed = false;
  app.ui.openForm(f.path, 'file', { path: f.new_path, rev, side: 'new', kind: 'file' }, app.diff.viewKey, app.diff.reviewBranch);
}
