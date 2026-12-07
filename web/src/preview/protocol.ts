// The messages between the review UI and the annotation script in a previewed page (see
// annotate.ts). They go through postMessage, each side posting only to the other's origin and
// taking messages only from it; every message carries lr: 1.
import type { Wanted } from './locate';

/**
 * A part of the page's text: the text, a little of what is around it, and where it starts in the
 * page's text (in code points, as the server counts), which tells apart repeats whose
 * surroundings are the same too.
 */
export interface PageText {
  exact: string;
  prefix: string;
  suffix: string;
  position: number;
}

/**
 * A comment on the page: its element or its text, numbered like its card. The element is as the
 * file has it now (its CSS path there, tag and text's fingerprint); the page finds it by the
 * server's rule (locate.ts), which the path alone may not lead to when the page's scripts ran.
 */
export interface Mark {
  id: string;
  n: number;
  /** What its badge (a button that shows its card) says to screen readers. */
  label: string;
  draft: boolean;
  element?: Wanted;
  text?: PageText;
}

export type PickMode = 'browse' | 'element' | 'text';

/** UI → page. */
export type ToPage =
  /** The whole state, sent whenever it changes and each time the page loads. */
  | { lr: 1; type: 'state'; mode: PickMode; marks: Mark[]; label: string }
  /** Scroll to a comment's mark and make it flash. */
  | { lr: 1; type: 'focus'; id: string }
  /** Pick the parent or the first child of the picked element instead. */
  | { lr: 1; type: 'step'; dir: 'parent' | 'child' }
  /** The comment form was closed: forget the pick. */
  | { lr: 1; type: 'unpick' };

/** An element picked on the page, or a piece of its text. */
export type Pick =
  | { kind: 'element'; css: string; tag: string; text: string }
  | ({ kind: 'text' } & PageText);

/** Page → UI. */
export type FromPage =
  /** The page took a state: which page it is (it may have been navigated), and marks not found. */
  | { lr: 1; type: 'page'; path: string; missing: string[] }
  /** The page changed which marks it has (its scripts added or removed their elements). */
  | { lr: 1; type: 'missing'; missing: string[] }
  | { lr: 1; type: 'pick'; pick: Pick }
  /** A mark's badge was clicked. */
  | { lr: 1; type: 'open'; id: string }
  /** A link to another file of the tree was clicked (the frame didn't follow it). */
  | { lr: 1; type: 'go'; path: string };
