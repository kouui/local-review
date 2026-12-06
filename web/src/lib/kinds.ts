// The server guesses each file's kind from its path; the page, the totals and the tree are split
// by kind, and can be filtered to one.
import type { FileDiff, Kind } from './types';

export const KIND_ORDER: Kind[] = ['code', 'tests', 'resources', 'project'];

export function kindOf(f: Pick<FileDiff, 'kind' | 'test'>): Kind {
  return f.kind || (f.test ? 'tests' : 'code');
}

export function kindsPresent(files: FileDiff[]): Kind[] {
  return KIND_ORDER.filter((k) => files.some((f) => kindOf(f) === k));
}

/** Orders files by kind (code, tests, resources, project), keeping git's order within a kind. */
export function sortByKind(files: FileDiff[]): FileDiff[] {
  return KIND_ORDER.flatMap((k) => files.filter((f) => kindOf(f) === k));
}

export function sumLines(files: Pick<FileDiff, 'additions' | 'deletions'>[]): { adds: number; dels: number } {
  return files.reduce((t, f) => ({ adds: t.adds + f.additions, dels: t.dels + f.deletions }), { adds: 0, dels: 0 });
}
