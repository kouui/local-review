// The HTML preview draws an element's comment on the element it is about, found by the server's
// rule (tag and text, the path telling apart elements alike: internal/anchor/locate.go), not on
// whatever the file's path for it leads to on the page: the page's scripts may put elements
// before it, or take it away. An element the page doesn't have gets no mark, and its card says
// it isn't on the page; the page changing later moves the marks along.
import { mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { expect, test, type FrameLocator, type Page } from '@playwright/test';
import { api, env, open, settled } from './helpers';

const PAGE = 'shifted/index.html';
// The page's script puts a paragraph before the first one and takes the last one away.
const html = `<!doctype html>
<html><head><meta charset="utf-8"><title>Shifted</title>
<style>body { font-family: sans-serif; margin: 24px; } p { margin: 6px 0; padding: 4px; }</style></head>
<body><main>
<h1>Shifted</h1>
<p>Keep the receipt.</p>
<p>Tip what you like.</p>
<p>Split it evenly.</p>
</main>
<script>
document.querySelector('main > h1').after(Object.assign(document.createElement('p'), { textContent: 'Added by the page script.' }));
document.querySelectorAll('main > p')[3].remove();
</script>
</body></html>
`;

// The tests build on each other's comments.
test.describe.configure({ mode: 'serial' });
const ids: string[] = [];

test.beforeAll(() => {
  mkdirSync(dirname(join(env.repo, PAGE)), { recursive: true });
  writeFileSync(join(env.repo, PAGE), html);
});

test.afterAll(async () => {
  rmSync(join(env.repo, dirname(PAGE)), { recursive: true, force: true });
  for (const id of ids) await api(`/api/comments/${id}/delete`, {});
});

const cards = (page: Page) => page.getByTestId('preview-cards');
const card = (page: Page, id: string) => cards(page).locator(`[data-card="${id}"]`);
const marks = (frame: FrameLocator, id: string) => frame.locator(`local-review-layer [data-mark="${id}"]`);

/** Whether the mark's box sits on the element. */
async function markOn(frame: FrameLocator, id: string, target: string) {
  const m = await marks(frame, id).first().boundingBox();
  const el = await frame.locator(target).boundingBox();
  return !!m && !!el && Math.abs(m.x - el.x) < 2 && Math.abs(m.y - el.y) < 2 && Math.abs(m.height - el.height) < 2;
}

async function show(page: Page, js: boolean): Promise<FrameLocator> {
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await settled(page);
  await page.locator(`aside [data-path="${PAGE}"]`).click();
  const frame = page.frameLocator('[data-testid=preview-frame]');
  await expect(frame.locator('h1')).toHaveText('Shifted');
  if (!js) {
    await page.getByTestId('page-js').uncheck();
    await expect(page.getByTestId('preview-frame')).toHaveAttribute('src', /\/nojs\/shifted\/index\.html$/);
  }
  await expect(frame.locator('main > p').first()).toHaveText(js ? 'Added by the page script.' : 'Keep the receipt.');
  return frame;
}

test.afterEach(async ({ page }) => {
  await page.evaluate(() => Object.keys(localStorage).filter((k) => k.endsWith(':snapJS')).forEach((k) => localStorage.removeItem(k)));
});

test("a mark is drawn on its element when the page's script put a paragraph before it", async ({ page }) => {
  // A comment on "Split it evenly.", which the page's script takes away, made from the file.
  const gone = await api<{ id: string }>('/api/comments', {
    body: 'Evenly by person?', target: { path: PAGE }, selector: { type: 'html-element', css: 'body > main > p:nth-of-type(3)' },
  });
  ids.push(gone.id);

  const frame = await show(page, true);
  const paras = frame.locator('main > p');
  await expect(paras).toHaveText(['Added by the page script.', 'Keep the receipt.', 'Tip what you like.']);
  // With the page's scripts, comment on "Keep the receipt.": the first paragraph of the file,
  // the second on the page.
  await page.getByTestId('pick-element').click();
  await paras.nth(1).click();
  const form = cards(page).getByTestId('comment-form');
  await form.locator('textarea').fill('Which receipt?');
  await form.getByRole('button', { name: '添加 review 评论' }).click();
  await expect(form).toHaveCount(0);
  const keep = (await cards(page).locator('[data-card]').filter({ hasText: 'Which receipt?' }).getAttribute('data-card'))!;
  ids.push(keep);
  // The file has it first: its path there leads to the script's paragraph on the page.
  const { comments } = await api<{ comments: { id: string; selector: { css: string } }[] }>('/api/comments');
  expect(comments.find((c) => c.id === keep)?.selector.css).toBe('body > main > p:nth-of-type(1)');
  await page.getByTestId('pick-element').click();

  // Drawn on "Keep the receipt.", not on the paragraph the script put first.
  await expect.poll(() => markOn(frame, keep, 'main > p >> nth=1')).toBe(true);
  expect(await markOn(frame, keep, 'main > p >> nth=0')).toBe(false);
  await expect(marks(frame, keep)).toHaveCount(1);
  await expect(card(page, keep).locator('.missing')).toHaveCount(0);

  // "Split it evenly." isn't on the page: no mark (not one on "Tip what you like.", where its
  // path leads now), and its card says so.
  await expect(card(page, gone.id).locator('.missing')).toHaveText('页面上找不到');
  await expect(marks(frame, gone.id)).toHaveCount(0);
  await expect(card(page, gone.id).getByTestId('card-show')).toBeDisabled();
  await expect(frame.locator('local-review-layer [data-mark]')).toHaveCount(1);

  // The page changes later: the marks follow. Another paragraph first, then the commented one
  // taken away, then back again.
  await paras.first().evaluate((p) => p.before(Object.assign(document.createElement('p'), { textContent: 'Added later.' })));
  await expect.poll(() => markOn(frame, keep, 'main > p >> nth=2')).toBe(true);
  await paras.nth(2).evaluate((p) => {
    (window as unknown as { kept: Element }).kept = p;
    p.remove();
  });
  await expect(marks(frame, keep)).toHaveCount(0);
  await expect(card(page, keep).locator('.missing')).toHaveText('页面上找不到');
  await paras.nth(1).evaluate((p) => p.after((window as unknown as { kept: Element }).kept));
  await expect.poll(() => markOn(frame, keep, 'main > p >> nth=2')).toBe(true);
  await expect(card(page, keep).locator('.missing')).toHaveCount(0);
});

test('without the page script, the marks are on the elements as the file has them', async ({ page }) => {
  const [gone, keep] = ids;
  const frame = await show(page, false);
  await expect(frame.locator('main > p')).toHaveText(['Keep the receipt.', 'Tip what you like.', 'Split it evenly.']);
  await expect.poll(() => markOn(frame, keep, 'main > p >> nth=0')).toBe(true);
  await expect.poll(() => markOn(frame, gone, 'main > p >> nth=2')).toBe(true);
  await expect(cards(page).locator('.missing')).toHaveCount(0);
});

test('a text comment is drawn on its text when the page script put a paragraph before it', async ({ page }) => {
  const frame = await show(page, true);
  const tip = frame.locator('main > p').nth(2);
  await expect(tip).toHaveText('Tip what you like.');
  await page.getByTestId('pick-text').click();
  await tip.evaluate((p) => {
    const r = document.createRange();
    r.selectNodeContents(p);
    getSelection()!.removeAllRanges();
    getSelection()!.addRange(r);
    p.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }));
  });
  await frame.locator('local-review-layer button[data-comment]').click();
  const form = cards(page).getByTestId('comment-form');
  await form.locator('textarea').fill('How much?');
  await form.getByRole('button', { name: '添加 review 评论' }).click();
  await expect(form).toHaveCount(0);
  const id = (await cards(page).locator('[data-card]').filter({ hasText: 'How much?' }).getAttribute('data-card'))!;
  ids.push(id);
  await expect.poll(async () => {
    const m = await marks(frame, id).first().boundingBox();
    const p = await tip.boundingBox();
    return !!m && !!p && m.y >= p.y - 1 && m.y + m.height <= p.y + p.height + 1;
  }).toBe(true);
  await expect(card(page, id).locator('.missing')).toHaveCount(0);
});
