import { tick } from 'svelte';
import type { FileDiff } from '../types';
import type { App } from './app.svelte';

/** The DOM id of a file's section on the diff page. */
export function fileId(app: App, f: FileDiff): string {
  return `f${app.diff.view?.files.indexOf(f) ?? -1}`;
}

/**
 * Opens a file and puts its header at the top of the page. Picking a file clears its viewed mark,
 * as if the box were unchecked.
 */
export async function revealFile(app: App, f: FileDiff): Promise<HTMLElement | null> {
  const { diff } = app;
  if (diff.isViewed(f)) diff.setViewed(f, false);
  diff.ui(f).collapsed = false;
  if (app.diff.kind !== 'all' && !diff.shownFiles.includes(f)) diff.setKind('all');
  await tick();
  const id = fileId(app, f);
  const sec = document.getElementById(id);
  if (!sec) return null;
  history.replaceState(null, '', `#${id}`);
  sec.scrollIntoView({ block: 'start' });
  return sec;
}
