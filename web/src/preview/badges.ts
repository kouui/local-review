// The colours of the numbered comment badges: on the previewed page (annotate.ts) and on the cards
// beside it (PreviewPane.svelte), so a number reads the same in both. Each is a background with a
// text colour that keeps the 4.5:1 contrast small text needs (tests/badges.test.ts). They don't
// follow the UI's theme: the page has none, and a badge carries its own background.
//
// The two get them as __BADGE_VARS__, CSS custom properties that vite.config.ts writes into the
// code at build time: importing this module from both would put it in a chunk of its own, and
// annotate.js is a plain script that can't import one, nor leave variables on the page.
export interface BadgeColors { bg: string; fg: string }

export const badgeColors = {
  /** A published comment: gold, with a dark number. */
  normal: { bg: '#d4a72c', fg: '#1f2328' },
  /** A draft: purple. */
  draft: { bg: '#8250df', fg: '#ffffff' },
  /** A comment the page doesn't show, on its card: grey. */
  off: { bg: '#656d76', fg: '#ffffff' },
} satisfies Record<string, BadgeColors>;

/** --badge-bg, --badge-fg, --badge-draft-bg, ... as declarations for a style attribute or rule. */
export function badgeVars(): string {
  return Object.entries(badgeColors).map(([name, { bg, fg }]) => {
    const p = name === 'normal' ? '--badge' : `--badge-${name}`;
    return `${p}-bg: ${bg}; ${p}-fg: ${fg};`;
  }).join(' ');
}

declare global {
  const __BADGE_VARS__: string;
}
