// The header fits its window, in Chinese, English and Japanese and in each view: the uncommitted
// changes (the worktree), one commit at a time, compare, stack, all commits, and the Snapshot view.
// At 1400, 1280 and 1024 px wide it is one row in which nothing overlaps anything else, nothing is
// cut short (text may end in an ellipsis) and nothing sticks out; narrower it may take more rows,
// with the same checks. What sticks below it (sidebar, chat, file headers) follows its height.
// Comments in all three states are open, so the counts and the Submit button are at their longest.
import { expect, test, type Page } from '@playwright/test';
import { SPLIT, TEST, api, cli, dropComments, env, file, open, setMode } from './helpers';

const LANGS = ['zh', 'en', 'ja'] as const;
const WIDTHS = [1400, 1280, 1024];
const NARROW = [900, 760, 640, 520];
const ids: string[] = [];

test.beforeAll(async () => {
  const add = async (body: string) => {
    const { id } = await api<{ id: string }>('/api/comments', { body });
    ids.push(id);
    return id;
  };
  const replied = await add('A note the agent answers');
  await add('A note left open');
  await api('/api/submit', { summary: '' });
  cli(['reply', replied, '-m', 'Answered.']);
  await add('A draft');
  await add('Another draft');
});

test.afterAll(async () => {
  await dropComments(ids);
});

interface Fit {
  /** Pairs of boxes that overlap, neither inside the other. */
  overlaps: string[];
  /** Boxes cut short by a box around them that doesn't end in an ellipsis. */
  cut: string[];
  /** Boxes that stick out of the header, left or right. */
  outside: string[];
  scrollWidth: number;
  clientWidth: number;
  height: number;
  /** Where the sidebar, the chat and the file headers stick: just below the header. */
  stickAt: string;
}

/**
 * What the header paints: each element's box and each run of text, cut to the boxes around it
 * that clip their content (an ellipsized title paints only inside its box). A box overlapping
 * another is an overlap unless one is inside the other; a badge (positioned on its button) counts
 * as part of the button.
 */
function measure(): Fit {
  const header = document.querySelector('header')!;
  const hr = header.getBoundingClientRect();
  type Box = { l: number; r: number; t: number; b: number; owner: Element; what: string };
  const cut: string[] = [];
  const name = (el: Element) => {
    const id = el.getAttribute('data-testid');
    const cls = [...el.classList].filter((c) => !c.startsWith('svelte-')).join('.');
    return `${el.tagName.toLowerCase()}${id ? `[${id}]` : ''}${cls ? `.${cls}` : ''}`;
  };
  const top = (el: Element) => {
    while (el.parentElement !== header) el = el.parentElement!;
    return name(el);
  };
  const owner = (el: Element) => (getComputedStyle(el).position === 'absolute' ? el.parentElement! : el);
  const box = (r: DOMRect, from: Element, own: Element, what: string): Box | null => {
    let b: Box = { l: r.left, r: r.right, t: r.top, b: r.bottom, owner: owner(own), what: `${top(own)} ${what}` };
    for (let a: Element | null = from; a && a !== header; a = a.parentElement) {
      const s = getComputedStyle(a);
      if (s.overflowX === 'visible' && s.overflowY === 'visible') continue;
      const c = a.getBoundingClientRect();
      const next = { ...b, l: Math.max(b.l, c.left), r: Math.min(b.r, c.right), t: Math.max(b.t, c.top), b: Math.min(b.b, c.bottom) };
      if (s.textOverflow !== 'ellipsis' && (next.r - next.l < b.r - b.l - 1 || next.b - next.t < b.b - b.t - 1)) cut.push(`${b.what} by ${name(a)}`);
      b = next;
    }
    return b.r - b.l > 0.5 && b.b - b.t > 0.5 ? b : null;
  };
  const boxes: Box[] = [];
  const visit = (el: Element) => {
    if (!el.checkVisibility({ visibilityProperty: true })) return;
    const own = el.parentElement === header ? null : box(el.getBoundingClientRect(), el.parentElement!, el, name(el));
    if (own) boxes.push(own);
    if (el.matches('select, input, textarea, datalist, svg')) return; // their insides are drawn by the browser
    for (const n of el.childNodes) {
      if (n instanceof Element) visit(n);
      else if (n.nodeType === Node.TEXT_NODE && n.textContent!.trim()) {
        const range = document.createRange();
        range.selectNodeContents(n);
        for (const r of range.getClientRects()) {
          const b = box(r, el, el, `"${n.textContent!.trim().slice(0, 30)}"`);
          if (b) boxes.push(b);
        }
      }
    }
  };
  for (const c of header.children) {
    if (!c.checkVisibility({ visibilityProperty: true })) continue;
    const r = c.getBoundingClientRect();
    if (r.width && r.height) boxes.push({ l: r.left, r: r.right, t: r.top, b: r.bottom, owner: owner(c), what: name(c) });
    visit(c);
  }
  const overlaps: string[] = [];
  for (const [i, a] of boxes.entries()) {
    for (const b of boxes.slice(i + 1)) {
      if (a.owner.contains(b.owner) || b.owner.contains(a.owner)) continue;
      if (Math.min(a.r, b.r) - Math.max(a.l, b.l) > 0.5 && Math.min(a.b, b.b) - Math.max(a.t, b.t) > 0.5) overlaps.push(`${a.what} × ${b.what}`);
    }
  }
  const outside = boxes.filter((b) => b.l < hr.left - 0.5 || b.r > hr.right + 0.5).map((b) => b.what);
  return {
    overlaps, cut: [...new Set(cut)], outside: [...new Set(outside)],
    scrollWidth: header.scrollWidth, clientWidth: header.clientWidth, height: header.offsetHeight,
    stickAt: getComputedStyle(document.documentElement).getPropertyValue('--header-h'),
  };
}

