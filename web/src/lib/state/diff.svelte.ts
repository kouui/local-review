// The diff being reviewed: which view (mode, base, commit, stack branch, compared commit), its
// options, the files the server returned, and per-file state (collapsed, loaded, whitespace).
import { SvelteMap } from 'svelte/reactivity';
import { api } from '../api';
import { kindOf, kindsPresent, sortByKind } from '../kinds';
import type { Prefs } from '../prefs';
import type { Commit, DiffMode, DiffView, FileDiff, Kind, Meta } from '../types';

/** Files with more changed lines than this wait for a click before they render. */
export const LARGE = 1500;

const MODES: DiffMode[] = ['branch', 'commit', 'stack', 'since', 'working', 'compare'];

export interface FileUi {
  collapsed: boolean;
  /** A large file the reviewer asked to render anyway. */
  loaded: boolean;
  /** Re-fetching after a whitespace toggle. */
  busy: boolean;
}

export type Notice = { kind: 'error'; text: string } | { kind: 'no-commits' } | { kind: 'need-rev' } | null;

export class DiffStore {
  mode = $state<DiffMode>('branch');
  base = $state('');
  context = $state('3');
  ws = $state(false);
  commit = $state('');
  stackBranch = $state('');
  compareRev = $state('');
  /** 'all' or a kind; it only applies while the view has more than one kind. */
  kindPref = $state<'all' | Kind>('all');

  /** The commits the branch adds to the base, oldest first; null until fetched. */
  commits = $state.raw<Commit[] | null>(null);
  view = $state.raw<DiffView | null>(null);
  loading = $state(false);
  notice = $state.raw<Notice>(null);
  /** Per-file "hide whitespace", overriding the global option for that file. Keyed by path. */
  wsOverride = new SvelteMap<string, boolean>();
  fileUi = $state<Record<string, FileUi>>({});
  viewed = $state<Record<string, boolean>>({});
  private seq = 0;

  kinds = $derived(this.view ? kindsPresent(this.view.files) : []);
  split = $derived(this.kinds.length > 1);
  kind = $derived<'all' | Kind>(this.split && this.kindPref !== 'all' && this.kinds.includes(this.kindPref) ? this.kindPref : 'all');
  shownFiles = $derived(this.view ? this.view.files.filter((f) => this.kind === 'all' || kindOf(f) === this.kind) : []);

  constructor(private readonly meta: Meta, private readonly prefs: Prefs) {
    const saved = prefs.get('mode', meta.mode === 'stack' ? 'stack' : 'branch') as DiffMode;
    this.mode = MODES.includes(saved) && (saved !== 'stack' || meta.stack) ? saved : 'branch';
    this.base = prefs.get('base', meta.base);
    this.context = prefs.get('context', '3');
    this.ws = prefs.get('ws', '0') === '1';
    this.commit = prefs.get('commit', '');
    this.compareRev = prefs.get('compareRev', '');
    this.kindPref = prefs.get('kind', 'all') as 'all' | Kind;
    if (meta.stack) {
      const saved = prefs.get('stackBranch', '');
      const onStack = meta.stack.some((p) => p.branch === meta.branch);
      this.stackBranch = meta.stack.some((p) => p.branch === saved) ? saved : onStack ? meta.branch : meta.stack[0].branch;
    }
  }

  setMode(mode: DiffMode) {
    // Choosing the mode already shown changes nothing (the refresh button reloads it).
    if (mode === this.mode) return;
    this.mode = mode;
    this.prefs.set('mode', mode);
    void this.load();
  }

  setBase(base: string) {
    this.base = base.trim();
    this.prefs.set('base', this.base);
    this.commits = null;
    void this.load();
  }

  setContext(context: string) {
    this.context = context;
    this.prefs.set('context', context);
    void this.load();
  }

  setWs(on: boolean) {
    this.ws = on;
    this.prefs.set('ws', on ? '1' : '0');
    this.wsOverride.clear();
    void this.load();
  }

  setCommit(sha: string) {
    this.commit = sha;
    this.prefs.set('commit', sha);
    void this.load();
  }

  setStackBranch(branch: string) {
    this.stackBranch = branch;
    this.prefs.set('stackBranch', branch);
    void this.load();
  }

  setCompareRev(rev: string) {
    this.compareRev = rev.trim();
    this.prefs.set('compareRev', this.compareRev);
    void this.load();
  }

  setKind(kind: 'all' | Kind) {
    this.kindPref = kind;
    this.prefs.set('kind', kind);
  }

  /** Moves the commit picker by delta (clamped) and reloads, in the one-commit view. */
  stepCommit(delta: number) {
    if (this.mode !== 'commit' || !this.commits?.length) return;
    const cur = this.commits.findIndex((c) => c.sha === this.commit);
    const next = Math.max(0, Math.min(this.commits.length - 1, cur + delta));
    if (next === cur) return;
    this.setCommit(this.commits[next].sha);
  }

  /** The branch the comments of this view belong to: the stack branch in the stack view. */
  reviewBranch = $derived(this.view && this.view.mode === 'stack' ? this.view.branch : null);

  /**
   * Which code the view's line numbers refer to: the mode, the stack branch and the old side.
   * A comment form belongs to the view it was opened in. (Not new_tree: the working-tree
   * snapshot changes on every reload of the same view.)
   */
  viewKey = $derived(this.view ? `${this.view.mode}|${this.view.branch ?? ''}|${this.view.old_rev}` : '');

