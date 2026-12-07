<script lang="ts">
  // An archived thread, read-only: its status, where it was (as the server placed it when it was
  // archived), the code it was about, the comment and its replies. Nothing to reply, resolve or edit.
  import { t, when } from '../../lib/i18n/index.svelte';
  import { langFor } from '../../lib/highlight';
  import { linesOf, pathOf, quoteOf } from '../../lib/location';
  import type { ArchivedComment } from '../../lib/types';
  import Markdown from '../common/Markdown.svelte';
  import Loc from '../common/Loc.svelte';

  let { c }: { c: ArchivedComment } = $props();
  const lang = $derived(langFor(pathOf(c)));
  const msgs = $derived([{ author: c.author, body: c.body, at: c.submitted_at || c.created_at }, ...c.replies]);
  const quote = $derived(quoteOf(c));
  // The code as it was: a quote, or a line comment's stored context.
  const ctx = $derived.by(() => {
    if (quote) return quote.exact;
    const a = linesOf(c);
    if (!a) return '';
    return [...(a.range_text ? a.range_text.slice(0, -1) : a.before), a.line_text, ...a.after].join('\n');
  });
</script>

<div class="athread" data-testid="archived-thread" data-status={c.status}>
  <div class="thead">
    <span class="badge {c.status}">{t(`status.${c.status}`)}</span>
    <span class="loc" data-testid="archived-loc">{#if c.target}<Loc loc={c} branch={c.branch || null} />{:else}{t('archive.general')}{/if}</span>
    <span class="id" data-content>{c.id}</span>
  </div>
  {#if ctx}<pre class="ctx" class:quote data-content>{ctx}</pre>{/if}
  {#each msgs as m, k (k)}
    <div class="msg" class:agent={m.author !== 'reviewer'} data-testid="msg">
      <span class="who">{#if m.author === 'reviewer'}{t('you')}{:else}<span data-content>{m.author}</span>{/if}</span><span class="when">{when(m.at)}</span>
      <Markdown text={m.body} {lang} />
    </div>
  {/each}
</div>

<style>
  .athread { border: 1px solid var(--border); border-radius: 8px; background: var(--bg); min-width: 0; }
  .thead { display: flex; gap: 8px; align-items: baseline; padding: 6px 10px; border-bottom: 1px solid var(--divider); font-size: 12px; }
  /* All of it, on more than one line if need be: nothing else in the head needs the room. */
  .loc { font-family: var(--mono); flex: 1; min-width: 0; color: var(--muted); overflow-wrap: anywhere; }
  .id { font-family: var(--mono); color: var(--faint); font-size: 11px; }
  .badge { font-size: 11px; border-radius: 10px; padding: 0 8px; line-height: 18px; border: 1px solid var(--border);
           font-weight: 500; white-space: nowrap; color: var(--muted); }
  .badge.draft { color: var(--draft); border-color: var(--draft); }
  .badge.open { color: var(--accent); border-color: var(--accent); }
  .badge.replied { color: var(--warn); border-color: var(--warn); }
  .badge.addressed { color: var(--add-sign); border-color: var(--add-sign); }
  .ctx { margin: 8px 10px 0; max-height: 160px; }
  .ctx.quote { border-left: 3px solid var(--warn); white-space: pre-wrap; }
  .msg { padding: 8px 10px; border-bottom: 1px solid var(--divider); }
  .msg:last-child { border-bottom: none; }
  .who { font-weight: 600; font-size: 13px; }
  .when { color: var(--faint); font-size: 12px; margin-left: 8px; }
  .msg.agent .who { color: var(--draft); }
  .msg :global(.body) { margin-top: 4px; overflow-wrap: anywhere; line-height: 1.6; color: var(--fg-soft); font-size: 14px; }
</style>
