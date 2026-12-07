<script lang="ts">
  // Shown when a save finds the file changed on disk since it was opened: reload it (dropping the
  // edits) or overwrite it with them. An overwrite that fails (the file is now one the editor
  // doesn't open, say) says why here, not behind the dialog.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';

  const { snap } = useApp();
  let dlg: HTMLDialogElement;

  $effect(() => {
    if (snap.conflict && !dlg.open) dlg.showModal();
    else if (!snap.conflict && dlg.open) dlg.close();
  });
</script>

<dialog bind:this={dlg} onclose={() => (snap.conflict = null)} data-testid="conflict-dialog">
  <h3>{t('editor.conflictTitle')}</h3>
  <p data-content>{t('editor.conflictInfo', { path: snap.editing?.path ?? '' })}</p>
  {#if snap.saveError}
    <p class="err" data-testid="conflict-error" data-content>{t('editor.saveFailed', { error: snap.saveError })}</p>
  {/if}
  <div class="btns">
    <button onclick={() => (snap.conflict = null)}>{t('cancel')}</button>
    <button onclick={() => void snap.reloadEdited()} data-act="conflict-reload">{t('editor.conflictReload')}</button>
    <button class="primary" onclick={() => void snap.save(true)} disabled={snap.saving} data-act="conflict-overwrite">{t('editor.conflictOverwrite')}</button>
  </div>
</dialog>

<style>
  dialog { border: 1px solid var(--border); border-radius: 10px; background: var(--bg); color: var(--fg); width: 560px; max-width: calc(100vw - 32px); padding: 20px; }
  dialog::backdrop { background: rgba(0, 0, 0, .4); }
  h3 { margin-top: 0; font-size: 16px; font-weight: 600; }
  p { overflow-wrap: anywhere; }
</style>
