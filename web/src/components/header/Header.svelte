<script lang="ts">
  // One line, always: the sidebar and file headers stick just below it. Long items (title, branch
  // and commit pickers) shrink and ellipsize instead of wrapping.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import DiffControls from './DiffControls.svelte';
  import SnapshotControls from './SnapshotControls.svelte';
  import Totals from './Totals.svelte';
  import OptionsMenu from './OptionsMenu.svelte';
  import LangToggle from './LangToggle.svelte';

  let { refresh, onsubmit }: { refresh: () => void; onsubmit: () => void } = $props();
  const { meta, review, diff, ui } = useApp();

  const title = $derived(`${meta.name} · ${ui.display === 'diff' ? diff.shownBranch : meta.branch}`);
  const counts = $derived.by(() => {
    const cs = review.comments;
    const open = cs.filter((c) => c.status === 'open').length;
    const waiting = cs.filter((c) => c.status === 'replied' || c.status === 'addressed').length;
    return [
      review.drafts && t('counts.drafts', { n: review.drafts }),
      open && t('counts.open', { n: open }),
      waiting && t('counts.waiting', { n: waiting }),
    ].filter(Boolean).join(' · ');
  });
  const unread = $derived(Math.max(0, review.chat.filter((m) => m.author !== 'reviewer').length - ui.chatSeen));
</script>

<header>
  <button class="icon" onclick={() => ui.toggleFiles()} title={t('header.toggleFiles')} aria-label={t('header.toggleFiles')}>☰</button>
  <h1 {title}><span data-content>{title}</span></h1>
  <div class="seg display" role="group" aria-label={t('display.label')}>
    <button class:on={ui.display === 'snapshot'} onclick={() => ui.setDisplay('snapshot')} title={t('display.snapshotTitle')}>{t('display.snapshot')}</button>
    <button class:on={ui.display === 'diff'} onclick={() => ui.setDisplay('diff')} title={t('display.diffTitle')}>{t('display.diff')}</button>
  </div>
  {#if ui.display === 'diff'}
    <DiffControls />
  {:else}
    <SnapshotControls />
  {/if}
  <span class="spacer"></span>
  {#if ui.display === 'diff'}
    <Totals />
  {/if}
  <span class="counts hint">{counts}</span>
  {#if ui.display === 'diff'}
    <OptionsMenu />
  {/if}
  <LangToggle />
  <button onclick={refresh} title={t('header.refreshTitle')}>{t('header.refresh')}</button>
  <button class="chat-toggle" onclick={() => ui.setChatOpen(!ui.chatOpen)} title={t('header.chatTitle')}>
    {t('header.chat')}{#if !ui.chatOpen && unread}<span class="badge-cnt">{unread}</span>{/if}
  </button>
  <button class="primary" onclick={onsubmit}>
    {review.drafts ? t('header.submitN', { n: review.drafts }) : t('header.submit')}
  </button>
</header>

<style>
  header { position: sticky; top: 0; z-index: 10; display: flex; gap: 12px; align-items: center; flex-wrap: nowrap;
           height: var(--header-h); padding: 0 16px; background: var(--panel); border-bottom: 1px solid var(--border); }
  header > :global(*) { flex-shrink: 0; }
  h1 { font-size: 15px; font-weight: 600; margin: 0 4px 0 0; letter-spacing: -.01em; min-width: 60px;
       flex: 0 10 auto !important; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .counts { flex-shrink: 1 !important; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .icon { padding: 2px 8px; font-size: 15px; line-height: 1.2; color: var(--muted); }
  .display button { padding: 2px 10px; font-size: 13px; }
  .chat-toggle { position: relative; }
  .badge-cnt { position: absolute; top: -6px; right: -6px; font-size: 11px; background: var(--accent); color: #fff;
               border-radius: 10px; padding: 0 6px; line-height: 16px; }
</style>
