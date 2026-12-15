<script lang="ts">
  // Snapshot mode: one file of the working tree or of a revision, with its review threads. Lines
  // and ranges of a text file take comments like the diff; any file (binary too) takes a comment
  // on the whole file. An HTML file is shown rendered (PreviewPane), where elements and text take
  // comments (up to 64 MB, as the preview serves it), or as source (up to 2 MB, as any text), where
  // an element's comment sits under the lines of its element. An
  // image is shown as one (ImageView), an SVG as an image or as source, as an HTML file is; shown
  // as an image, the threads on its lines are listed above it, each with a way to its lines.
  // Threads come from /api/anchors, placed in the very content shown.
  import { untrack } from 'svelte';
  import { t } from '../../lib/i18n/index.svelte';
  import { isHTML, isSVG, revTag } from '../../lib/location';
  import { isImage, MAX_RAW_SIZE, previewFile, previewRoot } from '../../lib/previewUrl';
  import { splitText } from '../../lib/text';
  import { useApp } from '../../lib/state/app.svelte';
  import { showSnapshotLines } from '../../lib/state/jump';
  import type { AnchorAt, Comment } from '../../lib/types';
  import FileViewer from './FileViewer.svelte';
  import Editor from './Editor.svelte';
  import ConflictDialog from './ConflictDialog.svelte';
  import PreviewPane from './PreviewPane.svelte';
  import ImageView from './ImageView.svelte';
  import PathText from '../common/PathText.svelte';
  import Thread from '../comments/Thread.svelte';
  import CommentForm from '../comments/CommentForm.svelte';

  const app = useApp();
  const { meta, snap, review, ui } = app;
  const commit = $derived(snap.tree?.commit ?? null);
  const content = $derived(snap.content && snap.content.path === snap.selected ? snap.content : null);
  const lineCount = $derived(content?.text ? splitText(content.text).length : 0);

  // The threads changed (a draft added, the agent replied or edited): ask again where they sit.
  $effect(() => {
    void review.comments;
    untrack(() => void snap.loadAnchors());
  });

  /**
   * An HTML file, to render. Over 2 MB it has no text to show as source, but the preview renders
   * it up to MAX_RAW_SIZE, and the server places its comments in it as far (it has a hash).
   */
  const page = $derived(!!content && isHTML(content.path) && !content.binary && !!meta.preview);
  const rendered = $derived(page && snap.render);
  /** Rendered by PreviewPane, with the threads beside it; a page too big for the preview is a notice. */
  const previewed = $derived(rendered && !!content && content.size <= MAX_RAW_SIZE);
  /** An image, loaded from the preview server without scripts (a file too big for it is a notice). */
  const image = $derived(!!content && isImage(content.path) && !!meta.preview_nojs);
  /** An SVG, which is text too: shown as an image or as source. */
  const svg = $derived(image && isSVG(content?.path) && !!content?.text);
  const asImage = $derived(image && (!svg || snap.render));
  /** The image's URL: another for each content read, so that an image changed on disk is loaded again. */
  const imageSrc = $derived.by(() => {
    if (!asImage || !content) return '';
    const url = previewFile(previewRoot(meta, snap.previewRev, false, snap.showIgnored), content.path);
    return url && `${url}?v=${encodeURIComponent(content.hash || `size:${content.size}`)}`;
  });
  /** The editor, when the file shown is the one in it (the working tree only). */
  const editing = $derived(snap.writable && snap.editing && snap.editing.path === snap.selected ? snap.editing : null);
  /** Why the file shown can't be edited, in the working tree. */
  const readOnly = $derived.by(() => {
    if (!snap.writable || !content || content.editable) return null;
    if (content.too_large) return t('editor.readOnlyTooLarge');
    if (content.binary) return t('editor.readOnlyBinary');
    return t('editor.readOnlyText');
  });

  function edit() {
    snap.editShown((path) => confirm(t('editor.discard', { path })));
  }
  function done() {
    if (snap.dirty && !confirm(t('editor.discard', { path: snap.editing?.path ?? '' }))) return;
    snap.stopEdit();
  }

  const placed = $derived.by(() => {
    const lines = new Map<number, Comment[]>();
    const outside: Comment[] = [];
    /** Every thread, in the order of the file, with where it is on the rendered page. */
    const all: { c: Comment; at: AnchorAt }[] = [];
    const a = snap.anchors;
    // Only anchors worked out against the very content on screen: after a refresh (or an edit
    // during the anchors' re-read) the old ones would put threads under other lines.
    if (!a || !content || a.path !== content.path || a.hash !== content.hash) return { lines, outside, all };
    const byId = new Map(review.comments.map((c) => [c.id, c]));
    for (const x of a.comments) {
      const c = byId.get(x.id);
      if (!c) continue;
      const here: Comment = { ...c, current_line: x.current_line ?? null, current_start: x.current_start ?? null, outdated: !!x.outdated };
      all.push({ c: here, at: x });
      const n = x.current_line ?? 0;
      const type = c.selector?.type;
      if ((type === 'lines' || type === 'html-element') && !x.outdated && n >= 1 && n <= lineCount) {
        const list = lines.get(n);
        if (list) list.push(here);
        else lines.set(n, [here]);
      } else outside.push(here);
    }
    const order = (x: Comment) => (x.outdated ? Infinity : (x.current_start ?? x.current_line ?? 0));
    all.sort((x, y) => order(x.c) - order(y.c));
    return { lines, outside, all };
  });
  /**
   * An SVG shown as an image has no lines to put threads under: those on its lines are listed
   * above it, in the order of the file (outdated ones are in placed.outside, as in the source).
   */
  const imageLines = $derived(svg && asImage
    ? [...placed.lines.values()].flat().sort((x, y) => (x.current_start || x.current_line!) - (y.current_start || y.current_line!))
    : []);
  const forms = $derived(snap.selected ? ui.formsFor(snap.selected, snap.viewKey) : []);
  const fileForms = $derived(forms.filter((f) => f.slot === 'file'));

  function commentOnFile() {
    const path = snap.selected, rev = snap.commentRev;
    if (!path || !rev) return;
    ui.openForm(path, 'file', { path, rev, side: null, kind: 'file' }, snap.viewKey, null);
  }
  function commentOnLines(start: number, end: number) {
    const path = snap.selected, rev = snap.commentRev;
    if (!path || !rev || !end) return;
    ui.lastLine = { file: path, side: 'new', line: end };
    ui.openForm(path, `n:${end}`, { path, rev, side: null, kind: 'lines', line: end, ...(start < end ? { start_line: start } : {}) },
      snap.viewKey, null);
  }
  function onMouseUp() {
    const d = ui.drag;
    if (!d) return;
    ui.drag = null;
    document.body.classList.remove('dragging');
    if (d.file === snap.selected) commentOnLines(Math.min(d.start, d.end), Math.max(d.start, d.end));
  }

  function size(n: number) {
    if (n < 1024) return t('size.bytes', { n });
    if (n < 1024 * 1024) return t('size.kb', { n: Math.round(n / 102.4) / 10 });
    return t('size.mb', { n: Math.round(n / 104857.6) / 10 });
  }
