<script lang="ts">
  // An HTML file rendered as a page, with its review threads as numbered cards beside it. The page
  // comes from the preview server, an origin of its own (see internal/preview), with the
  // annotation script in it (src/preview/annotate.ts): that script draws the comments on the page
  // and picks an element or some text for a new one. The two talk with postMessage, each checking
  // the other's origin. An older revision's page is a read-only preview.
  // The cards' column can be folded away, leaving the page the whole width (see `shown`).
  import { tick, untrack } from 'svelte';
  import { t } from '../../lib/i18n/index.svelte';
  import { basePath } from '../../lib/api';
  import { useApp } from '../../lib/state/app.svelte';
  import type { CommentForm as Form } from '../../lib/state/ui.svelte';
  import { WORKTREE, type AnchorAt, type Comment, type FileContent, type Place } from '../../lib/types';
  import type { FromPage, Mark, Pick, PickMode, ToPage } from '../../preview/protocol';
  import Thread from '../comments/Thread.svelte';
  import CommentForm from '../comments/CommentForm.svelte';

  let { content, items, forms }: { content: FileContent; items: { c: Comment; at: AnchorAt }[]; forms: Form[] } = $props();
  const { meta, snap, ui } = useApp();

  type Body<T> = T extends unknown ? Omit<T, 'lr'> : never;

  let frame = $state<HTMLIFrameElement>();
  let cards = $state<HTMLElement>();
  let mode = $state<PickMode>('browse');
  /** Marks the page couldn't find, and the page it is on when that isn't this file. */
  let missing = $state<string[]>([]);
  let elsewhere = $state<string | null>(null);
  /** A link on the page led to a file the tree doesn't have. */
  let noFile = $state<string | null>(null);
  let flashed = $state<string | null>(null);

  const path = $derived(content.path);
  const readOnly = $derived(!!snap.rev);
  const worktree = basePath(location.pathname).replace(/^\/w\//, '');
  /** Where the file's directory is served: relative paths in the page stay under it. */
  /** Pages with their scripts and without are served on different origins (see internal/preview). */
  const origin = $derived(snap.pageJS ? meta.preview : meta.preview_nojs);
  /** The working tree is served with the files git ignores only while they are shown. */
  const rev = $derived(snap.previewRev === WORKTREE && snap.showIgnored && meta.preview_ignored ? meta.preview_ignored : snap.previewRev);
  const root = $derived(rev && origin ? `${origin}/${worktree}/${rev}/${snap.pageJS ? 'js' : 'nojs'}/` : '');
  const src = $derived(root && root + path.split('/').map(encodeURIComponent).join('/'));

  const marks = $derived(items.flatMap(({ c, at }, k): Mark[] => {
    const m = { id: c.id, n: k + 1, label: t('preview.badge', { n: k + 1 }), draft: c.status === 'draft' };
    if (at.element) return [{ ...m, element: { css: at.element.css, tag: at.element.tag, text: at.element.text } }];
    if (at.text) return [{ ...m, text: { exact: at.text.exact, prefix: at.text.prefix, suffix: at.text.suffix, position: at.text.position } }];
    return [];
  }));
  const pickForm = $derived(forms.find((f) => f.slot === 'preview'));

  /** What the column has: its threads and open forms, as its button counts them. */
  const count = $derived(items.length + forms.length);
  /**
   * The file whose column was folded away by the reviewer's choice and shown again by an action
   * that needs it (a pick, a new form, a badge clicked on the page): it stays shown for that file
   * until the button folds it again.
   */
  let revealed = $state<string | null>(null);
  /**
   * The column is shown or folded away as the reviewer last chose with its button (remembered
   * per repo); until they do, it is shown while the page has threads or forms.
   */
  const shown = $derived(revealed === path || (ui.previewCards ?? count > 0));

  function toggleCards() {
    ui.setPreviewCards(!shown);
    revealed = null;
  }
  /** Shows the column folded away by the reviewer, for something that is about to be in it. */
  function reveal() {
    if (ui.previewCards === false) revealed = path;
  }

  // A form opened while the column is folded away (the file header's comment button, say), or
  // one still open from before on a file shown again, shows the column: before the form is drawn,
  // so that it can take the focus.
  const seen = new WeakSet<Form>();
  $effect.pre(() => {
    let fresh = false;
    for (const f of forms) {
      if (seen.has(f)) continue;
      seen.add(f);
      fresh = true;
    }
    if (fresh) untrack(reveal);
  });
  // Asked for again while folded away (the file header's comment button over a draft, say), a
  // form already open shows the column too. Drawn already, it doesn't take the focus as a new one
  // does: it is given it once shown.
  $effect.pre(() => {
    const o = ui.opened;
    untrack(() => {
      const k = o ? forms.indexOf(o.form) : -1;
      if (k < 0 || shown) return;
      reveal();
      void tick().then(() => cards?.querySelectorAll(':scope > [data-form]')[k]?.querySelector('textarea')?.focus());
    });
  });

  function send(msg: Body<ToPage>) {
    frame?.contentWindow?.postMessage({ lr: 1, ...msg }, origin);
  }
  function sendState() {
    send({ type: 'state', mode: readOnly ? 'browse' : mode, marks: $state.snapshot(marks), label: t('preview.comment') });
  }

  let loaded = $state(false);
  $effect(() => {
    void marks;
    void mode;
    if (loaded) sendState();
  });
  // The form was closed (or saved): the page forgets what was picked.
  $effect(() => {
    if (loaded && !pickForm) send({ type: 'unpick' });
  });

  function onLoad() {
    loaded = true;
    noFile = null;
    sendState();
  }

  function onMessage(e: MessageEvent) {
    if (!frame || e.source !== frame.contentWindow || e.origin !== origin) return;
    const m = e.data as FromPage;
    if (!m || m.lr !== 1) return;
    if (m.type === 'page') onPage(m.path, m.missing);
    else if (m.type === 'missing') missing = m.missing;
    else if (m.type === 'pick') onPick(m.pick);
    else if (m.type === 'open') openCard(m.id);
    else if (m.type === 'go') onGo(m.path);
  }

  /** The tree path of a preview URL's path, or null for one outside this tree and revision. */
  function treePath(at: string): string | null {
    const here = new URL(root).pathname;
    if (!at.startsWith(here)) return null;
    const rel = at.slice(here.length).split('/').map(decodeURIComponent).join('/');
    return rel === '' || rel.endsWith('/') ? `${rel}index.html` : rel;
  }

  /** The page took the state. A link may have led to another file: show that one instead. */
  function onPage(at: string, notFound: string[]) {
    missing = notFound;
    const rel = treePath(at);
    if (rel === path) elsewhere = null;
    else if (rel && snap.listed(rel)) void snap.open(rel);
    else elsewhere = rel ?? at;
  }

  /** A link on the page to another file of the tree: open it here, as any file is opened. */
  function onGo(at: string) {
    const rel = treePath(at);
    if (rel && rel !== path && snap.listed(rel)) void snap.open(rel);
    else if (rel !== path) noFile = rel ?? at;
  }

  function onPick(p: Pick) {
    const rev = snap.commentRev;
    if (readOnly || !rev) return;
    const place: Place = p.kind === 'element'
      ? { path, rev, side: null, kind: 'element', css: p.css, tag: p.tag, text: p.text }
      : { path, rev, side: null, kind: 'text', quote: { exact: p.exact, prefix: p.prefix, suffix: p.suffix, position: p.position } };
    reveal();
    // One pick at a time: picking again moves the open form (and what is typed in it).
    if (pickForm) pickForm.target = place;
    else ui.openForm(path, 'preview', place, snap.viewKey, null);
  }

  async function openCard(id: string) {
    if (!shown) {
      reveal();
      await tick();
    }
    const card = cards?.querySelector<HTMLElement>(`[data-card="${CSS.escape(id)}"]`);
    card?.scrollIntoView({ block: 'nearest' });
    flashed = id;
    setTimeout(() => {
      if (flashed === id) flashed = null;
    }, 1600);
  }

  // A click on a card (not on its buttons or boxes) shows its comment on the page, as its number's
  // button does.
  function cardClick(e: MouseEvent, id: string) {
    if ((e.target as HTMLElement).closest('button, a, textarea, input, [data-form]')) return;
    send({ type: 'focus', id });
  }

  function setMode(m: PickMode) {
    mode = mode === m ? 'browse' : m;
  }
</script>

<svelte:window onmessage={onMessage} />

<div class="bar" data-testid="preview-bar">
  {#if readOnly}
    <span class="hint" data-testid="preview-readonly">{t('preview.readOnly')}</span>
  {:else}
    <span class="seg">
      <button class:on={mode === 'browse'} onclick={() => (mode = 'browse')} title={t('preview.browseTitle')}>{t('preview.browse')}</button>
      <button class:on={mode === 'element'} onclick={() => setMode('element')} title={t('preview.elementTitle')} data-testid="pick-element">{t('preview.element')}</button>
      <button class:on={mode === 'text'} onclick={() => setMode('text')} title={t('preview.textTitle')} data-testid="pick-text">{t('preview.text')}</button>
    </span>
    {#if pickForm?.target.kind === 'element'}
      <span class="seg">
        <button onclick={() => send({ type: 'step', dir: 'parent' })} title={t('preview.parentTitle')} data-testid="pick-parent">{t('preview.parent')}</button>
        <button onclick={() => send({ type: 'step', dir: 'child' })} title={t('preview.childTitle')} data-testid="pick-child">{t('preview.child')}</button>
      </span>
    {/if}
  {/if}
  <span class="spacer"></span>
  <label class="js" title={t('preview.jsTitle')}>
    <input type="checkbox" checked={snap.pageJS} onchange={(e) => snap.setPageJS(e.currentTarget.checked)} data-testid="page-js" />
    {t('preview.js')}
  </label>
  <button class="cards-toggle" onclick={toggleCards} aria-expanded={shown} aria-controls="lr-preview-cards"
          title={shown ? t('preview.cardsHide') : t('preview.cardsShow')} data-testid="cards-toggle">
    {t('preview.cards')} <span class="count" data-testid="cards-count">{count}</span>
    <span class="chev" aria-hidden="true">{shown ? '▸' : '◂'}</span>
  </button>
</div>
{#if elsewhere}<div class="note" data-testid="preview-elsewhere">{t('preview.elsewhere', { path: elsewhere })}</div>{/if}
{#if noFile}<div class="note" data-testid="preview-nofile">{t('preview.noFile', { path: noFile })}</div>{/if}
<div class="pv">
  {#if src}
    <!-- A new page for each content read (a refresh, an edit): the page's files may have changed too. -->
    {#key content}
      <iframe bind:this={frame} {src} title={t('preview.frameTitle', { path })} onload={onLoad} data-testid="preview-frame"
              sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-modals allow-downloads"></iframe>
    {/key}
  {:else}
    <div class="note frame">{t('preview.unavailable')}</div>
  {/if}
  <!-- Folded away, not taken out: its forms keep what is typed, and openCard finds its cards. -->
  <div class="cards" id="lr-preview-cards" hidden={!shown} bind:this={cards} data-testid="preview-cards" style={__BADGE_VARS__}>
    {#each forms as form (form)}<CommentForm fileKey={path} {form} />{/each}
    {#each items as { c, at }, k (c.id)}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="card" class:flash={flashed === c.id} data-card={c.id} onclick={(e) => cardClick(e, c.id)}>
        <!-- The card's own button, for the keyboard and screen readers; a click elsewhere on the card does the same. -->
        <button class="num" class:off={(!at.element && !at.text) || missing.includes(c.id)} class:draft={c.status === 'draft'}
                disabled={(!at.element && !at.text) || missing.includes(c.id)}
                aria-label={t('preview.show', { n: k + 1 })} title={t('preview.show', { n: k + 1 })} data-testid="card-show"
                onclick={() => send({ type: 'focus', id: c.id })}>{k + 1}</button>
        {#if missing.includes(c.id)}<span class="hint missing">{t('preview.notOnPage')}</span>{/if}
        <Thread {c} showLoc />
      </div>
    {/each}
    {#if !items.length && !forms.length}<div class="note">{t('preview.empty')}</div>{/if}
  </div>
</div>

<style>
  .bar { display: flex; gap: 10px; align-items: center; padding: 6px 12px; border-bottom: 1px solid var(--divider); font-size: 12px; }
  .seg button { padding: 2px 10px; }
  .js { display: flex; gap: 4px; align-items: center; color: var(--muted); cursor: pointer; }
  .cards-toggle { display: flex; gap: 6px; align-items: center; padding: 2px 10px; white-space: nowrap; }
  .cards-toggle .count { min-width: 18px; padding: 0 5px; border-radius: 9px; background: var(--divider); font-size: 11px; text-align: center; }
  .chev { color: var(--muted); }
  .pv { display: flex; height: calc(100vh - var(--header-h) - 160px); min-height: 420px; }
  iframe, .frame { flex: 1; min-width: 0; border: none; background: #fff; }
  /* At most half the preview, so that a narrow window still shows the page. */
  .cards { width: 380px; max-width: 50%; flex-shrink: 0; overflow: auto; padding: 8px 10px; border-left: 1px solid var(--border); background: var(--panel); }
  .cards[hidden] { display: none; }
  .card { position: relative; padding-left: 28px; cursor: pointer; border-radius: 8px; }
  .card.flash { animation: flash .5s ease-in-out 3; }
  @keyframes flash { 50% { background: rgba(255, 140, 0, .25); } }
  .num { position: absolute; left: 0; top: 10px; min-width: 22px; height: 20px; padding: 0 5px; border: none; border-radius: 10px;
         background: var(--badge-bg); color: var(--badge-fg); font-size: 11px; font-weight: 600; line-height: 20px; text-align: center; cursor: pointer; }
  .num:disabled { cursor: default; }
  .num:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  /* The same colours as the page's badges (src/preview/badges.ts), set on .cards above. */
  .num.draft { background: var(--badge-draft-bg); color: var(--badge-draft-fg); }
  .num.off { background: var(--badge-off-bg); color: var(--badge-off-fg); }
  .missing { display: block; margin-top: 6px; }
  /* The column is narrow: the form's hint goes above its buttons. */
  .cards :global(.cform .btns) { flex-wrap: wrap; }
  .cards :global(.cform .btns .hint) { flex-basis: 100%; }
  .cards :global(.cform .btns button) { white-space: nowrap; }
</style>
