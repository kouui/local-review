<script lang="ts">
  // What the diff compares: the mode, and the commit, stack branch or compared revision it needs.
  // Each picker narrows (its text ellipsized) down to a minimum when the header is short of room,
  // never below: what doesn't fit then goes to a second row, rather than over its neighbours.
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

<label class="ctl mode"><span class="lbl">{t('mode.label')}</span>
  <select value={diff.mode} onchange={(e) => diff.setMode(e.currentTarget.value as DiffMode)} title={t('mode.title')}
          aria-label={t('mode.label')} data-testid="mode">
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
  <label class="ctl stack"><span class="lbl">{t('stack.label')}</span>
    <select value={diff.stackBranch} onchange={(e) => diff.setStackBranch(e.currentTarget.value)} title={t('stack.title')}
            aria-label={t('stack.label')} data-testid="stack">
      {#each meta.stack as p, i (p.branch)}
        <option value={p.branch} data-content>{p.branch === meta.branch ? '● ' : ''}{i + 1}. {p.title || p.branch}</option>
      {/each}
    </select>
  </label>
{/if}

{#if diff.mode === 'compare'}
  <label class="ctl compare"><span class="lbl">{t('compare.label')}</span>
    <RevPicker value={diff.compareRev} revs={snap.revs} onpick={(rev) => diff.setCompareRev(rev)}
               placeholder={t('compare.placeholder')} label={t('compare.label')} testid="compare-rev" />
  </label>
{/if}

<style>
  /* A grid, so that the box's smallest width is the label plus the picker's minimum: the picker
     shrinks inside it, and nothing spills out of it. */
  .ctl, .stepper { display: inline-grid; grid-auto-flow: column; column-gap: 6px; align-items: center; justify-content: start;
                   flex-shrink: 1 !important; color: var(--muted); font-size: 12px; white-space: nowrap; }
  .ctl select, .stepper select { width: 100%; min-width: 0; text-overflow: ellipsis; }
  .mode { grid-template-columns: auto max-content; }
  .stepper { grid-template-columns: auto minmax(180px, max-content) auto; }
  .stepper button { padding: 3px 10px; }
  :global(header[data-icons]) .stepper button { padding: 3px 7px; }
  .stepper select { max-width: 380px; }
  .stack { grid-template-columns: auto minmax(160px, max-content); }
  .stack select { max-width: 360px; }
  .compare { grid-template-columns: auto 170px; }
  /* In two rows, the commit, branch or revision picker takes what the first row has left (with the
     title), rather than going down a row by itself. */
  :global(header[data-wrap]) .stepper, :global(header[data-wrap]) .stack, :global(header[data-wrap]) .compare { flex: 1 1 0 !important; }
  /* Short of room: the pickers without their labels (they keep them as aria-label). */
  :global(header[data-icons]) .lbl { display: none; }
  :global(header[data-icons]) .ctl { grid-template-columns: none; }
  :global(header[data-icons]) .mode { grid-auto-columns: minmax(100px, max-content); }
  :global(header[data-icons]) .stepper { grid-template-columns: auto minmax(100px, max-content) auto; }
  :global(header[data-icons]) .stack { grid-auto-columns: minmax(80px, max-content); }
  :global(header[data-icons]) .compare { grid-auto-columns: minmax(90px, 170px); }
</style>
