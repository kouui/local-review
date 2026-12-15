// Shapes of the server's JSON (see internal/server and internal/review).

export type Side = 'old' | 'new';
export type Kind = 'code' | 'tests' | 'resources' | 'project';
export type DiffMode = 'branch' | 'commit' | 'stack' | 'since' | 'working' | 'compare';
export type Status = 'draft' | 'open' | 'replied' | 'addressed' | 'resolved';

export interface Phase {
  tier: string;
  branch: string;
  title: string;
  parent: string;
}

export interface Meta {
  root: string;
  name: string;
  branch: string;
  base: string;
  mode: string;
  has_review: boolean;
  stack: Phase[] | null;
  /** The origins of the HTML preview's servers, for pages with their scripts and without ("" without them). */
  preview: string;
  preview_nojs: string;
  /** The preview's revision for the working tree with the files git ignores ("show ignored files"). */
  preview_ignored?: string;
}

export interface Worktree {
  id: string;
  url: string;
  root: string;
  name: string;
  branch: string;
  base: string;
  mode: string;
}

export interface Line {
  t: 'add' | 'del' | 'ctx';
  o: number | null;
  n: number | null;
  s: string;
}

export interface Hunk {
  header: string;
  section: string;
  lines: Line[];
}

export interface FileDiff {
  old_path: string | null;
  new_path: string | null;
  status: 'added' | 'deleted' | 'modified' | 'renamed' | string;
  binary: boolean;
  hunks: Hunk[];
  additions: number;
  deletions: number;
  hash: string;
  path: string;
  kind?: Kind;
  test?: boolean;
  /** Set by the UI: every change in this file is whitespace and whitespace is hidden. */
  wsOnly?: boolean;
  /** A secret-looking file (.env, keys): listed without its lines. */
  secret?: boolean;
}

export interface DiffView {
  mode: string;
  base: string;
  branch: string | null;
  old_rev: string;
  new_tree: string;
  /** What the new side shows, as comment targets name it: 'worktree' or a commit sha. */
  new_rev: string;
  label: string;
  commits: string[];
  files: FileDiff[];
}

export interface Commit {
  sha: string;
  short: string;
  subject: string;
}

/** The live files, as a comment target's rev names them; any other rev is a commit sha. */
export const WORKTREE = 'worktree';

/** A lines selector's anchor: the last line, its text and context, and a range's span. */
export interface Anchor {
  line: number;
  line_text: string;
  before: string[];
  after: string[];
  span?: number;
  range_text?: string[];
}

export interface Quote {
  exact: string;
  prefix: string;
  suffix: string;
  /** Character offset (code points) where the quote started when it was made. */
  position: number;
}

/** An element of a rendered HTML page: its CSS path, tag and text when it was made. */
export interface PageElement {
  css: string;
  tag: string;
  text: string;
  fallback?: Quote;
}

export type Selector =
  | ({ type: 'lines' } & Anchor)
  | ({ type: 'text-quote' } & Quote)
  | ({ type: 'html-element' } & PageElement)
  | { type: 'file' };

/** The file a comment is about: its path, which version ('worktree' or a sha), the diff side. */
export interface Target {
  path: string;
  rev: string;
  side: Side | null;
}

/** Where a location is in the content it was worked out against. */
export interface Annotation {
  current_line?: number | null;
  current_start?: number | null;
  outdated?: boolean;
}

/** A part of a file (both null for a general comment), and where it is now. */
export interface Location extends Annotation {
  target: Target | null;
  selector: Selector | null;
}

export interface Reply {
  author: string;
  body: string;
  at: string;
}

export interface Comment extends Location {
  id: string;
  status: Status;
  review_id: string | null;
  created_at: string;
  author: string;
  body: string;
  replies: Reply[];
  head: string;
  branch?: string | null;
  submitted_at?: string;
}

export interface Ref extends Location {
  branch?: string | null;
}

export interface ChatMessage {
  id: string;
  author: string;
  body: string;
  at: string;
  branch?: string | null;
  ref?: Ref | null;
  suggestions?: string[];
}

