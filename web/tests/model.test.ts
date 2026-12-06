import { describe, expect, it } from 'vitest';
import { kindOf, sortByKind, sumLines } from '../src/lib/kinds';
import { linesLabel } from '../src/lib/labels';
import { placeComments, visibleOn } from '../src/lib/placement';
import { reconcile } from '../src/lib/state/review.svelte';
import { splitText } from '../src/lib/text';
import { allDirs, dirsOf, fileTree, isDir } from '../src/lib/tree';
import type { Comment, FileDiff } from '../src/lib/types';

const fd = (path: string, extra: Partial<FileDiff> = {}): FileDiff => ({
  old_path: path, new_path: path, path, status: 'modified', binary: false, additions: 1, deletions: 1, hash: 'h',
  hunks: [{ header: '@@', section: '', lines: [{ t: 'del', o: 5, n: null, s: 'a' }, { t: 'add', o: null, n: 5, s: 'b' }] }],
  ...extra,
});
const comment = (id: string, extra: Partial<Comment>): Comment => ({
  id, status: 'open', review_id: null, created_at: '', author: 'reviewer', body: id, replies: [], head: '',
  file: null, side: null, anchor: null, old_rev: null, ...extra,
});

describe('fileTree', () => {
  it('merges single-child folders and keeps the listed order', () => {
    const tree = fileTree(['app/src/main/A.kt', 'app/src/main/B.kt', 'app/src/test/T.kt', 'README.md'], (p) => p);
    const app = tree.kids[0];
    expect(isDir(app) && app.name).toBe('app/src');
    expect(tree.kids[1]).toMatchObject({ name: 'README.md', path: 'README.md' });
    expect(allDirs(tree)).toEqual(['app/src', 'app/src/main', 'app/src/test']);
    expect(dirsOf(tree, 'app/src/test/T.kt')).toEqual(['app/src', 'app/src/test']);
  });
});

describe('kinds', () => {
  it('orders code, tests, resources, project', () => {
    const files = [fd('p', { kind: 'project' }), fd('t', { test: true }), fd('c'), fd('r', { kind: 'resources' })];
    expect(sortByKind(files).map((f) => f.path)).toEqual(['c', 't', 'r', 'p']);
    expect(kindOf({ test: true })).toBe('tests');
    expect(sumLines(files)).toEqual({ adds: 4, dels: 4 });
  });
});

describe('placeComments', () => {
  const files = [fd('A.kt'), fd('Old.kt', { new_path: 'New.kt', path: 'New.kt', status: 'renamed' })];
  const rendered = () => true;

  it('puts threads under their line, above the file, with other files, or with general ones', () => {
    const cs = [
      comment('general', {}),
      comment('line', { file: 'A.kt', side: 'new', current_line: 5 }),
      comment('oldline', { file: 'A.kt', side: 'old', current_line: 5, old_rev: 'r1' }),
      comment('staleold', { file: 'A.kt', side: 'old', current_line: 5, old_rev: 'r0' }),
      comment('outside', { file: 'A.kt', side: 'new', current_line: 99 }),
      comment('outdated', { file: 'A.kt', side: 'new', current_line: 5, outdated: true }),
      comment('renamed', { file: 'New.kt', side: 'new', current_line: 5 }),
      comment('elsewhere', { file: 'Z.kt', side: 'new', current_line: 1 }),
    ];
    const p = placeComments(files, cs, 'r1', rendered);
    expect(p.general.map((c) => c.id)).toEqual(['general']);
    expect(p.other.map((c) => c.id)).toEqual(['staleold', 'elsewhere']);
    const a = p.files.get('A.kt')!;
    expect(a.lines.get('n:5')!.map((c) => c.id)).toEqual(['line']);
    expect(a.lines.get('o:5')!.map((c) => c.id)).toEqual(['oldline']);
    expect(a.outside.map((c) => c.id)).toEqual(['outside', 'outdated']);
    expect(p.files.get('New.kt')!.lines.get('n:5')!.map((c) => c.id)).toEqual(['renamed']);
  });

  it('puts threads of a file whose lines are not on the page above it', () => {
    const p = placeComments(files, [comment('x', { file: 'A.kt', side: 'new', current_line: 5 })], 'r1', () => false);
    expect(p.files.get('A.kt')!.outside.map((c) => c.id)).toEqual(['x']);
  });

  it('shows stack comments on their own branch only', () => {
    expect(visibleOn({ branch: null }, 'b')).toBe(true);
    expect(visibleOn({ branch: 'a' }, 'b')).toBe(false);
    expect(visibleOn({ branch: 'b' }, 'b')).toBe(true);
  });
});

describe('reconcile', () => {
  it('keeps unchanged items, and the list itself when nothing changed', () => {
    const a = { id: 'a', v: 1 }, b = { id: 'b', v: 1 };
    const old = [a, b];
    expect(reconcile(old, [{ id: 'a', v: 1 }, { id: 'b', v: 1 }])).toBe(old);
    const next = reconcile(old, [{ id: 'a', v: 1 }, { id: 'b', v: 2 }]);
    expect(next).not.toBe(old);
    expect(next[0]).toBe(a);
    expect(next[1]).not.toBe(b);
    expect(reconcile(old, [b, a])).toEqual([b, a]);
  });
});

describe('labels and text', () => {
  it('labels lines and ranges', () => {
    expect(linesLabel(10, 12)).toBe('10–12');
    expect(linesLabel(12, 12)).toBe('12');
    expect(linesLabel(null, 3)).toBe('3');
  });

  it('splits text like git counts lines', () => {
    expect(splitText('a\nb\n')).toEqual(['a', 'b']);
    expect(splitText('a\r\nb')).toEqual(['a', 'b']);
    expect(splitText('\n')).toEqual(['']);
  });
});
