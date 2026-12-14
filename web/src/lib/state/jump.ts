import { tick } from 'svelte';
import { t } from '../i18n/index.svelte';
import { locText, rendersOverLines } from '../location';
import { sideFor } from '../placement';
import type { Ref } from '../types';
import type { App } from './app.svelte';
import { revealFile } from './reveal';

/**
 * Shows a chat reference and lights up its lines, or says why it can't: one made in the diff (it
 * has a side) in the diff, one made in the Snapshot view in the snapshot of its revision.
 */
export async function jumpToRef(app: App, r: Ref) {
  if (!r.target) return;
  if (!r.target.side) return jumpInSnapshot(app, r);
  const { diff, ui, meta } = app;
  const t0 = r.target;
  const where = { loc: locText(r, t('loc.file').trim()) };
  if (ui.display !== 'diff') {
    ui.setDisplay('diff');
    await tick();
  }
  // Showing the diff (for the first time, say, on a page opened in Snapshot) starts loading it:
  // look for the reference only in the view that load produces.
  await diff.settled();
  const v = diff.view;
  // A reference belongs to the side showing its revision, as in placeComments: the same line
  // number in another revision is other code.
  const side = v ? sideFor(t0.rev, v) : null;
  const f = side ? v?.files.find((x) => (side === 'old' ? x.old_path : x.new_path) === t0.path) : undefined;
  if (!f || !side || r.outdated || (r.branch && r.branch !== (diff.reviewBranch ?? meta.branch))) {
    ui.showBanner(r.outdated ? 'banner.refChanged' : 'banner.refNotInView', where);
    return;
  }
  const sec = await revealFile(app, f);
  if (!sec || !r.current_line) return;
  const row = await rendered(sec, `tr.ln[data-${side === 'old' ? 'o' : 'n'}="${r.current_line}"]`);
  row?.scrollIntoView({ block: 'center' });
  ui.flashRange({ file: f.path, side, start: r.current_start || r.current_line, end: r.current_line });
}

/** Opens a reference's file in the snapshot of its revision and lights up its lines. */
async function jumpInSnapshot(app: App, r: Ref) {
  const { snap, ui } = app;
  const t0 = r.target!;
  if (ui.display !== 'snapshot') {
    ui.setDisplay('snapshot');
    await tick();
  }
  await snap.goto(t0.rev, t0.path);
  // Showing the snapshot for the first time started a load of its own: wait for that too, or
  // the viewer the line is found in could be replaced right after.
  await snap.settled();
  if (snap.content?.path !== t0.path || r.outdated) {
    ui.showBanner(r.outdated ? 'banner.refChanged' : 'banner.refNotInView', { loc: locText(r, t('loc.file').trim()) });
    return;
  }
  if (r.current_line) await showSnapshotLines(app, t0.path, r.current_line, r.current_start);
}

/**
 * Scrolls to lines of the file the Snapshot view shows and lights them up (a chat reference's, a
 * thread's). Lines are in the source: a rendered page or SVG shows its source first.
 */
export async function showSnapshotLines(app: App, path: string, line: number, start?: number | null) {
  const { snap, ui } = app;
  if (snap.render && rendersOverLines(path)) {
    snap.setRender(false);
    await tick();
  }
  ui.revealLine = { file: path, line };
  const row = await rendered(document, `[data-testid=viewer] tr.ln[data-line="${line}"]`);
  ui.revealLine = null;
  row?.scrollIntoView({ block: 'center' });
  ui.flashRange({ file: path, side: 'new', start: start || line, end: line });
}

/**
 * The element a selector finds once it is on the page. A line far down a big file isn't rendered
 * at first (see FileViewer, and UiStore.revealLine), and rendering that many rows can take seconds
 * on a slow machine: this waits for it, up to a limit.
 */
async function rendered(root: ParentNode, selector: string, ms = 30_000): Promise<Element | null> {
  await tick();
  const end = performance.now() + ms;
  for (;;) {
    const el = root.querySelector(selector);
    if (el || performance.now() > end) return el;
    await new Promise((ok) => requestAnimationFrame(ok));
  }
}
