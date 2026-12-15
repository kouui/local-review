// Snapshot mode: the files of the working tree or of any commit, the one being viewed, and where
// the comments about it sit in it. In the working tree, also the file operations, the file open
// in the editor, whether files changed on disk since they were read, and "show ignored files":
// the files git ignores listed too (muted), and the folders it ignores as a whole listed closed
// and read one at a time when opened.
import { api, ApiError } from '../api';
import type { Prefs } from '../prefs';
import { WORKTREE, type Anchors, type DirListing, type FileContent, type Revs, type TrashItem, type Tree, type Version } from '../types';

/**
 * The file open in the editor. hash is the file's when it was read or last saved (a save sends it
 * as If-Match); text is what is in the editor, saved what was last read or saved. A file with
 * \r\n line endings is edited with \n (a textarea's own) and saved with \r\n again.
 */
export interface Editing {
  path: string;
  hash: string;
  text: string;
  saved: string;
  crlf: boolean;
}

/**
 * What /api/version says a file on disk is (review.FileVersion), for a content read: its hash, or its
 * size when it was too large to read (an HTML page over 64 MB, any other file over 2 MB).
 */
export function diskHash(c: FileContent): string {
  return c.hash || `size:${c.size}`;
}

/** The parent folder of a path ("" at the top). */
export function parentOf(path: string): string {
  const i = path.lastIndexOf('/');
  return i < 0 ? '' : path.slice(0, i);
}

/** The folders a path is in, the outermost first. */
export function foldersOf(path: string): string[] {
  const out: string[] = [];
  for (let i = path.indexOf('/'); i >= 0; i = path.indexOf('/', i + 1)) out.push(path.slice(0, i));
  return out;
}

