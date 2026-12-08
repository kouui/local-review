// The HTML preview's comment column folds away. Its button, in the preview's bar, counts the
// page's threads and open forms. Until the reviewer uses it, a page with threads or forms shows the
// column and one without has it folded away; once they do, their choice is kept (per repo, over a
// reload) for every page. Folded away, the page takes the whole width, and anything that puts
// something in the column (a pick, the file's comment button, a badge clicked on the page) shows it
// again, so that a form is never opened out of sight.
import { mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test, type FrameLocator, type Locator, type Page } from '@playwright/test';
import { api, dropComments, env, open, openFile, settled } from './helpers';

const DIR = 'p34cards';
const EMPTY = `${DIR}/empty.html`;
const COMMENTED = `${DIR}/commented.html`;
const doc = (title: string) => `<!doctype html>\n<html><body>\n<h1>${title}</h1>\n<p id="text">Some text to comment on.</p>\n</body></html>\n`;
const ids: string[] = [];
let commented = '';

test.beforeAll(async () => {
  mkdirSync(join(env.repo, DIR), { recursive: true });
  writeFileSync(join(env.repo, EMPTY), doc('Empty'));
  writeFileSync(join(env.repo, COMMENTED), doc('Commented'));
  const c = await api<{ id: string }>('/api/comments', {
    body: 'A heading for this?', target: { path: COMMENTED }, selector: { type: 'html-element', css: 'body > h1' },
  });
  commented = c.id;
  ids.push(c.id);
});

test.afterAll(async () => {
  rmSync(join(env.repo, DIR), { recursive: true, force: true });
  await dropComments(ids);
});

test.afterEach(async ({ page }) => {
  await page.evaluate(() => Object.keys(localStorage).filter((k) => k.endsWith(':previewCards')).forEach((k) => localStorage.removeItem(k)));
});

const toggle = (p: Page) => p.getByTestId('cards-toggle');
const cards = (p: Page) => p.getByTestId('preview-cards');
const form = (p: Page) => cards(p).getByTestId('comment-form');
const frameOf = (p: Page) => p.frameLocator('[data-testid=preview-frame]');

/** Opens a page of the spec in the Snapshot view, rendered; returns its frame. */
async function show(p: Page, path: string, reload = true): Promise<FrameLocator> {
  if (reload) {
    await open(p);
    await p.getByRole('button', { name: '快照', exact: true }).click();
    await settled(p);
  }
  await openFile(p, path);
  const frame = frameOf(p);
  await expect(frame.locator('h1')).toHaveText(path === EMPTY ? 'Empty' : 'Commented');
  return frame;
}

const width = (l: Locator) => l.evaluate((el) => el.getBoundingClientRect().width);

/** Whether the column is folded away: hidden, its button says so, and the page takes the whole width. */
async function folded(p: Page) {
  await expect(cards(p)).toBeHidden();
  await expect(toggle(p)).toHaveAttribute('aria-expanded', 'false');
  await expect(toggle(p)).toHaveAttribute('title', '显示评论栏');
  await expect.poll(async () => Math.abs(await width(p.getByTestId('preview-frame')) - await width(p.getByTestId('preview-bar')))).toBeLessThan(0.5);
}

/** Whether the column is shown beside the page. */
async function shown(p: Page) {
  await expect(cards(p)).toBeVisible();
  await expect(toggle(p)).toHaveAttribute('aria-expanded', 'true');
  await expect(toggle(p)).toHaveAttribute('title', '收起评论栏');
  const bar = await width(p.getByTestId('preview-bar'));
  await expect.poll(async () => await width(p.getByTestId('preview-frame')) + await width(cards(p))).toBeCloseTo(bar, 0);
}

const remembered = (p: Page) => p.evaluate(() =>
  Object.entries(localStorage).filter(([k]) => k.endsWith(':previewCards')).map(([, v]) => v));

test('a page without comments has the column folded away, one with comments has it shown', async ({ page: p }) => {
  await show(p, EMPTY);
  await expect(toggle(p)).toHaveAttribute('aria-controls', await cards(p).getAttribute('id') ?? 'none');
  await expect(p.getByTestId('cards-count')).toHaveText('0');
  await folded(p);

  await show(p, COMMENTED, false);
  await expect(p.getByTestId('cards-count')).toHaveText('1');
  await shown(p);
  await expect(cards(p).locator(`[data-card="${commented}"]`)).toBeVisible();

  // Not a choice of the reviewer's: the next page decides by its own comments again.
  await show(p, EMPTY, false);
  await folded(p);
  expect(await remembered(p)).toEqual([]);
});

test('the button folds and shows the column, by mouse or keyboard, and the choice is kept over a reload', async ({ page: p }) => {
  await show(p, COMMENTED);
  await shown(p);
  await toggle(p).click();
  await folded(p);
  expect(await remembered(p)).toEqual(['0']);
  // Kept over a reload, though the page has comments.
  await show(p, COMMENTED);
  await folded(p);
  await expect(p.getByTestId('cards-count')).toHaveText('1');

  // The keyboard: Enter and Space on the button.
  await toggle(p).focus();
  await p.keyboard.press('Enter');
  await shown(p);
  expect(await remembered(p)).toEqual(['1']);
  await p.keyboard.press('Space');
  await folded(p);
  await p.keyboard.press('Space');
  await shown(p);

  // Shown is kept too, for a page without comments as well.
  await show(p, EMPTY);
  await shown(p);
  await expect(cards(p)).toContainText('还没有评论');
  await toggle(p).click();
  await folded(p);
  await show(p, EMPTY);
  await folded(p);
});

