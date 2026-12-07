<script lang="ts">
  import { t } from '../lib/i18n/index.svelte';
  import { useApp } from '../lib/state/app.svelte';

  let { open = $bindable(false) }: { open?: boolean } = $props();
  const { review, ui } = useApp();
  let dlg: HTMLDialogElement;
  let error = $state('');
  let busy = $state(false);

  $effect(() => {
    if (open && !dlg.open) {
      error = '';
      dlg.showModal();
    } else if (!open && dlg.open) dlg.close();
  });

  async function submit() {
    busy = true;
    try {
      await review.submit();
      open = false;
      ui.showBanner('banner.submitted');
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<dialog bind:this={dlg} onclose={() => (open = false)} data-testid="submit-dialog">
  <h3>{t('submit.title')}</h3>
  <p class="hint">{review.drafts ? t('submit.info', { n: review.drafts }) : t('submit.none')}</p>
  <div class="btns">
    {#if error}<span class="err" data-content>{error}</span>{/if}
    <button onclick={() => (open = false)}>{t('cancel')}</button>
    <button class="primary" onclick={submit} disabled={!review.drafts || busy}>{t('submit.go')}</button>
  </div>
</dialog>

<style>
  dialog { border: 1px solid var(--border); border-radius: 10px; background: var(--bg); color: var(--fg); width: 560px; max-width: calc(100vw - 32px); padding: 20px; }
  dialog::backdrop { background: rgba(0, 0, 0, .4); }
  h3 { margin-top: 0; font-size: 16px; font-weight: 600; }
</style>