/** A path with from (or the folder from) replaced by to; other paths as they are. */
export function movedPath(path: string, from: string, to: string): string {
  if (path === from) return to;
  return path.startsWith(`${from}/`) ? to + path.slice(from.length) : path;
}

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
  /** HTML files (the preview) and SVGs are shown rendered rather than as source. */
  render = $state(true);
  /** The preview runs the page's own scripts. */
  pageJS = $state(true);
  /** "Show ignored files": the working tree's files git ignores are listed, read and written too. */
  showIgnored = $state(false);
  /** The folders git ignores that are open (not kept: they start closed), and what each holds. */
  openDirs = $state.raw<Set<string>>(new Set());
  dirs = $state.raw<Map<string, DirListing | { error: string } | null>>(new Map());
  /** The file in the editor (it stays there while other files are viewed), or null. */
  editing = $state<Editing | null>(null);
  dirty = $derived(!!this.editing && this.editing.text !== this.editing.saved);
  /** The editor whose save is in flight: busy only while it is still the one open. */
  private savingFor = $state.raw<Editing | null>(null);
  saving = $derived(!!this.savingFor && this.savingFor === this.editing);
  saveError = $state<string | null>(null);
  /** A save found the file changed on disk: its hash there now. */
  conflict = $state<{ hash: string } | null>(null);
  /** What the last poll saw on disk: the working tree's version, and the file shown's hash. */
  diskTree = $state<string | null>(null);
  diskFile = $state.raw<{ path: string; hash: string } | null>(null);
  /** A file or folder copied, to paste. */
  clipboard = $state<string | null>(null);
  trash = $state.raw<TrashItem[]>([]);
  /** Called when a file operation may have moved comments (a save, a rename, a restore). */
  onCommentsMoved: (() => void) | null = null;
  private seq = 0;
  private fileSeq = 0;
  private anchorSeq = 0;
  /** Bumped whenever the page reads or changes files: a poll from before then is stale. */
  private epoch = 0;

  /** File operations and the editor are for the working tree only. */
  get writable(): boolean {
    return this.rev === '';
  }
  /** The files on disk are no longer the ones listed. */
  treeChanged = $derived(this.rev === '' && !!this.diskTree && !!this.tree?.version && this.diskTree !== this.tree.version);
  /** The file shown (or in the editor) is no longer the one on disk. */
  fileChanged = $derived.by(() => {
    const d = this.diskFile;
    if (this.rev !== '' || !d || d.path !== this.selected) return false;
    if (this.editing?.path === d.path) return d.hash !== this.editing.hash;
    const c = this.content;
    if (!c || c.path !== d.path) return false;
    return d.hash !== diskHash(c);
  });

  /** The revision comments made here are about: the commit shown, or the live files. */
  commentRev = $derived(this.rev ? (this.tree?.commit ?? null) : WORKTREE);
  /**
   * The revision files and anchors are read at: the commit the tree was read from, not the name
   * again, so a branch that moves on doesn't show newer files than the tree and comment targets.
   */
  private get readRev(): string {
    return this.rev ? (this.tree?.commit ?? this.rev) : '';
  }
  /** The URL that downloads a file or folder ("" the top) as the tree lists it now (see api.downloadUrl). */
  downloadUrl(path: string): string {
    return api.downloadUrl(path, this.readRev, this.ig);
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
    this.showIgnored = prefs.get('snapIgnored', '0') === '1';
  }

  /** Ignored files are asked for: shown, and in the working tree. */
  get ig(): boolean {
    return this.showIgnored && this.rev === '';
  }

  /** The files git ignores (shown) and the folders it ignores as a whole. */
  private ignoredFiles = $derived(new Set(this.ig ? (this.tree?.ignored ?? []) : []));
  ignoredDirs = $derived(new Set(this.ig ? (this.tree?.ignored_dirs ?? []) : []));
  private listedFiles = $derived(new Set(this.tree?.files ?? []));

  /** Whether a path is a folder git ignores as a whole, or in one: read only when opened. */
  lazy(path: string): boolean {
    if (!this.ignoredDirs.size) return false;
    return this.ignoredDirs.has(path) || foldersOf(path).some((d) => this.ignoredDirs.has(d));
  }

  /** Whether a working-tree file or folder is one git ignores (shown muted). */
  isIgnored(path: string): boolean {
    return !this.listedFiles.has(path) && (this.ignoredFiles.has(path) || this.lazy(path));
  }

  /**
   * Every file the tree lists: git's, and with ignored files shown the ignored ones and those of
   * the ignored folders read, all in path order (see fileTree's merged).
   */
  allFiles = $derived.by(() => {
    const files = this.tree?.files ?? [];
    if (!this.ig) return files;
    const out = [...files, ...this.ignoredFiles];
    for (const [d, l] of this.dirs) if (l && 'files' in l && this.openDirs.has(d)) out.push(...l.files.filter((f) => !this.listedFiles.has(f)));
    return out.sort();
  });
  /** The folders to show with nothing listed in them (yet). */
  allDirs = $derived.by(() => {
    const out = [...(this.tree?.dirs ?? []), ...this.ignoredDirs];
    for (const [d, l] of this.dirs) if (l && 'dirs' in l && this.openDirs.has(d)) out.push(...l.dirs);
    return out;
  });

  /** Whether the tree lists a file (so a link or a jump may open it). */
  listed(path: string): boolean {
    return this.listedFiles.has(path) || this.ignoredFiles.has(path) || this.lazy(path);
  }

  setShowIgnored(on: boolean) {
    this.showIgnored = on;
    this.prefs.set('snapIgnored', on ? '1' : null);
    this.openDirs = new Set();
    this.dirs = new Map();
    void this.load();
  }

  /**
   * Opens or closes a folder git ignores, reading it the first time it is opened. Closing it
   * closes the folders open in it too: what they hold would still be listed, and shown in place
   * of the closed folder.
   */
  toggleDir(dir: string) {
    const open = new Set(this.openDirs);
    if (open.has(dir)) {
      for (const d of open) if (d === dir || d.startsWith(`${dir}/`)) open.delete(d);
    } else {
      open.add(dir);
      if (!this.dirs.has(dir)) void this.track(this.readDir(dir));
    }
    this.openDirs = open;
  }

  /** Closes every folder git ignores. */
  closeDirs() {
    this.openDirs = new Set();
  }

  /** Reads an ignored folder; what was read of it before stays shown meanwhile. */
  private async readDir(dir: string): Promise<void> {
    const seq = this.seq;
    if (!this.dirs.has(dir)) this.dirs = new Map(this.dirs).set(dir, null);
    let got: DirListing | { error: string };
    try {
      got = await api.dir(dir, true);
    } catch (e) {
      got = { error: (e as Error).message };
    }
    if (seq !== this.seq) return;
    this.dirs = new Map(this.dirs).set(dir, got);
  }

  /**
   * After the tree is read again: the open ignored folders are read again (what is in them may
   * have changed too), and the ones on the way to the file shown are opened, so it shows.
   */
  private async readOpenDirs(): Promise<void> {
    const seq = this.seq;
    const open = new Set([...this.openDirs].filter((d) => this.lazy(d)));
    if (this.selected && this.lazy(this.selected)) for (const d of foldersOf(this.selected)) if (this.lazy(d)) open.add(d);
    this.openDirs = open;
    this.dirs = new Map([...this.dirs].filter(([d]) => open.has(d)));
    // Outer folders first: what is shown in them is read before what is shown in that.
    for (const d of [...open].sort((a, b) => a.split('/').length - b.split('/').length)) {
      if (seq !== this.seq) return;
      await this.readDir(d);
    }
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
    this.epoch++;
    // A read still in flight is for the tree being replaced; its answer must not land here.
    this.fileSeq++;
    this.loadingFile = false;
    this.loadingTree = true;
    this.treeError = null;
    try {
      const tree = await api.tree(this.rev, this.ig);
      if (seq !== this.seq) return;
      this.tree = tree;
      // What was just read is what is on disk: no "changed" until a later poll says otherwise.
      this.diskTree = tree.version ?? null;
    } catch (e) {
      if (seq !== this.seq) return;
      this.tree = null;
      this.treeError = (e as Error).message;
      return;
    } finally {
      if (seq === this.seq) this.loadingTree = false;
    }
    if (this.ig) await this.readOpenDirs();
    else if (this.openDirs.size) {
      this.openDirs = new Set();
      this.dirs = new Map();
    }
    if (seq !== this.seq) return;
    if (this.selected && this.listed(this.selected)) await this.open(this.selected);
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
    this.epoch++;
    if (this.selected !== path) this.anchors = null;
    this.selected = path;
    this.prefs.set('snapFile', path);
    this.loadingFile = true;
    this.fileError = null;
    try {
      const content = await api.file(path, this.readRev, this.ig);
      if (seq !== this.fileSeq) return;
      this.content = content;
      this.seen(content);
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
      a = await api.anchors(c.path, this.readRev, this.ig);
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

  /** Notes a file just read or saved as what is on disk (see fileChanged). */
  private seen(c: FileContent) {
    if (this.rev === '') this.diskFile = { path: c.path, hash: diskHash(c) };
  }

  private polls = 0;

  /**
   * What the page's poll asks about the working tree, and what to do with the answer. Listing a
   * big tree takes a while, so it is asked about every fifth poll.
   */
  versionQuery(): VersionQuery | null {
    if (this.rev !== '' || !this.tree) return null;
    const epoch = this.epoch;
    const path = this.selected ?? undefined;
    const tree = this.tree.files.length <= BIG_TREE || this.polls++ % 5 === 0 ? '1' : undefined;
    return {
      params: { tree, path, ignored: this.ig ? '1' : undefined },
      done: (v) => {
        if (epoch !== this.epoch) return;
        if (v.tree !== undefined) this.diskTree = v.tree;
        this.diskFile = path && v.file !== undefined ? { path, hash: v.file } : null;
      },
    };
  }

  /**
   * Opens the file shown in the editor. Another file in the editor is closed, but only after
   * discard says yes when it has unsaved edits; if not, they are kept and this returns false.
   */
  editShown(discard: (path: string) => boolean): boolean {
    const other = this.editing;
    if (other && other.path !== this.selected) {
      if (this.dirty && !discard(other.path)) return false;
      this.stopEdit();
    }
    return this.startEdit();
  }

  /** Opens the file shown in the editor; it never drops another file's unsaved edits (see editShown). */
  startEdit(): boolean {
    const c = this.content;
    if (!this.writable || !c || !c.editable || c.text === null || c.path !== this.selected) return false;
    if (this.editing?.path === c.path) return true;
    if (this.dirty) return false;
    const crlf = c.text.includes('\r\n');
    const text = crlf ? c.text.replace(/\r\n/g, '\n') : c.text;
    this.editing = { path: c.path, hash: c.hash, text, saved: text, crlf };
    this.saveError = null;
    return true;
  }

  setText(text: string) {
    if (this.editing) this.editing.text = text;
  }

  stopEdit() {
    this.editing = null;
    this.saveError = null;
    this.conflict = null;
  }

  /**
   * Saves the editor's text, if the file is still what it was read as (force: whatever it is).
   * What comes back is about that editor: if it was closed or replaced meanwhile, the editor open
   * now is left as it is (no conflict or error of the old one's to answer).
   */
  async save(force = false): Promise<void> {
    const e = this.editing;
    if (!e || this.saving) return;
    const text = e.text;
    this.savingFor = e;
    this.saveError = null;
    this.epoch++;
    try {
      const fc = await api.save(e.path, e.crlf ? text.replace(/\n/g, '\r\n') : text, force ? '*' : e.hash, this.ig);
      this.epoch++;
      const current = this.editing === e;
      if (current) {
        e.hash = fc.hash;
        e.saved = text;
        this.conflict = null;
      }
      // It is shown only while the working tree's copy is: a revision picked meanwhile (the same
      // file in it, too) keeps its own content, and the read of it in flight.
      if (current && this.rev === '' && this.selected === fc.path) {
        this.fileSeq++;
        this.content = fc;
        this.seen(fc);
        void this.loadAnchors();
      } else if (this.diskFile?.path === fc.path) {
        // Still, what is on disk is what was saved: back in the working tree, the editor's file
        // isn't flagged as changed there while it is read again (and a file whose editor was
        // closed meanwhile is, as what is shown isn't what was saved).
        this.diskFile = { path: fc.path, hash: fc.hash };
      }
      this.onCommentsMoved?.();
    } catch (err) {
      if (this.editing !== e) return;
      if (err instanceof ApiError && err.status === 409) this.conflict = { hash: String(err.body.hash ?? '') };
      else this.saveError = (err as Error).message;
    } finally {
      if (this.savingFor === e) this.savingFor = null;
    }
  }

  /**
   * Reads a file again (by default the one shown) and shows it in the working tree; when it is
   * the file in the editor, its text replaces the edits.
   */
  async reloadFile(path = this.selected): Promise<void> {
    if (!path) return;
    this.conflict = null;
    const edited = this.editing?.path === path;
    if (edited) this.editing = null;
    if (this.rev === '' && this.tree) await this.open(path);
    else await this.goto('', path);
    if (edited) this.startEdit();
  }

  /**
   * Drops the editor's edits for its file as it is on disk (a save's conflict is about that
   * file, which needn't be the one shown): it is shown again, in the editor.
   */
  async reloadEdited(): Promise<void> {
    if (this.editing) await this.reloadFile(this.editing.path);
  }

  /** Runs a file operation, then reads the tree again. */
  private async op<T>(fn: () => Promise<T>, commentsMoved = false): Promise<T> {
    this.epoch++;
    try {
      return await fn();
    } finally {
      await this.load();
      if (commentsMoved) this.onCommentsMoved?.();
    }
  }

  /** Makes a new empty file and shows it (editShown opens it in the editor). */
  async createFile(path: string): Promise<void> {
    const made = await this.op(() => api.createFile(path, '', this.ig));
    await this.open(made.path);
  }

  async mkdir(path: string): Promise<void> {
    await this.op(() => api.mkdir(path, this.ig));
  }

  /** Renames or moves a file or folder; the file shown and the one in the editor go along. */
  async rename(from: string, to: string): Promise<void> {
    await this.op(async () => {
      const r = await api.rename(from, to, this.ig);
      if (this.selected) {
        this.selected = movedPath(this.selected, from, r.path);
        this.prefs.set('snapFile', this.selected);
      }
      if (this.editing) this.editing.path = movedPath(this.editing.path, from, r.path);
    }, true);
  }

  /** Pastes the clipboard into a folder ("" for the top); a taken name gets " (copy)". */
  async paste(dir: string): Promise<string | null> {
    const from = this.clipboard;
    if (!from) return null;
    const name = from.slice(from.lastIndexOf('/') + 1);
    const r = await this.op(() => api.copy(from, dir ? `${dir}/${name}` : name, true, this.ig));
    return r.path;
  }

  /** Moves a file or folder to the trash; the editor lets go of a file in it. */
  async remove(path: string): Promise<void> {
    await this.op(() => api.remove(path, this.ig), true);
    if (this.editing && movedPath(this.editing.path, path, '\0') !== this.editing.path) this.stopEdit();
    await this.loadTrash();
  }

  async loadTrash(): Promise<void> {
    this.trash = (await api.trash()).items;
  }

  async restore(id: string): Promise<void> {
    try {
      await this.op(() => api.restore(id, this.ig), true);
    } finally {
      await this.loadTrash();
    }
  }
}

/** Over this many files, the poll asks about the tree less often. */
const BIG_TREE = 5000;

export interface VersionQuery {
  params: { tree?: string; path?: string; ignored?: string };
  done: (v: Version) => void;
}

/**
 * Errors of file operations, by what the server's status says, and for a refused path why: a
 * secret-looking one, or one git ignores while ignored files aren't shown.
 */
export type FsError = 'exists' | 'refused' | 'refusedSecret' | 'refusedIgnored' | 'missing' | null;

export function fsErrorKind(e: unknown): FsError {
  if (!(e instanceof ApiError)) return null;
  if (e.status === 403) return e.body.reason === 'secret' ? 'refusedSecret' : e.body.reason === 'ignored' ? 'refusedIgnored' : 'refused';
  return e.status === 409 ? 'exists' : e.status === 404 ? 'missing' : null;
}
