// Narrower desktop windows: the diff keeps room to be read.
// - The chat sits beside the diff only where the diff keeps at least 640px next to it: from 1361px
//   wide with the file tree at its default 300px, from 1060px with the tree hidden. Narrower, it
//   opens over the diff, below the header, with a shadow on its edge; ✕ and Escape close it.
// - Below 960px the file tree starts closed, whatever was remembered for wider windows; ☰ or f
//   opens it over the content, and picking a file, a click beside it, Escape, ☰ or f close it. None
//   of that changes what's remembered: wider again, the tree is shown or hidden as it was. Its
//   dragged width still applies.
// - Dialogs and the HTML preview's comment column stay inside the window.
import { mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { SPLIT, TRASH, env, file, open, openFile, setMode, snapshotView } from './helpers';

const HEIGHT = 800;
/** The least room the diff keeps at any of the widths, measured as a file's section. */
const MIN_DIFF = 600;
const DIR = 'p29narrow';

test.beforeAll(() => {
  mkdirSync(join(env.repo, DIR), { recursive: true });
  writeFileSync(join(env.repo, DIR, 'note.txt'), 'one\n');
  writeFileSync(join(env.repo, DIR, 'page.html'), '<!doctype html>\n<title>Narrow</title>\n<h1>A page</h1>\n<p>Some text.</p>\n');
});

test.afterAll(() => {
  rmSync(join(env.repo, DIR), { recursive: true, force: true });
  rmSync(join(env.repo, TRASH), { recursive: true, force: true });
});

type Box = { left: number; right: number; top: number; bottom: number; width: number; height: number };

async function box(l: Locator): Promise<Box> {
  return l.evaluate((el) => {
    const r = el.getBoundingClientRect();
    return { left: r.left, right: r.right, top: r.top, bottom: r.bottom, width: r.width, height: r.height };
  });
}

/** Waits for the next frame: what the page shows after a resize. */
async function frame(page: Page) {
  await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
}

async function resize(page: Page, width: number) {
  await page.setViewportSize({ width, height: HEIGHT });
  await frame(page);
}

const headerHeight = (page: Page) => page.evaluate(() => document.querySelector('header')!.offsetHeight);
const shadow = (l: Locator) => l.evaluate((el) => getComputedStyle(el).boxShadow);
/** Whether what the page shows at a point (the topmost element there) is inside the element. */
const onTop = (l: Locator, x: number, y: number) => l.evaluate((el, [px, py]) => el.contains(document.elementFromPoint(px, py)), [x, y]);

/** The remembered settings of the file tree: shown or hidden (per repo), and its dragged width. */
const filePrefs = (page: Page) => page.evaluate(() =>
  Object.fromEntries(Object.entries(localStorage).filter(([k]) => k.endsWith(':files') || k === 'lr:files-width')));

test('with the chat open the diff keeps its room at 1600, 1280 and 1024 px: the chat docks only where there is room', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const chat = page.getByTestId('chat');
  const button = page.locator('header .chat-toggle');
  const main = page.locator('main');
  const section = file(page, SPLIT);
  try {
    for (const width of [1600, 1280, 1024]) {
      await resize(page, width);
      if (await chat.isVisible()) await button.click();
      const closed = await box(main);
      await button.click();
      await expect(chat).toBeVisible();
      await frame(page);
      const m = await box(main);
      const c = await box(chat);
      expect((await box(section)).width, `${width}px: the diff's width with the chat open`).toBeGreaterThanOrEqual(MIN_DIFF);
      if (width === 1600) {
        // Beside the diff.
        expect(c.left, `${width}px: the chat docks beside the diff`).toBeGreaterThanOrEqual(m.right - 0.5);
      } else {
        // Over the diff, which keeps the width it has without the chat; right below the header,
        // down to the bottom of the window, with a shadow on its edge.
        expect(m.width, `${width}px: the diff keeps its width under the chat`).toBe(closed.width);
        expect(c.left, `${width}px: the chat is over the diff`).toBeLessThan(m.right - 100);
        expect(c.right).toBe(width);
        expect(c.top).toBe(await headerHeight(page));
        expect(c.bottom).toBe(HEIGHT);
        expect(await shadow(chat)).not.toBe('none');
        // Over the file headers too, which stick below the header as the page scrolls.
        await page.evaluate(() => window.scrollTo(0, 400));
        await frame(page);
        const c2 = await box(chat);
        expect(await onTop(chat, c2.left + 30, c2.top + 15), `${width}px: the chat is on top`).toBe(true);
        await page.evaluate(() => window.scrollTo(0, 0));
      }
      // ✕ closes it, and the focus goes back to the chat button.
      await chat.getByRole('button', { name: '关闭 (c)' }).click();
      await expect(chat).toBeHidden();
      await expect(button).toBeFocused();
      // c opens it in the box; Escape closes it where it is over the diff, not where it docks.
      await page.keyboard.press('c');
      await expect(page.getByTestId('chat-input')).toBeFocused();
      await page.keyboard.press('Escape');
      if (width === 1600) {
        await expect(chat).toBeVisible();
        await button.click();
      } else {
        await expect(chat).toBeHidden();
        await expect(button).toBeFocused();
      }
      await expect(chat).toBeHidden();
    }

    // With the file tree hidden there is room to dock at 1280 px.
    await resize(page, 1280);
    await page.keyboard.press('f');
    await expect(page.getByTestId('files')).toHaveCount(0);
    await button.click();
    await frame(page);
    expect((await box(chat)).left).toBeGreaterThanOrEqual((await box(main)).right - 0.5);
    expect((await box(section)).width).toBeGreaterThanOrEqual(MIN_DIFF);
    await button.click();
    await page.keyboard.press('f');
    await expect(page.getByTestId('files')).toBeVisible();
  } finally {
    if (await chat.isVisible()) await button.click();
    await expect(chat).toBeHidden();
    await page.setViewportSize({ width: 1400, height: 900 });
  }
});

