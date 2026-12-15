import { describe, expect, it } from 'vitest';
import { kindOf, sortByKind, sumLines } from '../src/lib/kinds';
import { linesLabel } from '../src/lib/labels';
import { placeComments, sideFor, visibleOn } from '../src/lib/placement';
import { lastAnswer, reconcile, unreadAnswers } from '../src/lib/state/review.svelte';
import { diskHash, movedPath, parentOf } from '../src/lib/state/snapshot.svelte';
import { splitText } from '../src/lib/text';
import { allDirs, dirsOf, fileTree, isDir } from '../src/lib/tree';
import type { ChatMessage, Comment, FileDiff, Selector, Side } from '../src/lib/types';
import { locText, placeRequest, requestAt, shortQuote } from '../src/lib/location';

const fd = (path: string, extra: Partial<FileDiff> = {}): FileDiff => ({
  old_path: path, new_path: path, path, status: 'modified', binary: false, additions: 1, deletions: 1, hash: 'h',
  hunks: [{ header: '@@', section: '', lines: [{ t: 'del', o: 5, n: null, s: 'a' }, { t: 'add', o: null, n: 5, s: 'b' }] }],
  ...extra,
});
const comment = (id: string, extra: Partial<Comment>): Comment => ({
  id, status: 'open', review_id: null, created_at: '', author: 'reviewer', body: id, replies: [], head: '',
  target: null, selector: null, ...extra,
});
const anchor = { line: 5, line_text: 'x', before: [], after: [] };
/** A comment on lines of a file: on the live files, or on the old side's revision. */
const on = (path: string, side: Side | null, rev = 'worktree', selector: Selector = { type: 'lines', ...anchor }): Partial<Comment> => ({
  target: { path, rev, side }, selector,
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

  it('shows folders with nothing listed in them, in folders with files or on their own', () => {
    const tree = fileTree(['src/A.kt', 'README.md'], (p) => p, ['src/empty', 'new/inner']);
    expect(allDirs(tree)).toEqual(['src', 'src/empty', 'new/inner']);
    const src = tree.kids[0];
    expect(isDir(src) && src.kids.map((k) => k.name)).toEqual(['A.kt', 'empty']);
  });

  it('puts folders with nothing listed where their files would be, with merged', () => {
    const tree = fileTree(['.env.example', 'build.gradle', 'debug.log', 'src/A.kt', 'src/z.kt'], (p) => p, ['node_modules', 'build', 'src/m'], true);
    expect(tree.kids.map((k) => k.name)).toEqual(['.env.example', 'build.gradle', 'build', 'debug.log', 'node_modules', 'src']);
    const src = tree.kids[5];
    expect(isDir(src) && src.kids.map((k) => k.name)).toEqual(['A.kt', 'm', 'z.kt']);
  });
});

describe('file operation paths', () => {
  it('moves a path, or one inside a moved folder, and nothing else', () => {
    expect(movedPath('a/b.txt', 'a/b.txt', 'c.txt')).toBe('c.txt');
    expect(movedPath('a/b/c.txt', 'a/b', 'x/y')).toBe('x/y/c.txt');
    expect(movedPath('a/bc.txt', 'a/b', 'x')).toBe('a/bc.txt');
    expect(parentOf('a/b/c.txt')).toBe('a/b');
    expect(parentOf('top.txt')).toBe('');
  });
});

