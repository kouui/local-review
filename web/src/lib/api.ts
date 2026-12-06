// The server's HTTP API. The page is served at /w/<id>/ and each worktree's API sits under that
// prefix; POSTs carry X-Local-Review: 1 (the server refuses them otherwise).
import type {
  Anchors, ChatMessage, Comment, CommentsPayload, Commit, DiffView, FileContent, Meta, ReviewRecord, Revs, Tree, Worktree,
} from './types';

export class ApiError extends Error {}

/** The /w/<id> prefix of the page, or "" when served without one. */
export function basePath(pathname: string): string {
  return (pathname.match(/^\/w\/[^/]+/) || [''])[0];
}

async function call<T>(path: string, body?: unknown, prefix = basePath(location.pathname)): Promise<T> {
  const opts: RequestInit = body === undefined ? {} : {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Local-Review': '1' },
    body: JSON.stringify(body),
  };
  const r = await fetch(prefix + path, opts);
  let j: unknown;
  try {
    j = await r.json();
  } catch {
    throw new ApiError(r.statusText || `HTTP ${r.status}`);
  }
  if (!r.ok) throw new ApiError((j as { error?: string }).error || r.statusText);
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
  version: () => call<{ v: number; watching: boolean }>('/api/version'),
  tree: (rev: string) => call<Tree>(`/api/tree?${qs({ rev })}`),
  file: (path: string, rev: string) => call<FileContent>(`/api/file?${qs({ path, rev })}`),
  anchors: (path: string, rev: string) => call<Anchors>(`/api/anchors?${qs({ path, rev })}`),
  revs: () => call<Revs>('/api/revs'),
  addComment: (data: Record<string, unknown>) => call<Comment>('/api/comments', data),
  updateComment: (id: string, action: 'edit' | 'delete' | 'reply' | 'status', data: Record<string, unknown>) =>
    call<Comment>(`/api/comments/${encodeURIComponent(id)}/${action}`, data),
  chat: (data: Record<string, unknown>) => call<ChatMessage>('/api/chat', data),
  submit: (summary = '') => call<ReviewRecord>('/api/submit', { summary }),
};
