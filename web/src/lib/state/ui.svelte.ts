// Page state that isn't data from the server: layout, panels, the banner, open comment forms,
// line selections and the chat draft.
import { SvelteSet } from 'svelte/reactivity';
import { getGlobal, setGlobal, type Prefs } from '../prefs';
import type { Key, Params } from '../i18n/index.svelte';
import { samePlace } from '../location';
import type { Place, Side } from '../types';

export type Display = 'diff' | 'snapshot';

/** A line range on one side of one file, lit up on the page. */
export interface Range {
  file: string;
  side: Side;
  start: number;
  end: number;
}

export interface CommentForm {
  /** Where the form sits: `<side>:<line>` under a line, or `file` above the file's lines. */
  slot: string;
  /** The view it was opened in (DiffStore.viewKey, SnapshotStore.viewKey); it only shows there. */
  view: string;
  /** The branch its comment belongs to, fixed when it was opened (the stack branch, or null). */
  branch: string | null;
  target: Place;
  text: string;
  error: string;
}

const FILES_W_KEY = 'lr:files-width';
const SBS_KEY = 'lr:side-by-side';
/**
 * Windows narrower than this don't have the file tree beside the diff: there it starts closed and
 * opens over the content (filesOverlay). Beside it the tree, at its default 300px, would leave the
 * diff less than the 640px the chat leaves it (ChatPanel) below 941px, or a few pixels more with
 * a scrollbar that takes room (a media query's width includes it).
 */
export const NARROW = '(max-width: 959.98px)';

export type Banner = { key: Key; params?: Params; reload: boolean } | null;

export class UiStore {
  display = $state<Display>('diff');
  /** Whether the file tree is shown beside the diff in a wide window: remembered per repo. */
  filesShown = $state(true);
  /** A window narrower than NARROW: the file tree opens over the content, not beside it. */
  narrow = $state(false);
  /**
   * The file tree opened over the content in a narrow window. Not remembered: it starts closed,
   * closes again when a file is picked (or with a click beside it, Escape, ☰ or f), and a window
   * crossing NARROW either way closes it, leaving filesShown for wide windows as it was.
   */
  filesOverlay = $state(false);
  filesWidth = $state<number | null>(null);
  /** Global, like the file list width: a way of reading diffs, not a per-repo setting. */
  sideBySide = $state(false);
  chatOpen = $state(false);
  /**
   * The HTML preview's comment column shown (true) or folded away (false), as the reviewer last
   * chose with its button: remembered per repo. Null until then: the preview decides by the
   * comments the page has (see PreviewPane).
   */
  previewCards = $state<boolean | null>(null);
  /** The agent's last message the reviewer has seen (see unreadAnswers). */
  chatSeen = $state<string | number | null>(null);
  banner = $state.raw<Banner>(null);
  /** Open comment forms, by formKey(file path). */
  forms = $state<Record<string, CommentForm[]>>({});
  /**
   * The last request to open a form, a new object each time, even when it asks again for one
   * already open: a view can show that form if it hides it (PreviewPane's folded column).
   */
  opened = $state.raw<{ form: CommentForm } | null>(null);
  /** The range being dragged out with the mouse. */
  drag = $state.raw<Range | null>(null);
  /** The last line clicked, so shift-click can extend it into a range. */
  lastLine: { file: string; side: Side; line: number } | null = null;
  /** A range lit up for a moment (a hovered thread, a jump from the chat). */
  hover = $state.raw<Range | null>(null);
  flash = $state.raw<Range | null>(null);
  /** A line a jump is going to in the Snapshot view: the viewer renders at least that far. */
  revealLine = $state.raw<{ file: string; line: number } | null>(null);
  /** Threads the reviewer unfolded (resolved ones start folded). */
  unfolded = new SvelteSet<string>();
  /** The file whose header is at the top of the page. */
  currentFile = $state<string | null>(null);
  chatText = $state('');
  chatRef = $state.raw<(Place & { branch: string | null }) | null>(null);
  private flashTimer: ReturnType<typeof setTimeout> | null = null;

