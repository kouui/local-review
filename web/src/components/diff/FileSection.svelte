<script lang="ts">
  // One file of the diff: its header (collapse, whitespace, file comment, viewed) and its lines.
  import { has, t, type Key } from '../../lib/i18n/index.svelte';
  import { kindOf } from '../../lib/kinds';
  import type { FilePlacement } from '../../lib/placement';
  import { useApp } from '../../lib/state/app.svelte';
  import { openFileForm } from '../../lib/state/comments';
  import { LARGE } from '../../lib/state/diff.svelte';
  import type { FileDiff } from '../../lib/types';
  import Thread from '../comments/Thread.svelte';
  import PathText from '../common/PathText.svelte';
  import CommentForm from '../comments/CommentForm.svelte';
  import DiffTable from './DiffTable.svelte';

  let { f, i, placed }: { f: FileDiff; i: number; placed: FilePlacement | undefined } = $props();
  const app = useApp();
  const { diff, ui } = app;

  const u = $derived(diff.fileUi[f.path] ?? { collapsed: false, loaded: false, busy: false });
  const kind = $derived(kindOf(f));
  const large = $derived(f.additions + f.deletions > LARGE);
  const fileForms = $derived(ui.formsFor(f.path, diff.viewKey).filter((x) => x.slot === 'file'));
</script>

<section class="file" class:collapsed={u.collapsed} id="f{i}" data-path={f.path} data-testid="file">
  <div class="fhead">
    <button class="toggle" onclick={() => (diff.ui(f).collapsed = !u.collapsed)} title={u.collapsed ? t('file.expand') : t('file.collapse')}
            aria-expanded={!u.collapsed}>{u.collapsed ? '▸' : '▾'}</button>
    <span class="st {f.status}" title={has(`fileStatus.${f.status}`) ? t(`fileStatus.${f.status}` as Key) : f.status}>{f.status[0].toUpperCase()}</span>
    {#if kind !== 'code'}<span class="tag" title={t('file.kindTitle')}>{t(`kindTag.${kind}`)}</span>{/if}
    <span class="path" data-content>{#if f.status === 'renamed'}<PathText path={f.old_path ?? ''} /> → <PathText path={f.new_path ?? ''} />{:else}<PathText path={f.path} />{/if}</span>
    <span class="adds">+{f.additions}</span><span class="dels">−{f.deletions}</span>
    <button class="link" onclick={() => diff.toggleWs(f)} disabled={u.busy} title={t('file.wsTitle')} data-act="toggle-ws">
      {u.busy ? t('loading') : diff.ignoresWs(f) ? t('file.showWs') : t('file.hideWs')}</button>
    {#if f.new_path && !f.secret}
      <button class="link" onclick={() => openFileForm(app, f)} data-act="file-comment">{t('file.comment')}</button>
    {/if}
    <label class="hint viewed"><input type="checkbox" checked={diff.isViewed(f)} onchange={(e) => diff.setViewed(f, e.currentTarget.checked)}
                                      data-act="viewed" /> {t('file.viewed')}</label>
  </div>
  {#if !u.collapsed}
    <div class="fbody">
      {#if placed?.outside.length || fileForms.length}
        <div class="outside">
          {#each placed?.outside ?? [] as c (c.id)}<Thread {c} showLoc />{/each}
          {#each fileForms as form (form)}<CommentForm fileKey={f.path} {form} />{/each}
        </div>
      {/if}
      {#if f.secret}
        <div class="note" data-testid="secret-note">{t('file.secret')}</div>
      {:else if f.binary}
        <div class="note">{t('file.binary')}</div>
      {:else if !f.hunks.length}
        <div class="note">{f.wsOnly ? t('file.wsOnly') : f.status === 'renamed' ? t('file.renamedOnly') : t('file.noChanges')}</div>
      {:else if large && !u.loaded}
        <div class="note">{t('file.large', { n: f.additions + f.deletions })}
          <button onclick={() => (diff.ui(f).loaded = true)} data-act="load-file">{t('file.load')}</button></div>
      {:else}
        <DiffTable {f} lines={placed?.lines} sbs={ui.sideBySide} />
      {/if}
    </div>
  {/if}
</section>

<style>
  /* Jumps land below the sticky header instead of under it. */
  .file { border: 1px solid var(--border); border-radius: 8px; margin-bottom: 20px; overflow: clip; scroll-margin-top: calc(var(--header-h) + 12px); }
  .fhead { position: sticky; top: var(--header-h); z-index: 5; display: flex; gap: 12px; align-items: center; padding: 8px 12px;
           background: var(--panel); border-bottom: 1px solid var(--border); }
  .collapsed .fhead { border-bottom: none; }
  .path { font-family: var(--mono); font-size: 12.5px; flex: 1; overflow-wrap: anywhere; font-weight: 500; }
  .toggle { width: 24px; padding: 0; border: none; background: none; color: var(--muted); }
  .viewed { display: flex; gap: 4px; align-items: center; white-space: nowrap; }
  .fhead .link { white-space: nowrap; }
  .outside { padding: 8px 16px 0; }
</style>
