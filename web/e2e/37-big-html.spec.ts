// An HTML page bigger than the source view shows (about 5 MB: its images are inline, as data:
// URIs) in the Snapshot view: rendered from the preview, in the working tree and at a commit, with
// its images; its elements and text take comments, which stay on them after a reload, and the
// commit shows them too (its file is the same) with its own; as source it is a notice that it is
// too large, its threads listed above it. A page bigger than the preview serves (64 MB) is a
// notice rendered too. A binary one (a NUL in its first 8000 bytes) is a binary file, at any size.
import { execFileSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { mkdirSync, rmSync, statSync, truncateSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { deflateSync } from 'node:zlib';
import { expect, test, type FrameLocator, type Page } from '@playwright/test';
import { api, dropComments, env, open, openFile, snapshotView } from './helpers';

const DIR = 'big37';
const PAGE = `${DIR}/figures.html`;
const HUGE = `${DIR}/huge.html`;
const BLOB = `${DIR}/blob.html`;
const at = (p: string) => join(env.repo, p);

/** A PNG of random grey pixels, which doesn't compress: about w × h bytes. */
function noisePNG(w: number, h: number): Buffer {
  const crc = (b: Buffer) => {
    let c = 0xffffffff;
    for (const x of b) {
      c ^= x;
      for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type: string, data: Buffer) => {
    const body = Buffer.concat([Buffer.from(type, 'latin1'), data]);
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const sum = Buffer.alloc(4);
    sum.writeUInt32BE(crc(body));
    return Buffer.concat([len, body, sum]);
  };
  const raw = randomBytes((w + 1) * h);
  for (let y = 0; y < h; y++) raw[y * (w + 1)] = 0;
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr.set([8, 0, 0, 0, 0], 8); // 8-bit greyscale
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk('IHDR', ihdr),
    chunk('IDAT', deflateSync(raw, { level: 0 })), chunk('IEND', Buffer.alloc(0))]);
}

const FIGURES = 4;
const html = (() => {
  const sections = Array.from({ length: FIGURES }, (_, i) => `<section>
  <h2>Figure ${i + 1}</h2>
  <p>Figure ${i + 1} shows the measured values.</p>
  <img alt="" src="data:image/png;base64,${noisePNG(1000, 1000).toString('base64')}" width="200" height="200">
</section>
`).join('');
  return `<!doctype html>\n<html>\n<head><title>Figures</title></head>\n<body>\n<h1>Figures</h1>\n${sections}</body>\n</html>\n`;
})();
let commit = '';
const ids: string[] = [];

test.describe.configure({ mode: 'serial' });

test.beforeAll(() => {
  mkdirSync(at(DIR), { recursive: true });
  writeFileSync(at(PAGE), html);
  // Bigger than the preview serves: a sparse file, nothing written past its start.
  writeFileSync(at(HUGE), '<!doctype html>\n<p>Huge</p>\n');
  truncateSync(at(HUGE), 64 * 1024 * 1024 + 1);
  // Binary, as git has it: a NUL near its start.
  writeFileSync(at(BLOB), `<!doctype html>\n<p>Blob\0</p>\n${' '.repeat(3 << 20)}`);
  // The page in a commit that no branch points to (the repo's refs stay as they are).
  const index = join(env.repo, '.git', 'lr-e2e37-index');
  const genv = { ...process.env, GIT_INDEX_FILE: index };
  const git = (...args: string[]) => execFileSync('git', args, { cwd: env.repo, env: genv, encoding: 'utf8' }).trim();
  git('read-tree', 'HEAD');
  git('add', PAGE);
  commit = git('commit-tree', git('write-tree'), '-p', 'HEAD', '-m', 'figures');
  rmSync(index, { force: true });
});

test.afterAll(async () => {
  rmSync(at(DIR), { recursive: true, force: true });
  await dropComments(ids);
});

const frameOf = (page: Page) => page.frameLocator('[data-testid=preview-frame]');
const card = (page: Page, id: string) => page.getByTestId('preview-cards').locator(`[data-card="${id}"]`);
const mark = (frame: FrameLocator, id: string) => frame.locator(`local-review-layer [data-mark="${id}"]`).first();

/** Shows the page rendered, all its figures and their images loaded; returns its frame. */
async function rendered(page: Page): Promise<FrameLocator> {
  await expect(page.getByTestId('render-toggle').getByRole('button', { name: '渲染' })).toHaveClass(/on/);
  await expect(page.getByTestId('snap-notice')).toHaveCount(0);
  const frame = frameOf(page);
  await expect(frame.locator('h1')).toHaveText('Figures');
  await expect(frame.locator('section p')).toHaveCount(FIGURES);
  const images = frame.locator('section img');
  await expect.poll(() => images.evaluateAll((els) => els.map((i) => (i as HTMLImageElement).naturalWidth))).toEqual(Array(FIGURES).fill(1000));
  return frame;
}

/** Whether a mark's box is drawn over the element (or, for text, inside it). */
async function markOn(frame: FrameLocator, id: string, target: string, inside = false) {
  const m = await mark(frame, id).boundingBox();
  const el = await frame.locator(target).boundingBox();
  if (!m || !el) return false;
  if (inside) return m.width > 10 && m.y >= el.y - 1 && m.y + m.height <= el.y + el.height + 1 && m.x >= el.x - 1;
  return Math.abs(m.x - el.x) < 2 && Math.abs(m.y - el.y) < 2 && Math.abs(m.width - el.width) < 2;
}

async function addComment(page: Page, body: string): Promise<string> {
  const form = page.getByTestId('preview-cards').getByTestId('comment-form');
  await form.locator('textarea').fill(body);
  await form.getByRole('button', { name: '添加 review 评论' }).click();
  await expect(form).toHaveCount(0);
  const id = (await page.getByTestId('preview-cards').locator('[data-card]').filter({ hasText: body }).getAttribute('data-card'))!;
  ids.push(id);
  return id;
}

test('a 5 MB page with images inline renders and takes element and text comments, which stay in place', async ({ page }) => {
  const size = statSync(at(PAGE)).size;
  expect(size).toBeGreaterThan(4 << 20);
  expect(size).toBeLessThan(6 << 20);
  const file = await api<{ too_large: boolean; text: string | null; hash: string }>(`/api/file?path=${PAGE}`);
  expect(file).toMatchObject({ too_large: true, text: null });
  expect(file.hash).toMatch(/^[0-9a-f]{40}$/);

  await open(page);
  await snapshotView(page);
  await openFile(page, PAGE);
  let frame = await rendered(page);
  await expect(page.getByTestId('snap-readonly')).toHaveText('文件超过 2 MB，只读');

  await page.getByTestId('pick-element').click();
  await frame.locator('section p').nth(2).click();
  await expect(page.getByTestId('preview-cards').getByTestId('form-where'))
    .toHaveText('元素 body > section:nth-of-type(3) > p "Figure 3 shows the measured values."');
  const elem = await addComment(page, 'Which values?');

  await page.getByTestId('pick-text').click();
  await frame.locator('section p').nth(1).evaluate((p) => {
    const text = p.firstChild as Text;
    const from = text.data.indexOf('measured');
    const r = document.createRange();
    r.setStart(text, from);
    r.setEnd(text, from + 'measured'.length);
    getSelection()!.removeAllRanges();
    getSelection()!.addRange(r);
    p.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }));
  });
  await frame.locator('local-review-layer button[data-comment]').click();
  await expect(page.getByTestId('preview-cards').getByTestId('form-where')).toHaveText('文字 "measured"');
  const text = await addComment(page, 'Measured how?');

  const placed = async () => {
    await expect.poll(() => markOn(frame, elem, 'section p >> nth=2')).toBe(true);
    await expect.poll(() => markOn(frame, text, 'section p >> nth=1', true)).toBe(true);
    await expect(mark(frame, text)).toHaveClass(/text/);
    await expect(card(page, elem)).toContainText('Which values?');
    await expect(card(page, text)).toContainText('Measured how?');
  };
  await placed();
  const { comments } = await api<{ comments: { id: string; selector: Record<string, unknown> }[] }>('/api/comments');
  expect(comments.find((c) => c.id === elem)?.selector).toMatchObject({ type: 'html-element', css: 'body > section:nth-of-type(3) > p' });
  expect(comments.find((c) => c.id === text)?.selector).toMatchObject({ type: 'text-quote', exact: 'measured' });

  await page.reload();
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', PAGE);
  frame = await rendered(page);
  await placed();

  // As source: too large to show, its threads listed above the notice.
  await page.getByTestId('render-toggle').getByRole('button', { name: '源码' }).click();
  await expect(page.getByTestId('snap-notice')).toHaveText(/^文件太大（5(\.\d)? MB），超过 2 MB 的显示上限。$/);
  await expect(page.getByTestId('file-threads')).toContainText('Which values?');
  await expect(page.getByTestId('file-threads')).toContainText('Measured how?');
  await expect(page.getByTestId('preview-frame')).toHaveCount(0);
  await page.getByTestId('render-toggle').getByRole('button', { name: '渲染' }).click();
  await rendered(page);
});

