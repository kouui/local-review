<script module lang="ts">
  import { t } from '../../lib/i18n/index.svelte';
  import { fsErrorKind } from '../../lib/state/snapshot.svelte';

  /** What a file operation's dialog asks: a path (value is given) or only a yes, and what then. */
  export interface DialogSpec {
    title: string;
    message?: string;
    /** The path to edit; without it the dialog only confirms. */
    value?: string;
    /** The part of value to select at first (a file's name without its extension). */
    select?: [number, number];
    ok: string;
    danger?: boolean;
    run: (value: string) => Promise<void>;
    /** Runs once the dialog has closed (and given focus back), after run succeeded. */
    after?: () => void;
  }

  /** Why a file operation failed, in the interface's language when the status says. */
  export function fsMessage(e: unknown): string {
    const kind = fsErrorKind(e);
    return kind ? t(`fs.${kind}` as const) : (e as Error).message;
  }
</script>

<script lang="ts">
  // A modal for one file operation: asks for a path (new file, new folder, rename) or for a yes
  // (delete), runs the operation, and stays open with the reason when it fails.
  let { spec = $bindable(null) }: { spec: DialogSpec | null } = $props();
  let dlg: HTMLDialogElement;
  let input = $state<HTMLInputElement>();
  let okBtn = $state<HTMLButtonElement>();
  let value = $state('');
  let error = $state('');
  let busy = $state(false);

  $effect(() => {
    const s = spec;
    if (s && !dlg.open) {
      value = s.value ?? '';
      error = '';
      dlg.showModal();
      queueMicrotask(() => {
        if (input) {
          input.focus();
          if (s.select) input.setSelectionRange(...s.select);
          else input.select();
        } else okBtn?.focus();
      });
    } else if (!s && dlg.open) dlg.close();
  });

  async function ok(e: SubmitEvent) {
    e.preventDefault();
    const s = spec;
    if (!s || busy) return;
    busy = true;
    error = '';
    try {
      await s.run(value.trim());
      if (spec === s) {
        spec = null;
        dlg.close();
        s.after?.();
      }
    } catch (err) {
      error = fsMessage(err);
    } finally {
      busy = false;
    }
  }
</script>

<!-- A close event can come after the dialog was opened again for another operation: only a
     dialog still closed drops its operation. -->
<dialog bind:this={dlg} onclose={() => { if (!dlg.open) spec = null; }} data-testid="fs-dialog">
  {#if spec}
    <form onsubmit={ok}>
      <h3>{spec.title}</h3>
      {#if spec.message}<p data-content>{spec.message}</p>{/if}
      {#if spec.value !== undefined}
        <input type="text" bind:this={input} bind:value aria-label={spec.title} spellcheck="false" autocomplete="off" />
        <p class="hint">{t('fs.pathHint')}</p>
      {/if}
      {#if error}<p class="err" data-testid="fs-error" data-content>{error}</p>{/if}
      <div class="btns">
        <button type="button" onclick={() => (spec = null)}>{t('cancel')}</button>
        <button type="submit" class="primary" class:danger={spec.danger} bind:this={okBtn}
                disabled={busy || (spec.value !== undefined && !value.trim())}>{spec.ok}</button>
      </div>
    </form>
  {/if}
</dialog>

<style>
  dialog { border: 1px solid var(--border); border-radius: 10px; background: var(--bg); color: var(--fg); width: 520px; max-width: calc(100vw - 32px); padding: 20px; }
  dialog::backdrop { background: rgba(0, 0, 0, .4); }
  h3 { margin-top: 0; font-size: 16px; font-weight: 600; overflow-wrap: anywhere; }
  p { overflow-wrap: anywhere; }
  input { width: 100%; font-family: var(--mono); }
  .btns { display: flex; gap: 8px; justify-content: flex-end; }
  button.danger { background: var(--danger); }
</style>
