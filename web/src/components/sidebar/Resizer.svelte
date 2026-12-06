<script lang="ts">
  // Drag to resize the file tree; double-click to reset. The width is global, so it carries over
  // between repos.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';

  const { ui } = useApp();
  let el: HTMLDivElement;

  function down(e: PointerEvent) {
    e.preventDefault();
    el.setPointerCapture(e.pointerId);
    document.body.classList.add('resizing');
    const left = (el.previousElementSibling as HTMLElement).getBoundingClientRect().left;
    const move = (ev: PointerEvent) => ui.setFilesWidth(ev.clientX - left);
    const up = (ev: PointerEvent) => {
      el.removeEventListener('pointermove', move);
      el.removeEventListener('pointerup', up);
      document.body.classList.remove('resizing');
      ui.setFilesWidth(ev.clientX - left, true);
    };
    el.addEventListener('pointermove', move);
    el.addEventListener('pointerup', up);
  }
</script>

<div class="resizer" bind:this={el} onpointerdown={down} ondblclick={() => ui.setFilesWidth(null)} title={t('files.resize')}
     role="separator" aria-orientation="vertical"></div>

<style>
  .resizer { position: sticky; top: var(--header-h); flex-shrink: 0; width: 7px; margin: 0 -3px; height: calc(100vh - var(--header-h));
             cursor: col-resize; z-index: 1; }
  .resizer::after { content: ''; position: absolute; left: 3px; top: 0; bottom: 0; width: 1px; background: transparent; }
  .resizer:hover::after, :global(body.resizing) .resizer::after { background: var(--accent); }
  :global(body.resizing) { cursor: col-resize; user-select: none; }
</style>
