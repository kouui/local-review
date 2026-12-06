<script lang="ts">
  // A file with line numbers and syntax highlighting. Each line is its own row keyed by its number
  // (data-line), with the threads and comment forms of that line under it, as in the diff. Drag
  // from one line's + to another (or click a + and shift-click another) to comment on a range.
  import { highlightLines, langFor } from '../../lib/highlight';
  import { t } from '../../lib/i18n/index.svelte';
  import { splitText } from '../../lib/text';
  import { useApp } from '../../lib/state/app.svelte';
  import type { CommentForm as Form, Range } from '../../lib/state/ui.svelte';
  import type { Comment } from '../../lib/types';
  import Thread from '../comments/Thread.svelte';
  import CommentForm from '../comments/CommentForm.svelte';

  let { path, text, threads, forms, onpick }: {
    path: string; text: string; threads: Map<number, Comment[]>; forms: Form[];
    /** A + was used: comment on lines start..end. */
    onpick: (start: number, end: number) => void;
  } = $props();
  const { ui } = useApp();

  /** Above this, highlighting would hold up the page; the lines are shown plain. */
  const HIGHLIGHT_MAX = 512 * 1024;
  /** Rows rendered at once; the rest follow a frame at a time, so a big file shows quickly. */
  const CHUNK = 4000;

  const lines = $derived(splitText(text));
  const html = $derived(highlightLines(lines, text.length <= HIGHLIGHT_MAX ? langFor(path) : null));
  let shown = $state(CHUNK);

  $effect(() => {
    void path;
    void text;
    shown = CHUNK;
  });
  // A jump to a line further down renders through it now, instead of a chunk a frame.
  $effect(() => {
    const r = ui.revealLine;
    if (r && r.file === path && r.line > shown) shown = Math.ceil(r.line / CHUNK) * CHUNK;
  });
  $effect(() => {
    if (shown >= lines.length) return;
    const id = requestAnimationFrame(() => (shown += CHUNK));
    return () => cancelAnimationFrame(id);
  });

  const formsAt = $derived.by(() => {
    const out = new Map<number, Form[]>();
    for (const f of forms) {
      const n = f.target.line;
      if (!n || f.slot === 'file') continue;
      const list = out.get(n);
      if (list) list.push(f);
      else out.set(n, [f]);
    }
    return out;
  });
  const ranges = $derived.by(() => {
    const out: Range[] = [];
    for (const f of forms) {
      if (f.target.start_line && f.target.line) out.push({ file: path, side: 'new', start: f.target.start_line, end: f.target.line });
    }
    for (const r of [ui.drag, ui.hover, ui.flash]) {
      if (r && r.file === path) out.push({ ...r, start: Math.min(r.start, r.end), end: Math.max(r.start, r.end) });
    }
    return out;
  });
  const isSel = (n: number) => ranges.some((r) => n >= r.start && n <= r.end);
  const commentTitle = $derived(t('line.comment'));

  const lineOf = (el: HTMLElement) => +(el.closest<HTMLElement>('tr.ln')?.dataset.line ?? '') || 0;
  function down(e: MouseEvent) {
    const btn = (e.target as HTMLElement).closest<HTMLElement>('.addc');
    if (!btn || e.button !== 0) return;
    e.preventDefault();
    const line = lineOf(btn);
    const last = ui.lastLine;
    const extend = e.shiftKey && last && last.file === path;
    ui.drag = { file: path, side: 'new', start: extend ? last.line : line, end: line };
    document.body.classList.add('dragging');
  }
  function over(e: MouseEvent) {
    const d = ui.drag;
    if (!d || d.file !== path) return;
    const n = lineOf(e.target as HTMLElement);
    if (n && n !== d.end) ui.drag = { ...d, end: n };
  }
  // A mouse press already opened the form (see SnapshotPane's mouseup); this is for the keyboard.
  function click(e: MouseEvent) {
    const btn = (e.target as HTMLElement).closest<HTMLElement>('.addc');
    if (!btn || e.detail) return;
    const line = lineOf(btn);
    onpick(line, line);
  }
</script>

<!-- svelte-ignore a11y_mouse_events_have_key_events, a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
<table class="code-table viewer" data-testid="viewer" onmousedown={down} onmouseover={over} onclick={click}>
  <colgroup><col class="num" /><col /></colgroup>
  <tbody>
    {#each html.slice(0, shown) as code, i (i)}
      <tr class="ln" class:sel={ranges.length > 0 && isSel(i + 1)} data-line={i + 1}><td class="num">{i + 1}</td><td class="code"><button class="addc" title={commentTitle} aria-label={commentTitle}></button>{@html code}</td></tr>
      {#if threads.has(i + 1) || formsAt.has(i + 1)}
        <tr class="thread-row"><td colspan="2"><div data-ui>
          {#each threads.get(i + 1) ?? [] as c (c.id)}<Thread {c} showLoc={false} fileKey={path} />{/each}
          {#each formsAt.get(i + 1) ?? [] as form (form)}<CommentForm fileKey={path} {form} />{/each}
        </div></td></tr>
      {/if}
    {/each}
  </tbody>
</table>

<style>
  .viewer td.code { padding-left: 16px; }
  /* The + is drawn by CSS so the row's text stays the line's text. */
  .viewer :global(.addc)::before { content: '+'; }
</style>
