<script lang="ts">
  import { useApp } from '../../lib/state/app.svelte';
  import WorktreeSwitcher from './WorktreeSwitcher.svelte';
  import DiffFileList from './DiffFileList.svelte';
  import SnapshotFileList from './SnapshotFileList.svelte';

  const { ui } = useApp();
  let aside = $state<HTMLElement>();
</script>

<aside bind:this={aside} data-testid="files">
  <WorktreeSwitcher />
  {#if ui.display === 'diff'}
    <DiffFileList {aside} />
  {:else}
    <SnapshotFileList {aside} />
  {/if}
</aside>

<style>
  aside { position: sticky; top: var(--header-h); width: var(--files-w, 300px); flex-shrink: 0; max-height: calc(100vh - var(--header-h));
          overflow: auto; padding: 12px 8px 16px 12px; font-size: 13px; }
</style>
