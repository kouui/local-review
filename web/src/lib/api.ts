// The server's HTTP API. The page is served at /w/<id>/ and each worktree's API sits under that
// prefix; POSTs carry X-Local-Review: 1 (the server refuses them otherwise).
import type {
  Anchors, ArchivePayload, ChatMessage, Comment, CommentsPayload, Commit, DiffView, DirListing, FileContent, Meta, ReviewRecord, Revs, TrashItem,
  Tree, Version, Worktree,
} from './types';

/** A failed call: the server's message, its HTTP status and the rest of its answer. */
export class ApiError extends Error {
  constructor(message: string, readonly status = 0, readonly body: Record<string, unknown> = {}) {
    super(message);
  }
}

/** The /w/<id> prefix of the page, or "" when served without one. */
export function basePath(pathname: string): string {
  return (pathname.match(/^\/w\/[^/]+/) || [''])[0];
}

async function call<T>(path: string, body?: unknown, prefix = basePath(location.pathname), method = 'POST',
  headers: Record<string, string> = {}): Promise<T> {
  const opts: RequestInit = body === undefined ? {} : {
    method,
    headers: { 'Content-Type': 'application/json', 'X-Local-Review': '1', ...headers },
    body: JSON.stringify(body),
  };
  const r = await fetch(prefix + path, opts);
  let j: unknown;
  try {
    j = await r.json();
  } catch {
    throw new ApiError(r.statusText || `HTTP ${r.status}`, r.status);
  }
  if (!r.ok) throw new ApiError((j as { error?: string }).error || r.statusText, r.status, j as Record<string, unknown>);
  return j as T;
}

const qs = (params: Record<string, string | undefined>) => {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v !== undefined) q.set(k, v);
  return q.toString();
};

/** "Show ignored files": the query parameter, and the body field, that ask for files git ignores. */
const ig = (on: boolean) => (on ? '1' : undefined);
const igBody = (on: boolean) => (on ? { ignored: true } : {});

export const api = {
  meta: () => call<Meta>('/api/meta'),
  worktrees: () => call<Worktree[]>('/api/worktrees', undefined, ''),
  diff: (params: Record<string, string | undefined>) => call<DiffView>(`/api/diff?${qs(params)}`),
  commits: (base: string) => call<{ commits: Commit[] }>(`/api/commits?${qs({ base })}`),
  comments: () => call<CommentsPayload>('/api/comments'),
  /** archive.json: what each `local-review clean` archived, read-only. */
  archive: () => call<ArchivePayload>('/api/archive'),
  version: (params: { tree?: string; path?: string; ignored?: string } = {}) => {
    const q = qs(params);
    return call<Version>(`/api/version${q ? `?${q}` : ''}`);
  },
  /**
   * The Snapshot view's reads and writes take ignored: true to see and work on the files git
   * ignores ("show ignored files"); .git and secret-looking files are refused either way.
   */
  tree: (rev: string, ignored = false) => call<Tree>(`/api/tree?${qs({ rev, ignored: ig(ignored) })}`),
  /** One working-tree folder's entries: how a folder git ignores is listed once it is opened. */
  dir: (path: string, ignored = false) => call<DirListing>(`/api/dir?${qs({ path, ignored: ig(ignored) })}`),
  file: (path: string, rev: string, ignored = false) => call<FileContent>(`/api/file?${qs({ path, rev, ignored: ig(ignored) })}`),
  /**
   * The URL that downloads a file of the tree as it is, or a folder as a zip of what the tree
   * lists in it ("" for the top of the tree), at rev ("" for the working tree).
   */
  downloadUrl: (path: string, rev: string, ignored = false) =>
    `${basePath(location.pathname)}/api/download?${qs({ path: path || undefined, rev: rev || undefined, ignored: ig(ignored) })}`,
  anchors: (path: string, rev: string, ignored = false) => call<Anchors>(`/api/anchors?${qs({ path, rev, ignored: ig(ignored) })}`),
  revs: () => call<Revs>('/api/revs'),
  addComment: (data: Record<string, unknown>) => call<Comment>('/api/comments', data),
  updateComment: (id: string, action: 'edit' | 'delete' | 'reply' | 'status', data: Record<string, unknown>) =>
    call<Comment>(`/api/comments/${encodeURIComponent(id)}/${action}`, data),
  chat: (data: Record<string, unknown>) => call<ChatMessage>('/api/chat', data),
  submit: (summary = '') => call<ReviewRecord>('/api/submit', { summary }),
  /** Saves a working-tree file if it still has the hash it was opened with ('*': whatever it has). */
  save: (path: string, text: string, ifMatch: string, ignored = false) =>
    call<FileContent>('/api/file', { path, text, ...igBody(ignored) }, undefined, 'PUT', { 'If-Match': ifMatch }),
  createFile: (path: string, text = '', ignored = false) => call<{ path: string }>('/api/fs/create', { path, text, ...igBody(ignored) }),
  mkdir: (path: string, ignored = false) => call<{ path: string }>('/api/fs/mkdir', { path, ...igBody(ignored) }),
  rename: (from: string, to: string, ignored = false) => call<{ path: string }>('/api/fs/rename', { from, to, ...igBody(ignored) }),
  /** With rename, a taken name gets " (copy)" instead of failing. */
  copy: (from: string, to: string, rename = false, ignored = false) =>
    call<{ path: string }>('/api/fs/copy', { from, to, rename, ...igBody(ignored) }),
  remove: (path: string, ignored = false) => call<TrashItem>('/api/fs/delete', { path, ...igBody(ignored) }),
  restore: (id: string, ignored = false) => call<TrashItem>('/api/fs/restore', { id, ...igBody(ignored) }),
  trash: () => call<{ items: TrashItem[] }>('/api/fs/trash'),
};
