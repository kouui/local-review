<script lang="ts">
  // Which snapshot to browse: the working tree, or any revision.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import RevPicker from './RevPicker.svelte';

  const { snap } = useApp();
</script>

<span class="ctl">{t('snapshot.rev')}
  <span class="seg">
    <button class:on={snap.rev === ''} onclick={() => snap.setRev('')} data-testid="snap-working">{t('snapshot.workingTree')}</button>
  </span>
  <RevPicker value={snap.rev} revs={snap.revs} onpick={(rev) => snap.setRev(rev)} placeholder={t('snapshot.revPlaceholder')} testid="snap-rev" />
</span>

<style>
  .ctl { color: var(--muted); font-size: 12px; display: flex; gap: 6px; align-items: center; white-space: nowrap; }
  .seg button { padding: 2px 10px; }
</style>
