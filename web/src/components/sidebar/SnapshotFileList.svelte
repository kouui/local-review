<script lang="ts">
  // The snapshot's files as a tree, with a filter.
  import { t } from '../../lib/i18n/index.svelte';
  import { allDirs, dirsOf, fileTree, type FileNode } from '../../lib/tree';
  import { useApp } from '../../lib/state/app.svelte';
  import TreeDir from './TreeDir.svelte';

  let { aside }: { aside: HTMLElement | undefined } = $props();
  const { snap, prefs } = useApp();
  let filter = $state('');
  let closedVersion = $state(0);

  const files = $derived.by(() => {
    const all = snap.tree?.files ?? [];
    const q = filter.trim().toLowerCase();
    return q ? all.filter((p) => p.toLowerCase().includes(q)) : all;
  });
  const tree = $derived(fileTree(files, (p) => p));
  // Big trees start with their folders closed (except the way to the open file); a filter opens all.
  const defaultClosed = $derived(files.length > 400 && !filter.trim());
  const openPath = $derived(new Set(snap.selected ? dirsOf(tree, snap.selected) : []));

  function isClosed(dir: string) {
    void closedVersion;
    if (filter.trim()) return false;
    const v = prefs.get(`dir:snap:${dir}`, '');
    return v ? v === '1' : defaultClosed && !openPath.has(dir);
  }
  function toggle(dir: string) {
    prefs.set(`dir:snap:${dir}`, isClosed(dir) ? '0' : '1');
    closedVersion++;
  }
  function setAll(closed: boolean) {
    for (const d of allDirs(tree)) prefs.set(`dir:snap:${d}`, closed ? '1' : '0');
    closedVersion++;
  }

  $effect(() => {
    void snap.selected;
    queueMicrotask(() => aside?.querySelector('.file.current')?.scrollIntoView({ block: 'nearest' }));
  });
</script>

{#snippet fileRow(node: FileNode<string>, depth: number)}
  <a href="#{encodeURIComponent(node.path)}" class="file" class:current={snap.selected === node.path} style:padding-left="{8 + depth * 14}px"
     title={node.path} data-path={node.path} onclick={(e) => { e.preventDefault(); void snap.open(node.path); }}>
    <span class="name" data-content>{node.name}</span>
  </a>
{/snippet}

<div class="tools">
  <input type="search" bind:value={filter} placeholder={t('snapshot.filter')} aria-label={t('snapshot.filter')} data-testid="snap-filter" />
</div>
<div class="tools sub">
  {#if snap.tree}<span>{t('nFiles', { n: snap.tree.files.length })}</span>{/if}
  <span class="spacer"></span>
  <button class="link" onclick={() => setAll(true)} title={t('files.collapseAllTitle')}>{t('files.collapseAll')}</button>
  <button class="link" onclick={() => setAll(false)} title={t('files.expandAllTitle')}>{t('files.expandAll')}</button>
</div>
{#if snap.loadingTree && !snap.tree}
  <div class="hint pad">{t('loading')}</div>
{:else if snap.treeError}
  <div class="err pad" data-content>{snap.treeError}</div>
{:else if snap.tree && !files.length}
  <div class="hint pad">{filter ? t('snapshot.noMatch') : t('snapshot.empty')}</div>
{:else}
  <TreeDir node={tree} {isClosed} {toggle} file={fileRow} />
{/if}

<style>
  .tools { display: flex; gap: 4px; align-items: center; padding: 0 0 6px 8px; color: var(--faint); font-size: 12px; }
  .tools input { width: 100%; }
  .tools button { font-size: 12px; color: var(--muted); }
  .pad { padding: 8px; }
  .file { display: flex; gap: 8px; padding: 2px 8px; border-radius: 6px; color: var(--fg-soft); text-decoration: none;
          align-items: center; line-height: 1.5; }
  .file:hover { background: var(--panel); color: var(--fg); }
  .file.current { background: var(--panel); color: var(--fg); box-shadow: inset 2px 0 0 var(--accent); }
  .name { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
