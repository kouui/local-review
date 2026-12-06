<script lang="ts">
  import { t, when } from '../../lib/i18n/index.svelte';
  import { langFor } from '../../lib/highlight';
  import { mdInline } from '../../lib/markdown';
  import { useApp } from '../../lib/state/app.svelte';
  import { jumpToRef } from '../../lib/state/jump';
  import type { ChatMessage } from '../../lib/types';
  import Markdown from '../common/Markdown.svelte';
  import Loc from '../common/Loc.svelte';

  let { m, last, onsuggest }: { m: ChatMessage; last: boolean; onsuggest: (text: string) => void } = $props();
  const app = useApp();
  const { review, diff, ui } = app;
  const mine = $derived(m.author === 'reviewer');
  const r = $derived(m.ref ?? null);
  const suggestions = $derived(!mine && last && !review.chatWorking ? (m.suggestions ?? []) : []);

  async function toComment() {
    if (!r) return;
    try {
      await review.addComment({
        file: r.file, side: r.side, line: r.current_line, old_rev: r.old_rev, body: m.body, branch: r.branch || null,
        ...(r.current_start && r.current_line && r.current_start < r.current_line ? { start_line: r.current_start } : {}),
      });
      ui.showBanner('banner.madeComment', { loc: `${r.file}:${r.current_line}` });
    } catch (e) {
      ui.showBanner('banner.error', { error: (e as Error).message });
    }
  }
</script>

<div class="cmsg" class:mine class:agent={!mine} data-testid="chat-msg">
  <div class="meta-line"><span class="who">{#if mine}{t('you')}{:else}<span data-content>{m.author}</span>{/if}</span><span class="when">{when(m.at)}</span></div>
  <div class="bubble">
    {#if r}
      <button class="ref-chip" class:outdated={r.outdated} onclick={() => jumpToRef(app, r)}
              title={r.outdated ? t('chat.refChanged') : t('chat.refShow')}>@<span><Loc loc={r} branch={r.branch && r.branch !== diff.reviewBranch ? r.branch : null} /></span></button>
    {/if}
    <Markdown text={m.body} lang={r ? langFor(r.file) : null} />
  </div>
  {#if mine && r && !r.outdated}
    <div class="acts"><button class="link" onclick={toComment} title={t('chat.toCommentTitle')} data-act="chat-to-comment">{t('chat.toComment')}</button></div>
  {/if}
  {#if suggestions.length}
    <div class="suggestions">
      {#each suggestions as s, k (k)}
        <button onclick={() => onsuggest(s)} data-testid="suggestion"><span data-content>{@html mdInline(s)}</span></button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .cmsg { max-width: 100%; }
  .meta-line { display: flex; gap: 8px; align-items: baseline; font-size: 12px; margin-bottom: 2px; }
  .who { font-weight: 600; font-size: 13px; }
  .when { color: var(--faint); }
  .agent .who { color: var(--draft); }
  .mine .bubble { background: var(--panel); border: 1px solid var(--divider); border-radius: 8px; padding: 8px 12px; }
  .bubble :global(.body) { overflow-wrap: anywhere; line-height: 1.6; color: var(--fg-soft); font-size: 14px; }
  .bubble :global(.md ul), .bubble :global(.md ol) { padding-left: 1.4em; }
  .acts { display: flex; gap: 4px; margin-top: 2px; }
  .acts button { font-size: 12px; color: var(--muted); }
  .ref-chip { display: inline-flex; gap: 1px; align-items: center; max-width: 100%; font-family: var(--mono); font-size: 11.5px;
              border: 1px solid var(--border); border-radius: 12px; padding: 0 8px; line-height: 20px; color: var(--accent);
              background: var(--bg); margin-bottom: 4px; cursor: pointer; font-weight: 400; }
  .ref-chip > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; direction: rtl; text-align: left; }
  .ref-chip.outdated { color: var(--warn); }
  .suggestions { display: flex; flex-direction: column; gap: 6px; margin-top: 8px; }
  .suggestions button { text-align: left; font-weight: 400; padding: 6px 10px; border-radius: 8px; background: var(--bg);
                        display: flex; gap: 8px; align-items: flex-start; line-height: 1.45; }
  .suggestions button::before { content: '➤'; color: var(--muted); font-size: 11px; line-height: 1.9; }
</style>
