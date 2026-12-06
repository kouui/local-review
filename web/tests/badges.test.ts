// The numbers on the comment badges of the HTML preview are small text on a coloured background:
// each pair needs WCAG's 4.5:1 contrast.
import { describe, expect, it } from 'vitest';
import { badgeColors, badgeVars } from '../src/preview/badges';

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

describe('badge colours', () => {
  it('computes contrast as WCAG does', () => {
    expect(contrast('#ffffff', '#000000')).toBeCloseTo(21, 5);
    expect(contrast('#777777', '#ffffff')).toBeCloseTo(4.48, 2);
  });

  for (const [name, { bg, fg }] of Object.entries(badgeColors)) {
    it(`${name}: the number has 4.5:1 contrast on its badge`, () => {
      expect(contrast(fg, bg)).toBeGreaterThanOrEqual(4.5);
    });
  }

  it('gives the page and the cards every colour', () => {
    expect(badgeVars()).toBe(`--badge-bg: ${badgeColors.normal.bg}; --badge-fg: ${badgeColors.normal.fg}; `
      + `--badge-draft-bg: ${badgeColors.draft.bg}; --badge-draft-fg: ${badgeColors.draft.fg}; `
      + `--badge-off-bg: ${badgeColors.off.bg}; --badge-off-fg: ${badgeColors.off.fg};`);
    expect(__BADGE_VARS__).toBe(badgeVars());
  });
});
