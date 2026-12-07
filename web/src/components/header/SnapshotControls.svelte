<script lang="ts">
  // Which snapshot to browse: the working tree, or any revision.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import RevPicker from './RevPicker.svelte';

  const { snap } = useApp();
</script>

<span class="ctl"><span class="lbl">{t('snapshot.rev')}</span>
  <span class="seg">
    <button class:on={snap.rev === ''} onclick={() => snap.setRev('')} data-testid="snap-working">{t('snapshot.workingTree')}</button>
  </span>
  <RevPicker value={snap.rev} revs={snap.revs} onpick={(rev) => snap.setRev(rev)} placeholder={t('snapshot.revPlaceholder')}
             label={t('snapshot.rev')} testid="snap-rev" />
</span>

<style>
  /* A grid, so that the revision field shrinks inside the box rather than spilling out of it. */
  .ctl { display: inline-grid; grid-auto-flow: column; grid-template-columns: auto max-content minmax(90px, 170px); column-gap: 6px;
         align-items: center; justify-content: start; flex-shrink: 1 !important; color: var(--muted); font-size: 12px; white-space: nowrap; }
  .seg button { padding: 2px 10px; }
  :global(header[data-icons]) .lbl { display: none; }
  :global(header[data-icons]) .ctl { grid-template-columns: max-content minmax(90px, 170px); }
</style>
