<script lang="ts">
  // What the view compares, built here rather than taken from the server's English label.
  import { t, when } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import type { DiffView } from '../../lib/types';

  let { view }: { view: DiffView } = $props();
  const { meta, review, diff } = useApp();
  const commit = $derived(diff.commits?.find((c) => c.sha === diff.commit));
  const phase = $derived(meta.stack?.find((p) => p.branch === view.branch));
  const last = $derived(review.reviews[review.reviews.length - 1]);
</script>

{#if view.mode === 'branch'}
  <code data-content>{view.base}</code> ({t('label.mergeBase')} <code data-content>{view.old_rev.slice(0, 8)}</code>) → {t('label.workingTree')}
{:else if view.mode === 'commit'}
  <code data-content>{commit?.short ?? view.new_tree.slice(0, 8)}</code> <span data-content>{commit?.subject ?? ''}</span> ({t('label.committed')})
{:else if view.mode === 'working'}
  HEAD → {t('label.workingTree')} ({t('label.uncommitted')})
{:else if view.mode === 'since'}
  {t('label.lastReview', { when: when(last?.submitted_at) })} → {t('label.workingTree')}
{:else if view.mode === 'stack'}
  <code data-content>{phase?.parent ?? ''}</code> → <code data-content>{view.branch}</code>
  ({view.branch === meta.branch ? t('label.workingTree') : t('label.committed')})
{:else if view.mode === 'compare'}
  <code data-content>{diff.compareRev}</code> (<code data-content>{view.old_rev.slice(0, 8)}</code>) → {t('label.workingTree')}
{/if}

<style>
  code { font-family: var(--mono); font-size: 12px; }
</style>