test('folded away, a pick, the file comment button or a badge shows the column with what it opened', async ({ page: p }) => {
  // The reviewer folded the column away.
  let frame = await show(p, COMMENTED);
  await toggle(p).click();
  await folded(p);

  // Picking an element: the form shows, with the focus in it.
  frame = await show(p, EMPTY, false);
  await folded(p);
  await p.getByTestId('pick-element').click();
  await frame.locator('h1').click();
  await shown(p);
  await expect(form(p).getByTestId('form-where')).toHaveText('元素 body > h1 "Empty"');
  await expect(form(p).locator('textarea')).toBeFocused();
  // Closing the form leaves the column shown, until the button folds it away again; the choice
  // remembered stays the reviewer's.
  await form(p).getByRole('button', { name: '取消' }).click();
  await expect(form(p)).toHaveCount(0);
  await shown(p);
  await toggle(p).click();
  await folded(p);
  expect(await remembered(p)).toEqual(['0']);

  // Selecting text.
  await p.getByTestId('pick-text').click();
  await frame.locator('#text').evaluate((el) => {
    const r = document.createRange();
    r.setStart(el.firstChild!, 0);
    r.setEnd(el.firstChild!, 'Some text'.length);
    getSelection()!.removeAllRanges();
    getSelection()!.addRange(r);
    el.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }));
  });
  await frame.locator('local-review-layer button[data-comment]').click();
  await shown(p);
  await expect(form(p).getByTestId('form-where')).toHaveText('文字 "Some text"');
  await expect(form(p).locator('textarea')).toBeFocused();
  await form(p).getByRole('button', { name: '取消' }).click();
  await toggle(p).click();
  await folded(p);
  await p.getByTestId('pick-text').click(); // back to browsing

  // The file header's comment button.
  await p.getByTestId('snap-file').getByRole('button', { name: '评论整个文件' }).click();
  await shown(p);
  await expect(form(p).getByTestId('form-where')).toHaveText('整个文件');
  await expect(form(p).locator('textarea')).toBeFocused();
  await form(p).getByRole('button', { name: '取消' }).click();

  // Another page: folded away again, as chosen. A click on a comment's badge on the page shows
  // its card.
  frame = await show(p, COMMENTED, false);
  await folded(p);
  const badge = frame.locator(`local-review-layer [data-badge="${commented}"]`);
  await expect(badge).toHaveText('1');
  await badge.click();
  await shown(p);
  await expect(cards(p).locator(`[data-card="${commented}"]`)).toHaveClass(/flash/);
  expect(await remembered(p)).toEqual(['0']);
});

test('folded away again over a draft, the file comment button shows the column with the draft kept', async ({ page: p }) => {
  await show(p, COMMENTED);
  await toggle(p).click();
  await folded(p);
  await show(p, EMPTY, false);
  await folded(p);
  const button = p.getByTestId('snap-file').getByRole('button', { name: '评论整个文件' });
  await button.click();
  await shown(p);
  await form(p).locator('textarea').fill('A draft to keep');
  // The button folds the column away over the form, which keeps what is typed.
  await toggle(p).click();
  await folded(p);
  await expect(p.getByTestId('cards-count')).toHaveText('1');

  // Asked for again, the form already open shows, with its draft and the focus.
  await button.click();
  await shown(p);
  await expect(form(p)).toHaveCount(1);
  await expect(form(p).locator('textarea')).toHaveValue('A draft to keep');
  await expect(form(p).locator('textarea')).toBeFocused();
  expect(await remembered(p)).toEqual(['0']);
  await form(p).getByRole('button', { name: '取消' }).click();
  await expect(form(p)).toHaveCount(0);
});

test('the button counts the threads and forms as they are added and deleted', async ({ page: p }) => {
  const frame = await show(p, EMPTY);
  const count = p.getByTestId('cards-count');
  await expect(count).toHaveText('0');
  await expect(toggle(p)).toHaveAccessibleName('评论 0');
  await p.getByTestId('pick-element').click();
  await frame.locator('h1').click();
  await expect(count).toHaveText('1');
  await form(p).locator('textarea').fill('Is this the title?');
  await form(p).getByRole('button', { name: '添加 review 评论' }).click();
  await expect(form(p)).toHaveCount(0);
  const card = cards(p).locator('[data-card]').filter({ hasText: 'Is this the title?' });
  ids.push((await card.getAttribute('data-card'))!);
  await expect(count).toHaveText('1');
  // A form beside the card.
  await frame.locator('#text').click();
  await expect(form(p)).toBeVisible();
  await expect(count).toHaveText('2');
  await form(p).getByRole('button', { name: '取消' }).click();
  await expect(count).toHaveText('1');
  await p.getByTestId('pick-element').click(); // back to browsing

  // Deleted: none left, and the column, which the reviewer never chose, folds away again.
  p.once('dialog', (d) => void d.accept());
  await card.getByRole('button', { name: '删除' }).click();
  await expect(card).toHaveCount(0);
  await expect(count).toHaveText('0');
  await folded(p);
});
