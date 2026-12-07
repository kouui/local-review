<script lang="ts">
  // The diff's files as a tree per kind, with comment counts, viewed marks and the kind filter.
  import { tick } from 'svelte';
  import { t } from '../../lib/i18n/index.svelte';
  import { kindOf, sumLines } from '../../lib/kinds';
  import { allDirs, fileTree, isDir, type DirNode, type FileNode } from '../../lib/tree';
  import type { FileDiff, Kind } from '../../lib/types';
  import { useApp } from '../../lib/state/app.svelte';
  import { revealFile } from '../../lib/state/reveal';
  import LineCounts from '../common/LineCounts.svelte';
  import TreeDir from './TreeDir.svelte';

  let { aside }: { aside: HTMLElement | undefined } = $props();
  const app = useApp();
  const { diff, review, ui, prefs } = app;

  // Collapsed folders are remembered per repo; `group` keeps them separate per kind's tree.
  let closedVersion = $state(0);
  const dirKey = (group: string, dir: string) => `dir:${group}:${dir}`;

  const counts = $derived.by(() => {
    const out = new Map<string, number>();
    for (const c of review.comments) {
      const p = c.target?.path;
      if (p && ['draft', 'open', 'replied', 'addressed'].includes(c.status)) out.set(p, (out.get(p) ?? 0) + 1);
    }
    return out;
  });
  const groups = $derived.by(() => {
    const files = diff.shownFiles;
    const kinds: (Kind | null)[] = diff.kind === 'all' && diff.split ? diff.kinds : [null];
    return kinds.map((kind) => {
      const fs = kind ? files.filter((f) => kindOf(f) === kind) : files;
      return { kind, group: kind ?? diff.kind, files: fs, tree: fileTree(fs, (f) => f.path) };
    });
  });
  const hasDirs = $derived(groups.some((g) => g.tree.kids.some((k) => isDir(k))));
  const allCount = $derived(diff.view?.files.length ?? 0);

  function closedFn(group: string) {
    return (dir: string) => {
      void closedVersion;
      return prefs.get(dirKey(group, dir), '') === '1';
    };
  }
  function toggleFn(group: string) {
    return (dir: string) => {
      const k = dirKey(group, dir);
      prefs.set(k, prefs.get(k, '') === '1' ? null : '1');
      closedVersion++;
    };
  }
  function setAll(closed: boolean) {
    for (const g of groups) for (const d of allDirs(g.tree)) prefs.set(dirKey(g.group, d), closed ? '1' : null);
    closedVersion++;
  }
  function dirInfoFn(group: string) {
    return (node: DirNode<FileDiff>, closed: boolean) => {
      let cnt = 0, viewed = true, current = false;
      const walk = (n: DirNode<FileDiff>) => {
        for (const k of n.kids) {
          if (isDir(k)) walk(k);
          else {
            cnt += counts.get(k.item.path) ?? 0;
            viewed &&= diff.isViewed(k.item);
            current ||= ui.currentFile === k.item.path;
          }
        }
      };
      walk(node);
      void group;
      return { cnt, viewed, current: closed && current };
    };
  }
  function pick(e: MouseEvent, f: FileDiff) {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    ui.closeFilesOverlay();
    void revealFile(app, f);
  }

  // Keep the current file's row in view.
  $effect(() => {
    void ui.currentFile;
    void closedVersion;
    tick().then(() => {
      const el = aside?.querySelector<HTMLElement>('.current');
      if (!aside || !el) return;
      const top = el.offsetTop - aside.offsetTop, bottom = top + el.offsetHeight;
      if (top < aside.scrollTop) aside.scrollTop = top - 8;
      else if (bottom > aside.scrollTop + aside.clientHeight) aside.scrollTop = bottom - aside.clientHeight + 8;
    });
  });
</script>

{#snippet fileRow(node: FileNode<FileDiff>, depth: number)}
  {@const f = node.item}
  {@const n = counts.get(f.path) ?? 0}
  {@const i = diff.view?.files.indexOf(f) ?? -1}
  <a href="#f{i}" class="file" class:viewed={diff.isViewed(f)} class:current={ui.currentFile === f.path}
     style:padding-left="{8 + depth * 14}px" title={f.path} onclick={(e) => pick(e, f)} data-path={f.path}>
    <span class="st {f.status}">{f.status[0].toUpperCase()}</span><span class="name" data-content>{node.name}</span>
    {#if n}<span class="cnt">{n}</span>{/if}
  </a>
{/snippet}

{#if diff.view}
  {#if hasDirs}
    <div class="tools">{t('files.title')}<span class="spacer"></span>
      <button class="link" onclick={() => setAll(true)} title={t('files.collapseAllTitle')}>{t('files.collapseAll')}</button>
      <button class="link" onclick={() => setAll(false)} title={t('files.expandAllTitle')}>{t('files.expandAll')}</button>
    </div>
  {/if}
  {#if diff.split}
    <div class="kind-filter"><div class="seg" role="group" aria-label={t('files.show')}>
      <button class:on={diff.kind === 'all'} onclick={() => { diff.setKind('all'); window.scrollTo({ top: 0 }); }} data-kind="all">{t('kind.all')} {allCount}</button>
      {#each diff.kinds as k (k)}
        <button class:on={diff.kind === k} onclick={() => { diff.setKind(k); window.scrollTo({ top: 0 }); }} data-kind={k}>
          {t(`kind.${k}`)} {diff.view.files.filter((f) => kindOf(f) === k).length}</button>
      {/each}
    </div></div>
  {/if}
  {#each groups as g (g.group)}
    {#if g.kind}
      <div class="group">{t(`kind.${g.kind}`)}<LineCounts {...sumLines(g.files)} /></div>
    {/if}
    <TreeDir node={g.tree} isClosed={closedFn(g.group)} toggle={toggleFn(g.group)} file={fileRow} dirInfo={dirInfoFn(g.group)} />
  {/each}
{/if}

<style>
  .tools { display: flex; gap: 2px; align-items: center; padding: 0 0 8px 8px; color: var(--faint); font-size: 12px; }
  .tools button { font-size: 12px; color: var(--muted); }
  .kind-filter { padding: 0 0 8px 8px; }
  .group { display: flex; gap: 6px; align-items: baseline; padding: 10px 8px 2px; font-size: 11px; font-weight: 600;
           letter-spacing: .04em; text-transform: uppercase; color: var(--muted); }
  .group :global(.adds), .group :global(.dels) { font-size: 11px; }
  .file { display: flex; gap: 8px; padding: 3px 8px; border-radius: 6px; color: var(--fg-soft); text-decoration: none;
          align-items: center; line-height: 1.5; }
  .file:hover { background: var(--panel); color: var(--fg); }
  .file.viewed { color: var(--faint); }
  .file.current { background: var(--panel); color: var(--fg); box-shadow: inset 2px 0 0 var(--accent); }
  .name { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
