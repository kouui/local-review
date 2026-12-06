// Snapshot mode: the files of the working tree or of any commit, the one being viewed, and where
// the comments about it sit in it.
import { api } from '../api';
import type { Prefs } from '../prefs';
import { WORKTREE, type Anchors, type FileContent, type Revs, type Tree } from '../types';

export class SnapshotStore {
  /** "" is the working tree; anything else is a revision (commit, branch, tag). */
  rev = $state('');
  tree = $state.raw<Tree | null>(null);
  treeError = $state<string | null>(null);
  loadingTree = $state(false);
  selected = $state<string | null>(null);
  content = $state.raw<FileContent | null>(null);
  fileError = $state<string | null>(null);
  loadingFile = $state(false);
  revs = $state.raw<Revs | null>(null);
  /** The comments about the file shown, placed in the content shown (same hash). */
  anchors = $state.raw<Anchors | null>(null);
  /** HTML files are shown rendered (the preview) rather than as source. */
  render = $state(true);
  /** The preview runs the page's own scripts. */
  pageJS = $state(true);
  private seq = 0;
  private fileSeq = 0;
  private anchorSeq = 0;

  /** The revision comments made here are about: the commit shown, or the live files. */
  commentRev = $derived(this.rev ? (this.tree?.commit ?? null) : WORKTREE);
  /**
   * The revision files and anchors are read at: the commit the tree was read from, not the name
   * again, so a branch that moves on doesn't show newer files than the tree and comment targets.
   */
  private get readRev(): string {
    return this.rev ? (this.tree?.commit ?? this.rev) : '';
  }
  /** The revision the preview serves: the commit the tree was read from, or the working tree. */
  previewRev = $derived(this.rev ? (this.tree?.commit ?? null) : WORKTREE);
  /** Comment forms belong to the revision they were opened on (see UiStore.openForm). */
  viewKey = $derived(`snap|${this.commentRev ?? ''}`);

  constructor(private readonly prefs: Prefs) {
    this.rev = prefs.get('snapRev', '');
    this.selected = prefs.get('snapFile', '') || null;
    this.render = prefs.get('snapRender', '1') !== '0';
    this.pageJS = prefs.get('snapJS', '1') !== '0';
  }

  setRender(on: boolean) {
    this.render = on;
    this.prefs.set('snapRender', on ? '1' : '0');
  }

  setPageJS(on: boolean) {
    this.pageJS = on;
    this.prefs.set('snapJS', on ? '1' : '0');
  }

  async loadRevs(): Promise<void> {
    try {
      this.revs = await api.revs();
    } catch {
      // The picker still takes typed revisions.
    }
  }

  setRev(rev: string) {
    this.rev = rev.trim();
    this.prefs.set('snapRev', this.rev);
    // What's on screen is another revision's file: drop it rather than show it under this label.
    this.content = null;
    this.anchors = null;
    this.fileError = null;
    void this.load();
  }

  /** Shows a revision ('' or 'worktree' for the working tree) and a file in it. */
  async goto(rev: string, path: string): Promise<void> {
    const want = rev === WORKTREE ? '' : rev;
    const here = want ? this.tree?.commit === want || this.rev === want : this.rev === '';
    if (!here) {
      this.rev = want;
      this.prefs.set('snapRev', want);
      this.content = null;
      this.anchors = null;
    }
    this.selected = path;
    this.prefs.set('snapFile', path);
    if (!here || !this.tree) await this.load();
    else if (this.content?.path !== path) await this.open(path);
  }

  /** Loads and file reads not finished yet (see settled). */
  private pending = new Set<Promise<void>>();

  private track(p: Promise<void>): Promise<void> {
    this.pending.add(p);
    void p.finally(() => this.pending.delete(p)).catch(() => {});
    return p;
  }

  /** Resolves once no load or file read is in flight, those started while waiting included. */
  async settled(): Promise<void> {
    while (this.pending.size) await Promise.allSettled([...this.pending]);
  }

  load(): Promise<void> {
    return this.track(this.loadTree());
  }

  open(path: string, withAnchors = true): Promise<void> {
    return this.track(this.openFile(path, withAnchors));
  }

  private async loadTree(): Promise<void> {
    const seq = ++this.seq;
    // A read still in flight is for the tree being replaced; its answer must not land here.
    this.fileSeq++;
    this.loadingFile = false;
    this.loadingTree = true;
    this.treeError = null;
    try {
      const tree = await api.tree(this.rev);
      if (seq !== this.seq) return;
      this.tree = tree;
    } catch (e) {
      if (seq !== this.seq) return;
      this.tree = null;
      this.treeError = (e as Error).message;
      return;
    } finally {
      if (seq === this.seq) this.loadingTree = false;
    }
    if (this.selected && this.tree.files.includes(this.selected)) await this.open(this.selected);
    else {
      // The file isn't in this revision: nothing is selected, instead of waiting for it forever.
      this.selected = null;
      this.prefs.set('snapFile', null);
      this.content = null;
      this.fileError = null;
      this.anchors = null;
    }
  }

  private async openFile(path: string, withAnchors: boolean): Promise<void> {
    const seq = ++this.fileSeq;
    if (this.selected !== path) this.anchors = null;
    this.selected = path;
    this.prefs.set('snapFile', path);
    this.loadingFile = true;
    this.fileError = null;
    try {
      const content = await api.file(path, this.readRev);
      if (seq !== this.fileSeq) return;
      this.content = content;
    } catch (e) {
      if (seq !== this.fileSeq) return;
      this.content = null;
      this.anchors = null;
      this.fileError = (e as Error).message;
      return;
    } finally {
      if (seq === this.fileSeq) this.loadingFile = false;
    }
    if (withAnchors) await this.loadAnchors();
  }

  /**
   * Asks the server where the comments about the file shown are in it. They are worked out
   * against the file as it is now: when that isn't the content on screen (the agent edited it),
   * the file is read again first, so lines and threads always match.
   */
  async loadAnchors(retry = true): Promise<void> {
    const c = this.content;
    if (!c) return;
    const seq = ++this.anchorSeq;
    let a: Anchors;
    try {
      a = await api.anchors(c.path, this.readRev);
    } catch {
      if (seq === this.anchorSeq && this.content === c) this.anchors = null;
      return;
    }
    if (seq !== this.anchorSeq || this.content !== c) return;
    if (a.hash !== c.hash && retry) {
      await this.open(c.path, false);
      if (this.content && this.content.path === c.path) await this.loadAnchors(false);
      return;
    }
    this.anchors = a;
  }
}
