<script lang="ts">
  // A comment and its replies: status, actions (edit/delete a draft, resolve/reopen), and a reply
  // box. Resolved threads, and addressed ones whose code has since changed, start folded.
  import { t, when } from '../../lib/i18n/index.svelte';
  import { autofocus } from '../../lib/actions';
  import { langFor } from '../../lib/highlight';
  import { linesLabel } from '../../lib/labels';
  import { elementOf, elementText, linesOf, pathOf, quoteOf } from '../../lib/location';
  import { useApp } from '../../lib/state/app.svelte';
  import type { Comment } from '../../lib/types';
  import Markdown from '../common/Markdown.svelte';
  import Loc from '../common/Loc.svelte';

  // onsource, where the thread's lines aren't shown (an SVG shown as an image): a button that
  // shows them in the source.
  let { c, showLoc, fileKey = null, onsource }: { c: Comment; showLoc: boolean; fileKey?: string | null; onsource?: () => void } = $props();
  const { review, ui } = useApp();

  let replyText = $state('');
  let editing = $state(false);
  let editText = $state('');
  let error = $state('');
  let busy = $state(false);

  const folded = $derived((c.status === 'resolved' || (c.status === 'addressed' && !!c.outdated)) && !ui.unfolded.has(c.id));
  const lang = $derived(langFor(pathOf(c)));
  const ranged = $derived(!showLoc && !c.outdated && !!c.current_start && !!c.current_line && c.current_start < c.current_line);
  const sourceTitle = $derived(t('thread.showInSourceTitle', {
    n: c.current_start && c.current_line && c.current_start < c.current_line ? 2 : 1, lines: linesLabel(c.current_start, c.current_line),
  }));
  const msgs = $derived([{ author: c.author, body: c.body, at: c.submitted_at || c.created_at }, ...c.replies]);
  // The code a thread is about, where it isn't shown right above it: a line comment's original
  // context (when it is away from its line, or the line is gone), and always a quote.
  const quote = $derived(quoteOf(c));
  const element = $derived(elementOf(c));
  const ctx = $derived.by(() => {
    if (quote) return quote.exact;
    const a = linesOf(c);
    if (!a || !(showLoc || c.outdated)) return '';
    return [...(a.range_text ? a.range_text.slice(0, -1) : a.before), a.line_text, ...a.after].join('\n');
  });

  async function act(fn: () => Promise<void>) {
    error = '';
    busy = true;
    try {
      await fn();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  const reply = () => act(async () => {
    if (!replyText.trim()) return;
    await review.reply(c.id, replyText);
    replyText = '';
  });
  const setStatus = (status: 'resolved' | 'open') => act(async () => {
    ui.unfolded.delete(c.id);
    await review.setStatus(c.id, status);
  });
  const remove = () => act(async () => {
    if (!confirm(t('thread.confirmDelete'))) return;
    await review.remove(c.id);
  });
  const saveEdit = () => act(async () => {
    await review.edit(c.id, editText);
    editing = false;
  });
  function startEdit() {
    editText = c.body;
    editing = true;
  }
  function toggleFold() {
    if (folded) ui.unfolded.add(c.id);
    else ui.unfolded.delete(c.id);
  }
  // Hovering a range comment lights up the lines it covers.
  function enter() {
    if (ranged && fileKey && !ui.drag) ui.hover = { file: fileKey, side: c.target?.side ?? 'new', start: c.current_start!, end: c.current_line! };
  }
  function leave() {
    if (ui.hover && fileKey) ui.hover = null;
  }
</script>

<div class="thread st-{c.status}" class:folded data-id={c.id} data-testid="thread" data-status={c.status}
     onmouseenter={enter} onmouseleave={leave} role="group" data-ui>
  <div class="thead">
    <button class="link" onclick={toggleFold} title={folded ? t('thread.unfold') : t('thread.fold')} aria-expanded={!folded}>{folded ? '▸' : '▾'}</button>
    <span class="badge {c.status}">{t(`status.${c.status}`)}</span>
    {#if c.outdated}<span class="badge outdated">{t('status.outdated')}</span>{/if}
    <span class="loc">{#if showLoc || c.outdated}<Loc loc={c} />{:else if element}<span data-content>{elementText(element.css, element.text)}</span>{:else if ranged}{t('thread.lines', { lines: linesLabel(c.current_start, c.current_line) })}{/if}{#if folded}&nbsp;<span data-content>{c.body.slice(0, 80)}</span>{/if}</span>
    {#if onsource}<button class="link" onclick={onsource} title={sourceTitle} data-act="goto-line">{t('thread.showInSource')}</button>{/if}
    <span class="id" data-content>{c.id}</span>
    {#if c.status === 'draft'}
      <button class="link" onclick={startEdit} disabled={busy}>{t('thread.edit')}</button>
      <button class="link" onclick={remove} disabled={busy}>{t('thread.delete')}</button>
    {:else if c.status === 'resolved'}
      <button class="link" onclick={() => setStatus('open')} disabled={busy} data-act="reopen">{t('thread.reopen')}</button>
    {:else}
      <button class="link" onclick={() => setStatus('resolved')} disabled={busy} data-act="resolve">{t('thread.resolve')}</button>
    {/if}
  </div>
  {#if !folded}
    <div class="tbody">
      {#if ctx}<div class="msg"><pre class="ctx" class:quote data-content data-testid="thread-context">{ctx}</pre></div>{/if}
      {#each msgs as m, k (k)}
        <div class="msg" class:agent={m.author !== 'reviewer'} data-testid="msg">
          <span class="who">{#if m.author === 'reviewer'}{t('you')}{:else}<span data-content>{m.author}</span>{/if}</span><span class="when">{when(m.at)}</span>
          {#if editing && k === msgs.length - 1}
            <div class="edit" data-form>
              <textarea bind:value={editText} use:autofocus></textarea>
              <div class="btns"><button onclick={() => (editing = false)}>{t('cancel')}</button>
                <button class="primary" onclick={saveEdit} disabled={busy}>{t('save')}</button></div>
            </div>
          {:else}
            <Markdown text={m.body} {lang} />
          {/if}
        </div>
      {/each}
      {#if error}<div class="msg err" data-content>{error}</div>{/if}
      {#if c.status !== 'draft'}
        <div class="reply" data-form>
          <textarea bind:value={replyText} placeholder={t('thread.replyPlaceholder')}></textarea>
          <div class="btns"><button class="primary" onclick={reply} disabled={busy}>{t('thread.reply')}</button></div>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .thread { border: 1px solid var(--border); border-radius: 8px; margin: 4px 0 10px; max-width: 860px; background: var(--bg); }
  .thread.st-draft { border-color: var(--draft); }
  .thead { display: flex; gap: 8px; align-items: center; padding: 6px 12px; border-bottom: 1px solid var(--divider); font-size: 12px; }
  .folded .thead { border-bottom: none; }
  .loc { font-family: var(--mono); flex: 1; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .id { font-family: var(--mono); color: var(--faint); font-size: 11px; }
  .badge { font-size: 11px; border-radius: 10px; padding: 0 8px; line-height: 18px; border: 1px solid var(--border);
           font-weight: 500; white-space: nowrap; color: var(--muted); }
  .badge.draft { color: var(--draft); border-color: var(--draft); }
  .badge.open { color: var(--accent); border-color: var(--accent); }
  .badge.replied, .badge.outdated { color: var(--warn); border-color: var(--warn); }
  .badge.addressed { color: var(--add-sign); border-color: var(--add-sign); }
  .msg { padding: 10px 14px; border-bottom: 1px solid var(--divider); }
  .msg:last-child { border-bottom: none; }
  .who { font-weight: 600; font-size: 13px; }
  .when { color: var(--faint); font-size: 12px; margin-left: 8px; }
  .msg.agent .who { color: var(--draft); }
  .msg :global(.body) { margin-top: 4px; overflow-wrap: anywhere; max-width: 75ch; line-height: 1.6; color: var(--fg-soft); }
  .reply { padding: 10px 14px; border-top: 1px solid var(--divider); }
  .reply textarea { min-height: 38px; }
  .edit { margin-top: 4px; }
  .ctx.quote { border-left: 3px solid var(--warn); white-space: pre-wrap; }
</style>
