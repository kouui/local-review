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

export type Selector =
  | ({ type: 'lines' } & Anchor)
  | ({ type: 'text-quote' } & Quote)
  | { type: 'html-element'; css: string; tag: string; text: string; fallback?: Quote }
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
}

export interface FileContent {
  path: string;
  rev: string;
  size: number;
  binary: boolean;
  too_large: boolean;
  text: string | null;
  /** Git blob id of the content; "" when it is too large to read. */
  hash: string;
}

/** The comments about one file's content (see /api/anchors), each placed in it. */
export interface Anchors {
  path: string;
  rev: string;
  commit: string | null;
  hash: string;
  comments: ({ id: string } & Annotation)[];
}

export interface Revs {
  head: string;
  branch: string;
  branches: string[];
  tags: string[];
  commits: Commit[];
}

/** Where a new comment goes: lines (line, or start_line..line) or the whole file, at a revision. */
export interface Place {
  path: string;
  /** 'worktree' or a commit sha. */
  rev: string;
  side: Side | null;
  kind: 'lines' | 'file';
  line?: number;
  start_line?: number;
}
