<script lang="ts">
  // One line when it fits: the title and the pickers narrow (ellipsized) down to a minimum each.
  // Short of room, it gives up space in this order, taking the first that fits: the counts and the
  // number of files go short (data-compact), then buttons show icons only and pickers lose their
  // labels (data-icons), then it takes two rows (data-wrap): the title and pickers above, the rest
  // below. Whether it fits is measured, not guessed from the window width, as the text is longer
  // in one language than another and the title and pickers are as long as their names. The sidebar,
  // chat and file headers stick below it at --header-h, which follows its height.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import { unreadAnswers } from '../../lib/state/review.svelte';
  import Icon from '../common/Icon.svelte';
  import DiffControls from './DiffControls.svelte';
  import SnapshotControls from './SnapshotControls.svelte';
  import Totals from './Totals.svelte';
  import OptionsMenu from './OptionsMenu.svelte';
  import LangMenu from './LangMenu.svelte';

  let { refresh, onsubmit }: { refresh: () => void; onsubmit: () => void } = $props();
  const { meta, review, diff, ui } = useApp();

  const title = $derived(`${meta.name} · ${ui.display === 'diff' ? diff.shownBranch : meta.branch}`);
  const tally = $derived.by(() => {
    const cs = review.comments;
    return {
      drafts: review.drafts,
      open: cs.filter((c) => c.status === 'open').length,
      waiting: cs.filter((c) => c.status === 'replied' || c.status === 'addressed').length,
    };
  });
  const TALLIES = ['drafts', 'open', 'waiting'] as const;
  const counts = $derived([
    tally.drafts && t('counts.drafts', { n: tally.drafts }),
    tally.open && t('counts.open', { n: tally.open }),
    tally.waiting && t('counts.waiting', { n: tally.waiting }),
  ].filter(Boolean).join(' · '));
  const submit = $derived(review.drafts ? t('header.submitN', { n: review.drafts }) : t('header.submit'));
  const unread = $derived(unreadAnswers(review.chat, ui.chatSeen));

  let header: HTMLElement;
  let ruler: HTMLElement;
  let h1: HTMLElement;

  // The layouts to try, roomiest first; the last one is taken whatever it looks like.
  const LAYOUTS = [[], ['compact'], ['compact', 'icons'], ['wrap'], ['wrap', 'compact'], ['wrap', 'compact', 'icons']];
  // Before buttons lose their text, the title keeps at least this much of itself.
  const TITLE_MIN = 120;

  /** The number of rows the header's items take. */
  function rows(): number {
    const boxes = [...header.children].map((c) => c.getBoundingClientRect()).filter((r) => r.width && r.height)
      .sort((a, b) => a.top - b.top);
    let n = 0;
    let bottom = -Infinity;
    for (const r of boxes) {
      if (r.top >= bottom - 1) n++;
      bottom = r.top >= bottom - 1 ? r.bottom : Math.max(bottom, r.bottom);
    }
    return n;
  }

  /** Whether a layout fits. The last one-row layout (and the last two-row one) may leave the title short. */
  function fits(layout: string[], lastOfKind: boolean): boolean {
    if (header.scrollWidth > header.clientWidth) return false;
    if (layout.includes('wrap') && rows() > 2) return false;
    return lastOfKind || h1.clientWidth >= Math.min(h1.scrollWidth, TITLE_MIN);
  }

  function fit() {
    if (!header) return;
    for (const [i, layout] of LAYOUTS.entries()) {
      for (const flag of ['compact', 'icons', 'wrap']) header.toggleAttribute(`data-${flag}`, layout.includes(flag));
      if (i === LAYOUTS.length - 1 || fits(layout, LAYOUTS[i + 1].includes('wrap') !== layout.includes('wrap'))) break;
    }
    document.documentElement.style.setProperty('--header-h', `${header.offsetHeight}px`);
  }

  $effect(() => {
    // The ruler is as wide as the header and has no height: a second row, which changes the
    // header's height, doesn't make it measure again.
    const resized = new ResizeObserver(fit);
    resized.observe(ruler);
    // New text (a language, a mode, a picker, the counts), or a new class: a button going on turns
    // its text bold. Not the data-* attributes fit() writes.
    const changed = new MutationObserver(fit);
    changed.observe(header, { childList: true, subtree: true, characterData: true, attributeFilter: ['class'] });
    void document.fonts?.ready.then(fit);
    fit();
    return () => {
      resized.disconnect();
      changed.disconnect();
      document.documentElement.style.removeProperty('--header-h');
    };
  });
</script>

