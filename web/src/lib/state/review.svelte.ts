// Comments, submitted reviews and the chat, kept in step with the server by polling its state
// version once a second. Unchanged comments and messages keep their object identity across
// reloads, so only the threads that actually changed re-render.
import { api } from '../api';
import type { ChatMessage, Comment, ReviewRecord, Version } from '../types';

/** Reuses each old item that is unchanged in the new list (same id, same JSON). */
export function reconcile<T extends { id: string }>(old: T[], next: T[]): T[] {
  const byId = new Map(old.map((x) => [x.id, x]));
  let same = old.length === next.length;
  const out = next.map((x, i) => {
    const prev = byId.get(x.id);
    if (prev && JSON.stringify(prev) === JSON.stringify(x)) {
      if (old[i] !== prev) same = false;
      return prev;
    }
    same = false;
    return x;
  });
  return same ? old : out;
}

/** The id of the agent's last message in the chat, or null when it has none. */
export function lastAnswer(chat: ChatMessage[]): string | null {
  for (let i = chat.length - 1; i >= 0; i--) if (chat[i].author !== 'reviewer') return chat[i].id;
  return null;
}

/**
 * How many of the agent's messages came after the last one the reviewer saw. seen is that one's
 * id (null: none yet), or, as a page that counted them kept it, how many they had seen. An id no
 * longer in the chat went to the archive with all before it (`local-review clean`), so every
 * answer still there is newer. A count can't tell that, which is why the page now keeps the id.
 */
export function unreadAnswers(chat: ChatMessage[], seen: string | number | null): number {
  const answers = chat.filter((m) => m.author !== 'reviewer');
  if (typeof seen === 'number') return Math.max(0, answers.length - seen);
  return answers.length - 1 - (seen === null ? -1 : answers.findIndex((m) => m.id === seen));
}

/** What the agent can change in a thread; a chat-only change doesn't count. */
const threadsKey = (cs: Comment[]) => JSON.stringify(cs.map((c) => [c.id, c.status, c.replies.length]));

export class ReviewStore {
  comments = $state.raw<Comment[]>([]);
  reviews = $state.raw<ReviewRecord[]>([]);
  chat = $state.raw<ChatMessage[]>([]);
  chatWorking = $state<string | null>(null);
  watching = $state(false);
  version: number | null = null;
  /** Called when a poll finds the threads changed (the agent replied, say). */
  onThreadsChanged: (() => void) | null = null;
  /**
   * What else each poll asks about (the Snapshot view's files on disk, see
   * SnapshotStore.versionQuery), and what to do with the answer.
   */
  pollAlso: (() => { params: { tree?: string; path?: string }; done: (v: Version) => void } | null) | null = null;
  private timer: ReturnType<typeof setInterval> | null = null;

  drafts = $derived(this.comments.filter((c) => c.status === 'draft').length);

  async load(fromPoll = false): Promise<void> {
    const j = await api.comments();
    const changed = this.version !== null && j.v !== this.version && threadsKey(j.comments) !== threadsKey(this.comments);
    this.version = j.v;
    this.comments = reconcile(this.comments, j.comments);
    this.reviews = reconcile(this.reviews, j.reviews);
    this.chat = reconcile(this.chat, j.chat || []);
    this.chatWorking = j.chat_working;
    this.watching = !!j.watching;
    if (fromPoll && changed) this.onThreadsChanged?.();
  }

  /** The state version is the state file's mtime: a stat per poll until something changes. */
  async poll(): Promise<void> {
    try {
      const also = this.pollAlso?.() ?? null;
      const j = await api.version(also?.params);
      also?.done(j);
      const { v, watching } = j;
      if (v !== this.version) await this.load(true);
      else this.watching = !!watching;
    } catch {
      // The server stopped: keep the page as it is.
    }
  }

  startPolling(ms = 1000) {
    this.stopPolling();
    this.timer = setInterval(() => void this.poll(), ms);
  }

  stopPolling() {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }

  async addComment(data: Record<string, unknown>) {
    await api.addComment(data);
    await this.load();
  }

  async reply(id: string, body: string) {
    await api.updateComment(id, 'reply', { body });
    await this.load();
  }

  async setStatus(id: string, status: 'resolved' | 'open') {
    await api.updateComment(id, 'status', { status });
    await this.load();
  }

  async edit(id: string, body: string) {
    await api.updateComment(id, 'edit', { body });
    await this.load();
  }

  async remove(id: string) {
    await api.updateComment(id, 'delete', {});
    await this.load();
  }

  async submit() {
    await api.submit('');
    await this.load();
  }

  async sendChat(data: Record<string, unknown>) {
    await api.chat(data);
    await this.load();
  }
}
