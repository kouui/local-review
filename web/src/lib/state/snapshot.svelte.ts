// Snapshot mode: the files of the working tree or of any commit, and the one being viewed.
import { api } from '../api';
import type { Prefs } from '../prefs';
import type { FileContent, Revs, Tree } from '../types';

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
  private seq = 0;
  private fileSeq = 0;

  constructor(private readonly prefs: Prefs) {
    this.rev = prefs.get('snapRev', '');
    this.selected = prefs.get('snapFile', '') || null;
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
    this.fileError = null;
    void this.load();
  }

  async load(): Promise<void> {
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
    }
  }

  async open(path: string): Promise<void> {
    const seq = ++this.fileSeq;
    this.selected = path;
    this.prefs.set('snapFile', path);
    this.loadingFile = true;
    this.fileError = null;
    try {
      const content = await api.file(path, this.rev);
      if (seq !== this.fileSeq) return;
      this.content = content;
    } catch (e) {
      if (seq !== this.fileSeq) return;
      this.content = null;
      this.fileError = (e as Error).message;
    } finally {
      if (seq === this.fileSeq) this.loadingFile = false;
    }
  }
}