// A file shown is compared with what /api/version says is on disk (review.FileVersion): by its hash
// whenever it was read, an HTML page over 2 MB too, and by its size only when it was too large to.
describe('a file on disk', () => {
  it('is known by its hash, or by its size when too large to read', () => {
    const fc = { path: 'p.html', rev: '', binary: false, text: null, editable: false };
    expect(diskHash({ ...fc, size: 5 << 20, too_large: true, hash: 'abc' })).toBe('abc');
    expect(diskHash({ ...fc, size: 65 << 20, too_large: true, hash: '' })).toBe('size:68157440');
    expect(diskHash({ ...fc, size: 3, too_large: false, hash: 'def' })).toBe('def');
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
      comment('line', { ...on('A.kt', 'new'), current_line: 5 }),
      comment('snapshot', { ...on('A.kt', null), current_line: 6 }),
      comment('oldline', { ...on('A.kt', 'old', 'r1'), current_line: 5 }),
      comment('staleold', { ...on('A.kt', 'old', 'r0'), current_line: 5 }),
      comment('outside', { ...on('A.kt', 'new'), current_line: 99 }),
      comment('outdated', { ...on('A.kt', 'new'), current_line: 5, outdated: true }),
      comment('file', { ...on('A.kt', null, 'worktree', { type: 'file' }), current_line: null }),
      comment('quote', { ...on('A.kt', null, 'worktree', { type: 'text-quote', exact: 'b', prefix: '', suffix: '', position: 0 }), current_line: 5 }),
      comment('renamed', { ...on('New.kt', 'new'), current_line: 5 }),
      comment('elsewhere', { ...on('Z.kt', 'new'), current_line: 1 }),
      comment('commit', { ...on('A.kt', null, 'r0'), current_line: 5 }),
    ];
    const p = placeComments(files, cs, { mode: 'branch', old_rev: 'r1', new_rev: 'worktree' }, rendered);
    expect(p.general.map((c) => c.id)).toEqual(['general']);
    expect(p.other.map((c) => c.id)).toEqual(['staleold', 'elsewhere', 'commit']);
    const a = p.files.get('A.kt')!;
    expect(a.lines.get('n:5')!.map((c) => c.id)).toEqual(['line']);
    expect(a.lines.get('n:6')).toBeUndefined(); // line 6 isn't on the page
    expect(a.lines.get('o:5')!.map((c) => c.id)).toEqual(['oldline']);
    expect(a.outside.map((c) => c.id)).toEqual(['snapshot', 'outside', 'outdated', 'file', 'quote']);
    expect(p.files.get('New.kt')!.lines.get('n:5')!.map((c) => c.id)).toEqual(['renamed']);
  });

  it('puts a comment on a commit on the side that shows that commit', () => {
    const cs = [comment('mine', { ...on('A.kt', null, 'c1'), current_line: 5 }), comment('old', { ...on('A.kt', 'old', 'c1'), current_line: 5 })];
    const p = placeComments(files, cs, { mode: 'commit', old_rev: 'c0', new_rev: 'c1' }, rendered);
    expect(p.files.get('A.kt')!.lines.get('n:5')!.map((c) => c.id)).toEqual(['mine', 'old']);
  });

  it('keeps comments on the live files off the new side of one commit, but not of a stack branch', () => {
    const cs = [comment('live', { ...on('A.kt', 'new'), current_line: 5 })];
    const commit = placeComments(files, cs, { mode: 'commit', old_rev: 'c0', new_rev: 'c1' }, rendered);
    expect(commit.other.map((c) => c.id)).toEqual(['live']);
    const stack = placeComments(files, cs, { mode: 'stack', old_rev: 'c0', new_rev: 'c1' }, rendered);
    expect(stack.files.get('A.kt')!.lines.get('n:5')!.map((c) => c.id)).toEqual(['live']);
    expect(sideFor('worktree', { mode: 'compare', old_rev: 'c0', new_rev: 'worktree' })).toBe('new');
    expect(sideFor('c9', { mode: 'commit', old_rev: 'c0', new_rev: 'c1' })).toBeNull();
  });

  it('puts threads of a file whose lines are not on the page above it', () => {
    const p = placeComments(files, [comment('x', { ...on('A.kt', 'new'), current_line: 5 })], { mode: 'branch', old_rev: 'r1', new_rev: 'worktree' }, () => false);
    expect(p.files.get('A.kt')!.outside.map((c) => c.id)).toEqual(['x']);
  });

  it('shows stack comments on their own branch only', () => {
    expect(visibleOn({ branch: null }, 'b')).toBe(true);
    expect(visibleOn({ branch: 'a' }, 'b')).toBe(false);
    expect(visibleOn({ branch: 'b' }, 'b')).toBe(true);
  });
});