test('below 960 px the file tree starts closed, opens over the content and closes when a file is picked', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const files = page.getByTestId('files');
  const toggle = page.locator('header .files-toggle');
  const main = page.locator('main');
  const before = await filePrefs(page);
  try {
    // Beside the diff at 1600, 1280 and 1024 px.
    for (const width of [1600, 1280, 1024]) {
      await resize(page, width);
      await expect(files, `${width}px`).toBeVisible();
      expect((await box(main)).left, `${width}px: the diff starts after the file tree`).toBeGreaterThanOrEqual((await box(files)).right - 0.5);
    }

    // Narrower, it closes; and a page opened at that width starts with it closed.
    await resize(page, 900);
    await expect(files).toHaveCount(0);
    await page.reload();
    await expect(page.locator('main[aria-busy="false"] section.file').first()).toBeVisible();
    await expect(files).toHaveCount(0);
    const closed = await box(main);
    expect(closed.left).toBe(0);

    // ☰ opens it over the content, below the header, with a shadow; the focus goes into it.
    await toggle.click();
    await expect(files).toBeVisible();
    await expect(files).toBeFocused();
    await frame(page);
    const f = await box(files);
    expect(await box(main)).toEqual(closed); // the diff doesn't move
    expect(f.left).toBe(0);
    expect(f.width).toBe(300);
    expect(f.top).toBe(await headerHeight(page));
    expect(await shadow(files)).not.toBe('none');
    expect(await onTop(files, f.left + 150, f.top + 200)).toBe(true);
    // Escape closes it and gives the focus back to ☰.
    await page.keyboard.press('Escape');
    await expect(files).toHaveCount(0);
    await expect(toggle).toBeFocused();
    // f opens and closes it.
    await page.locator('body').press('f');
    await expect(files).toBeVisible();
    await page.keyboard.press('f');
    await expect(files).toHaveCount(0);
    // A click beside it closes it.
    await toggle.click();
    await expect(files).toBeVisible();
    await page.mouse.click(f.right + 200, 400);
    await expect(files).toHaveCount(0);
    // Picking a file closes it, and the file's section is just below the header.
    await toggle.click();
    await page.locator(`aside [data-path="${SPLIT}"]`).click();
    await expect(files).toHaveCount(0);
    await frame(page);
    expect(Math.round((await box(file(page, SPLIT))).top)).toBe((await headerHeight(page)) + 12);
    // So does picking one in the Snapshot view.
    await snapshotView(page);
    await toggle.click();
    await openFile(page, `${DIR}/note.txt`);
    await expect(files).toHaveCount(0);
    await page.locator('header .display button').last().click();
    expect(await filePrefs(page)).toEqual(before);

    // Wider again it is beside the diff, as remembered.
    await resize(page, 1400);
    await expect(files).toBeVisible();

    // Hidden in a wide window: closed when narrow, opened there over the content, and still
    // hidden when wide again.
    await page.keyboard.press('f');
    await expect(files).toHaveCount(0);
    const hidden = await filePrefs(page);
    await resize(page, 900);
    await expect(files).toHaveCount(0);
    await toggle.click();
    await expect(files).toBeVisible();
    await resize(page, 1400);
    await expect(files).toHaveCount(0);
    expect(await filePrefs(page)).toEqual(hidden);
    await page.keyboard.press('f');
    await expect(files).toBeVisible();

    // A dragged width applies both ways.
    await page.evaluate(() => localStorage.setItem('lr:files-width', '420'));
    await page.reload();
    await expect(files).toBeVisible();
    expect((await box(files)).width).toBe(420);
    await resize(page, 900);
    await toggle.click();
    await expect(files).toBeVisible();
    expect((await box(files)).width).toBe(420);
    await page.keyboard.press('Escape');
  } finally {
    // The settings as they were.
    await page.evaluate((kept) => {
      for (const k of Object.keys(localStorage)) if (k.endsWith(':files') || k === 'lr:files-width') localStorage.removeItem(k);
      for (const [k, v] of Object.entries(kept)) localStorage.setItem(k, v);
    }, before);
    await page.setViewportSize({ width: 1400, height: 900 });
    await page.reload();
    await expect(files).toBeVisible();
  }
});

