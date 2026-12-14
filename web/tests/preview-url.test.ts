import { describe, expect, it } from 'vitest';
import { previewFile, previewRoot, worktreeId } from '../src/lib/previewUrl';
import { WORKTREE } from '../src/lib/types';

const meta = { preview: 'http://127.0.0.1:7401', preview_nojs: 'http://127.0.0.1:7402', preview_ignored: 'worktree+k3y' };

describe('preview URLs', () => {
  it('name the worktree of the page', () => {
    expect(worktreeId('/w/tipcalc/')).toBe('tipcalc');
    expect(worktreeId('/w/tip%20calc')).toBe('tip%20calc');
  });

  it('serve a revision with scripts or without, each on its own origin', () => {
    expect(previewRoot(meta, WORKTREE, true, false, 'wt')).toBe('http://127.0.0.1:7401/wt/worktree/js/');
    expect(previewRoot(meta, 'abc123', false, false, 'wt')).toBe('http://127.0.0.1:7402/wt/abc123/nojs/');
  });

  it('serve the files git ignores only in the working tree, while they are shown', () => {
    expect(previewRoot(meta, WORKTREE, false, true, 'wt')).toBe('http://127.0.0.1:7402/wt/worktree+k3y/nojs/');
    expect(previewRoot(meta, 'abc123', false, true, 'wt')).toBe('http://127.0.0.1:7402/wt/abc123/nojs/');
    expect(previewRoot({ ...meta, preview_ignored: undefined }, WORKTREE, false, true, 'wt')).toBe('http://127.0.0.1:7402/wt/worktree/nojs/');
  });

  it('are none without a revision or a preview', () => {
    expect(previewRoot(meta, null, true, false, 'wt')).toBe('');
    expect(previewRoot({ ...meta, preview_nojs: '' }, WORKTREE, false, false, 'wt')).toBe('');
    expect(previewFile('', 'a.png')).toBe('');
  });

  it('encode each segment of a path', () => {
    expect(previewFile('http://o/wt/worktree/nojs/', 'img/a b#?.png')).toBe('http://o/wt/worktree/nojs/img/a%20b%23%3F.png');
  });
});
