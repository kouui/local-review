<script lang="ts">
  // A file's lines, in one column or side by side, with the threads and comment forms under the
  // lines they belong to. Drag from one line's + to another (or click a + and shift-click another)
  // to comment on a range; a range stays on the side it started on.
  import { lineOn, splitRows, unifiedRows } from '../../lib/diffrows';
  import { t } from '../../lib/i18n/index.svelte';
  import type { Comment, FileDiff, Side } from '../../lib/types';
  import { useApp } from '../../lib/state/app.svelte';
  import { openLineForm } from '../../lib/state/comments';
  import type { Range } from '../../lib/state/ui.svelte';
  import LineExtras from './LineExtras.svelte';

  let { f, lines, sbs }: { f: FileDiff; lines: Map<string, Comment[]> | undefined; sbs: boolean } = $props();
  const app = useApp();
  const { diff, ui } = app;

  const unified = $derived(sbs ? [] : unifiedRows(f));
  const split = $derived(sbs ? splitRows(f) : []);
  const cols = $derived(sbs ? 4 : 3);
  const forms = $derived(ui.formsFor(f.path, diff.viewKey).filter((x) => x.slot !== 'file'));
  const slots = $derived(new Set([...(lines?.keys() ?? []), ...forms.map((x) => x.slot)]));
  const ranges = $derived.by(() => {
    const out: Range[] = [];
    for (const x of forms) {
      if (x.target.start_line && x.target.line) out.push({ file: f.path, side: x.target.side ?? 'new', start: x.target.start_line, end: x.target.line });
    }
    for (const r of [ui.drag, ui.hover, ui.flash]) {
      if (r && r.file === f.path) out.push({ ...r, start: Math.min(r.start, r.end), end: Math.max(r.start, r.end) });
    }
    return out;
  });
  const commentTitle = $derived(t('line.comment'));

  function isSel(row: { o: number | null; n: number | null }): boolean {
    if (!ranges.length) return false;
    return ranges.some((r) => {
      const n = lineOn(row, r.side);
      return n >= r.start && n <= r.end;
    });
  }
  function hasExtra(row: { o: number | null; n: number | null }): boolean {
    return (!!row.o && slots.has(`o:${row.o}`)) || (!!row.n && slots.has(`n:${row.n}`));
  }
  function rowOf(el: HTMLElement) {
    const tr = el.closest<HTMLElement>('tr.ln');
    if (!tr) return null;
    return { tr, o: +(tr.dataset.o ?? '') || null, n: +(tr.dataset.n ?? '') || null };
  }

  function down(e: MouseEvent) {
    const btn = (e.target as HTMLElement).closest<HTMLElement>('.addc');
    if (!btn || e.button !== 0) return;
    e.preventDefault();
    const row = rowOf(btn)!;
    const side = (btn.dataset.side || row.tr.dataset.side) as Side;
    const line = lineOn(row, side);
    const last = ui.lastLine;
    const extend = e.shiftKey && last && last.file === f.path && last.side === side;
    ui.drag = { file: f.path, side, start: extend ? last.line : line, end: line };
    document.body.classList.add('dragging');
  }
  function over(e: MouseEvent) {
    const d = ui.drag;
    if (!d || d.file !== f.path) return;
    const row = rowOf(e.target as HTMLElement);
    if (!row) return;
    const n = lineOn(row, d.side);
    if (n && n !== d.end) ui.drag = { ...d, end: n };
  }
  // A mouse press already opened the form (see DiffPane's mouseup); this is for the keyboard.
  function click(e: MouseEvent) {
    const btn = (e.target as HTMLElement).closest<HTMLElement>('.addc');
    if (!btn || e.detail) return;
    const row = rowOf(btn)!;
    const side = (btn.dataset.side || row.tr.dataset.side) as Side;
    const line = lineOn(row, side);
    openLineForm(app, f, side, line, line);
  }
  const sign = (t: string) => (t === 'add' ? '+' : t === 'del' ? '-' : ' ');
</script>

<!-- svelte-ignore a11y_mouse_events_have_key_events, a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
<table class="code-table" class:sbs onmousedown={down} onmouseover={over} onclick={click} data-testid="diff-table">
  {#if sbs}
    <colgroup><col class="num" /><col /><col class="num" /><col /></colgroup>
  {:else}
    <colgroup><col class="num" /><col class="num" /><col /></colgroup>
  {/if}
  <tbody>
    {#if sbs}
      {#each split as row (row.key)}
        {#if row.kind === 'hunk'}
          <tr class="hunk"><td colspan="4" data-content>{row.header}</td></tr>
        {:else}
          <tr class="ln {row.change}" class:sel={isSel(row)} data-side={row.side} data-o={row.o ?? ''} data-n={row.n ?? ''}>
            {#if row.old}
              <td class="num old {row.old.t === 'ctx' ? '' : row.old.t}">{row.old.num ?? ''}</td>
              <td class="code {row.old.t === 'ctx' ? '' : row.old.t}"><button class="addc" data-side="old" title={commentTitle}>+</button><span class="sign">{sign(row.old.t)}</span>{@html row.old.code}</td>
            {:else}
              <td class="num blank"></td><td class="code blank"></td>
            {/if}
            {#if row.new}
              <td class="num new {row.new.t === 'ctx' ? '' : row.new.t}">{row.new.num ?? ''}</td>
              <td class="code {row.new.t === 'ctx' ? '' : row.new.t}"><button class="addc" data-side="new" title={commentTitle}>+</button><span class="sign">{sign(row.new.t)}</span>{@html row.new.code}</td>
            {:else}
              <td class="num blank"></td><td class="code blank"></td>
            {/if}
          </tr>
          {#if hasExtra(row)}
            <tr class="thread-row"><td colspan="4"><LineExtras {f} {row} {lines} {forms} /></td></tr>
          {/if}
        {/if}
      {/each}
    {:else}
      {#each unified as row (row.key)}
        {#if row.kind === 'hunk'}
          <tr class="hunk"><td colspan={cols} data-content>{row.header}</td></tr>
        {:else}
          <tr class="ln {row.t}" class:sel={isSel(row)} data-side={row.side} data-o={row.o ?? ''} data-n={row.n ?? ''}>
            <td class="num">{row.o ?? ''}</td><td class="num">{row.n ?? ''}</td>
            <td class="code"><button class="addc" title={commentTitle}>+</button><span class="sign">{sign(row.t)}</span>{@html row.code}</td>
          </tr>
          {#if hasExtra(row)}
            <tr class="thread-row"><td colspan="3"><LineExtras {f} {row} {lines} {forms} /></td></tr>
          {/if}
        {/if}
      {/each}
    {/if}
  </tbody>
</table>