test("the page at a commit renders, with the working tree's comments (the same file) and the commit's own", async ({ page }) => {
  const own = (await api<{ id: string }>('/api/comments', {
    body: 'At the commit', target: { path: PAGE, rev: commit, side: null }, selector: { type: 'html-element', css: 'body > section:nth-of-type(4) > h2' },
  })).id;
  ids.push(own);
  await open(page);
  await snapshotView(page);
  await openFile(page, PAGE);
  const rev = page.getByTestId('snap-rev');
  await rev.fill(commit);
  await rev.press('Enter');
  await expect(page.getByTestId('snap-meta')).toContainText(commit.slice(0, 8));
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', PAGE);
  await expect(page.getByTestId('preview-frame')).toHaveAttribute('src', new RegExp(`/tipcalc/${commit}/js/${PAGE}$`));
  const frame = await rendered(page);
  const [elem, text] = ids;
  await expect.poll(() => markOn(frame, elem, 'section p >> nth=2')).toBe(true);
  await expect.poll(() => markOn(frame, text, 'section p >> nth=1', true)).toBe(true);
  await expect.poll(() => markOn(frame, own, 'section h2 >> nth=3')).toBe(true);
  await expect(card(page, own)).toContainText('At the commit');

  await page.getByTestId('render-toggle').getByRole('button', { name: '源码' }).click();
  await expect(page.getByTestId('snap-notice')).toHaveText(/^文件太大（5(\.\d)? MB），超过 2 MB 的显示上限。$/);
  await expect(page.getByTestId('file-threads')).toContainText('At the commit');
  await page.getByTestId('render-toggle').getByRole('button', { name: '渲染' }).click();
  await rendered(page);
  await page.getByTestId('snap-working').click();
  await expect(page.getByTestId('snap-meta')).toContainText('可编辑');
});

