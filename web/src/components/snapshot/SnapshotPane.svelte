<script lang="ts">
  // Snapshot mode: one file of the working tree or of a revision, read-only.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import FileViewer from './FileViewer.svelte';
  import PathText from '../common/PathText.svelte';

  const { snap } = useApp();
  const commit = $derived(snap.tree?.commit ?? null);

  function size(n: number) {
    if (n < 1024) return t('size.bytes', { n });
    if (n < 1024 * 1024) return t('size.kb', { n: Math.round(n / 102.4) / 10 });
    return t('size.mb', { n: Math.round(n / 104857.6) / 10 });
  }
</script>

<div class="meta" data-testid="snap-meta">
  {#if snap.rev}
    {t('snapshot.at')} <code data-content>{snap.rev}</code>{#if commit && !commit.startsWith(snap.rev)} (<code data-content>{commit.slice(0, 8)}</code>){/if}
  {:else}
    {t('snapshot.workingTreeLong')}
  {/if}
  · {t('snapshot.readOnly')}
</div>

{#if snap.treeError}
  <div class="loading"><span class="err" data-content>{snap.treeError}</span></div>
{:else if !snap.selected}
  <div class="loading">{t('snapshot.pick')}</div>
{:else}
  <section class="file" data-testid="snap-file">
    <div class="fhead">
      <span class="path" data-content><PathText path={snap.selected} /></span>
      {#if snap.content && snap.content.path === snap.selected}<span class="hint">{size(snap.content.size)}</span>{/if}
    </div>
    {#if snap.fileError}
      <div class="note"><span class="err" data-content>{snap.fileError}</span></div>
    {:else if !snap.content || snap.content.path !== snap.selected}
      <div class="note">{t('loading')}</div>
    {:else if snap.content.too_large}
      <div class="note" data-testid="snap-notice">{t('snapshot.tooLarge', { size: size(snap.content.size), max: size(2 << 20) })}</div>
    {:else if snap.content.binary}
      <div class="note" data-testid="snap-notice">{t('snapshot.binary')}</div>
    {:else if snap.content.text === ''}
      <div class="note" data-testid="snap-notice">{t('snapshot.emptyFile')}</div>
    {:else}
      <FileViewer path={snap.content.path} text={snap.content.text ?? ''} />
    {/if}
  </section>
{/if}

<style>
  .meta { color: var(--muted); margin-bottom: 16px; font-size: 13px; }
  .meta code { font-family: var(--mono); font-size: 12px; }
  .loading { padding: 48px; color: var(--muted); text-align: center; }
  .file { border: 1px solid var(--border); border-radius: 8px; margin-bottom: 20px; overflow: clip; }
  .fhead { position: sticky; top: var(--header-h); z-index: 5; display: flex; gap: 12px; align-items: center; padding: 8px 12px;
           background: var(--panel); border-bottom: 1px solid var(--border); }
  .path { font-family: var(--mono); font-size: 12.5px; flex: 1; overflow-wrap: anywhere; font-weight: 500; }
</style>
