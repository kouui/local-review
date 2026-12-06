<script lang="ts">
  // What the diff compares: the mode, and the commit, stack branch or compared revision it needs.
  import { t, type Key } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import type { DiffMode } from '../../lib/types';
  import RevPicker from './RevPicker.svelte';

  const { meta, review, diff, snap } = useApp();

  const modes: { mode: DiffMode; key: Key }[] = [
    { mode: 'branch', key: 'mode.branch' },
    { mode: 'commit', key: 'mode.commit' },
    { mode: 'stack', key: 'mode.stack' },
    { mode: 'since', key: 'mode.since' },
    { mode: 'working', key: 'mode.working' },
    { mode: 'compare', key: 'mode.compare' },
  ];
  const commits = $derived(diff.commits ?? []);
  const index = $derived(commits.findIndex((c) => c.sha === diff.commit));

  $effect(() => {
    if (diff.mode === 'compare' && !snap.revs) void snap.loadRevs();
  });
</script>

<label class="ctl">{t('mode.label')}
  <select value={diff.mode} onchange={(e) => diff.setMode(e.currentTarget.value as DiffMode)} title={t('mode.title')} data-testid="mode">
    {#each modes as m (m.mode)}
      {#if m.mode !== 'stack' || meta.stack}
        <option value={m.mode} disabled={m.mode === 'since' && !review.reviews.length}>{t(m.key)}</option>
      {/if}
    {/each}
  </select>
</label>

{#if diff.mode === 'commit' && commits.length}
  <span class="stepper">
    <button onclick={() => diff.stepCommit(-1)} disabled={index <= 0} title={t('commit.prev')} aria-label={t('commit.prev')}>‹</button>
    <select value={diff.commit} onchange={(e) => diff.setCommit(e.currentTarget.value)} title={t('commit.title')} data-content data-testid="commit">
      {#each commits as c, i (c.sha)}
        <option value={c.sha}>{i + 1}/{commits.length} {c.short} {c.subject}</option>
      {/each}
    </select>
    <button onclick={() => diff.stepCommit(1)} disabled={index >= commits.length - 1} title={t('commit.next')} aria-label={t('commit.next')}>›</button>
  </span>
{/if}

{#if diff.mode === 'stack' && meta.stack}
  <label class="ctl stack">{t('stack.label')}
    <select value={diff.stackBranch} onchange={(e) => diff.setStackBranch(e.currentTarget.value)} title={t('stack.title')} data-testid="stack">
      {#each meta.stack as p, i (p.branch)}
        <option value={p.branch} data-content>{p.branch === meta.branch ? '● ' : ''}{i + 1}. {p.title || p.branch}</option>
      {/each}
    </select>
  </label>
{/if}

{#if diff.mode === 'compare'}
  <label class="ctl compare">{t('compare.label')}
    <RevPicker value={diff.compareRev} revs={snap.revs} onpick={(rev) => diff.setCompareRev(rev)}
               placeholder={t('compare.placeholder')} testid="compare-rev" />
  </label>
{/if}

<style>
  .ctl { color: var(--muted); font-size: 12px; display: flex; gap: 6px; align-items: center; white-space: nowrap; }
  .stepper { display: flex; gap: 6px; align-items: center; min-width: 0; flex-shrink: 1 !important; }
  .stepper button { padding: 3px 10px; }
  .stepper select { min-width: 100px; max-width: 380px; text-overflow: ellipsis; }
  .stack { min-width: 0; flex-shrink: 1 !important; }
  .stack select { min-width: 80px; max-width: 360px; text-overflow: ellipsis; }
  .compare { min-width: 0; flex-shrink: 1 !important; }
  .compare :global(input) { min-width: 90px; flex-shrink: 1; }
</style>
