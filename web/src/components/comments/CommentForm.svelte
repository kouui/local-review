<script lang="ts">
  // A new comment on a line, range or file, or an element or text of a rendered page. It is saved
  // as a draft until the review is submitted, or can go to the chat straight away instead.
  import { t } from '../../lib/i18n/index.svelte';
  import { autofocus } from '../../lib/actions';
  import { linesLabel } from '../../lib/labels';
  import { elementText, placeRequest, revTag, shortQuote } from '../../lib/location';
  import { useApp } from '../../lib/state/app.svelte';
  import type { CommentForm } from '../../lib/state/ui.svelte';

  let { fileKey, form }: { fileKey: string; form: CommentForm } = $props();
  const { review, ui } = useApp();
  let busy = $state(false);

  async function save() {
    if (!form.text.trim()) return;
    busy = true;
    form.error = '';
    try {
      await review.addComment({ ...placeRequest(form.target), body: form.text, branch: form.branch });
      ui.closeForm(fileKey, form);
    } catch (e) {
      form.error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  function toChat() {
    const text = form.text.trim();
    ui.chatRef = { ...form.target, branch: form.branch };
    if (text) ui.chatText = ui.chatText.trim() ? `${ui.chatText.trim()}\n\n${text}` : text;
    ui.closeForm(fileKey, form);
    ui.setChatOpen(true);
  }
</script>

<div class="cform" data-form data-testid="comment-form" data-ui>
  {#if form.target.kind === 'file'}
    <div class="hint" data-testid="form-where">{t('form.file')}{#if revTag(form.target.rev) && form.target.side !== 'old'} <span data-content>{revTag(form.target.rev)}</span>{/if}</div>
  {:else if form.target.kind === 'element'}
    <div class="hint" data-testid="form-where">{t('form.element')} <span data-content>{elementText(form.target.css ?? '', form.target.text ?? '')}</span></div>
  {:else if form.target.kind === 'text'}
    <div class="hint" data-testid="form-where">{t('form.text')} <span data-content>"{shortQuote(form.target.quote?.exact ?? '')}"</span></div>
  {:else if form.target.start_line}
    <div class="hint" data-testid="form-where">{t('form.lines', { lines: linesLabel(form.target.start_line, form.target.line) })}{form.target.side === 'old' ? t('loc.old') : ''}</div>
  {/if}
  <textarea bind:value={form.text} placeholder={t('form.placeholder')} use:autofocus></textarea>
  <div class="btns"><span class="hint">{t('form.hint')}</span>
    {#if form.error}<span class="err" data-content>{form.error}</span>{/if}
    <button onclick={() => ui.closeForm(fileKey, form)}>{t('cancel')}</button>
    <button onclick={toChat} title={t('form.askInChatTitle')}>{t('form.askInChat')}</button>
    <button class="primary" onclick={save} disabled={busy}>{t('form.add')}</button>
  </div>
</div>

<style>
  .cform { max-width: 860px; margin: 4px 0 10px; }
</style>