describe('locations', () => {
  it('make requests for lines, ranges and files', () => {
    expect(placeRequest({ path: 'a', rev: 'worktree', side: null, kind: 'lines', line: 7, start_line: 5 })).toEqual({
      target: { path: 'a', rev: 'worktree', side: null }, selector: { type: 'lines', line: 7, start_line: 5 } });
    expect(placeRequest({ path: 'a', rev: 'worktree', side: 'new', kind: 'lines', line: 7, start_line: 7 }).selector).toEqual({ type: 'lines', line: 7 });
    expect(placeRequest({ path: 'p.png', rev: 'abc', side: null, kind: 'file' })).toEqual({
      target: { path: 'p.png', rev: 'abc', side: null }, selector: { type: 'file' } });
    // A picked element goes with what was picked: the server finds it in the source by that.
    expect(placeRequest({ path: 'i.html', rev: 'worktree', side: null, kind: 'element', css: 'body > p:nth-of-type(2)', tag: 'p', text: 'Hi' }).selector)
      .toEqual({ type: 'html-element', css: 'body > p:nth-of-type(2)', tag: 'p', text: 'Hi', picked: true });
  });

  it('make a comment where a reference is now', () => {
    const r = comment('r', { ...on('A.kt', 'new'), current_line: 9, current_start: 8 });
    expect(requestAt(r)).toEqual({ target: { path: 'A.kt', rev: 'worktree', side: 'new' }, selector: { type: 'lines', line: 9, start_line: 8 } });
    // A quote keeps the context that tells its occurrence apart, for the server to find it again.
    const q = comment('q', on('A.kt', null, 'worktree', { type: 'text-quote', exact: 'x', prefix: 'a ', suffix: ' b', position: 4 }));
    expect(requestAt(q).selector).toEqual({ type: 'text-quote', exact: 'x', prefix: 'a ', suffix: ' b', position: 4 });
    // An element brings what finds it again, not only the path it had.
    const fallback = { exact: 'Enter', prefix: '<p>', suffix: ' the bill', position: 40 };
    const e = comment('e', on('i.html', null, 'worktree', { type: 'html-element', css: 'body > p', tag: 'p', text: 'Enter the bill', fallback }));
    expect(requestAt(e).selector).toEqual({ type: 'html-element', css: 'body > p', tag: 'p', text: 'Enter the bill', fallback });
  });

  it('describe where they are', () => {
    expect(locText(comment('a', { ...on('A.kt', 'new'), current_line: 9, current_start: 8 }), '(file)')).toBe('A.kt:8–9');
    expect(locText(comment('a', on('A.png', null, 'worktree', { type: 'file' })), '(file)')).toBe('A.png (file)');
    expect(shortQuote('a  long\n quote that goes on and on and on and on and on')).toBe('a long quote that goes on and on and on…');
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

describe('unread answers', () => {
  const msg = (id: string, author = 'agent'): ChatMessage => ({ id, author, body: id, at: '' });
  const chat = [msg('m1', 'reviewer'), msg('a1'), msg('m2', 'reviewer'), msg('a2'), msg('a3')];
  it('counts the agent messages after the last one seen', () => {
    expect(lastAnswer(chat)).toBe('a3');
    expect(lastAnswer([msg('m1', 'reviewer')])).toBeNull();
    expect(unreadAnswers(chat, 'a3')).toBe(0);
    expect(unreadAnswers(chat, 'a1')).toBe(2);
    expect(unreadAnswers(chat, null)).toBe(3);
    expect(unreadAnswers([], null)).toBe(0);
  });
  it('counts every answer left once the one seen was archived, whatever the chat starts with', () => {
    // clean archived up to a2, the last answer seen; the reviewer asked again and a4 came.
    expect(unreadAnswers([msg('m3', 'reviewer'), msg('a4')], 'a2')).toBe(1);
    expect(unreadAnswers([msg('m3', 'reviewer')], 'a2')).toBe(0);
    expect(unreadAnswers([], 'a2')).toBe(0);
  });
  it('reads the count an older page kept', () => {
    expect(unreadAnswers(chat, 1)).toBe(2);
    expect(unreadAnswers(chat, 5)).toBe(0);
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
