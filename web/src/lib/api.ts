// The server's HTTP API. The page is served at /w/<id>/ and each worktree's API sits under that
// prefix; POSTs carry X-Local-Review: 1 (the server refuses them otherwise).
import type {
  Anchors, ArchivePayload, ChatMessage, Comment, CommentsPayload, Commit, DiffView, FileContent, Meta, ReviewRecord, Revs, TrashItem, Tree,
  Version, Worktree,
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

export const api = {
  meta: () => call<Meta>('/api/meta'),
  worktrees: () => call<Worktree[]>('/api/worktrees', undefined, ''),
  diff: (params: Record<string, string | undefined>) => call<DiffView>(`/api/diff?${qs(params)}`),
  commits: (base: string) => call<{ commits: Commit[] }>(`/api/commits?${qs({ base })}`),
  comments: () => call<CommentsPayload>('/api/comments'),
  /** archive.json: what each `local-review clean` archived, read-only. */
  archive: () => call<ArchivePayload>('/api/archive'),
  version: (params: { tree?: string; path?: string } = {}) => {
    const q = qs(params);
    return call<Version>(`/api/version${q ? `?${q}` : ''}`);
  },
  tree: (rev: string) => call<Tree>(`/api/tree?${qs({ rev })}`),
  file: (path: string, rev: string) => call<FileContent>(`/api/file?${qs({ path, rev })}`),
  anchors: (path: string, rev: string) => call<Anchors>(`/api/anchors?${qs({ path, rev })}`),
  revs: () => call<Revs>('/api/revs'),
  addComment: (data: Record<string, unknown>) => call<Comment>('/api/comments', data),
  updateComment: (id: string, action: 'edit' | 'delete' | 'reply' | 'status', data: Record<string, unknown>) =>
    call<Comment>(`/api/comments/${encodeURIComponent(id)}/${action}`, data),
  chat: (data: Record<string, unknown>) => call<ChatMessage>('/api/chat', data),
  submit: (summary = '') => call<ReviewRecord>('/api/submit', { summary }),
  /** Saves a working-tree file if it still has the hash it was opened with ('*': whatever it has). */
  save: (path: string, text: string, ifMatch: string) =>
    call<FileContent>('/api/file', { path, text }, undefined, 'PUT', { 'If-Match': ifMatch }),
  createFile: (path: string, text = '') => call<{ path: string }>('/api/fs/create', { path, text }),
  mkdir: (path: string) => call<{ path: string }>('/api/fs/mkdir', { path }),
  rename: (from: string, to: string) => call<{ path: string }>('/api/fs/rename', { from, to }),
  /** With rename, a taken name gets " (copy)" instead of failing. */
  copy: (from: string, to: string, rename = false) => call<{ path: string }>('/api/fs/copy', { from, to, rename }),
  remove: (path: string) => call<TrashItem>('/api/fs/delete', { path }),
  restore: (id: string) => call<TrashItem>('/api/fs/restore', { id }),
  trash: () => call<{ items: TrashItem[] }>('/api/fs/trash'),
};
