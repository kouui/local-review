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
  label: string;
  commits: string[];
  files: FileDiff[];
}

export interface Commit {
  sha: string;
  short: string;
  subject: string;
}

export interface Anchor {
  line: number;
  line_text: string;
  before: string[];
  after: string[];
  span?: number;
  range_text?: string[];
}

export interface Location {
  file: string | null;
  side: Side | null;
  anchor: Anchor | null;
  old_rev: string | null;
  current_line?: number | null;
  current_start?: number | null;
  outdated?: boolean;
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
}

export interface Revs {
  head: string;
  branch: string;
  branches: string[];
  tags: string[];
  commits: Commit[];
}

/** Where a new comment goes: a line or a start_line..line range on one side of a file. */
export interface Target {
  file: string;
  side: Side;
  line: number;
  start_line?: number;
  old_rev?: string;
}
