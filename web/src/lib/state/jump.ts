import { tick } from 'svelte';
import type { Ref } from '../types';
import type { App } from './app.svelte';
import { revealFile } from './reveal';

/** Scrolls the diff to a chat reference and lights up its lines, or says why it can't. */
export async function jumpToRef(app: App, r: Ref) {
  const { diff, ui, meta } = app;
  const where = { loc: `${r.file}:${r.current_line ?? r.anchor?.line ?? ''}` };
  if (ui.display !== 'diff') {
    ui.setDisplay('diff');
    await tick();
  }
  // Showing the diff (for the first time, say, on a page opened in Snapshot) starts loading it:
  // look for the reference only in the view that load produces.
  await diff.settled();
  const f = diff.view?.files.find((x) => (r.side === 'old' ? x.old_path : x.new_path) === r.file);
  // Old-side lines belong to the revision the reference was made against, as in placeComments:
  // the same line number in another old revision is other code.
  const otherRev = r.side === 'old' && r.old_rev !== diff.view?.old_rev;
  if (!f || r.outdated || otherRev || (r.branch && r.branch !== (diff.reviewBranch ?? meta.branch))) {
    ui.showBanner(r.outdated ? 'banner.refChanged' : 'banner.refNotInView', where);
    return;
  }
  const sec = await revealFile(app, f);
  if (!sec || !r.current_line) return;
  await tick();
  const row = sec.querySelector(`tr.ln[data-${r.side === 'old' ? 'o' : 'n'}="${r.current_line}"]`);
  row?.scrollIntoView({ block: 'center' });
  ui.flashRange({ file: f.path, side: r.side ?? 'new', start: r.current_start || r.current_line, end: r.current_line });
}
