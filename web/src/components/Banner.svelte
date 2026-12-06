<script lang="ts">
  import { t } from '../lib/i18n/index.svelte';
  import { useApp } from '../lib/state/app.svelte';

  let { refresh }: { refresh: () => void } = $props();
  const { ui } = useApp();
</script>

{#if ui.banner}
  <div class="banner" role="status">
    <span>{t(ui.banner.key, ui.banner.params)}</span>
    {#if ui.banner.reload}
      <button onclick={() => { ui.hideBanner(); refresh(); }}>{t('banner.reload')}</button>
    {/if}
    <button class="link" onclick={() => ui.hideBanner()}>{t('banner.dismiss')}</button>
  </div>
{/if}

<style>
  .banner { display: flex; gap: 12px; align-items: center; padding: 8px 20px; background: var(--warn-bg);
            color: var(--fg); font-size: 13px; border-bottom: 1px solid var(--border); }
</style>
