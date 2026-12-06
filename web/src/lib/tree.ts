// The file tree: folders keep the order files are listed in, and a folder whose only child is
// another folder is merged into it ("app/src/main/java/..."), so deep package paths take one row.

export interface DirNode<T> {
  name: string;
  /** The folder's full path, e.g. "src/main". */
  dir: string;
  kids: TreeNode<T>[];
}

export interface FileNode<T> {
  name: string;
  path: string;
  item: T;
}

/** Roll-ups a folder row shows about its contents. */
export interface DirInfo {
  /** Open comments inside (shown while the folder is closed). */
  cnt: number;
  /** Every file inside is marked viewed. */
  viewed: boolean;
  /** The folder is closed and hides the current file. */
  current: boolean;
}

export type TreeNode<T> = DirNode<T> | FileNode<T>;

export function isDir<T>(n: TreeNode<T>): n is DirNode<T> {
  return 'kids' in n;
}

/** The tree of items (files), plus folders with nothing listed in them (emptyDirs). */
export function fileTree<T>(items: T[], pathOf: (item: T) => string, emptyDirs: string[] = []): DirNode<T> {
  const root: DirNode<T> = { name: '', dir: '', kids: [] };
  const dirs = new Map<string, DirNode<T>>();
  const dirNode = (parts: string[]) => {
    let node = root;
    let dir = '';
    for (const part of parts) {
      dir = dir ? `${dir}/${part}` : part;
      let next = dirs.get(dir);
      if (!next) {
        next = { name: part, dir, kids: [] };
        dirs.set(dir, next);
        node.kids.push(next);
      }
      node = next;
    }
    return node;
  };
  for (const item of items) {
    const path = pathOf(item);
    const parts = path.split('/');
    dirNode(parts.slice(0, -1)).kids.push({ name: parts[parts.length - 1], path, item });
  }
  for (const d of emptyDirs) dirNode(d.split('/'));
  const compact = (node: DirNode<T>) => {
    for (const k of node.kids) {
      if (!isDir(k)) continue;
      while (k.kids.length === 1 && isDir(k.kids[0])) {
        const only = k.kids[0];
        k.name = `${k.name}/${only.name}`;
        k.dir = only.dir;
        k.kids = only.kids;
      }
      compact(k);
    }
    return node;
  };
  return compact(root);
}

/** Every folder path in a tree. */
export function allDirs<T>(node: DirNode<T>, out: string[] = []): string[] {
  for (const k of node.kids) {
    if (isDir(k)) {
      out.push(k.dir);
      allDirs(k, out);
    }
  }
  return out;
}

/** The folders on the way to a path, as the tree shows them (merged folders count once). */
export function dirsOf<T>(node: DirNode<T>, path: string): string[] {
  const out: string[] = [];
  let cur: DirNode<T> | undefined = node;
  while (cur) {
    const next: DirNode<T> | undefined = cur.kids.find(
      (k): k is DirNode<T> => isDir(k) && path.startsWith(k.dir + '/'),
    );
    if (next) out.push(next.dir);
    cur = next;
  }
  return out;
}