  /** The branch whose code the view shows. */
  get shownBranch(): string {
    return this.mode === 'stack' ? this.stackBranch : this.meta.branch;
  }

  private params(ignoreWs: boolean): Record<string, string | undefined> {
    const q: Record<string, string | undefined> = {
      mode: this.mode, base: this.base, context: this.context, ws: ignoreWs ? '1' : '0',
    };
    if (this.mode === 'stack') q.branch = this.stackBranch;
    if (this.mode === 'commit') q.rev = this.commit;
    if (this.mode === 'compare') q.rev = this.compareRev;
    return q;
  }

  ignoresWs(f: FileDiff): boolean {
    return this.wsOverride.get(f.path) ?? this.ws;
  }

  isViewed(f: FileDiff): boolean {
    return this.viewed[f.path] ?? false;
  }

  setViewed(f: FileDiff, on: boolean) {
    this.prefs.set(`viewed:${f.path}`, on ? f.hash : null);
    this.viewed[f.path] = on;
    this.ui(f).collapsed = on;
  }

  ui(f: FileDiff): FileUi {
    return (this.fileUi[f.path] ??= { collapsed: false, loaded: false, busy: false });
  }

  /** Whether a file's lines are on the page (not collapsed, not waiting to be loaded). */
  rendered(f: FileDiff): boolean {
    const u = this.fileUi[f.path];
    return !!u && !u.collapsed && !f.binary && f.hunks.length > 0 && (u.loaded || f.additions + f.deletions <= LARGE);
  }

  private async ensureCommits(): Promise<boolean> {
    if (!this.commits) {
      const { commits } = await api.commits(this.base);
      this.commits = commits;
      if (!commits.some((c) => c.sha === this.commit)) this.commit = commits[0]?.sha ?? '';
    }
    return this.commits.length > 0;
  }

  private current: Promise<void> | null = null;

  /** Loads the view for the current settings; a newer load supersedes an older one. */
  load(): Promise<void> {
    const p = this.run();
    this.current = p;
    return p;
  }

  /** Resolves once the latest load (and any that superseded it while waiting) has finished. */
  async settled(): Promise<void> {
    for (let p = this.current; p; p = this.current) {
      await p;
      if (p === this.current) return;
    }
  }

  private async run(): Promise<void> {
    const seq = ++this.seq;
    this.loading = true;
    this.notice = null;
    try {
      if (this.mode === 'commit' && !(await this.ensureCommits())) {
        if (seq !== this.seq) return;
        this.view = null;
        this.notice = { kind: 'no-commits' };
        return;
      }
      if (this.mode === 'compare' && !this.compareRev) {
        this.view = null;
        this.notice = { kind: 'need-rev' };
        return;
      }
      const view = await api.diff(this.params(this.ws));
      if (seq !== this.seq) return;
      view.files = sortByKind(view.files);
      const fileUi: Record<string, FileUi> = {};
      const viewed: Record<string, boolean> = {};
      for (const f of view.files) {
        viewed[f.path] = this.prefs.get(`viewed:${f.path}`, '') === f.hash;
        fileUi[f.path] = { collapsed: viewed[f.path], loaded: false, busy: false };
      }
      this.fileUi = fileUi;
      this.viewed = viewed;
      this.view = view;
    } catch (e) {
      if (seq !== this.seq) return;
      this.view = null;
      this.notice = { kind: 'error', text: (e as Error).message };
      return;
    } finally {
      if (seq === this.seq) this.loading = false;
    }
    // Re-apply per-file whitespace settings that differ from the global one.
    for (const f of this.view.files) {
      if (this.wsOverride.has(f.path) && this.wsOverride.get(f.path) !== this.ws) await this.refetchFile(f.path);
    }
  }

  toggleWs(f: FileDiff) {
    this.wsOverride.set(f.path, !this.ignoresWs(f));
    void this.refetchFile(f.path);
  }

  /**
   * Re-diffs one file with its whitespace setting and swaps it in. It diffs the trees this view
   * was built from: no fresh working-tree snapshot, which is slow in a big repo, and the file stays
   * consistent with the rest of the page.
   */
  async refetchFile(path: string): Promise<void> {
    const view = this.view;
    const f = view?.files.find((x) => x.path === path);
    if (!view || !f) return;
    const ignore = this.ignoresWs(f);
    const q = this.params(ignore);
    q.path = f.new_path || f.path;
    if (f.old_path && f.old_path !== f.new_path) q.old_path = f.old_path;
    q.old_rev = view.old_rev;
    q.new_tree = view.new_tree;
    q.new_rev = view.new_rev;
    const u = this.ui(f);
    u.busy = true;
    try {
      const res = await api.diff(q);
      if (this.view !== view) return;
      // With -w a file whose every change is whitespace drops out of the diff entirely.
      const next: FileDiff = res.files[0] || { ...f, hunks: [], additions: 0, deletions: 0 };
      const merged: FileDiff = { ...next, kind: f.kind, test: f.test, hash: f.hash, wsOnly: !res.files.length && ignore };
      this.view = { ...view, files: view.files.map((x) => (x === f ? merged : x)) };
    } finally {
      u.busy = false;
    }
  }
}