/** Waits for the next frame: what the page shows after a resize. */
async function frame(page: Page) {
  await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
}

/** Shows a view: a diff mode (with what it needs to show files), or the Snapshot view. */
async function show(page: Page, view: string) {
  if (view === 'snapshot') {
    await page.locator('header .display button').first().click();
    await expect(page.getByTestId('snap-rev')).toBeVisible();
    return;
  }
  if (await page.getByTestId('snap-rev').isVisible()) await page.locator('header .display button').last().click();
  await setMode(page, view);
  if (view === 'compare') {
    await page.getByTestId('compare-rev').fill('main');
    await page.getByTestId('compare-rev').press('Enter');
  }
  await expect(page.getByTestId('totals')).toBeVisible();
}

const VIEWS = ['working', 'commit', 'compare', 'stack', 'branch', 'snapshot'];

for (const lang of LANGS) {
  test(`the header fits in one row at 1400, 1280 and 1024 px, and in more without overlaps when narrower (${lang})`, async ({ page }) => {
    await page.addInitScript((l) => localStorage.setItem('lr:lang', l), lang);
    await open(page);
    await expect(page.locator('html')).toHaveAttribute('lang', { zh: 'zh-CN', en: 'en', ja: 'ja' }[lang]);
    const problems: string[] = [];
    for (const view of VIEWS) {
      await page.setViewportSize({ width: 1400, height: 900 });
      await show(page, view);
      for (const width of [...WIDTHS, ...NARROW]) {
        await page.setViewportSize({ width, height: 900 });
        await frame(page);
        const fit = await page.evaluate(measure);
        const at = `${lang} ${view} ${width}px`;
        for (const o of fit.overlaps) problems.push(`${at}: overlap ${o}`);
        for (const o of fit.cut) problems.push(`${at}: cut ${o}`);
        for (const o of fit.outside) problems.push(`${at}: outside the header ${o}`);
        if (fit.scrollWidth > fit.clientWidth) problems.push(`${at}: scrollWidth ${fit.scrollWidth} > clientWidth ${fit.clientWidth}`);
        if (fit.stickAt !== `${fit.height}px`) problems.push(`${at}: --header-h is ${fit.stickAt}, the header is ${fit.height}px high`);
        // One row at the widths the issue names.
        if (WIDTHS.includes(width) && fit.height > 60) problems.push(`${at}: ${fit.height}px high`);
      }
    }
    expect(problems).toEqual([]);
  });
}

/** The layout the header took and its height, and where what sticks below it sticks. */
function layout(): string {
  const h = document.querySelector('header')!;
  const flags = ['compact', 'icons', 'wrap'].filter((f) => h.hasAttribute(`data-${f}`)).join('+') || 'full';
  return `${flags} ${h.offsetHeight}px, --header-h ${getComputedStyle(document.documentElement).getPropertyValue('--header-h')}`;
}

