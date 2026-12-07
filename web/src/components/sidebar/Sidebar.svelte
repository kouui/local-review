<script lang="ts">
  // The file tree, beside the diff; or, in a narrow window (overlay), over the content. Over it, it
  // takes the focus when it opens and closes when a file is picked (the lists close it), with a
  // click or the focus going beside it, or with Escape, which gives the focus back to ☰.
  import { onMount } from 'svelte';
  import { focusToggle } from '../../lib/actions';
  import { useApp } from '../../lib/state/app.svelte';
  import WorktreeSwitcher from './WorktreeSwitcher.svelte';
  import DiffFileList from './DiffFileList.svelte';
  import SnapshotFileList from './SnapshotFileList.svelte';

  let { overlay = false }: { overlay?: boolean } = $props();
  const { ui } = useApp();
  let aside = $state<HTMLElement>();

  onMount(() => {
    if (overlay) aside?.focus();
  });

  /** Outside the tree, and not ☰ (which toggles it itself). */
  function beside(target: EventTarget | null): boolean {
    const el = target as Element | null;
    return !!el && el instanceof Node && !aside?.contains(el) && !el.closest?.('header .files-toggle');
  }

  function onPointerdown(e: PointerEvent) {
    if (overlay && beside(e.target)) ui.closeFilesOverlay();
  }

  function onFocusout(e: FocusEvent) {
    // Not when the window loses the focus (no related target), or when it goes into a dialog
    // opened from the tree (those are in the tree).
    if (overlay && e.relatedTarget && beside(e.relatedTarget)) ui.closeFilesOverlay();
  }

  function onKeydown(e: KeyboardEvent) {
    if (!overlay || e.key !== 'Escape' || e.defaultPrevented || e.isComposing) return;
    const target = e.target as HTMLElement;
    // Escape closes what is open in the tree first: a dialog, the menu, a filter's text.
    if (target.closest('dialog') || aside?.querySelector('[role=menu]')) return;
    if (target instanceof HTMLInputElement && target.type === 'search' && target.value) return;
    ui.closeFilesOverlay();
    focusToggle('files');
  }
</script>

<svelte:document onpointerdown={onPointerdown} />

<!-- Focusable over the content only, to take the focus as it opens (tabindex -1: not in the tab order). -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex -->
<aside bind:this={aside} class:overlay tabindex={overlay ? -1 : undefined} onkeydown={onKeydown} onfocusout={onFocusout} data-testid="files">
  <WorktreeSwitcher />
  {#if ui.display === 'diff'}
    <DiffFileList {aside} />
  {:else}
    <SnapshotFileList {aside} />
  {/if}
</aside>

<style>
  aside { --w: min(var(--files-w, 300px), 60vw); position: sticky; top: var(--header-h); width: var(--w); flex-shrink: 0;
          max-height: calc(100vh - var(--header-h)); overflow: auto; padding: 12px 8px 16px 12px; font-size: 13px; }
  /* Over the content: it takes no room (the negative margin), and is above the diff and the chat. */
  aside.overlay { height: calc(100vh - var(--header-h)); margin-right: calc(-1 * var(--w)); z-index: 8; background: var(--bg);
                  border-right: 1px solid var(--border); box-shadow: 8px 0 24px var(--shade); }
  aside.overlay:focus { outline: none; }
</style>