</script>

<svelte:window onmouseup={onMouseUp} />

<div class="meta" data-testid="snap-meta">
  {#if snap.rev}
    {t('snapshot.at')} <code data-content>{snap.rev}</code>{#if commit && !commit.startsWith(snap.rev)} (<code data-content>{commit.slice(0, 8)}</code>){/if}
    · {t('snapshot.readOnly')}
  {:else}
    {t('snapshot.workingTreeLong')} · {t('snapshot.editable')}
  {/if}
</div>

{#if snap.treeError}
  <div class="loading"><span class="err" data-content>{snap.treeError}</span></div>
{:else if !snap.selected}
  <div class="loading">{t('snapshot.pick')}</div>
{:else}
  <section class="file" data-testid="snap-file" data-path={snap.selected}>
    <div class="fhead">
      <span class="path" data-content><PathText path={snap.selected} /></span>
      {#if !snap.rev && snap.isIgnored(snap.selected)}<span class="tag ignored" data-testid="ignored-tag">{t('snapshot.ignored')}</span>{/if}
      {#if content}<span class="hint">{size(content.size)}</span>{/if}
      {#if snap.rev && snap.commentRev}<span class="hint" data-content>{revTag(snap.commentRev)}</span>{/if}
      {#if page || svg}
        <span class="seg" data-testid="render-toggle">
          <button class:on={snap.render} onclick={() => snap.setRender(true)}
                  title={page ? t('snapshot.renderTitle') : t('snapshot.renderImageTitle')}>{t('snapshot.render')}</button>
          <button class:on={!snap.render} onclick={() => snap.setRender(false)}
                  title={page ? t('snapshot.sourceTitle') : t('snapshot.sourceImageTitle')}>{t('snapshot.source')}</button>
        </span>
      {/if}
      {#if editing}
        {#if snap.dirty}<span class="dirty" data-testid="dirty" title={t('editor.unsaved')}>● {t('editor.unsaved')}</span>{/if}
        <button class="primary" onclick={() => void snap.save()} disabled={!snap.dirty || snap.saving} title={t('editor.saveTitle')}
                data-act="save">{snap.saving ? t('editor.saving') : t('editor.save')}</button>
        <button onclick={done} title={t('editor.doneTitle')} data-act="stop-edit">{t('editor.done')}</button>
      {:else if snap.writable}
        {#if readOnly}<span class="hint ro" data-testid="snap-readonly">{readOnly}</span>{/if}
        <button onclick={edit} disabled={!content?.editable} title={readOnly ?? t('editor.editTitle')} data-act="edit">{t('editor.edit')}</button>
      {/if}
      <button class="link" onclick={commentOnFile} disabled={!content || !snap.commentRev} title={t('snapshot.commentTitle')}
              data-act="file-comment">{t('snapshot.comment')}</button>
    </div>
    {#if snap.fileChanged}
      <div class="changed" role="status" data-testid="file-changed">
        <span>{t('editor.changedOnDisk')}</span>
        <button class="link" onclick={() => { if (!snap.dirty || confirm(t('editor.discard', { path: snap.selected ?? '' }))) void snap.reloadFile(); }}
                data-act="reload">{t('editor.reload')}</button>
      </div>
    {/if}
    {#if editing && snap.saveError}
      <div class="note"><span class="err" data-testid="save-error" data-content>{t('editor.saveFailed', { error: snap.saveError })}</span></div>
    {/if}
    {#if content && !previewed && !editing && (placed.outside.length || imageLines.length || fileForms.length)}
      <div class="outside" data-testid="file-threads">
        {#each placed.outside as c (c.id)}<Thread {c} showLoc />{/each}
        {#each imageLines as c (c.id)}
          <Thread {c} showLoc onsource={() => void showSnapshotLines(app, content.path, c.current_line!, c.current_start)} />
        {/each}
        {#each fileForms as form (form)}<CommentForm fileKey={snap.selected} {form} />{/each}
      </div>
    {/if}
    {#if editing}
      <div class="note hint">{t('editor.commentsHint')}</div>
      <Editor {editing} />
    {:else if snap.fileError}
      <div class="note"><span class="err" data-content>{snap.fileError}</span></div>
    {:else if !content}
      <div class="note">{t('loading')}</div>
    {:else if content.text === ''}
      <div class="note" data-testid="snap-notice">{t('snapshot.emptyFile')}</div>
    {:else if asImage}
      <!-- Before the notices for big and binary files: the preview serves images up to MAX_RAW_SIZE. -->
      {#if content.size > MAX_RAW_SIZE}
        <div class="note" data-testid="snap-notice">{t('snapshot.tooLarge', { size: size(content.size), max: size(MAX_RAW_SIZE) })}</div>
      {:else if imageSrc}
        {#key imageSrc}<ImageView src={imageSrc} path={content.path} />{/key}
      {:else}
        <div class="note">{t('loading')}</div>
      {/if}
    {:else if previewed}
      <!-- Before the notice for big files: the preview renders pages up to MAX_RAW_SIZE. -->
      <PreviewPane {content} items={placed.all} forms={forms.filter((f) => f.slot === 'file' || f.slot === 'preview')} />
    {:else if rendered}
      <div class="note" data-testid="snap-notice">{t('snapshot.tooLarge', { size: size(content.size), max: size(MAX_RAW_SIZE) })}</div>
    {:else if content.too_large}
      <div class="note" data-testid="snap-notice">{t('snapshot.tooLarge', { size: size(content.size), max: size(2 << 20) })}</div>
    {:else if content.binary}
      <div class="note" data-testid="snap-notice">{t('snapshot.binary')}</div>
    {:else}
      <FileViewer path={content.path} text={content.text ?? ''} threads={placed.lines}
                  forms={forms.filter((f) => f.slot !== 'file' && f.slot !== 'preview')} onpick={commentOnLines} />
    {/if}
  </section>
{/if}
<ConflictDialog />

<style>
  .meta { color: var(--muted); margin-bottom: 16px; font-size: 13px; }
  .meta code { font-family: var(--mono); font-size: 12px; }
  .loading { padding: 48px; color: var(--muted); text-align: center; }
  .file { border: 1px solid var(--border); border-radius: 8px; margin-bottom: 20px; overflow: clip; }
  .fhead { position: sticky; top: var(--header-h); z-index: 5; display: flex; gap: 12px; align-items: center; padding: 8px 12px;
           background: var(--panel); border-bottom: 1px solid var(--border); }
  .fhead .link { white-space: nowrap; }
  .path { font-family: var(--mono); font-size: 12.5px; flex: 1; overflow-wrap: anywhere; font-weight: 500; }
  .outside { padding: 8px 16px 0; border-bottom: 1px solid var(--divider); }
  .dirty { color: var(--warn); font-size: 12px; white-space: nowrap; }
  .ro { white-space: nowrap; }
  .ignored { white-space: nowrap; color: var(--muted); border-color: var(--border); }
  .changed { display: flex; gap: 8px; align-items: center; padding: 6px 12px; background: var(--warn-bg); font-size: 13px;
             border-bottom: 1px solid var(--border); }
  .note.hint { padding: 6px 12px; border-bottom: 1px solid var(--divider); }
</style>