  constructor(private readonly prefs: Prefs) {
    this.display = prefs.get('display', 'diff') === 'snapshot' ? 'snapshot' : 'diff';
    this.filesShown = prefs.get('files', '1') !== '0';
    this.chatOpen = prefs.get('chat', '0') === '1';
    const cards = prefs.get('previewCards', '');
    this.previewCards = cards === '1' ? true : cards === '0' ? false : null;
    // The agent's last message seen; until the chat is next opened, the count an older page kept.
    this.chatSeen = prefs.get('chatSeenId', '') || +prefs.get('chatSeen', '0') || null;
    this.sideBySide = getGlobal(SBS_KEY) === '1';
    const w = +(getGlobal(FILES_W_KEY) ?? '') || null;
    this.filesWidth = w;
    const narrow = typeof matchMedia === 'function' ? matchMedia(NARROW) : null;
    this.narrow = narrow?.matches ?? false;
    narrow?.addEventListener('change', (e) => {
      this.narrow = e.matches;
      this.filesOverlay = false;
    });
  }

  /** Whether the file tree is on the page, beside the diff or over it. */
  get filesOpen(): boolean {
    return this.narrow ? this.filesOverlay : this.filesShown;
  }

  setDisplay(d: Display) {
    this.display = d;
    this.prefs.set('display', d);
  }

  /** Shows or hides the file tree: beside the diff (remembered), or over it in a narrow window. */
  toggleFiles() {
    if (this.narrow) {
      this.filesOverlay = !this.filesOverlay;
      return;
    }
    this.filesShown = !this.filesShown;
    this.prefs.set('files', this.filesShown ? '1' : '0');
  }

  /** Closes the file tree opened over the content (a file was picked in it, say). */
  closeFilesOverlay() {
    this.filesOverlay = false;
  }

  setFilesWidth(px: number | null, save = false) {
    if (px === null) {
      this.filesWidth = null;
      setGlobal(FILES_W_KEY, null);
      return;
    }
    this.filesWidth = Math.round(Math.min(Math.max(px, 180), window.innerWidth * 0.6));
    if (save) setGlobal(FILES_W_KEY, String(this.filesWidth));
  }

  setSideBySide(on: boolean) {
    this.sideBySide = on;
    setGlobal(SBS_KEY, on ? '1' : null);
  }

  setChatOpen(open: boolean) {
    this.chatOpen = open;
    this.prefs.set('chat', open ? '1' : '0');
  }

  /** The reviewer showed or folded the preview's comment column: remembered from now on. */
  setPreviewCards(shown: boolean) {
    this.previewCards = shown;
    this.prefs.set('previewCards', shown ? '1' : '0');
  }

  /** Remembers the agent's last message as seen (see unreadAnswers): its id, or null for none. */
  markChatSeen(id: string | null) {
    if (this.chatSeen === id) return;
    this.chatSeen = id;
    this.prefs.set('chatSeenId', id);
    this.prefs.set('chatSeen', null); // the count an older page kept
  }

  showBanner(key: Key, params?: Params, reload = false) {
    this.banner = { key, params, reload };
  }

  hideBanner() {
    this.banner = null;
  }

  /** The file's forms opened in this view; those of other views wait until it's shown again. */
  formsFor(file: string, view: string): CommentForm[] {
    return (this.forms[formKey(file)] ?? []).filter((f) => f.view === view);
  }

  /** Opens a form (or focuses the one already there). Untouched forms in the file are replaced. */
  openForm(file: string, slot: string, target: Place, view: string, branch: string | null): CommentForm {
    const key = formKey(file);
    const list = (this.forms[key] ??= []);
    const existing = list.find((f) => f.view === view && f.slot === slot && samePlace(f.target, target));
    if (existing) {
      this.opened = { form: existing };
      return existing;
    }
    const kept = list.filter((f) => f.text.trim());
    kept.push({ slot, view, branch, target, text: '', error: '' });
    this.forms[key] = kept;
    const form = this.forms[key][kept.length - 1]; // the state's proxy, as the views have it
    this.opened = { form };
    return form;
  }

  closeForm(file: string, form: CommentForm) {
    const key = formKey(file);
    const list = this.forms[key];
    if (list) this.forms[key] = list.filter((f) => f !== form);
  }

  clearForms() {
    this.forms = {};
  }

  flashRange(r: Range) {
    this.flash = r;
    if (this.flashTimer) clearTimeout(this.flashTimer);
    this.flashTimer = setTimeout(() => (this.flash = null), 2000);
  }
}

/**
 * The key of a file's forms. A bare path can name an inherited property of the backing object
 * (a root-level file called `constructor` or `toString`), which reads back as a function.
 */
function formKey(file: string): string {
  return `f:${file}`;
}
