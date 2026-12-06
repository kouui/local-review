<script lang="ts">
  // The plain-text editor: a textarea with line numbers beside it, as tall as its text so the
  // page scrolls it (and the numbers stay level with the lines). Ctrl/⌘+S saves, anywhere on the
  // page while it is open.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import type { Editing } from '../../lib/state/snapshot.svelte';

  let { editing }: { editing: Editing } = $props();
  const { snap } = useApp();
  let area = $state<HTMLTextAreaElement>();

  const count = $derived(editing.text.split('\n').length);
  const numbers = $derived(Array.from({ length: count }, (_, i) => i + 1).join('\n'));

  function onKeydown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 's') {
      e.preventDefault();
      void snap.save();
    }
  }

  $effect(() => {
    area?.focus({ preventScroll: true });
  });
</script>

<svelte:window onkeydown={onKeydown} />

<div class="editor" data-testid="editor">
  <pre class="gutter" aria-hidden="true">{numbers}</pre>
  <textarea bind:this={area} bind:value={() => editing.text, (v) => snap.setText(v)} rows={count} wrap="off" spellcheck="false" autocomplete="off"
            aria-label={t('editor.label', { path: editing.path })} data-testid="editor-text"></textarea>
</div>

<style>
  .editor { display: flex; align-items: stretch; font: 13px/22px var(--mono); }
  .gutter { margin: 0; padding: 8px 10px 8px 0; width: 56px; flex-shrink: 0; text-align: right; color: var(--faint); font-size: 12px;
            line-height: 22px; user-select: none; background: var(--panel); border-right: 1px solid var(--divider); overflow: hidden; }
  textarea { flex: 1; min-width: 0; min-height: 0; margin: 0; padding: 8px 16px 24px; border: none; border-radius: 0; resize: none;
             font: inherit; line-height: 22px; white-space: pre; overflow-x: auto; overflow-y: hidden; tab-size: 4; background: var(--bg); }
  textarea:focus { outline: none; }
</style>