<header bind:this={header}>
  <span class="ruler" bind:this={ruler}></span>
  <button class="files-toggle" onclick={() => ui.toggleFiles()} title={t('header.toggleFiles')} aria-label={t('header.toggleFiles')}>☰</button>
  <h1 {title} bind:this={h1}><span data-content>{title}</span></h1>
  <div class="seg display" role="group" aria-label={t('display.label')}>
    <button class:on={ui.display === 'snapshot'} onclick={() => ui.setDisplay('snapshot')} title={t('display.snapshotTitle')}>{t('display.snapshot')}</button>
    <button class:on={ui.display === 'diff'} onclick={() => ui.setDisplay('diff')} title={t('display.diffTitle')}>{t('display.diff')}</button>
  </div>
  {#if ui.display === 'diff'}
    <DiffControls />
  {:else}
    <SnapshotControls />
  {/if}
  <span class="break"></span>
  {#if ui.display === 'diff'}
    <Totals />
  {/if}
  {#if counts}
    <span class="counts hint" title={counts} data-testid="counts">
      <span class="long">{counts}</span>
      <span class="short" role="img" aria-label={counts}>
        {#each TALLIES as k (k)}
          {#if tally[k]}<span class="n {k}">{tally[k]}</span>{/if}
        {/each}
      </span>
    </span>
  {/if}
  {#if ui.display === 'diff'}
    <OptionsMenu />
  {/if}
  <LangMenu />
  <button class="tool" onclick={refresh} title={t('header.refreshTitle')} aria-label={t('header.refresh')}>
    <span class="ic"><Icon name="refresh" /></span><span class="txt">{t('header.refresh')}</span>
  </button>
  <button class="tool chat-toggle" onclick={() => ui.setChatOpen(!ui.chatOpen)} title={t('header.chatTitle')}
          aria-label={!ui.chatOpen && unread ? `${t('header.chat')} ${unread}` : t('header.chat')}>
    <span class="ic"><Icon name="chat" /></span><span class="txt">{t('header.chat')}</span>
    {#if !ui.chatOpen && unread}<span class="badge-cnt">{unread}</span>{/if}
  </button>
  <button class="primary" onclick={onsubmit} title={submit}>
    <span class="txt">{submit}</span><span class="txt-short">{review.drafts ? t('header.submitShortN', { n: review.drafts }) : t('header.submitShort')}</span>
  </button>
</header>

<style>
  header { --gap: 12px; position: sticky; top: 0; z-index: 10; display: flex; column-gap: var(--gap); row-gap: 6px;
           align-items: center; flex-wrap: nowrap; min-height: 52px; padding: 0 16px; background: var(--panel);
           border-bottom: 1px solid var(--border); }
  header > :global(*) { flex-shrink: 0; }
  :global(header[data-icons]) { --gap: 6px; }
  :global(header[data-wrap]) { flex-wrap: wrap; padding: 8px 16px; }
  .ruler { position: absolute; left: 0; right: 0; top: 0; height: 0; visibility: hidden; }
  h1 { font-size: 15px; font-weight: 600; margin: 0 4px 0 0; letter-spacing: -.01em; min-width: 60px;
       flex: 0 1 auto !important; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  /* Between the pickers and the rest: room to spare in one row, the line break in two. */
  .break { flex: 1 1 0; }
  :global(header[data-wrap]) .break { flex-basis: 100%; height: 0; }
  :global(header[data-wrap]) .break + :global(*) { margin-left: auto; }
  /* In two rows the title takes what its row has left (up to its length), and doesn't push the
     pickers down. */
  :global(header[data-wrap]) h1 { flex: 1 1 0 !important; max-width: max-content; }
  .counts { white-space: nowrap; }
  .short { display: none; gap: 4px; }
  :global(header[data-compact]) .long { display: none; }
  :global(header[data-compact]) .short { display: inline-flex; }
  .n { font-size: 11px; font-weight: 600; line-height: 16px; padding: 0 6px; border-radius: 10px; border: 1px solid; }
  .n.drafts { color: var(--draft); }
  .n.open { color: var(--accent); }
  .n.waiting { color: var(--warn); }
  .files-toggle { padding: 2px 8px; font-size: 15px; line-height: 1.2; color: var(--muted); }
  .display button { padding: 2px 10px; font-size: 13px; }
  :global(header[data-icons]) .display button { padding: 2px 7px; }
  .tool { display: flex; align-items: center; }
  .ic { display: none; }
  :global(header[data-icons]) .tool { padding: 5px 8px; }
  :global(header[data-icons]) .tool .ic { display: block; }
  :global(header[data-icons]) .tool .txt { display: none; }
  .txt-short { display: none; }
  :global(header[data-icons]) .primary .txt { display: none; }
  :global(header[data-icons]) .primary .txt-short { display: inline; }
  .chat-toggle { position: relative; }
  .badge-cnt { position: absolute; top: -6px; right: -5px; font-size: 11px; background: var(--accent); color: #fff;
               border-radius: 10px; padding: 0 6px; line-height: 16px; }
</style>
