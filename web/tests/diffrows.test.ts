// Ported from test_highlight.js: side by side pairs deletions with additions row by row, context
// fills both halves and leftovers go blank. Checked on the row model and on the rendered table.
import { render } from 'svelte/server';
import { describe, expect, it } from 'vitest';
import DiffTable from '../src/components/diff/DiffTable.svelte';
import { lineOn, shownLines, splitRows, unifiedRows, type SplitRow, type UnifiedRow } from '../src/lib/diffrows';
import { APP_CONTEXT, createApp } from '../src/lib/state/app.svelte';
import type { FileDiff } from '../src/lib/types';

const file: FileDiff = {
  old_path: 'a.txt', new_path: 'a.txt', path: 'a.txt', status: 'modified', binary: false, additions: 1, deletions: 2, hash: 'h',
  hunks: [{ header: '@@ -1,4 +1,3 @@', section: '', lines: [
    { t: 'ctx', o: 1, n: 1, s: 'same' }, { t: 'del', o: 2, n: null, s: 'old1' }, { t: 'del', o: 3, n: null, s: 'old2' },
    { t: 'add', o: null, n: 2, s: 'new1' }, { t: 'ctx', o: 4, n: 3, s: 'tail' }] }],
};

function renderTable(sbs: boolean) {
  const app = createApp({ root: '/r', name: 'r', branch: 'main', base: 'main', mode: 'branch', has_review: false, stack: null, preview: '', preview_nojs: '' });
  return render(DiffTable, { props: { f: file, lines: undefined, sbs }, context: new Map([[APP_CONTEXT, app]]) }).body;
}

describe('side by side', () => {
  it('pairs deletions with additions and leaves the rest blank', () => {
    const rows = splitRows(file).filter((r): r is SplitRow => r.kind === 'line');
    expect(rows.map((r) => `${r.change}:${r.o ?? ''}:${r.n ?? ''}`)).toEqual(['ctx:1:1', 'change:2:2', 'change:3:', 'ctx:4:3']);
    expect(rows.filter((r) => !r.new).length + rows.filter((r) => !r.old).length).toBe(1);
    expect(rows[2].side).toBe('old');
  });

  it('renders the same rows as the old UI', () => {
    const html = renderTable(true);
    const rows = [...html.matchAll(/<tr class="ln (\w+)"[^>]*data-o="(\d*)" data-n="(\d*)">/g)].map((m) => m.slice(1).join(':'));
    expect(rows).toEqual(['ctx:1:1', 'change:2:2', 'change:3:', 'ctx:4:3']);
    expect((html.match(/class="code blank"/g) || []).length).toBe(1);
    expect(html).toContain('data-side="old"');
    expect(html).toContain('colspan="4"');
  });
});

describe('one column', () => {
  it('anchors each line to its own side', () => {
    const rows = unifiedRows(file).filter((r): r is UnifiedRow => r.kind === 'line');
    expect(rows.map((r) => `${r.t}:${r.side}:${r.line}`)).toEqual(['ctx:new:1', 'del:old:2', 'del:old:3', 'add:new:2', 'ctx:new:3']);
    const html = renderTable(false);
    expect((html.match(/<tr class="ln /g) || []).length).toBe(5);
    expect(html).toContain('colspan="3"');
  });

  it('highlights each side as one block', () => {
    const kt: FileDiff = { ...file, old_path: 'A.kt', new_path: 'A.kt', path: 'A.kt', hunks: [{ header: '@@', section: '', lines: [
      { t: 'ctx', o: 1, n: 1, s: '/*' }, { t: 'del', o: 2, n: null, s: ' old */' }, { t: 'add', o: null, n: 2, s: ' new */' },
      { t: 'ctx', o: 3, n: 3, s: 'val x = 1' }] }] };
    const rows = unifiedRows(kt).filter((r): r is UnifiedRow => r.kind === 'line');
    expect(rows[1].code).toContain('hljs-comment');
    expect(rows[2].code).toContain('hljs-comment');
    expect(rows[3].code).toContain('hljs-keyword');
  });
});

describe('helpers', () => {
  it('lineOn and shownLines', () => {
    expect(lineOn({ o: 3, n: null }, 'new')).toBe(0);
    expect(lineOn({ o: 3, n: null }, 'old')).toBe(3);
    const s = shownLines(file);
    expect([...s.old]).toEqual([1, 2, 3, 4]);
    expect([...s.new]).toEqual([1, 2, 3]);
  });
});
