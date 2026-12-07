<script lang="ts">
  // Chat with the agent, on the right. Messages go to the agent straight away. It sits beside the diff
  // where that leaves the diff at least 640px, and over it where it doesn't (see the style below);
  // over it, Escape closes it too. Closed from inside, it gives the focus to the header's button.
  // "Archived" in its head shows, in place of the chat, what `local-review clean` archived
  // (ArchiveView): read-only, so without the box to write in. It starts on the chat each time, and
  // goes back to it when something is to be asked in it ("Ask in chat" from a comment form).
  import { untrack } from 'svelte';
  import { t } from '../../lib/i18n/index.svelte';
  import { autofocus, focusToggle } from '../../lib/actions';
  import { placeRequest, placeText, revTag } from '../../lib/location';
  import { useApp } from '../../lib/state/app.svelte';
  import { lastAnswer } from '../../lib/state/review.svelte';
  import ChatMessage from './ChatMessage.svelte';
  import ArchiveView from './ArchiveView.svelte';

  const { review, diff, ui } = useApp();
  let section: HTMLElement;
  let log: HTMLDivElement;
  let sending = $state(false);
  let error = $state('');
  let nearBottom = true;
  let archived = $state(false);

  const answer = $derived(lastAnswer(review.chat));
  const last = $derived(review.chat[review.chat.length - 1]);
  const on = $derived(review.watching || !!review.chatWorking);

  // Only what is shown is seen: an answer that comes while the archive is up stays unread.
  $effect(() => {
    if (!archived) ui.markChatSeen(answer);
  });
  // Follow new messages when the log was scrolled to (near) the bottom. That is measured before the
  // log changes, so only while it shows the chat: coming back from the archive, it still shows the
  // archive (toggleArchived has said where the chat goes), and after the change the chat is scrolled.
  let showsArchive = false;
  $effect.pre(() => {
    void review.chat;
    void review.chatWorking;
    if (log && !archived && !showsArchive) nearBottom = log.scrollHeight - log.scrollTop - log.clientHeight < 80;
  });
  $effect(() => {
    void review.chat;
    void review.chatWorking;
    showsArchive = archived;
    if (nearBottom && !archived) log.scrollTop = log.scrollHeight;
  });

  /** Shows the archive, or the chat again (at its end, as it opens). */
  function toggleArchived() {
    archived = !archived;
    nearBottom = true;
    log.scrollTop = 0;
  }
  // A new reference to ask about (each "Ask in chat" sets one) needs the box: back to the chat.
  $effect(() => {
    if (ui.chatRef) untrack(() => archived && toggleArchived());
  });

  function close() {
    ui.setChatOpen(false);
    focusToggle('chat');
  }
  /** Whether it is over the diff: the style below says so where it puts it there. */
  const over = () => getComputedStyle(section).getPropertyValue('--over').trim() === '1';
  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && !e.isComposing && !e.defaultPrevented && over()) {
      e.preventDefault();
      close();
    }
  }

  async function send(text?: string) {
    const fromInput = text === undefined;
    const typed = ui.chatText;
    const body = (fromInput ? typed : text).trim();
    if (!body || sending) return;
    sending = true;
    error = '';
    try {
      const ref = fromInput && ui.chatRef ? ui.chatRef : null;
      await review.sendChat({ body, branch: ref ? ref.branch : diff.reviewBranch, ref: ref ? placeRequest(ref) : null });
      // The box stays editable while the message goes out: only clear what was sent, not
      // anything the reviewer typed or referenced in the meantime.
      if (fromInput && ui.chatText === typed && ui.chatRef === ref) {
        ui.chatText = '';
        ui.chatRef = null;
      }
      nearBottom = true;
      log.scrollTop = log.scrollHeight;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      sending = false;
    }
  }
  function keydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !e.metaKey && !e.ctrlKey) {
      e.preventDefault();
      e.stopPropagation();
      void send();
    }
  }
</script>

