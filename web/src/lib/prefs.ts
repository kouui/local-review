// Settings kept in localStorage. Per-repo ones are keyed by the worktree root (lr:<root>:<key>),
// as the old UI did, so existing settings carry over; a few are global.

function storage(): Storage | null {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage;
  } catch {
    return null;
  }
}

export function getGlobal(key: string): string | null {
  return storage()?.getItem(key) ?? null;
}

export function setGlobal(key: string, value: string | null): void {
  const s = storage();
  if (!s) return;
  if (value === null) s.removeItem(key);
  else s.setItem(key, value);
}

export class Prefs {
  constructor(private readonly root: string) {}

  private key(k: string) {
    return `lr:${this.root}:${k}`;
  }

  get(k: string, fallback: string): string {
    return getGlobal(this.key(k)) ?? fallback;
  }

  set(k: string, v: string | null): void {
    setGlobal(this.key(k), v);
  }
}
