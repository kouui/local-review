<script lang="ts">
  // The snapshot's files as a tree, with a filter. In the working tree it also takes file
  // operations: a context menu (new file or folder, rename, copy, paste, delete), their keys on
  // the item with focus (F2, Ctrl/⌘+C and V, Del), dragging an item onto a folder to move it, and
  // the trash. Its menu also downloads a file, or a folder (or the whole tree) as a zip, which is
  // all it offers at a history revision, read-only. "Ignored files" lists the files git ignores
  // too, muted, and the folders it ignores as a whole closed: such a folder is read when it is
  // opened (see SnapshotStore.toggleDir), and is never opened by "expand all".
  import { t } from '../../lib/i18n/index.svelte';
  import { allDirs, dirsOf, fileTree, type DirNode, type FileNode } from '../../lib/tree';
  import { useApp } from '../../lib/state/app.svelte';
  import { parentOf } from '../../lib/state/snapshot.svelte';
  import TreeDir from './TreeDir.svelte';
  import FsDialog, { fsMessage, type DialogSpec } from '../files/FsDialog.svelte';
  import TrashDialog from '../files/TrashDialog.svelte';

  let { aside }: { aside: HTMLElement | undefined } = $props();
  const { snap, prefs, ui } = useApp();
  let filter = $state('');
  let closedVersion = $state(0);

  /** A file or folder of the tree. */
  type Item = { path: string; dir: boolean };
  /** The item file operations act on: the one last clicked or focused. */
  let sel = $state<Item | null>(null);
  /** The context menu, for an item or (null) for the tree's top. */
  let menu = $state<{ x: number; y: number; item: Item | null } | null>(null);
  let dialog = $state<DialogSpec | null>(null);
  let trashOpen = $state(false);
  let opError = $state('');
  const DRAG_TYPE = 'application/x-local-review-path';

  const files = $derived.by(() => {
    const all = snap.allFiles;
    const q = filter.trim().toLowerCase();
    return q ? all.filter((p) => p.toLowerCase().includes(q)) : all;
  });
  const tree = $derived(fileTree(files, (p) => p, filter.trim() ? [] : snap.allDirs, snap.ig));
  // Big trees start with their folders closed (except the way to the open file); a filter opens all.
  const defaultClosed = $derived(files.length > 400 && !filter.trim());
  const openPath = $derived(new Set(snap.selected ? dirsOf(tree, snap.selected) : []));

  function isClosed(dir: string) {
    void closedVersion;
    if (snap.lazy(dir)) return !snap.openDirs.has(dir);
    if (filter.trim()) return false;
    const v = prefs.get(`dir:snap:${dir}`, '');
    return v ? v === '1' : defaultClosed && !openPath.has(dir);
  }
  function toggle(dir: string) {
    if (snap.lazy(dir)) return snap.toggleDir(dir);
    prefs.set(`dir:snap:${dir}`, isClosed(dir) ? '0' : '1');
    closedVersion++;
  }
  function setAll(closed: boolean) {
    for (const d of allDirs(tree)) if (!snap.lazy(d)) prefs.set(`dir:snap:${d}`, closed ? '1' : '0');
    if (closed) snap.closeDirs();
    closedVersion++;
  }
  /** Opens a folder (and the ones it is in), so what was just put there shows. */
  function reveal(path: string) {
    for (let d = parentOf(path); d; d = parentOf(d)) {
      if (!snap.lazy(d)) prefs.set(`dir:snap:${d}`, '0');
      else if (!snap.openDirs.has(d)) snap.toggleDir(d);
    }
    closedVersion++;
  }
  const mutedDir = (dir: string) => (snap.isIgnored(dir) ? t('snapshot.ignored') : null);

  $effect(() => {
    void snap.selected;
    queueMicrotask(() => aside?.querySelector('.file.current')?.scrollIntoView({ block: 'nearest' }));
  });

  /** The tree item an element is in, if any. */
  function itemOf(el: EventTarget | null): Item | null {
    const e = (el as HTMLElement | null)?.closest?.<HTMLElement>('[data-path], [data-dir]');
    if (!e) return null;
    return e.dataset.path !== undefined ? { path: e.dataset.path, dir: false } : { path: e.dataset.dir!, dir: true };
  }
  /** The folder something goes in when it is made or put at an item ("" for the top). */
  const folderAt = (item: Item | null) => (!item ? '' : item.dir ? item.path : parentOf(item.path));
  const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name);

  async function run(fn: () => Promise<unknown>) {
    opError = '';
    try {
      await fn();
    } catch (e) {
      opError = fsMessage(e);
    }
  }

  function newFile(item: Item | null) {
    const dir = folderAt(item);
    const value = dir ? `${dir}/` : '';
    dialog = {
      title: t('fs.newFileTitle'), value, select: [value.length, value.length], ok: t('fs.create'),
      run: async (path) => {
        await snap.createFile(path);
        reveal(path);
      },
      // Not over another file's unsaved edits without asking: kept, the new file is only shown.
      after: () => snap.editShown((p) => confirm(t('editor.discard', { path: p }))),
    };
  }
  function newFolder(item: Item | null) {
    const dir = folderAt(item);
    const value = dir ? `${dir}/` : '';
    dialog = {
      title: t('fs.newFolderTitle'), value, select: [value.length, value.length], ok: t('fs.create'),
      run: async (path) => {
        await snap.mkdir(path);
        reveal(`${path}/x`);
      },
    };
  }
  function rename(item: Item) {
    const name = item.path.slice(item.path.lastIndexOf('/') + 1);
    const dot = item.dir ? -1 : name.lastIndexOf('.');
    const start = item.path.length - name.length;
    dialog = {
      title: t('fs.renameTitle', { path: item.path }), value: item.path, ok: t('fs.ok'),
      select: [start, dot > 0 ? start + dot : item.path.length],
      run: async (to) => {
        if (to === item.path) return;
        await snap.rename(item.path, to);
        reveal(to);
      },
    };
  }
  function remove(item: Item) {
    const unsaved = snap.dirty && !!snap.editing && (snap.editing.path === item.path || snap.editing.path.startsWith(`${item.path}/`));
    dialog = {
      title: t('fs.deleteTitle'), ok: t('fs.deleteOk'), danger: true,
      message: t('fs.deleteConfirm', { path: item.path }) + (unsaved ? ` ${t('fs.deleteUnsaved')}` : ''),
      run: () => snap.remove(item.path),
    };
  }
  function copy(item: Item) {
    snap.clipboard = item.path;
  }
  function paste(item: Item | null) {
    void run(async () => {
      const path = await snap.paste(folderAt(item));
      if (path) reveal(path);
    });
  }
  /** Moves an item into a folder ("" for the top), keeping its name. */
  function moveInto(from: string, dir: string) {
    const to = join(dir, from.slice(from.lastIndexOf('/') + 1));
    if (to === from || dir === from || dir.startsWith(`${from}/`)) return;
    void run(async () => {
      await snap.rename(from, to);
      reveal(to);
    });
  }

  /** Downloads a file, or a folder as a zip (the top of the tree for null). */
  function download(item: Item | null) {
    const a = document.createElement('a');
    a.href = snap.downloadUrl(item?.path ?? '');
    a.download = '';
    document.body.append(a);
    a.click();
    a.remove();
  }

  function onContextMenu(e: MouseEvent) {
    e.preventDefault();
    const item = itemOf(e.target);
    if (item) sel = item;
    menu = { x: e.clientX, y: e.clientY, item };
  }
  function onKeydown(e: KeyboardEvent) {
    if (!snap.writable || (e.target as HTMLElement).tagName === 'INPUT') return;
    const item = itemOf(e.target) ?? sel;
    const mod = e.ctrlKey || e.metaKey;
    const key = e.key.toLowerCase();
    let act: (() => void) | null = null;
    if (e.key === 'F2' && item) act = () => rename(item);
    else if ((e.key === 'Delete' || (e.key === 'Backspace' && e.metaKey)) && item) act = () => remove(item);
    else if (mod && key === 'c' && item && !getSelection()?.toString()) act = () => copy(item);
    else if (mod && key === 'v' && snap.clipboard) act = () => paste(item);
    if (act) {
      e.preventDefault();
      act();
    }
  }
  function onSelect(e: Event) {
    const item = itemOf(e.target);
    if (item) sel = item;
  }

  // Dragging: an item onto a folder (or a file, meaning its folder, or the empty space below the
  // tree, meaning the top) moves it there.
  let dropEl: HTMLElement | null = null;
  function setDrop(el: HTMLElement | null) {
    dropEl?.classList.remove('drop');
    dropEl = el;
    el?.classList.add('drop');
  }
  function dropTarget(e: DragEvent): { dir: string; el: HTMLElement | null } {
    const item = itemOf(e.target);
    const dir = folderAt(item);
    const wrap = e.currentTarget as HTMLElement;
    return { dir, el: dir ? wrap.querySelector<HTMLElement>(`[data-dir="${CSS.escape(dir)}"]`) : wrap };
  }
  function onDragStart(e: DragEvent) {
    const item = itemOf(e.target);
    if (!snap.writable || !item || !e.dataTransfer) return;
    e.dataTransfer.setData(DRAG_TYPE, item.path);
    e.dataTransfer.effectAllowed = 'move';
  }
  function onDragOver(e: DragEvent) {
    if (!snap.writable || !e.dataTransfer?.types.includes(DRAG_TYPE)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    setDrop(dropTarget(e).el);
  }
  function onDrop(e: DragEvent) {
    const from = e.dataTransfer?.getData(DRAG_TYPE);
    setDrop(null);
    if (!snap.writable || !from) return;
    e.preventDefault();
    moveInto(from, dropTarget(e).dir);
  }

  /** Runs a menu entry on the menu's item (read before the menu closes). */
  function menuAct(fn: (item: Item | null) => void) {
    const item = menu?.item ?? null;
    menu = null;
    fn(item);
  }
  function closeMenu(e: Event) {
    if (menu && !(e.target as HTMLElement).closest?.('.menu')) menu = null;
  }
</script>

<svelte:window onmousedown={closeMenu} onkeydown={(e) => { if (e.key === 'Escape') menu = null; }} onblur={() => (menu = null)} />

{#snippet fileRow(node: FileNode<string>, depth: number)}
  {@const ignored = snap.isIgnored(node.path)}
  <a href="#{encodeURIComponent(node.path)}" class="file" class:current={snap.selected === node.path} class:ignored style:padding-left="{8 + depth * 14}px"
     title={ignored ? `${node.path} (${t('snapshot.ignored')})` : node.path} data-path={node.path} data-ignored={ignored ? '' : undefined}
     draggable={snap.writable ? 'true' : undefined}
     onclick={(e) => { e.preventDefault(); ui.closeFilesOverlay(); void snap.open(node.path); }}>
    <span class="name" data-content>{node.name}</span>
    {#if snap.writable && snap.dirty && snap.editing?.path === node.path}<span class="dirty" title={t('editor.unsaved')}>●</span>{/if}
  </a>
{/snippet}

{#snippet dirNote(node: DirNode<string>, depth: number)}
  {#if snap.lazy(node.dir) && snap.openDirs.has(node.dir)}
    {@const got = snap.dirs.get(node.dir)}
    {#if !got}
      <div class="hint dirnote" style:padding-left="{8 + depth * 14}px">{t('loading')}</div>
    {:else if 'error' in got}
      <div class="err dirnote" style:padding-left="{8 + depth * 14}px" data-content>{got.error}</div>
    {:else if got.truncated}
      <div class="hint dirnote" style:padding-left="{8 + depth * 14}px" data-testid="dir-truncated">{t('snapshot.dirTruncated', { n: got.max })}</div>
    {/if}
  {/if}
{/snippet}

<div class="tools">
  <input type="search" bind:value={filter} placeholder={t('snapshot.filter')} aria-label={t('snapshot.filter')} data-testid="snap-filter" />
</div>
<div class="tools sub">
  {#if snap.tree}<span>{t('nFiles', { n: snap.tree.files.length })}</span>{/if}
  <span class="spacer"></span>
  {#if snap.writable}
    <button class="link" onclick={() => (trashOpen = true)} title={t('fs.trashTitle')} data-act="trash">{t('fs.trash')}</button>
  {/if}
  <button class="link" onclick={() => setAll(true)} title={t('files.collapseAllTitle')}>{t('files.collapseAll')}</button>
  <button class="link" onclick={() => setAll(false)} title={t('files.expandAllTitle')}>{t('files.expandAll')}</button>
</div>
{#if snap.writable}
  <div class="tools sub">
    <label class="ign" title={t('snapshot.showIgnoredTitle')}>
      <input type="checkbox" checked={snap.showIgnored} onchange={(e) => snap.setShowIgnored(e.currentTarget.checked)}
             data-testid="show-ignored" />{t('snapshot.showIgnored')}</label>
  </div>
{/if}
{#if snap.treeChanged}
  <div class="changed" role="status" data-testid="tree-changed">
    <span>{t('fs.treeChanged')}</span>
    <button class="link" onclick={() => void snap.load()}>{t('fs.refresh')}</button>
  </div>
{/if}
{#if opError}
  <div class="err pad" role="alert" data-testid="fs-error" data-content>{opError}</div>
{/if}
{#if snap.loadingTree && !snap.tree}
  <div class="hint pad">{t('loading')}</div>
{:else if snap.treeError}
  <div class="err pad" data-content>{snap.treeError}</div>
{:else}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="tree" data-testid="snap-tree" oncontextmenu={onContextMenu} onkeydown={onKeydown} onclick={onSelect} onfocusin={onSelect}
       ondragstart={onDragStart} ondragover={onDragOver} ondragleave={(e) => { if (e.currentTarget === e.target) setDrop(null); }}
       ondrop={onDrop} ondragend={() => setDrop(null)}>
    {#if snap.tree && !files.length && !tree.kids.length}
      <div class="hint pad">{filter ? t('snapshot.noMatch') : t('snapshot.empty')}</div>
    {:else}
      <TreeDir node={tree} {isClosed} {toggle} file={fileRow} draggable={snap.writable} muted={mutedDir} after={dirNote} />
    {/if}
  </div>
{/if}

{#if menu}
  {@const item = menu.item}
  <div class="menu" role="menu" aria-label={t('fs.menu')} data-testid="fs-menu" style:left="{menu.x}px" style:top="{menu.y}px">
    {#if snap.writable}
      <button role="menuitem" data-act="new-file" onclick={() => menuAct(newFile)}>{t('fs.newFile')}</button>
      <button role="menuitem" data-act="new-folder" onclick={() => menuAct(newFolder)}>{t('fs.newFolder')}</button>
      {#if item}
        <hr />
        <button role="menuitem" data-act="rename" onclick={() => menuAct((i) => i && rename(i))}>{t('fs.rename')}<kbd>F2</kbd></button>
        <button role="menuitem" data-act="copy" onclick={() => menuAct((i) => i && copy(i))}>{t('fs.copy')}<kbd>Ctrl/⌘+C</kbd></button>
      {/if}
      <button role="menuitem" data-act="paste" disabled={!snap.clipboard} onclick={() => menuAct(paste)}>{t('fs.paste')}<kbd>Ctrl/⌘+V</kbd></button>
      <hr />
    {/if}
    <button role="menuitem" data-act="download" onclick={() => menuAct(download)}
      >{!item ? t('fs.downloadAll') : item.dir ? t('fs.downloadZip') : t('fs.download')}</button>
    {#if snap.writable && item}
      <hr />
      <button role="menuitem" class="danger" data-act="delete" onclick={() => menuAct((i) => i && remove(i))}>{t('fs.delete')}<kbd>Del</kbd></button>
    {/if}
  </div>
{/if}

<FsDialog bind:spec={dialog} />
<TrashDialog bind:open={trashOpen} />

<style>
  .tools { display: flex; gap: 4px; align-items: center; padding: 0 0 6px 8px; color: var(--faint); font-size: 12px; }
  .tools input { width: 100%; }
  .tools button { font-size: 12px; color: var(--muted); }
  .pad { padding: 8px; }
  .tree { min-height: 48px; padding-bottom: 24px; border-radius: 6px; }
  .tree:global(.drop), .tree :global(.drop) { outline: 2px dashed var(--accent); outline-offset: -2px; }
  .changed { display: flex; gap: 6px; align-items: center; margin: 0 0 6px 8px; padding: 4px 8px; border-radius: 6px;
             background: var(--warn-bg); font-size: 12px; }
  .file { display: flex; gap: 8px; padding: 2px 8px; border-radius: 6px; color: var(--fg-soft); text-decoration: none;
          align-items: center; line-height: 1.5; }
  .file:hover { background: var(--panel); color: var(--fg); }
  .file.current { background: var(--panel); color: var(--fg); box-shadow: inset 2px 0 0 var(--accent); }
  .name { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file.ignored { color: var(--faint); }
  .file.ignored .name { font-style: italic; }
  .file.ignored.current { color: var(--muted); }
  .dirnote { padding: 2px 8px; font-size: 12px; }
  .ign { display: flex; gap: 5px; align-items: center; color: var(--muted); cursor: pointer; }
  .ign input { width: auto; margin: 0; }
  .dirty { color: var(--warn); font-size: 10px; }
  .menu { position: fixed; z-index: 50; min-width: 220px; padding: 4px; background: var(--bg); border: 1px solid var(--border);
          border-radius: 8px; box-shadow: 0 8px 24px rgba(0, 0, 0, .15); display: flex; flex-direction: column; }
  .menu button { display: flex; justify-content: space-between; gap: 16px; border: none; background: none; text-align: left;
                 padding: 4px 10px; border-radius: 5px; font-weight: 400; }
  .menu button:hover:not(:disabled) { background: var(--panel); }
  .menu button.danger { color: var(--danger); }
  .menu kbd { color: var(--faint); font: 11px var(--mono); }
  .menu hr { border: none; border-top: 1px solid var(--divider); margin: 4px 0; width: 100%; }
</style>
