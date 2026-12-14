// URLs of the preview server (internal/preview), which serves the files of the worktrees raw:
// /<worktree id>/<rev>/<js|nojs>/<path>, on an origin of its own for each mode. The HTML preview
// frames pages from it; the Snapshot view's image viewer loads images from it.
import { basePath } from './api';
import { WORKTREE, type Meta } from './types';

/** The worktree of this page, as the preview's URLs name it. */
export function worktreeId(pathname = location.pathname): string {
  return basePath(pathname).replace(/^\/w\//, '');
}

/**
 * Where the preview serves the files of a revision (a commit sha, or WORKTREE), with the page's
 * own scripts or without them: "" while there is no revision yet, or no preview. The working tree
 * is served with the files git ignores only while they are shown (ignored), under a revision
 * whose key only the UI is told (Meta.preview_ignored).
 */
export function previewRoot(meta: Pick<Meta, 'preview' | 'preview_nojs' | 'preview_ignored'>, rev: string | null,
  js: boolean, ignored: boolean, worktree = worktreeId()): string {
  const origin = js ? meta.preview : meta.preview_nojs;
  const r = rev === WORKTREE && ignored && meta.preview_ignored ? meta.preview_ignored : rev;
  return r && origin ? `${origin}/${worktree}/${r}/${js ? 'js' : 'nojs'}/` : '';
}

/** A file's URL under a root of previewRoot ("" without one), each segment of its path encoded. */
export function previewFile(root: string, path: string): string {
  return root && root + path.split('/').map(encodeURIComponent).join('/');
}

/** The largest file the preview serves (review.MaxRawSize). */
export const MAX_RAW_SIZE = 64 << 20;

/** Whether the Snapshot view shows a file as an image: by its extension, in any case. */
export function isImage(path: string | null | undefined): boolean {
  return !!path && /\.(png|jpe?g|gif|webp|avif|ico|bmp|svg)$/i.test(path);
}
