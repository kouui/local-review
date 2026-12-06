<script lang="ts">
  // The diff page: what it compares, threads that have no line on it, and the files.
  import { t, type Key } from '../../lib/i18n/index.svelte';
  import { kindOf, sumLines } from '../../lib/kinds';
  import { placeComments, visibleOn } from '../../lib/placement';
  import { useApp } from '../../lib/state/app.svelte';
  import { openLineForm } from '../../lib/state/comments';
  import LineCounts from '../common/LineCounts.svelte';
  import Thread from '../comments/Thread.svelte';
  import ViewLabel from './ViewLabel.svelte';
  import FileSection from './FileSection.svelte';

  const app = useApp();
  const { meta, review, diff, ui } = app;

  const branch = $derived(diff.reviewBranch ?? meta.branch);
  const comments = $derived(review.comments.filter((c) => visibleOn(c, branch)));
  const placement = $derived(diff.view ? placeComments(diff.view.files, comments, diff.view.old_rev, diff.view.new_rev, (f) => diff.rendered(f)) : null);
  const files = $derived(diff.view?.files ?? []);

  // The file whose header is at the top of the page, for the tree.
  let ticking = false;
  function onScroll() {
    if (ticking) return;
    ticking = true;
    requestAnimationFrame(() => {
      ticking = false;
      markCurrent();
    });
  }
  function markCurrent() {
    const sections = document.querySelectorAll<HTMLElement>('main section.file');
    let cur: HTMLElement | undefined = sections[0];
    for (const sec of sections) {
      // Just past the scroll margin a jump from the tree leaves above a file.
      if (sec.getBoundingClientRect().top <= 72) cur = sec;
      else break;
    }
    ui.currentFile = cur?.dataset.path ?? null;
  }
  $effect(() => {
    void diff.view;
    void diff.kind;
    requestAnimationFrame(markCurrent);
  });

  function onMouseUp() {
    const d = ui.drag;
    if (!d) return;
    ui.drag = null;
    document.body.classList.remove('dragging');
    const f = diff.view?.files.find((x) => x.path === d.file);
    if (f) openLineForm(app, f, d.side, Math.min(d.start, d.end), Math.max(d.start, d.end));
  }

  const kindKey = (k: string) => `kind.${k}` as Key;
</script>

<svelte:window onscroll={onScroll} onmouseup={onMouseUp} />

{#if diff.loading && !diff.view}
  <div class="loading">{t('loading')}</div>
{:else if diff.notice?.kind === 'error'}
  <div class="loading"><span class="err" data-content>{diff.notice.text}</span></div>
{:else if diff.notice?.kind === 'no-commits'}
  <div class="loading">{t('commit.none')}</div>
{:else if diff.notice?.kind === 'need-rev'}
  <div class="loading">{t('compare.need')}</div>
{:else if diff.view && placement}
  <div class="content" class:stale={diff.loading}>
    <div class="meta" data-testid="view-meta"><ViewLabel view={diff.view} /> · {t('nFiles', { n: files.length })}
      {#if diff.view.mode === 'branch'}
        · <details><summary>{t('meta.nCommits', { n: diff.view.commits.length })}</summary>
          {#if diff.view.commits.length}<pre class="ctx" data-content>{diff.view.commits.join('\n')}</pre>
          {:else}<pre class="ctx">{t('meta.noCommits')}</pre>{/if}
        </details>
      {/if}
    </div>
    {#if placement.general.length}
      <div class="panel"><h2>{t('panel.general')}</h2>
        <div class="inner">{#each placement.general as c (c.id)}<Thread {c} showLoc={false} />{/each}</div></div>
    {/if}
    {#if placement.other.length}
      <div class="panel" data-testid="other-threads"><h2>{t('panel.other')}</h2>
        <div class="inner">{#each placement.other as c (c.id)}<Thread {c} showLoc />{/each}</div></div>
    {/if}
    {#if !files.length}
      <div class="note">{t('diff.empty')}</div>
    {/if}
    {#each files as f, i (f.path)}
      {#if diff.kind === 'all' || kindOf(f) === diff.kind}
        {#if diff.split && diff.kind === 'all' && (i === 0 || kindOf(f) !== kindOf(files[i - 1]))}
          {@const same = files.filter((x) => kindOf(x) === kindOf(f))}
          <div class="group-head">{t(kindKey(kindOf(f)))}<span class="n">{t('nFiles', { n: same.length })}</span><LineCounts {...sumLines(same)} /></div>
        {/if}
        <FileSection {f} {i} placed={placement.files.get(f.path)} />
      {/if}
    {/each}
  </div>
{/if}

<style>
  .loading { padding: 48px; color: var(--muted); text-align: center; }
  .stale { opacity: .6; transition: opacity .2s .2s; }
  .meta { color: var(--muted); margin-bottom: 16px; font-size: 13px; }
  .meta details { display: inline; }
  .meta summary { display: inline; cursor: pointer; }
  .group-head { display: flex; gap: 8px; align-items: baseline; margin: 28px 0 10px; font-size: 13px; font-weight: 600;
                color: var(--muted); text-transform: uppercase; letter-spacing: .04em; }
  .group-head:first-of-type { margin-top: 0; }
  .group-head .n { font-weight: 400; text-transform: none; letter-spacing: 0; }
</style>