export interface ReviewRecord {
  id: string;
  submitted_at: string;
  snapshot: string;
  head: string;
  comment_count: number;
}

export interface CommentsPayload {
  v: number;
  comments: Comment[];
  reviews: ReviewRecord[];
  chat: ChatMessage[];
  chat_working: string | null;
  watching: boolean;
}

export interface Tree {
  rev: string;
  commit: string | null;
  files: string[];
  /** Folders with no listed file in them (a folder just made); the working tree's only. */
  dirs: string[];
  /** A fingerprint of the working tree's files and folders, which changes as they come and go. */
  version?: string;
  /**
   * With ignored files shown (the working tree's only): the files git ignores, and the folders
   * it ignores as a whole, without what is in them (DirListing, once one is opened).
   */
  ignored?: string[];
  ignored_dirs?: string[];
}

/** One working-tree folder's entries (full paths), at most max of them (truncated: there are more). */
export interface DirListing {
  path: string;
  files: string[];
  dirs: string[];
  truncated: boolean;
  max: number;
}

/** A deleted file or folder in the trash, until it is restored or `clean` empties it. */
export interface TrashItem {
  id: string;
  path: string;
  dir: boolean;
  deleted_at: string;
}

/** What the page polls: the state's version, and when asked, the working tree's and a file's. */
export interface Version {
  v: number;
  watching: boolean;
  /** Tree.version now (asked with tree=1). */
  tree?: string;
  /** The hash of the file asked about now (see diskHash; "" when it is gone). */
  file?: string;
}

export interface FileContent {
  path: string;
  rev: string;
  size: number;
  binary: boolean;
  too_large: boolean;
  text: string | null;
  /**
   * Git blob id of the content; "" when it is too large to read (an HTML page over 64 MB, any other
   * file over 2 MB: an HTML page of 2 to 64 MB has a hash but no text).
   */
  hash: string;
  /** A working-tree text file the editor can open (UTF-8, one kind of line ending). */
  editable: boolean;
}

/** One comment's place in a file's content; in an HTML file, also on its rendered page. */
export interface AnchorAt extends Annotation {
  id: string;
  /**
   * Its element as the file has it now (its CSS path, tag and text's fingerprint): the preview
   * finds it on the page by the same rule as the server (src/preview/locate.ts).
   */
  element?: PageElement;
  /** The page's text it is about (a quote, or an element found only by its text). */
  text?: Quote;
}

/** The comments about one file's content (see /api/anchors), each placed in it. */
export interface Anchors {
  path: string;
  rev: string;
  commit: string | null;
  hash: string;
  comments: AnchorAt[];
}

export interface Revs {
  head: string;
  branch: string;
  branches: string[];
  tags: string[];
  commits: Commit[];
}

/**
 * Where a new comment goes, at a revision: lines (line, or start_line..line), the whole file, or
 * on an HTML file's rendered page an element (css, with its tag and text to show) or a piece of
 * the page's text (quote).
 */
export interface Place {
  path: string;
  /** 'worktree' or a commit sha. */
  rev: string;
  side: Side | null;
  kind: 'lines' | 'file' | 'element' | 'text';
  line?: number;
  start_line?: number;
  css?: string;
  tag?: string;
  text?: string;
  /** position: where the text starts in the page's text, in code points (it tells repeats apart). */
  quote?: { exact: string; prefix: string; suffix: string; position: number };
}

/** An archived thread: a comment as it was when `local-review clean` archived it, placed where it was. */
export interface ArchivedComment extends Comment {
  archived_at: string;
}

/**
 * What one `local-review clean` archived (see /api/archive): its threads, then its chat in the
 * order it was sent. Ids are not unique across cleans, nor against the comments and chat now.
 */
export interface ArchivedClean {
  archived_at: string;
  threads: ArchivedComment[];
  chat: ChatMessage[];
}

/** archive.json, read-only: each clean, oldest first. */
export interface ArchivePayload {
  cleans: ArchivedClean[];
}