test('a page bigger than the preview serves is a notice, rendered or as source', async ({ page }) => {
  expect(await api(`/api/file?path=${HUGE}`)).toMatchObject({ too_large: true, text: null, hash: '' });
  await open(page);
  await snapshotView(page);
  await openFile(page, HUGE);
  await expect(page.getByTestId('render-toggle').getByRole('button', { name: '渲染' })).toHaveClass(/on/);
  await expect(page.getByTestId('snap-notice')).toHaveText('文件太大（64 MB），超过 64 MB 的显示上限。');
  await expect(page.getByTestId('preview-frame')).toHaveCount(0);
  await page.getByTestId('render-toggle').getByRole('button', { name: '源码' }).click();
  await expect(page.getByTestId('snap-notice')).toHaveText('文件太大（64 MB），超过 2 MB 的显示上限。');
  await page.getByTestId('render-toggle').getByRole('button', { name: '渲染' }).click();
});

test('a page with a NUL near its start is a binary file over 2 MB too, not rendered', async ({ page }) => {
  expect(await api(`/api/file?path=${BLOB}`)).toMatchObject({ binary: true, too_large: false, text: null });
  await open(page);
  await snapshotView(page);
  await openFile(page, BLOB);
  await expect(page.getByTestId('snap-notice')).toHaveText('二进制文件，无法显示。');
  await expect(page.getByTestId('snap-readonly')).toHaveText('二进制文件，只读');
  await expect(page.getByTestId('render-toggle')).toHaveCount(0);
  await expect(page.getByTestId('preview-frame')).toHaveCount(0);
});
