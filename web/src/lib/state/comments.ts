// Opening comment forms on diff lines, shared by the tables and the file headers.
import { slotKey } from '../placement';
import type { FileDiff, Side } from '../types';
import type { App } from './app.svelte';

/** Opens a form under the last line of start..end on one side of a file. */
export function openLineForm(app: App, f: FileDiff, side: Side, start: number, end: number) {
  const file = side === 'old' ? f.old_path : f.new_path;
  if (!file || !end) return;
  app.ui.lastLine = { file: f.path, side, line: end };
  app.ui.openForm(f.path, slotKey(side, end), {
    file, side, line: end, ...(start < end ? { start_line: start } : {}), old_rev: app.diff.view?.old_rev,
  }, app.diff.viewKey, app.diff.reviewBranch);
}

/** File-level comments anchor to line 1 of the new file. */
export function openFileForm(app: App, f: FileDiff) {
  if (!f.new_path) return;
  app.diff.ui(f).collapsed = false;
  app.ui.openForm(f.path, 'file', { file: f.new_path, side: 'new', line: 1 }, app.diff.viewKey, app.diff.reviewBranch);
}
