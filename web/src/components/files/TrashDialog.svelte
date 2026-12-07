<script lang="ts">
  // The trash: deleted files and folders, the latest first, each with a button that puts it back
  // where it was (with its comments).
  import { i18n, t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import { fsMessage } from './FsDialog.svelte';

  let { open = $bindable(false) }: { open?: boolean } = $props();
  const { snap } = useApp();
  let dlg: HTMLDialogElement;
  let error = $state('');
  let busy = $state(false);

  $effect(() => {
    if (open && !dlg.open) {
      error = '';
      dlg.showModal();
      snap.loadTrash().catch((e) => (error = fsMessage(e)));
    } else if (!open && dlg.open) dlg.close();
  });

  async function restore(id: string) {
    busy = true;
    error = '';
    try {
      await snap.restore(id);
    } catch (e) {
      error = fsMessage(e);
    } finally {
      busy = false;
    }
  }

  const when = (iso: string) => new Date(iso).toLocaleString(i18n.locale);
</script>

<dialog bind:this={dlg} onclose={() => (open = false)} data-testid="trash-dialog">
  <h3>{t('fs.trash')}</h3>
  <p class="hint">{t('fs.trashTitle')}</p>
  {#if snap.trash.length}
    <ul>
      {#each snap.trash as item (item.id)}
        <li data-trash={item.path}>
          <span class="path" data-content>{item.path}{item.dir ? '/' : ''}</span>
          <span class="hint">{when(item.deleted_at)}</span>
          <button onclick={() => restore(item.id)} disabled={busy} data-act="restore">{t('fs.restore')}</button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="hint" data-testid="trash-empty">{t('fs.trashEmpty')}</p>
  {/if}
  {#if error}<p class="err" data-testid="fs-error" data-content>{error}</p>{/if}
  <div class="btns">
    <button onclick={() => (open = false)}>{t('fs.close')}</button>
  </div>
</dialog>

<style>
  dialog { border: 1px solid var(--border); border-radius: 10px; background: var(--bg); color: var(--fg); width: 600px; max-width: calc(100vw - 32px); padding: 20px; }
  dialog::backdrop { background: rgba(0, 0, 0, .4); }
  h3 { margin-top: 0; font-size: 16px; font-weight: 600; }
  ul { list-style: none; padding: 0; margin: 0 0 12px; max-height: 50vh; overflow: auto; }
  li { display: flex; gap: 12px; align-items: center; padding: 6px 0; border-bottom: 1px solid var(--divider); }
  .path { flex: 1; font-family: var(--mono); font-size: 12.5px; overflow-wrap: anywhere; }
  .btns { display: flex; justify-content: flex-end; }
</style>
