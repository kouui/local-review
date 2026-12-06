// The stores of one page, created once the worktree's meta is known and handed to components
// through Svelte context.
import { getContext, setContext } from 'svelte';
import { Prefs } from '../prefs';
import type { Meta } from '../types';
import { DiffStore } from './diff.svelte';
import { ReviewStore } from './review.svelte';
import { SnapshotStore } from './snapshot.svelte';
import { UiStore } from './ui.svelte';

export interface App {
  meta: Meta;
  prefs: Prefs;
  review: ReviewStore;
  diff: DiffStore;
  snap: SnapshotStore;
  ui: UiStore;
}

export function createApp(meta: Meta): App {
  const prefs = new Prefs(meta.root);
  return {
    meta,
    prefs,
    review: new ReviewStore(),
    diff: new DiffStore(meta, prefs),
    snap: new SnapshotStore(prefs),
    ui: new UiStore(prefs),
  };
}

export const APP_CONTEXT = Symbol('app');

export function provideApp(app: App) {
  setContext(APP_CONTEXT, app);
}

export function useApp(): App {
  return getContext<App>(APP_CONTEXT);
}