<!-- Escape from anywhere in it (see onKeydown). -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="chat" bind:this={section} aria-label={t('chat.aria')} onkeydown={onKeydown} data-testid="chat">
  <div class="chat-head">
    {#if archived}
      <strong>{t('archive.title')}</strong>
      <span class="status"><span>{t('archive.readOnly')}</span></span>
    {:else}
      <strong>{t('chat.title')}</strong>
      <span class="status" class:on title={on ? t('chat.statusOnTitle') : t('chat.statusOffTitle')}>
        <span class="dot"></span><span>{review.chatWorking ? t('chat.working') : review.watching ? t('chat.watching') : t('chat.notWatching')}</span>
      </span>
    {/if}
    <button class="link archive-toggle" onclick={toggleArchived} aria-pressed={archived} data-testid="archive-toggle"
            title={archived ? t('archive.backTitle') : t('archive.showTitle')}>{archived ? t('archive.back') : t('archive.show')}</button>
    <button class="link" onclick={close} title={t('chat.close')} aria-label={t('chat.close')}>✕</button>
  </div>
  <div class="log" bind:this={log} data-testid="chat-log">
    {#if archived}
      <ArchiveView />
    {:else if review.chat.length}
      {#each review.chat as m (m.id)}
        <ChatMessage {m} last={m === last} onsuggest={(s) => send(s)} />
      {/each}
      {#if review.chatWorking}
        <div class="tail"><span>{t('chat.agentWorking')}</span><span class="dots"></span></div>
      {:else if last.author === 'reviewer'}
        <div class="tail">{review.watching ? t('chat.sent') : t('chat.noWatcher')}</div>
      {/if}
    {:else}
      <div class="empty">{t('chat.empty')}</div>
    {/if}
  </div>
  {#if !archived}
  <div class="compose" data-form>
    {#if ui.chatRef}
      {@const r = ui.chatRef}
      <span class="ref-chip">@<span data-content>{r.branch && r.branch !== diff.reviewBranch ? `[${r.branch}] ` : ''}{placeText(r, t('loc.file'))}{r.side !== 'old' && revTag(r.rev) ? ` ${revTag(r.rev)}` : ''}</span>{r.side === 'old' ? t('loc.old') : ''}
        <button class="x" onclick={() => (ui.chatRef = null)} title={t('chat.removeRef')} aria-label={t('chat.removeRef')}>✕</button></span>
    {/if}
    <textarea bind:value={ui.chatText} placeholder={t('chat.placeholder')} onkeydown={keydown} use:autofocus data-testid="chat-input"></textarea>
    <div class="btns"><span class="hint">{t('chat.hint')}</span>
      {#if error}<span class="err" data-content>{error}</span>{/if}
      <button class="primary" onclick={() => send()} disabled={sending}>{t('chat.send')}</button></div>
  </div>
  {/if}
</section>

<style>
  .chat { --w: min(var(--chat-w, 420px), 100vw - 32px); position: sticky; top: var(--header-h); width: var(--w); flex-shrink: 0;
          height: calc(100vh - var(--header-h)); display: flex; flex-direction: column; border-left: 1px solid var(--border);
          background: var(--bg); }
  /* Beside the diff (the window less the file tree: Shell's .work) it would leave the diff less
     than 640px: over it instead, taking no room (the negative margin), above the file headers. */
  @container work (width < 1060px) {
    .chat { --over: 1; margin-left: calc(-1 * var(--w)); z-index: 6; box-shadow: -8px 0 24px var(--shade); }
  }
  .chat-head { display: flex; gap: 8px; align-items: center; padding: 10px 14px; border-bottom: 1px solid var(--border);
               background: var(--panel); font-size: 13px; }
  .chat-head strong { font-weight: 600; }
  .status { flex: 1; min-width: 0; display: flex; gap: 6px; align-items: center; color: var(--muted); font-size: 12px; }
  .status > span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .archive-toggle { font-size: 12px; white-space: nowrap; }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--faint); flex-shrink: 0; }
  .status.on .dot { background: var(--add-sign); }
  .log { flex: 1; overflow: auto; padding: 12px 14px; display: flex; flex-direction: column; gap: 12px; }
  .empty { color: var(--muted); font-size: 13px; margin: auto 0; text-align: center; padding: 0 12px; }
  .tail { color: var(--muted); font-size: 13px; display: flex; gap: 8px; align-items: center; }
  .dots::after { content: '…'; animation: dots 1.2s steps(4, end) infinite; display: inline-block; width: 1.2em;
                 overflow: hidden; vertical-align: bottom; }
  @keyframes dots { from { width: 0; } to { width: 1.2em; } }
  .compose { border-top: 1px solid var(--border); padding: 10px 14px 12px; background: var(--panel); }
  .compose textarea { min-height: 64px; max-height: 40vh; background: var(--bg); }
  .compose .btns { margin-top: 6px; }
  .ref-chip { display: inline-flex; gap: 1px; align-items: center; max-width: 100%; font-family: var(--mono); font-size: 11.5px;
              border: 1px solid var(--border); border-radius: 12px; padding: 0 8px; line-height: 20px; color: var(--accent);
              background: var(--bg); margin-bottom: 4px; }
  .ref-chip > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; direction: rtl; text-align: left; }
  .x { margin-left: 5px; border: none; background: none; padding: 0; color: var(--muted); font-size: 13px; line-height: 1; }
</style>
