<script lang="ts" generics="T">
  // One level of a file tree: folders (collapsible, with roll-ups) and files (drawn by the caller).
  import type { Snippet } from 'svelte';
  import { isDir, type DirInfo, type DirNode, type FileNode } from '../../lib/tree';
  import TreeDir from './TreeDir.svelte';

  let { node, depth = 0, isClosed, toggle, file, dirInfo, draggable = false, muted, after }: {
    node: DirNode<T>;
    depth?: number;
    isClosed: (dir: string) => boolean;
    toggle: (dir: string) => void;
    file: Snippet<[FileNode<T>, number]>;
    dirInfo?: (dir: DirNode<T>, closed: boolean) => DirInfo;
    /** Folders can be dragged (to move them). */
    draggable?: boolean;
    /** A folder drawn muted (git ignores it), with this title. */
    muted?: (dir: string) => string | null;
    /** Drawn under an open folder's contents (a note about them). */
    after?: Snippet<[DirNode<T>, number]>;
  } = $props();
</script>

{#each node.kids as k (isDir(k) ? `d:${k.dir}` : `f:${k.path}`)}
  {#if isDir(k)}
    {@const closed = isClosed(k.dir)}
    {@const info = dirInfo?.(k, closed)}
    {@const mute = muted?.(k.dir) ?? null}
    <div class="dir" class:closed class:viewed={info?.viewed} class:current={info?.current} class:muted={!!mute} style:padding-left="{8 + depth * 14}px"
         title={mute ? `${k.dir} (${mute})` : k.dir} role="button" tabindex="0" aria-expanded={!closed} data-dir={k.dir} draggable={draggable ? 'true' : undefined}
         onclick={() => toggle(k.dir)} onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); toggle(k.dir); } }}>
      <span class="caret">▾</span><span class="name" data-content>&lrm;{k.name}&lrm;</span>
      {#if closed && info?.cnt}<span class="cnt">{info.cnt}</span>{/if}
    </div>
    {#if !closed}
      <div class="kids"><TreeDir node={k} depth={depth + 1} {isClosed} {toggle} {file} {dirInfo} {draggable} {muted} {after} />{@render after?.(k, depth + 1)}</div>
    {/if}
  {:else}
    {@render file(k, depth)}
  {/if}
{/each}

<style>
  .dir { display: flex; gap: 6px; align-items: center; padding: 3px 8px; border-radius: 6px; cursor: pointer;
         color: var(--muted); line-height: 1.5; user-select: none; }
  .dir:hover { background: var(--panel); color: var(--fg); }
  .caret { width: 12px; font-size: 13px; line-height: 1; color: var(--muted); transition: transform .1s; flex-shrink: 0; }
  .dir.closed .caret { transform: rotate(-90deg); }
  /* A merged folder is truncated from the start, keeping the deepest (most telling) folder visible. */
  .name { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; direction: rtl; text-align: left; }
  .dir.viewed, .dir.muted { color: var(--faint); }
  .dir.muted .name { font-style: italic; }
  .dir.current { background: var(--panel); color: var(--fg); box-shadow: inset 2px 0 0 var(--accent); }
</style>
