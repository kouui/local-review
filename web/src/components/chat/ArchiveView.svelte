<script lang="ts">
  // What `local-review clean` archived (archive.json), read-only, in the chat panel: a section per
  // clean, the latest first, each with its threads and then its chat in the order it was sent.
  // It is read when shown. Ids repeat across cleans, so nothing here is keyed by them.
  import { t, when } from '../../lib/i18n/index.svelte';
  import { api } from '../../lib/api';
  import type { ArchivedClean } from '../../lib/types';
  import ArchivedThread from './ArchivedThread.svelte';
  import ChatMessage from './ChatMessage.svelte';

  let cleans = $state.raw<ArchivedClean[] | null>(null);
  let error = $state('');

  api.archive().then((a) => (cleans = [...a.cleans].reverse()), (e: Error) => (error = e.message));
</script>

<div class="archive" data-testid="archive" aria-busy={cleans === null && !error}>
  {#if error}
    <div class="err" data-content data-testid="archive-error">{t('archive.error', { error })}</div>
  {:else if cleans === null}
    <div class="empty">{t('loading')}</div>
  {:else if !cleans.length}
    <div class="empty" data-testid="archive-empty">{t('archive.empty')}</div>
  {:else}
    {#each cleans as g, i (i)}
      <section class="clean" data-testid="archived-clean" data-archived-at={g.archived_at}>
        <h3><span>{t('archive.cleaned', { when: when(g.archived_at) })}</span>
          <span class="n">{[g.threads.length && t('archive.threads', { n: g.threads.length }),
            g.chat.length && t('archive.messages', { n: g.chat.length })].filter(Boolean).join(' · ')}</span></h3>
        {#each g.threads as c, k (k)}
          <ArchivedThread {c} />
        {/each}
        {#if g.chat.length}
          <div class="chat" data-testid="archived-chat">
            <h4>{t('chat.title')}</h4>
            {#each g.chat as m, k (k)}
              <ChatMessage {m} archived />
            {/each}
          </div>
        {/if}
      </section>
    {/each}
  {/if}
</div>

<style>
  .archive { flex: 1 0 auto; display: flex; flex-direction: column; gap: 18px; }
  .empty { color: var(--muted); font-size: 13px; margin: auto 0; text-align: center; padding: 0 12px; }
  .clean { display: flex; flex-direction: column; gap: 10px; }
  h3 { margin: 0; display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: baseline; font-size: 12px; font-weight: 600;
       color: var(--muted); padding-bottom: 4px; border-bottom: 1px solid var(--divider); }
  h3 .n { font-weight: 400; color: var(--faint); }
  .chat { display: flex; flex-direction: column; gap: 12px; }
  h4 { margin: 4px 0 -4px; font-size: 12px; font-weight: 600; color: var(--muted); }
</style>