test("dialogs and the HTML preview's comment column stay inside the window at 1600, 1280 and 1024 px", async ({ page }) => {
  const WIDTHS = [1600, 1280, 1024];
  const problems: string[] = [];
  /** Checks the element at each width (it stays open while the window is resized). */
  const check = async (what: string, l: Locator, extra?: (width: number) => Promise<void>) => {
    await expect(l).toBeVisible();
    for (const width of WIDTHS) {
      await resize(page, width);
      const b = await box(l);
      if (b.left < -0.5 || b.top < -0.5 || b.right > width + 0.5 || b.bottom > HEIGHT + 0.5) {
        problems.push(`${width}px: ${what} is at ${Math.round(b.left)}–${Math.round(b.right)} × ${Math.round(b.top)}–${Math.round(b.bottom)}`);
      }
      await extra?.(width);
    }
    await resize(page, 1400);
  };
  const path = `${DIR}/note.txt`;
  await open(page);
  try {
    await page.locator('header button.primary').click();
    await check('the submit dialog', page.getByTestId('submit-dialog'));
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('submit-dialog')).toBeHidden();

    await snapshotView(page);
    await page.locator('aside [data-act="trash"]').click();
    await check('the trash dialog', page.getByTestId('trash-dialog'));
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('trash-dialog')).toBeHidden();

    await page.locator(`aside [data-path="${path}"]`).click({ button: 'right' });
    await page.getByTestId('fs-menu').locator('[data-act="new-file"]').click();
    await check('the new file dialog', page.getByTestId('fs-dialog'));
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('fs-dialog')).toBeHidden();

    // A save that finds the file changed on disk asks what to do.
    await openFile(page, path);
    await page.getByTestId('snap-file').locator('[data-act="edit"]').click();
    await page.getByTestId('editor-text').fill('mine\n');
    writeFileSync(join(env.repo, path), 'theirs\n');
    await expect(page.getByTestId('file-changed')).toBeVisible();
    await page.keyboard.press('Control+s');
    const conflict = page.getByTestId('conflict-dialog');
    await check('the conflict dialog', conflict);
    await conflict.locator('[data-act="conflict-reload"]').click();
    await expect(conflict).toBeHidden();
    await expect(page.getByTestId('dirty')).toBeHidden();

    // A page without comments starts with its comment column folded away: the page takes the
    // preview's whole width, and the column's button stays in the window.
    await openFile(page, `${DIR}/page.html`);
    await expect(page.getByTestId('preview-frame')).toBeVisible();
    await expect(page.getByTestId('preview-cards')).toBeHidden();
    await check("the comment column's button", page.getByTestId('cards-toggle'), async (width) => {
      const pv = await box(page.getByTestId('preview-frame'));
      const bar = await box(page.getByTestId('preview-bar'));
      if (Math.abs(pv.width - bar.width) > 0.5) problems.push(`${width}px: the page is ${pv.width}px wide, the preview ${bar.width}px`);
    });
    // Shown, the column takes no more than half of the preview.
    await page.getByTestId('cards-toggle').click();
    await check('the comment column', page.getByTestId('preview-cards'), async (width) => {
      const pv = await box(page.getByTestId('preview-frame'));
      const cards = await box(page.getByTestId('preview-cards'));
      if (pv.width < cards.width) problems.push(`${width}px: the page is ${pv.width}px wide, the comment column ${cards.width}px`);
    });
    expect(problems).toEqual([]);
  } finally {
    await page.setViewportSize({ width: 1400, height: 900 });
    await page.evaluate(() => Object.keys(localStorage).filter((k) => k.endsWith(':previewCards')).forEach((k) => localStorage.removeItem(k)));
    writeFileSync(join(env.repo, path), 'one\n');
    if (await page.getByTestId('snap-rev').isVisible()) await page.locator('header .display button').last().click();
  }
});