// Turning the Snapshot to a revision or back to the working tree changes only which button is on
// (its text goes bold) and the field's value: at a width where that decides the layout, the
// header measures again, as it would after a resize.
for (const lang of LANGS) {
  test(`the header fits again when the Snapshot turns to a revision or back to the working tree (${lang})`, async ({ page }) => {
    await page.addInitScript((l) => localStorage.setItem('lr:lang', l), lang);
    await open(page);
    await show(page, 'snapshot');
    const working = page.getByTestId('snap-working');
    const turn = async (toRev: boolean) => {
      if (toRev) {
        await page.getByTestId('snap-rev').fill(env.main.slice(0, 12));
        await page.getByTestId('snap-rev').press('Enter');
        await expect(working).not.toHaveClass(/\bon\b/);
      } else {
        await working.click();
        await expect(working).toHaveClass(/\bon\b/);
      }
      await frame(page);
    };
    const at = async (width: number) => {
      await page.setViewportSize({ width, height: 900 });
      await frame(page);
      return page.evaluate(layout);
    };
    try {
      // Where the layout changes, showing a revision: a few pixels wider, the working tree's bold
      // button may need the next layout.
      await turn(true);
      const edges: number[] = [];
      let prev = { width: 1400, layout: await at(1400) };
      for (let width = 1392; width >= 400; width -= 8) {
        const now = await at(width);
        if (now !== prev.layout) {
          let [lo, hi] = [width, prev.width]; // lo lays out differently from hi
          while (hi - lo > 1) {
            const mid = (lo + hi) >> 1;
            if ((await at(mid)) === prev.layout) hi = mid;
            else lo = mid;
          }
          edges.push(hi);
        }
        prev = { width, layout: now };
      }
      expect(edges.length).toBeGreaterThan(0);
      // At each width near them, turn one way or the other, then see what a resize makes of it.
      const problems: string[] = [];
      let rev = true;
      for (const edge of edges) {
        for (let width = edge - 1; width <= edge + 6; width++) {
          await at(width);
          rev = !rev;
          await turn(rev);
          const turned = await page.evaluate(layout);
          await at(width + 200);
          const resized = await at(width);
          if (turned !== resized) problems.push(`${lang} ${width}px, to ${rev ? 'a revision' : 'the working tree'}: ${turned}; after a resize ${resized}`);
        }
      }
      expect(problems).toEqual([]);
    } finally {
      await page.setViewportSize({ width: 1400, height: 900 });
      if (!(await working.getAttribute('class'))?.match(/\bon\b/)) await working.click();
      await expect(working).toHaveClass(/\bon\b/);
      await page.locator('header .display button').last().click();
    }
  });
}

// Picking a file in the sidebar (opened with ☰ over the content in a narrow window) puts its section
// just below the header, however many rows the header takes: none of the section is behind it, so
// its sticky file header doesn't slide down over the first rows of the diff.
test('a file picked in the sidebar starts below the header, also when the header wraps', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const problems: string[] = [];
  for (const width of [1400, 640, 520]) {
    await page.setViewportSize({ width, height: 600 });
    await frame(page);
    for (const path of [SPLIT, TEST]) {
      await page.evaluate(() => window.scrollTo(0, 0));
      if (!(await page.getByTestId('files').isVisible())) await page.locator('header .files-toggle').click();
      await page.locator(`aside [data-path="${path}"]`).click();
      await frame(page);
      const at = await file(page, path).evaluate((sec) => ({
        top: Math.round(sec.getBoundingClientRect().top),
        header: document.querySelector('header')!.offsetHeight,
      }));
      if (at.top !== at.header + 12) problems.push(`${width}px ${path}: the section starts at ${at.top}px, the header is ${at.header}px high`);
    }
  }
  expect(problems).toEqual([]);
});

// Short of room the number of files goes from the totals; with more than one kind of file there
// is no tooltip either, but screen readers still hear it: it names the totals.
test('the totals keep the number of files in their name when the header is compact', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const totals = page.getByTestId('totals');
  await expect(totals).toHaveClass(/\bhas-kinds\b/);
  const nfiles = (await totals.locator('.nfiles').textContent())!;
  expect(nfiles).toMatch(/^\d+ 个文件$/);
  try {
    let width = 1400;
    for (; width >= 400; width -= 20) {
      await page.setViewportSize({ width, height: 900 });
      await frame(page);
      if (await page.locator('header[data-compact]').count()) break;
    }
    expect(width).toBeGreaterThanOrEqual(400);
    await expect(totals.locator('.nfiles')).toBeHidden();
    await expect(page.getByRole('group', { name: `${nfiles} · 此视图中改动的总行数` })).toBeVisible();
  } finally {
    await page.setViewportSize({ width: 1400, height: 900 });
  }
});
